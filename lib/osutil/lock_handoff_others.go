// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package osutil

import (
	"context"
	"os/exec"
	"time"
)

// LaunchDetachedCommand starts exePath with args in the background.
func LaunchDetachedCommand(exePath string, args []string) error {
	return exec.Command(exePath, args...).Start()
}

// WaitForPIDExit is a no-op on non-Windows platforms.
func WaitForPIDExit(_ context.Context, _ int, _ time.Duration) {}

// ReleaseConflictingSyncInstances is a no-op on non-Windows platforms.
func ReleaseConflictingSyncInstances(_ context.Context, _ string) error {
	return nil
}
