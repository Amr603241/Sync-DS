// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/security"
)

var globalRansomwareShield = security.NewRansomwareShield()

type shieldRestoreRequest struct {
	FolderID string `json:"folderID"`
}

func (s *service) getSyncDSSecurityShield(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, globalRansomwareShield.Status())
}

func (s *service) postSyncDSSecurityShieldScan(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	now := time.Now().UTC()
	var triggered []security.ShieldIncident

	if s.cfg != nil {
		for _, fcfg := range s.cfg.Folders() {
			if fcfg.Paused || fcfg.Path == "" {
				continue
			}
			_ = security.EnsureCanaryFile(fcfg.Path)
			_ = filepath.WalkDir(fcfg.Path, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					if d != nil && d.IsDir() && (d.Name() == ".stversions" || d.Name() == ".stfolder") {
						return filepath.SkipDir
					}
					return nil
				}
				rel, relErr := filepath.Rel(fcfg.Path, p)
				if relErr != nil {
					return nil
				}
				if security.IsSuspiciousExtension(rel) {
					if inc := globalRansomwareShield.RecordFileEvent(fcfg.ID, rel, "modify", nil, now); inc != nil {
						triggered = append(triggered, *inc)
					}
				}
				return nil
			})
			if globalRansomwareShield.IsQuarantined(fcfg.ID) {
				_, _ = s.cfg.Modify(func(cfg *config.Configuration) {
					for i := range cfg.Folders {
						if cfg.Folders[i].ID == fcfg.ID {
							cfg.Folders[i].Paused = true
						}
					}
				})
			}
		}
	}

	sendJSON(w, map[string]any{
		"status":    globalRansomwareShield.Status(),
		"triggered": triggered,
	})
}

func (s *service) postSyncDSSecurityShieldRestore(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req shieldRestoreRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	folderID := strings.TrimSpace(req.FolderID)
	if folderID == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("folderID is required"))
		return
	}

	fcfg, ok := s.cfg.Folder(folderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}

	restoredCount := 0
	versionsDir := filepath.Join(fcfg.Path, ".stversions")
	if info, err := os.Stat(versionsDir); err == nil && info.IsDir() {
		_ = filepath.WalkDir(versionsDir, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(versionsDir, p)
			if err != nil {
				return nil
			}
			// Restore versioned filename (strip ~YYYYMMDD-HHMMSS before extension if present)
			targetRel := stripVersionTimestamp(rel)
			dest := filepath.Join(fcfg.Path, targetRel)
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return nil
			}
			if data, err := os.ReadFile(p); err == nil {
				if err := os.WriteFile(dest, data, 0o644); err == nil {
					restoredCount++
				}
			}
			return nil
		})
	}

	globalRansomwareShield.ClearQuarantine(folderID)
	_, _ = s.cfg.Modify(func(cfg *config.Configuration) {
		for i := range cfg.Folders {
			if cfg.Folders[i].ID == folderID {
				cfg.Folders[i].Paused = false
			}
		}
	})

	sendJSON(w, map[string]any{
		"ok":            true,
		"folderID":      folderID,
		"restoredCount": restoredCount,
		"status":        globalRansomwareShield.Status(),
	})
}

func stripVersionTimestamp(rel string) string {
	dir := filepath.Dir(rel)
	base := filepath.Base(rel)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if idx := strings.LastIndex(stem, "~"); idx > 0 {
		stem = stem[:idx]
	}
	name := stem + ext
	if dir == "." {
		return name
	}
	return filepath.Join(dir, name)
}
