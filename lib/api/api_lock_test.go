// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQuickLockPINAndMiddleware(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := newTestBackupService(t)

	// 1. Locking without a PIN configured fails cleanly
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/lock", bytes.NewBufferString(`{}`))
	srv.postSystemLock(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when no PIN set, got %d", rec.Code)
	}

	// 2. Configure PIN & auto-lock minutes
	mins := 10
	body, _ := json.Marshal(quickLockPinUpdateRequest{NewPIN: "2580", AutoLockMinutes: &mins})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/lock/pin", bytes.NewReader(body))
	srv.postSystemLockPIN(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("set PIN failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Support bundle redaction hides QuickLockPINHash
	if redacted := getRedactedConfig(srv); redacted.GUI.QuickLockPINHash != "REDACTED" {
		t.Fatalf("expected REDACTED PIN hash, got %q", redacted.GUI.QuickLockPINHash)
	}

	// 4. Lock session -> protected endpoints return 423 Locked, /rest/noauth/lock stays accessible
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/lock", bytes.NewBufferString(`{}`))
	srv.postSystemLock(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("lock failed: %d", rec.Code)
	}

	protected := quickLockMiddleware(srv, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/status", nil)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked on protected endpoint, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/noauth/lock", nil)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /rest/noauth/lock, got %d", rec.Code)
	}

	// 5. Wrong PIN fails 401; 5th wrong PIN triggers 429 cooldown
	for i := 0; i < maxLockFailedAttempts; i++ {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"0000"}`))
		srv.postNoAuthUnlock(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i, rec.Code)
		}
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"2580"}`))
	srv.postNoAuthUnlock(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 cooldown after max attempts, got %d", rec.Code)
	}

	// 6. Direct unlock after clearing cooldown unlocks cleanly
	srv.lockManager().mu.Lock()
	srv.lockManager().cooldownTill = srv.lockManager().cooldownTill.Add(-lockCooldownDuration * 2)
	srv.lockManager().mu.Unlock()

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"2580"}`))
	srv.postNoAuthUnlock(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid unlock failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/status", nil)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after unlock, got %d", rec.Code)
	}
}

func TestViewerPINRBACAndAuditTrail(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := newTestBackupService(t)

	// Configure Admin PIN (2580) + Viewer PIN (1357)
	body, _ := json.Marshal(quickLockPinUpdateRequest{NewPIN: "2580", ViewerPIN: "1357"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/lock/pin", bytes.NewReader(body))
	srv.postSystemLockPIN(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("configure PINs failed: %d %s", rec.Code, rec.Body.String())
	}

	if redacted := getRedactedConfig(srv); redacted.GUI.ViewerLockPINHash != "REDACTED" {
		t.Fatalf("expected REDACTED ViewerLockPINHash, got %q", redacted.GUI.ViewerLockPINHash)
	}

	// Lock, then unlock with Viewer PIN -> role becomes "viewer"
	rec = httptest.NewRecorder()
	srv.postSystemLock(rec, httptest.NewRequest(http.MethodPost, "/rest/system/lock", bytes.NewBufferString(`{}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("lock failed: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.postNoAuthUnlock(rec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"1357"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer unlock failed: %d %s", rec.Code, rec.Body.String())
	}
	var st quickLockStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Role != roleViewer || st.Locked || !st.ViewerPINConfigured {
		t.Fatalf("unexpected viewer status: %+v", st)
	}

	protected := quickLockMiddleware(srv, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// GET allowed in viewer mode
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/system/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected GET 200 in viewer mode, got %d", rec.Code)
	}

	// POST/PUT/PATCH/DELETE blocked with 403 Forbidden and logged to audit trail
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec = httptest.NewRecorder()
		protected.ServeHTTP(rec, httptest.NewRequest(method, "/rest/system/restart", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for %s in viewer mode, got %d", method, rec.Code)
		}
	}

	// Elevate back via /rest/noauth/unlock with Admin PIN -> role becomes "admin"
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"2580"}`)))
	// Note: protected wrapper calls inner mux; invoke postNoAuthUnlock directly then check POST allowed
	rec = httptest.NewRecorder()
	srv.postNoAuthUnlock(rec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"2580"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin re-unlock failed: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rest/system/restart", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected POST 200 after admin unlock, got %d", rec.Code)
	}

	// Verify audit trail captured denied entries cleanly and chain is intact
	rec = httptest.NewRecorder()
	srv.getSyncDSAudit(rec, httptest.NewRequest(http.MethodGet, "/rest/syncds/audit?limit=20", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("getSyncDSAudit failed: %d %s", rec.Code, rec.Body.String())
	}
	var auditResp struct {
		ChainValid bool `json:"chainValid"`
		Entries    []struct {
			Action  string `json:"action"`
			Outcome string `json:"outcome"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &auditResp); err != nil {
		t.Fatalf("unmarshal audit response: %v", err)
	}
	if !auditResp.ChainValid {
		t.Fatalf("expected ChainValid=true, got false: %s", rec.Body.String())
	}
	var sawDenied bool
	for _, e := range auditResp.Entries {
		if e.Action == "rbac_denied" && e.Outcome == "denied" {
			sawDenied = true
			break
		}
	}
	if !sawDenied {
		t.Fatalf("expected rbac_denied audit entry, got: %s", rec.Body.String())
	}
}
