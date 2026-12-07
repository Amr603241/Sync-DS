// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
)

func TestInviteTokenRoundTripAndValidation(t *testing.T) {
	_, devID := createTestConfigDir(t, false)

	tokStr, meta, err := EncodeInviteToken(devID, "Home Server", []string{"tcp://192.168.1.50:22000", "dynamic", "tcp://192.168.1.50:22000"})
	if err != nil {
		t.Fatalf("EncodeInviteToken: %v", err)
	}
	if !strings.HasPrefix(tokStr, InvitePrefix) {
		t.Fatalf("expected %s prefix, got %q", InvitePrefix, tokStr)
	}
	if len(meta.Addresses) != 2 {
		t.Fatalf("expected deduplicated 2 addresses, got %v", meta.Addresses)
	}

	parsed, err := ParseInviteToken("  " + tokStr + "\n")
	if err != nil {
		t.Fatalf("ParseInviteToken: %v", err)
	}
	if parsed.DeviceID != devID.String() || parsed.Name != "Home Server" || parsed.Code != meta.Code {
		t.Fatalf("unexpected parsed token: %+v", parsed)
	}

	for _, bad := range []string{"", "INVALID-123", InvitePrefix + "!!!", InvitePrefix + "e30"} {
		if _, err := ParseInviteToken(bad); !errors.Is(err, ErrInvalidInviteToken) {
			t.Fatalf("bad token %q: expected ErrInvalidInviteToken, got %v", bad, err)
		}
	}

	// Quick Bundle with optional folder hints & deduplication
	bundleStr, bundleMeta, err := EncodeInviteTokenWithFolders(
		devID,
		"Studio NAS",
		[]string{"tcp://10.0.0.1:22000"},
		[]InviteFolderHint{
			{ID: "docs", Label: "Documents"},
			{ID: "docs", Label: "Duplicate"},
			{ID: " ", Label: "Blank"},
			{ID: "media", Label: "Media"},
		},
	)
	if err != nil {
		t.Fatalf("EncodeInviteTokenWithFolders: %v", err)
	}
	if len(bundleMeta.Folders) != 2 {
		t.Fatalf("expected 2 deduplicated folder hints, got %+v", bundleMeta.Folders)
	}
	parsedBundle, err := ParseInviteToken(bundleStr)
	if err != nil {
		t.Fatalf("ParseInviteToken bundle: %v", err)
	}
	if len(parsedBundle.Folders) != 2 || parsedBundle.Folders[0].ID != "docs" || parsedBundle.Folders[1].Label != "Media" {
		t.Fatalf("unexpected parsed bundle folders: %+v", parsedBundle.Folders)
	}

	// Reject invite tokens with tampered welcome code
	if badTok, err := EncodeInviteTokenWithTamperCheckForTest(devID); err == nil {
		if _, err := ParseInviteToken(badTok); !errors.Is(err, ErrInvalidInviteToken) {
			t.Fatalf("expected tampered welcome code to return ErrInvalidInviteToken, got %v", err)
		}
	}
}

func TestDeviceRosterExportInspectAndImport(t *testing.T) {
	pathsSrc, devSrc := createTestConfigDir(t, false)
	_, devRemote1 := createTestConfigDir(t, false)
	_, devRemote2 := createTestConfigDir(t, false)

	cfgSrc := config.New(devSrc)
	cfgSrc.Devices = append(cfgSrc.Devices,
		config.DeviceConfiguration{
			DeviceID:          devRemote1,
			Name:              "Laptop",
			Addresses:         []string{"tcp://10.0.0.15:22000", "dynamic"},
			AutoAcceptFolders: true,
		},
		config.DeviceConfiguration{
			DeviceID:   devRemote2,
			Name:       "NAS",
			Addresses:  []string{"dynamic"},
			Introducer: true,
		},
	)

	rosterBytes, filename, roster, err := ExportDeviceRoster(cfgSrc, devSrc)
	if err != nil {
		t.Fatalf("ExportDeviceRoster: %v", err)
	}
	if !strings.HasSuffix(filename, ".syncds-devices.json") {
		t.Fatalf("unexpected roster filename %q", filename)
	}
	if len(roster.Devices) != 2 {
		t.Fatalf("expected 2 remote devices in roster, got %d", len(roster.Devices))
	}

	// Target machine has its own distinct identity (devDst) and already knows devRemote1 under an old name.
	pathsDst, devDst := createTestConfigDir(t, false)
	cfgDst := config.New(devDst)
	cfgDst.Devices = append(cfgDst.Devices, config.DeviceConfiguration{
		DeviceID:  devRemote1,
		Name:      "Old Laptop Name",
		Addresses: []string{"dynamic"},
	})

	w := config.Wrap(pathsDst.ConfigFile, cfgDst, devDst, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	preview, err := InspectDeviceRoster(rosterBytes, w.RawCopy(), devDst)
	if err != nil {
		t.Fatalf("InspectDeviceRoster: %v", err)
	}
	if preview.TotalDevices != 2 || preview.NewCount != 1 || preview.ExistingCount != 1 {
		t.Fatalf("unexpected preview counts: %+v", preview)
	}

	snapMgr := NewSnapshotManager(filepath.Join(t.TempDir(), "backups"), 5)

	// Merge mode: adds devRemote2, skips devRemote1
	mergeRes, err := ImportDeviceRoster(rosterBytes, w, "merge", pathsDst, snapMgr)
	if err != nil {
		t.Fatalf("ImportDeviceRoster merge: %v", err)
	}
	if mergeRes.Added != 1 || mergeRes.Updated != 0 || mergeRes.Skipped != 1 || mergeRes.PreImportBackup == "" {
		t.Fatalf("unexpected merge result: %+v", mergeRes)
	}
	if d, ok := w.Device(devRemote1); !ok || d.Name != "Old Laptop Name" {
		t.Fatalf("merge mode should preserve existing device name, got %+v", d)
	}

	// Update mode: updates devRemote1 name & addresses
	updRes, err := ImportDeviceRoster(rosterBytes, w, "update", pathsDst, snapMgr)
	if err != nil {
		t.Fatalf("ImportDeviceRoster update: %v", err)
	}
	if updRes.Added != 0 || updRes.Updated != 2 {
		t.Fatalf("unexpected update result: %+v", updRes)
	}
	if d, ok := w.Device(devRemote1); !ok || d.Name != "Laptop" || !d.AutoAcceptFolders {
		t.Fatalf("update mode did not apply fields: %+v", d)
	}
	if pathsSrc.ConfigFile == "" {
		t.Fatal("expected non-empty source config path")
	}
}
