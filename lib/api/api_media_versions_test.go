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
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestStripStVersionTimestamp(t *testing.T) {
	cases := map[string]string{
		"docs/report~20261209-101530.pdf": "docs/report.pdf",
		"photo~20261209-101530.jpg":       "photo.jpg",
		"README~20261209-101530":          "README",
		"plain.txt":                       "plain.txt",
	}
	for in, want := range cases {
		if got := stripStVersionTimestamp(in); got != want {
			t.Fatalf("stripStVersionTimestamp(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStreamVersionsAndRestore(t *testing.T) {
	tmpDir := t.TempDir()
	verDir := filepath.Join(tmpDir, ".stversions", "sub")
	if err := os.MkdirAll(verDir, 0o755); err != nil {
		t.Fatal(err)
	}
	verFile := filepath.Join(verDir, "note~20261209-110000.txt")
	if err := os.WriteFile(verFile, []byte("hello-world-version"), 0o644); err != nil {
		t.Fatal(err)
	}
	liveFile := filepath.Join(tmpDir, "sub", "note.txt")
	if err := os.MkdirAll(filepath.Dir(liveFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(liveFile, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.New(protocol.EmptyDeviceID)
	cfg.Folders = []config.FolderConfiguration{{ID: "f1", Path: tmpDir}}
	w := config.Wrap(filepath.Join(t.TempDir(), "config.xml"), cfg, protocol.EmptyDeviceID, events.NoopLogger)
	svc := &service{cfg: w}

	// 1. Test HTTP Range stream
	sReq := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/stream?folder=f1&path=sub/note.txt", nil)
	sReq.Header.Set("Range", "bytes=0-3")
	sRec := httptest.NewRecorder()
	svc.getSyncDSFSStream(sRec, sReq)
	if sRec.Code != http.StatusPartialContent || sRec.Body.String() != "0123" {
		t.Fatalf("stream range failed: code=%d body=%q", sRec.Code, sRec.Body.String())
	}

	// 2. Test Versions List
	vReq := httptest.NewRequest(http.MethodGet, "/rest/syncds/versions/list?folder=f1", nil)
	vRec := httptest.NewRecorder()
	svc.getSyncDSVersionsList(vRec, vReq)
	if vRec.Code != http.StatusOK {
		t.Fatalf("versions list failed: %d", vRec.Code)
	}
	var listRes struct {
		Versions []stVersionEntry `json:"versions"`
	}
	_ = json.Unmarshal(vRec.Body.Bytes(), &listRes)
	if len(listRes.Versions) != 1 || listRes.Versions[0].RelativePath != "sub/note.txt" {
		t.Fatalf("unexpected versions: %+v", listRes.Versions)
	}

	// 3. Test Version Restore + Traversal Block
	badReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/versions/restore", bytes.NewBufferString(`{"folderID":"f1","versionFile":"../evil"}`))
	badRec := httptest.NewRecorder()
	svc.postSyncDSVersionsRestore(badRec, badReq)
	if badRec.Code != http.StatusBadRequest && badRec.Code != http.StatusForbidden {
		t.Fatalf("expected traversal rejection, got %d", badRec.Code)
	}

	okReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/versions/restore", bytes.NewBufferString(`{"folderID":"f1","versionFile":"sub/note~20261209-110000.txt"}`))
	okRec := httptest.NewRecorder()
	svc.postSyncDSVersionsRestore(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("restore failed: %d %s", okRec.Code, okRec.Body.String())
	}
	restoredBytes, _ := os.ReadFile(liveFile)
	if string(restoredBytes) != "hello-world-version" {
		t.Fatalf("restored content mismatch: %q", string(restoredBytes))
	}
}
