// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	defaultRunRegistryPath     = `Software\Microsoft\Windows\CurrentVersion\Run`
	defaultAutoStartScope      = "hkcu_run"
	defaultMachineTrayScope    = "hklm_run"
)

type registryAutoStartManager struct {
	keyPath        string
	valueName      string
	exePath        string
	userRoot       registry.Key
	machineRoot    registry.Key
	machineKeyPath string
}

// DefaultAutoStartManager returns an AutoStartManager backed by the Windows
// Registry Run key (HKCU for user daemon/tray, HKLM fallback for machine tray).
func DefaultAutoStartManager(appName string) AutoStartManager {
	return DefaultAutoStartManagerForExecutable(appName, "")
}

// DefaultAutoStartManagerForExecutable returns an AutoStartManager that writes
// Run entries targeting exePath (or os.Executable when empty).
func DefaultAutoStartManagerForExecutable(appName, exePath string) AutoStartManager {
	if appName == "" {
		appName = "SyncDS"
	}
	return &registryAutoStartManager{
		keyPath:        defaultRunRegistryPath,
		valueName:      appName,
		exePath:        exePath,
		userRoot:       registry.CURRENT_USER,
		machineRoot:    registry.LOCAL_MACHINE,
		machineKeyPath: defaultRunRegistryPath,
	}
}

func (m *registryAutoStartManager) effectiveUserRoot() registry.Key {
	if m.userRoot == 0 {
		return registry.CURRENT_USER
	}
	return m.userRoot
}

func (m *registryAutoStartManager) effectiveMachineRoot() registry.Key {
	if m.machineRoot == 0 {
		return registry.LOCAL_MACHINE
	}
	return m.machineRoot
}

func (m *registryAutoStartManager) effectiveMachineKeyPath() string {
	if m.machineKeyPath != "" {
		return m.machineKeyPath
	}
	return m.keyPath
}

func (m *registryAutoStartManager) Status(ctx context.Context) (AutoStartStatus, error) {
	if err := ctx.Err(); err != nil {
		return AutoStartStatus{}, fmt.Errorf("autostart status cancelled: %w", err)
	}

	status := AutoStartStatus{
		Supported: true,
		Scope:     defaultAutoStartScope,
	}

	key, err := registry.OpenKey(m.effectiveUserRoot(), m.keyPath, registry.QUERY_VALUE)
	if err == nil {
		defer key.Close()

		val, _, valErr := key.GetStringValue(m.valueName)
		if valErr == nil {
			status.Enabled = val != ""
			status.Command = val
		} else if !errors.Is(valErr, registry.ErrNotExist) {
			return status, fmt.Errorf("read registry Run value %q: %w", m.valueName, valErr)
		}

		if trayVal, _, trayErr := key.GetStringValue(m.trayValueName()); trayErr == nil {
			if trayVal != "" {
				status.TrayEnabled = true
				status.TrayCommand = trayVal
				status.TrayScope = defaultAutoStartScope
			}
		} else if !errors.Is(trayErr, registry.ErrNotExist) {
			return status, fmt.Errorf("read registry Run tray value %q: %w", m.trayValueName(), trayErr)
		}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return status, fmt.Errorf("open registry Run key: %w", err)
	}

	// Session 0 services run under NT AUTHORITY\SYSTEM where HKCU maps to HKU\.DEFAULT.
	// Check HKLM\...\Run so service and installer status accurately reflect machine-wide tray registration.
	if !status.TrayEnabled {
		mKey, mErr := registry.OpenKey(m.effectiveMachineRoot(), m.effectiveMachineKeyPath(), registry.QUERY_VALUE)
		if mErr == nil {
			defer mKey.Close()
			if trayVal, _, trayErr := mKey.GetStringValue(m.trayValueName()); trayErr == nil && trayVal != "" {
				status.TrayEnabled = true
				status.TrayCommand = trayVal
				status.TrayScope = defaultMachineTrayScope
			} else if trayErr != nil && !errors.Is(trayErr, registry.ErrNotExist) {
				return status, fmt.Errorf("read machine registry Run tray value %q: %w", m.trayValueName(), trayErr)
			}
		} else if !errors.Is(mErr, registry.ErrNotExist) && !errors.Is(mErr, os.ErrPermission) && !errors.Is(mErr, windows.ERROR_ACCESS_DENIED) {
			return status, fmt.Errorf("open machine registry Run key: %w", mErr)
		}
	}
	return status, nil
}

func (m *registryAutoStartManager) trayValueName() string {
	return m.valueName + "Tray"
}

func (m *registryAutoStartManager) SetEnabled(ctx context.Context, enabled bool, launchArgs []string) error {
	return m.setRegistryCommand(ctx, m.effectiveUserRoot(), m.keyPath, m.valueName, enabled, launchArgs, BuildLaunchCommand, m.valueName == "SyncDS")
}

func (m *registryAutoStartManager) SetTrayEnabled(ctx context.Context, enabled bool, launchArgs []string) error {
	return m.setRegistryCommand(ctx, m.effectiveUserRoot(), m.keyPath, m.trayValueName(), enabled, launchArgs, BuildTrayCommand, false)
}

func (m *registryAutoStartManager) SetMachineTrayEnabled(ctx context.Context, enabled bool, launchArgs []string) error {
	return m.setRegistryCommand(ctx, m.effectiveMachineRoot(), m.effectiveMachineKeyPath(), m.trayValueName(), enabled, launchArgs, BuildTrayCommand, false)
}

func (m *registryAutoStartManager) setRegistryCommand(ctx context.Context, root registry.Key, keyPath, valueName string, enabled bool, launchArgs []string, buildFn func(string, []string) string, migrateLegacySyncthing bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("autostart update cancelled: %w", err)
	}

	if !enabled {
		key, err := registry.OpenKey(root, keyPath, registry.SET_VALUE)
		if err != nil {
			if errors.Is(err, registry.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("open registry Run key for removal: %w", err)
		}
		defer key.Close()

		if err := key.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("delete registry Run value %q: %w", valueName, err)
		}
		return nil
	}

	exePath := m.exePath
	if exePath == "" {
		resolved, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable path: %w", err)
		}
		exePath = resolved
	}
	cmdLine := buildFn(exePath, launchArgs)

	key, _, err := registry.CreateKey(root, keyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open or create registry Run key: %w", err)
	}
	defer key.Close()

	if err := key.SetStringValue(valueName, cmdLine); err != nil {
		return fmt.Errorf("write registry Run value %q: %w", valueName, err)
	}
	// Clean up legacy upstream autostart entry if migrating to SyncDS so the app doesn't launch twice.
	if migrateLegacySyncthing {
		_ = key.DeleteValue("Syncthing")
	}
	return nil
}
