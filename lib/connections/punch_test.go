// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

func TestHolePunchCoordinatorAndRouteClassification(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	coord := NewHolePunchCoordinator()

	from := protocol.LocalDeviceID
	to := protocol.DeviceID{1, 2, 3, 4}

	offer, err := coord.CreateOffer(from, to, "203.0.113.10:22000", now)
	if err != nil {
		t.Fatalf("CreateOffer failed: %v", err)
	}
	if offer.Nonce == "" {
		t.Fatal("expected non-empty nonce")
	}

	res, err := coord.HandleAck(PeerPunchAck{
		FromDevice: to.String(),
		ToDevice:   from.String(),
		PublicAddr: "198.51.100.25:22000",
		Nonce:      offer.Nonce,
		Accepted:   true,
	}, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("HandleAck failed: %v", err)
	}
	if !res.Ready || res.DirectCandidate != "quic://198.51.100.25:22000" || res.RouteType != "QUIC Direct" {
		t.Fatalf("unexpected punch result: %+v", res)
	}

	if got := ClassifyLiveRoute("tcp://192.168.1.20:22000"); got != "LAN" {
		t.Fatalf("expected LAN, got %s", got)
	}
	if got := ClassifyLiveRoute("relay://198.51.100.1:22067"); got != "Relay" {
		t.Fatalf("expected Relay, got %s", got)
	}
}
