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
	"time"

	"github.com/syncthing/syncthing/lib/config"
)

func TestPostSyncDSFolderArchiveOld(t *testing.T) {
	t.Parallel()
	srv, cfg, _, _ := newTestBackupService(t)

	folderDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(folderDir, ".stfolder"), 0o755)
	oldFile := filepath.Join(folderDir, "legacy.log")
	_ = os.WriteFile(oldFile, []byte("old-log"), 0o644)
	oldTime := time.Now().Add(-60 * 24 * time.Hour)
	_ = os.Chtimes(oldFile, oldTime, oldTime)

	_, err := cfg.Modify(func(c *config.Configuration) {
		f := c.Defaults.Folder.Copy()
		f.ID = "docs-archive"
		f.Label = "Docs Archive"
		f.Path = folderDir
		f.ArchiveOlderThanDays = 30
		f.MaxFileSizeMB = 1
		c.Folders = append(c.Folders, f)
	})
	if err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]any{"folder": "docs-archive"})

	// Viewer must be rejected with 403
	viewerReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/archive-old", bytes.NewReader(body))
	viewerReq = viewerReq.WithContext(context.WithValue(viewerReq.Context(), quickLockRoleCtxKey, roleViewer))
	viewerRec := httptest.NewRecorder()
	srv.postSyncDSFolderArchiveOld(viewerRec, viewerReq)
	if viewerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d", viewerRec.Code)
	}

	// Admin succeeds and archives 1 file
	adminReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/archive-old", bytes.NewReader(body))
	adminRec := httptest.NewRecorder()
	srv.postSyncDSFolderArchiveOld(adminRec, adminReq)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", adminRec.Code, adminRec.Body.String())
	}
	var resp struct {
		ArchivedFiles int    `json:"archivedFiles"`
		ArchiveDir    string `json:"archiveDir"`
	}
	if err := json.Unmarshal(adminRec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ArchivedFiles != 1 {
		t.Fatalf("expected 1 archived file, got %+v", resp)
	}

	// Unknown folder returns 404
	missingBody, _ := json.Marshal(map[string]any{"folder": "nonexistent"})
	missingRec := httptest.NewRecorder()
	srv.postSyncDSFolderArchiveOld(missingRec, httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/archive-old", bytes.NewReader(missingBody)))
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", missingRec.Code)
	}
}
