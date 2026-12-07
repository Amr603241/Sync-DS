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
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/conflicts"
)

func TestConflictManagerScanAndResolve(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)
	folderDir := t.TempDir()

	// Create original + 2 conflict files
	orig1 := filepath.Join(folderDir, "notes.txt")
	conf1 := filepath.Join(folderDir, "notes.sync-conflict-20261206-110000-ABC1234.txt")
	orig2 := filepath.Join(folderDir, "sub", "budget.xlsx")
	conf2 := filepath.Join(folderDir, "sub", "budget.sync-conflict-20261206-111000-DEF5678.xlsx")
	if err := os.MkdirAll(filepath.Dir(orig2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orig1, []byte("old-notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf1, []byte("newer-conflict-notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(orig1, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
	if err := os.WriteFile(orig2, []byte("keep-orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf2, []byte("dup-conflict"), 0o644); err != nil {
		t.Fatal(err)
	}

	waiter, err := w.Modify(func(cfg *config.Configuration) {
		cfg.Folders = append(cfg.Folders, config.FolderConfiguration{
			ID:             "docs",
			Label:          "Documents",
			FilesystemType: config.FilesystemTypeBasic,
			Path:           folderDir,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter.Wait()

	// 1. List conflicts via GET /rest/system/conflicts
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rest/system/conflicts", nil)
	srv.getSystemConflicts(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET conflicts: %d %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Conflicts []conflicts.Item `json:"conflicts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %d (%+v)", len(listResp.Conflicts), listResp.Conflicts)
	}

	// 2. Reject path traversal attempt
	badBody, _ := json.Marshal(conflictResolveRequest{
		FolderID:     "docs",
		ConflictPath: "../evil.sync-conflict-20261206-110000-ABC.txt",
		Action:       "delete_conflict",
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/conflicts/resolve", bytes.NewReader(badBody))
	srv.postSystemConflictsResolve(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on traversal conflictPath, got %d", rec.Code)
	}

	// 3. Keep conflict 1 as original
	keepBody, _ := json.Marshal(conflictResolveRequest{
		FolderID:     "docs",
		ConflictPath: "notes.sync-conflict-20261206-110000-ABC1234.txt",
		Action:       "keep_conflict",
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/conflicts/resolve", bytes.NewReader(keepBody))
	srv.postSystemConflictsResolve(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("keep_conflict failed: %d %s", rec.Code, rec.Body.String())
	}
	gotOrig1, _ := os.ReadFile(orig1)
	if string(gotOrig1) != "newer-conflict-notes" {
		t.Fatalf("expected original replaced with conflict contents, got %q", string(gotOrig1))
	}

	// 4. Delete conflict 2
	delBody, _ := json.Marshal(conflictResolveRequest{
		FolderID:     "docs",
		ConflictPath: "sub/budget.sync-conflict-20261206-111000-DEF5678.xlsx",
		Action:       "delete_conflict",
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/conflicts/resolve", bytes.NewReader(delBody))
	srv.postSystemConflictsResolve(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete_conflict failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(conf2); !os.IsNotExist(err) {
		t.Fatalf("expected conflict 2 removed, stat err=%v", err)
	}
}
