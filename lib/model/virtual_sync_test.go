// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVirtualSyncManagerPolicyAndIdleSweep(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	oldFile := filepath.Join(dir, "archive.dat")
	if err := os.WriteFile(oldFile, []byte("some-old-data-123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().UTC().Add(-40 * 24 * time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	vm := NewVirtualSyncManager()
	pol := vm.SetPolicy("docs", true, 30)
	if !pol.Enabled || pol.DehydrateAfterDays != 30 {
		t.Fatalf("unexpected policy: %+v", pol)
	}

	swept, err := vm.SweepIdleFiles("docs", dir, 30*24*time.Hour, time.Now().UTC())
	if err != nil || swept != 1 {
		t.Fatalf("expected 1 swept file, got %d err=%v", swept, err)
	}
	updated := vm.Policy("docs")
	if updated.DehydratedCount != 1 || updated.SavedBytes <= 0 {
		t.Fatalf("expected saved bytes tracked, got %+v", updated)
	}
}
