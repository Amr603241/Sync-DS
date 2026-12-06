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

	"golang.org/x/sys/windows/registry"
)

const (
	defaultRunRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	defaultAutoStartScope  = "hkcu_run"
)

type registryAutoStartManager struct {
	keyPath   string
	valueName string
}

// DefaultAutoStartManager returns an AutoStartManager backed by the current
// user's Windows Registry Run key.
func DefaultAutoStartManager(appName string) AutoStartManager {
	if appName == "" {
		appName = "SyncDS"
	}
	return &registryAutoStartManager{
		keyPath:   defaultRunRegistryPath,
		valueName: appName,
	}
}

func (m *registryAutoStartManager) Status(ctx context.Context) (AutoStartStatus, error) {
	if err := ctx.Err(); err != nil {
		return AutoStartStatus{}, fmt.Errorf("autostart status cancelled: %w", err)
	}

	status := AutoStartStatus{
		Supported: true,
		Scope:     defaultAutoStartScope,
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, m.keyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return status, nil
		}
		return status, fmt.Errorf("open registry Run key: %w", err)
	}
	defer key.Close()

	val, _, err := key.GetStringValue(m.valueName)
	if err == nil {
		status.Enabled = val != ""
		status.Command = val
	} else if !errors.Is(err, registry.ErrNotExist) {
		return status, fmt.Errorf("read registry Run value %q: %w", m.valueName, err)
	}

	if trayVal, _, trayErr := key.GetStringValue(m.trayValueName()); trayErr == nil {
		status.TrayEnabled = trayVal != ""
		status.TrayCommand = trayVal
	} else if !errors.Is(trayErr, registry.ErrNotExist) {
		return status, fmt.Errorf("read registry Run tray value %q: %w", m.trayValueName(), trayErr)
	}
	return status, nil
}

func (m *registryAutoStartManager) trayValueName() string {
	return m.valueName + "Tray"
}

func (m *registryAutoStartManager) SetEnabled(ctx context.Context, enabled bool, launchArgs []string) error {
	return m.setRegistryCommand(ctx, m.valueName, enabled, launchArgs, BuildLaunchCommand, m.valueName == "SyncDS")
}

func (m *registryAutoStartManager) SetTrayEnabled(ctx context.Context, enabled bool, launchArgs []string) error {
	return m.setRegistryCommand(ctx, m.trayValueName(), enabled, launchArgs, BuildTrayCommand, false)
}

func (m *registryAutoStartManager) setRegistryCommand(ctx context.Context, valueName string, enabled bool, launchArgs []string, buildFn func(string, []string) string, migrateLegacySyncthing bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("autostart update cancelled: %w", err)
	}

	if !enabled {
		key, err := registry.OpenKey(registry.CURRENT_USER, m.keyPath, registry.SET_VALUE)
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

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	cmdLine := buildFn(exePath, launchArgs)

	key, _, err := registry.CreateKey(registry.CURRENT_USER, m.keyPath, registry.SET_VALUE)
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
