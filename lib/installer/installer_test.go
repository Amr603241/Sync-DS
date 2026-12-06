// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package installer

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestPayloadZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestNormalizeInstallOptionsDefaults(t *testing.T) {
	t.Parallel()

	opts := NormalizeInstallOptions(InstallOptions{})
	if opts.InstallDir == "" {
		t.Fatalf("expected non-empty default InstallDir")
	}
	if opts.DataMode != DataModeShared {
		t.Fatalf("expected default DataMode %q, got %q", DataModeShared, opts.DataMode)
	}
	if !opts.StartService {
		t.Fatalf("expected StartService=true by default")
	}

	optsPortable := NormalizeInstallOptions(InstallOptions{
		InstallDir: `  C:\Portable\SyncDS\  `,
		DataMode:   DataMode("PORTABLE"),
	})
	if optsPortable.DataMode != DataModePortable {
		t.Fatalf("expected normalized DataMode %q, got %q", DataModePortable, optsPortable.DataMode)
	}
	if optsPortable.InstallDir != filepath.Clean(`C:\Portable\SyncDS`) {
		t.Fatalf("unexpected cleaned InstallDir %q", optsPortable.InstallDir)
	}
}

func TestExtractPayloadBinary(t *testing.T) {
	t.Parallel()

	payload := buildTestPayloadZip(t, map[string]string{
		"sync-ds-windows-amd64-v4.0.0-ds.1/README.txt": "docs",
		"sync-ds-windows-amd64-v4.0.0-ds.1/sync-ds.exe": "MZ-FAKE-SYNCDS-BINARY",
	})

	destDir := t.TempDir()
	destExe := filepath.Join(destDir, "sync-ds.exe")

	written, err := ExtractPayloadBinary(payload, "", destExe)
	if err != nil {
		t.Fatalf("ExtractPayloadBinary failed: %v", err)
	}
	if written != destExe {
		t.Fatalf("got path %q, want %q", written, destExe)
	}
	got, err := os.ReadFile(destExe)
	if err != nil {
		t.Fatalf("read extracted binary: %v", err)
	}
	if string(got) != "MZ-FAKE-SYNCDS-BINARY" {
		t.Fatalf("unexpected extracted payload content %q", string(got))
	}

	// Verify fallback when binary is missing in archive
	badZip := buildTestPayloadZip(t, map[string]string{"foo/bar.txt": "hello"})
	if _, err := ExtractPayloadBinary(badZip, "", filepath.Join(t.TempDir(), "sync-ds.exe")); err == nil {
		t.Fatalf("expected error when sync-ds.exe is missing from archive")
	}
}

func TestBackupExistingConfig(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	cfgPath := filepath.Join(dataDir, "config.xml")
	if err := os.WriteFile(cfgPath, []byte("<configuration version=\"37\"></configuration>"), 0o600); err != nil {
		t.Fatal(err)
	}

	backupPath, err := BackupExistingConfig(dataDir)
	if err != nil {
		t.Fatalf("BackupExistingConfig failed: %v", err)
	}
	if backupPath == "" || !strings.Contains(filepath.Base(backupPath), "config.xml.pre-setup-") {
		t.Fatalf("unexpected backup filename %q", backupPath)
	}
	got, err := os.ReadFile(backupPath)
	if err != nil || !strings.Contains(string(got), "<configuration") {
		t.Fatalf("backup content unreadable: err=%v got=%q", err, string(got))
	}
}

func TestBuildUninstallRegistryValues(t *testing.T) {
	t.Parallel()

	opts := InstallOptions{
		InstallDir: `C:\Program Files\SyncDS`,
		Version:    "v4.0.0-ds.1",
	}
	vals := BuildUninstallRegistryValues(opts, `C:\Program Files\SyncDS\sync-ds-uninstall.exe`, 42_000_000)
	if vals.DisplayName != "Sync DS" {
		t.Fatalf("DisplayName = %q, want Sync DS", vals.DisplayName)
	}
	if vals.DisplayVersion != "v4.0.0-ds.1" {
		t.Fatalf("DisplayVersion = %q", vals.DisplayVersion)
	}
	if !strings.Contains(vals.UninstallString, `sync-ds-uninstall.exe" /UNINSTALL`) {
		t.Fatalf("UninstallString missing /UNINSTALL: %q", vals.UninstallString)
	}
	if !strings.Contains(vals.QuietUninstallString, `/VERYSILENT`) {
		t.Fatalf("QuietUninstallString missing /VERYSILENT: %q", vals.QuietUninstallString)
	}
	if vals.EstimatedSizeKB == 0 {
		t.Fatalf("expected non-zero EstimatedSizeKB")
	}
}

func TestBuildShortcutSpecs(t *testing.T) {
	t.Parallel()

	specs := BuildShortcutSpecs(ShortcutOptions{
		ExePath:               `C:\Program Files\SyncDS\sync-ds.exe`,
		UninstallExePath:      `C:\Program Files\SyncDS\sync-ds-uninstall.exe`,
		StartMenuProgramsDir:  `C:\ProgramData\Microsoft\Windows\Start Menu\Programs`,
		DesktopDir:            `C:\Users\Public\Desktop`,
		CreateDesktopShortcut: true,
		CreateStartMenu:       true,
	})
	if len(specs) != 4 {
		t.Fatalf("expected 4 shortcuts (Dashboard, Tray, Uninstall, Desktop), got %d: %+v", len(specs), specs)
	}
}
