// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestResolveServiceDirArgsModes(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	exeDir := filepath.Join(tmpDir, "app")
	exePath := filepath.Join(exeDir, "sync-ds.exe")
	progData := filepath.Join(tmpDir, "ProgramData")

	// 1. Explicit custom home path
	custom := filepath.Join(tmpDir, "custom-home")
	got := ResolveServiceDirArgs(ServiceDirOptions{
		OverrideHome: custom,
		ExePath:      exePath,
		ConfDir:      filepath.Join(tmpDir, "cfg"),
		DataDir:      filepath.Join(tmpDir, "data"),
		ProgramData:  progData,
	})
	if want := []string{"--home=" + custom}; !slices.Equal(got, want) {
		t.Fatalf("custom mode got %v, want %v", got, want)
	}

	// 2. Explicit portable mode
	got = ResolveServiceDirArgs(ServiceDirOptions{
		OverrideHome: ServiceHomePortable,
		ExePath:      exePath,
		ConfDir:      filepath.Join(tmpDir, "cfg"),
		DataDir:      filepath.Join(tmpDir, "data"),
		ProgramData:  progData,
	})
	if want := []string{"--home=" + exeDir}; !slices.Equal(got, want) {
		t.Fatalf("portable keyword got %v, want %v", got, want)
	}

	// 3. Explicit shared mode (ProgramData\SyncDS)
	got = ResolveServiceDirArgs(ServiceDirOptions{
		OverrideHome: ServiceHomeShared,
		ExePath:      exePath,
		ConfDir:      filepath.Join(tmpDir, "cfg"),
		DataDir:      filepath.Join(tmpDir, "data"),
		ProgramData:  progData,
	})
	if want := []string{"--home=" + filepath.Join(progData, "SyncDS")}; !slices.Equal(got, want) {
		t.Fatalf("shared keyword got %v, want %v", got, want)
	}

	// 4. Auto-detected .syncds-portable marker beside exe
	if err := os.MkdirAll(exeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exeDir, ".syncds-portable"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = ResolveServiceDirArgs(ServiceDirOptions{
		ExePath:     exePath,
		ConfDir:     filepath.Join(tmpDir, "cfg"),
		DataDir:     filepath.Join(tmpDir, "data"),
		ProgramData: progData,
	})
	if want := []string{"--home=" + exeDir}; !slices.Equal(got, want) {
		t.Fatalf("portable marker got %v, want %v", got, want)
	}
}

func TestExtractServiceHomeDir(t *testing.T) {
	t.Parallel()

	home := filepath.Join(t.TempDir(), "data")
	if got := ExtractServiceHomeDir([]string{"--home=" + home}); got != home {
		t.Fatalf("ExtractServiceHomeDir(--home) = %q, want %q", got, home)
	}
	if got := ExtractServiceHomeDir([]string{"--config=/tmp/c", "--data=" + home}); got != home {
		t.Fatalf("ExtractServiceHomeDir(--data) = %q, want %q", got, home)
	}
	if got := ExtractServiceHomeDirFromBinaryPath(`"C:\Program Files\SyncDS\sync-ds.exe" serve --no-console --no-browser "--home=C:\ProgramData\SyncDS"`); got != `C:\ProgramData\SyncDS` {
		t.Fatalf("ExtractServiceHomeDirFromBinaryPath = %q", got)
	}
}

func TestEnsureServiceDirectoryPermissions(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ACL test")
	}
	dir := filepath.Join(t.TempDir(), "SyncDSData")
	if err := EnsureServiceDirectoryPermissions(dir); err != nil {
		t.Fatalf("EnsureServiceDirectoryPermissions(%q) failed: %v", dir, err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected directory %q to exist, stat err=%v", dir, err)
	}
}
