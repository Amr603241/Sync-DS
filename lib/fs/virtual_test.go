// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package fs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVirtualDehydrateAndHydrateRoundtrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fpath := filepath.Join(dir, "docs", "large.bin")
	if err := os.MkdirAll(filepath.Dir(fpath), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(fpath, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	stub, err := DehydrateVirtualFile(dir, "docs/large.bin")
	if err != nil {
		t.Fatalf("DehydrateVirtualFile failed: %v", err)
	}
	if stub.OriginalSize != int64(len(payload)) || !IsVirtualDehydrated(dir, "docs/large.bin") {
		t.Fatalf("unexpected stub state: %+v", stub)
	}
	info, _ := os.Stat(fpath)
	if info.Size() != 0 {
		t.Fatalf("expected truncated placeholder size 0, got %d", info.Size())
	}

	if err := HydrateVirtualFile(dir, "docs/large.bin", payload); err != nil {
		t.Fatalf("HydrateVirtualFile failed: %v", err)
	}
	if IsVirtualDehydrated(dir, "docs/large.bin") {
		t.Fatal("expected dehydrated stub removed after hydrate")
	}
	got, _ := os.ReadFile(fpath)
	if string(got) != string(payload) {
		t.Fatalf("hydrated content mismatch: %q", string(got))
	}
}
