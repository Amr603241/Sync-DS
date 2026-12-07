// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"testing"
	"time"
)

func TestComputeHealthScorePerfect(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	rep := ComputeHealthScore(HealthScoreInput{
		Now: now,
		DeviceLinks: []string{
			"direct-lan",
			"direct-wan",
		},
		MinFreePct:      42.5,
		ConflictCount:   0,
		FailedItemCount: 0,
		LastBackupAt:    now.Add(-24 * time.Hour),
		HasGUIAuth:      true,
	})
	if rep.Score != 100 || rep.Grade != "excellent" {
		t.Fatalf("expected 100 excellent, got %+v", rep)
	}
	if len(rep.Warnings) != 0 || rep.AutoFixableCount != 0 {
		t.Fatalf("expected no warnings, got %+v", rep.Warnings)
	}
}

func TestComputeHealthScoreDeductionsAndAutoFixableFlags(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	rep := ComputeHealthScore(HealthScoreInput{
		Now: now,
		DeviceLinks: []string{
			"relay",
			"disconnected",
		},
		MinFreePct:      3.5, // < 5% -> 5 pts out of 25
		ConflictCount:   2,   // -10 pts -> 15 pts out of 25
		FailedItemCount: 1,   // -5 pts -> 10 pts out of 25
		LastBackupAt:    now.Add(-14 * 24 * time.Hour),
		HasGUIAuth:      false,
		HasQuickLock:    false,
	})
	// Connectivity: (20 + 0) / 2 = 10
	// Storage: 5
	// Integrity: 25 - 15 = 10
	// Security: 0 (stale backup + no auth)
	// Total = 25
	if rep.Score != 25 || rep.Grade != "attention" {
		t.Fatalf("expected score=25 attention, got %+v", rep)
	}
	if rep.AutoFixableCount < 2 {
		t.Fatalf("expected at least 2 autoFixable warnings (connectivity + backup), got %d (%+v)", rep.AutoFixableCount, rep.Warnings)
	}
	for _, w := range rep.Warnings {
		if w.ID == "conflicts" && w.AutoFixable {
			t.Fatal("conflicts must NEVER be marked autoFixable")
		}
	}
}
