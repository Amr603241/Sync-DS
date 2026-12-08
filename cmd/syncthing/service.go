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
	"strconv"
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
	HandoffStart     serviceHandoffStartCmd     `cmd:"handoff-start" hidden:"1" help:"Wait for user instance exit and start Windows service"`
	RestartAfterExit serviceRestartAfterExitCmd `cmd:"restart-after-exit" hidden:"1" help:"Wait for Windows service stop and start it again"`
}

type serviceInstallCmd struct {
	Start       bool   `help:"Start the service immediately after installation"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Persist explicit configuration and data directory (or 'portable' / 'shared')"`
	HandoffPID  int    `name:"handoff-pid" hidden:"1" help:"PID of interactive Sync DS process handing off the lock"`
}

type serviceRepairCmd struct {
	Start       bool   `help:"Start the service immediately after repair"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Override configuration and data directory (or 'portable' / 'shared')"`
	HandoffPID  int    `name:"handoff-pid" hidden:"1" help:"PID of interactive Sync DS process handing off the lock"`
}

type serviceUninstallCmd struct{}
type serviceStartCmd struct {
	HandoffPID  int    `name:"handoff-pid" hidden:"1" help:"PID of interactive Sync DS process handing off the lock"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Configuration directory holding syncthing.lock"`
}
type serviceHandoffStartCmd struct {
	WaitPID     int    `name:"wait-pid" help:"PID of interactive Sync DS process to wait for"`
	ServiceHome string `name:"service-home" placeholder:"PATH" help:"Configuration directory holding syncthing.lock"`
}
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

func runServiceInstallOrRepair(repair bool, start bool, handoffPID int, overrideHome string) error {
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
	homeDir := osutil.ExtractServiceHomeDir(dirArgs)
	if homeDir == "" {
		homeDir = locations.GetBaseDir(locations.DataBaseDir)
	}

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
	autoMgr := osutil.DefaultAutoStartManager("SyncDS")
	_ = autoMgr.SetMachineTrayEnabled(ctx, true, dirArgs)
	if handoffPID > 0 {
		return launchDetachedHandoffStart(exePath, dirArgs, handoffPID, homeDir)
	}
	if start {
		if err := osutil.ReleaseConflictingSyncInstances(ctx, homeDir); err != nil {
			return err
		}
		if err := mgr.Start(ctx); err != nil {
			return err
		}
		fmt.Println("Sync DS Windows service started.")
		launchDetachedTrayIfInteractive(ctx, exePath, dirArgs)
	}
	return nil
}

func launchDetachedTrayIfInteractive(ctx context.Context, exePath string, dirArgs []string) {
	if isSvc, err := osutil.IsRunningAsWindowsService(); err == nil && isSvc {
		return
	}
	if exePath == "" {
		return
	}
	// Prevent duplicate user-session daemon autostart and enable windowless System Tray icon instead.
	autoMgr := osutil.DefaultAutoStartManager("SyncDS")
	_ = autoMgr.SetEnabled(ctx, false, nil)
	_ = autoMgr.SetTrayEnabled(ctx, true, dirArgs)
	_ = autoMgr.SetMachineTrayEnabled(ctx, true, dirArgs)
	trayArgs := append(append([]string(nil), dirArgs...), "tray", "--tray-worker")
	_ = osutil.LaunchDetachedCommand(exePath, trayArgs)
}

func launchDetachedHandoffStart(exePath string, dirArgs []string, waitPID int, homeDir string) error {
	var args []string
	args = append(args, dirArgs...)
	args = append(args, "service", "handoff-start", "--wait-pid="+strconv.Itoa(waitPID))
	if homeDir != "" {
		args = append(args, "--service-home="+homeDir)
	}
	return osutil.LaunchDetachedCommand(exePath, args)
}

func (c *serviceInstallCmd) Run() error {
	return runServiceInstallOrRepair(false, c.Start, c.HandoffPID, c.ServiceHome)
}

func (c *serviceRepairCmd) Run() error {
	return runServiceInstallOrRepair(true, c.Start, c.HandoffPID, c.ServiceHome)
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

func (c *serviceStartCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	exePath, _ := os.Executable()
	dirArgs := resolveServiceDirArgs(
		c.ServiceHome,
		exePath,
		locations.GetBaseDir(locations.ConfigBaseDir),
		locations.GetBaseDir(locations.DataBaseDir),
	)
	homeDir := osutil.ExtractServiceHomeDir(dirArgs)
	if homeDir == "" {
		homeDir = locations.GetBaseDir(locations.DataBaseDir)
	}

	if c.HandoffPID > 0 && exePath != "" {
		return launchDetachedHandoffStart(exePath, dirArgs, c.HandoffPID, homeDir)
	}

	if err := osutil.ReleaseConflictingSyncInstances(ctx, homeDir); err != nil {
		return err
	}
	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	if err := mgr.Start(ctx); err != nil {
		return err
	}
	fmt.Println("Sync DS Windows service started.")
	return nil
}

func (c *serviceHandoffStartCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	homeDir := strings.TrimSpace(c.ServiceHome)
	if homeDir == "" {
		homeDir = locations.GetBaseDir(locations.DataBaseDir)
	}
	osutil.WaitForPIDExit(ctx, c.WaitPID, 8*time.Second)
	if err := osutil.ReleaseConflictingSyncInstances(ctx, homeDir); err != nil {
		return err
	}
	mgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	return mgr.Start(ctx)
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
	matches, err := filepath.Glob(exePath + ".old.*")
	if err != nil {
		return
	}
	for _, match := range matches {
		_ = os.Remove(match)
	}
}

const upgradeHealthGraceWindow = 15 * time.Second

// rollbackFailedUpgradeBinary restores a .old binary if a newly upgraded
// process crashes within upgradeHealthGraceWindow.
func rollbackFailedUpgradeBinary(exePath string, runDuration time.Duration) bool {
	if exePath == "" || runDuration >= upgradeHealthGraceWindow {
		return false
	}
	candidate := exePath + ".old"
	if _, err := os.Stat(candidate); err != nil {
		matches, globErr := filepath.Glob(exePath + ".old.*")
		if globErr != nil || len(matches) == 0 {
			return false
		}
		candidate = matches[len(matches)-1]
	}
	failedPath := exePath + ".failed"
	_ = os.Remove(failedPath)
	if err := os.Rename(exePath, failedPath); err != nil {
		return false
	}
	if err := os.Rename(candidate, exePath); err != nil {
		_ = os.Rename(failedPath, exePath)
		return false
	}
	_ = os.Remove(failedPath)
	return true
}
