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
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/lib/config"
)

const (
	quickLockDBKey        = "syncds.gui.locked"
	maxLockFailedAttempts = 5
	lockCooldownDuration  = 30 * time.Second
)

type quickLockManager struct {
	miscDB *db.Typed

	mu           sync.Mutex
	loaded       bool
	locked       bool
	failedCount  int
	cooldownTill time.Time
}

type quickLockStatusResponse struct {
	Locked            bool `json:"locked"`
	PINConfigured     bool `json:"pinConfigured"`
	AutoLockMinutes   int  `json:"autoLockMinutes"`
	RetryAfterSeconds int  `json:"retryAfterSeconds,omitempty"`
}

type quickUnlockRequest struct {
	PIN string `json:"pin"`
}

type quickLockPinUpdateRequest struct {
	CurrentPIN      string `json:"currentPin"`
	NewPIN          string `json:"newPin"`
	AutoLockMinutes *int   `json:"autoLockMinutes,omitempty"`
}

func (s *service) lockManager() *quickLockManager {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.lockMgr == nil {
		s.lockMgr = &quickLockManager{miscDB: s.miscDB}
	}
	return s.lockMgr
}

func (m *quickLockManager) loadLocked() {
	if m.loaded {
		return
	}
	m.loaded = true
	if m.miscDB != nil {
		if val, ok, err := m.miscDB.Bool(quickLockDBKey); err == nil && ok {
			m.locked = val
		}
	}
}

func (m *quickLockManager) setLocked(val bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loaded = true
	m.locked = val
	if !val {
		m.failedCount = 0
		m.cooldownTill = time.Time{}
	}
	if m.miscDB != nil {
		_ = m.miscDB.PutBool(quickLockDBKey, val)
	}
}

func (m *quickLockManager) isLocked(guiCfg config.GUIConfiguration) bool {
	if !guiCfg.HasQuickLockPIN() {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()
	return m.locked
}

func (m *quickLockManager) status(guiCfg config.GUIConfiguration) quickLockStatusResponse {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked()

	locked := guiCfg.HasQuickLockPIN() && m.locked
	retryAfter := 0
	if !m.cooldownTill.IsZero() && time.Now().Before(m.cooldownTill) {
		retryAfter = int(time.Until(m.cooldownTill).Seconds()) + 1
	}
	return quickLockStatusResponse{
		Locked:            locked,
		PINConfigured:     guiCfg.HasQuickLockPIN(),
		AutoLockMinutes:   guiCfg.AutoLockMinutes,
		RetryAfterSeconds: retryAfter,
	}
}

func quickLockMiddleware(s *service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/rest/noauth/") {
			next.ServeHTTP(w, r)
			return
		}
		if s.lockManager().isLocked(s.cfg.GUI()) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusLocked)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"locked": true,
				"error":  "GUI session is locked; enter Quick Lock PIN to unlock",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *service) getNoAuthLockStatus(w http.ResponseWriter, _ *http.Request) {
	sendJSON(w, s.lockManager().status(s.cfg.GUI()))
}

func (s *service) postSystemLock(w http.ResponseWriter, _ *http.Request) {
	guiCfg := s.cfg.GUI()
	if !guiCfg.HasQuickLockPIN() {
		writeJSONError(w, http.StatusBadRequest, errors.New("configure a Quick Lock PIN before locking the session"))
		return
	}
	s.lockManager().setLocked(true)
	sendJSON(w, s.lockManager().status(s.cfg.GUI()))
}

func (s *service) postNoAuthUnlock(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req quickUnlockRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	mgr := s.lockManager()
	mgr.mu.Lock()
	if !mgr.cooldownTill.IsZero() && time.Now().Before(mgr.cooldownTill) {
		remaining := int(time.Until(mgr.cooldownTill).Seconds()) + 1
		mgr.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":             "too many failed PIN attempts; please wait",
			"retryAfterSeconds": remaining,
		})
		return
	}
	mgr.mu.Unlock()

	antiBruteForceSleep()

	guiCfg := s.cfg.GUI()
	if !guiCfg.HasQuickLockPIN() {
		mgr.setLocked(false)
		sendJSON(w, mgr.status(guiCfg))
		return
	}

	if err := guiCfg.CompareQuickLockPIN(req.PIN); err != nil {
		mgr.mu.Lock()
		mgr.failedCount++
		if mgr.failedCount >= maxLockFailedAttempts {
			mgr.cooldownTill = time.Now().Add(lockCooldownDuration)
			mgr.failedCount = 0
		}
		mgr.mu.Unlock()
		writeJSONError(w, http.StatusUnauthorized, errors.New("incorrect Quick Lock PIN"))
		return
	}

	mgr.setLocked(false)
	sendJSON(w, mgr.status(guiCfg))
}

func (s *service) postSystemLockPIN(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req quickLockPinUpdateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	curGUI := s.cfg.GUI()
	if curGUI.HasQuickLockPIN() && req.NewPIN != "__KEEP__" {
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

	var hashErr error
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		if req.NewPIN != "__KEEP__" {
			if err := cfg.GUI.SetQuickLockPIN(req.NewPIN); err != nil {
				hashErr = err
				return
			}
			if req.NewPIN == "" {
				s.lockManager().setLocked(false)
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
	sendJSON(w, s.lockManager().status(s.cfg.GUI()))
}
