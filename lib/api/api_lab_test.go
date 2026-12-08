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
	"github.com/syncthing/syncthing/lib/diagnostics"
)

func TestPostSyncDSLabStorageBench(t *testing.T) {
	t.Parallel()
	srv, cfg, _, _ := newTestBackupService(t)

	folderDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(folderDir, ".stfolder"), 0o755)
	_, err := cfg.Modify(func(c *config.Configuration) {
		f := c.Defaults.Folder.Copy()
		f.ID = "bench-dir"
		f.Path = folderDir
		c.Folders = append(c.Folders, f)
	})
	if err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]any{"folder": "bench-dir", "sizeMB": 4})

	// Viewer -> 403
	viewerReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/lab/storage-bench", bytes.NewReader(body))
	viewerReq = viewerReq.WithContext(context.WithValue(viewerReq.Context(), quickLockRoleCtxKey, roleViewer))
	viewerRec := httptest.NewRecorder()
	srv.postSyncDSLabStorageBench(viewerRec, viewerReq)
	if viewerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d", viewerRec.Code)
	}

	// Admin -> 200 with benchmark metrics
	adminRec := httptest.NewRecorder()
	srv.postSyncDSLabStorageBench(adminRec, httptest.NewRequest(http.MethodPost, "/rest/syncds/lab/storage-bench", bytes.NewReader(body)))
	if adminRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", adminRec.Code, adminRec.Body.String())
	}
	var res diagnostics.StorageBenchmarkResult
	if err := json.Unmarshal(adminRec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.SizeMB != 4 || res.WriteMBps <= 0 || res.ReadMBps <= 0 {
		t.Fatalf("unexpected lab storage bench result: %+v", res)
	}
}
