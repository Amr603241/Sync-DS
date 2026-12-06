// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package tray

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComputeIconStateAndNotifications(t *testing.T) {
	t.Parallel()
	loc := GetStrings("ar")

	if got := ComputeIconState(Snapshot{APIReachable: false}); got != StatePaused {
		t.Fatalf("unreachable API state = %s, want paused", got)
	}
	if got := ComputeIconState(Snapshot{APIReachable: true, PausedAll: true, SyncingFolders: 1}); got != StatePaused {
		t.Fatalf("paused state = %s, want paused", got)
	}
	if got := ComputeIconState(Snapshot{APIReachable: true, ConflictCount: 2, SyncingFolders: 1}); got != StateConflictError {
		t.Fatalf("conflict state = %s, want conflict_error", got)
	}
	if got := ComputeIconState(Snapshot{APIReachable: true, SyncingFolders: 1, CompletionPct: 45}); got != StateSyncing {
		t.Fatalf("syncing state = %s, want syncing", got)
	}
	if got := ComputeIconState(Snapshot{APIReachable: true, NewerAvailable: true, LatestVersion: "v3.1.1-ds.1"}); got != StateUpdateAvailable {
		t.Fatalf("update state = %s, want update_available", got)
	}
	if got := ComputeIconState(Snapshot{APIReachable: true, CompletionPct: 100}); got != StateIdle {
		t.Fatalf("idle state = %s, want idle", got)
	}

	// Tooltip stays within Win32 127 char limit
	tip := BuildTooltip(Snapshot{APIReachable: true, SyncingFolders: 1, CompletionPct: 68, InRateBps: 2_500_000, OutRateBps: 512_000}, loc)
	if len([]rune(tip)) > 127 || !strings.Contains(tip, "68%") {
		t.Fatalf("unexpected tooltip %q", tip)
	}

	// Sync complete notification
	notif := DetectNotification(
		Snapshot{APIReachable: true, SyncingFolders: 1},
		Snapshot{APIReachable: true, SyncingFolders: 0, CompletionPct: 100},
		loc,
	)
	if notif == nil || notif.IsWarning || !strings.Contains(notif.Title, "Sync DS") {
		t.Fatalf("expected sync done notification, got %+v", notif)
	}

	// Conflict notification overrides with warning
	notif = DetectNotification(
		Snapshot{APIReachable: true, ConflictCount: 0},
		Snapshot{APIReachable: true, ConflictCount: 3},
		loc,
	)
	if notif == nil || !notif.IsWarning || !strings.Contains(notif.Body, "3") {
		t.Fatalf("expected conflict warning notification, got %+v", notif)
	}
}

func TestResolveConnectionConfigAndClient(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	cfgXML := `<configuration><gui tls="false"><address>127.0.0.1:18384</address><apikey>test-secret-key</apikey></gui></configuration>`
	if err := os.WriteFile(filepath.Join(home, "config.xml"), []byte(cfgXML), 0o600); err != nil {
		t.Fatal(err)
	}

	baseURL, key := ResolveConnectionConfig(Options{HomeDir: home})
	if baseURL != "http://127.0.0.1:18384" || key != "test-secret-key" {
		t.Fatalf("ResolveConnectionConfig got url=%q key=%q", baseURL, key)
	}

	var gotHeaderKey string
	var pausedRequested bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaderKey = r.Header.Get("X-API-Key")
		switch r.URL.Path {
		case "/rest/system/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"guiLanguage": "ar"})
		case "/rest/system/version":
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "v3.1.0-ds.1"})
		case "/rest/system/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": map[string]any{"inBytesTotal": 1000, "outBytesTotal": 2000},
				"connections": map[string]any{
					"DEV1": map[string]any{"connected": true},
					"DEV2": map[string]any{"connected": false},
				},
			})
		case "/rest/config/folders":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "docs", "paused": false}})
		case "/rest/db/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "syncing", "needTotalItems": 4})
		case "/rest/db/completion":
			_ = json.NewEncoder(w).Encode(map[string]any{"completion": 72.5})
		case "/rest/system/conflicts":
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 0})
		case "/rest/system/upgrade":
			_ = json.NewEncoder(w).Encode(map[string]any{"running": "v3.1.0-ds.1", "latest": "v3.1.0-ds.1", "newer": false})
		case "/rest/system/profile":
			_ = json.NewEncoder(w).Encode(map[string]any{"inviteToken": "STINV1-TEST-TOKEN"})
		case "/rest/system/pause":
			pausedRequested = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, key)
	client.ServiceMgr = nil
	snap := client.FetchSnapshot(context.Background())
	if !snap.APIReachable || snap.State != StateSyncing || snap.ConnectedDevices != 1 || snap.TotalDevices != 2 {
		t.Fatalf("unexpected fetched snapshot: %+v", snap)
	}
	if gotHeaderKey != "test-secret-key" {
		t.Fatalf("expected X-API-Key header, got %q", gotHeaderKey)
	}

	tok, err := client.CreateInviteToken(context.Background())
	if err != nil || tok != "STINV1-TEST-TOKEN" {
		t.Fatalf("CreateInviteToken got %q, err=%v", tok, err)
	}
	if err := client.TogglePauseAll(context.Background(), true); err != nil || !pausedRequested {
		t.Fatalf("TogglePauseAll failed: err=%v paused=%v", err, pausedRequested)
	}
}
