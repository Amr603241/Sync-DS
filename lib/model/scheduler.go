// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/config"
)

const idleHysteresisGrace = 30 * time.Second

type folderScheduleState struct {
	activeSince    time.Time
	lastActiveSeen time.Time
	overrideUntil  time.Time
	currentlyPause bool
}

// SyncScheduler evaluates per-folder time-window and OS idle-only sync policies
// with a 30s hysteresis grace window and manual 1h override support.
type SyncScheduler struct {
	mu     sync.Mutex
	states map[string]*folderScheduleState
}

// NewSyncScheduler creates a SyncScheduler coordinator.
func NewSyncScheduler() *SyncScheduler {
	return &SyncScheduler{
		states: make(map[string]*folderScheduleState),
	}
}

// SetManualOverride forces folderID to remain unpaused until now+dur.
func (s *SyncScheduler) SetManualOverride(folderID string, dur time.Duration, now time.Time) time.Time {
	if now.IsZero() {
		now = time.Now()
	}
	if dur <= 0 {
		dur = time.Hour
	}
	until := now.Add(dur)
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.states[folderID]
	if st == nil {
		st = &folderScheduleState{}
		s.states[folderID] = st
	}
	st.overrideUntil = until
	st.currentlyPause = false
	return until
}

// OverrideRemaining returns remaining manual override duration if active.
func (s *SyncScheduler) OverrideRemaining(folderID string, now time.Time) time.Duration {
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.states[folderID]
	if st == nil || !now.Before(st.overrideUntil) {
		return 0
	}
	return st.overrideUntil.Sub(now)
}

// EvaluateFolder returns whether folderID should be paused by schedule/idle rules
// and a machine-readable reason code.
func (s *SyncScheduler) EvaluateFolder(folderID string, policy config.SyncScheduleConfig, now time.Time, idleDur time.Duration) (pause bool, reason string) {
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	st := s.states[folderID]
	if st == nil {
		st = &folderScheduleState{}
		s.states[folderID] = st
	}

	if !st.overrideUntil.IsZero() && now.Before(st.overrideUntil) {
		st.currentlyPause = false
		return false, "manual_override"
	}

	if !policy.Enabled {
		st.currentlyPause = false
		return false, "schedule_disabled"
	}

	if !IsWithinSyncWindow(policy, now) {
		st.currentlyPause = true
		st.activeSince = time.Time{}
		return true, "outside_window"
	}

	if policy.IdleOnly {
		thresh := time.Duration(policy.IdleThresholdS) * time.Second
		if thresh <= 0 {
			thresh = 120 * time.Second
		}
		if idleDur >= thresh {
			st.currentlyPause = false
			st.lastActiveSeen = time.Time{}
			if st.activeSince.IsZero() {
				st.activeSince = now
			}
			return false, "idle_active"
		}
		// User is active (< threshold): apply 30s hysteresis if folder was already active.
		if !st.currentlyPause && !st.activeSince.IsZero() {
			if st.lastActiveSeen.IsZero() {
				st.lastActiveSeen = now
				return false, "idle_hysteresis"
			}
			if now.Sub(st.lastActiveSeen) < idleHysteresisGrace {
				return false, "idle_hysteresis"
			}
		}
		st.currentlyPause = true
		st.activeSince = time.Time{}
		return true, "waiting_idle"
	}

	st.currentlyPause = false
	return false, "in_window"
}

// IsWithinSyncWindow checks weekday and HH:MM range (supporting midnight wrap-around such as 22:00-06:00).
func IsWithinSyncWindow(policy config.SyncScheduleConfig, now time.Time) bool {
	if !policy.Enabled {
		return true
	}
	startMin, hasStart := parseHHMM(policy.StartHHMM)
	endMin, hasEnd := parseHHMM(policy.EndHHMM)
	curMin := now.Hour()*60 + now.Minute()

	// Determine effective weekday (if wrapped past midnight and currently in morning tail, check yesterday's day).
	effectiveTime := now
	inWindow := true
	if hasStart && hasEnd {
		if startMin == endMin {
			inWindow = true
		} else if startMin < endMin {
			inWindow = curMin >= startMin && curMin < endMin
		} else {
			// Midnight wrap-around (e.g. 22:00 - 06:00)
			if curMin >= startMin {
				inWindow = true
			} else if curMin < endMin {
				inWindow = true
				effectiveTime = now.Add(-24 * time.Hour)
			} else {
				inWindow = false
			}
		}
	}
	if !inWindow {
		return false
	}

	if len(policy.Days) == 0 {
		return true
	}
	dayToken := strings.ToLower(effectiveTime.Weekday().String()[:3])
	for _, d := range policy.Days {
		norm := strings.ToLower(strings.TrimSpace(d))
		if len(norm) >= 3 && norm[:3] == dayToken {
			return true
		}
	}
	return false
}

func parseHHMM(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}
