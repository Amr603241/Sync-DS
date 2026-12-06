// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package main

import "context"

func checkFirewallRules(_ context.Context) doctorCheck {
	return doctorCheck{
		ID:      "windows_firewall",
		Title:   "Windows Firewall",
		Status:  doctorPass,
		Summary: "Skipped (Windows Firewall check only applies on Windows)",
	}
}
