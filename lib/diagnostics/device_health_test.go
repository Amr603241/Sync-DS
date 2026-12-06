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

func TestBuildDeviceHealthClassification(t *testing.T) {
	t.Parallel()

	localID := protocol.NewDeviceID([]byte{1})
	peerLAN := protocol.NewDeviceID([]byte{2})
	peerTimeout := protocol.NewDeviceID([]byte{3})
	peerPaused := protocol.NewDeviceID([]byte{4})

	devices := map[protocol.DeviceID]config.DeviceConfiguration{
		localID:     {DeviceID: localID, Name: "Self"},
		peerLAN:     {DeviceID: peerLAN, Name: "LAN Peer", Addresses: []string{"dynamic"}},
		peerTimeout: {DeviceID: peerTimeout, Name: "Timeout Peer", Addresses: []string{"tcp://10.0.0.2:22000"}},
		peerPaused:  {DeviceID: peerPaused, Name: "Paused Peer", Paused: true},
	}
	conns := map[string]model.ConnectionStats{
		peerLAN.String(): {
			Connected: true,
			Type:      "tcp-client",
			IsLocal:   true,
			Address:   "192.168.1.50:22000",
		},
	}
	dialStatus := map[string]string{
		"tcp://10.0.0.2:22000": "i/o timeout",
	}
	opts := config.OptionsConfiguration{
		RelaysEnabled:    true,
		GlobalAnnEnabled: true,
		LocalAnnEnabled:  true,
	}

	res := BuildDeviceHealth(localID, devices, opts, conns, dialStatus, nil, protocol.EmptyDeviceID)
	if len(res) != 3 {
		t.Fatalf("expected 3 remote diagnostics, got %d", len(res))
	}

	byID := make(map[string]DeviceHealth, len(res))
	for _, item := range res {
		byID[item.DeviceID] = item
	}
	if byID[peerLAN.String()].ReasonCode != "connected_lan" {
		t.Fatalf("expected connected_lan, got %+v", byID[peerLAN.String()])
	}
	if byID[peerTimeout.String()].ReasonCode != "dial_timeout" {
		t.Fatalf("expected dial_timeout, got %+v", byID[peerTimeout.String()])
	}
	if byID[peerPaused.String()].ReasonCode != "paused" {
		t.Fatalf("expected paused, got %+v", byID[peerPaused.String()])
	}
}
