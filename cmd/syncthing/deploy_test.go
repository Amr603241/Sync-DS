// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/syncthing"
)

func TestDeployKitGenerateCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("STHOMEDIR", home)
	if err := setConfigDataLocationsFromFlags(home, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := syncthing.LoadOrGenerateCertificate(locations.Get(locations.CertFile), locations.Get(locations.KeyFile)); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(t.TempDir(), "SyncDS-Deploy.ps1")
	cmd := deployKitGenerateCmd{
		Out:             outPath,
		ServiceHomeMode: "shared",
		InstallDir:      `C:\SyncDS`,
		Folders:         "docs",
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("deployKitGenerateCmd.Run failed: %v", err)
	}
	bs, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(bs)
	if !strings.Contains(text, "STINV1-") || !strings.Contains(text, "$ServiceHomeMode = 'shared'") {
		t.Fatalf("unexpected generated deploy script content")
	}
}
