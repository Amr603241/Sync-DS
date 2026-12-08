// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunStorageBenchmark(t *testing.T) {
	dir := t.TempDir()
	res, err := RunStorageBenchmark(dir, 4)
	if err != nil {
		t.Fatalf("RunStorageBenchmark failed: %v", err)
	}
	if res.SizeMB != 4 || res.WriteMBps <= 0 || res.ReadMBps <= 0 {
		t.Fatalf("unexpected benchmark result: %+v", res)
	}
	// Verify no leftover temp benchmark file
	matches, _ := filepath.Glob(filepath.Join(dir, ".syncds-bench-*"))
	if len(matches) != 0 {
		t.Fatalf("expected temp benchmark file removed, found %v", matches)
	}
	// Reject non-existent path
	if _, err := RunStorageBenchmark(filepath.Join(dir, "missing-dir"), 4); err == nil && !os.IsNotExist(err) {
		t.Fatalf("expected error for missing directory")
	}
}
