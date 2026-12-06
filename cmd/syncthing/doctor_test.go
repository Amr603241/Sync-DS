// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/tlsutil"
)

func TestRunDoctorDiagnosticsValidConfig(t *testing.T) {
	homeDir := t.TempDir()
	folderDir := t.TempDir()
	if err := locations.SetBaseDir(locations.ConfigBaseDir, homeDir); err != nil {
		t.Fatal(err)
	}
	if err := locations.SetBaseDir(locations.DataBaseDir, homeDir); err != nil {
		t.Fatal(err)
	}

	cert, err := tlsutil.NewCertificate(
		locations.Get(locations.CertFile),
		locations.Get(locations.KeyFile),
		"sync-ds",
		365,
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	myID := protocol.NewDeviceID(cert.Certificate[0])

	cfg := config.New(myID)
	cfg.Folders = append(cfg.Folders, config.FolderConfiguration{
		ID:          "test-folder",
		Label:       "Test Folder",
		Path:        folderDir,
		MinDiskFree: config.Size{Value: 0},
	})
	wrapper := config.Wrap(locations.Get(locations.ConfigFile), cfg, myID, events.NoopLogger)
	if err := wrapper.Save(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	report := runDoctorDiagnostics(ctx)
	if report.Summary.Fail != 0 {
		t.Fatalf("expected 0 failures, got report: %+v", report)
	}
	if report.Summary.Total < 5 {
		t.Fatalf("expected at least 5 checks, got %d", report.Summary.Total)
	}

	var foundIdentity, foundFolder bool
	for _, chk := range report.Checks {
		if chk.ID == "identity_config" {
			foundIdentity = true
			if chk.Status != doctorPass {
				t.Fatalf("expected identity_config pass, got %+v", chk)
			}
		}
		if chk.ID == "folder_test-folder" {
			foundFolder = true
			if chk.Status != doctorPass {
				t.Fatalf("expected folder_test-folder pass, got %+v", chk)
			}
		}
	}
	if !foundIdentity || !foundFolder {
		t.Fatalf("missing expected checks identity=%v folder=%v", foundIdentity, foundFolder)
	}
}
