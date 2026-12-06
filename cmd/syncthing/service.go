// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/svcutil"
)

type serviceCmd struct {
	Install   serviceInstallCmd   `cmd:"" help:"Install Sync DS as a Windows background service"`
	Uninstall serviceUninstallCmd `cmd:"" help:"Uninstall the Sync DS Windows background service"`
	Start     serviceStartCmd     `cmd:"" help:"Start the Sync DS Windows background service"`
	Stop      serviceStopCmd      `cmd:"" help:"Stop the Sync DS Windows background service"`
	Status           serviceStatusCmd           `cmd:"" help:"Show Sync DS Windows background service status"`
	RestartAfterExit serviceRestartAfterExitCmd `cmd:"restart-after-exit" hidden:"1" help:"Wait for Windows service stop and start it again"`
}

type serviceInstallCmd struct {
	Start       bool   `help:"Start the service immediately after installation"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Persist explicit configuration and data directory for the service (defaults to --home or portable config.xml)"`
}

type serviceUninstallCmd struct{}
type serviceStartCmd struct{}
type serviceStopCmd struct{}
type serviceStatusCmd struct{}
type serviceRestartAfterExitCmd struct{}

func resolveServiceDirArgs(overrideHome, exePath, confDir, dataDir string) []string {
	if trimmed := strings.TrimSpace(overrideHome); trimmed != "" {
		clean := filepath.Clean(trimmed)
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
		return []string{"--home=" + clean}
	}

	if exePath != "" {
		exeDir := filepath.Clean(filepath.Dir(exePath))
		if exeDir != "" && exeDir != "." {
			portableCfg := filepath.Join(exeDir, "config.xml")
			if info, err := os.Stat(portableCfg); err == nil && !info.IsDir() {
				return []string{"--home=" + exeDir}
			}
		}
	}

	cleanConf := filepath.Clean(confDir)
	cleanData := filepath.Clean(dataDir)
	if cleanConf == cleanData && cleanConf != "" && cleanConf != "." {
		return []string{"--home=" + cleanConf}
	}
	var args []string
	if cleanConf != "" && cleanConf != "." {
		args = append(args, "--config="+cleanConf)
	}
	if cleanData != "" && cleanData != "." {
		args = append(args, "--data="+cleanData)
	}
	return args
}

func (c *serviceInstallCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	dirArgs := resolveServiceDirArgs(
		c.ServiceHome,
		exePath,
		locations.GetBaseDir(locations.ConfigBaseDir),
		locations.GetBaseDir(locations.DataBaseDir),
	)
	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	if err := mgr.Install(ctx, exePath, dirArgs); err != nil {
		return err
	}
	fmt.Printf("Sync DS Windows service installed (%s).\n", strings.Join(dirArgs, " "))
	if c.Start {
		if err := mgr.Start(ctx); err != nil {
			return err
		}
		fmt.Println("Sync DS Windows service started.")
	}
	return nil
}

func (*serviceUninstallCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	if err := mgr.Uninstall(ctx); err != nil {
		return err
	}
	fmt.Println("Sync DS Windows service uninstalled.")
	return nil
}

func (*serviceStartCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	if err := mgr.Start(ctx); err != nil {
		return err
	}
	fmt.Println("Sync DS Windows service started.")
	return nil
}

func (*serviceStopCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	if err := mgr.Stop(ctx); err != nil {
		return err
	}
	fmt.Println("Sync DS Windows service stopped.")
	return nil
}

func (*serviceStatusCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	status, err := mgr.Status(ctx)
	if err != nil {
		return err
	}
	bs, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(bs))
	return nil
}

func (*serviceRestartAfterExitCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return restartWindowsServiceAfterStop(ctx, osutil.DefaultServiceName)
}

func shouldAutoRestartService(status svcutil.ExitStatus) bool {
	return status == svcutil.ExitUpgrade || status == svcutil.ExitRestart
}

func cleanupOldUpgradeBinary() {
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return
	}
	cleanupOldUpgradeBinaryForPath(exePath)
}

func cleanupOldUpgradeBinaryForPath(exePath string) {
	if exePath == "" {
		return
	}
	oldPath := exePath + ".old"
	if _, err := os.Stat(oldPath); err == nil {
		_ = os.Remove(oldPath)
	}
}
