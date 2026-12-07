// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/lib/config"
)

const (
	quickLockDBKey        = "syncds.gui.locked"
	quickLockRoleDBKey    = "syncds.gui.role"
	quickLockCookiePrefix = "syncds-lock-"
	roleAdmin             = "admin"
	roleViewer            = "viewer"
	maxLockFailedAttempts = 5
	lockCooldownDuration  = 30 * time.Second
	maxQuickLockSessions  = 1024
)

type quickLockCtxKeyType struct{}

var quickLockRoleCtxKey = quickLockCtxKeyType{}

func contextWithQuickLockRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, quickLockRoleCtxKey, role)
}

func requestRoleFromContext(ctx context.Context) string {
	if ctx == nil {
		return roleAdmin
	}
	if role, ok := ctx.Value(quickLockRoleCtxKey).(string); ok && role != "" {
		return role
	}
	return roleAdmin
}

func isViewerContext(ctx context.Context) bool {
	return requestRoleFromContext(ctx) == roleViewer
}

type quickLockSessionState struct {
	locked   bool
	role     string
	lastSeen time.Time
}

type quickLockManager struct {
	miscDB *db.Typed

	mu           sync.Mutex
	loaded       bool
	locked       bool
	role         string
	sessions     map[string]quickLockSessionState
	failedCount  int
	cooldownTill time.Time
}

type quickLockStatusResponse struct {
	Locked              bool   `json:"locked"`
	Role                string `json:"role"`
	PINConfigured       bool   `json:"pinConfigured"`
	ViewerPINConfigured bool   `json:"viewerPinConfigured"`
	PasswordAuthEnabled bool   `json:"passwordAuthEnabled"`
	AutoLockMinutes     int    `json:"autoLockMinutes"`
	RetryAfterSeconds   int    `json:"retryAfterSeconds,omitempty"`
}

type quickUnlockRequest struct {
	PIN string `json:"pin"`
}

type quickLockResetPINRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	NewPIN   string `json:"newPin,omitempty"`
}

type quickLockPinUpdateRequest struct {
	CurrentPIN      string `json:"currentPin"`
	NewPIN          string `json:"newPin"`
	ViewerPIN       string `json:"viewerPin,omitempty"`
	AutoLockMinutes *int   `json:"autoLockMinutes,omitempty"`
}

func (s *service) lockManager() *quickLockManager {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.lockMgr == nil {
		s.lockMgr = &quickLockManager{
			miscDB:   s.miscDB,
			role:     roleAdmin,
			sessions: make(map[string]quickLockSessionState),
		}
	}
	return s.lockMgr
}

func (m *quickLockManager) loadLocked() {
	if m.sessions == nil {
		m.sessions = make(map[string]quickLockSessionState)
	}
	if m.loaded {
		return
	}
	m.loaded = true
	m.role = roleAdmin
	if m.miscDB != nil {
		if val, ok, err := m.miscDB.Bool(quickLockDBKey); err == nil && ok {
			m.locked = val
		}
		if rVal, ok, err := m.miscDB.String(quickLockRoleDBKey); err == nil && ok && (rVal == roleViewer || rVal == roleAdmin) {
			m.role = rVal
		}
	}
}

func newLockSessionToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *service) lockSessionKey(r *http.Request, guiCfg config.GUIConfiguration) (key string, isCookied bool) {
	if r == nil {
		return "", false
	}
	if hasValidAPIKeyHeader(r, guiCfg) {
		return "apikey", true
	}
	shortID := s.id.Short().String()
	if c, err := r.Cookie("sessionid-" + shortID); err == nil && strings.TrimSpace(c.Value) != "" {
		return "sess:" + c.Value, true
	}
	if c, err := r.Cookie(quickLockCookiePrefix + shortID); err == nil && strings.TrimSpace(c.Value) != "" {
		return "lock:" + c.Value, true
	}
	return "", false
}

func (s *service) ensureLockSessionCookie(w http.ResponseWriter, r *http.Request, guiCfg config.GUIConfiguration) (key string, minted bool) {
	key, isCookied := s.lockSessionKey(r, guiCfg)
	if isCookied || w == nil {
		return key, false
	}
	token := newLockSessionToken()
	http.SetCookie(w, &http.Cookie{
		Name:     quickLockCookiePrefix + s.id.Short().String(),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   guiCfg.UseTLS() || (r != nil && r.TLS != nil),
	})
	return "lock:" + token, true
}

func (m *quickLockManager) pruneSessionsLocked() {
	if len(m.sessions) < maxQuickLockSessions {
		return
	}
	var oldestKey string
	var oldestTime time.Time
	for k, st := range m.sessions {
		if oldestKey == "" || st.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = st.lastSeen
		}
	}
	if oldestKey != "" {
		delete(m.sessions, oldestKey)
	}
}

func (m *quickLockManager) setSessionState(sessKey string, updateFallback bool, val bool, role string) {
	if role != roleViewer {
		role = roleAdmin
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()
	if sessKey != "" && sessKey != "apikey" {
		m.pruneSessionsLocked()
		m.sessions[sessKey] = quickLockSessionState{
			locked:   val,
			role:     role,
			lastSeen: time.Now(),
		}
	}
	if updateFallback || sessKey == "" || sessKey == "default" {
		m.locked = val
		m.role = role
		if m.miscDB != nil {
			_ = m.miscDB.PutBool(quickLockDBKey, val)
			_ = m.miscDB.PutString(quickLockRoleDBKey, role)
		}
	}
	if !val {
		m.failedCount = 0
		m.cooldownTill = time.Time{}
	}
}

func (m *quickLockManager) setLockedWithRole(val bool, role string) {
	m.setSessionState("", true, val, role)
}

func (m *quickLockManager) stateForKeyLocked(sessKey string, guiCfg config.GUIConfiguration) (locked bool, role string) {
	m.loadLocked()
	if !guiCfg.HasQuickLockPIN() {
		return false, roleAdmin
	}
	if sessKey == "apikey" {
		return false, roleAdmin
	}
	if sessKey != "" {
		if st, ok := m.sessions[sessKey]; ok {
			r := st.role
			if !guiCfg.HasViewerLockPIN() || r == "" {
				r = roleAdmin
			}
			return st.locked, r
		}
	}
	r := m.role
	if !guiCfg.HasViewerLockPIN() || r == "" {
		r = roleAdmin
	}
	return m.locked, r
}

func (m *quickLockManager) isLockedForKey(sessKey string, guiCfg config.GUIConfiguration) bool {
	if !guiCfg.HasQuickLockPIN() {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	locked, _ := m.stateForKeyLocked(sessKey, guiCfg)
	return locked
}

func (m *quickLockManager) roleForKey(sessKey string, guiCfg config.GUIConfiguration) string {
	if !guiCfg.HasQuickLockPIN() || !guiCfg.HasViewerLockPIN() {
		return roleAdmin
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, role := m.stateForKeyLocked(sessKey, guiCfg)
	return role
}

func (m *quickLockManager) isLocked(guiCfg config.GUIConfiguration) bool {
	return m.isLockedForKey("", guiCfg)
}

func (m *quickLockManager) currentRole(guiCfg config.GUIConfiguration) string {
	return m.roleForKey("", guiCfg)
}

func (m *quickLockManager) statusForKey(sessKey string, guiCfg config.GUIConfiguration) quickLockStatusResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	locked, activeRole := m.stateForKeyLocked(sessKey, guiCfg)
	retryAfter := 0
	if !m.cooldownTill.IsZero() && time.Now().Before(m.cooldownTill) {
		retryAfter = int(time.Until(m.cooldownTill).Seconds()) + 1
	}
	return quickLockStatusResponse{
		Locked:              locked,
		Role:                activeRole,
		PINConfigured:       guiCfg.HasQuickLockPIN(),
		ViewerPINConfigured: guiCfg.HasViewerLockPIN(),
		PasswordAuthEnabled: guiCfg.IsAuthEnabled(),
		AutoLockMinutes:     guiCfg.AutoLockMinutes,
		RetryAfterSeconds:   retryAfter,
	}
}

func (m *quickLockManager) status(guiCfg config.GUIConfiguration) quickLockStatusResponse {
	return m.statusForKey("", guiCfg)
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func quickLockMiddleware(s *service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/noauth/health" || r.URL.Path == "/rest/noauth/lock" || r.URL.Path == "/rest/noauth/auth/password" || r.URL.Path == "/rest/noauth/auth/logout" {
			next.ServeHTTP(w, r)
			return
		}
		guiCfg := s.cfg.GUI()
		mgr := s.lockManager()
		sessKey, _ := s.lockSessionKey(r, guiCfg)
		isUnlockEndpoint := r.URL.Path == "/rest/noauth/unlock" || r.URL.Path == "/rest/noauth/unlock/reset-pin"
		if !isUnlockEndpoint && mgr.isLockedForKey(sessKey, guiCfg) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusLocked)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"locked": true,
				"error":  "GUI session is locked; enter Quick Lock PIN to unlock",
			})
			return
		}
		role := mgr.roleForKey(sessKey, guiCfg)
		if role == roleViewer && (isMutatingMethod(r.Method) || strings.HasPrefix(r.URL.Path, "/rest/debug")) && !isUnlockEndpoint {
			s.recordAudit("viewer", roleViewer, "rbac_denied", r.URL.Path, r.Method, "denied", "read-only viewer role attempted privileged request")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"readOnly": true,
				"role":     roleViewer,
				"error":    "Viewer role is read-only; unlock with Admin PIN to modify settings",
			})
			return
		}
		if isMutatingMethod(r.Method) && r.URL.Path != "/rest/system/ping" && !isUnlockEndpoint {
			s.recordAudit("local-gui", role, "api_mutation", r.URL.Path, r.Method, "ok", r.URL.RawQuery)
		}
		r = r.WithContext(contextWithQuickLockRole(r.Context(), role))
		next.ServeHTTP(w, r)
	})
}

func (s *service) getNoAuthLockStatus(w http.ResponseWriter, r *http.Request) {
	guiCfg := s.cfg.GUI()
	sessKey, _ := s.lockSessionKey(r, guiCfg)
	sendJSON(w, s.lockManager().statusForKey(sessKey, guiCfg))
}

func (s *service) postSystemLock(w http.ResponseWriter, r *http.Request) {
	guiCfg := s.cfg.GUI()
	if !guiCfg.HasQuickLockPIN() {
		writeJSONError(w, http.StatusBadRequest, errors.New("configure a Quick Lock PIN before locking the session"))
		return
	}
	sessKey, minted := s.ensureLockSessionCookie(w, r, guiCfg)
	s.lockManager().setSessionState(sessKey, minted, true, roleAdmin)
	s.recordAudit("local-gui", roleAdmin, "lock", "/rest/system/lock", http.MethodPost, "ok", "session locked")
	sendJSON(w, s.lockManager().statusForKey(sessKey, guiCfg))
}

func (m *quickLockManager) checkCooldown(w http.ResponseWriter) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.cooldownTill.IsZero() && time.Now().Before(m.cooldownTill) {
		remaining := int(time.Until(m.cooldownTill).Seconds()) + 1
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":             "too many failed unlock attempts; please wait",
			"retryAfterSeconds": remaining,
		})
		return true
	}
	return false
}

func (m *quickLockManager) recordFailedAttempt() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failedCount++
	if m.failedCount >= maxLockFailedAttempts {
		m.cooldownTill = time.Now().Add(lockCooldownDuration)
		m.failedCount = 0
	}
}

func (s *service) postNoAuthUnlock(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req quickUnlockRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	mgr := s.lockManager()
	if mgr.checkCooldown(w) {
		return
	}

	antiBruteForceSleep()

	guiCfg := s.cfg.GUI()
	if !guiCfg.HasQuickLockPIN() {
		sessKey, minted := s.ensureLockSessionCookie(w, r, guiCfg)
		mgr.setSessionState(sessKey, minted, false, roleAdmin)
		sendJSON(w, mgr.statusForKey(sessKey, guiCfg))
		return
	}

	if err := guiCfg.CompareQuickLockPIN(req.PIN); err == nil {
		sessKey, minted := s.ensureLockSessionCookie(w, r, guiCfg)
		mgr.setSessionState(sessKey, minted, false, roleAdmin)
		s.recordAudit("admin", roleAdmin, "unlock", "/rest/noauth/unlock", http.MethodPost, "ok", "unlocked with Admin PIN")
		sendJSON(w, mgr.statusForKey(sessKey, guiCfg))
		return
	}

	if guiCfg.HasViewerLockPIN() {
		if err := guiCfg.CompareViewerLockPIN(req.PIN); err == nil {
			sessKey, minted := s.ensureLockSessionCookie(w, r, guiCfg)
			mgr.setSessionState(sessKey, minted, false, roleViewer)
			s.recordAudit("viewer", roleViewer, "unlock", "/rest/noauth/unlock", http.MethodPost, "ok", "unlocked with read-only Viewer PIN")
			sendJSON(w, mgr.statusForKey(sessKey, guiCfg))
			return
		}
	}

	mgr.recordFailedAttempt()
	s.recordAudit("anonymous", "unknown", "unlock", "/rest/noauth/unlock", http.MethodPost, "denied", "incorrect PIN attempt")
	writeJSONError(w, http.StatusUnauthorized, errors.New("incorrect Quick Lock PIN"))
}

// postNoAuthUnlockResetPIN recovers a forgotten Quick Lock PIN by verifying the master GUI credentials.
func (s *service) postNoAuthUnlockResetPIN(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req quickLockResetPINRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	mgr := s.lockManager()
	if mgr.checkCooldown(w) {
		return
	}

	guiCfg := s.cfg.GUI()
	if !guiCfg.IsAuthEnabled() {
		writeJSONError(w, http.StatusBadRequest, errors.New("GUI password authentication is not configured; reset Quick Lock PIN on host via 'sync-ds reset-auth --clear-pin'"))
		return
	}

	newPIN := strings.TrimSpace(req.NewPIN)
	if newPIN != "" && len(newPIN) < 4 {
		writeJSONError(w, http.StatusBadRequest, errors.New("Quick Lock PIN must be at least 4 characters"))
		return
	}

	antiBruteForceSleep()

	if !auth(req.Username, req.Password, guiCfg, s.cfg.LDAP()) {
		mgr.recordFailedAttempt()
		s.recordAudit("anonymous", "unknown", "unlock_pin_reset", "/rest/noauth/unlock/reset-pin", http.MethodPost, "denied", "invalid GUI credentials during PIN recovery")
		writeJSONError(w, http.StatusUnauthorized, errors.New("incorrect GUI user name or password"))
		return
	}

	var hashErr error
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		if err := cfg.GUI.SetQuickLockPIN(newPIN); err != nil {
			hashErr = err
			return
		}
		if newPIN == "" {
			_ = cfg.GUI.SetViewerLockPIN("")
		}
	})
	if hashErr != nil {
		writeJSONError(w, http.StatusBadRequest, hashErr)
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	if err := s.cfg.Save(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}

	sessKey, minted := s.ensureLockSessionCookie(w, r, s.cfg.GUI())
	mgr.setSessionState(sessKey, minted, false, roleAdmin)
	s.recordAudit("admin", roleAdmin, "unlock_pin_reset", "/rest/noauth/unlock/reset-pin", http.MethodPost, "ok", "reset Quick Lock PIN using master GUI password")
	sendJSON(w, mgr.statusForKey(sessKey, s.cfg.GUI()))
}

func (s *service) postSystemLockPIN(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req quickLockPinUpdateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	curGUI := s.cfg.GUI()
	if curGUI.HasQuickLockPIN() {
		if err := curGUI.CompareQuickLockPIN(req.CurrentPIN); err != nil {
			antiBruteForceSleep()
			writeJSONError(w, http.StatusUnauthorized, errors.New("current PIN is incorrect"))
			return
		}
	}

	if req.NewPIN != "" && req.NewPIN != "__KEEP__" && len(req.NewPIN) < 4 {
		writeJSONError(w, http.StatusBadRequest, errors.New("Quick Lock PIN must be at least 4 characters"))
		return
	}
	if req.ViewerPIN != "" && req.ViewerPIN != "__KEEP__" && len(req.ViewerPIN) < 4 {
		writeJSONError(w, http.StatusBadRequest, errors.New("Viewer PIN must be at least 4 characters"))
		return
	}

	var hashErr error
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		if req.NewPIN != "__KEEP__" {
			if err := cfg.GUI.SetQuickLockPIN(req.NewPIN); err != nil {
				hashErr = err
				return
			}
			if req.NewPIN == "" {
				s.lockManager().setLockedWithRole(false, roleAdmin)
			}
		}
		if req.ViewerPIN != "__KEEP__" {
			if err := cfg.GUI.SetViewerLockPIN(req.ViewerPIN); err != nil {
				hashErr = err
				return
			}
		}
		if req.AutoLockMinutes != nil {
			mins := *req.AutoLockMinutes
			if mins < 0 {
				mins = 0
			}
			cfg.GUI.AutoLockMinutes = mins
		}
	})
	if hashErr != nil {
		writeJSONError(w, http.StatusBadRequest, hashErr)
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	if err := s.cfg.Save(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	s.maybeCreateAutoSnapshot()
	s.recordAudit("admin", roleAdmin, "pin_policy_update", "/rest/system/lock/pin", http.MethodPost, "ok", "updated lock/viewer PIN policy")
	sendJSON(w, s.lockManager().status(s.cfg.GUI()))
}
