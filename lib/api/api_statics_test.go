// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
)

func TestStaticsBlocksBackslashAndTraversal(t *testing.T) {
	t.Parallel()

	rootParent := t.TempDir()
	assetDir := filepath.Join(rootParent, "assets")
	defaultThemeDir := filepath.Join(assetDir, config.DefaultTheme)
	if err := os.MkdirAll(defaultThemeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultThemeDir, "ok.txt"), []byte("safe-asset"), 0o600); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(rootParent, "secret-config.xml")
	if err := os.WriteFile(secretPath, []byte("TOP-SECRET-API-KEY"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := newStaticsServer(config.DefaultTheme, assetDir)

	for _, rawPath := range []string{
		`/theme-assets/default/../../secret-config.xml`,
		`/theme-assets/default/..\..\secret-config.xml`,
		`/assets/..\..\secret-config.xml`,
		`/..\..\secret-config.xml`,
		`/theme-assets/../secret-config.xml`,
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/ok", nil)
		req.URL.Path = rawPath
		s.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "TOP-SECRET-API-KEY") {
			t.Fatalf("path traversal succeeded for %q: %d %s", rawPath, rec.Code, rec.Body.String())
		}
	}

	// Normal file still serves 200 OK
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ok.txt", nil)
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "safe-asset" {
		t.Fatalf("expected normal asset 200 safe-asset, got %d %q", rec.Code, rec.Body.String())
	}

	// Symlink outside root must also be rejected
	symlinkPath := filepath.Join(defaultThemeDir, "escape.txt")
	if err := os.Symlink(secretPath, symlinkPath); err == nil || runtime.GOOS != "windows" {
		if err == nil {
			rec = httptest.NewRecorder()
			req = httptest.NewRequest(http.MethodGet, "/escape.txt", nil)
			s.ServeHTTP(rec, req)
			if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "TOP-SECRET-API-KEY") {
				t.Fatalf("symlink escape succeeded: %d %s", rec.Code, rec.Body.String())
			}
		}
	}
}
