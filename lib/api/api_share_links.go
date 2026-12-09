// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/locations"
)

type shareLinkRequest struct {
	Folder        string `json:"folder"`
	Path          string `json:"path"`
	TTLMinutes    int    `json:"ttlMinutes,omitempty"`
	Password      string `json:"password,omitempty"`
	MaxDownloads  int    `json:"maxDownloads,omitempty"`
	EncryptAtRest bool   `json:"encryptAtRest,omitempty"`
}

type shareLinkEntry struct {
	Token         string    `json:"token"`
	FolderID      string    `json:"folderID"`
	FilePath      string    `json:"filePath"`
	EncryptedPath string    `json:"encryptedPath,omitempty"`
	Salt          [16]byte  `json:"salt"`
	PassHash      [32]byte  `json:"passHash"`
	HasPass       bool      `json:"hasPass"`
	EncryptAtRest bool      `json:"encryptAtRest"`
	MaxDownloads  int       `json:"maxDownloads,omitempty"`
	Downloads     int       `json:"downloads,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

var globalShareLinks = struct {
	mu     sync.Mutex
	loaded bool
	items  map[string]shareLinkEntry
}{
	items: make(map[string]shareLinkEntry),
}

func shareLinksStorePath() string {
	base := locations.GetBaseDir(locations.ConfigBaseDir)
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return filepath.Join(base, "syncds-share-links.json")
}

func loadShareLinksLocked() {
	if globalShareLinks.loaded {
		return
	}
	globalShareLinks.loaded = true
	p := shareLinksStorePath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var saved map[string]shareLinkEntry
	if json.Unmarshal(raw, &saved) == nil && saved != nil {
		now := time.Now().UTC()
		for k, v := range saved {
			if !v.ExpiresAt.Before(now) {
				globalShareLinks.items[k] = v
			}
		}
	}
}

func persistShareLinksLocked() {
	p := shareLinksStorePath()
	if p == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if data, err := json.Marshal(globalShareLinks.items); err == nil {
		_ = os.WriteFile(p, data, 0o600)
	}
}

func (s *service) resolveSharedFolderFile(folderID, relPath string) (string, os.FileInfo, error) {
	folderID = strings.TrimSpace(folderID)
	relPath = strings.TrimSpace(relPath)
	if folderID == "" || relPath == "" {
		return "", nil, errors.New("folder and path are required")
	}

	fcfg, ok := s.cfg.Folder(folderID)
	if !ok {
		return "", nil, errors.New("folder not found")
	}

	cleaned := filepath.Clean(filepath.FromSlash(relPath))
	if filepath.IsAbs(cleaned) || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", nil, errors.New("invalid relative file path")
	}

	rootAbs, err := filepath.Abs(fcfg.Path)
	if err != nil {
		return "", nil, err
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		rootReal = rootAbs
	}

	joined := filepath.Join(rootReal, cleaned)
	targetReal, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return "", nil, err
	}

	relCheck, err := filepath.Rel(rootReal, targetReal)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		return "", nil, errors.New("path traversal blocked")
	}

	info, err := os.Stat(targetReal)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		return "", nil, errors.New("cannot download a directory")
	}
	return targetReal, info, nil
}

func serveDownloadFile(w http.ResponseWriter, r *http.Request, filePath string, info os.FileInfo) {
	f, err := os.Open(filePath)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err)
		return
	}
	defer f.Close()

	base := filepath.Base(filePath)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", base))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, base, info.ModTime(), f)
}

func (s *service) getSyncDSFSDownload(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	folderID := r.URL.Query().Get("folder")
	relPath := r.URL.Query().Get("path")
	filePath, info, err := s.resolveSharedFolderFile(folderID, relPath)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err)
		return
	}
	serveDownloadFile(w, r, filePath, info)
}

func hashSharePassword(salt [16]byte, password string) [32]byte {
	derived := deriveSyncDSKey(password, salt[:])
	var out [32]byte
	copy(out[:], derived)
	return out
}

func shareEncryptedBlobPath(token string) string {
	dir := filepath.Join(os.TempDir(), "syncds-e2ee-shares")
	_ = os.MkdirAll(dir, 0o700)
	return filepath.Join(dir, token+".e2ee")
}

func (s *service) postSyncDSShareLink(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req shareLinkRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	filePath, _, err := s.resolveSharedFolderFile(req.Folder, req.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	ttl := req.TTLMinutes
	if ttl <= 0 {
		ttl = 60
	}
	if ttl > 7*24*60 {
		ttl = 7 * 24 * 60
	}

	var tokenBytes [24]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes[:])

	entry := shareLinkEntry{
		Token:         token,
		FolderID:      req.Folder,
		FilePath:      filePath,
		MaxDownloads:  req.MaxDownloads,
		EncryptAtRest: req.EncryptAtRest && req.Password != "",
		ExpiresAt:     time.Now().UTC().Add(time.Duration(ttl) * time.Minute),
	}
	if req.Password != "" {
		_, _ = rand.Read(entry.Salt[:])
		entry.PassHash = hashSharePassword(entry.Salt, req.Password)
		entry.HasPass = true
		if entry.EncryptAtRest {
			rawPlain, err := os.ReadFile(filePath)
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err)
				return
			}
			if int64(len(rawPlain)) > (64 << 20) {
				writeJSONError(w, http.StatusBadRequest, errors.New("file too large for E2EE at-rest share (max 64 MiB)"))
				return
			}
			key := deriveSyncDSKey(req.Password, entry.Salt[:])
			sealed, err := sealSyncDSPayload(key, rawPlain)
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, err)
				return
			}
			encPath := shareEncryptedBlobPath(token)
			if err := os.WriteFile(encPath, sealed, 0o600); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err)
				return
			}
			entry.EncryptedPath = encPath
		}
	}

	now := time.Now().UTC()
	globalShareLinks.mu.Lock()
	loadShareLinksLocked()
	for k, v := range globalShareLinks.items {
		if v.ExpiresAt.Before(now) {
			if v.EncryptedPath != "" {
				_ = os.Remove(v.EncryptedPath)
			}
			delete(globalShareLinks.items, k)
		}
	}
	globalShareLinks.items[token] = entry
	persistShareLinksLocked()
	globalShareLinks.mu.Unlock()

	sendJSON(w, map[string]any{
		"token":             token,
		"urlPath":           "/rest/noauth/share/" + token,
		"expiresAt":         entry.ExpiresAt.Format(time.RFC3339),
		"passwordProtected": entry.HasPass,
		"encryptAtRest":     entry.EncryptAtRest,
		"maxDownloads":      entry.MaxDownloads,
	})
}

func (s *service) getSyncDSShareLinks(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	now := time.Now().UTC()
	globalShareLinks.mu.Lock()
	loadShareLinksLocked()
	active := make([]map[string]any, 0, len(globalShareLinks.items))
	for _, v := range globalShareLinks.items {
		if v.ExpiresAt.Before(now) {
			continue
		}
		active = append(active, map[string]any{
			"token":             v.Token,
			"folderID":          v.FolderID,
			"fileName":          filepath.Base(v.FilePath),
			"urlPath":           "/rest/noauth/share/" + v.Token,
			"expiresAt":         v.ExpiresAt.Format(time.RFC3339),
			"passwordProtected": v.HasPass,
			"encryptAtRest":     v.EncryptAtRest,
			"downloads":         v.Downloads,
			"maxDownloads":      v.MaxDownloads,
		})
	}
	globalShareLinks.mu.Unlock()
	sendJSON(w, map[string]any{"links": active})
}

func (s *service) getNoAuthShareDownload(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/rest/noauth/share/")
	token = strings.Trim(token, "/")
	if token == "" || strings.Contains(token, "/") {
		writeJSONError(w, http.StatusNotFound, errors.New("invalid share token"))
		return
	}

	now := time.Now().UTC()
	globalShareLinks.mu.Lock()
	loadShareLinksLocked()
	entry, ok := globalShareLinks.items[token]
	if ok && (entry.ExpiresAt.Before(now) || (entry.MaxDownloads > 0 && entry.Downloads >= entry.MaxDownloads)) {
		if entry.EncryptedPath != "" {
			_ = os.Remove(entry.EncryptedPath)
		}
		delete(globalShareLinks.items, token)
		persistShareLinksLocked()
		ok = false
	}
	globalShareLinks.mu.Unlock()

	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("share link expired or not found"))
		return
	}

	var pass string
	if entry.HasPass {
		pass = r.Header.Get("X-Share-Password")
		if pass == "" {
			pass = r.URL.Query().Get("p")
		}
		cand := hashSharePassword(entry.Salt, pass)
		if pass == "" || subtle.ConstantTimeCompare(cand[:], entry.PassHash[:]) != 1 {
			writeJSONError(w, http.StatusUnauthorized, errors.New("password required or incorrect"))
			return
		}
	}

	globalShareLinks.mu.Lock()
	if cur, exists := globalShareLinks.items[token]; exists {
		cur.Downloads++
		if cur.MaxDownloads > 0 && cur.Downloads >= cur.MaxDownloads {
			if cur.EncryptedPath != "" {
				_ = os.Remove(cur.EncryptedPath)
			}
			delete(globalShareLinks.items, token)
		} else {
			globalShareLinks.items[token] = cur
		}
		persistShareLinksLocked()
	}
	globalShareLinks.mu.Unlock()

	if entry.EncryptAtRest && entry.EncryptedPath != "" {
		sealed, err := os.ReadFile(entry.EncryptedPath)
		if err != nil {
			writeJSONError(w, http.StatusNotFound, errors.New("encrypted share payload unavailable"))
			return
		}
		plain, err := openSyncDSPayload(deriveSyncDSKey(pass, entry.Salt[:]), sealed)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, errors.New("failed to decrypt share payload"))
			return
		}
		base := filepath.Base(entry.FilePath)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", base))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(plain)
		return
	}

	info, err := os.Stat(entry.FilePath)
	if err != nil || info.IsDir() {
		writeJSONError(w, http.StatusNotFound, errors.New("shared file unavailable"))
		return
	}
	serveDownloadFile(w, r, entry.FilePath, info)
}

func (s *service) postSyncDSFSUpload(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	folderID := strings.TrimSpace(r.URL.Query().Get("folder"))
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if folderID == "" || relPath == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("folder and path are required"))
		return
	}
	fcfg, ok := s.cfg.Folder(folderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}
	cleaned := filepath.Clean(filepath.FromSlash(relPath))
	if filepath.IsAbs(cleaned) || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		writeJSONError(w, http.StatusBadRequest, errors.New("invalid relative file path"))
		return
	}
	rootAbs, err := filepath.Abs(fcfg.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	targetAbs := filepath.Join(rootAbs, cleaned)
	relCheck, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		writeJSONError(w, http.StatusForbidden, errors.New("path traversal blocked"))
		return
	}
	if err := os.MkdirAll(filepath.Dir(targetAbs), 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(targetAbs), ".syncds-upload-*.tmp")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	tmpPath := tmpFile.Name()
	e2eeMode := r.URL.Query().Get("e2ee") == "1"
	encryptPass := strings.TrimSpace(r.Header.Get("X-SyncDS-Encrypt-Password"))

	var n int64
	if e2eeMode {
		if encryptPass == "" {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			writeJSONError(w, http.StatusBadRequest, errors.New("X-SyncDS-Encrypt-Password required when e2ee=1"))
			return
		}
		rawBytes, readErr := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if readErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			writeJSONError(w, http.StatusInternalServerError, readErr)
			return
		}
		var salt [16]byte
		_, _ = rand.Read(salt[:])
		sealed, sealErr := sealSyncDSPayload(deriveSyncDSKey(encryptPass, salt[:]), rawBytes)
		if sealErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			writeJSONError(w, http.StatusInternalServerError, sealErr)
			return
		}
		var buf []byte
		buf = append(buf, []byte(syncDSFileMagic)...)
		buf = append(buf, salt[:]...)
		buf = append(buf, sealed...)
		written, writeErr := tmpFile.Write(buf)
		closeErr := tmpFile.Close()
		if writeErr != nil || closeErr != nil {
			_ = os.Remove(tmpPath)
			writeJSONError(w, http.StatusInternalServerError, errors.New("failed writing encrypted upload"))
			return
		}
		n = int64(written)
		if !strings.HasSuffix(strings.ToLower(targetAbs), ".e2ee") {
			targetAbs += ".e2ee"
			relCheck += ".e2ee"
		}
	} else {
		var copyErr error
		n, copyErr = io.Copy(tmpFile, io.LimitReader(r.Body, 512<<20))
		closeErr := tmpFile.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmpPath)
			if copyErr != nil {
				writeJSONError(w, http.StatusInternalServerError, copyErr)
			} else {
				writeJSONError(w, http.StatusInternalServerError, closeErr)
			}
			return
		}
	}
	if err := os.Rename(tmpPath, targetAbs); err != nil {
		_ = os.Remove(tmpPath)
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, map[string]any{
		"ok":    true,
		"path":  filepath.ToSlash(relCheck),
		"bytes": n,
		"e2ee":  e2eeMode,
	})
}
