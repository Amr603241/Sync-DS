// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package installer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func escapePS(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x2018 && r <= 0x201F) || r == 0xFF07 {
			continue
		}
		if r == '\'' {
			b.WriteString("''")
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// BuildShortcutScript generates a PowerShell script using WScript.Shell COM to
// create Windows .lnk shortcuts without any external installer tooling.
func BuildShortcutScript(specs []ShortcutSpec) string {
	var b strings.Builder
	b.WriteString("$ErrorActionPreference = 'Stop'\n$sh = New-Object -ComObject WScript.Shell\n")
	for _, sp := range specs {
		fmt.Fprintf(&b, "$dir = Split-Path -Parent '%s'\n", escapePS(sp.LinkPath))
		b.WriteString("if ($dir -and -not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }\n")
		if strings.HasPrefix(strings.ToLower(sp.TargetPath), "http://") || strings.HasPrefix(strings.ToLower(sp.TargetPath), "https://") {
			// Create standard .lnk opening the default browser via explorer.exe so IconLocation works.
			fmt.Fprintf(&b, "$sc = $sh.CreateShortcut('%s')\n", escapePS(sp.LinkPath))
			b.WriteString("$sc.TargetPath = $env:SystemRoot + '\\explorer.exe'\n")
			fmt.Fprintf(&b, "$sc.Arguments = '%s'\n", escapePS(sp.TargetPath))
		} else {
			fmt.Fprintf(&b, "$sc = $sh.CreateShortcut('%s')\n", escapePS(sp.LinkPath))
			fmt.Fprintf(&b, "$sc.TargetPath = '%s'\n", escapePS(sp.TargetPath))
			if sp.Arguments != "" {
				fmt.Fprintf(&b, "$sc.Arguments = '%s'\n", escapePS(sp.Arguments))
			}
			if sp.WorkingDir != "" {
				fmt.Fprintf(&b, "$sc.WorkingDirectory = '%s'\n", escapePS(sp.WorkingDir))
			}
		}
		if sp.Description != "" {
			fmt.Fprintf(&b, "$sc.Description = '%s'\n", escapePS(sp.Description))
		}
		if sp.IconPath != "" {
			fmt.Fprintf(&b, "$sc.IconLocation = '%s'\n", escapePS(sp.IconPath))
		}
		b.WriteString("$sc.Save()\n")
	}
	return b.String()
}

func defaultStartMenuProgramsDir() string {
	if pd := strings.TrimSpace(os.Getenv("ProgramData")); pd != "" {
		return filepath.Join(pd, "Microsoft", "Windows", "Start Menu", "Programs")
	}
	return ""
}

func defaultPublicDesktopDir() string {
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		return filepath.Join(pub, "Desktop")
	}
	if up := strings.TrimSpace(os.Getenv("USERPROFILE")); up != "" {
		return filepath.Join(up, "Desktop")
	}
	return ""
}

func createShortcuts(ctx context.Context, specs []ShortcutSpec) error {
	if len(specs) == 0 {
		return nil
	}
	script := BuildShortcutScript(specs)
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create Windows shortcuts: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func removeShortcuts() {
	if sm := defaultStartMenuProgramsDir(); sm != "" {
		_ = os.RemoveAll(filepath.Join(sm, "Sync DS"))
	}
	if dt := defaultPublicDesktopDir(); dt != "" {
		_ = os.Remove(filepath.Join(dt, "Sync DS.lnk"))
	}
	if up := strings.TrimSpace(os.Getenv("USERPROFILE")); up != "" {
		_ = os.Remove(filepath.Join(up, "Desktop", "Sync DS.lnk"))
	}
}
