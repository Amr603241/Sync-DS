// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package osutil

import "os"

// EnsureServiceDirectoryPermissions creates dirPath on non-Windows systems.
func EnsureServiceDirectoryPermissions(dirPath string) error {
	if dirPath == "" || dirPath == "." {
		return nil
	}
	return os.MkdirAll(dirPath, 0o700)
}

// EnsureSyncDSFirewallRules is a no-op on non-Windows systems.
func EnsureSyncDSFirewallRules(_ string) error {
	return nil
}
