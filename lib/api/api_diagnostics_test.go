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
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestSyncDSPortAndStorageEndpoints(t *testing.T) {
	t.Parallel()

	folderDir := t.TempDir()
	versionsDir := filepath.Join(folderDir, ".stversions")
	if err := os.MkdirAll(versionsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldVer := filepath.Join(versionsDir, "doc~20250101-010101.txt")
	if err := os.WriteFile(oldVer, make([]byte, 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-45 * 24 * time.Hour)
	if err := os.Chtimes(oldVer, past, past); err != nil {
		t.Fatal(err)
	}

	cfg := config.New(protocol.LocalDeviceID)
	cfg.GUI.RawAddress = "127.0.0.1:8384"
	cfg.Folders = []config.FolderConfiguration{{
		ID:      "docs",
		Label:   "Docs",
		Path:    folderDir,
		Devices: []config.FolderDeviceConfiguration{{DeviceID: protocol.LocalDeviceID}},
	}}
	cfgPath := filepath.Join(t.TempDir(), "config.xml")
	w := config.Wrap(cfgPath, cfg, protocol.LocalDeviceID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	srv := &service{
		id:  protocol.LocalDeviceID,
		cfg: w,
	}

	// 1. Port diagnose endpoint
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/ports/diagnose", nil)
	srv.getSyncDSPortsDiagnose(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ports/diagnose = %d: %s", rec.Code, rec.Body.String())
	}
	var portRep diagnostics.PortDiagnosisReport
	if err := json.Unmarshal(rec.Body.Bytes(), &portRep); err != nil {
		t.Fatal(err)
	}
	if len(portRep.Ports) == 0 {
		t.Fatal("expected diagnosed port targets")
	}

	// 2. Port resolve-gui endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/syncds/ports/resolve-gui", bytes.NewBufferString(`{"targetPort":18484}`))
	srv.postSyncDSPortsResolveGUI(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST ports/resolve-gui = %d: %s", rec.Code, rec.Body.String())
	}
	if got := w.GUI().Address(); got != "127.0.0.1:18484" {
		t.Fatalf("expected updated GUI address 127.0.0.1:18484, got %q", got)
	}

	// 3. Storage health & dry-run + real prune
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/syncds/storage/health", nil)
	srv.getSyncDSStorageHealth(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET storage/health = %d: %s", rec.Code, rec.Body.String())
	}
	var storRep diagnostics.StorageHealthReport
	if err := json.Unmarshal(rec.Body.Bytes(), &storRep); err != nil {
		t.Fatal(err)
	}
	if len(storRep.Folders) != 1 || storRep.TotalVersionsBytes != 1024 {
		t.Fatalf("unexpected storage health: %+v", storRep)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/syncds/storage/prune", bytes.NewBufferString(`{"olderThanDays":30,"dryRun":false}`))
	srv.postSyncDSStoragePrune(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST storage/prune = %d: %s", rec.Code, rec.Body.String())
	}
	var pruneRes diagnostics.PruneResult
	if err := json.Unmarshal(rec.Body.Bytes(), &pruneRes); err != nil {
		t.Fatal(err)
	}
	if pruneRes.DeletedFiles != 1 || pruneRes.ReclaimedBytes != 1024 {
		t.Fatalf("unexpected prune result: %+v", pruneRes)
	}
}

func TestPostSyncDSFolderOpen(t *testing.T) {
	t.Parallel()

	folderDir := t.TempDir()
	cfg := config.New(protocol.LocalDeviceID)
	cfg.Folders = []config.FolderConfiguration{{
		ID:      "docs",
		Label:   "Docs",
		Path:    folderDir,
		Devices: []config.FolderDeviceConfiguration{{DeviceID: protocol.LocalDeviceID}},
	}}
	w := config.Wrap(filepath.Join(t.TempDir(), "config.xml"), cfg, protocol.LocalDeviceID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	var openedPath string
	srv := &service{
		id:  protocol.LocalDeviceID,
		cfg: w,
		openFolderFn: func(p string) error {
			openedPath = p
			return nil
		},
	}

	// 1. Remote non-loopback request is rejected cleanly with 403
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/open", bytes.NewBufferString(`{"folderId":"docs"}`))
	req.RemoteAddr = "203.0.113.42:51234"
	srv.postSyncDSFolderOpen(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback client, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Unknown folderID returns 404
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/open", bytes.NewBufferString(`{"folderId":"missing-folder"}`))
	req.RemoteAddr = "127.0.0.1:51234"
	srv.postSyncDSFolderOpen(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown folderID, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Valid loopback IPv4 & IPv6 requests invoke openFolderFn and return opened=true
	for _, remote := range []string{"127.0.0.1:51234", "[::1]:51234"} {
		openedPath = ""
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/open", bytes.NewBufferString(`{"folderId":"docs"}`))
		req.RemoteAddr = remote
		srv.postSyncDSFolderOpen(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("remote %s: POST folder/open = %d (%s)", remote, rec.Code, rec.Body.String())
		}
		if openedPath != folderDir {
			t.Fatalf("remote %s: expected openedPath=%q, got %q", remote, folderDir, openedPath)
		}
	}
}
