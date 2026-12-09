// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"crypto/rand"
	"encoding/base64"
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

const clipboardTTL = 5 * time.Minute

type clipboardEntry struct {
	Ciphertext   string    `json:"ciphertext"`
	Nonce        string    `json:"nonce,omitempty"`
	Alg          string    `json:"alg"`
	SenderDevice string    `json:"senderDevice,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

var globalClipboard = struct {
	mu    sync.Mutex
	entry *clipboardEntry
	key   string
}{}

func getOrCreateNodeClipboardKey() string {
	globalClipboard.mu.Lock()
	defer globalClipboard.mu.Unlock()
	if globalClipboard.key != "" {
		return globalClipboard.key
	}
	base := locations.GetBaseDir(locations.ConfigBaseDir)
	keyPath := ""
	if strings.TrimSpace(base) != "" {
		keyPath = filepath.Join(base, "syncds-clipboard-key.b64")
		if raw, err := os.ReadFile(keyPath); err == nil {
			k := strings.TrimSpace(string(raw))
			if b, decErr := base64.StdEncoding.DecodeString(k); decErr == nil && len(b) == 32 {
				globalClipboard.key = k
				return k
			}
		}
	}
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	k := base64.StdEncoding.EncodeToString(buf)
	globalClipboard.key = k
	if keyPath != "" {
		_ = os.MkdirAll(filepath.Dir(keyPath), 0o700)
		_ = os.WriteFile(keyPath, []byte(k), 0o600)
	}
	return k
}

func (s *service) getSyncDSClipboardKey(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	sendJSON(w, map[string]any{
		"key": getOrCreateNodeClipboardKey(),
		"alg": "aes-256-gcm",
	})
}

func (s *service) postSyncDSClipboard(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req struct {
		Ciphertext   string `json:"ciphertext"`
		Nonce        string `json:"nonce,omitempty"`
		Alg          string `json:"alg,omitempty"`
		SenderDevice string `json:"senderDevice,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	req.Ciphertext = strings.TrimSpace(req.Ciphertext)
	if req.Ciphertext == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("ciphertext is required"))
		return
	}
	alg := strings.TrimSpace(req.Alg)
	if alg == "" {
		alg = "xchacha20-poly1305"
	}
	now := time.Now().UTC()
	entry := &clipboardEntry{
		Ciphertext:   req.Ciphertext,
		Nonce:        strings.TrimSpace(req.Nonce),
		Alg:          alg,
		SenderDevice: strings.TrimSpace(req.SenderDevice),
		CreatedAt:    now,
		ExpiresAt:    now.Add(clipboardTTL),
	}

	globalClipboard.mu.Lock()
	globalClipboard.entry = entry
	globalClipboard.mu.Unlock()

	sendJSON(w, map[string]any{
		"ok":        true,
		"expiresAt": entry.ExpiresAt.Format(time.RFC3339),
	})
}

func (s *service) getSyncDSClipboard(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	now := time.Now().UTC()
	globalClipboard.mu.Lock()
	defer globalClipboard.mu.Unlock()

	if globalClipboard.entry == nil || globalClipboard.entry.ExpiresAt.Before(now) {
		globalClipboard.entry = nil
		sendJSON(w, map[string]any{"available": false})
		return
	}
	sendJSON(w, map[string]any{
		"available":    true,
		"ciphertext":   globalClipboard.entry.Ciphertext,
		"nonce":        globalClipboard.entry.Nonce,
		"alg":          globalClipboard.entry.Alg,
		"senderDevice": globalClipboard.entry.SenderDevice,
		"createdAt":    globalClipboard.entry.CreatedAt.Format(time.RFC3339),
		"expiresAt":    globalClipboard.entry.ExpiresAt.Format(time.RFC3339),
	})
}
