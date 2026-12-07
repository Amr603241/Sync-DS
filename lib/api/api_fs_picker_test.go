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
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestFSPickerBrowseAndInspectEndpoints(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	root := t.TempDir()
	subA := filepath.Join(root, "Projects")
	subB := filepath.Join(root, "Invoices")
	if err := os.MkdirAll(subA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subB, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subA, "cache.tmp"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.New(protocol.LocalDeviceID)
	cfg.Folders = append(cfg.Folders, config.FolderConfiguration{
		ID:   "inv-1",
		Path: subB,
	})
	w := config.Wrap(filepath.Join(t.TempDir(), "config.xml"), cfg, protocol.LocalDeviceID, events.NoopLogger)
	go w.Serve(ctx)

	srv := &service{cfg: w}

	// Viewer cannot browse host directories.
	reqViewer := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/browse", nil)
	reqViewer = reqViewer.WithContext(contextWithQuickLockRole(reqViewer.Context(), roleViewer))
	recViewer := httptest.NewRecorder()
	srv.getSyncDSFSBrowse(recViewer, reqViewer)
	if recViewer.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Viewer browse, got %d", recViewer.Code)
	}

	// Empty path returns logical roots & quick bookmarks.
	reqRoots := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/browse", nil)
	recRoots := httptest.NewRecorder()
	srv.getSyncDSFSBrowse(recRoots, reqRoots)
	if recRoots.Code != http.StatusOK {
		t.Fatalf("GET /rest/syncds/fs/browse status=%d body=%s", recRoots.Code, recRoots.Body.String())
	}

	// Browsing root returns subdirectories sorted with alreadyConfigured flag.
	reqDir := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/browse?path="+url.QueryEscape(root), nil)
	recDir := httptest.NewRecorder()
	srv.getSyncDSFSBrowse(recDir, reqDir)
	if recDir.Code != http.StatusOK {
		t.Fatalf("browse dir failed: %d %s", recDir.Code, recDir.Body.String())
	}
	var browseOut struct {
		CurrentPath string `json:"currentPath"`
		Entries     []struct {
			Name              string `json:"name"`
			Path              string `json:"path"`
			AlreadyConfigured bool   `json:"alreadyConfigured"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(recDir.Body.Bytes(), &browseOut); err != nil {
		t.Fatal(err)
	}
	if len(browseOut.Entries) != 2 || browseOut.Entries[0].Name != "Invoices" || !browseOut.Entries[0].AlreadyConfigured {
		t.Fatalf("unexpected browse entries: %+v", browseOut.Entries)
	}

	// Inspect returns bounded size/count + smart auto-ignore suggestions.
	inspectBody, _ := json.Marshal(map[string]any{"path": subA})
	reqInspect := httptest.NewRequest(http.MethodPost, "/rest/syncds/fs/inspect", bytes.NewReader(inspectBody))
	recInspect := httptest.NewRecorder()
	srv.postSyncDSFSInspect(recInspect, reqInspect)
	if recInspect.Code != http.StatusOK {
		t.Fatalf("inspect failed: %d %s", recInspect.Code, recInspect.Body.String())
	}
	var inspectOut struct {
		FileCount        int `json:"fileCount"`
		TotalBytes       int `json:"totalBytes"`
		SuggestedIgnores []struct {
			Pattern string `json:"pattern"`
		} `json:"suggestedIgnores"`
	}
	if err := json.Unmarshal(recInspect.Body.Bytes(), &inspectOut); err != nil {
		t.Fatal(err)
	}
	if inspectOut.FileCount != 1 || inspectOut.TotalBytes != 2048 || len(inspectOut.SuggestedIgnores) == 0 {
		t.Fatalf("unexpected inspect output: %+v", inspectOut)
	}
}
