// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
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

func TestSanitizeSuggestedFolderName(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "Work Docs", want: "Work Docs"},
		{in: "  a<b>:c?*|\"  ", want: "abc"},
		{in: "CON", want: "CON_"},
		{in: "lpt1", want: "lpt1_"},
		{in: "مشاريع 2026", want: "مشاريع 2026"},
		{in: "trailing...", want: "trailing"},
		{in: "", want: "Sync-Folder"},
		{in: "../evil", wantErr: true},
		{in: "..", wantErr: true},
		{in: `\\server\share`, wantErr: true},
		{in: "//server/share", wantErr: true},
		{in: "sub/dir", wantErr: true},
		{in: `sub\dir`, wantErr: true},
	}
	for _, tc := range cases {
		got, err := sanitizeSuggestedFolderName(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("sanitize(%q): expected error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("sanitize(%q): unexpected error %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFSSuggestPathEndpoint(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	baseDir, err := os.MkdirTemp("", "syncds-suggest-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(baseDir) })
	base := filepath.Join(baseDir, "SyncDS-Folders")
	prevBase := suggestPathBaseDir
	suggestPathBaseDir = func() string { return base }
	defer func() { suggestPathBaseDir = prevBase }()

	// Existing directory and configured folder both force unique suffixes.
	if err := os.MkdirAll(filepath.Join(base, "Work Docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.New(protocol.LocalDeviceID)
	cfg.Folders = append(cfg.Folders, config.FolderConfiguration{ID: "wd2", Path: filepath.Join(base, "Work Docs-2")})
	w := config.Wrap(filepath.Join(baseDir, "config.xml"), cfg, protocol.LocalDeviceID, events.NoopLogger)
	go w.Serve(ctx)
	srv := &service{cfg: w}

	call := func(name string, viewer bool) (*httptest.ResponseRecorder, map[string]any) {
		req := httptest.NewRequest(http.MethodGet, "/rest/syncds/fs/suggest-path?name="+url.QueryEscape(name), nil)
		if viewer {
			req = req.WithContext(contextWithQuickLockRole(req.Context(), roleViewer))
		}
		rec := httptest.NewRecorder()
		srv.getSyncDSFSSuggestPath(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	if rec, _ := call("Work Docs", true); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d", rec.Code)
	}

	rec, out := call("Work Docs", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	wantPath := filepath.Join(base, "Work Docs-3")
	if out["path"] != wantPath {
		t.Fatalf("expected unique path %q, got %v", wantPath, out["path"])
	}
	if out["safeName"] != "Work Docs-3" {
		t.Fatalf("expected safeName Work Docs-3, got %v", out["safeName"])
	}
	if sc, _ := out["storageClass"].(string); sc == "" {
		t.Fatalf("expected non-empty storageClass, got %v", out["storageClass"])
	}

	rec, out = call("Photos", false)
	if rec.Code != http.StatusOK || out["path"] != filepath.Join(base, "Photos") {
		t.Fatalf("expected fresh Photos path, got %d %v", rec.Code, out["path"])
	}

	for _, bad := range []string{"../escape", `\\evil\share`, "a/b"} {
		if rec, _ := call(bad, false); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %q, got %d", bad, rec.Code)
		}
	}
}
