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
	"path/filepath"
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

// BuildSyncDSFirewallScript generates a language-independent PowerShell script
// that strips conflicting inbound Block rules for exePath/SyncDS and creates
// clean Allow rules for Sync (TCP/UDP 22000), Local Discovery (UDP 21027), and
// Web GUI (TCP 8384, Domain/Private).
func BuildSyncDSFirewallScript(exePath string) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(exePath))
	if clean == "" || clean == "." {
		return "", fmt.Errorf("executable path is required")
	}
	for _, r := range clean {
		if r < 0x20 || r == 0x7f || (r >= 0x2018 && r <= 0x201F) || r == 0xFF07 {
			return "", fmt.Errorf("executable path contains unsafe characters")
		}
	}
	escaped := strings.ReplaceAll(clean, "'", "''")
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$exe = '%s'
$exeNorm = $exe.ToLowerInvariant()
Get-NetFirewallApplicationFilter -ErrorAction SilentlyContinue | ForEach-Object {
    $prog = [string]$_.Program
    if (-not $prog) { return }
    $progLower = $prog.ToLowerInvariant()
    if ($progLower -eq $exeNorm -or $progLower.EndsWith('\sync-ds.exe') -or $progLower.EndsWith('\syncthing.exe')) {
        $rule = $_ | Get-NetFirewallRule -ErrorAction SilentlyContinue
        if ($rule -and ($rule.Action -eq 'Block' -or $rule.DisplayGroup -eq 'Sync DS' -or $rule.DisplayName -like 'SyncDS*')) {
            $rule | Remove-NetFirewallRule -ErrorAction SilentlyContinue
        }
    }
}
Get-NetFirewallRule -DisplayName 'SyncDS*' -ErrorAction SilentlyContinue | Remove-NetFirewallRule -ErrorAction SilentlyContinue
New-NetFirewallRule -DisplayName 'SyncDS Sync TCP (22000)' -Group 'Sync DS' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 22000 -Program $exe -Profile Any | Out-Null
New-NetFirewallRule -DisplayName 'SyncDS QUIC UDP (22000)' -Group 'Sync DS' -Direction Inbound -Action Allow -Protocol UDP -LocalPort 22000 -Program $exe -Profile Any | Out-Null
New-NetFirewallRule -DisplayName 'SyncDS Local Discovery (21027)' -Group 'Sync DS' -Direction Inbound -Action Allow -Protocol UDP -LocalPort 21027 -Program $exe -Profile Any | Out-Null
New-NetFirewallRule -DisplayName 'SyncDS Web GUI (8384)' -Group 'Sync DS' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 8384 -Program $exe -Profile Domain,Private | Out-Null
`, escaped)
	return script, nil
}

// EnsureSyncDSFirewallRules removes conflicting Block rules for Sync DS and
// creates clean inbound Allow rules for exePath.
func EnsureSyncDSFirewallRules(exePath string) error {
	script, err := BuildSyncDSFirewallScript(exePath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("configure Sync DS firewall rules: %w", err)
		}
		return fmt.Errorf("configure Sync DS firewall rules: %w (%s)", err, msg)
	}
	return nil
}
