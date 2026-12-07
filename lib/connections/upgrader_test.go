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

func TestRelayUpgradeTrackerScheduleAndReset(t *testing.T) {
	tr := newRelayUpgradeTracker()
	devID := protocol.DeviceID{1, 2, 3, 4}
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	// First observation of relay-only connection schedules first probe in 30s.
	if due := tr.DueForProbe(devID, true, t0); due {
		t.Fatal("should not be due immediately at t0")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(29*time.Second)); due {
		t.Fatal("should not be due at 29s")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(30*time.Second)); !due {
		t.Fatal("expected probe due at 30s")
	}

	// Second step escalates to +60s, third +180s, fourth +300s (cap).
	if due := tr.DueForProbe(devID, true, t0.Add(89*time.Second)); due {
		t.Fatal("should not be due before 30s+60s=90s")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(90*time.Second)); !due {
		t.Fatal("expected second probe due at 90s")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(270*time.Second)); !due {
		t.Fatal("expected third probe due at 90s+180s=270s")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(569*time.Second)); due {
		t.Fatal("should not be due before 270s+300s=570s")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(570*time.Second)); !due {
		t.Fatal("expected capped fourth probe due at 570s")
	}

	// Becoming direct (relayOnly=false) clears backoff state cleanly.
	if due := tr.DueForProbe(devID, false, t0.Add(580*time.Second)); due {
		t.Fatal("direct device must not trigger relay-upgrade probe")
	}
	// If it drops back to relay later, schedule restarts from 30s.
	if due := tr.DueForProbe(devID, true, t0.Add(600*time.Second)); due {
		t.Fatal("should restart 30s schedule after previous direct clear")
	}
	if due := tr.DueForProbe(devID, true, t0.Add(630*time.Second)); !due {
		t.Fatal("expected restarted probe at +30s")
	}
}

func TestRelayUpgradeTrackerForceProbe(t *testing.T) {
	tr := newRelayUpgradeTracker()
	devID := protocol.DeviceID{9, 8, 7, 6}
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	tr.DueForProbe(devID, true, t0)
	tr.ForceProbe(devID)
	if due := tr.DueForProbe(devID, true, t0.Add(1*time.Second)); !due {
		t.Fatal("expected immediate probe after ForceProbe")
	}
}
