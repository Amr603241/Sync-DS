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
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/svcutil"
)

type serviceCmd struct {
	Install          serviceInstallCmd          `cmd:"" help:"Install Sync DS as a Windows background service"`
	Repair           serviceRepairCmd           `cmd:"" help:"Repair Sync DS Windows background service configuration and directory ACLs"`
	Uninstall        serviceUninstallCmd        `cmd:"" help:"Uninstall the Sync DS Windows background service"`
	Start            serviceStartCmd            `cmd:"" help:"Start the Sync DS Windows background service"`
	Stop             serviceStopCmd             `cmd:"" help:"Stop the Sync DS Windows background service"`
	Status           serviceStatusCmd           `cmd:"" help:"Show Sync DS Windows background service status"`
	RestartAfterExit serviceRestartAfterExitCmd `cmd:"restart-after-exit" hidden:"1" help:"Wait for Windows service stop and start it again"`
}

type serviceInstallCmd struct {
	Start       bool   `help:"Start the service immediately after installation"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Persist explicit configuration and data directory (or 'portable' / 'shared')"`
}

type serviceRepairCmd struct {
	Start       bool   `help:"Start the service immediately after repair"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Override configuration and data directory (or 'portable' / 'shared')"`
}

type serviceUninstallCmd struct{}
type serviceStartCmd struct{}
type serviceStopCmd struct{}
type serviceStatusCmd struct{}
type serviceRestartAfterExitCmd struct{}

func resolveServiceDirArgs(overrideHome, exePath, confDir, dataDir string) []string {
	return osutil.ResolveServiceDirArgs(osutil.ServiceDirOptions{
		OverrideHome: overrideHome,
		ExePath:      exePath,
		ConfDir:      confDir,
		DataDir:      dataDir,
	})
}

func runServiceInstallOrRepair(repair bool, start bool, overrideHome string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	dirArgs := resolveServiceDirArgs(
		overrideHome,
		exePath,
		locations.GetBaseDir(locations.ConfigBaseDir),
		locations.GetBaseDir(locations.DataBaseDir),
	)
	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	if repair {
		if err := mgr.Repair(ctx, exePath, dirArgs); err != nil {
			return err
		}
		fmt.Printf("Sync DS Windows service repaired (%s).\n", strings.Join(dirArgs, " "))
	} else {
		if err := mgr.Install(ctx, exePath, dirArgs); err != nil {
			return err
		}
		fmt.Printf("Sync DS Windows service installed (%s).\n", strings.Join(dirArgs, " "))
	}
	if start {
		if err := mgr.Start(ctx); err != nil {
			return err
		}
		fmt.Println("Sync DS Windows service started.")
	}
	return nil
}

func (c *serviceInstallCmd) Run() error {
	return runServiceInstallOrRepair(false, c.Start, c.ServiceHome)
}

func (c *serviceRepairCmd) Run() error {
	return runServiceInstallOrRepair(true, c.Start, c.ServiceHome)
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
