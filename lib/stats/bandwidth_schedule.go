// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package stats

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// BandwidthRule defines a recurring day/time QoS bandwidth limit rule.
// Days uses Go's time.Weekday numbering (0=Sunday .. 6=Saturday); an empty slice matches all days.
type BandwidthRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	Days        []int  `json:"days,omitempty"`
	StartHHMM   string `json:"startHHMM"`
	EndHHMM     string `json:"endHHMM"`
	MaxSendKbps int    `json:"maxSendKbps"`
	MaxRecvKbps int    `json:"maxRecvKbps"`
	Profile     string `json:"profile,omitempty"`
}

// BandwidthScheduleDecision represents the effective QoS schedule state at a point in time.
type BandwidthScheduleDecision struct {
	Matched     bool           `json:"matched"`
	Snoozed     bool           `json:"snoozed"`
	ActiveRule  *BandwidthRule `json:"activeRule,omitempty"`
	MaxSendKbps int            `json:"maxSendKbps"`
	MaxRecvKbps int            `json:"maxRecvKbps"`
	Profile     string         `json:"profile,omitempty"`
}

// ValidateBandwidthRule ensures a QoS schedule rule has valid times, weekdays, and rates.
func ValidateBandwidthRule(rule BandwidthRule) error {
	if _, err := parseHHMMMinutes(rule.StartHHMM); err != nil {
		return fmt.Errorf("invalid startHHMM %q (expected HH:MM)", rule.StartHHMM)
	}
	if _, err := parseHHMMMinutes(rule.EndHHMM); err != nil {
		return fmt.Errorf("invalid endHHMM %q (expected HH:MM)", rule.EndHHMM)
	}
	if rule.MaxSendKbps < 0 || rule.MaxRecvKbps < 0 {
		return fmt.Errorf("bandwidth limits cannot be negative")
	}
	for _, d := range rule.Days {
		if d < 0 || d > 6 {
			return fmt.Errorf("invalid weekday %d (must be 0..6)", d)
		}
	}
	return nil
}

// EvaluateBandwidthSchedule evaluates enabled rules at now, honoring midnight-crossing
// intervals and temporary user snooze overrides.
func EvaluateBandwidthSchedule(now time.Time, rules []BandwidthRule, snoozeUntil time.Time) BandwidthScheduleDecision {
	if !snoozeUntil.IsZero() && now.Before(snoozeUntil) {
		return BandwidthScheduleDecision{Snoozed: true}
	}

	curMinutes := now.Hour()*60 + now.Minute()
	today := int(now.Weekday())
	yesterday := (today + 6) % 7

	for i := range rules {
		r := rules[i]
		if !r.Enabled {
			continue
		}
		startMin, err1 := parseHHMMMinutes(r.StartHHMM)
		endMin, err2 := parseHHMMMinutes(r.EndHHMM)
		if err1 != nil || err2 != nil || startMin == endMin {
			continue
		}

		matched := false
		if startMin < endMin {
			matched = dayMatches(r.Days, today) && curMinutes >= startMin && curMinutes < endMin
		} else {
			// Window crosses midnight: either started today (>= start) or started yesterday (< end).
			if curMinutes >= startMin && dayMatches(r.Days, today) {
				matched = true
			} else if curMinutes < endMin && dayMatches(r.Days, yesterday) {
				matched = true
			}
		}

		if matched {
			ruleCopy := r
			return BandwidthScheduleDecision{
				Matched:     true,
				ActiveRule:  &ruleCopy,
				MaxSendKbps: r.MaxSendKbps,
				MaxRecvKbps: r.MaxRecvKbps,
				Profile:     r.Profile,
			}
		}
	}

	return BandwidthScheduleDecision{}
}

func dayMatches(days []int, weekday int) bool {
	if len(days) == 0 {
		return true
	}
	return slices.Contains(days, weekday)
}

func parseHHMMMinutes(hhmm string) (int, error) {
	trimmed := strings.TrimSpace(hhmm)
	if len(trimmed) != 5 || trimmed[2] != ':' {
		return 0, fmt.Errorf("invalid HH:MM %q", hhmm)
	}
	t, err := time.Parse("15:04", trimmed)
	if err != nil {
		return 0, err
	}
	return t.Hour()*60 + t.Minute(), nil
}
