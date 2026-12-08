// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/syncthing/syncthing/internal/slogutil"
	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/build"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/svcutil"
)

const autoSnapshotCooldown = 30 * time.Second

type backupExportRequest struct {
	Passphrase   string `json:"passphrase"`
	IncludeHTTPS bool   `json:"includeHttps"`
}

type backupRestoreJSONRequest struct {
	DataBase64 string `json:"dataBase64"`
	Passphrase string `json:"passphrase"`
	DryRun     bool   `json:"dryRun"`
}

type backupInspectResponse struct {
	Valid            bool      `json:"valid"`
	Encrypted        bool      `json:"encrypted"`
	DeviceID         string    `json:"deviceID"`
	CreatedAt        time.Time `json:"createdAt"`
	SyncthingVersion string    `json:"syncthingVersion,omitempty"`
	IncludesHTTPS    bool      `json:"includesHttps"`
	Files            []string  `json:"files"`
}

type backupSnapshotListResponse struct {
	Dir       string                `json:"dir"`
	Enabled   bool                  `json:"enabled"`
	Retention int                   `json:"retention"`
	Snapshots []backup.SnapshotInfo `json:"snapshots"`
}

type backupSnapshotRestoreRequest struct {
	Name string `json:"name"`
}

// ConnectionProfile represents Sync DS's shareable public device identity and
// listener endpoints (.syncthing-profile.json). It intentionally excludes private keys,
// API keys, GUI credentials, and folder encryption secrets.
type ConnectionProfile struct {
	FormatVersion int       `json:"formatVersion"`
	Type          string    `json:"type"`
	DeviceID      string    `json:"deviceID"`
	Name          string    `json:"name"`
	Addresses     []string  `json:"addresses"`
	InviteToken   string    `json:"inviteToken"`
	CreatedAt     time.Time `json:"createdAt"`
}

type inviteParseRequest struct {
	Token string `json:"token"`
}

type deviceRosterImportRequest struct {
	DataRaw string `json:"dataRaw"`
	Mode    string `json:"mode"`
	DryRun  bool   `json:"dryRun"`
}

func (s *service) resolveBackupPaths() backup.ConfigPaths {
	if s.backupPaths != nil {
		return *s.backupPaths
	}
	return backup.DefaultConfigPaths()
}

func (s *service) snapshotManager() *backup.SnapshotManager {
	retention := s.cfg.Options().BackupRetentionCount
	if retention <= 0 {
		retention = 10
	}
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.snapshotMgr == nil {
		s.snapshotMgr = backup.DefaultSnapshotManager(retention)
	} else {
		s.snapshotMgr.SetRetention(retention)
	}
	return s.snapshotMgr
}

func (s *service) maybeCreateAutoSnapshot() {
	opts := s.cfg.Options()
	if !opts.AutoBackupEnabled {
		return
	}
	paths := s.resolveBackupPaths()
	mgr := s.snapshotManager()
	if _, _, err := mgr.CreateSnapshotWithCooldown(paths, "config-change", true, build.LongVersion, autoSnapshotCooldown); err != nil {
		slog.Warn("Failed to create automatic configuration snapshot", slogutil.Error(err))
	}
}

func (s *service) resolveBackupScheduler() *backup.Scheduler {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.backupScheduler == nil {
		s.backupScheduler = backup.NewScheduler(s.cfg, s.resolveBackupPaths(), s.miscDB, s.evLogger, build.LongVersion)
	}
	return s.backupScheduler
}

func (s *service) getSystemBackupSchedule(w http.ResponseWriter, _ *http.Request) {
	sendJSON(w, s.resolveBackupScheduler().Status())
}

func (s *service) postSystemBackupScheduleRun(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	st, err := s.resolveBackupScheduler().RunNow(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	sendJSON(w, st)
}

type backupScheduleEnableRequest struct {
	Interval   string `json:"interval,omitempty"`
	TargetDir  string `json:"targetDir,omitempty"`
	Retention  int    `json:"retention,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	RunNow     *bool  `json:"runNow,omitempty"`
}

func (s *service) postSystemBackupScheduleEnable(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req backupScheduleEnableRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	paths := s.resolveBackupPaths()
	interval := strings.ToLower(strings.TrimSpace(req.Interval))
	if interval != "6h" && interval != "daily" && interval != "weekly" {
		interval = "daily"
	}
	targetDir := strings.TrimSpace(req.TargetDir)
	if targetDir == "" {
		targetDir = strings.TrimSpace(s.cfg.Options().ScheduledBackupDir)
	}
	if targetDir == "" {
		targetDir = backup.DefaultScheduledBackupDir(paths)
	}
	retention := req.Retention
	if retention <= 0 {
		retention = s.cfg.Options().ScheduledBackupRetention
	}
	if retention <= 0 {
		retention = 7
	}

	waiter, err := s.cfg.Modify(func(c *config.Configuration) {
		c.Options.ScheduledBackupEnabled = true
		c.Options.ScheduledBackupInterval = interval
		c.Options.ScheduledBackupDir = targetDir
		c.Options.ScheduledBackupRetention = retention
		if req.Passphrase != "" {
			c.Options.ScheduledBackupPassphrase = req.Passphrase
		}
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	_ = s.cfg.Save()

	sched := s.resolveBackupScheduler()
	runNow := req.RunNow == nil || *req.RunNow
	if runNow {
		st, runErr := sched.RunNow(r.Context())
		if runErr != nil {
			writeJSONError(w, http.StatusBadRequest, runErr)
			return
		}
		s.recordAudit("admin", roleAdmin, "backup_schedule_enable", "/rest/system/backup/schedule/enable", http.MethodPost, "success", targetDir)
		sendJSON(w, st)
		return
	}
	s.recordAudit("admin", roleAdmin, "backup_schedule_enable", "/rest/system/backup/schedule/enable", http.MethodPost, "success", targetDir)
	sendJSON(w, sched.Status())
}

func (s *service) postSystemBackupExport(w http.ResponseWriter, r *http.Request) {
	var req backupExportRequest
	if r.Body != nil {
		body := io.LimitReader(r.Body, 64<<10)
		if raw, err := io.ReadAll(body); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				writeJSONError(w, http.StatusBadRequest, err)
				return
			}
		}
		_ = r.Body.Close()
	}

	payload, filename, _, err := backup.ExportBundle(s.resolveBackupPaths(), backup.ExportOptions{
		IncludeHTTPS:     req.IncludeHTTPS,
		Passphrase:       req.Passphrase,
		SyncthingVersion: build.LongVersion,
		Reason:           "manual-export",
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}

	contentType := "application/zip"
	if req.Passphrase != "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Backup-Filename", filename)
	_, _ = w.Write(payload)
}

func (s *service) postSystemBackupRestore(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, backup.MaxBundleSize*2)
	defer r.Body.Close()

	var bundleBytes []byte
	var passphrase string
	var dryRun bool

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(backup.MaxBundleSize + (1 << 20)); err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Errorf("missing backup file upload: %w", err))
			return
		}
		defer file.Close()
		bundleBytes, err = io.ReadAll(io.LimitReader(file, backup.MaxBundleSize+1))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		passphrase = r.FormValue("passphrase")
		dryRun = r.FormValue("dryRun") == "true" || r.FormValue("dryRun") == "1"
	} else {
		var req backupRestoreJSONRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(req.DataBase64))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Errorf("invalid base64 payload: %w", err))
			return
		}
		bundleBytes = decoded
		passphrase = req.Passphrase
		dryRun = req.DryRun
	}

	if dryRun {
		inspected, err := backup.InspectBundle(bundleBytes, passphrase)
		if err != nil {
			writeJSONError(w, classifyBackupError(err), err)
			return
		}
		files := make([]string, 0, len(inspected.Files))
		for name := range inspected.Files {
			if name == backup.ManifestFilename {
				continue
			}
			files = append(files, name)
		}
		slices.Sort(files)
		sendJSON(w, backupInspectResponse{
			Valid:            true,
			Encrypted:        inspected.Encrypted,
			DeviceID:         inspected.DeviceID.String(),
			CreatedAt:        inspected.Manifest.CreatedAt,
			SyncthingVersion: inspected.Manifest.SyncthingVersion,
			IncludesHTTPS:    inspected.IncludesHTTPS,
			Files:            files,
		})
		return
	}

	res, err := backup.RestoreBundle(bundleBytes, passphrase, s.resolveBackupPaths(), s.snapshotManager())
	if err != nil {
		writeJSONError(w, classifyBackupError(err), err)
		return
	}

	s.writeAndFlushJSON(w, res)
	s.triggerRestartAfterRestore()
}

func (s *service) getSystemBackupSnapshots(w http.ResponseWriter, _ *http.Request) {
	opts := s.cfg.Options()
	mgr := s.snapshotManager()
	snaps, err := mgr.ListSnapshots()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, backupSnapshotListResponse{
		Dir:       mgr.Dir(),
		Enabled:   opts.AutoBackupEnabled,
		Retention: opts.BackupRetentionCount,
		Snapshots: snaps,
	})
}

func (s *service) postSystemBackupSnapshot(w http.ResponseWriter, _ *http.Request) {
	info, err := s.snapshotManager().CreateSnapshot(s.resolveBackupPaths(), "manual", true, build.LongVersion)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, info)
}

func (s *service) postSystemBackupSnapshotRestore(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req backupSnapshotRestoreRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.snapshotManager().RestoreSnapshot(req.Name, s.resolveBackupPaths())
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, backup.ErrInvalidBundle) || errors.Is(err, os.ErrNotExist) {
			status = http.StatusBadRequest
		}
		writeJSONError(w, status, err)
		return
	}
	s.writeAndFlushJSON(w, res)
	s.triggerRestartAfterRestore()
}

func (s *service) deleteSystemBackupSnapshot(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if err := s.snapshotManager().DeleteSnapshot(name); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, backup.ErrInvalidBundle) || errors.Is(err, os.ErrNotExist) {
			status = http.StatusBadRequest
		}
		writeJSONError(w, status, err)
		return
	}
	sendJSON(w, map[string]bool{"ok": true})
}

func (s *service) buildLocalInviteBundle(folderFilter []string) (name string, uniqueAddrs []string, inviteTok string) {
	var addrs []string
	if dev, ok := s.cfg.Device(s.id); ok {
		name = dev.Name
		for _, a := range dev.Addresses {
			if a != "" && a != "dynamic" {
				addrs = append(addrs, a)
			}
		}
	}
	if name == "" {
		if host, err := os.Hostname(); err == nil {
			name = host
		}
	}

	if s.connectionsService != nil {
		for _, st := range s.connectionsService.ListenerStatus() {
			addrs = append(addrs, st.LANAddresses...)
			addrs = append(addrs, st.WANAddresses...)
		}
	}

	seen := make(map[string]bool, len(addrs)+1)
	uniqueAddrs = make([]string, 0, len(addrs)+1)
	for _, a := range addrs {
		a = strings.TrimSpace(a)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		uniqueAddrs = append(uniqueAddrs, a)
	}
	if !seen["dynamic"] {
		uniqueAddrs = append(uniqueAddrs, "dynamic")
	}

	var folderHints []backup.InviteFolderHint
	if len(folderFilter) > 0 && s.cfg != nil {
		cfgFolders := s.cfg.Folders()
		for _, raw := range folderFilter {
			fid := strings.TrimSpace(raw)
			if fid == "" {
				continue
			}
			if fCfg, ok := cfgFolders[fid]; ok {
				folderHints = append(folderHints, backup.InviteFolderHint{
					ID:    fCfg.ID,
					Label: fCfg.Label,
				})
			}
		}
	}

	inviteTok, _, _ = backup.EncodeInviteTokenWithFolders(s.id, name, uniqueAddrs, folderHints)
	return name, uniqueAddrs, inviteTok
}

func (s *service) getSystemProfile(w http.ResponseWriter, r *http.Request) {
	var folderFilter []string
	if rawFolders := strings.TrimSpace(r.URL.Query().Get("folders")); rawFolders != "" {
		folderFilter = strings.Split(rawFolders, ",")
	}
	name, uniqueAddrs, inviteTok := s.buildLocalInviteBundle(folderFilter)

	profile := ConnectionProfile{
		FormatVersion: 1,
		Type:          "syncthing-connection-profile",
		DeviceID:      s.id.String(),
		Name:          name,
		Addresses:     uniqueAddrs,
		InviteToken:   inviteTok,
		CreatedAt:     time.Now().UTC(),
	}

	if dl := r.URL.Query().Get("download"); dl == "1" || dl == "true" {
		shortID := s.id.Short().String()
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sync-ds-profile-%s.syncthing-profile.json"`, shortID))
	}
	sendJSON(w, profile)
}

type deployKitRequest struct {
	Folders           []string `json:"folders,omitempty"`
	ServiceHomeMode   string   `json:"serviceHomeMode,omitempty"`
	InstallDir        string   `json:"installDir,omitempty"`
	EnableTray        *bool    `json:"enableTray,omitempty"`
	InstallService    *bool    `json:"installService,omitempty"`
	ConfigureFirewall *bool    `json:"configureFirewall,omitempty"`
}

func (s *service) postBackupDeployKit(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req deployKitRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	_, _, inviteTok := s.buildLocalInviteBundle(req.Folders)
	enableTray := true
	if req.EnableTray != nil {
		enableTray = *req.EnableTray
	}
	installSvc := true
	if req.InstallService != nil {
		installSvc = *req.InstallService
	}
	cfgFirewall := true
	if req.ConfigureFirewall != nil {
		cfgFirewall = *req.ConfigureFirewall
	}

	bundle, err := backup.GenerateDeployScript(backup.DeployKitOptions{
		InviteToken:       inviteTok,
		ServiceHomeMode:   req.ServiceHomeMode,
		InstallDir:        req.InstallDir,
		EnableTray:        enableTray,
		InstallService:    installSvc,
		ConfigureFirewall: cfgFirewall,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	if dl := r.URL.Query().Get("download"); dl == "1" || dl == "true" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, bundle.ScriptName))
		_, _ = io.WriteString(w, bundle.ScriptContent)
		return
	}
	sendJSON(w, bundle)
}

func (s *service) postSystemInviteParse(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req inviteParseRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	tok, err := backup.ParseInviteToken(req.Token)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	sendJSON(w, tok)
}

func (s *service) getSystemBackupDevices(w http.ResponseWriter, r *http.Request) {
	raw, filename, _, err := backup.ExportDeviceRoster(s.cfg.RawCopy(), s.id)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Roster-Filename", filename)
	if dl := r.URL.Query().Get("download"); dl == "1" || dl == "true" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	}
	_, _ = w.Write(raw)
}

func (s *service) postSystemBackupDevicesImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	defer r.Body.Close()

	var req deviceRosterImportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	raw := []byte(strings.TrimSpace(req.DataRaw))
	if req.DryRun {
		preview, err := backup.InspectDeviceRoster(raw, s.cfg.RawCopy(), s.id)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		sendJSON(w, preview)
		return
	}

	res, err := backup.ImportDeviceRoster(raw, s.cfg, req.Mode, s.resolveBackupPaths(), s.snapshotManager())
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, backup.ErrInvalidRoster) {
			status = http.StatusBadRequest
		}
		writeJSONError(w, status, err)
		return
	}
	s.maybeCreateAutoSnapshot()
	sendJSON(w, res)
}

func (s *service) triggerRestartAfterRestore() {
	if s.exitChan == nil {
		return
	}
	s.fatal(&svcutil.FatalErr{
		Err:    errors.New("configuration restored from backup"),
		Status: svcutil.ExitRestart,
	})
}

func (*service) writeAndFlushJSON(w http.ResponseWriter, val any) {
	bs, err := json.Marshal(val)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(append(bs, '\n'))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func writeJSONError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error": err.Error(),
	})
}

func classifyBackupError(err error) int {
	switch {
	case errors.Is(err, backup.ErrPassphraseRequired),
		errors.Is(err, backup.ErrInvalidPassphraseOrCorrupt),
		errors.Is(err, backup.ErrInvalidBundle),
		errors.Is(err, backup.ErrChecksumMismatch),
		errors.Is(err, backup.ErrInvalidIdentityPair):
		return http.StatusBadRequest
	case errors.Is(err, backup.ErrBundleTooLarge):
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusInternalServerError
	}
}
