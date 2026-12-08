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
	"time"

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

func parseAuditQueryOptions(r *http.Request) security.AuditQueryOptions {
	qs := r.URL.Query()
	opts := security.AuditQueryOptions{
		Limit:  100,
		Action: qs.Get("action"),
		Role:   qs.Get("role"),
		Query:  qs.Get("q"),
	}
	if rawLimit := strings.TrimSpace(qs.Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			if parsed > 1000 {
				parsed = 1000
			}
			opts.Limit = parsed
		}
	}
	if rawFrom := strings.TrimSpace(qs.Get("from")); rawFrom != "" {
		if t, err := time.Parse(time.RFC3339, rawFrom); err == nil {
			opts.From = t
		} else if t, err := time.Parse("2006-01-02", rawFrom); err == nil {
			opts.From = t
		}
	}
	if rawTo := strings.TrimSpace(qs.Get("to")); rawTo != "" {
		if t, err := time.Parse(time.RFC3339, rawTo); err == nil {
			opts.To = t
		} else if t, err := time.Parse("2006-01-02", rawTo); err == nil {
			opts.To = t.Add(24*time.Hour - time.Nanosecond)
		}
	}
	return opts
}

func (s *service) getSyncDSAudit(w http.ResponseWriter, r *http.Request) {
	al := s.auditTrail()
	if al == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	res, err := al.ListFiltered(parseAuditQueryOptions(r))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, res)
}

func (s *service) getSyncDSAuditExport(w http.ResponseWriter, r *http.Request) {
	al := s.auditTrail()
	if al == nil {
		writeJSONError(w, http.StatusInternalServerError, http.ErrAbortHandler)
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "csv" {
		opts := parseAuditQueryOptions(r)
		opts.Limit = 1000
		bs, err := al.ExportCSV(opts)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="audit-syncds.csv"`)
		_, _ = w.Write(bs)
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
