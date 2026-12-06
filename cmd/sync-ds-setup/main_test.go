// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"slices"
	"testing"

	"github.com/syncthing/syncthing/lib/installer"
)

func TestParseSetupArgs(t *testing.T) {
	t.Parallel()

	cfg, err := parseSetupArgs([]string{
		"/SILENT",
		`/DIR=D:\Apps\SyncDS`,
		"/DATAMODE=portable",
		"/NO-TRAY",
		`/PAYLOAD=C:\temp\payload.zip`,
	})
	if err != nil {
		t.Fatalf("parseSetupArgs failed: %v", err)
	}
	if !cfg.Silent || cfg.VerySilent {
		t.Fatalf("unexpected silent flags: %+v", cfg)
	}
	if cfg.InstallDir != `D:\Apps\SyncDS` {
		t.Fatalf("InstallDir = %q", cfg.InstallDir)
	}
	if cfg.DataMode != installer.DataModePortable {
		t.Fatalf("DataMode = %q, want portable", cfg.DataMode)
	}
	if cfg.LaunchTray {
		t.Fatalf("expected LaunchTray=false with /NO-TRAY")
	}
	if cfg.PayloadPath != `C:\temp\payload.zip` {
		t.Fatalf("PayloadPath = %q", cfg.PayloadPath)
	}

	uCfg, err := parseSetupArgs([]string{"/UNINSTALL", "/VERYSILENT", "--dir", `C:\Program Files\SyncDS`})
	if err != nil {
		t.Fatalf("uninstall parse failed: %v", err)
	}
	if !uCfg.Uninstall || !uCfg.Silent || !uCfg.VerySilent || uCfg.InstallDir != `C:\Program Files\SyncDS` {
		t.Fatalf("unexpected uninstall config: %+v", uCfg)
	}

	if _, err := parseSetupArgs([]string{"/DATAMODE=invalid"}); err == nil {
		t.Fatalf("expected error for invalid DATAMODE")
	}
}

func TestBuildForwardArgs(t *testing.T) {
	t.Parallel()

	args := buildForwardArgs(setupConfig{
		InstallDir:  `C:\Program Files\SyncDS`,
		DataMode:    installer.DataModePortable,
		PayloadPath: `C:\tmp\p.zip`,
		Silent:      true,
		VerySilent:  true,
		Uninstall:   true,
		StartService: true,
		LaunchTray:  false,
	})
	want := []string{
		"/VERYSILENT",
		"/UNINSTALL",
		`/DIR=C:\Program Files\SyncDS`,
		"/DATAMODE=portable",
		"/NO-TRAY",
		`/PAYLOAD=C:\tmp\p.zip`,
	}
	if !slices.Equal(args, want) {
		t.Fatalf("buildForwardArgs = %v, want %v", args, want)
	}
}
