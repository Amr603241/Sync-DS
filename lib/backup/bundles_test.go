// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"testing"

	"github.com/syncthing/syncthing/lib/config"
)

func TestFolderBundlesUpsertAndResolve(t *testing.T) {
	knownFolders := map[string]config.FolderConfiguration{
		"fin-docs":  {ID: "fin-docs", Label: "Finance"},
		"invoices":  {ID: "invoices", Label: "Invoices"},
		"media-raw": {ID: "media-raw", Label: "Media"},
	}

	b, err := NormalizeFolderBundle(config.FolderBundleConfig{
		Name:           "Accounting Pack",
		FolderIDs:      []string{"fin-docs", "invoices", "fin-docs", "nonexistent"},
		Compression:    "auto",
		AutoTunePuller: true,
	}, knownFolders)
	if err != nil {
		t.Fatalf("NormalizeFolderBundle failed: %v", err)
	}
	if b.ID == "" || len(b.FolderIDs) != 2 {
		t.Fatalf("expected slug ID and 2 deduplicated valid folders, got %+v", b)
	}

	bundles := UpsertFolderBundle(nil, b)
	if len(bundles) != 1 {
		t.Fatalf("expected 1 bundle, got %d", len(bundles))
	}

	// Updating same ID overwrites cleanly without duplicating.
	b.FolderIDs = []string{"fin-docs", "media-raw"}
	bundles = UpsertFolderBundle(bundles, b)
	if len(bundles) != 1 || bundles[0].FolderIDs[1] != "media-raw" {
		t.Fatalf("expected in-place update, got %+v", bundles)
	}

	resolved := ResolveBundleFolderIDs(bundles, []string{b.ID})
	if !resolved["fin-docs"] || !resolved["media-raw"] || resolved["invoices"] {
		t.Fatalf("unexpected resolved folder map: %+v", resolved)
	}

	// Reject empty folder set.
	if _, err := NormalizeFolderBundle(config.FolderBundleConfig{Name: "Empty"}, knownFolders); err == nil {
		t.Fatal("expected error when bundle has no valid folder IDs")
	}
}
