// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package versioner

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
)

func TestBuildTimelineChronologicalAndFiltered(t *testing.T) {
	t1 := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 5, 3, 14, 0, 0, 0, time.UTC)

	versions := map[string][]FileVersion{
		"docs/report.txt": {
			{VersionTime: t1, ModTime: t1, Size: 100},
			{VersionTime: t3, ModTime: t3, Size: 140},
		},
		"assets/logo.png": {
			{VersionTime: t2, ModTime: t2, Size: 4096},
		},
	}

	all := BuildTimeline(versions, "", "", 50)
	if len(all) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(all))
	}
	if !all[0].VersionTime.Equal(t3) || all[0].FilePath != "docs/report.txt" {
		t.Fatalf("expected newest entry first, got %+v", all[0])
	}
	if !all[1].VersionTime.Equal(t2) || all[2].VersionTime.Equal(t1) == false {
		t.Fatalf("expected descending chronological order, got %+v", all)
	}

	filtered := BuildTimeline(versions, "report", ".txt", 50)
	if len(filtered) != 2 {
		t.Fatalf("expected 2 filtered entries, got %d", len(filtered))
	}
}

func TestCompareVersionWithCurrentTextBinaryAndTraversal(t *testing.T) {
	root := t.TempDir()
	stVersions := filepath.Join(root, ".stversions")
	if err := os.MkdirAll(filepath.Join(stVersions, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}

	verTime := time.Date(2026, 6, 10, 9, 30, 0, 0, time.Local)
	tag := verTime.Format(TimeFormat)

	// Text file compare
	if err := os.WriteFile(filepath.Join(root, "notes", "plan.txt"), []byte("line1\nline2-new\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stVersions, "notes", "plan~"+tag+".txt"), []byte("line1\nline2-old\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Binary file compare
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{0x00, 0x01, 0x02, 0x03, 0x04}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stVersions, "bin~"+tag+".dat"), []byte{0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}

	fCfg := config.FolderConfiguration{
		ID:   "test-folder",
		Path: root,
		Versioning: config.VersioningConfiguration{
			Type: "simple",
		},
	}

	res, err := CompareVersionWithCurrent(fCfg, "notes/plan.txt", verTime)
	if err != nil {
		t.Fatalf("text compare failed: %v", err)
	}
	if !res.IsText || len(res.DiffLines) == 0 {
		t.Fatalf("expected text diff lines, got %+v", res)
	}
	hasDel, hasAdd := false, false
	for _, dl := range res.DiffLines {
		if dl.Kind == "del" && dl.Text == "line2-old" {
			hasDel = true
		}
		if dl.Kind == "add" && dl.Text == "line2-new" {
			hasAdd = true
		}
	}
	if !hasDel || !hasAdd {
		t.Fatalf("expected del/add for line2, got %+v", res.DiffLines)
	}

	binRes, err := CompareVersionWithCurrent(fCfg, "bin.dat", verTime)
	if err != nil {
		t.Fatalf("binary compare failed: %v", err)
	}
	if binRes.IsText || binRes.SizeDelta != 3 {
		t.Fatalf("expected binary metadata delta=3, got %+v", binRes)
	}

	// Traversal rejection
	for _, bad := range []string{"../secret.txt", `..\..\secret.txt`, "/etc/passwd", ""} {
		if _, err := CompareVersionWithCurrent(fCfg, bad, verTime); err == nil {
			t.Errorf("expected traversal/invalid path error for %q", bad)
		}
	}
}
