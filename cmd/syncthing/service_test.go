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
