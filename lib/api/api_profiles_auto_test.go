// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestAutoNetworkProfileSwitcherHysteresis(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfgPath := filepath.Join(t.TempDir(), "config.xml")
	cfg := config.New(protocol.LocalDeviceID)
	cfg.Options.AutoNetworkProfileEnabled = true
	cfg.Options.BandwidthProfile = "eco"
	cfg.Options.MaxSendKbps = 512
	cfg.Options.MaxRecvKbps = 512
	w := config.Wrap(cfgPath, cfg, protocol.LocalDeviceID, events.NoopLogger)
	go w.Serve(ctx)

	srv := &service{cfg: w}
	stab := osutil.NewNetworkStabilizer(15 * time.Second)
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	// Initial Office LAN observation -> unlimited preset (0/0).
	switched := srv.applyAutoNetworkProfile(osutil.NetworkSnapshot{Category: osutil.NetOfficeLAN, PrivateLAN: true}, t0, stab)
	if !switched || w.Options().BandwidthProfile != "unlimited" {
		t.Fatalf("initial office_lan: switched=%v profile=%q", switched, w.Options().BandwidthProfile)
	}

	// Brief 5s flip to metered -> must NOT switch yet.
	if srv.applyAutoNetworkProfile(osutil.NetworkSnapshot{Category: osutil.NetMetered, Metered: true}, t0.Add(5*time.Second), stab) {
		t.Fatal("expected 5s flip not to switch profile immediately")
	}

	// Sustained metered for 15s -> switches to eco (512/512).
	if srv.applyAutoNetworkProfile(osutil.NetworkSnapshot{Category: osutil.NetMetered, Metered: true}, t0.Add(19*time.Second), stab) {
		t.Fatal("expected 14s elapsed not to switch yet")
	}
	if !srv.applyAutoNetworkProfile(osutil.NetworkSnapshot{Category: osutil.NetMetered, Metered: true}, t0.Add(20*time.Second), stab) {
		t.Fatal("expected switch to eco after 15s metered stability")
	}
	opts := w.Options()
	if opts.BandwidthProfile != "eco" || opts.MaxSendKbps != 512 || opts.MaxRecvKbps != 512 {
		t.Fatalf("after metered switch: profile=%q send=%d recv=%d", opts.BandwidthProfile, opts.MaxSendKbps, opts.MaxRecvKbps)
	}

	// When disabled, updates must not alter bandwidth profile.
	waiter, _ := w.Modify(func(c *config.Configuration) { c.Options.AutoNetworkProfileEnabled = false })
	waiter.Wait()
	if srv.applyAutoNetworkProfile(osutil.NetworkSnapshot{Category: osutil.NetHome, PrivateLAN: true}, t0.Add(60*time.Second), stab) {
		t.Fatal("expected no switch when AutoNetworkProfileEnabled is false")
	}
}
