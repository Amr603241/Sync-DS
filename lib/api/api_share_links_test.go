// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func newTestShareService(t *testing.T) (*service, string) {
	t.Helper()
	dir := t.TempDir()
	folderDir := filepath.Join(dir, "shared")
	if err := os.MkdirAll(folderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folderDir, "hello.txt"), []byte("hello syncds"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}

	devID := protocol.LocalDeviceID
	cfg := config.New(devID)
	fcfg := config.FolderConfiguration{
		ID:   "default",
		Label: "Default",
		Type: config.FolderTypeSendReceive,
		Path: folderDir,
	}
	cfg.Folders = append(cfg.Folders, fcfg)
	wrapper := config.Wrap(filepath.Join(dir, "config.xml"), cfg, devID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		wrapper.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return &service{cfg: wrapper}, folderDir
}

func TestGetSyncDSFSDownloadAndPathTraversalGuard(t *testing.T) {
	t.Parallel()
	s, _ := newTestShareService(t)

	// Valid download
	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/download?folder=default&path=hello.txt", nil)
	rec := httptest.NewRecorder()
	s.getSyncDSFSDownload(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello syncds" {
		t.Fatalf("expected 200 hello syncds, got %d %q", rec.Code, rec.Body.String())
	}

	// Range request
	rangeReq := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/download?folder=default&path=hello.txt", nil)
	rangeReq.Header.Set("Range", "bytes=0-4")
	rangeRec := httptest.NewRecorder()
	s.getSyncDSFSDownload(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || rangeRec.Body.String() != "hello" {
		t.Fatalf("expected 206 hello, got %d %q", rangeRec.Code, rangeRec.Body.String())
	}

	// Path traversal blocked
	badReq := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/download?folder=default&path=../secret.txt", nil)
	badRec := httptest.NewRecorder()
	s.getSyncDSFSDownload(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on path traversal, got %d", badRec.Code)
	}
}

func TestPostShareLinkAndPasswordProtectedDownload(t *testing.T) {
	t.Parallel()
	s, _ := newTestShareService(t)

	body, _ := json.Marshal(shareLinkRequest{
		Folder:     "default",
		Path:       "hello.txt",
		TTLMinutes: 30,
		Password:   "pass123",
	})
	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/share/link", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.postSyncDSShareLink(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 creating share link, got %d %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Token             string `json:"token"`
		URLPath           string `json:"urlPath"`
		PasswordProtected bool   `json:"passwordProtected"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.PasswordProtected || resp.Token == "" {
		t.Fatalf("unexpected share link response: %+v", resp)
	}

	// Missing password -> 401
	dlUnauth := httptest.NewRequest(http.MethodGet, resp.URLPath, nil)
	dlUnauthRec := httptest.NewRecorder()
	s.getNoAuthShareDownload(dlUnauthRec, dlUnauth)
	if dlUnauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without password, got %d", dlUnauthRec.Code)
	}

	// Valid password -> 200
	dlOk := httptest.NewRequest(http.MethodGet, resp.URLPath+"?p=pass123", nil)
	dlOkRec := httptest.NewRecorder()
	s.getNoAuthShareDownload(dlOkRec, dlOk)
	if dlOkRec.Code != http.StatusOK || dlOkRec.Body.String() != "hello syncds" {
		t.Fatalf("expected 200 with valid password, got %d %q", dlOkRec.Code, dlOkRec.Body.String())
	}
}
