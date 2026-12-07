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
	Supported   bool   `json:"supported"`
	Enabled     bool   `json:"enabled"`
	Command     string `json:"command,omitempty"`
	TrayEnabled bool   `json:"trayEnabled"`
	TrayCommand string `json:"trayCommand,omitempty"`
	Scope       string `json:"scope,omitempty"`
	TrayScope   string `json:"trayScope,omitempty"`
}

// AutoStartManager manages OS-level auto-start registration for Syncthing and its tray icon.
type AutoStartManager interface {
	Status(ctx context.Context) (AutoStartStatus, error)
	SetEnabled(ctx context.Context, enabled bool, launchArgs []string) error
	SetTrayEnabled(ctx context.Context, enabled bool, launchArgs []string) error
	SetMachineTrayEnabled(ctx context.Context, enabled bool, launchArgs []string) error
}

// BuildLaunchCommand constructs a properly quoted command line for launching
// Syncthing silently in the background with optional directory flags.
func BuildLaunchCommand(exePath string, extraArgs []string) string {
	return buildSubcommandLine(exePath, []string{"serve", "--no-console", "--no-browser"}, extraArgs)
}

// BuildTrayCommand constructs a properly quoted command line for launching
// Sync DS system tray in the user's desktop session.
func BuildTrayCommand(exePath string, extraArgs []string) string {
	return buildSubcommandLine(exePath, []string{"tray"}, extraArgs)
}

func buildSubcommandLine(exePath string, baseArgs, extraArgs []string) string {
	cleanExe := filepath.Clean(exePath)
	parts := make([]string, 0, 1+len(baseArgs)+len(extraArgs))
	parts = append(parts, quoteWindowsArg(cleanExe))
	parts = append(parts, baseArgs...)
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
	var b strings.Builder
	b.Grow(len(arg) + 4)
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(arg); i++ {
		switch arg[i] {
		case '\\':
			slashes++
		case '"':
			for ; slashes > 0; slashes-- {
				b.WriteString(`\\`)
			}
			b.WriteString(`\"`)
		default:
			for ; slashes > 0; slashes-- {
				b.WriteByte('\\')
			}
			b.WriteByte(arg[i])
		}
	}
	for ; slashes > 0; slashes-- {
		b.WriteString(`\\`)
	}
	b.WriteByte('"')
	return b.String()
}
