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

func TestClassifyDirectFailureCauses(t *testing.T) {
	baseOpts := config.OptionsConfiguration{
		NATEnabled:       true,
		GlobalAnnEnabled: true,
		LocalAnnEnabled:  true,
		RelaysEnabled:    true,
	}

	cases := []struct {
		name       string
		natType    string
		dialErrs   map[string]string
		opts       config.OptionsConfiguration
		discovered []string
		wantReason string
		wantFix    string
	}{
		{
			name:       "symmetric nat",
			natType:    "Symmetric NAT",
			opts:       baseOpts,
			discovered: []string{"quic://203.0.113.10:22000"},
			wantReason: "symmetric_nat",
			wantFix:    "enable_upnp_or_port_forward",
		},
		{
			name:       "firewall blocked timeout",
			natType:    "Full Cone NAT",
			dialErrs:   map[string]string{"tcp://192.168.1.50:22000": "i/o timeout"},
			opts:       baseOpts,
			discovered: []string{"tcp://192.168.1.50:22000"},
			wantReason: "firewall_blocked",
			wantFix:    "run_firewall_repair",
		},
		{
			name:       "upnp disabled",
			natType:    "Unknown",
			opts:       config.OptionsConfiguration{NATEnabled: false, GlobalAnnEnabled: true, LocalAnnEnabled: true, RelaysEnabled: true},
			discovered: []string{"quic://198.51.100.4:22000"},
			wantReason: "upnp_disabled",
			wantFix:    "enable_upnp",
		},
		{
			name:       "no external direct address",
			natType:    "Port Restricted NAT",
			opts:       baseOpts,
			discovered: []string{"relay://198.51.100.99:22067"},
			wantReason: "no_external_addr",
			wantFix:    "refresh_discovery",
		},
		{
			name:       "discovery disabled",
			natType:    "Unknown",
			opts:       config.OptionsConfiguration{NATEnabled: true, RelaysEnabled: true},
			discovered: nil,
			wantReason: "discovery_disabled",
			wantFix:    "enable_discovery",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, fix := ClassifyDirectFailure(tc.natType, tc.dialErrs, tc.opts, tc.discovered)
			if reason != tc.wantReason || fix != tc.wantFix {
				t.Fatalf("got (%q, %q), want (%q, %q)", reason, fix, tc.wantReason, tc.wantFix)
			}
		})
	}
}

func TestFleetSummaryIncludesRTTAndDirectBlockReason(t *testing.T) {
	localID := protocol.DeviceID{1}
	peerRelay := protocol.DeviceID{2}
	peerQUIC := protocol.DeviceID{3}

	conns := map[string]model.ConnectionStats{
		peerRelay.String(): {
			Connected: true,
			Type:      "relay-client",
			Address:   "relay://198.51.100.2:22067",
			RTTMs:     142.5,
		},
		peerQUIC.String(): {
			Connected: true,
			Type:      "quic-client",
			Address:   "192.168.1.25:22000",
			IsLocal:   true,
			RTTMs:     1.8,
		},
	}

	devices := map[protocol.DeviceID]config.DeviceConfiguration{
		peerRelay: {DeviceID: peerRelay, Name: "Branch-Office", Addresses: []string{"dynamic"}},
		peerQUIC:  {DeviceID: peerQUIC, Name: "Studio-Workstation", Addresses: []string{"dynamic"}},
	}

	summary := BuildFleetSummary(FleetInput{
		LocalID:  localID,
		Devices:  devices,
		Options:  config.OptionsConfiguration{NATEnabled: true, GlobalAnnEnabled: true, LocalAnnEnabled: true, RelaysEnabled: true},
		NATType:  "Symmetric NAT",
		Connections: conns,
		DiscoveryCache: map[protocol.DeviceID][]string{
			peerRelay: {"quic://203.0.113.5:22000"},
		},
	})

	byID := make(map[string]FleetDevice, len(summary.Devices))
	for _, d := range summary.Devices {
		byID[d.DeviceID] = d
	}

	relayDev := byID[peerRelay.String()]
	if relayDev.DirectBlockReason != "symmetric_nat" || relayDev.FixAction != "enable_upnp_or_port_forward" {
		t.Fatalf("unexpected relay diagnostics: reason=%q fix=%q", relayDev.DirectBlockReason, relayDev.FixAction)
	}
	if relayDev.RTTMs != 142.5 {
		t.Fatalf("relay RTTMs = %v, want 142.5", relayDev.RTTMs)
	}

	quicDev := byID[peerQUIC.String()]
	if quicDev.RTTMs != 1.8 {
		t.Fatalf("quic RTTMs = %v, want 1.8", quicDev.RTTMs)
	}
}
