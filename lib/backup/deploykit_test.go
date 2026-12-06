// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/protocol"
)

func TestGenerateDeployScript(t *testing.T) {
	t.Parallel()

	devID := protocol.NewDeviceID(sha256.New().Sum([]byte("syncds-hub-device")))
	tok, _, err := EncodeInviteTokenWithFolders(devID, "MainHub", []string{"tcp://192.168.1.10:22000", "dynamic"}, []InviteFolderHint{
		{ID: "docs", Label: "Shared Docs"},
	})
	if err != nil {
		t.Fatal(err)
	}

	bundle, err := GenerateDeployScript(DeployKitOptions{
		InviteToken:       tok,
		ServiceHomeMode:   "shared",
		InstallDir:        `C:\SyncDS`,
		EnableTray:        true,
		InstallService:    true,
		ConfigureFirewall: true,
	})
	if err != nil {
		t.Fatalf("GenerateDeployScript failed: %v", err)
	}
	if bundle.ScriptName != "SyncDS-Deploy.ps1" {
		t.Fatalf("unexpected script name: %q", bundle.ScriptName)
	}
	if bundle.SourceDeviceID != devID.String() || bundle.SourceDeviceName != "MainHub" {
		t.Fatalf("unexpected hub metadata: %+v", bundle)
	}
	for _, needle := range []string{
		"#Requires -RunAsAdministrator",
		tok,
		"*S-1-5-18:(OI)(CI)F",
		"service",
		"repair",
		"$ServiceHomeMode = 'shared'",
		"--service-home=$ServiceHomeMode",
		"SyncDSTray",
		"/rest/system/invite/parse",
		"netsh advfirewall",
	} {
		if !strings.Contains(bundle.ScriptContent, needle) {
			t.Fatalf("expected generated deploy script to contain %q", needle)
		}
	}

	// Reject malformed invite tokens cleanly
	if _, err := GenerateDeployScript(DeployKitOptions{InviteToken: "INVALID"}); err == nil {
		t.Fatal("expected error for invalid invite token")
	}
}
