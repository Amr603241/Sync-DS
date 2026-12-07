// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInspectFolderForSetupSuggestsSmartIgnores(t *testing.T) {
	root := t.TempDir()

	// Create normal files + heavy transient artifacts.
	mustWriteBytes(t, filepath.Join(root, "report.docx"), 4096)
	mustWriteBytes(t, filepath.Join(root, "~$report.docx"), 512)
	mustWriteBytes(t, filepath.Join(root, "Thumbs.db"), 2048)
	mustWriteBytes(t, filepath.Join(root, "draft.tmp"), 1024)
	mustWriteBytes(t, filepath.Join(root, "node_modules", "pkg", "index.js"), 16384)
	mustWriteBytes(t, filepath.Join(root, ".git", "objects", "pack.idx"), 8192)

	res, err := InspectFolderForSetup(context.Background(), root, 1500*time.Millisecond, 25000)
	if err != nil {
		t.Fatalf("InspectFolderForSetup failed: %v", err)
	}
	if !res.Exists || !res.IsDir {
		t.Fatalf("expected existing dir, got %+v", res)
	}
	if res.FileCount != 6 || res.TotalBytes != 4096+512+2048+1024+16384+8192 {
		t.Fatalf("unexpected counts/bytes: %+v", res)
	}

	patterns := make(map[string]IgnoreSuggestion)
	for _, s := range res.SuggestedIgnores {
		patterns[s.Pattern] = s
	}
	for _, want := range []string{"/node_modules", "/.git", "*.tmp", "~$*", "Thumbs.db"} {
		if _, ok := patterns[want]; !ok {
			t.Fatalf("expected smart ignore suggestion %q in %+v", want, res.SuggestedIgnores)
		}
	}
	if patterns["/node_modules"].EstimatedBytes != 16384 {
		t.Fatalf("node_modules estimated bytes = %d, want 16384", patterns["/node_modules"].EstimatedBytes)
	}
}

func TestInspectFolderForSetupRespectsMaxEntriesAndRejectsUNC(t *testing.T) {
	if _, err := InspectFolderForSetup(context.Background(), `\\server\share\dir`, time.Second, 100); err == nil {
		t.Fatal("expected UNC path to be rejected")
	}

	root := t.TempDir()
	for i := 0; i < 30; i++ {
		mustWriteBytes(t, filepath.Join(root, "f"+string(rune('a'+i%26))+string(rune('0'+i/26))+".txt"), 100)
	}

	res, err := InspectFolderForSetup(context.Background(), root, time.Second, 10)
	if err != nil {
		t.Fatalf("InspectFolderForSetup capped failed: %v", err)
	}
	if !res.Truncated {
		t.Fatalf("expected Truncated=true when entries exceed cap 10, got %+v", res)
	}
}

func mustWriteBytes(t *testing.T, p string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}
