// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/tlsutil"
)

func TestResetAuthCLISubcommand(t *testing.T) {
	home := t.TempDir()
	prevConf := locations.GetBaseDir(locations.ConfigBaseDir)
	prevData := locations.GetBaseDir(locations.DataBaseDir)
	t.Cleanup(func() {
		_ = setConfigDataLocationsFromFlags("", prevConf, prevData)
	})

	if err := setConfigDataLocationsFromFlags(home, "", ""); err != nil {
		t.Fatalf("setConfigDataLocationsFromFlags: %v", err)
	}

	paths := backup.DefaultConfigPaths()
	cert, err := tlsutil.NewCertificate(paths.CertFile, paths.KeyFile, "syncthing", 3650, false)
	if err != nil {
		t.Fatalf("NewCertificate: %v", err)
	}
	devID := protocol.NewDeviceID(cert.Certificate[0])

	cfg := config.New(devID)
	cfg.GUI.User = "amr"
	if err := cfg.GUI.SetPassword("OldSecret!1"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.GUI.SetQuickLockPIN("2580"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.GUI.SetViewerLockPIN("1357"); err != nil {
		t.Fatal(err)
	}
	cfg.GUI.AutoLockMinutes = 15

	var buf bytes.Buffer
	if err := cfg.WriteXML(&buf); err != nil {
		t.Fatalf("WriteXML: %v", err)
	}
	if err := os.WriteFile(paths.ConfigFile, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// 1. Running with no flags must fail cleanly
	emptyCmd := &resetAuthCmd{}
	if err := emptyCmd.Run(); err == nil {
		t.Fatal("expected error when no reset action flags are specified")
	}

	// 2. --clear-pin clears PINs while preserving GUI User/Password
	pinCmd := &resetAuthCmd{ClearPIN: true}
	if err := pinCmd.Run(); err != nil {
		t.Fatalf("resetAuthCmd ClearPIN: %v", err)
	}
	w, _, err := config.Load(paths.ConfigFile, devID, events.NoopLogger)
	if err != nil {
		t.Fatal(err)
	}
	gui := w.GUI()
	if gui.HasQuickLockPIN() || gui.HasViewerLockPIN() || gui.AutoLockMinutes != 0 {
		t.Fatalf("expected PINs cleared, got pin=%v viewer=%v auto=%d", gui.HasQuickLockPIN(), gui.HasViewerLockPIN(), gui.AutoLockMinutes)
	}
	if gui.User != "amr" || gui.Password == "" {
		t.Fatalf("expected GUI password preserved when only --clear-pin used, got user=%q", gui.User)
	}

	// 3. --user and --password updates GUI password cleanly
	setCmd := &resetAuthCmd{User: "newadmin", Password: "NewStrongPassword!99"}
	if err := setCmd.Run(); err != nil {
		t.Fatalf("resetAuthCmd SetPassword: %v", err)
	}
	w, _, err = config.Load(paths.ConfigFile, devID, events.NoopLogger)
	if err != nil {
		t.Fatal(err)
	}
	gui = w.GUI()
	if gui.User != "newadmin" || gui.CompareHashedPassword("NewStrongPassword!99") != nil {
		t.Fatalf("expected updated user & valid password hash, got user=%q", gui.User)
	}

	// 4. --all clears both GUI auth and any configured PIN
	_ = (&resetAuthCmd{All: true}).Run()
	w, _, err = config.Load(paths.ConfigFile, devID, events.NoopLogger)
	if err != nil {
		t.Fatal(err)
	}
	gui = w.GUI()
	if gui.User != "" || gui.Password != "" || gui.HasQuickLockPIN() {
		t.Fatalf("expected --all to clear GUI auth and PINs, got user=%q passSet=%v pin=%v", gui.User, gui.Password != "", gui.HasQuickLockPIN())
	}
}
