// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const firewallRulesRegPath = `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`

func checkFirewallRules(_ context.Context) doctorCheck {
	exePath, _ := os.Executable()
	exeLower := strings.ToLower(exePath)

	key, err := registry.OpenKey(registry.LOCAL_MACHINE, firewallRulesRegPath, registry.QUERY_VALUE)
	if err != nil {
		return doctorCheck{
			ID:      "windows_firewall",
			Title:   "Windows Firewall",
			Status:  doctorWarn,
			Summary: "Could not read Windows Firewall rules (read-only check)",
			Detail:  err.Error(),
		}
	}
	defer key.Close()

	names, err := key.ReadValueNames(-1)
	if err != nil {
		return doctorCheck{
			ID:      "windows_firewall",
			Title:   "Windows Firewall",
			Status:  doctorWarn,
			Summary: "Failed to enumerate Windows Firewall rules",
			Detail:  err.Error(),
		}
	}

	var allowMatches, blockMatches int
	for _, name := range names {
		val, _, err := key.GetStringValue(name)
		if err != nil {
			continue
		}
		lower := strings.ToLower(val)
		if !strings.Contains(lower, "active=true") {
			continue
		}
		if (exeLower != "" && strings.Contains(lower, exeLower)) || strings.Contains(lower, "sync-ds.exe") {
			if strings.Contains(lower, "action=block") {
				blockMatches++
			} else if strings.Contains(lower, "action=allow") {
				allowMatches++
			}
		}
	}

	if blockMatches > 0 {
		return doctorCheck{
			ID:      "windows_firewall",
			Title:   "Windows Firewall",
			Status:  doctorWarn,
			Summary: fmt.Sprintf("Found %d active Block firewall rule(s) referencing Sync DS", blockMatches),
			Detail:  exePath,
		}
	}
	if allowMatches > 0 {
		return doctorCheck{
			ID:      "windows_firewall",
			Title:   "Windows Firewall",
			Status:  doctorPass,
			Summary: fmt.Sprintf("Found %d active Allow firewall rule(s) for Sync DS", allowMatches),
			Detail:  exePath,
		}
	}
	return doctorCheck{
		ID:      "windows_firewall",
		Title:   "Windows Firewall",
		Status:  doctorWarn,
		Summary: "No explicit Windows Firewall Allow rule found for executable (LAN sync may prompt)",
		Detail:  exePath,
	}
}
