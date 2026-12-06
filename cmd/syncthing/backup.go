// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/build"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

type backupCmd struct {
	Export        backupExportCmd        `cmd:"" help:"Export Sync DS configuration and device identity backup"`
	Restore       backupRestoreCmd       `cmd:"" help:"Validate and restore Sync DS configuration and identity backup"`
	List          backupListCmd          `cmd:"" help:"List local automatic and pre-restore backup snapshots"`
	ExportDevices backupExportDevicesCmd `cmd:"export-devices" help:"Export paired remote devices roster (.syncds-devices.json)"`
	ImportDevices backupImportDevicesCmd `cmd:"import-devices" help:"Import paired remote devices roster into current configuration"`
}

type backupExportCmd struct {
	Out          string `short:"o" placeholder:"PATH" help:"Output file or directory path (default: current directory)"`
	Passphrase   string `short:"p" env:"STBACKUPPASSPHRASE" help:"Encrypt backup bundle with AES-256-GCM passphrase"`
	IncludeHTTPS bool   `default:"true" negatable:"" help:"Include GUI HTTPS certificate and key if present"`
}

type backupRestoreCmd struct {
	In         string `short:"i" required:"" placeholder:"PATH" help:"Path to backup archive (.zip or .stbackup)"`
	Passphrase string `short:"p" env:"STBACKUPPASSPHRASE" help:"Passphrase for encrypted .stbackup archive"`
	DryRun     bool   `help:"Validate and inspect backup contents without modifying disk"`
}

type backupListCmd struct {
	JSON bool `help:"Print snapshot metadata as JSON"`
}

type backupExportDevicesCmd struct {
	Out string `short:"o" placeholder:"PATH" help:"Output JSON file or directory path"`
}

type backupImportDevicesCmd struct {
	In     string `short:"i" required:"" placeholder:"PATH" help:"Path to .syncds-devices.json roster file"`
	Mode   string `default:"merge" enum:"merge,update" help:"Import mode: merge (add missing only) or update (add and update existing)"`
	DryRun bool   `help:"Preview devices without modifying configuration"`
}

func (c *backupExportCmd) Run() error {
	payload, defaultName, manifest, err := backup.ExportBundle(backup.DefaultConfigPaths(), backup.ExportOptions{
		IncludeHTTPS:     c.IncludeHTTPS,
		Passphrase:       c.Passphrase,
		SyncthingVersion: build.LongVersion,
		Reason:           "cli-export",
	})
	if err != nil {
		return err
	}

	outPath := c.Out
	if outPath == "" {
		outPath = defaultName
	} else if fi, err := os.Stat(outPath); err == nil && fi.IsDir() {
		outPath = filepath.Join(outPath, defaultName)
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outPath, payload, 0o600); err != nil {
		return fmt.Errorf("write backup file: %w", err)
	}

	fmt.Printf("Backup written to %s (%d bytes)\n", outPath, len(payload))
	fmt.Printf("Device ID: %s\nEncrypted: %v\nIncludes HTTPS: %v\n", manifest.DeviceID, c.Passphrase != "", manifest.IncludesHTTPS)
	return nil
}

func (c *backupRestoreCmd) Run() error {
	f, err := os.Open(c.In)
	if err != nil {
		return fmt.Errorf("open backup file: %w", err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, backup.MaxBundleSize+1))
	if err != nil {
		return fmt.Errorf("read backup file: %w", err)
	}
	if len(data) > backup.MaxBundleSize {
		return fmt.Errorf("%w (%d bytes max)", backup.ErrBundleTooLarge, backup.MaxBundleSize)
	}

	if c.DryRun {
		inspected, err := backup.InspectBundle(data, c.Passphrase)
		if err != nil {
			return err
		}
		fmt.Printf("Backup is valid (dry-run; no files modified).\n")
		fmt.Printf("Device ID: %s\nEncrypted: %v\nCreated: %s\nIncludes HTTPS: %v\n",
			inspected.DeviceID, inspected.Encrypted, inspected.Manifest.CreatedAt.Format("2006-01-02 15:04:05 UTC"), inspected.IncludesHTTPS)
		return nil
	}

	snapMgr := backup.DefaultSnapshotManager(10)
	res, err := backup.RestoreBundle(data, c.Passphrase, backup.DefaultConfigPaths(), snapMgr)
	if err != nil {
		return err
	}

	fmt.Printf("Restored backup successfully.\n")
	fmt.Printf("Device ID: %s\nRestored files: %v\n", res.DeviceID, res.RestoredFiles)
	if res.PreRestoreBackup != "" {
		fmt.Printf("Pre-restore safety snapshot saved: %s\n", res.PreRestoreBackup)
	}
	fmt.Println("Restart Syncthing if it is currently running to load the restored configuration.")
	return nil
}

func (c *backupListCmd) Run() error {
	mgr := backup.DefaultSnapshotManager(10)
	snaps, err := mgr.ListSnapshots()
	if err != nil {
		return err
	}

	if c.JSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"dir":       mgr.Dir(),
			"snapshots": snaps,
		})
	}

	fmt.Printf("Snapshot directory: %s\n", mgr.Dir())
	if len(snaps) == 0 {
		fmt.Println("No local backup snapshots found.")
		return nil
	}
	for _, s := range snaps {
		fmt.Printf("- %s  | %s | reason=%s | size=%d B | device=%s\n",
			s.Name, s.CreatedAt.Format("2006-01-02 15:04:05 UTC"), s.Reason, s.SizeBytes, s.DeviceID)
	}
	return nil
}

func loadLocalConfigForBackup() (config.Wrapper, protocol.DeviceID, error) {
	paths := backup.DefaultConfigPaths()
	cert, err := tls.LoadX509KeyPair(paths.CertFile, paths.KeyFile)
	if err != nil {
		return nil, protocol.EmptyDeviceID, fmt.Errorf("load device keypair: %w", err)
	}
	myID := protocol.NewDeviceID(cert.Certificate[0])
	w, _, err := config.Load(paths.ConfigFile, myID, events.NoopLogger)
	if err != nil {
		return nil, protocol.EmptyDeviceID, err
	}
	return w, myID, nil
}

func (c *backupExportDevicesCmd) Run() error {
	w, myID, err := loadLocalConfigForBackup()
	if err != nil {
		return err
	}
	raw, defaultName, roster, err := backup.ExportDeviceRoster(w.RawCopy(), myID)
	if err != nil {
		return err
	}

	outPath := c.Out
	if outPath == "" {
		outPath = defaultName
	} else if fi, err := os.Stat(outPath); err == nil && fi.IsDir() {
		outPath = filepath.Join(outPath, defaultName)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outPath, raw, 0o600); err != nil {
		return fmt.Errorf("write roster file: %w", err)
	}

	fmt.Printf("Exported %d paired device(s) to %s\n", len(roster.Devices), outPath)
	return nil
}

func (c *backupImportDevicesCmd) Run() error {
	f, err := os.Open(c.In)
	if err != nil {
		return fmt.Errorf("open roster file: %w", err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil {
		return fmt.Errorf("read roster file: %w", err)
	}

	w, myID, err := loadLocalConfigForBackup()
	if err != nil {
		return err
	}

	if c.DryRun {
		preview, err := backup.InspectDeviceRoster(raw, w.RawCopy(), myID)
		if err != nil {
			return err
		}
		fmt.Printf("Roster valid: %d device(s) (%d new, %d existing)\n", preview.TotalDevices, preview.NewCount, preview.ExistingCount)
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	defer func() {
		cancel()
		<-stopped
	}()

	res, err := backup.ImportDeviceRoster(raw, w, c.Mode, backup.DefaultConfigPaths(), backup.DefaultSnapshotManager(10))
	if err != nil {
		return err
	}
	fmt.Printf("Imported device roster (%s): added=%d, updated=%d, skipped=%d\n", res.Mode, res.Added, res.Updated, res.Skipped)
	if res.PreImportBackup != "" {
		fmt.Printf("Pre-import safety snapshot saved: %s\n", res.PreImportBackup)
	}
	return nil
}
