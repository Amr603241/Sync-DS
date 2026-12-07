// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/julienschmidt/httprouter"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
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

func TestViewerConfigRedactsSecretsAndSessionIsolation(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)

	peerID := protocol.NewDeviceID(sha256.New().Sum([]byte("viewer-redact-peer")))
	waiter, err := w.Modify(func(cfg *config.Configuration) {
		cfg.GUI.APIKey = "super-secret-api-key-999"
		cfg.GUI.User = "admin-user"
		_ = cfg.GUI.SetPassword("super-secret-gui-pass")
		_ = cfg.GUI.SetQuickLockPIN("2580")
		_ = cfg.GUI.SetViewerLockPIN("1357")
		cfg.Options.ScheduledBackupPassphrase = "super-secret-backup-pass"
		cfg.Folders = []config.FolderConfiguration{
			{
				ID:   "sec-folder",
				Path: t.TempDir(),
				Devices: []config.FolderDeviceConfiguration{
					{DeviceID: peerID, EncryptionPassword: "super-secret-e2ee-password"},
				},
			},
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter.Wait()

	// Build config routes wrapped in quickLockMiddleware
	cfgMux := &configMuxBuilder{Router: httprouter.New(), cfg: w, id: srv.id}
	cfgMux.registerConfig("/rest/config")
	cfgMux.registerConfigDeprecated("/rest/system/config")
	cfgMux.registerFolders("/rest/config/folders")
	cfgMux.registerFolder("/rest/config/folders/:id")
	cfgMux.registerDefaultFolder("/rest/config/defaults/folder")
	cfgMux.registerOptions("/rest/config/options")
	cfgMux.registerGUI("/rest/config/gui")
	handler := quickLockMiddleware(srv, cfgMux)

	// Unlock Viewer session with distinct session cookie
	unlockRec := httptest.NewRecorder()
	srv.postNoAuthUnlock(unlockRec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"1357"}`)))
	if unlockRec.Code != http.StatusOK {
		t.Fatalf("viewer unlock failed: %d", unlockRec.Code)
	}
	viewerCookies := unlockRec.Result().Cookies()

	// Unlock Admin session with distinct session cookie -> must NOT elevate Viewer's cookie!
	adminRec := httptest.NewRecorder()
	srv.postNoAuthUnlock(adminRec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"2580"}`)))
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin unlock failed: %d", adminRec.Code)
	}
	adminCookies := adminRec.Result().Cookies()
	if len(viewerCookies) == 0 || len(adminCookies) == 0 {
		t.Fatal("expected quickLock unlock to issue distinct per-session HttpOnly cookies")
	}

	secrets := []string{
		"super-secret-api-key-999",
		"super-secret-gui-pass",
		"super-secret-backup-pass",
		"super-secret-e2ee-password",
	}

	for _, ep := range []string{
		"/rest/config",
		"/rest/system/config",
		"/rest/config/gui",
		"/rest/config/options",
		"/rest/config/folders",
		"/rest/config/folders/sec-folder",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, ep, nil)
		for _, c := range viewerCookies {
			req.AddCookie(c)
		}
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s failed: %d", ep, rec.Code)
		}
		bodyStr := rec.Body.String()
		for _, sec := range secrets {
			if strings.Contains(bodyStr, sec) {
				t.Fatalf("Viewer GET %s leaked secret %q!", ep, sec)
			}
		}
	}

	// Verify Viewer session is still blocked on mutations even after Admin unlocked another session
	mutReq := httptest.NewRequest(http.MethodPut, "/rest/config/options", bytes.NewBufferString(`{}`))
	for _, c := range viewerCookies {
		mutReq.AddCookie(c)
	}
	mutRec := httptest.NewRecorder()
	handler.ServeHTTP(mutRec, mutReq)
	if mutRec.Code != http.StatusForbidden {
		t.Fatalf("expected Viewer session to remain read-only (403), got %d", mutRec.Code)
	}
}

func TestNoAuthUnlockAndLogoutRequireAuthAndCSRF(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)
	guiCfg := w.GUI()

	// CSRF must NOT be bypassed for /rest/noauth/unlock or /rest/noauth/auth/logout
	csrf := newCsrfManager("TESTID", "/rest", guiCfg, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), srv.miscDB)

	for _, path := range []string{"/rest/noauth/unlock", "/rest/noauth/auth/logout"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{}`))
		csrf.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected CSRF 403 on %s without token, got %d", path, rec.Code)
		}
	}

	// Auth middleware must NOT exempt /rest/noauth/unlock, /rest/noauth/unlock/reset-pin, or /rest/noauth/auth/logout
	for _, p := range []string{"/rest/noauth/unlock", "/rest/noauth/unlock/reset-pin", "/rest/noauth/auth/logout"} {
		if isNoAuthPath(p, false) {
			t.Fatalf("expected %s not to be treated as unauthenticated path", p)
		}
	}
}

func TestUnlockResetPINWithMasterPassword(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)

	// Configure PIN without GUI password -> reset-pin must fail with 400
	setupBody, _ := json.Marshal(quickLockPinUpdateRequest{NewPIN: "2580", ViewerPIN: "1357"})
	rec := httptest.NewRecorder()
	srv.postSystemLockPIN(rec, httptest.NewRequest(http.MethodPost, "/rest/system/lock/pin", bytes.NewReader(setupBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup PIN failed: %d", rec.Code)
	}

	// Lock session
	lockRec := httptest.NewRecorder()
	srv.postSystemLock(lockRec, httptest.NewRequest(http.MethodPost, "/rest/system/lock", nil))
	if lockRec.Code != http.StatusOK {
		t.Fatalf("lock failed: %d", lockRec.Code)
	}

	// Attempt reset-pin when GUI password is not configured -> 400
	resetReqBody, _ := json.Marshal(quickLockResetPINRequest{Username: "admin", Password: "secret"})
	rec = httptest.NewRecorder()
	srv.postNoAuthUnlockResetPIN(rec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock/reset-pin", bytes.NewReader(resetReqBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without GUI password auth, got %d", rec.Code)
	}

	// Configure GUI username & password
	waiter, err := w.Modify(func(cfg *config.Configuration) {
		cfg.GUI.User = "admin"
		if err := cfg.GUI.SetPassword("MasterPass!2026"); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter.Wait()

	// Check status includes passwordAuthEnabled=true
	statusRec := httptest.NewRecorder()
	srv.getNoAuthLockStatus(statusRec, httptest.NewRequest(http.MethodGet, "/rest/noauth/lock", nil))
	var stResp quickLockStatusResponse
	if err := json.Unmarshal(statusRec.Body.Bytes(), &stResp); err != nil {
		t.Fatal(err)
	}
	if !stResp.PasswordAuthEnabled {
		t.Fatal("expected passwordAuthEnabled=true")
	}

	// Wrong password -> 401
	badBody, _ := json.Marshal(quickLockResetPINRequest{Username: "admin", Password: "wrong"})
	rec = httptest.NewRecorder()
	srv.postNoAuthUnlockResetPIN(rec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock/reset-pin", bytes.NewReader(badBody)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", rec.Code)
	}

	// Valid password with short newPin -> 400
	shortBody, _ := json.Marshal(quickLockResetPINRequest{Username: "admin", Password: "MasterPass!2026", NewPIN: "12"})
	rec = httptest.NewRecorder()
	srv.postNoAuthUnlockResetPIN(rec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock/reset-pin", bytes.NewReader(shortBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on short newPin, got %d", rec.Code)
	}

	// Valid password clearing PINs -> 200 unlocked as admin
	goodBody, _ := json.Marshal(quickLockResetPINRequest{Username: "admin", Password: "MasterPass!2026", NewPIN: ""})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock/reset-pin", bytes.NewReader(goodBody))
	for _, c := range lockRec.Result().Cookies() {
		req.AddCookie(c)
	}
	srv.postNoAuthUnlockResetPIN(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid reset-pin, got %d: %s", rec.Code, rec.Body.String())
	}
	var after quickLockStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if after.Locked || after.PINConfigured || after.ViewerPINConfigured || after.Role != roleAdmin {
		t.Fatalf("expected unlocked admin with cleared PINs, got %+v", after)
	}
}

func TestPhase2SecurityHardening(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)

	// 1. MED-01: __KEEP__ on newPin MUST still validate currentPin when PIN is configured
	body, _ := json.Marshal(quickLockPinUpdateRequest{NewPIN: "2580", ViewerPIN: "1357"})
	rec := httptest.NewRecorder()
	srv.postSystemLockPIN(rec, httptest.NewRequest(http.MethodPost, "/rest/system/lock/pin", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup PIN failed: %d", rec.Code)
	}

	keepReq, _ := json.Marshal(quickLockPinUpdateRequest{CurrentPIN: "wrong", NewPIN: "__KEEP__", ViewerPIN: "9999"})
	rec = httptest.NewRecorder()
	srv.postSystemLockPIN(rec, httptest.NewRequest(http.MethodPost, "/rest/system/lock/pin", bytes.NewReader(keepReq)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("MED-01: expected 401 when CurrentPIN wrong with NewPIN=__KEEP__, got %d", rec.Code)
	}

	// 2. MED-03: folder/open MUST reject regular file targets and UNC paths
	tempFile := t.TempDir() + string('\\') + "payload.bat"
	waiter, err := w.Modify(func(cfg *config.Configuration) {
		cfg.Folders = append(cfg.Folders,
			config.FolderConfiguration{ID: "file-folder", Path: tempFile},
			config.FolderConfiguration{ID: "unc-folder", Path: `\\attacker.example\share`},
		)
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter.Wait()
	srv.openFolderFn = func(string) error { return nil }
	for _, fid := range []string{"file-folder", "unc-folder"} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/open", bytes.NewBufferString(`{"folderId":"`+fid+`"}`))
		req.RemoteAddr = "127.0.0.1:50000"
		srv.postSyncDSFolderOpen(rec, req)
		if rec.Code == http.StatusOK {
			t.Fatalf("MED-03: expected folder/open to reject %s, got 200 OK", fid)
		}
	}

	// 3. MED-05: Security headers (CSP + Referrer-Policy)
	secHandler := corsMiddleware(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusOK)
	}), false, false)
	rec = httptest.NewRecorder()
	secHandler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("Referrer-Policy") == "" {
		t.Fatalf("MED-05: missing CSP or Referrer-Policy header: %v", rec.Header())
	}

	// 4. HIGH-06: /rest/debug/* requires CSRF, Admin role, and explicit enable
	csrf := newCsrfManager("TESTID", "/rest", w.GUI(), http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusOK)
	}), srv.miscDB)
	rec = httptest.NewRecorder()
	csrf.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rest/debug/support", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("HIGH-06: expected CSRF 403 on /rest/debug/support without token, got %d", rec.Code)
	}

	// Disable debugging -> handleDebugRequest returns 403/404 even when reached
	rec = httptest.NewRecorder()
	srv.handleDebugGuarded(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusOK) })(rec, httptest.NewRequest(http.MethodGet, "/rest/debug/heapprof", nil))
	if rec.Code == http.StatusOK {
		t.Fatal("HIGH-06: expected debug handler blocked when debug mode not explicitly enabled")
	}

	// Viewer PIN must NOT access /rest/debug/support
	unlockRec := httptest.NewRecorder()
	srv.postNoAuthUnlock(unlockRec, httptest.NewRequest(http.MethodPost, "/rest/noauth/unlock", bytes.NewBufferString(`{"pin":"1357"}`)))
	dbgMW := quickLockMiddleware(srv, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusOK) }))
	dbgReq := httptest.NewRequest(http.MethodGet, "/rest/debug/support", nil)
	for _, c := range unlockRec.Result().Cookies() {
		dbgReq.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	dbgMW.ServeHTTP(rec, dbgReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("HIGH-06: expected Viewer role to receive 403 on /rest/debug/support, got %d", rec.Code)
	}
}
