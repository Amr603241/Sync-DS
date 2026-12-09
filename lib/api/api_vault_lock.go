// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/locations"
)

type vaultTokenEntry struct {
	FolderID  string    `json:"folderID"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type vaultTokenManager struct {
	mu        sync.Mutex
	storePath string
	tokens    map[string]vaultTokenEntry
}

func newVaultTokenManager() *vaultTokenManager {
	store := ""
	if base := locations.GetBaseDir(locations.ConfigBaseDir); strings.TrimSpace(base) != "" {
		store = filepath.Join(base, "syncds-vault-tokens.json")
	}
	m := &vaultTokenManager{
		storePath: store,
		tokens:    make(map[string]vaultTokenEntry),
	}
	if store != "" {
		if raw, err := os.ReadFile(store); err == nil {
			var saved map[string]vaultTokenEntry
			if json.Unmarshal(raw, &saved) == nil && saved != nil {
				now := time.Now()
				for k, v := range saved {
					if now.Before(v.ExpiresAt) {
						m.tokens[k] = v
					}
				}
			}
		}
	}
	return m
}

func (m *vaultTokenManager) persistLocked() {
	if m.storePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(m.storePath), 0o700)
	if data, err := json.Marshal(m.tokens); err == nil {
		_ = os.WriteFile(m.storePath, data, 0o600)
	}
}

func (m *vaultTokenManager) Issue(folderID string, ttl time.Duration) (string, time.Time) {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	tok := hex.EncodeToString(buf)
	exp := time.Now().Add(ttl)

	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, v := range m.tokens {
		if now.After(v.ExpiresAt) {
			delete(m.tokens, k)
		}
	}
	m.tokens[tok] = vaultTokenEntry{FolderID: folderID, ExpiresAt: exp}
	m.persistLocked()
	return tok, exp
}

func (m *vaultTokenManager) Verify(token, folderID string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.tokens[token]
	if !ok {
		return false
	}
	if time.Now().After(entry.ExpiresAt) {
		delete(m.tokens, token)
		m.persistLocked()
		return false
	}
	return entry.FolderID == "" || entry.FolderID == folderID
}

func (m *vaultTokenManager) RevokeAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.tokens)
	m.persistLocked()
}

func (s *service) vaultTokens() *vaultTokenManager {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.vaultTokenMgr == nil {
		s.vaultTokenMgr = newVaultTokenManager()
	}
	return s.vaultTokenMgr
}

func (s *service) requireVaultUnlock(w http.ResponseWriter, r *http.Request, folderID string) bool {
	if folderID == "" {
		return true
	}
	folderCfg, ok := s.cfg.Folder(folderID)
	if !ok || !folderCfg.SensitiveVault {
		return true
	}
	if !s.cfg.GUI().HasQuickLockPIN() {
		return true
	}
	token := r.Header.Get("X-SyncDS-Vault-Token")
	if token == "" {
		token = r.URL.Query().Get("vaultToken")
	}
	if s.vaultTokens().Verify(token, folderID) {
		return true
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":   "vault_pin_required",
		"folder":  folderID,
		"message": "Admin PIN verification required for sensitive vault folder",
	})
	return false
}

func (s *service) postSyncDSVaultVerifyPIN(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("viewer role is read-only"))
		return
	}
	var req struct {
		PIN    string `json:"pin"`
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	guiCfg := s.cfg.GUI()
	if !guiCfg.HasQuickLockPIN() {
		writeJSONError(w, http.StatusBadRequest, errors.New("Quick Lock Admin PIN is not configured"))
		return
	}
	mgr := s.lockManager()
	if mgr.checkCooldown(w) {
		return
	}
	if err := guiCfg.CompareQuickLockPIN(req.PIN); err != nil {
		mgr.recordFailedAttempt()
		s.recordAudit("admin", roleAdmin, "vault_unlock", req.Folder, r.Method, "denied", "incorrect Admin PIN")
		writeJSONError(w, http.StatusUnauthorized, errors.New("incorrect Admin PIN"))
		return
	}
	tok, exp := s.vaultTokens().Issue(req.Folder, 5*time.Minute)
	s.recordAudit("admin", roleAdmin, "vault_unlock", req.Folder, r.Method, "ok", "vault token issued")
	sendJSON(w, map[string]any{
		"ok":         true,
		"vaultToken": tok,
		"expiresAt":  exp.UTC().Format(time.RFC3339),
	})
}

func (s *service) postSyncDSVaultLock(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("viewer role is read-only"))
		return
	}
	s.vaultTokens().RevokeAll()
	s.recordAudit("admin", roleAdmin, "vault_lock", "", r.Method, "ok", "all vault tokens revoked")
	sendJSON(w, map[string]any{"ok": true, "locked": true})
}
