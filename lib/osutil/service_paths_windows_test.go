// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"strings"
	"testing"
)

func TestBuildSyncDSFirewallScript(t *testing.T) {
	t.Parallel()

	exe := `C:\Program Files\SyncDS\sync-ds.exe`
	script, err := BuildSyncDSFirewallScript(exe)
	if err != nil {
		t.Fatalf("BuildSyncDSFirewallScript failed: %v", err)
	}

	requiredSnippets := []string{
		"Get-NetFirewallApplicationFilter",
		"Block",
		"Remove-NetFirewallRule",
		"New-NetFirewallRule",
		"22000",
		"21027",
		"8384",
		`C:\Program Files\SyncDS\sync-ds.exe`,
	}
	for _, want := range requiredSnippets {
		if !strings.Contains(script, want) {
			t.Fatalf("firewall script missing %q:\n%s", want, script)
		}
	}

	if _, err := BuildSyncDSFirewallScript("   "); err == nil {
		t.Fatalf("expected error for blank executable path")
	}
}
