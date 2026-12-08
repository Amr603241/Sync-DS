// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/internal/slogutil"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
)

const (
	scheduledStatusDBKey   = "syncds.backup.schedule.status"
	scheduledFilenamePrefx = "sync-ds-auto-"
	defaultCheckInterval   = 15 * time.Minute
	defaultInitialDelay    = 15 * time.Second
)

// ScheduleStatus captures current configuration and last execution outcome of Scheduled Auto-Backup.
type ScheduleStatus struct {
	Enabled          bool      `json:"enabled"`
	Interval         string    `json:"interval"`
	TargetDir        string    `json:"targetDir"`
	DefaultTargetDir string    `json:"defaultTargetDir"`
	Retention        int       `json:"retention"`
	HasPassphrase    bool      `json:"hasPassphrase"`
	LastRunAt        time.Time `json:"lastRunAt,omitzero"`
	NextRunAt        time.Time `json:"nextRunAt,omitzero"`
	LastFile         string    `json:"lastFile,omitempty"`
	LastError        string    `json:"lastError,omitempty"`
	LastEncrypted    bool      `json:"lastEncrypted"`
	Overdue          bool      `json:"overdue"`
	OverdueHours     int       `json:"overdueHours,omitempty"`
}

var defaultScheduledBackupDirFn = func(paths ConfigPaths) string {
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, "SyncDS-Backups")
	}
	if paths.ConfigFile != "" {
		return filepath.Join(filepath.Dir(paths.ConfigFile), "auto-backups")
	}
	return filepath.Join(os.TempDir(), "SyncDS-Backups")
}

// DefaultScheduledBackupDir returns the OS default directory for scheduled auto-backups.
func DefaultScheduledBackupDir(paths ConfigPaths) string {
	return defaultScheduledBackupDirFn(paths)
}

type persistedScheduleState struct {
	LastRunAt     time.Time `json:"lastRunAt"`
	LastFile      string    `json:"lastFile,omitempty"`
	LastError     string    `json:"lastError,omitempty"`
	LastEncrypted bool      `json:"lastEncrypted"`
}

// Scheduler periodically writes encrypted/standard Sync DS configuration & identity backups
// into a user-selected directory (e.g. synced folder, external drive, or cloud sync directory).
type Scheduler struct {
	cfg           config.Wrapper
	paths         ConfigPaths
	miscDB        *db.Typed
	evLogger      events.Logger
	version       string
	checkInterval time.Duration
	initialDelay  time.Duration

	mu        sync.Mutex
	memState  persistedScheduleState
	loadedMem bool
}

// NewScheduler constructs a Scheduled Auto-Backup worker.
func NewScheduler(cfg config.Wrapper, paths ConfigPaths, miscDB *db.Typed, evLogger events.Logger, version string) *Scheduler {
	return &Scheduler{
		cfg:           cfg,
		paths:         paths,
		miscDB:        miscDB,
		evLogger:      evLogger,
		version:       version,
		checkInterval: defaultCheckInterval,
		initialDelay:  defaultInitialDelay,
	}
}

// Serve runs the periodic backup schedule loop until ctx is cancelled.
func (s *Scheduler) Serve(ctx context.Context) error {
	if s.initialDelay > 0 {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.initialDelay):
		}
	}
	_, _, _ = s.MaybeRunDue(ctx)

	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_, _, _ = s.MaybeRunDue(ctx)
		}
	}
}

func (s *Scheduler) intervalDuration(raw string) (string, time.Duration) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "6h", "6hours":
		return "6h", 6 * time.Hour
	case "weekly":
		return "weekly", 7 * 24 * time.Hour
	default:
		return "daily", 24 * time.Hour
	}
}

func (s *Scheduler) resolveTargetDir(opts config.OptionsConfiguration) string {
	if d := strings.TrimSpace(opts.ScheduledBackupDir); d != "" {
		return d
	}
	return defaultScheduledBackupDirFn(s.paths)
}

func (s *Scheduler) loadStateLocked() persistedScheduleState {
	if s.loadedMem {
		return s.memState
	}
	if s.miscDB != nil {
		if raw, ok, err := s.miscDB.String(scheduledStatusDBKey); err == nil && ok && raw != "" {
			var st persistedScheduleState
			if err := json.Unmarshal([]byte(raw), &st); err == nil {
				s.memState = st
				s.loadedMem = true
				return st
			}
		}
	}
	s.loadedMem = true
	return s.memState
}

func (s *Scheduler) saveStateLocked(st persistedScheduleState) {
	s.memState = st
	s.loadedMem = true
	if s.miscDB != nil {
		if bs, err := json.Marshal(st); err == nil {
			_ = s.miscDB.PutString(scheduledStatusDBKey, string(bs))
		}
	}
}

// Status returns the current schedule configuration and last recorded execution details.
func (s *Scheduler) Status() ScheduleStatus {
	opts := s.cfg.Options()
	intervalName, dur := s.intervalDuration(opts.ScheduledBackupInterval)
	retention := opts.ScheduledBackupRetention
	if retention <= 0 {
		retention = 7
	}

	s.mu.Lock()
	st := s.loadStateLocked()
	s.mu.Unlock()

	defaultDir := defaultScheduledBackupDirFn(s.paths)
	targetDir := strings.TrimSpace(opts.ScheduledBackupDir)
	if targetDir == "" {
		targetDir = defaultDir
	}

	var nextRun time.Time
	overdue := false
	overdueHours := 0
	if opts.ScheduledBackupEnabled && targetDir != "" {
		if st.LastRunAt.IsZero() {
			nextRun = time.Now().UTC()
		} else {
			nextRun = st.LastRunAt.Add(dur)
			elapsed := time.Since(st.LastRunAt)
			if elapsed >= 2*dur {
				overdue = true
				overdueHours = int(elapsed.Hours())
			}
		}
	}

	return ScheduleStatus{
		Enabled:          opts.ScheduledBackupEnabled,
		Interval:         intervalName,
		TargetDir:        targetDir,
		DefaultTargetDir: defaultDir,
		Retention:        retention,
		HasPassphrase:    opts.ScheduledBackupPassphrase != "",
		LastRunAt:        st.LastRunAt,
		NextRunAt:        nextRun,
		LastFile:         st.LastFile,
		LastError:        st.LastError,
		LastEncrypted:    st.LastEncrypted,
		Overdue:          overdue,
		OverdueHours:     overdueHours,
	}
}

// MaybeRunDue executes a scheduled backup only if enabled, configured, and due.
func (s *Scheduler) MaybeRunDue(ctx context.Context) (bool, ScheduleStatus, error) {
	if err := ctx.Err(); err != nil {
		return false, s.Status(), err
	}
	opts := s.cfg.Options()
	if !opts.ScheduledBackupEnabled {
		return false, s.Status(), nil
	}

	_, dur := s.intervalDuration(opts.ScheduledBackupInterval)
	s.mu.Lock()
	st := s.loadStateLocked()
	due := st.LastRunAt.IsZero() || time.Since(st.LastRunAt) >= dur
	s.mu.Unlock()

	if !due {
		return false, s.Status(), nil
	}
	res, err := s.RunNow(ctx)
	return true, res, err
}

// RunNow writes a scheduled backup immediately to the configured target directory (or fails cleanly if unconfigured).
func (s *Scheduler) RunNow(ctx context.Context) (ScheduleStatus, error) {
	if err := ctx.Err(); err != nil {
		return s.Status(), err
	}

	opts := s.cfg.Options()
	targetDir := s.resolveTargetDir(opts)
	if targetDir == "" {
		err := fmt.Errorf("scheduled backup target directory is not configured")
		s.mu.Lock()
		st := s.loadStateLocked()
		st.LastError = err.Error()
		s.saveStateLocked(st)
		s.mu.Unlock()
		return s.Status(), err
	}

	retention := opts.ScheduledBackupRetention
	if retention <= 0 {
		retention = 7
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	payload, _, manifest, err := ExportBundle(s.paths, ExportOptions{
		IncludeHTTPS:     true,
		Passphrase:       opts.ScheduledBackupPassphrase,
		SyncthingVersion: s.version,
		Reason:           "scheduled",
	})
	if err != nil {
		st := s.loadStateLocked()
		st.LastError = err.Error()
		s.saveStateLocked(st)
		slog.Warn("Scheduled backup export failed", slogutil.Error(err))
		return s.buildStatusLocked(opts, st), err
	}

	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		st := s.loadStateLocked()
		st.LastError = fmt.Sprintf("create scheduled backup directory: %v", err)
		s.saveStateLocked(st)
		return s.buildStatusLocked(opts, st), err
	}

	ext := ".zip"
	encrypted := opts.ScheduledBackupPassphrase != ""
	if encrypted {
		ext = ".stbackup"
	}
	shortID := manifest.DeviceID
	if dash := strings.IndexByte(shortID, '-'); dash > 0 {
		shortID = shortID[:dash]
	}
	fileName := fmt.Sprintf("%s%s-%s%s", scheduledFilenamePrefx, shortID, now.Format("20060102T150405Z"), ext)
	fullPath := filepath.Join(targetDir, fileName)

	if err := writeAtomicFile(fullPath, payload); err != nil {
		st := s.loadStateLocked()
		st.LastError = fmt.Sprintf("write scheduled backup: %v", err)
		s.saveStateLocked(st)
		slog.Warn("Failed to write scheduled backup file", slogutil.FilePath(fullPath), slogutil.Error(err))
		return s.buildStatusLocked(opts, st), err
	}

	pruneScheduledBackups(targetDir, retention)

	st := persistedScheduleState{
		LastRunAt:     now,
		LastFile:      fullPath,
		LastError:     "",
		LastEncrypted: encrypted,
	}
	s.saveStateLocked(st)
	slog.Info("Scheduled configuration backup completed", slogutil.FilePath(fullPath), slog.Bool("encrypted", encrypted))
	return s.buildStatusLocked(opts, st), nil
}

func (s *Scheduler) buildStatusLocked(opts config.OptionsConfiguration, st persistedScheduleState) ScheduleStatus {
	intervalName, dur := s.intervalDuration(opts.ScheduledBackupInterval)
	retention := opts.ScheduledBackupRetention
	if retention <= 0 {
		retention = 7
	}
	var nextRun time.Time
	if opts.ScheduledBackupEnabled && strings.TrimSpace(opts.ScheduledBackupDir) != "" && !st.LastRunAt.IsZero() {
		nextRun = st.LastRunAt.Add(dur)
	}
	return ScheduleStatus{
		Enabled:       opts.ScheduledBackupEnabled,
		Interval:      intervalName,
		TargetDir:     strings.TrimSpace(opts.ScheduledBackupDir),
		Retention:     retention,
		HasPassphrase: opts.ScheduledBackupPassphrase != "",
		LastRunAt:     st.LastRunAt,
		NextRunAt:     nextRun,
		LastFile:      st.LastFile,
		LastError:     st.LastError,
		LastEncrypted: st.LastEncrypted,
	}
}

func pruneScheduledBackups(dir string, retention int) {
	if retention <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		name    string
		modTime time.Time
	}
	var files []item
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, scheduledFilenamePrefx) {
			continue
		}
		if !strings.HasSuffix(name, ".stbackup") && !strings.HasSuffix(name, ".zip") {
			continue
		}
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, item{name: name, modTime: fi.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.After(files[j].modTime)
		}
		return files[i].name > files[j].name
	})
	if len(files) <= retention {
		return
	}
	for _, old := range files[retention:] {
		_ = os.Remove(filepath.Join(dir, old.name))
	}
}
