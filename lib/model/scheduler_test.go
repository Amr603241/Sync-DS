// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
)

func TestSchedulerWindowWrapAroundAndDays(t *testing.T) {
	sched := config.SyncScheduleConfig{
		Enabled:   true,
		StartHHMM: "22:00",
		EndHHMM:   "06:00",
		Days:      []string{"mon", "tue"},
	}

	// Monday 23:30 -> inside 22:00-06:00
	monNight := time.Date(2026, 12, 7, 23, 30, 0, 0, time.Local) // Monday
	if !IsWithinSyncWindow(sched, monNight) {
		t.Fatalf("expected %v to be inside 22:00-06:00", monNight)
	}
	// Tuesday 05:15 -> inside wrap-around 22:00-06:00
	tueMorning := time.Date(2026, 12, 8, 5, 15, 0, 0, time.Local) // Tuesday
	if !IsWithinSyncWindow(sched, tueMorning) {
		t.Fatalf("expected %v to be inside 22:00-06:00", tueMorning)
	}
	// Tuesday 14:00 -> outside 22:00-06:00
	tueAfternoon := time.Date(2026, 12, 8, 14, 0, 0, 0, time.Local)
	if IsWithinSyncWindow(sched, tueAfternoon) {
		t.Fatalf("expected %v to be outside 22:00-06:00", tueAfternoon)
	}
	// Wednesday 23:30 -> wrong day
	wedNight := time.Date(2026, 12, 9, 23, 30, 0, 0, time.Local)
	if IsWithinSyncWindow(sched, wedNight) {
		t.Fatalf("expected Wednesday to be excluded by Days filter")
	}
}

func TestSchedulerIdleHysteresisAndOverride(t *testing.T) {
	coord := NewSyncScheduler()
	folderID := "work-docs"
	policy := config.SyncScheduleConfig{
		Enabled:        true,
		IdleOnly:       true,
		IdleThresholdS: 120,
	}

	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	// User is active (idle=10s < 120s) -> should pause
	pause, reason := coord.EvaluateFolder(folderID, policy, t0, 10*time.Second)
	if !pause || reason != "waiting_idle" {
		t.Fatalf("expected pause waiting_idle, got pause=%v reason=%q", pause, reason)
	}

	// User becomes idle (idle=180s >= 120s) -> should unpause
	pause, reason = coord.EvaluateFolder(folderID, policy, t0.Add(3*time.Minute), 180*time.Second)
	if pause {
		t.Fatalf("expected active when idle >= threshold, got pause=%v reason=%q", pause, reason)
	}

	// User briefly moves mouse (idle=5s) within 30s hysteresis -> stays active!
	pause, _ = coord.EvaluateFolder(folderID, policy, t0.Add(3*time.Minute+10*time.Second), 5*time.Second)
	if pause {
		t.Fatal("expected 30s hysteresis to prevent immediate flap back to paused")
	}

	// After 30s hysteresis elapses with user still active -> pauses again
	pause, reason = coord.EvaluateFolder(folderID, policy, t0.Add(3*time.Minute+45*time.Second), 5*time.Second)
	if !pause || reason != "waiting_idle" {
		t.Fatalf("expected pause after hysteresis expired, got pause=%v reason=%q", pause, reason)
	}

	// Manual Override 1h -> stays active regardless of idle/window
	coord.SetManualOverride(folderID, time.Hour, t0.Add(4*time.Minute))
	pause, reason = coord.EvaluateFolder(folderID, policy, t0.Add(10*time.Minute), 1*time.Second)
	if pause || reason != "manual_override" {
		t.Fatalf("expected manual_override active, got pause=%v reason=%q", pause, reason)
	}
}
