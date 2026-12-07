// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build linux

package osutil

import (
	"os"
	"path/filepath"
	"time"
)

func systemIdleDuration() (time.Duration, error) {
	// Best-effort interactive TTY/PTY mtime check on Linux without external deps.
	matches, err := filepath.Glob("/dev/pts/[0-9]*")
	if err != nil || len(matches) == 0 {
		return 0, ErrIdleUnsupported
	}
	var minIdle time.Duration
	found := false
	for _, p := range matches {
		info, sErr := os.Stat(p)
		if sErr != nil {
			continue
		}
		idle := time.Since(info.ModTime())
		if idle < 0 {
			idle = 0
		}
		if !found || idle < minIdle {
			minIdle = idle
			found = true
		}
	}
	if !found {
		return 0, ErrIdleUnsupported
	}
	return minIdle, nil
}
