// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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
	m := regexp.MustCompile(`\$DeployPayloadBase64\s*=\s*'([^']+)'`).FindStringSubmatch(text)
	if len(m) != 2 {
		t.Fatalf("expected $DeployPayloadBase64 assignment in deploy script")
	}
	rawJSON, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		t.Fatalf("invalid base64 payload: %v", err)
	}
	var payload struct {
		InviteToken     string `json:"inviteToken"`
		ServiceHomeMode string `json:"serviceHomeMode"`
	}
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		t.Fatalf("invalid JSON payload: %v", err)
	}
	if !strings.HasPrefix(payload.InviteToken, "STINV1-") || payload.ServiceHomeMode != "shared" {
		t.Fatalf("unexpected deploy payload: %+v", payload)
	}
}
