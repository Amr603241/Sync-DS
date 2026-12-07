// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

func findStep(t *testing.T, rep DoctorReport, id string) DoctorStep {
	t.Helper()
	for _, s := range rep.Steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("step %q not found in report %+v", id, rep.Steps)
	return DoctorStep{}
}

func TestConnectionDoctorRunsAllStepsInOrder(t *testing.T) {
	dev := protocol.DeviceID{4, 2}
	var order []string
	natEnabled := false
	deps := DoctorDeps{
		NATEnabled: func() bool { return natEnabled },
		EnableNAT: func() error {
			order = append(order, "nat")
			natEnabled = true
			return nil
		},
		NATType:   func() string { return "Port restricted NAT" },
		IsWindows: true,
		RepairFirewall: func() error {
			order = append(order, "firewall")
			return nil
		},
		TriggerDiscovery: func(id protocol.DeviceID) {
			order = append(order, "discovery")
			if id != dev {
				t.Errorf("discovery triggered for wrong device %v", id)
			}
		},
		ForceDirectUpgrade: func(id protocol.DeviceID) bool {
			order = append(order, "upgrade")
			return true
		},
	}

	rep := RunConnectionDoctor(context.Background(), dev, deps)
	want := []string{"nat", "firewall", "discovery", "upgrade"}
	if len(order) != len(want) {
		t.Fatalf("expected order %v, got %v", want, order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("expected order %v, got %v", want, order)
		}
	}
	if s := findStep(t, rep, DoctorStepNAT); s.Status != DoctorStatusFixed {
		t.Fatalf("expected NAT step fixed, got %+v", s)
	}
	if s := findStep(t, rep, DoctorStepFirewall); s.Status != DoctorStatusOK {
		t.Fatalf("expected firewall ok, got %+v", s)
	}
	if s := findStep(t, rep, DoctorStepDiscovery); s.Status != DoctorStatusOK {
		t.Fatalf("expected discovery ok, got %+v", s)
	}
	if s := findStep(t, rep, DoctorStepDirectUpgrade); s.Status != DoctorStatusOK {
		t.Fatalf("expected upgrade ok, got %+v", s)
	}
	if !rep.Success || rep.NeedsAdmin {
		t.Fatalf("expected success without admin, got %+v", rep)
	}
}

func TestConnectionDoctorReportsUACGuidanceWhenUnprivileged(t *testing.T) {
	deps := DoctorDeps{
		NATEnabled: func() bool { return true },
		IsWindows:  true,
		RepairFirewall: func() error {
			return errors.New("configure Sync DS firewall rules: exit status 1 (New-NetFirewallRule : Access is denied.)")
		},
		TriggerDiscovery:   func(protocol.DeviceID) {},
		ForceDirectUpgrade: func(protocol.DeviceID) bool { return true },
	}
	rep := RunConnectionDoctor(context.Background(), protocol.EmptyDeviceID, deps)
	fw := findStep(t, rep, DoctorStepFirewall)
	if fw.Status != DoctorStatusNeedsAdmin || fw.Guidance == "" {
		t.Fatalf("expected needs_admin with guidance, got %+v", fw)
	}
	if !rep.NeedsAdmin {
		t.Fatal("expected report NeedsAdmin flag")
	}
	if s := findStep(t, rep, DoctorStepNAT); s.Status != DoctorStatusOK {
		t.Fatalf("expected NAT already enabled -> ok, got %+v", s)
	}
	// Empty device ID: global refresh, upgrade step skipped.
	if s := findStep(t, rep, DoctorStepDirectUpgrade); s.Status != DoctorStatusSkipped {
		t.Fatalf("expected upgrade skipped for empty device, got %+v", s)
	}
}

func TestConnectionDoctorSkipsFirewallOffWindowsAndBoundsDiscovery(t *testing.T) {
	called := false
	deps := DoctorDeps{
		NATEnabled: func() bool { return true },
		IsWindows:  false,
		RepairFirewall: func() error {
			called = true
			return nil
		},
		TriggerDiscovery: func(protocol.DeviceID) {
			time.Sleep(3 * time.Second)
		},
		ForceDirectUpgrade: func(protocol.DeviceID) bool { return false },
	}
	start := time.Now()
	rep := RunConnectionDoctor(context.Background(), protocol.DeviceID{7}, deps)
	if el := time.Since(start); el > 2500*time.Millisecond {
		t.Fatalf("doctor exceeded discovery bound: %v", el)
	}
	if called {
		t.Fatal("firewall repair must not run off Windows")
	}
	if s := findStep(t, rep, DoctorStepFirewall); s.Status != DoctorStatusSkipped {
		t.Fatalf("expected firewall skipped, got %+v", s)
	}
	if s := findStep(t, rep, DoctorStepDiscovery); s.Status != DoctorStatusFailed {
		t.Fatalf("expected discovery timeout failure, got %+v", s)
	}
	if s := findStep(t, rep, DoctorStepDirectUpgrade); s.Status != DoctorStatusFailed {
		t.Fatalf("expected upgrade failed when not scheduled, got %+v", s)
	}
}
