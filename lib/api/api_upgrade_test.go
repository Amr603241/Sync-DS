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
	"path/filepath"
	"runtime"
	"testing"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/upgrade"
)

func TestScheduledBackupAndRedaction(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)
	targetDir := filepath.Join(t.TempDir(), "cloud-sync-backups")

	waiter, err := w.Modify(func(cfg *config.Configuration) {
		cfg.Options.ScheduledBackupEnabled = true
		cfg.Options.ScheduledBackupInterval = "daily"
		cfg.Options.ScheduledBackupDir = targetDir
		cfg.Options.ScheduledBackupPassphrase = "top-secret-schedule-pass"
		cfg.Options.ScheduledBackupRetention = 3
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter.Wait()

	// Redacted config for support bundle must never leak scheduled backup passphrase
	redacted := getRedactedConfig(srv)
	if redacted.Options.ScheduledBackupPassphrase != "REDACTED" {
		t.Fatalf("expected REDACTED scheduled passphrase, got %q", redacted.Options.ScheduledBackupPassphrase)
	}

	// Trigger immediate scheduled backup run via POST /rest/system/backup/schedule/run
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/backup/schedule/run", bytes.NewBufferString(`{}`))
	srv.postSystemBackupScheduleRun(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST backup/schedule/run: %d %s", rec.Code, rec.Body.String())
	}
	var st backup.ScheduleStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.LastEncrypted || st.LastFile == "" || !st.HasPassphrase {
		t.Fatalf("unexpected schedule status: %+v", st)
	}

	// GET /rest/system/backup/schedule returns persisted state
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/backup/schedule", nil)
	srv.getSystemBackupSchedule(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET backup/schedule: %d", rec.Code)
	}
	var got backup.ScheduleStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.LastFile != st.LastFile {
		t.Fatalf("persisted lastFile mismatch: %q != %q", got.LastFile, st.LastFile)
	}
}

func TestGetSystemUpgradeMetadata(t *testing.T) {
	defer upgrade.SetAllowInsecureUpgradeURLsForTest(true)()
	srv, w, _, _ := newTestBackupService(t)

	osName := runtime.GOOS
	if osName == "darwin" {
		osName = "macos"
	}
	assetName := "sync-ds-" + osName + "-" + runtime.GOARCH + "-v99.0.0.zip"

	mockGitHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]upgrade.Release{
			{
				Tag:         "v99.0.0",
				Name:        "Sync DS v99.0.0",
				Body:        "## Highlights\n- Scheduled backup & ETA",
				PublishedAt: "2026-12-06T00:00:00Z",
				HTMLURL:     "https://github.com/amr603241/Sync-DS/releases/tag/v99.0.0",
				Assets:      []upgrade.Asset{{Name: assetName, URL: "https://example.com/" + assetName}},
			},
		})
	}))
	defer mockGitHub.Close()

	waiter, err := w.Modify(func(cfg *config.Configuration) {
		cfg.Options.ReleasesURL = mockGitHub.URL
	})
	if err != nil {
		t.Fatal(err)
	}
	waiter.Wait()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rest/system/upgrade", nil)
	srv.getSystemUpgrade(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET system/upgrade: %d %s", rec.Code, rec.Body.String())
	}

	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res["latest"] != "v99.0.0" || res["releaseNotes"] != "## Highlights\n- Scheduled backup & ETA" {
		t.Fatalf("unexpected upgrade payload: %+v", res)
	}
	if res["repoURL"] != "https://github.com/amr603241/Sync-DS" {
		t.Fatalf("unexpected repoURL: %v", res["repoURL"])
	}
}
