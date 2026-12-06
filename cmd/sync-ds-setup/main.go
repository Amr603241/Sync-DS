// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/syncthing/syncthing/lib/installer"
)

var setupVersion = "v4.0.0-ds.1"

type setupConfig struct {
	InstallDir   string
	DataMode     installer.DataMode
	PayloadPath  string
	Lang         string
	Silent       bool
	VerySilent   bool
	Confirmed    bool
	Uninstall    bool
	StartService bool
	LaunchTray   bool
	ShowHelp     bool
}

var errShowHelp = errors.New("show help")

func parseSetupArgs(args []string) (setupConfig, error) {
	cfg := setupConfig{
		InstallDir:   installer.DefaultInstallDir(),
		DataMode:     installer.DataModeShared,
		StartService: true,
		LaunchTray:   true,
	}

	for i := 0; i < len(args); i++ {
		raw := strings.TrimSpace(args[i])
		if raw == "" {
			continue
		}
		normalized := raw
		if strings.HasPrefix(normalized, "/") {
			normalized = "--" + normalized[1:]
		} else if strings.HasPrefix(normalized, "-") && !strings.HasPrefix(normalized, "--") {
			normalized = "--" + normalized[1:]
		}

		name, val, hasVal := strings.Cut(normalized, "=")
		key := strings.ToLower(strings.TrimPrefix(name, "--"))

		readNextIfEmpty := func() (string, error) {
			if hasVal {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("missing value for %s", raw)
			}
			i++
			return args[i], nil
		}

		switch key {
		case "h", "help", "?":
			cfg.ShowHelp = true
			return cfg, errShowHelp
		case "silent":
			cfg.Silent = true
		case "verysilent":
			cfg.Silent = true
			cfg.VerySilent = true
		case "confirmed":
			cfg.Confirmed = true
		case "uninstall":
			cfg.Uninstall = true
		case "no-tray", "notray":
			cfg.LaunchTray = false
		case "no-start", "nostart":
			cfg.StartService = false
		case "dir":
			v, err := readNextIfEmpty()
			if err != nil {
				return cfg, err
			}
			cfg.InstallDir = strings.TrimSpace(v)
		case "datamode":
			v, err := readNextIfEmpty()
			if err != nil {
				return cfg, err
			}
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "shared":
				cfg.DataMode = installer.DataModeShared
			case "portable":
				cfg.DataMode = installer.DataModePortable
			default:
				return cfg, fmt.Errorf("invalid /DATAMODE value %q (expected shared or portable)", v)
			}
		case "payload":
			v, err := readNextIfEmpty()
			if err != nil {
				return cfg, err
			}
			cfg.PayloadPath = strings.TrimSpace(v)
		case "lang":
			v, err := readNextIfEmpty()
			if err != nil {
				return cfg, err
			}
			cfg.Lang = strings.TrimSpace(v)
		default:
			return cfg, fmt.Errorf("unknown setup option %q", raw)
		}
	}

	return cfg, nil
}

func buildForwardArgs(cfg setupConfig) []string {
	var args []string
	if cfg.VerySilent {
		args = append(args, "/VERYSILENT")
	} else if cfg.Silent {
		args = append(args, "/SILENT")
	}
	if cfg.Confirmed {
		args = append(args, "/CONFIRMED")
	}
	if cfg.Uninstall {
		args = append(args, "/UNINSTALL")
	}
	if cfg.InstallDir != "" {
		args = append(args, "/DIR="+cfg.InstallDir)
	}
	if cfg.DataMode != "" {
		args = append(args, "/DATAMODE="+string(cfg.DataMode))
	}
	if !cfg.StartService {
		args = append(args, "/NO-START")
	}
	if !cfg.LaunchTray {
		args = append(args, "/NO-TRAY")
	}
	if cfg.PayloadPath != "" {
		args = append(args, "/PAYLOAD="+cfg.PayloadPath)
	}
	if cfg.Lang != "" {
		args = append(args, "/LANG="+cfg.Lang)
	}
	return args
}

func printUsage() {
	fmt.Printf("Sync DS Windows Setup (%s)\n", setupVersion)
	fmt.Println("Usage: sync-ds-setup.exe [/SILENT | /VERYSILENT] [/DIR=path] [/DATAMODE=shared|portable] [/NO-START] [/NO-TRAY] [/PAYLOAD=zip] [/UNINSTALL]")
}

func main() {
	cfg, err := parseSetupArgs(os.Args[1:])
	if err != nil {
		if errors.Is(err, errShowHelp) {
			printUsage()
			return
		}
		showErrorDialog("Sync DS Setup", err.Error())
		os.Exit(2)
	}
	if err := runInteractiveOrElevated(cfg); err != nil {
		if !cfg.VerySilent {
			showErrorDialog("Sync DS Setup", err.Error())
		} else {
			fmt.Fprintf(os.Stderr, "Setup error: %v\n", err)
		}
		os.Exit(1)
	}
}
