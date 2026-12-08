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
	"time"
)

func TestArchiveOldFolderFilesAndOversizedCount(t *testing.T) {
	root := t.TempDir()
	// Create .stfolder, .stversions, .stignore (must NEVER be moved)
	_ = os.MkdirAll(filepath.Join(root, ".stfolder"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, ".stversions"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".stignore"), []byte("*.tmp\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".stversions", "old~20250101-000000.txt"), []byte("ver"), 0o644)

	// Old file (45 days old) -> should be archived to .starchive/<YYYY-MM-DD>/
	oldFile := filepath.Join(root, "reports", "q1.pdf")
	_ = os.MkdirAll(filepath.Dir(oldFile), 0o755)
	_ = os.WriteFile(oldFile, []byte("old-report"), 0o644)
	oldTime := time.Now().Add(-45 * 24 * time.Hour)
	_ = os.Chtimes(oldFile, oldTime, oldTime)

	// Fresh file (2 days old) -> must remain untouched
	freshFile := filepath.Join(root, "reports", "q4.pdf")
	_ = os.WriteFile(freshFile, []byte("fresh-report"), 0o644)

	// Oversized file (> 1 MiB threshold when maxSizeMB=1)
	bigFile := filepath.Join(root, "big.bin")
	_ = os.WriteFile(bigFile, make([]byte, 2<<20), 0o644)

	oversized := CountOversizedFiles(root, 1)
	if oversized != 1 {
		t.Fatalf("expected 1 oversized file (>1 MiB), got %d", oversized)
	}

	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	res, err := ArchiveOldFolderFiles(root, 30, now)
	if err != nil {
		t.Fatalf("ArchiveOldFolderFiles failed: %v", err)
	}
	if res.ArchivedFiles != 1 {
		t.Fatalf("expected 1 archived file, got %+v", res)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("expected oldFile moved out of live path, stat err=%v", err)
	}
	archivedDest := filepath.Join(root, ".starchive", "2026-12-08", "reports", "q1.pdf")
	if _, err := os.Stat(archivedDest); err != nil {
		t.Fatalf("expected archived file at %q: %v", archivedDest, err)
	}
	// .stignore, .stversions, and freshFile must still exist
	for _, keep := range []string{filepath.Join(root, ".stignore"), filepath.Join(root, ".stversions", "old~20250101-000000.txt"), freshFile} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("expected %q preserved: %v", keep, err)
		}
	}
}
