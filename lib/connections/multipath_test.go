// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestClassifyRouteRankOrdering(t *testing.T) {
	isLAN := func(host string) bool {
		return host == "192.168.1.50:22000"
	}

	lanC := ClassifyRouteCandidate("quic://192.168.1.50:22000", isLAN)
	quicWanC := ClassifyRouteCandidate("quic://203.0.113.10:22000", isLAN)
	tcpWanC := ClassifyRouteCandidate("tcp://203.0.113.10:22000", isLAN)
	relayC := ClassifyRouteCandidate("relay://198.51.100.2:22067/?id=ABC", isLAN)

	if lanC.Kind != RouteKindLAN || lanC.PriorityRank != 0 || !lanC.IsLAN {
		t.Fatalf("expected LAN rank 0, got %+v", lanC)
	}
	if quicWanC.Kind != RouteKindQUIC || quicWanC.PriorityRank != 1 {
		t.Fatalf("expected QUIC Direct rank 1, got %+v", quicWanC)
	}
	if tcpWanC.Kind != RouteKindTCP || tcpWanC.PriorityRank != 2 {
		t.Fatalf("expected TCP Direct rank 2, got %+v", tcpWanC)
	}
	if relayC.Kind != RouteKindRelay || relayC.PriorityRank != 3 || !relayC.IsRelay {
		t.Fatalf("expected Relay rank 3, got %+v", relayC)
	}

	candidates := []RouteCandidate{relayC, tcpWanC, quicWanC, lanC}
	SortRouteCandidates(candidates, "")
	if candidates[0].Address != lanC.Address ||
		candidates[1].Address != quicWanC.Address ||
		candidates[2].Address != tcpWanC.Address ||
		candidates[3].Address != relayC.Address {
		t.Fatalf("unexpected route sort order: %+v", candidates)
	}
}

func TestMultiPathTrackerPinAndAutoFailover(t *testing.T) {
	devID := protocol.DeviceID{1, 2, 3, 4}
	pinned := "tcp://203.0.113.55:22000"
	lan := "quic://192.168.1.55:22000"
	relay := "relay://198.51.100.7:22067"

	tracker := newMultiPathTracker(func(host string) bool {
		return host == "192.168.1.55:22000"
	})

	// When pinned route is healthy, it outranks even LAN in candidate ordering.
	now := time.Now()
	cands := []RouteCandidate{
		ClassifyRouteCandidate(relay, tracker.isLANHost),
		ClassifyRouteCandidate(lan, tracker.isLANHost),
		ClassifyRouteCandidate(pinned, tracker.isLANHost),
	}
	tracker.ApplyState(devID, cands, pinned, now)
	if cands[0].Address != pinned || !cands[0].Pinned {
		t.Fatalf("expected pinned route first when healthy, got %+v", cands)
	}

	// Simulate pinned route dial failure -> enters failover cooldown and drops behind healthy candidates.
	tracker.RecordDialFailure(devID, pinned, errors.New("connection refused"), now)
	if !tracker.IsInCooldown(devID, pinned, now.Add(5*time.Second)) {
		t.Fatal("expected failed pinned address to be in failover cooldown")
	}

	ordered := tracker.OrderDialAddresses(devID, []string{relay, pinned, lan}, pinned, now.Add(5*time.Second))
	if len(ordered) != 3 {
		t.Fatalf("expected 3 ordered addresses, got %d", len(ordered))
	}
	if ordered[0] != lan {
		t.Fatalf("expected automatic failover to LAN (%s) first, got %v", lan, ordered)
	}
	if ordered[len(ordered)-1] != pinned {
		t.Fatalf("expected failing pinned route to move to fallback tail, got %v", ordered)
	}

	// Once cooldown expires and pinned succeeds, it regains priority.
	afterCooldown := now.Add(multiPathCooldownDuration + time.Second)
	tracker.RecordDialSuccess(devID, pinned, 4*time.Millisecond, afterCooldown)
	orderedAfter := tracker.OrderDialAddresses(devID, []string{relay, pinned, lan}, pinned, afterCooldown)
	if orderedAfter[0] != pinned {
		t.Fatalf("expected recovered pinned address to regain first place, got %v", orderedAfter)
	}
}

func TestMultiPathProbeRoutesRanksAndRecordsLatency(t *testing.T) {
	devID := protocol.DeviceID{9, 8, 7}
	tracker := newMultiPathTracker(func(host string) bool {
		return host == "10.0.0.5:22000"
	})
	tracker.probeFn = func(_ context.Context, uri *url.URL) (time.Duration, error) {
		switch uri.Scheme + "://" + uri.Host {
		case "tcp://10.0.0.5:22000":
			return 2 * time.Millisecond, nil
		case "quic://198.51.100.8:22000":
			return 18 * time.Millisecond, nil
		case "relay://198.51.100.9:22067":
			return 0, errors.New("relay unreachable")
		default:
			return 10 * time.Millisecond, nil
		}
	}

	routes, err := tracker.Probe(context.Background(), devID, []string{
		"relay://198.51.100.9:22067",
		"quic://198.51.100.8:22000",
		"tcp://10.0.0.5:22000",
	}, "", config.DeviceConfiguration{DeviceID: devID})
	if err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if len(routes) != 3 {
		t.Fatalf("expected 3 probed routes, got %d", len(routes))
	}
	if routes[0].Address != "tcp://10.0.0.5:22000" || !routes[0].Reachable || routes[0].LatencyMs <= 0 {
		t.Fatalf("expected LAN route first and reachable, got %+v", routes[0])
	}
	if routes[2].Address != "relay://198.51.100.9:22067" || routes[2].Reachable || routes[2].LastError == "" {
		t.Fatalf("expected unreachable relay last with error, got %+v", routes[2])
	}
}
