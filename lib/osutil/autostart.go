// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// ErrAutoStartUnsupported indicates that OS auto-start management is not supported on this platform.
var ErrAutoStartUnsupported = errors.New("auto-start management is not supported on this platform")

// AutoStartStatus describes the current OS login auto-start registration state.
type AutoStartStatus struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Command   string `json:"command,omitempty"`
	Scope     string `json:"scope,omitempty"`
}

// AutoStartManager manages OS-level auto-start registration for Syncthing.
type AutoStartManager interface {
	Status(ctx context.Context) (AutoStartStatus, error)
	SetEnabled(ctx context.Context, enabled bool, launchArgs []string) error
}

// BuildLaunchCommand constructs a properly quoted command line for launching
// Syncthing silently in the background with optional directory flags.
func BuildLaunchCommand(exePath string, extraArgs []string) string {
	cleanExe := filepath.Clean(exePath)
	parts := []string{quoteWindowsArg(cleanExe), "serve", "--no-console", "--no-browser"}
	for _, arg := range extraArgs {
		if strings.TrimSpace(arg) == "" {
			continue
		}
		parts = append(parts, quoteWindowsArg(arg))
	}
	return strings.Join(parts, " ")
}

func quoteWindowsArg(arg string) string {
	if arg == "" {
		return `""`
	}
	if !strings.ContainsAny(arg, " \t\"") {
		return arg
	}
	escaped := strings.ReplaceAll(arg, `"`, `\"`)
	return `"` + escaped + `"`
}
