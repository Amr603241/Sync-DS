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
