// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package diagnostics

import (
	"context"
	"encoding/csv"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func inspectPlatformPortOwners(ctx context.Context) map[string]portOwner {
	owners := make(map[string]portOwner)
	qCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(qCtx, "netstat", "-ano")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return owners
	}

	pidsNeeded := make(map[int]bool)
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		fields := strings.Fields(strings.TrimSpace(rawLine))
		if len(fields) < 4 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		if proto == "tcp" && (len(fields) < 5 || !strings.EqualFold(fields[3], "LISTENING")) {
			continue
		}
		_, portStr, err := net.SplitHostPort(fields[1])
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 {
			continue
		}
		pidField := fields[len(fields)-1]
		pid, err := strconv.Atoi(pidField)
		if err != nil || pid <= 0 {
			continue
		}
		key := fmt.Sprintf("%s:%d", proto, port)
		if _, exists := owners[key]; !exists {
			owners[key] = portOwner{PID: pid}
			pidsNeeded[pid] = true
		}
	}

	if len(pidsNeeded) == 0 {
		return owners
	}
	names := lookupWindowsProcessNames(qCtx)
	for key, ow := range owners {
		if name := names[ow.PID]; name != "" {
			ow.Name = name
			owners[key] = ow
		}
	}
	return owners
}

func lookupWindowsProcessNames(ctx context.Context) map[int]string {
	result := make(map[int]string)
	cmd := exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return result
	}
	r := csv.NewReader(strings.NewReader(string(out)))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return result
	}
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(row[1]))
		if err != nil || pid <= 0 {
			continue
		}
		result[pid] = strings.TrimSpace(row[0])
	}
	return result
}

func queryPlatformExcludedTCPRanges(ctx context.Context) []PortRange {
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(qCtx, "netsh", "interface", "ipv4", "show", "excludedportrange", "protocol=tcp")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return ParseNetshExcludedRanges(string(out))
}
