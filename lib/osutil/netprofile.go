// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"
)

// NetworkCategory classifies the host's active uplink/network environment.
type NetworkCategory string

const (
	NetOfficeLAN NetworkCategory = "office_lan"
	NetHome      NetworkCategory = "home"
	NetMetered   NetworkCategory = "metered"
	NetUnknown   NetworkCategory = "unknown"
)

// NetworkSnapshot captures current uplink hints without blocking.
type NetworkSnapshot struct {
	Category    NetworkCategory `json:"category"`
	Metered     bool            `json:"metered"`
	Interface   string          `json:"interface,omitempty"`
	ProfileName string          `json:"profileName,omitempty"`
	PrivateLAN  bool            `json:"privateLAN"`
}

// DetectNetworkSnapshot inspects active interfaces and OS network metadata.
func DetectNetworkSnapshot(ctx context.Context) NetworkSnapshot {
	if ctx != nil && ctx.Err() != nil {
		return NetworkSnapshot{Category: NetUnknown}
	}
	return detectPlatformNetworkSnapshot(ctx)
}

var meteredNameHints = []string{
	"rndis",
	"remote ndis",
	"internet sharing",
	"wwan",
	"cellular",
	"mobile",
	"tether",
	"hotspot",
	"iphone",
	"android",
	"rmnet",
	"ppp",
}

func isMeteredInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	for _, hint := range meteredNameHints {
		if strings.Contains(lower, hint) {
			return true
		}
	}
	return false
}

func classifyNetworkHints(ifaceName string, meteredFlag, domainJoined, privateLAN bool, profileName string) NetworkSnapshot {
	metered := meteredFlag || isMeteredInterfaceName(ifaceName)
	snap := NetworkSnapshot{
		Metered:     metered,
		Interface:   strings.TrimSpace(ifaceName),
		ProfileName: strings.TrimSpace(profileName),
		PrivateLAN:  privateLAN,
	}
	switch {
	case metered:
		snap.Category = NetMetered
	case domainJoined && privateLAN:
		snap.Category = NetOfficeLAN
	case privateLAN:
		snap.Category = NetHome
	default:
		snap.Category = NetUnknown
	}
	return snap
}

func inspectActiveInterfaces() (ifaceName string, privateLAN bool, meteredHint bool) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", false, false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if iface.Flags&net.FlagPointToPoint != 0 && isMeteredInterfaceName(iface.Name) {
			meteredHint = true
		}
		if isMeteredInterfaceName(iface.Name) {
			meteredHint = true
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if ifaceName == "" {
				ifaceName = iface.Name
			}
			if ip.IsPrivate() {
				privateLAN = true
				ifaceName = iface.Name
				break
			}
		}
	}
	return ifaceName, privateLAN, meteredHint
}

// NetworkStabilizer enforces a hysteresis window before committing profile transitions
// so flaky hotspots or transient interface resets do not cause oscillation.
type NetworkStabilizer struct {
	mu          sync.Mutex
	window      time.Duration
	initialized bool
	current     NetworkCategory
	pending     NetworkCategory
	pendingAt   time.Time
}

// NewNetworkStabilizer creates a stabilizer requiring candidate stability for window.
func NewNetworkStabilizer(window time.Duration) *NetworkStabilizer {
	if window <= 0 {
		window = 15 * time.Second
	}
	return &NetworkStabilizer{window: window}
}

// Observe feeds a fresh snapshot and returns (committedCategory, switched).
func (s *NetworkStabilizer) Observe(snap NetworkSnapshot, now time.Time) (NetworkCategory, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.IsZero() {
		now = time.Now().UTC()
	}

	if !s.initialized {
		s.initialized = true
		s.current = snap.Category
		s.pending = ""
		return s.current, true
	}

	if snap.Category == s.current {
		s.pending = ""
		s.pendingAt = time.Time{}
		return s.current, false
	}

	if s.pending != snap.Category {
		s.pending = snap.Category
		s.pendingAt = now
		return s.current, false
	}

	if now.Sub(s.pendingAt) >= s.window {
		s.current = snap.Category
		s.pending = ""
		s.pendingAt = time.Time{}
		return s.current, true
	}

	return s.current, false
}

// Current returns the currently committed network category.
func (s *NetworkStabilizer) Current() NetworkCategory {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.initialized {
		return NetUnknown
	}
	return s.current
}
