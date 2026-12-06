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
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestBuildLaunchCommand(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		exe  string
		args []string
		want string
	}{
		{
			name: "plain_path",
			exe:  `C:\Syncthing\syncthing.exe`,
			args: nil,
			want: `C:\Syncthing\syncthing.exe serve --no-console --no-browser`,
		},
		{
			name: "spaced_path_and_home",
			exe:  `C:\Program Files\Syncthing\syncthing.exe`,
			args: []string{`--home=C:\Users\Test User\AppData\Local\Syncthing`},
			want: `"C:\Program Files\Syncthing\syncthing.exe" serve --no-console --no-browser "--home=C:\Users\Test User\AppData\Local\Syncthing"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := BuildLaunchCommand(tc.exe, tc.args)
			if got != tc.want {
				t.Fatalf("BuildLaunchCommand(%q, %v) = %q, want %q", tc.exe, tc.args, got, tc.want)
			}
		})
	}
}

func TestRegistryAutoStartManager(t *testing.T) {
	t.Parallel()

	testKeyPath := fmt.Sprintf(`Software\SyncthingTestAutoStart_%d`, time.Now().UnixNano())
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, testKeyPath)
	})

	mgr := &registryAutoStartManager{
		keyPath:   testKeyPath,
		valueName: "SyncthingTest",
	}

	ctx := context.Background()

	status, err := mgr.Status(ctx)
	if err != nil {
		t.Fatalf("initial Status failed: %v", err)
	}
	if !status.Supported || status.Enabled {
		t.Fatalf("unexpected initial status: %+v", status)
	}

	if err := mgr.SetEnabled(ctx, true, []string{"--home=C:\\Test Home"}); err != nil {
		t.Fatalf("SetEnabled(true) failed: %v", err)
	}

	status, err = mgr.Status(ctx)
	if err != nil {
		t.Fatalf("Status after enable failed: %v", err)
	}
	if !status.Enabled {
		t.Fatalf("expected Enabled=true after SetEnabled(true), got %+v", status)
	}
	if !strings.Contains(status.Command, "--no-console --no-browser") {
		t.Fatalf("expected --no-console --no-browser in command %q", status.Command)
	}

	if err := mgr.SetEnabled(ctx, false, nil); err != nil {
		t.Fatalf("SetEnabled(false) failed: %v", err)
	}

	status, err = mgr.Status(ctx)
	if err != nil {
		t.Fatalf("Status after disable failed: %v", err)
	}
	if status.Enabled {
		t.Fatalf("expected Enabled=false after SetEnabled(false), got %+v", status)
	}

	// Verify Tray autostart registration independently
	if trayCmd := BuildTrayCommand(`C:\SyncDS\sync-ds.exe`, []string{`--home=C:\ProgramData\SyncDS`}); trayCmd != `C:\SyncDS\sync-ds.exe tray --home=C:\ProgramData\SyncDS` {
		t.Fatalf("unexpected BuildTrayCommand (unquoted): %q", trayCmd)
	}
	if trayCmdSpaced := BuildTrayCommand(`C:\Program Files\SyncDS\sync-ds.exe`, []string{`--home=C:\Program Data\SyncDS`}); trayCmdSpaced != `"C:\Program Files\SyncDS\sync-ds.exe" tray "--home=C:\Program Data\SyncDS"` {
		t.Fatalf("unexpected BuildTrayCommand (spaced): %q", trayCmdSpaced)
	}
	if err := mgr.SetTrayEnabled(ctx, true, []string{"--home=C:\\Test Home"}); err != nil {
		t.Fatalf("SetTrayEnabled(true) failed: %v", err)
	}
	status, err = mgr.Status(ctx)
	if err != nil || !status.TrayEnabled || !strings.Contains(status.TrayCommand, " tray ") {
		t.Fatalf("expected TrayEnabled=true with tray command, got %+v err=%v", status, err)
	}
	if err := mgr.SetTrayEnabled(ctx, false, nil); err != nil {
		t.Fatalf("SetTrayEnabled(false) failed: %v", err)
	}
	status, err = mgr.Status(ctx)
	if err != nil || status.TrayEnabled {
		t.Fatalf("expected TrayEnabled=false after disable, got %+v err=%v", status, err)
	}
}

func TestRegistryAutoStartManagerMachineTrayScope(t *testing.T) {
	t.Parallel()

	now := time.Now().UnixNano()
	hkcuPath := fmt.Sprintf(`Software\SyncthingTestAutoStartUser_%d`, now)
	hklmSimPath := fmt.Sprintf(`Software\SyncthingTestAutoStartMachine_%d`, now)
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, hkcuPath)
		_ = registry.DeleteKey(registry.CURRENT_USER, hklmSimPath)
	})

	mgr := &registryAutoStartManager{
		keyPath:        hkcuPath,
		machineRoot:    registry.CURRENT_USER,
		machineKeyPath: hklmSimPath,
		valueName:      "SyncDSTest",
	}

	ctx := context.Background()

	// 1. Machine tray fallback visible even when HKCU has no entry (simulates Session 0 service visibility).
	if err := mgr.SetMachineTrayEnabled(ctx, true, []string{`--home=C:\ProgramData\SyncDS`}); err != nil {
		t.Fatalf("SetMachineTrayEnabled(true) failed: %v", err)
	}
	st, err := mgr.Status(ctx)
	if err != nil {
		t.Fatalf("Status after machine tray enable failed: %v", err)
	}
	if !st.TrayEnabled || st.TrayScope != "hklm_run" || !strings.Contains(st.TrayCommand, " tray ") {
		t.Fatalf("expected TrayEnabled=true TrayScope=hklm_run, got %+v", st)
	}

	// 2. User HKCU tray entry takes precedence over HKLM for TrayScope.
	if err := mgr.SetTrayEnabled(ctx, true, []string{`--home=C:\User\SyncDS`}); err != nil {
		t.Fatalf("SetTrayEnabled(true) failed: %v", err)
	}
	st, err = mgr.Status(ctx)
	if err != nil {
		t.Fatalf("Status after HKCU tray enable failed: %v", err)
	}
	if !st.TrayEnabled || st.TrayScope != "hkcu_run" {
		t.Fatalf("expected TrayScope=hkcu_run precedence, got %+v", st)
	}

	// 3. Disabling HKCU falls back to HKLM; disabling HKLM clears TrayEnabled.
	if err := mgr.SetTrayEnabled(ctx, false, nil); err != nil {
		t.Fatalf("SetTrayEnabled(false) failed: %v", err)
	}
	st, err = mgr.Status(ctx)
	if err != nil || !st.TrayEnabled || st.TrayScope != "hklm_run" {
		t.Fatalf("expected fallback to hklm_run after HKCU removal, got %+v err=%v", st, err)
	}
	if err := mgr.SetMachineTrayEnabled(ctx, false, nil); err != nil {
		t.Fatalf("SetMachineTrayEnabled(false) failed: %v", err)
	}
	st, err = mgr.Status(ctx)
	if err != nil || st.TrayEnabled || st.TrayScope != "" {
		t.Fatalf("expected TrayEnabled=false TrayScope='', got %+v err=%v", st, err)
	}
}
