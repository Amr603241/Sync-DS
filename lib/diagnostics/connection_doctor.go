// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"context"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

// Connection Doctor step identifiers (stable; used by the GUI for i18n keys).
const (
	DoctorStepNAT           = "nat_upnp"
	DoctorStepFirewall      = "firewall"
	DoctorStepDiscovery     = "discovery_refresh"
	DoctorStepDirectUpgrade = "direct_upgrade"
)

// Connection Doctor step outcomes.
const (
	DoctorStatusOK         = "ok"
	DoctorStatusFixed      = "fixed"
	DoctorStatusSkipped    = "skipped"
	DoctorStatusFailed     = "failed"
	DoctorStatusNeedsAdmin = "needs_admin"
)

const doctorDiscoveryBound = 2 * time.Second

// DoctorStep is one structured repair step result.
type DoctorStep struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	Guidance   string `json:"guidance,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// DoctorReport is the aggregated outcome of RunConnectionDoctor.
type DoctorReport struct {
	DeviceID   string       `json:"deviceID,omitempty"`
	Success    bool         `json:"success"`
	NeedsAdmin bool         `json:"needsAdmin"`
	Steps      []DoctorStep `json:"steps"`
	StartedAt  time.Time    `json:"startedAt"`
	DurationMs int64        `json:"durationMs"`
}

// DoctorDeps injects side-effecting collaborators so the orchestration stays testable.
// Any nil function causes its step to be reported as skipped.
type DoctorDeps struct {
	NATEnabled         func() bool
	EnableNAT          func() error
	NATType            func() string
	IsWindows          bool
	RepairFirewall     func() error
	TriggerDiscovery   func(deviceID protocol.DeviceID)
	ForceDirectUpgrade func(deviceID protocol.DeviceID) bool
}

// RunConnectionDoctor sequentially executes (1) UPnP/NAT-PMP enablement,
// (2) Windows firewall verification/repair, (3) bounded (<2s) discovery refresh,
// and (4) immediate direct-link upgrade for deviceID (skipped when empty).
func RunConnectionDoctor(ctx context.Context, deviceID protocol.DeviceID, deps DoctorDeps) DoctorReport {
	rep := DoctorReport{StartedAt: time.Now().UTC()}
	if deviceID != protocol.EmptyDeviceID {
		rep.DeviceID = deviceID.String()
	}
	rep.Steps = append(rep.Steps,
		timedStep(DoctorStepNAT, func() DoctorStep { return doctorNATStep(deps) }),
		timedStep(DoctorStepFirewall, func() DoctorStep { return doctorFirewallStep(deps) }),
		timedStep(DoctorStepDiscovery, func() DoctorStep { return doctorDiscoveryStep(ctx, deviceID, deps) }),
		timedStep(DoctorStepDirectUpgrade, func() DoctorStep { return doctorUpgradeStep(deviceID, deps) }),
	)

	rep.Success = true
	for _, s := range rep.Steps {
		switch s.Status {
		case DoctorStatusFailed:
			rep.Success = false
		case DoctorStatusNeedsAdmin:
			rep.Success = false
			rep.NeedsAdmin = true
		}
	}
	rep.DurationMs = time.Since(rep.StartedAt).Milliseconds()
	return rep
}

func timedStep(id string, fn func() DoctorStep) DoctorStep {
	start := time.Now()
	s := fn()
	s.ID = id
	s.DurationMs = time.Since(start).Milliseconds()
	return s
}

func doctorNATStep(deps DoctorDeps) DoctorStep {
	natType := ""
	if deps.NATType != nil {
		natType = deps.NATType()
	}
	if deps.NATEnabled != nil && deps.NATEnabled() {
		return DoctorStep{Status: DoctorStatusOK, Detail: joinDetail("UPnP/NAT-PMP port mapping enabled", natType)}
	}
	if deps.EnableNAT == nil {
		return DoctorStep{Status: DoctorStatusSkipped, Detail: "NAT control unavailable"}
	}
	if err := deps.EnableNAT(); err != nil {
		return DoctorStep{Status: DoctorStatusFailed, Detail: err.Error(), Guidance: "Enable UPnP on your router or forward TCP/UDP 22000 manually."}
	}
	return DoctorStep{Status: DoctorStatusFixed, Detail: joinDetail("UPnP/NAT-PMP port mapping enabled", natType)}
}

func doctorFirewallStep(deps DoctorDeps) DoctorStep {
	if !deps.IsWindows || deps.RepairFirewall == nil {
		return DoctorStep{Status: DoctorStatusSkipped, Detail: "Firewall repair applies to Windows only"}
	}
	if err := deps.RepairFirewall(); err != nil {
		if isElevationError(err) {
			return DoctorStep{
				Status:   DoctorStatusNeedsAdmin,
				Detail:   err.Error(),
				Guidance: "Administrator rights are required. Run Sync DS as administrator once (or approve the UAC prompt) to repair firewall rules.",
			}
		}
		return DoctorStep{Status: DoctorStatusFailed, Detail: err.Error()}
	}
	return DoctorStep{Status: DoctorStatusOK, Detail: "Inbound Sync DS firewall rules verified"}
}

func doctorDiscoveryStep(ctx context.Context, deviceID protocol.DeviceID, deps DoctorDeps) DoctorStep {
	if deps.TriggerDiscovery == nil {
		return DoctorStep{Status: DoctorStatusSkipped, Detail: "Discovery refresh unavailable"}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		deps.TriggerDiscovery(deviceID)
	}()
	tctx, cancel := context.WithTimeout(ctx, doctorDiscoveryBound)
	defer cancel()
	select {
	case <-done:
		return DoctorStep{Status: DoctorStatusOK, Detail: "Discovery cache invalidated and announcement sent"}
	case <-tctx.Done():
		return DoctorStep{Status: DoctorStatusFailed, Detail: "Discovery refresh did not complete within 2s"}
	}
}

func doctorUpgradeStep(deviceID protocol.DeviceID, deps DoctorDeps) DoctorStep {
	if deviceID == protocol.EmptyDeviceID {
		return DoctorStep{Status: DoctorStatusSkipped, Detail: "No specific device selected"}
	}
	if deps.ForceDirectUpgrade == nil {
		return DoctorStep{Status: DoctorStatusSkipped, Detail: "Direct upgrade unavailable"}
	}
	if !deps.ForceDirectUpgrade(deviceID) {
		return DoctorStep{Status: DoctorStatusFailed, Detail: "Direct link redial could not be scheduled"}
	}
	return DoctorStep{Status: DoctorStatusOK, Detail: "Immediate direct QUIC/TCP redial scheduled"}
}

func isElevationError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "access is denied") ||
		strings.Contains(low, "access denied") ||
		strings.Contains(low, "requires elevation") ||
		strings.Contains(low, "permissiondenied") ||
		strings.Contains(low, "administrator")
}

func joinDetail(base, extra string) string {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return base
	}
	return base + " (" + extra + ")"
}
