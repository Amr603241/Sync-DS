// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"github.com/syncthing/syncthing/lib/alerts"
)

func (s *service) alertsDispatcher() *alerts.Dispatcher {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.alertsDisp != nil {
		return s.alertsDisp
	}
	paths := s.resolveBackupPaths()
	dir := filepath.Dir(paths.ConfigFile)
	disp, err := alerts.NewDispatcher(dir)
	if err != nil {
		slog.Warn("Failed to initialize Sync DS alerts dispatcher", "error", err)
		return nil
	}
	s.alertsDisp = disp
	return s.alertsDisp
}

func (s *service) getSyncDSAlerts(w http.ResponseWriter, _ *http.Request) {
	disp := s.alertsDispatcher()
	if disp == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	sendJSON(w, disp.RedactedConfig())
}

func (s *service) postSyncDSAlerts(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	disp := s.alertsDispatcher()
	if disp == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	var req alerts.AlertsConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if err := disp.UpdateConfig(req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit("admin", roleAdmin, "alerts_config_save", "/rest/syncds/alerts", http.MethodPost, "ok", "updated remote alert channels")
	sendJSON(w, disp.RedactedConfig())
}

func (s *service) postSyncDSAlertsTest(w http.ResponseWriter, r *http.Request) {
	disp := s.alertsDispatcher()
	if disp == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	evt := alerts.AlertEvent{
		Type:      "test",
		Severity:  "info",
		Title:     "Sync DS Test Alert",
		Message:   "Remote notifications are configured and working properly.",
		DeviceID:  s.id.Short().String(),
		Timestamp: time.Now().UTC(),
	}
	rep := disp.Notify(r.Context(), evt, true)
	sendJSON(w, rep)
}
