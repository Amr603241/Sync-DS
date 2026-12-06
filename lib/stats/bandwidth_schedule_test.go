// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package stats

import (
	"testing"
	"time"
)

func TestEvaluateBandwidthSchedule(t *testing.T) {
	t.Parallel()

	rules := []BandwidthRule{
		{
			ID:          "office",
			Name:        "Work Hours",
			Enabled:     true,
			Days:        []int{int(time.Sunday), int(time.Monday), int(time.Tuesday), int(time.Wednesday), int(time.Thursday)},
			StartHHMM:   "08:00",
			EndHHMM:     "17:00",
			MaxSendKbps: 2048,
			MaxRecvKbps: 5120,
			Profile:     "office",
		},
		{
			ID:          "night-thursday",
			Name:        "Thursday Overnight",
			Enabled:     true,
			Days:        []int{int(time.Thursday)},
			StartHHMM:   "22:00",
			EndHHMM:     "06:00",
			MaxSendKbps: 0,
			MaxRecvKbps: 0,
			Profile:     "unlimited",
		},
	}

	for _, r := range rules {
		if err := ValidateBandwidthRule(r); err != nil {
			t.Fatalf("ValidateBandwidthRule(%s) unexpected error: %v", r.ID, err)
		}
	}

	// Sunday 10:30 -> matches Work Hours
	sunMorning := time.Date(2026, 12, 6, 10, 30, 0, 0, time.UTC) // 2026-12-06 is Sunday
	dec := EvaluateBandwidthSchedule(sunMorning, rules, time.Time{})
	if !dec.Matched || dec.ActiveRule.ID != "office" || dec.MaxSendKbps != 2048 || dec.MaxRecvKbps != 5120 {
		t.Fatalf("expected office rule on Sunday 10:30, got %+v", dec)
	}

	// Friday 10:30 -> Weekend daytime (outside Sun-Thu office hours)
	friMorning := time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC)
	dec = EvaluateBandwidthSchedule(friMorning, rules, time.Time{})
	if dec.Matched {
		t.Fatalf("expected no match on Friday 10:30, got %+v", dec)
	}

	// Friday 02:30 -> matches Thursday Overnight rule crossing midnight!
	friNight := time.Date(2026, 12, 11, 2, 30, 0, 0, time.UTC)
	dec = EvaluateBandwidthSchedule(friNight, rules, time.Time{})
	if !dec.Matched || dec.ActiveRule.ID != "night-thursday" || dec.MaxSendKbps != 0 {
		t.Fatalf("expected Thursday midnight-crossing match at Friday 02:30, got %+v", dec)
	}

	// Snooze active suppresses matching
	dec = EvaluateBandwidthSchedule(sunMorning, rules, sunMorning.Add(30*time.Minute))
	if !dec.Snoozed || dec.Matched {
		t.Fatalf("expected snoozed=true matched=false, got %+v", dec)
	}

	// Invalid rule rejected
	if err := ValidateBandwidthRule(BandwidthRule{StartHHMM: "25:99", EndHHMM: "12:00"}); err == nil {
		t.Fatal("expected invalid time error")
	}
}
