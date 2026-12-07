// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows && !linux

package osutil

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func systemIdleDuration() (time.Duration, error) {
	if runtime.GOOS != "darwin" {
		return 0, ErrIdleUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ioreg", "-c", "IOHIDSystem", "-d", "4").Output()
	if err != nil {
		return 0, ErrIdleUnsupported
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, `"HIDIdleTime"`) {
			if idx := strings.LastIndex(line, "="); idx >= 0 {
				valStr := strings.TrimSpace(line[idx+1:])
				if ns, pErr := strconv.ParseInt(valStr, 10, 64); pErr == nil && ns >= 0 {
					return time.Duration(ns), nil
				}
			}
		}
	}
	return 0, ErrIdleUnsupported
}
