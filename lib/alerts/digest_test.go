// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package alerts

import (
	"strings"
	"testing"
	"time"
)

func TestBuildAndFormatFleetDigest(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 30, 0, 0, time.UTC)
	d := BuildFleetDigest(FleetDigestInput{
		Period:           "daily",
		DeviceName:       "HQ-NAS",
		Version:          "v5.2.0-ds.1",
		FolderCount:      6,
		OutOfSyncFolders: 1,
		DeviceCount:      4,
		OnlineDevices:    3,
		TotalBytesSynced: 25 << 30,
		RecentAlertCount: 2,
		GeneratedAt:      now,
	})
	if d.Period != "daily" {
		t.Fatalf("expected daily period, got %q", d.Period)
	}
	if d.OfflineDevices != 1 {
		t.Fatalf("expected 1 offline device, got %d", d.OfflineDevices)
	}
	if !strings.Contains(d.Summary, "HQ-NAS") || !strings.Contains(d.Summary, "6") {
		t.Fatalf("unexpected digest summary: %q", d.Summary)
	}
	tg := FormatDigestTelegram(d, "markdown")
	if !strings.Contains(tg, "Sync DS Fleet Digest") || !strings.Contains(tg, "HQ-NAS") {
		t.Fatalf("unexpected telegram digest: %q", tg)
	}
	email := FormatDigestEmail(d, "html")
	if !strings.Contains(email, "<html") || !strings.Contains(email, "HQ-NAS") {
		t.Fatalf("unexpected html email digest: %q", email)
	}
}
