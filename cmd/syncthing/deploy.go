// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"crypto/tls"
	"fmt"
	"os"
	"strings"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/protocol"
)

type deployKitCmd struct {
	Generate deployKitGenerateCmd `cmd:"" help:"Generate a SyncDS-Deploy.ps1 one-click onboarding script for new Windows PCs"`
}

type deployKitGenerateCmd struct {
	Out             string `name:"out" short:"o" default:"SyncDS-Deploy.ps1" help:"Output PowerShell script path"`
	ServiceHomeMode string `name:"service-home" default:"shared" help:"Service home mode on target PCs ('shared', 'portable', or explicit path)"`
	InstallDir      string `name:"install-dir" default:"C:\\SyncDS" help:"Target installation directory on new PCs"`
	Folders         string `name:"folders" help:"Comma-separated folder IDs to embed as quick-share hints"`
	NoTray          bool   `name:"no-tray" help:"Disable automatic System Tray registration"`
	NoService       bool   `name:"no-service" help:"Skip automatic Windows service installation"`
	NoFirewall      bool   `name:"no-firewall" help:"Skip Windows Firewall rule creation"`
}

func (c *deployKitGenerateCmd) Run() error {
	bundle, err := c.buildBundle()
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.Out, []byte(bundle.ScriptContent), 0o600); err != nil {
		return fmt.Errorf("write deploy script %q: %w", c.Out, err)
	}
	fmt.Printf("Generated Sync DS Multi-PC Deployment Kit: %s (hub=%s)\n", c.Out, bundle.SourceDeviceID)
	return nil
}

func (c *deployKitGenerateCmd) buildBundle() (backup.DeployKitBundle, error) {
	cfg, err := loadOrDefaultConfig()
	if err != nil {
		return backup.DeployKitBundle{}, fmt.Errorf("load configuration: %w", err)
	}
	cert, err := tls.LoadX509KeyPair(locations.Get(locations.CertFile), locations.Get(locations.KeyFile))
	if err != nil {
		return backup.DeployKitBundle{}, fmt.Errorf("load device certificate: %w", err)
	}
	devID := protocol.NewDeviceID(cert.Certificate[0])
	name := ""
	var addrs []string
	if dev, ok := cfg.Device(devID); ok {
		name = dev.Name
		addrs = append(addrs, dev.Addresses...)
	}
	if name == "" {
		if h, hErr := os.Hostname(); hErr == nil {
			name = h
		}
	}

	var hints []backup.InviteFolderHint
	if trimmed := strings.TrimSpace(c.Folders); trimmed != "" {
		foldersMap := cfg.Folders()
		for _, part := range strings.Split(trimmed, ",") {
			fid := strings.TrimSpace(part)
			if fCfg, ok := foldersMap[fid]; ok {
				hints = append(hints, backup.InviteFolderHint{ID: fCfg.ID, Label: fCfg.Label})
			} else if fid != "" {
				hints = append(hints, backup.InviteFolderHint{ID: fid})
			}
		}
	}

	tok, _, err := backup.EncodeInviteTokenWithFolders(devID, name, addrs, hints)
	if err != nil {
		return backup.DeployKitBundle{}, err
	}

	return backup.GenerateDeployScript(backup.DeployKitOptions{
		InviteToken:       tok,
		ServiceHomeMode:   c.ServiceHomeMode,
		InstallDir:        c.InstallDir,
		EnableTray:        !c.NoTray,
		InstallService:    !c.NoService,
		ConfigureFirewall: !c.NoFirewall,
	})
}
