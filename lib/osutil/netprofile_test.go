// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"context"
	"testing"
	"time"
)

func TestClassifyNetworkInputs(t *testing.T) {
	cases := []struct {
		name         string
		ifaceName    string
		meteredFlag  bool
		domainJoined bool
		privateLAN   bool
		want         NetworkCategory
	}{
		{name: "explicit metered flag", ifaceName: "Wi-Fi", meteredFlag: true, privateLAN: true, want: NetMetered},
		{name: "usb tethering interface", ifaceName: "Remote NDIS based Internet Sharing Device", privateLAN: true, want: NetMetered},
		{name: "cellular wwan", ifaceName: "Cellular wwan0", privateLAN: false, want: NetMetered},
		{name: "domain office lan", ifaceName: "Ethernet", domainJoined: true, privateLAN: true, want: NetOfficeLAN},
		{name: "private home lan", ifaceName: "Wi-Fi", privateLAN: true, want: NetHome},
		{name: "no private lan", ifaceName: "eth0", privateLAN: false, want: NetUnknown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := classifyNetworkHints(tc.ifaceName, tc.meteredFlag, tc.domainJoined, tc.privateLAN, "")
			if snap.Category != tc.want {
				t.Fatalf("got category %q, want %q", snap.Category, tc.want)
			}
		})
	}
}

func TestNetworkStabilizerHysteresis(t *testing.T) {
	stab := NewNetworkStabilizer(15 * time.Second)
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	// First reading is accepted immediately as initial baseline.
	cat, changed := stab.Observe(NetworkSnapshot{Category: NetHome, PrivateLAN: true}, t0)
	if !changed || cat != NetHome {
		t.Fatalf("initial observe: got (%q, %v), want (%q, true)", cat, changed, NetHome)
	}

	// Transient metered flip at +5s must NOT trigger an immediate switch.
	cat, changed = stab.Observe(NetworkSnapshot{Category: NetMetered, Metered: true}, t0.Add(5*time.Second))
	if changed || cat != NetHome {
		t.Fatalf("transient +5s: got (%q, %v), want (%q, false)", cat, changed, NetHome)
	}

	// Transient back to NetHome at +10s cancels pending NetMetered transition.
	cat, changed = stab.Observe(NetworkSnapshot{Category: NetHome, PrivateLAN: true}, t0.Add(10*time.Second))
	if changed || cat != NetHome {
		t.Fatalf("reset to home: got (%q, %v), want (%q, false)", cat, changed, NetHome)
	}

	// Sustained NetMetered for >= 15s triggers switch.
	stab.Observe(NetworkSnapshot{Category: NetMetered, Metered: true}, t0.Add(20*time.Second))
	cat, changed = stab.Observe(NetworkSnapshot{Category: NetMetered, Metered: true}, t0.Add(34*time.Second))
	if changed || cat != NetHome {
		t.Fatalf("at 14s elapsed: got (%q, %v), want (%q, false)", cat, changed, NetHome)
	}
	cat, changed = stab.Observe(NetworkSnapshot{Category: NetMetered, Metered: true}, t0.Add(35*time.Second))
	if !changed || cat != NetMetered {
		t.Fatalf("at 15s elapsed: got (%q, %v), want (%q, true)", cat, changed, NetMetered)
	}
}

func TestDetectNetworkSnapshotSmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	snap := DetectNetworkSnapshot(ctx)
	switch snap.Category {
	case NetOfficeLAN, NetHome, NetMetered, NetUnknown:
	default:
		t.Fatalf("invalid category: %q", snap.Category)
	}
}
