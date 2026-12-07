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
		"$DeployPayloadBase64",
		"FromBase64String",
		"ConvertFrom-Json",
		"*S-1-5-18:(OI)(CI)F",
		"service",
		"repair",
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

func TestGenerateDeployScriptRejectsInjectionAndUnsafeURLs(t *testing.T) {
	t.Parallel()

	devID := protocol.NewDeviceID(sha256.New().Sum([]byte("syncds-inject-device")))
	maliciousName := "Hub #> ; Start-Process calc.exe ; <# \u2018evil\u2019"
	tok, _, err := EncodeInviteTokenWithFolders(devID, maliciousName, []string{"tcp://192.168.1.10:22000"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	bundle, err := GenerateDeployScript(DeployKitOptions{
		InviteToken:     tok,
		ServiceHomeMode: "shared",
		InstallDir:      `C:\SyncDS`,
	})
	if err != nil {
		t.Fatalf("GenerateDeployScript failed for valid options: %v", err)
	}
	if strings.Contains(bundle.ScriptContent, "Start-Process calc.exe") {
		t.Fatal("malicious device name leaked into PowerShell script source")
	}
	if !strings.Contains(bundle.ScriptContent, "FromBase64String") || !strings.Contains(bundle.ScriptContent, "ConvertFrom-Json") {
		t.Fatal("expected script to pass parameters safely via Base64-decoded JSON")
	}

	// Reject dangerous InstallDir characters
	for _, badDir := range []string{
		`C:\SyncDS"; calc.exe`,
		"C:\\SyncDS\nStart-Process calc",
		"C:\\SyncDS\u2018test",
		`relative\path`,
	} {
		if _, err := GenerateDeployScript(DeployKitOptions{
			InviteToken: tok,
			InstallDir:  badDir,
		}); err == nil {
			t.Fatalf("expected GenerateDeployScript to reject unsafe installDir %q", badDir)
		}
	}

	// Reject insecure / untrusted DownloadURL
	for _, badURL := range []string{
		"http://github.com/Amr603241/Sync-DS/releases/latest/download/sync-ds.zip",
		"https://evil.example.com/sync-ds.zip",
		"https://127.0.0.1/sync-ds.zip",
		"javascript:alert(1)",
	} {
		if _, err := GenerateDeployScript(DeployKitOptions{
			InviteToken: tok,
			DownloadURL: badURL,
		}); err == nil {
			t.Fatalf("expected GenerateDeployScript to reject untrusted downloadUrl %q", badURL)
		}
	}
}
