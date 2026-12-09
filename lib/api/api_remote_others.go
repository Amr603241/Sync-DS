// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package api

import (
	"errors"
	"os/exec"
)

func readSystemHardwareStats() (memTotalMB, memUsedMB, uptimeSec uint64, disks []DiskTelemetry) {
	return 0, 0, 0, nil
}

func executeHostPowerCommand(cmd string) error {
	switch cmd {
	case "lock":
		return exec.Command("loginctl", "lock-session").Start()
	case "sleep":
		return exec.Command("systemctl", "suspend").Start()
	case "restart":
		return exec.Command("systemctl", "reboot").Start()
	case "shutdown":
		return exec.Command("systemctl", "poweroff").Start()
	default:
		return errors.New("unsupported power command")
	}
}
