// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestBuildFleetSummary(t *testing.T) {
	t.Parallel()

	localID := protocol.NewDeviceID([]byte{1})
	lanID := protocol.NewDeviceID([]byte{2})
	relayID := protocol.NewDeviceID([]byte{3})
	offlineID := protocol.NewDeviceID([]byte{4})

	devices := map[protocol.DeviceID]config.DeviceConfiguration{
		localID:   {DeviceID: localID, Name: "ThisPC"},
		lanID:     {DeviceID: lanID, Name: "Office-NAS"},
		relayID:   {DeviceID: relayID, Name: "Laptop-Remote"},
		offlineID: {DeviceID: offlineID, Name: "Backup-Node", Paused: false},
	}

	lanConn := model.ConnectionStats{
		Connected: true,
		IsLocal:   true,
		Type:      "tcp-client",
		Address:   "192.168.1.50:22000",
	}
	lanConn.InBytesTotal = 1024
	lanConn.OutBytesTotal = 2048

	conns := map[string]model.ConnectionStats{
		lanID.String(): lanConn,
		relayID.String(): {
			Connected: true,
			IsLocal:   false,
			Type:      "relay-client",
			Address:   "relay://203.0.113.10:22067",
		},
	}

	completions := map[protocol.DeviceID]FleetCompletionInput{
		lanID:     {CompletionPct: 100, NeedBytes: 0, NeedItems: 0},
		relayID:   {CompletionPct: 72.5, NeedBytes: 5_000_000, NeedItems: 12},
		offlineID: {CompletionPct: 50.0, NeedBytes: 12_000_000, NeedItems: 4},
	}

	sum := BuildFleetSummary(FleetInput{
		LocalID:       localID,
		Devices:       devices,
		Options:       config.OptionsConfiguration{},
		Connections:   conns,
		Completions:   completions,
		ConflictCount: 3,
		FolderCount:   5,
	})

	if sum.TotalDevices != 3 {
		t.Fatalf("TotalDevices = %d, want 3", sum.TotalDevices)
	}
	if sum.ConnectedCount != 2 {
		t.Fatalf("ConnectedCount = %d, want 2", sum.ConnectedCount)
	}
	if sum.LANCount != 1 || sum.RelayCount != 1 || sum.WANCount != 0 || sum.DisconnectedCount != 1 {
		t.Fatalf("unexpected link counts: %+v", sum)
	}
	if sum.ConflictCount != 3 || sum.FolderCount != 5 {
		t.Fatalf("unexpected conflict/folder counts: %+v", sum)
	}
	if len(sum.Devices) != 3 {
		t.Fatalf("expected 3 devices, got %d", len(sum.Devices))
	}
	// Connected LAN device should sort cleanly and reflect 100% completion
	var foundRelay bool
	for _, d := range sum.Devices {
		if d.DeviceID == relayID.String() {
			foundRelay = true
			if d.CompletionPct != 72.5 || d.NeedBytes != 5_000_000 || d.LinkClass != "relay" {
				t.Fatalf("unexpected relay fleet device: %+v", d)
			}
		}
	}
	if !foundRelay {
		t.Fatalf("relay device missing from summary")
	}
}
