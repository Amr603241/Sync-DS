// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// PortTarget identifies a local TCP/UDP port used by Sync DS.
type PortTarget struct {
	Port     int    `json:"port"`
	Role     string `json:"role"`     // "gui", "sync", "discovery"
	Protocol string `json:"protocol"` // "tcp", "udp"
}

// PortRange represents an inclusive OS-excluded port range (e.g. Hyper-V / winnat).
type PortRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// PortDiagnostic describes port availability, owning process (if occupied), and safe fallback port.
type PortDiagnostic struct {
	Port            int    `json:"port"`
	Role            string `json:"role"`
	Protocol        string `json:"protocol"`
	Available       bool   `json:"available"`
	OwnedBySelf     bool   `json:"ownedBySelf"`
	OwnerPID        int    `json:"ownerPid,omitempty"`
	OwnerName       string `json:"ownerName,omitempty"`
	InExcludedRange bool   `json:"inExcludedRange"`
	SuggestedPort   int    `json:"suggestedPort,omitempty"`
	ConflictDetail  string `json:"conflictDetail,omitempty"`
}

// PortDiagnosisReport aggregates port checks across GUI, Sync, and Discovery endpoints.
type PortDiagnosisReport struct {
	CheckedAt   time.Time        `json:"checkedAt"`
	Ports       []PortDiagnostic `json:"ports"`
	HasConflict bool             `json:"hasConflict"`
}

type portOwner struct {
	PID  int
	Name string
}

// ParseNetshExcludedRanges parses output from `netsh interface ipv4 show excludedportrange protocol=tcp`.
func ParseNetshExcludedRanges(output string) []PortRange {
	var ranges []PortRange
	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		fields := strings.Fields(strings.TrimSpace(rawLine))
		if len(fields) < 2 {
			continue
		}
		start, err1 := strconv.Atoi(fields[0])
		end, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil || start <= 0 || end < start || end > 65535 {
			continue
		}
		ranges = append(ranges, PortRange{Start: start, End: end})
	}
	return ranges
}

func isPortInRanges(port int, ranges []PortRange) bool {
	for _, r := range ranges {
		if port >= r.Start && port <= r.End {
			return true
		}
	}
	return false
}

// FindNextAvailablePort scans upward from start+1 for a TCP or UDP port that is neither
// OS-excluded nor currently bound on 127.0.0.1 / 0.0.0.0.
func FindNextAvailablePort(protocol string, start int, excluded []PortRange) int {
	if start < 1024 {
		start = 8384
	}
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto != "udp" {
		proto = "tcp"
	}
	for candidate := start + 1; candidate <= min(start+200, 65535); candidate++ {
		if isPortInRanges(candidate, excluded) {
			continue
		}
		if probeBindFree(proto, candidate) {
			return candidate
		}
	}
	return 0
}

// DiagnosePorts inspects configured Sync DS ports, identifies occupying processes or Hyper-V
// excluded ranges, and suggests safe fallback ports when a third-party conflict exists.
func DiagnosePorts(ctx context.Context, selfPID int, targets []PortTarget) PortDiagnosisReport {
	owners := inspectPlatformPortOwners(ctx)
	excludedTCP := queryPlatformExcludedTCPRanges(ctx)

	report := PortDiagnosisReport{
		CheckedAt: time.Now().UTC(),
		Ports:     make([]PortDiagnostic, 0, len(targets)),
	}

	for _, t := range targets {
		proto := strings.ToLower(strings.TrimSpace(t.Protocol))
		if proto != "udp" {
			proto = "tcp"
		}
		diag := PortDiagnostic{
			Port:     t.Port,
			Role:     t.Role,
			Protocol: proto,
		}

		if proto == "tcp" {
			diag.InExcludedRange = isPortInRanges(t.Port, excludedTCP)
		}

		key := fmt.Sprintf("%s:%d", proto, t.Port)
		if owner, ok := owners[key]; ok {
			diag.OwnerPID = owner.PID
			diag.OwnerName = owner.Name
			diag.OwnedBySelf = selfPID > 0 && owner.PID == selfPID
			if diag.OwnedBySelf {
				diag.Available = true
			} else {
				diag.ConflictDetail = formatOwnerConflict(owner)
			}
		} else {
			diag.Available = probeBindFree(proto, t.Port) && !diag.InExcludedRange
			if !diag.Available {
				if diag.InExcludedRange {
					diag.ConflictDetail = fmt.Sprintf("Port %d falls inside a Windows Hyper-V/WinNAT excluded port range", t.Port)
				} else {
					diag.ConflictDetail = fmt.Sprintf("Port %d is already in use or restricted by OS policy", t.Port)
				}
			}
		}

		if !diag.Available && !diag.OwnedBySelf {
			report.HasConflict = true
			var excl []PortRange
			if proto == "tcp" {
				excl = excludedTCP
			}
			diag.SuggestedPort = FindNextAvailablePort(proto, t.Port, excl)
		}

		report.Ports = append(report.Ports, diag)
	}
	return report
}

func formatOwnerConflict(owner portOwner) string {
	if owner.Name != "" && owner.PID > 0 {
		return fmt.Sprintf("Occupied by %s (PID %d)", owner.Name, owner.PID)
	}
	if owner.PID > 0 {
		return fmt.Sprintf("Occupied by PID %d", owner.PID)
	}
	return "Occupied by another local process"
}

func probeBindFree(proto string, port int) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	if proto == "udp" {
		pc, err := net.ListenPacket("udp4", fmt.Sprintf("0.0.0.0:%d", port))
		if err != nil {
			return false
		}
		_ = pc.Close()
		return true
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
