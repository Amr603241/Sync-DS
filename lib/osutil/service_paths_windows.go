// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// EnsureServiceDirectoryPermissions creates dirPath if missing and ensures
// NT AUTHORITY\SYSTEM (*S-1-5-18) and BUILTIN\Administrators (*S-1-5-32-544)
// have full inherited access regardless of OS UI language.
func EnsureServiceDirectoryPermissions(dirPath string) error {
	clean := strings.TrimSpace(dirPath)
	if clean == "" || clean == "." {
		return nil
	}
	if err := os.MkdirAll(clean, 0o755); err != nil {
		return fmt.Errorf("create service data directory %q: %w", clean, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Well-known SIDs avoid localized account name failures on non-English Windows.
	cmd := exec.CommandContext(ctx, "icacls", clean, "/grant", "*S-1-5-18:(OI)(CI)F", "/grant", "*S-1-5-32-544:(OI)(CI)F", "/T", "/C", "/Q")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("configure service ACL on %q: %w", clean, err)
		}
		return fmt.Errorf("configure service ACL on %q: %w (%s)", clean, err, msg)
	}
	return nil
}
