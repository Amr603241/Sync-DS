// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/tlsutil"
)

func createTestConfigDir(t *testing.T, withHTTPS bool) (ConfigPaths, protocol.DeviceID) {
	t.Helper()
	dir := t.TempDir()
	paths := ConfigPathsFromDir(dir)

	cert, err := tlsutil.NewCertificate(paths.CertFile, paths.KeyFile, "syncthing", 3650, false)
	if err != nil {
		t.Fatalf("NewCertificate failed: %v", err)
	}
	devID := protocol.NewDeviceID(cert.Certificate[0])

	cfg := config.New(devID)
	cfg.Folders = append(cfg.Folders, config.FolderConfiguration{
		ID:    "test-folder",
		Label: "Test Folder",
		Path:  filepath.Join(dir, "sync"),
	})

	var buf bytes.Buffer
	if err := cfg.WriteXML(&buf); err != nil {
		t.Fatalf("WriteXML failed: %v", err)
	}
	if err := os.WriteFile(paths.ConfigFile, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile config failed: %v", err)
	}

	if withHTTPS {
		if _, err := tlsutil.NewCertificate(paths.HTTPSCertFile, paths.HTTPSKeyFile, "syncthing", 365, false); err != nil {
			t.Fatalf("NewCertificate HTTPS failed: %v", err)
		}
	}

	return paths, devID
}

func TestExportAndRestoreZip(t *testing.T) {
	srcPaths, devID := createTestConfigDir(t, true)

	bundle, filename, manifest, err := ExportBundle(srcPaths, ExportOptions{
		IncludeHTTPS:     true,
		SyncthingVersion: "v2.0.0-test",
	})
	if err != nil {
		t.Fatalf("ExportBundle failed: %v", err)
	}
	if !strings.HasSuffix(filename, ".zip") {
		t.Fatalf("expected .zip suffix, got %q", filename)
	}
	if IsEncrypted(bundle) {
		t.Fatal("expected unencrypted zip bundle")
	}
	if manifest.DeviceID != devID.String() {
		t.Fatalf("manifest device ID = %q, want %q", manifest.DeviceID, devID.String())
	}
	if !manifest.IncludesHTTPS {
		t.Fatal("expected manifest.IncludesHTTPS to be true")
	}

	dstDir := t.TempDir()
	dstPaths := ConfigPathsFromDir(dstDir)
	res, err := RestoreBundle(bundle, "", dstPaths, nil)
	if err != nil {
		t.Fatalf("RestoreBundle failed: %v", err)
	}
	if res.DeviceID != devID.String() {
		t.Fatalf("restored deviceID = %q, want %q", res.DeviceID, devID.String())
	}
	if !res.IncludesHTTPS || !res.RestartRequired {
		t.Fatalf("unexpected restore flags: %+v", res)
	}

	restoredCert, err := tls.LoadX509KeyPair(dstPaths.CertFile, dstPaths.KeyFile)
	if err != nil {
		t.Fatalf("LoadX509KeyPair on restored files failed: %v", err)
	}
	if got := protocol.NewDeviceID(restoredCert.Certificate[0]); got != devID {
		t.Fatalf("restored device ID = %s, want %s", got, devID)
	}
	if _, err := os.Stat(dstPaths.HTTPSCertFile); err != nil {
		t.Fatalf("expected https-cert.pem restored: %v", err)
	}
}

func TestEncryptedExportAndRestore(t *testing.T) {
	srcPaths, devID := createTestConfigDir(t, false)
	pass := "correct-horse-battery-staple!"

	bundle, filename, _, err := ExportBundle(srcPaths, ExportOptions{
		Passphrase: pass,
	})
	if err != nil {
		t.Fatalf("ExportBundle encrypted failed: %v", err)
	}
	if !strings.HasSuffix(filename, ".stbackup") {
		t.Fatalf("expected .stbackup suffix, got %q", filename)
	}
	if !IsEncrypted(bundle) {
		t.Fatal("expected encrypted magic header")
	}

	if _, err := InspectBundle(bundle, ""); !errors.Is(err, ErrPassphraseRequired) {
		t.Fatalf("expected ErrPassphraseRequired, got %v", err)
	}
	if _, err := InspectBundle(bundle, "wrong-password"); !errors.Is(err, ErrInvalidPassphraseOrCorrupt) {
		t.Fatalf("expected ErrInvalidPassphraseOrCorrupt, got %v", err)
	}

	dstPaths := ConfigPathsFromDir(t.TempDir())
	res, err := RestoreBundle(bundle, pass, dstPaths, nil)
	if err != nil {
		t.Fatalf("RestoreBundle encrypted failed: %v", err)
	}
	if !res.Encrypted || res.DeviceID != devID.String() {
		t.Fatalf("unexpected encrypted restore result: %+v", res)
	}
}

func TestRejectZipSlipAndDisallowedEntries(t *testing.T) {
	srcPaths, _ := createTestConfigDir(t, false)
	rawZip, _, _, err := ExportBundle(srcPaths, ExportOptions{})
	if err != nil {
		t.Fatalf("ExportBundle failed: %v", err)
	}

	for _, badName := range []string{"../evil.txt", `..\..\evil.txt`, "subdir/config.xml", "unexpected.txt"} {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)

		zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			rc, _ := f.Open()
			w, _ := zw.Create(f.Name)
			var tmp bytes.Buffer
			_, _ = tmp.ReadFrom(rc)
			_, _ = w.Write(tmp.Bytes())
			_ = rc.Close()
		}
		w, _ := zw.Create(badName)
		_, _ = w.Write([]byte("pwn"))
		_ = zw.Close()

		dstDir := t.TempDir()
		dstPaths := ConfigPathsFromDir(dstDir)
		if _, err := RestoreBundle(buf.Bytes(), "", dstPaths, nil); !errors.Is(err, ErrInvalidBundle) {
			t.Fatalf("bad entry %q: expected ErrInvalidBundle, got %v", badName, err)
		}
		if entries, _ := os.ReadDir(dstDir); len(entries) != 0 {
			t.Fatalf("bad entry %q wrote files to target dir: %v", badName, entries)
		}
	}
}

func TestRejectMismatchedKeypair(t *testing.T) {
	pathsA, _ := createTestConfigDir(t, false)
	pathsB, _ := createTestConfigDir(t, false)

	// Export valid A, then overwrite key.pem in archive with B's key (recomputing manifest would fail
	// checksum too, so test checksum mismatch AND a forged manifest with mismatched keypair).
	rawZip, _, _, err := ExportBundle(pathsA, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	keyB, err := os.ReadFile(pathsB.KeyFile)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: Tamper archive entry without updating manifest -> ErrChecksumMismatch
	tampered := replaceZipEntry(t, rawZip, fileKeyPEM, keyB)
	if _, err := InspectBundle(tampered, ""); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}

	// Case 2: Swap key.pem on disk before export -> ExportBundle refuses mismatched identity
	if err := os.WriteFile(pathsA.KeyFile, keyB, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ExportBundle(pathsA, ExportOptions{}); !errors.Is(err, ErrInvalidIdentityPair) {
		t.Fatalf("expected ErrInvalidIdentityPair, got %v", err)
	}
}

func TestPreRestoreSnapshotAndRetention(t *testing.T) {
	pathsA, devA := createTestConfigDir(t, false)
	pathsB, devB := createTestConfigDir(t, false)

	bundleA, _, _, err := ExportBundle(pathsA, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}

	snapDir := filepath.Join(t.TempDir(), "backups")
	mgr := NewSnapshotManager(snapDir, 3)

	// Restore A onto B: must create pre-restore safety snapshot of B first.
	res, err := RestoreBundle(bundleA, "", pathsB, mgr)
	if err != nil {
		t.Fatalf("RestoreBundle onto B failed: %v", err)
	}
	if res.DeviceID != devA.String() {
		t.Fatalf("expected restored device A (%s), got %s", devA, res.DeviceID)
	}
	if res.PreRestoreBackup == "" {
		t.Fatal("expected pre-restore safety snapshot filename")
	}

	snaps, err := mgr.ListSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].DeviceID != devB.String() || snaps[0].Reason != "pre-restore" {
		t.Fatalf("unexpected pre-restore snapshot: %+v", snaps)
	}

	// Now create 4 more snapshots and verify retention=3 keeps only the newest 3.
	for i := 0; i < 4; i++ {
		time.Sleep(2 * time.Millisecond)
		if _, err := mgr.CreateSnapshot(pathsB, "config-change", false, ""); err != nil {
			t.Fatalf("CreateSnapshot %d failed: %v", i, err)
		}
	}
	snaps, err = mgr.ListSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 3 {
		t.Fatalf("expected 3 retained snapshots, got %d", len(snaps))
	}

	// Test cooldown skips immediate second snapshot.
	if _, created, err := mgr.CreateSnapshotWithCooldown(pathsB, "auto", false, "", time.Minute); err != nil || !created {
		t.Fatalf("expected first cooldown snapshot to be created, created=%v err=%v", created, err)
	}
	if _, created, err := mgr.CreateSnapshotWithCooldown(pathsB, "auto", false, "", time.Minute); err != nil || created {
		t.Fatalf("expected second immediate cooldown snapshot to be skipped, created=%v err=%v", created, err)
	}
}

func replaceZipEntry(t *testing.T, rawZip []byte, target string, newData []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var tmp bytes.Buffer
		_, _ = tmp.ReadFrom(rc)
		_ = rc.Close()

		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == target {
			_, _ = w.Write(newData)
		} else {
			_, _ = w.Write(tmp.Bytes())
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
