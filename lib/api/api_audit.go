// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/syncthing/syncthing/lib/security"
)

func (s *service) auditTrail() *security.AuditLog {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.auditLog != nil {
		return s.auditLog
	}
	paths := s.resolveBackupPaths()
	dir := filepath.Dir(paths.ConfigFile)
	al, err := security.NewAuditLog(dir)
	if err != nil {
		slog.Warn("Failed to initialize Sync DS audit log", "error", err)
		return nil
	}
	s.auditLog = al
	return s.auditLog
}

func (s *service) recordAudit(actor, role, action, target, method, outcome, detail string) {
	al := s.auditTrail()
	if al == nil {
		return
	}
	if _, err := al.Record(security.AuditEntry{
		Actor:   actor,
		Role:    role,
		Action:  action,
		Target:  target,
		Method:  method,
		Outcome: outcome,
		Detail:  detail,
	}); err != nil {
		slog.Warn("Failed to append Sync DS audit record", "action", action, "error", err)
	}
}

func (s *service) getSyncDSAudit(w http.ResponseWriter, r *http.Request) {
	al := s.auditTrail()
	if al == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	limit := 100
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			if parsed > 1000 {
				parsed = 1000
			}
			limit = parsed
		}
	}
	actionFilter := r.URL.Query().Get("action")
	res, err := al.List(limit, actionFilter)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, res)
}

func (s *service) getSyncDSAuditExport(w http.ResponseWriter, _ *http.Request) {
	al := s.auditTrail()
	if al == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	bs, err := al.ExportJSONL()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="audit-syncds.jsonl"`)
	_, _ = w.Write(bs)
}
