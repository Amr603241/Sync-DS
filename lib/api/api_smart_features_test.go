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
	"strings"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestSmartFeaturesAPIEndpoints(t *testing.T) {
	t.Parallel()
	srv, w, _, _ := newTestBackupService(t)

	// 1. Invite token in /rest/system/profile and /rest/system/invite/parse
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rest/system/profile", nil)
	srv.getSystemProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET profile: %d %s", rec.Code, rec.Body.String())
	}
	var prof ConnectionProfile
	if err := json.Unmarshal(rec.Body.Bytes(), &prof); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(prof.InviteToken, backup.InvitePrefix) {
		t.Fatalf("expected inviteToken with prefix %s, got %q", backup.InvitePrefix, prof.InviteToken)
	}

	parseBody, _ := json.Marshal(inviteParseRequest{Token: prof.InviteToken})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/invite/parse", bytes.NewReader(parseBody))
	srv.postSystemInviteParse(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST invite/parse: %d %s", rec.Code, rec.Body.String())
	}

	// 1b. Quick Bundle with ?folders=... in /rest/system/profile
	fw, err := w.Modify(func(cfg *config.Configuration) {
		cfg.Folders = append(cfg.Folders, config.FolderConfiguration{
			ID:    "bundle-work",
			Label: "Work Bundle",
			Path:  t.TempDir(),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	fw.Wait()

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/profile?folders=bundle-work,missing-folder", nil)
	srv.getSystemProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET profile with folders: %d %s", rec.Code, rec.Body.String())
	}
	var profBundle ConnectionProfile
	_ = json.Unmarshal(rec.Body.Bytes(), &profBundle)
	parsedBundle, err := backup.ParseInviteToken(profBundle.InviteToken)
	if err != nil {
		t.Fatalf("ParseInviteToken bundle: %v", err)
	}
	if len(parsedBundle.Folders) != 1 || parsedBundle.Folders[0].ID != "bundle-work" || parsedBundle.Folders[0].Label != "Work Bundle" {
		t.Fatalf("expected 1 bundle folder hint, got %+v", parsedBundle.Folders)
	}

	// 2. Device roster export & dry-run import & apply
	otherID := protocol.NewDeviceID([]byte{1, 2, 3, 4})
	rosterPayload, _ := json.Marshal(backup.DeviceRoster{
		FormatVersion:  1,
		Type:           backup.RosterType,
		SourceDeviceID: otherID.String(),
		CreatedAt:      time.Now().UTC(),
		Devices: []backup.RosterDevice{{
			DeviceID:  otherID.String(),
			Name:      "Peer Two",
			Addresses: []string{"dynamic"},
		}},
	})
	impBody, _ := json.Marshal(deviceRosterImportRequest{
		DataRaw: string(rosterPayload),
		Mode:    "merge",
		DryRun:  false,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/backup/devices/import", bytes.NewReader(impBody))
	srv.postSystemBackupDevicesImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST backup/devices/import: %d %s", rec.Code, rec.Body.String())
	}
	var impRes backup.RosterImportResult
	_ = json.Unmarshal(rec.Body.Bytes(), &impRes)
	if impRes.Added != 1 {
		t.Fatalf("expected 1 added device, got %+v", impRes)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/backup/devices", nil)
	srv.getSystemBackupDevices(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET backup/devices: %d", rec.Code)
	}

	// 3. Diagnostics endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/diagnostics/devices", nil)
	srv.getSystemDiagnosticsDevices(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET diagnostics/devices: %d %s", rec.Code, rec.Body.String())
	}
	var diagResp struct {
		Devices []diagnostics.DeviceHealth `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &diagResp); err != nil {
		t.Fatal(err)
	}
	if len(diagResp.Devices) != 1 || diagResp.Devices[0].DeviceID != otherID.String() {
		t.Fatalf("unexpected diagnostics: %+v", diagResp.Devices)
	}

	// 4. Bandwidth profiles endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/bandwidth-profile", bytes.NewBufferString(`{"profile":"eco","quietHoursEnabled":true,"quietHoursStart":"22:00","quietHoursEnd":"06:00"}`))
	srv.postSystemBandwidthProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST bandwidth-profile: %d %s", rec.Code, rec.Body.String())
	}
	var bwState bandwidthProfileState
	_ = json.Unmarshal(rec.Body.Bytes(), &bwState)
	if bwState.Profile != "eco" || bwState.MaxSendKbps != 512 || !bwState.QuietHoursEnabled {
		t.Fatalf("unexpected bandwidth profile state: %+v", bwState)
	}
	if got := w.Options().MaxRecvKbps; got != 512 {
		t.Fatalf("config MaxRecvKbps = %d, want 512", got)
	}

	// 4b. Scheduled Bandwidth QoS Rules & Snooze 1h
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/bandwidth-schedule", bytes.NewBufferString(`{
		"schedules": [{
			"id": "work",
			"name": "Office Hours",
			"enabled": true,
			"days": [0,1,2,3,4,5,6],
			"startHHMM": "00:00",
			"endHHMM": "23:59",
			"maxSendKbps": 1024,
			"maxRecvKbps": 2048,
			"profile": "custom"
		}],
		"snoozeMinutes": 60
	}`))
	srv.postSystemBandwidthProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST bandwidth-schedule: %d %s", rec.Code, rec.Body.String())
	}
	var schedState bandwidthProfileState
	_ = json.Unmarshal(rec.Body.Bytes(), &schedState)
	if len(schedState.Schedules) != 1 || !schedState.Snoozed || schedState.SnoozeUntil == "" {
		t.Fatalf("expected 1 schedule with active snooze, got %+v", schedState)
	}

	// 5. Activity feed endpoint with real event logger
	evLogger := events.NewLogger()
	ctx, cancel := context.WithCancel(context.Background())
	go evLogger.Serve(ctx)
	t.Cleanup(cancel)
	sub := evLogger.Subscribe(DefaultEventMask)
	bufSub := events.NewBufferedSubscription(sub, 50)
	srv.eventSubs = map[events.EventType]events.BufferedSubscription{
		DefaultEventMask: bufSub,
	}

	evLogger.Log(events.ItemFinished, map[string]any{
		"folder": "docs",
		"action": "update",
		"item":   "report.pdf",
		"type":   "file",
	})
	time.Sleep(50 * time.Millisecond)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/activity?limit=10", nil)
	srv.getSystemActivity(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET activity: %d %s", rec.Code, rec.Body.String())
	}
	var actResp struct {
		Items []ActivityItem `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &actResp)
	if len(actResp.Items) == 0 || actResp.Items[0].ItemPath != "report.pdf" || actResp.Items[0].Action != "synced" {
		t.Fatalf("unexpected activity items: %+v", actResp.Items)
	}
	_ = config.CurrentVersion
}
