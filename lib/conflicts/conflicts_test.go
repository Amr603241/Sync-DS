// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package conflicts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
)

func TestScanAndResolveDomain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	orig := filepath.Join(dir, "doc.txt")
	conf := filepath.Join(dir, "doc.sync-conflict-20261206-120000-ABCD123.txt")
	_ = os.WriteFile(orig, []byte("v1"), 0o644)
	_ = os.WriteFile(conf, []byte("v2"), 0o644)

	folders := map[string]config.FolderConfiguration{
		"work": {
			ID:             "work",
			Label:          "Work",
			FilesystemType: config.FilesystemTypeBasic,
			Path:           dir,
		},
	}

	res, err := Scan(context.Background(), folders, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Conflicts) != 1 || res.Conflicts[0].OriginalPath != "doc.txt" || !res.Conflicts[0].OriginalExists {
		t.Fatalf("unexpected scan result: %+v", res)
	}

	if _, err := Resolve(folders["work"], ResolveRequest{
		FolderID:     "work",
		ConflictPath: "../escape.sync-conflict-20261206-120000-ABCD123.txt",
		Action:       "delete_conflict",
	}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}

	resolved, err := Resolve(folders["work"], ResolveRequest{
		FolderID:     "work",
		ConflictPath: res.Conflicts[0].ConflictPath,
		Action:       "keep_conflict",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.OriginalPath != "doc.txt" {
		t.Fatalf("unexpected resolved result: %+v", resolved)
	}
	got, _ := os.ReadFile(orig)
	if string(got) != "v2" {
		t.Fatalf("expected v2, got %q", string(got))
	}
}

func TestResolveRejectsSymlinkParentEscape(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	outsideTarget := filepath.Join(outside, "victim.sync-conflict-20261206-120000-DEV1234.txt")
	if err := os.WriteFile(outsideTarget, []byte("keep-safe"), 0o600); err != nil {
		t.Fatal(err)
	}

	folderRoot := t.TempDir()
	linkSubdir := filepath.Join(folderRoot, "escape-sub")
	if err := os.Symlink(outside, linkSubdir); err != nil {
		t.Skipf("symlink creation not permitted in environment: %v", err)
	}

	fCfg := config.FolderConfiguration{
		ID:             "conf-sym",
		FilesystemType: config.FilesystemTypeBasic,
		Path:           folderRoot,
	}
	if _, err := Resolve(fCfg, ResolveRequest{
		Action:       "delete_conflict",
		ConflictPath: "escape-sub/victim.sync-conflict-20261206-120000-DEV1234.txt",
	}); err == nil {
		t.Fatal("expected Resolve to reject conflict path traversing symlinked subdirectory")
	}
	if _, err := os.Stat(outsideTarget); err != nil {
		t.Fatalf("outside file should not have been deleted: %v", err)
	}
}

func BenchmarkConflictScan(b *testing.B) {
	dir := b.TempDir()
	for i := range 100 {
		name := filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i))
		_ = os.WriteFile(name, []byte("ok"), 0o644)
	}
	for i := range 10 {
		name := filepath.Join(dir, fmt.Sprintf("file-%03d.sync-conflict-20261206-120000-DEV1234.txt", i))
		_ = os.WriteFile(name, []byte("dup"), 0o644)
	}
	folders := map[string]config.FolderConfiguration{
		"bench": {
			ID:             "bench",
			FilesystemType: config.FilesystemTypeBasic,
			Path:           dir,
		},
	}

	b.ResetTimer()
	for range b.N {
		res, err := Scan(context.Background(), folders, "")
		if err != nil || len(res.Conflicts) != 10 {
			b.Fatalf("unexpected result: len=%d err=%v", len(res.Conflicts), err)
		}
	}
}
