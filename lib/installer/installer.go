// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrUnsupportedPlatform indicates the Windows installer engine cannot run on this OS.
var ErrUnsupportedPlatform = errors.New("sync-ds installer is supported on Windows only")

// DataMode selects where Sync DS stores configuration and index databases.
type DataMode string

const (
	DataModeShared       DataMode = "shared"
	DataModePortable     DataMode = "portable"
	maxPayloadBinarySize int64    = 64 << 20
)

// ValidateInstallDir checks that dir is safe to pass to Windows filesystem, registry, and shortcut commands.
func ValidateInstallDir(dir string) error {
	clean := strings.TrimSpace(dir)
	if clean == "" {
		return errors.New("installDir is required")
	}
	if strings.HasPrefix(clean, `\\`) || strings.HasPrefix(clean, `//`) {
		return errors.New("UNC install paths are not allowed")
	}
	for _, r := range clean {
		if r < 0x20 || r == 0x7f || (r >= 0x2018 && r <= 0x201F) || r == 0xFF07 || r == 0xFF02 {
			return errors.New("installDir contains invalid control or quote characters")
		}
		switch r {
		case '"', '\'', '`', '%', ';', '&', '|', '<', '>':
			return fmt.Errorf("installDir contains unsafe character %q", r)
		}
	}
	return nil
}

// InstallOptions configures a Sync DS installation, repair/upgrade, or uninstall.
type InstallOptions struct {
	InstallDir                 string
	DataMode                   DataMode
	PayloadZip                 []byte
	ExternalPayloadPath        string
	Version                    string
	StartService               bool
	LaunchTray                 bool
	CreateDesktopShortcut      bool
	CreateStartMenuShortcuts   bool
	LogFn                      func(string)
}

// ShortcutOptions controls Start Menu and Desktop shortcut definitions.
type ShortcutOptions struct {
	ExePath               string
	UninstallExePath      string
	DirArgs               []string
	StartMenuProgramsDir  string
	DesktopDir            string
	CreateDesktopShortcut bool
	CreateStartMenu       bool
}

// ShortcutSpec describes a single Windows .lnk shortcut to create.
type ShortcutSpec struct {
	LinkPath    string
	TargetPath  string
	Arguments   string
	WorkingDir  string
	Description string
	IconPath    string
}

// UninstallRegistryValues holds Add/Remove Programs metadata written under HKLM.
type UninstallRegistryValues struct {
	DisplayName          string
	DisplayVersion       string
	Publisher            string
	InstallLocation      string
	DisplayIcon          string
	UninstallString      string
	QuietUninstallString string
	EstimatedSizeKB      uint32
	NoModify             uint32
	NoRepair             uint32
}

// DefaultInstallDir returns the standard Windows installation directory.
func DefaultInstallDir() string {
	if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
		return filepath.Join(pf, "SyncDS")
	}
	return `C:\Program Files\SyncDS`
}

// NormalizeInstallOptions fills defaults for empty fields while preserving explicit zero booleans
// only when InstallDir or DataMode were already populated by the caller.
func NormalizeInstallOptions(opts InstallOptions) InstallOptions {
	if strings.TrimSpace(opts.InstallDir) == "" && opts.DataMode == "" && !opts.StartService && !opts.LaunchTray && !opts.CreateDesktopShortcut && !opts.CreateStartMenuShortcuts {
		opts.StartService = true
		opts.LaunchTray = true
		opts.CreateDesktopShortcut = true
		opts.CreateStartMenuShortcuts = true
	}
	if strings.TrimSpace(opts.InstallDir) == "" {
		opts.InstallDir = DefaultInstallDir()
	} else {
		opts.InstallDir = filepath.Clean(strings.TrimSpace(opts.InstallDir))
	}
	switch DataMode(strings.ToLower(strings.TrimSpace(string(opts.DataMode)))) {
	case DataModePortable:
		opts.DataMode = DataModePortable
	default:
		opts.DataMode = DataModeShared
	}
	if strings.TrimSpace(opts.Version) == "" {
		opts.Version = "v4.0.0-ds.1"
	}
	return opts
}

// ExtractPayloadBinary extracts sync-ds.exe (or syncthing.exe fallback) from embedded payloadZip
// or externalZipPath into targetExePath atomically.
func ExtractPayloadBinary(payloadZip []byte, externalZipPath, targetExePath string) (string, error) {
	if len(payloadZip) == 0 && strings.TrimSpace(externalZipPath) != "" {
		bs, err := os.ReadFile(strings.TrimSpace(externalZipPath))
		if err != nil {
			return "", fmt.Errorf("read external payload zip %q: %w", externalZipPath, err)
		}
		payloadZip = bs
	}
	if len(payloadZip) == 0 {
		return "", fmt.Errorf("no embedded or external Sync DS payload archive available")
	}

	zr, err := zip.NewReader(bytes.NewReader(payloadZip), int64(len(payloadZip)))
	if err != nil {
		return "", fmt.Errorf("open payload zip: %w", err)
	}

	var matched *zip.File
	for _, f := range zr.File {
		base := strings.ToLower(filepath.Base(f.Name))
		if base == "sync-ds.exe" {
			matched = f
			break
		}
		if base == "syncthing.exe" && matched == nil {
			matched = f
		}
	}
	if matched == nil {
		return "", fmt.Errorf("sync-ds.exe not found inside payload zip")
	}

	if err := os.MkdirAll(filepath.Dir(targetExePath), 0o755); err != nil {
		return "", fmt.Errorf("create install directory: %w", err)
	}

	rc, err := matched.Open()
	if err != nil {
		return "", fmt.Errorf("open %s in payload: %w", matched.Name, err)
	}
	defer rc.Close()

	tmpPath := targetExePath + ".tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", fmt.Errorf("create temporary binary %q: %w", tmpPath, err)
	}
	n, err := io.Copy(out, io.LimitReader(rc, maxPayloadBinarySize+1))
	if err != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("extract payload binary: %w", err)
	}
	if n > maxPayloadBinarySize {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("extract payload binary: exceeds maximum size %d bytes", maxPayloadBinarySize)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("close temporary binary: %w", err)
	}
	if err := os.Rename(tmpPath, targetExePath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("install binary %q: %w", targetExePath, err)
	}
	return targetExePath, nil
}

// BackupExistingConfig creates a timestamped pre-setup copy of config.xml if present in dataDir.
func BackupExistingConfig(dataDir string) (string, error) {
	if strings.TrimSpace(dataDir) == "" {
		return "", nil
	}
	src := filepath.Join(dataDir, "config.xml")
	bs, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("read existing config.xml: %w", err)
	}
	backupName := fmt.Sprintf("config.xml.pre-setup-%s.bak", time.Now().Format("20060102-150405"))
	dst := filepath.Join(dataDir, backupName)
	if err := os.WriteFile(dst, bs, 0o600); err != nil {
		return "", fmt.Errorf("write config backup %q: %w", dst, err)
	}
	return dst, nil
}

// BuildUninstallRegistryValues builds standard HKLM Add/Remove Programs entries for Sync DS.
func BuildUninstallRegistryValues(opts InstallOptions, uninstallExePath string, binaryBytes int64) UninstallRegistryValues {
	sizeKB := uint32(binaryBytes / 1024)
	if sizeKB < 1024 {
		sizeKB = 1024
	}
	targetExe := filepath.Join(opts.InstallDir, "sync-ds.exe")
	return UninstallRegistryValues{
		DisplayName:          "Sync DS",
		DisplayVersion:       opts.Version,
		Publisher:            "Sync DS Contributors",
		InstallLocation:      opts.InstallDir,
		DisplayIcon:          targetExe + ",0",
		UninstallString:      fmt.Sprintf(`"%s" /UNINSTALL`, uninstallExePath),
		QuietUninstallString: fmt.Sprintf(`"%s" /UNINSTALL /VERYSILENT`, uninstallExePath),
		EstimatedSizeKB:      sizeKB,
		NoModify:             1,
		NoRepair:             1,
	}
}

// BuildShortcutSpecs returns the Windows Start Menu and Desktop shortcut specifications.
func BuildShortcutSpecs(opts ShortcutOptions) []ShortcutSpec {
	var specs []ShortcutSpec
	workDir := filepath.Dir(opts.ExePath)
	trayArgs := strings.Join(append(append([]string(nil), opts.DirArgs...), "tray", "--tray-worker"), " ")
	if opts.CreateStartMenu && strings.TrimSpace(opts.StartMenuProgramsDir) != "" {
		folder := filepath.Join(opts.StartMenuProgramsDir, "Sync DS")
		specs = append(specs,
			ShortcutSpec{
				LinkPath:    filepath.Join(folder, "Sync DS Dashboard.lnk"),
				TargetPath:  "http://127.0.0.1:8384",
				Description: "Open Sync DS Web Dashboard",
				IconPath:    opts.ExePath + ",0",
			},
			ShortcutSpec{
				LinkPath:    filepath.Join(folder, "Sync DS Tray.lnk"),
				TargetPath:  opts.ExePath,
				Arguments:   trayArgs,
				WorkingDir:  workDir,
				Description: "Start Sync DS System Tray",
				IconPath:    opts.ExePath + ",0",
			},
		)
		if strings.TrimSpace(opts.UninstallExePath) != "" {
			specs = append(specs, ShortcutSpec{
				LinkPath:    filepath.Join(folder, "Uninstall Sync DS.lnk"),
				TargetPath:  opts.UninstallExePath,
				Arguments:   "/UNINSTALL",
				WorkingDir:  workDir,
				Description: "Uninstall Sync DS",
				IconPath:    opts.ExePath + ",0",
			})
		}
	}
	if opts.CreateDesktopShortcut && strings.TrimSpace(opts.DesktopDir) != "" {
		specs = append(specs, ShortcutSpec{
			LinkPath:    filepath.Join(opts.DesktopDir, "Sync DS.lnk"),
			TargetPath:  opts.ExePath,
			Arguments:   trayArgs,
			WorkingDir:  workDir,
			Description: "Sync DS File Synchronization",
			IconPath:    opts.ExePath + ",0",
		})
	}
	return specs
}

// Install installs or repairs/upgrades Sync DS cleanly on Windows.
func Install(ctx context.Context, opts InstallOptions) error {
	return runInstall(ctx, opts)
}

// Uninstall removes the Sync DS service, autostart entries, shortcuts, and binaries.
func Uninstall(ctx context.Context, opts InstallOptions) error {
	return runUninstall(ctx, opts)
}
