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

func TestAnalyzeStorageHealthAndPruneOldVersions(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	liveFile := filepath.Join(root, "important.docx")
	conflictFile := filepath.Join(root, "important.sync-conflict-20261206-120000-ABCD.docx")
	versionsDir := filepath.Join(root, ".stversions", "sub")
	oldVersion := filepath.Join(versionsDir, "important~20260101-010101.docx")
	recentVersion := filepath.Join(versionsDir, "important~20261205-010101.docx")

	if err := os.MkdirAll(versionsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(liveFile, make([]byte, 1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conflictFile, make([]byte, 512), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldVersion, make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recentVersion, make([]byte, 768), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(oldVersion, now.Add(-45*24*time.Hour), now.Add(-45*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(recentVersion, now.Add(-2*24*time.Hour), now.Add(-2*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	inputs := []FolderStorageInput{{ID: "docs", Label: "Docs", Path: root, MinDiskFreePct: 1.0}}
	health := AnalyzeStorageHealth(inputs, now)
	if len(health.Folders) != 1 {
		t.Fatalf("expected 1 folder health entry, got %d", len(health.Folders))
	}
	fh := health.Folders[0]
	if !fh.Accessible || fh.VersionsFiles != 2 || fh.VersionsBytes != 2816 || fh.Prunable30dFiles != 1 || fh.Prunable30dBytes != 2048 || fh.ConflictFiles != 1 || fh.ConflictBytes != 512 {
		t.Fatalf("unexpected folder storage metrics: %+v", fh)
	}

	// Dry-run reports 1 file without deleting anything
	dryRes, err := PruneOldVersions(inputs, "docs", 30, true, now)
	if err != nil || dryRes.DeletedFiles != 1 || dryRes.ReclaimedBytes != 2048 {
		t.Fatalf("unexpected dry-run prune result: %+v err=%v", dryRes, err)
	}
	if _, err := os.Stat(oldVersion); err != nil {
		t.Fatal("dry-run should not remove old version file")
	}

	// Real prune deletes ONLY oldVersion while preserving recentVersion and liveFile
	pruneRes, err := PruneOldVersions(inputs, "docs", 30, false, now)
	if err != nil || pruneRes.DeletedFiles != 1 || pruneRes.ReclaimedBytes != 2048 {
		t.Fatalf("unexpected real prune result: %+v err=%v", pruneRes, err)
	}
	if _, err := os.Stat(oldVersion); !os.IsNotExist(err) {
		t.Fatal("expected oldVersion to be deleted")
	}
	if _, err := os.Stat(recentVersion); err != nil {
		t.Fatal("recentVersion within retention window must be preserved")
	}
	if _, err := os.Stat(liveFile); err != nil {
		t.Fatal("primary live file must NEVER be modified")
	}
}
