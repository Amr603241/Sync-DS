// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package installer

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/syncthing/syncthing/lib/osutil"
)

const uninstallRegistryKeyPath = `Software\Microsoft\Windows\CurrentVersion\Uninstall\SyncDS`

func logStep(opts InstallOptions, msg string) {
	if opts.LogFn != nil {
		opts.LogFn(msg)
	}
}

func runInstall(ctx context.Context, rawOpts InstallOptions) error {
	if !osutil.IsElevated() {
		return osutil.ErrElevationRequired
	}
	opts := NormalizeInstallOptions(rawOpts)
	if err := ValidateInstallDir(opts.InstallDir); err != nil {
		return err
	}
	targetExe := filepath.Join(opts.InstallDir, "sync-ds.exe")
	uninstallExe := filepath.Join(opts.InstallDir, "sync-ds-uninstall.exe")

	overrideHome := osutil.ServiceHomeShared
	if opts.DataMode == DataModePortable {
		overrideHome = osutil.ServiceHomePortable
	}
	dirArgs := osutil.ResolveServiceDirArgs(osutil.ServiceDirOptions{
		OverrideHome: overrideHome,
		ExePath:      targetExe,
		ProgramData:  os.Getenv("ProgramData"),
	})
	dataDir := osutil.ExtractServiceHomeDir(dirArgs)

	logStep(opts, "Stopping existing Sync DS instances...")
	svcMgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	_ = svcMgr.Stop(ctx)
	if dataDir != "" {
		_ = osutil.ReleaseConflictingSyncInstances(ctx, dataDir)
	}
	stopRunningBinaryLocks(ctx, opts.InstallDir)

	if opts.DataMode == DataModePortable {
		_ = os.MkdirAll(opts.InstallDir, 0o755)
		_ = os.WriteFile(filepath.Join(opts.InstallDir, ".syncds-portable"), []byte("1\n"), 0o644)
	} else {
		_ = os.Remove(filepath.Join(opts.InstallDir, ".syncds-portable"))
	}

	if dataDir != "" {
		if backupPath, bErr := BackupExistingConfig(dataDir); bErr != nil {
			return bErr
		} else if backupPath != "" {
			logStep(opts, "Backed up existing configuration to "+filepath.Base(backupPath))
		}
	}

	logStep(opts, "Extracting Sync DS binary...")
	if _, err := ExtractPayloadBinary(opts.PayloadZip, opts.ExternalPayloadPath, targetExe); err != nil {
		return err
	}
	if err := copySelfAsUninstaller(uninstallExe); err != nil {
		return err
	}

	if dataDir != "" {
		logStep(opts, "Configuring service folder permissions...")
		if err := osutil.EnsureServiceDirectoryPermissions(dataDir); err != nil {
			return err
		}
	}
	logStep(opts, "Configuring Windows Firewall rules...")
	_ = osutil.EnsureSyncDSFirewallRules(targetExe)

	logStep(opts, "Installing Sync DS Windows Service...")
	if err := svcMgr.Install(ctx, targetExe, dirArgs); err != nil {
		if repErr := svcMgr.Repair(ctx, targetExe, dirArgs); repErr != nil {
			return err
		}
	}

	// Register machine-wide Tray autostart in HKLM so all Windows users & Session 0 see it.
	autoMgr := osutil.DefaultAutoStartManagerForExecutable("SyncDS", targetExe)
	_ = autoMgr.SetEnabled(ctx, false, nil)
	_ = autoMgr.SetMachineTrayEnabled(ctx, true, dirArgs)
	_ = autoMgr.SetTrayEnabled(ctx, true, dirArgs)

	var exeSize int64
	if fi, err := os.Stat(targetExe); err == nil {
		exeSize = fi.Size()
	}
	if err := writeUninstallRegistry(BuildUninstallRegistryValues(opts, uninstallExe, exeSize)); err != nil {
		return err
	}

	scOpts := ShortcutOptions{
		ExePath:               targetExe,
		UninstallExePath:      uninstallExe,
		DirArgs:               dirArgs,
		StartMenuProgramsDir:  defaultStartMenuProgramsDir(),
		DesktopDir:            defaultPublicDesktopDir(),
		CreateDesktopShortcut: opts.CreateDesktopShortcut,
		CreateStartMenu:       opts.CreateStartMenuShortcuts,
	}
	_ = createShortcuts(ctx, BuildShortcutSpecs(scOpts))

	if opts.StartService {
		logStep(opts, "Starting Sync DS Windows Service...")
		if err := svcMgr.Start(ctx); err != nil {
			return err
		}
	}

	if opts.LaunchTray {
		trayArgs := append(append([]string(nil), dirArgs...), "tray", "--tray-worker")
		_ = osutil.LaunchDetachedCommand(targetExe, trayArgs)
	}

	logStep(opts, "Sync DS installation complete.")
	return nil
}

func runUninstall(ctx context.Context, rawOpts InstallOptions) error {
	if !osutil.IsElevated() {
		return osutil.ErrElevationRequired
	}
	opts := NormalizeInstallOptions(rawOpts)

	logStep(opts, "Stopping and removing Sync DS Windows Service...")
	svcMgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	_ = svcMgr.Stop(ctx)
	_ = svcMgr.Uninstall(ctx)

	stopRunningBinaryLocks(ctx, opts.InstallDir)

	autoMgr := osutil.DefaultAutoStartManager("SyncDS")
	_ = autoMgr.SetEnabled(ctx, false, nil)
	_ = autoMgr.SetTrayEnabled(ctx, false, nil)
	_ = autoMgr.SetMachineTrayEnabled(ctx, false, nil)

	removeShortcuts()
	deleteUninstallRegistry()

	_ = os.Remove(filepath.Join(opts.InstallDir, "sync-ds.exe"))
	_ = os.Remove(filepath.Join(opts.InstallDir, ".syncds-portable"))
	scheduleSelfDeleteIfRunningFromInstallDir(opts.InstallDir)

	logStep(opts, "Sync DS uninstalled (user sync data preserved).")
	return nil
}

func stopRunningBinaryLocks(ctx context.Context, installDir string) {
	if strings.TrimSpace(installDir) == "" {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Terminate any running sync-ds.exe inside installDir without killing the setup process itself.
	script := fmt.Sprintf(`$dir = '%s'.ToLowerInvariant()
Get-CimInstance Win32_Process -Filter "Name = 'sync-ds.exe' OR Name = 'syncthing.exe'" -ErrorAction SilentlyContinue | ForEach-Object {
    if ($_.ExecutablePath -and $_.ExecutablePath.ToLowerInvariant().StartsWith($dir)) {
        Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue
    }
}`, escapePS(filepath.Clean(installDir)))
	cmd := exec.CommandContext(runCtx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	_ = cmd.Run()
	time.Sleep(350 * time.Millisecond)
}

func copySelfAsUninstaller(dst string) error {
	self, err := os.Executable()
	if err != nil || self == "" {
		return fmt.Errorf("resolve setup executable path: %w", err)
	}
	if strings.EqualFold(filepath.Clean(self), filepath.Clean(dst)) {
		return nil
	}
	in, err := os.Open(self)
	if err != nil {
		return fmt.Errorf("open setup executable for uninstaller copy: %w", err)
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("create uninstaller binary %q: %w", tmp, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("copy uninstaller binary: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close uninstaller binary: %w", err)
	}
	return os.Rename(tmp, dst)
}

func writeUninstallRegistry(vals UninstallRegistryValues) error {
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, uninstallRegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create Add/Remove Programs uninstall registry key: %w", err)
	}
	defer key.Close()

	for name, val := range map[string]string{
		"DisplayName":          vals.DisplayName,
		"DisplayVersion":       vals.DisplayVersion,
		"Publisher":            vals.Publisher,
		"InstallLocation":      vals.InstallLocation,
		"DisplayIcon":          vals.DisplayIcon,
		"UninstallString":      vals.UninstallString,
		"QuietUninstallString": vals.QuietUninstallString,
	} {
		if err := key.SetStringValue(name, val); err != nil {
			return fmt.Errorf("write uninstall registry value %s: %w", name, err)
		}
	}
	_ = key.SetDWordValue("EstimatedSize", vals.EstimatedSizeKB)
	_ = key.SetDWordValue("NoModify", vals.NoModify)
	_ = key.SetDWordValue("NoRepair", vals.NoRepair)
	return nil
}

func deleteUninstallRegistry() {
	if err := registry.DeleteKey(registry.LOCAL_MACHINE, uninstallRegistryKeyPath); err != nil && !errors.Is(err, registry.ErrNotExist) {
		_ = err
	}
}

// SyncDisplayVersionIfInstalled updates the Windows Add/Remove Programs
// DisplayVersion after an in-app upgrade when the installer key exists.
func SyncDisplayVersionIfInstalled(version string) {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		return
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, uninstallRegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	_ = key.SetStringValue("DisplayVersion", v)
}

func encodeSelfDeletePS(script string) string {
	u16 := utf16.Encode([]rune(script))
	buf := make([]byte, len(u16)*2)
	for i, r := range u16 {
		binary.LittleEndian.PutUint16(buf[i*2:], r)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func scheduleSelfDeleteIfRunningFromInstallDir(installDir string) {
	if err := ValidateInstallDir(installDir); err != nil {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	uninst := filepath.Join(installDir, "sync-ds-uninstall.exe")
	if !strings.EqualFold(filepath.Clean(self), filepath.Clean(uninst)) {
		_ = os.Remove(uninst)
		_ = os.Remove(installDir)
		return
	}
	payloadBytes, err := json.Marshal(struct {
		Uninst     string `json:"uninst"`
		InstallDir string `json:"installDir"`
	}{
		Uninst:     uninst,
		InstallDir: installDir,
	})
	if err != nil {
		return
	}
	psScript := fmt.Sprintf(`$ErrorActionPreference = 'SilentlyContinue'
Start-Sleep -Seconds 2
$cfg = ([System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s')) | ConvertFrom-Json)
if (Test-Path -LiteralPath $cfg.uninst) { Remove-Item -LiteralPath $cfg.uninst -Force }
if (Test-Path -LiteralPath $cfg.installDir) { Remove-Item -LiteralPath $cfg.installDir }
`, base64.StdEncoding.EncodeToString(payloadBytes))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encodeSelfDeletePS(psScript))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.DETACHED_PROCESS}
	_ = cmd.Start()
}
