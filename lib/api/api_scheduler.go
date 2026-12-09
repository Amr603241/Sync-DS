// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/locations"
)

type syncScheduleConfig struct {
	Enabled      bool     `json:"enabled"`
	QuietStart   string   `json:"quietStart"`   // "HH:MM" 24h
	QuietEnd     string   `json:"quietEnd"`     // "HH:MM" 24h
	MaxSendKbps  int      `json:"maxSendKbps"`  // 0 = unlimited
	MaxRecvKbps  int      `json:"maxRecvKbps"`  // 0 = unlimited
	PauseFolders []string `json:"pauseFolders"` // folder IDs paused during quiet hours
}

var globalScheduler = struct {
	mu           sync.Mutex
	loaded       bool
	cfg          syncScheduleConfig
	appliedQuiet bool
	prevPaused   map[string]bool
	prevSendKbps int
	prevRecvKbps int
}{
	cfg: syncScheduleConfig{
		QuietStart: "23:00",
		QuietEnd:   "07:00",
	},
	prevPaused: make(map[string]bool),
}

func schedulerStorePath() string {
	base := locations.GetBaseDir(locations.ConfigBaseDir)
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return filepath.Join(base, "syncds-scheduler.json")
}

func loadSchedulerLocked() {
	if globalScheduler.loaded {
		return
	}
	globalScheduler.loaded = true
	p := schedulerStorePath()
	if p == "" {
		return
	}
	if raw, err := os.ReadFile(p); err == nil {
		var saved syncScheduleConfig
		if json.Unmarshal(raw, &saved) == nil {
			globalScheduler.cfg = saved
		}
	}
}

func isWithinQuietWindow(cfg syncScheduleConfig, now time.Time) bool {
	if !cfg.Enabled {
		return false
	}
	parseHM := func(s string) (int, bool) {
		t, err := time.Parse("15:04", strings.TrimSpace(s))
		if err != nil {
			return 0, false
		}
		return t.Hour()*60 + t.Minute(), true
	}
	startMin, ok1 := parseHM(cfg.QuietStart)
	endMin, ok2 := parseHM(cfg.QuietEnd)
	if !ok1 || !ok2 {
		return false
	}
	curMin := now.Hour()*60 + now.Minute()
	if startMin <= endMin {
		return curMin >= startMin && curMin < endMin
	}
	return curMin >= startMin || curMin < endMin
}

func (s *service) runSchedulerLoop(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	s.applyScheduleNow(time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.applyScheduleNow(now)
		}
	}
}

func (s *service) applyScheduleNow(now time.Time) {
	if s.cfg == nil {
		return
	}
	globalScheduler.mu.Lock()
	loadSchedulerLocked()
	sched := globalScheduler.cfg
	inQuiet := isWithinQuietWindow(sched, now)
	wasApplied := globalScheduler.appliedQuiet
	prevPaused := globalScheduler.prevPaused
	prevSend := globalScheduler.prevSendKbps
	prevRecv := globalScheduler.prevRecvKbps
	globalScheduler.mu.Unlock()

	if inQuiet && !wasApplied {
		pauseSet := make(map[string]bool, len(sched.PauseFolders))
		for _, id := range sched.PauseFolders {
			pauseSet[strings.TrimSpace(id)] = true
		}
		savedPaused := make(map[string]bool)
		var savedSend, savedRecv int
		_, err := s.cfg.Modify(func(cfg *config.Configuration) {
			savedSend = cfg.Options.MaxSendKbps
			savedRecv = cfg.Options.MaxRecvKbps
			if sched.MaxSendKbps > 0 {
				cfg.Options.MaxSendKbps = sched.MaxSendKbps
			}
			if sched.MaxRecvKbps > 0 {
				cfg.Options.MaxRecvKbps = sched.MaxRecvKbps
			}
			for i := range cfg.Folders {
				if pauseSet[cfg.Folders[i].ID] {
					savedPaused[cfg.Folders[i].ID] = cfg.Folders[i].Paused
					cfg.Folders[i].Paused = true
				}
			}
		})
		if err == nil {
			globalScheduler.mu.Lock()
			globalScheduler.appliedQuiet = true
			globalScheduler.prevPaused = savedPaused
			globalScheduler.prevSendKbps = savedSend
			globalScheduler.prevRecvKbps = savedRecv
			globalScheduler.mu.Unlock()
		}
	} else if !inQuiet && wasApplied {
		_, err := s.cfg.Modify(func(cfg *config.Configuration) {
			cfg.Options.MaxSendKbps = prevSend
			cfg.Options.MaxRecvKbps = prevRecv
			for i := range cfg.Folders {
				if wasPaused, ok := prevPaused[cfg.Folders[i].ID]; ok {
					cfg.Folders[i].Paused = wasPaused
				}
			}
		})
		if err == nil {
			globalScheduler.mu.Lock()
			globalScheduler.appliedQuiet = false
			globalScheduler.prevPaused = make(map[string]bool)
			globalScheduler.mu.Unlock()
		}
	}
}

func (s *service) getSyncDSScheduler(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	globalScheduler.mu.Lock()
	loadSchedulerLocked()
	cfg := globalScheduler.cfg
	globalScheduler.mu.Unlock()

	sendJSON(w, map[string]any{
		"schedule":       cfg,
		"inQuietWindow":  isWithinQuietWindow(cfg, time.Now()),
	})
}

func (s *service) postSyncDSScheduler(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req syncScheduleConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if req.MaxSendKbps < 0 || req.MaxRecvKbps < 0 {
		writeJSONError(w, http.StatusBadRequest, errors.New("bandwidth limits must be >= 0"))
		return
	}

	globalScheduler.mu.Lock()
	globalScheduler.loaded = true
	globalScheduler.cfg = req
	if p := schedulerStorePath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if data, err := json.Marshal(req); err == nil {
			_ = os.WriteFile(p, data, 0o600)
		}
	}
	globalScheduler.mu.Unlock()

	s.recordAudit("admin", roleAdmin, "scheduler_update", "", r.Method, "ok", "updated smart sync schedule")
	s.applyScheduleNow(time.Now())
	sendJSON(w, map[string]any{
		"ok":            true,
		"schedule":      req,
		"inQuietWindow": isWithinQuietWindow(req, time.Now()),
	})
}

// getSyncDSWidgetSummary returns a single-request lightweight summary for mobile widgets.
func (s *service) getSyncDSWidgetSummary(w http.ResponseWriter, r *http.Request) {
	rawCfg := s.cfg.RawCopy()
	totalDevices := 0
	onlineDevices := 0
	var inBps, outBps int64
	if s.connectionsService != nil {
		connStatus := s.connectionsService.ConnectionStatus()
		for _, d := range rawCfg.Devices {
			if d.DeviceID == s.id {
				continue
			}
			totalDevices++
			if st, ok := connStatus[d.DeviceID.String()]; ok && st.Error == nil {
				onlineDevices++
			}
		}
	} else {
		for _, d := range rawCfg.Devices {
			if d.DeviceID != s.id {
				totalDevices++
			}
		}
	}

	health := 100
	if totalDevices > 0 && onlineDevices == 0 {
		health = 60
	} else if totalDevices > 0 {
		health = 70 + (30*onlineDevices)/totalDevices
	}
	tunnelStatus := getTunnelManager().Status()

	sendJSON(w, map[string]any{
		"healthScore":   health,
		"onlineDevices": onlineDevices,
		"totalDevices":  totalDevices,
		"inBytesTotal":  inBps,
		"outBytesTotal": outBps,
		"tunnelActive":  tunnelStatus.Active,
		"tunnelUrl":     tunnelStatus.WanURL,
		"pausedFolders": func() int {
			cnt := 0
			for _, f := range rawCfg.Folders {
				if f.Paused {
					cnt++
				}
			}
			return cnt
		}(),
	})
}
