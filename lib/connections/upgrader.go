// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

// DirectUpgrader is an optional extension implemented by connections.Service
// to trigger immediate direct-transport upgrades away from relay paths.
type DirectUpgrader interface {
	ForceDirectUpgrade(deviceID protocol.DeviceID) bool
}

var relayUpgradeBackoff = []time.Duration{
	30 * time.Second,
	60 * time.Second,
	180 * time.Second,
	300 * time.Second,
}

type relayProbeState struct {
	step        int
	nextProbeAt time.Time
}

type relayUpgradeTracker struct {
	mu     sync.Mutex
	states map[protocol.DeviceID]relayProbeState
}

func newRelayUpgradeTracker() *relayUpgradeTracker {
	return &relayUpgradeTracker{
		states: make(map[protocol.DeviceID]relayProbeState),
	}
}

// DueForProbe evaluates whether a peer currently connected solely via relay
// should immediately attempt direct QUIC/TCP upgrade dialing.
func (t *relayUpgradeTracker) DueForProbe(deviceID protocol.DeviceID, relayOnly bool, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	if now.IsZero() {
		now = time.Now()
	}

	if !relayOnly {
		delete(t.states, deviceID)
		return false
	}

	st, exists := t.states[deviceID]
	if !exists {
		t.states[deviceID] = relayProbeState{
			step:        0,
			nextProbeAt: now.Add(relayUpgradeBackoff[0]),
		}
		return false
	}

	if st.nextProbeAt.IsZero() || !now.Before(st.nextProbeAt) {
		nextStep := st.step + 1
		if nextStep >= len(relayUpgradeBackoff) {
			nextStep = len(relayUpgradeBackoff) - 1
		}
		t.states[deviceID] = relayProbeState{
			step:        nextStep,
			nextProbeAt: now.Add(relayUpgradeBackoff[nextStep]),
		}
		return true
	}

	return false
}

// ForceProbe resets backoff so the next connection loop dials direct paths immediately.
func (t *relayUpgradeTracker) ForceProbe(deviceID protocol.DeviceID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.states[deviceID] = relayProbeState{
		step:        0,
		nextProbeAt: time.Time{},
	}
}
