// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/tlsutil"
)

func TestBackupCLISubcommands(t *testing.T) {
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
	var buf bytes.Buffer
	if err := cfg.WriteXML(&buf); err != nil {
		t.Fatalf("WriteXML: %v", err)
	}
	if err := os.WriteFile(paths.ConfigFile, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	outFile := filepath.Join(t.TempDir(), "cli-backup.stbackup")
	exportCmd := &backupExportCmd{
		Out:          outFile,
		Passphrase:   "cli-passphrase",
		IncludeHTTPS: false,
	}
	if err := exportCmd.Run(); err != nil {
		t.Fatalf("backupExportCmd.Run: %v", err)
	}
	if _, err := os.Stat(outFile); err != nil {
		t.Fatalf("expected exported file %s: %v", outFile, err)
	}

	dryCmd := &backupRestoreCmd{
		In:         outFile,
		Passphrase: "cli-passphrase",
		DryRun:     true,
	}
	if err := dryCmd.Run(); err != nil {
		t.Fatalf("backupRestoreCmd (DryRun) Run: %v", err)
	}

	restoreCmd := &backupRestoreCmd{
		In:         outFile,
		Passphrase: "cli-passphrase",
		DryRun:     false,
	}
	if err := restoreCmd.Run(); err != nil {
		t.Fatalf("backupRestoreCmd Run: %v", err)
	}

	listCmd := &backupListCmd{JSON: true}
	if err := listCmd.Run(); err != nil {
		t.Fatalf("backupListCmd Run: %v", err)
	}

	snaps, err := backup.DefaultSnapshotManager(10).ListSnapshots()
	if err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
	if len(snaps) != 1 || snaps[0].Reason != "pre-restore" {
		t.Fatalf("expected 1 pre-restore snapshot, got %+v", snaps)
	}
}
