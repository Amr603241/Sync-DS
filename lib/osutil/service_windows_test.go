// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"context"
	"errors"
	"testing"
)

func TestWindowsServiceStatus(t *testing.T) {
	t.Parallel()

	mgr := DefaultServiceManager("SyncthingNonExistentTestService_12345")
	status, err := mgr.Status(context.Background())
	if err != nil {
		t.Fatalf("Status failed unexpectedly: %v", err)
	}
	if !status.Supported {
		t.Fatalf("expected Supported=true on Windows")
	}
	if status.Installed {
		t.Fatalf("expected Installed=false for non-existent service")
	}
}

func TestBuildElevatedPowerShellScriptAndParse(t *testing.T) {
	t.Parallel()

	script := buildElevatedPowerShellScript(`C:\Program Files\Sync DS\sync-ds.exe`, []string{`--home=C:\ProgramData\SyncDS`, "service", "install", "--start"})
	if script == "" {
		t.Fatal("expected non-empty PowerShell script")
	}
	encoded := encodeUTF16LEBase64(script)
	if encoded == "" {
		t.Fatal("expected non-empty base64 encoded command")
	}

	res, err := interpretElevationOutcome(1223, "", "UAC_CANCELLED")
	if err == nil || !errors.Is(err, ErrElevationCancelled) {
		t.Fatalf("expected ErrElevationCancelled for exit 1223, got res=%+v err=%v", res, err)
	}

	res, err = interpretElevationOutcome(5, "access denied opening SCM", "")
	if err == nil || !errors.Is(err, ErrElevationFailed) || res.ExitCode != 5 || res.Output != "access denied opening SCM" {
		t.Fatalf("expected ErrElevationFailed with output preserved, got res=%+v err=%v", res, err)
	}

	res, err = interpretElevationOutcome(0, "ok", "")
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("expected clean success for exit 0, got res=%+v err=%v", res, err)
	}
}

func TestServiceErrorLogHelpers(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	WriteServiceLastError(dir, "failed to bind 127.0.0.1:8384")
	if got := ReadServiceLastError(dir); got != "failed to bind 127.0.0.1:8384" {
		t.Fatalf("ReadServiceLastError = %q", got)
	}
	ClearServiceLastError(dir)
	if got := ReadServiceLastError(dir); got != "" {
		t.Fatalf("expected cleared error log, got %q", got)
	}
}

func TestParseExecutableFromBinaryPath(t *testing.T) {
	t.Parallel()

	got := extractExecutableFromBinaryPath(`"C:\Program Files\Sync DS\sync-ds.exe" serve --no-console --no-browser --home=C:\Data`)
	if got != `C:\Program Files\Sync DS\sync-ds.exe` {
		t.Fatalf("unexpected executable parse: %q", got)
	}
	got2 := extractExecutableFromBinaryPath(`C:\SyncDS\sync-ds.exe serve --no-console`)
	if got2 != `C:\SyncDS\sync-ds.exe` {
		t.Fatalf("unexpected unquoted executable parse: %q", got2)
	}
}
