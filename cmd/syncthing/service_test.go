// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/svcutil"
)

func TestResolveServiceDirArgs(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	explicitHome := filepath.Join(tmpDir, "custom-home")
	got := resolveServiceDirArgs(explicitHome, filepath.Join(tmpDir, "sync-ds.exe"), filepath.Join(tmpDir, "cfg"), filepath.Join(tmpDir, "data"))
	want := []string{"--home=" + explicitHome}
	if !slices.Equal(got, want) {
		t.Fatalf("explicit home mismatch: got %v, want %v", got, want)
	}

	portableDir := filepath.Join(tmpDir, "portable")
	if err := os.MkdirAll(portableDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(portableDir, "config.xml"), []byte("<configuration></configuration>"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = resolveServiceDirArgs("", filepath.Join(portableDir, "sync-ds.exe"), filepath.Join(tmpDir, "other-cfg"), filepath.Join(tmpDir, "other-data"))
	want = []string{"--home=" + portableDir}
	if !slices.Equal(got, want) {
		t.Fatalf("portable config mismatch: got %v, want %v", got, want)
	}

	sameDir := filepath.Join(tmpDir, "shared")
	got = resolveServiceDirArgs("", filepath.Join(tmpDir, "bin", "sync-ds.exe"), sameDir, sameDir)
	want = []string{"--home=" + sameDir}
	if !slices.Equal(got, want) {
		t.Fatalf("same dir mismatch: got %v, want %v", got, want)
	}

	cfgDir := filepath.Join(tmpDir, "cfg2")
	dataDir := filepath.Join(tmpDir, "data2")
	got = resolveServiceDirArgs("", filepath.Join(tmpDir, "bin", "sync-ds.exe"), cfgDir, dataDir)
	want = []string{"--config=" + cfgDir, "--data=" + dataDir}
	if !slices.Equal(got, want) {
		t.Fatalf("split dir mismatch: got %v, want %v", got, want)
	}
}

func TestShouldAutoRestartService(t *testing.T) {
	t.Parallel()
	if !shouldAutoRestartService(svcutil.ExitUpgrade) {
		t.Fatal("expected ExitUpgrade to trigger service restart")
	}
	if !shouldAutoRestartService(svcutil.ExitRestart) {
		t.Fatal("expected ExitRestart to trigger service restart")
	}
	if shouldAutoRestartService(svcutil.ExitSuccess) || shouldAutoRestartService(svcutil.ExitError) {
		t.Fatal("did not expect normal stop or error to trigger restart helper")
	}
}

func TestCleanupOldUpgradeBinaryForPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := filepath.Join(dir, "sync-ds.exe")
	old := bin + ".old"
	fallback := bin + ".old.123456789"
	for _, p := range []string{old, fallback} {
		if err := os.WriteFile(p, []byte("old-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cleanupOldUpgradeBinaryForPath(bin)
	for _, p := range []string{old, fallback} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected %s cleaned up, stat err=%v", p, err)
		}
	}
}

func TestRollbackFailedUpgradeBinary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := filepath.Join(dir, "sync-ds.exe")
	old := bin + ".old"

	if err := os.WriteFile(bin, []byte("broken-new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("healthy-old"), 0o600); err != nil {
		t.Fatal(err)
	}

	if rollbackFailedUpgradeBinary(bin, 20*time.Second) {
		t.Fatal("did not expect rollback after healthy grace window")
	}

	if !rollbackFailedUpgradeBinary(bin, 2*time.Second) {
		t.Fatal("expected rollback when crashing within grace window")
	}
	got, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "healthy-old" {
		t.Fatalf("expected restored healthy-old binary, got %q", string(got))
	}
}
