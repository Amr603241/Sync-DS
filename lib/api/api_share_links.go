// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"crypto/rand"
	"crypto/sha256"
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
)

type shareLinkRequest struct {
	Folder     string `json:"folder"`
	Path       string `json:"path"`
	TTLMinutes int    `json:"ttlMinutes,omitempty"`
	Password   string `json:"password,omitempty"`
}

type shareLinkEntry struct {
	Token      string
	FolderID   string
	FilePath   string
	Salt       [16]byte
	PassHash   [32]byte
	HasPass    bool
	ExpiresAt  time.Time
}

var globalShareLinks = struct {
	mu    sync.Mutex
	items map[string]shareLinkEntry
}{
	items: make(map[string]shareLinkEntry),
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
	h := sha256.New()
	_, _ = h.Write(salt[:])
	_, _ = h.Write([]byte(password))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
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
		Token:     token,
		FolderID:  req.Folder,
		FilePath:  filePath,
		ExpiresAt: time.Now().UTC().Add(time.Duration(ttl) * time.Minute),
	}
	if req.Password != "" {
		_, _ = rand.Read(entry.Salt[:])
		entry.PassHash = hashSharePassword(entry.Salt, req.Password)
		entry.HasPass = true
	}

	now := time.Now().UTC()
	globalShareLinks.mu.Lock()
	for k, v := range globalShareLinks.items {
		if v.ExpiresAt.Before(now) {
			delete(globalShareLinks.items, k)
		}
	}
	globalShareLinks.items[token] = entry
	globalShareLinks.mu.Unlock()

	sendJSON(w, map[string]any{
		"token":             token,
		"urlPath":           "/rest/noauth/share/" + token,
		"expiresAt":         entry.ExpiresAt.Format(time.RFC3339),
		"passwordProtected": entry.HasPass,
	})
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
	entry, ok := globalShareLinks.items[token]
	if ok && entry.ExpiresAt.Before(now) {
		delete(globalShareLinks.items, token)
		ok = false
	}
	globalShareLinks.mu.Unlock()

	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("share link expired or not found"))
		return
	}

	if entry.HasPass {
		pass := r.Header.Get("X-Share-Password")
		if pass == "" {
			pass = r.URL.Query().Get("p")
		}
		cand := hashSharePassword(entry.Salt, pass)
		if pass == "" || subtle.ConstantTimeCompare(cand[:], entry.PassHash[:]) != 1 {
			writeJSONError(w, http.StatusUnauthorized, errors.New("password required or incorrect"))
			return
		}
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
	n, copyErr := io.Copy(tmpFile, io.LimitReader(r.Body, 512<<20))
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
	if err := os.Rename(tmpPath, targetAbs); err != nil {
		_ = os.Remove(tmpPath)
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, map[string]any{
		"ok":    true,
		"path":  filepath.ToSlash(relCheck),
		"bytes": n,
	})
}
