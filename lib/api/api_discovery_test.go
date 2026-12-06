// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/lib/discover"
	discovermocks "github.com/syncthing/syncthing/lib/discover/mocks"
	modelmocks "github.com/syncthing/syncthing/lib/model/mocks"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestClassifyDiscoveryLocality(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		addrs []string
		want  string
	}{
		{name: "lan_ipv4", addrs: []string{"tcp://192.168.1.25:22000"}, want: "lan"},
		{name: "wan_ipv4", addrs: []string{"quic://198.51.100.10:22000"}, want: "wan"},
		{name: "relay", addrs: []string{"relay://198.51.100.20:22067/?id=ABC"}, want: "relay"},
		{name: "lan_preferred_over_relay", addrs: []string{"relay://198.51.100.20:22067", "tcp://10.0.0.5:22000"}, want: "lan"},
		{name: "empty", addrs: nil, want: "unknown"},
	}

	for _, tc := range cases {
		if got := classifyDiscoveryLocality(tc.addrs); got != tc.want {
			t.Errorf("%s: classifyDiscoveryLocality(%v) = %q, want %q", tc.name, tc.addrs, got, tc.want)
		}
	}
}

func TestSystemDiscoveryBackwardCompatAndEnriched(t *testing.T) {
	t.Parallel()

	lanDev, _ := protocol.DeviceIDFromString("GYRZZQB-IRNPV4Z-T7TC52W-EQYJ3TT-FDQW6MW-DFLMU42-SSSU6EM-FBK2VAY")
	pendingDev, _ := protocol.DeviceIDFromString("LGFPDIT-7SKNNJL-VJZA4FC-7QNCRKA-CE753K7-2BW5QDK-2FOZ7FR-FEP57QJ")

	discMock := &discovermocks.Manager{}
	discMock.CacheReturns(map[protocol.DeviceID]discover.CacheEntry{
		lanDev: {Addresses: []string{"tcp://192.168.1.44:22000"}},
	})

	now := time.Now().UTC().Truncate(time.Second)
	modMock := &modelmocks.Model{}
	modMock.PendingDevicesReturns(map[protocol.DeviceID]db.ObservedDevice{
		pendingDev: {
			Name:    "Pixel Tablet",
			Address: "198.51.100.55:22000",
			Time:    now,
		},
	}, nil)

	srv := &service{
		discoverer: discMock,
		model:      modMock,
	}

	// 1. Default endpoint remains backward-compatible
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rest/system/discovery", nil)
	srv.getSystemDiscovery(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /rest/system/discovery = %d, want 200", rec.Code)
	}
	var legacy map[string]discover.CacheEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &legacy); err != nil {
		t.Fatal(err)
	}
	if _, ok := legacy[lanDev.String()]; !ok {
		t.Fatalf("expected %s in legacy discovery response", lanDev)
	}
	if _, ok := legacy[pendingDev.String()]; ok {
		t.Fatalf("did not expect pending-only device in legacy discovery response")
	}

	// 2. Enriched endpoint merges discovery cache + pending devices with locality
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/discovery?enriched=true", nil)
	srv.getSystemDiscovery(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /rest/system/discovery?enriched=true = %d, want 200", rec.Code)
	}
	var enriched map[string]enrichedDiscoveryEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &enriched); err != nil {
		t.Fatal(err)
	}
	if got := enriched[lanDev.String()].Locality; got != "lan" {
		t.Fatalf("lanDev locality = %q, want lan", got)
	}
	pendEntry, ok := enriched[pendingDev.String()]
	if !ok || !pendEntry.Pending || pendEntry.Name != "Pixel Tablet" {
		t.Fatalf("unexpected pending enriched entry: %+v", pendEntry)
	}
}
