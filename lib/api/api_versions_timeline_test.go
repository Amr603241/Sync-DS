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
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/versioner"
)

func TestVersionsTimelineAndCompareEndpoints(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dir := t.TempDir()
	stVer := filepath.Join(dir, ".stversions")
	if err := os.MkdirAll(stVer, 0o755); err != nil {
		t.Fatal(err)
	}
	vt := time.Date(2026, 6, 11, 14, 15, 16, 0, time.Local)
	tag := vt.Format(versioner.TimeFormat)
	if err := os.WriteFile(filepath.Join(dir, "readme.md"), []byte("hello\nv2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stVer, "readme~"+tag+".md"), []byte("hello\nv1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgDir, err := os.MkdirTemp("", "syncds-vt-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })

	raw := config.New(protocol.LocalDeviceID)
	raw.Folders = append(raw.Folders, config.FolderConfiguration{
		ID:   "docs",
		Path: dir,
		Versioning: config.VersioningConfiguration{
			Type: "simple",
		},
	})
	cfg := config.Wrap(filepath.Join(cfgDir, "vt.xml"), raw, protocol.LocalDeviceID, events.NoopLogger)
	go cfg.Serve(ctx)

	srv := &service{id: protocol.LocalDeviceID, cfg: cfg}

	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/versions/timeline?folder=docs", nil)
	rec := httptest.NewRecorder()
	srv.getSyncDSVersionsTimeline(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tlOut struct {
		Entries []versioner.TimelineEntry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tlOut); err != nil {
		t.Fatal(err)
	}
	if len(tlOut.Entries) != 1 || tlOut.Entries[0].FilePath != "readme.md" {
		t.Fatalf("unexpected timeline entries: %+v", tlOut.Entries)
	}

	cmpURL := "/rest/syncds/versions/compare?folder=docs&file=readme.md&versionTime=" + url.QueryEscape(vt.Format(time.RFC3339))
	cmpReq := httptest.NewRequest(http.MethodGet, cmpURL, nil)
	cmpRec := httptest.NewRecorder()
	srv.getSyncDSVersionsCompare(cmpRec, cmpReq)
	if cmpRec.Code != http.StatusOK {
		t.Fatalf("compare status=%d body=%s", cmpRec.Code, cmpRec.Body.String())
	}
	var cmpRes versioner.CompareResult
	if err := json.Unmarshal(cmpRec.Body.Bytes(), &cmpRes); err != nil {
		t.Fatal(err)
	}
	if !cmpRes.IsText || len(cmpRes.DiffLines) == 0 {
		t.Fatalf("expected text diff result, got %+v", cmpRes)
	}

	badReq := httptest.NewRequest(http.MethodGet, "/rest/syncds/versions/compare?folder=docs&file=../escape&versionTime="+url.QueryEscape(vt.Format(time.RFC3339)), nil)
	badRec := httptest.NewRecorder()
	srv.getSyncDSVersionsCompare(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on traversal, got %d", badRec.Code)
	}
}
