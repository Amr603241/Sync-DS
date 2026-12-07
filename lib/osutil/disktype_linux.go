// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build linux

package osutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func detectPlatformStorageClass(path string) StorageClass {
	var st syscall.Stat_t
	target := path
	for {
		if err := syscall.Stat(target, &st); err == nil {
			break
		}
		parent := filepath.Dir(target)
		if parent == target {
			return StorageUnknown
		}
		target = parent
	}

	major := (uint64(st.Dev) >> 8) & 0xfff
	minor := (uint64(st.Dev) & 0xff) | ((uint64(st.Dev) >> 12) & 0xfff00)
	sysDevLink := fmt.Sprintf("/sys/dev/block/%d:%d", major, minor)
	resolved, err := filepath.EvalSymlinks(sysDevLink)
	if err != nil {
		return StorageUnknown
	}

	base := filepath.Base(resolved)
	rotPath := filepath.Join(resolved, "queue", "rotational")
	rotData, err := os.ReadFile(rotPath)
	if err != nil {
		// Partition nodes live under their parent block device in sysfs.
		parentSys := filepath.Dir(resolved)
		parentBase := filepath.Base(parentSys)
		if pRot, pErr := os.ReadFile(filepath.Join(parentSys, "queue", "rotational")); pErr == nil {
			base = parentBase
			rotData = pRot
		}
	}
	return classifyLinuxBlockHints(base, strings.TrimSpace(string(rotData)))
}
