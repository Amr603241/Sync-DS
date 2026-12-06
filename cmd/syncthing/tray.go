// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/tray"
)

type trayCmd struct {
	GUIAddress  string `name:"gui-address" placeholder:"URL" help:"Override Sync DS GUI address"`
	APIKey      string `name:"api-key" placeholder:"KEY" help:"Override Sync DS API key"`
	Lang        string `name:"lang" placeholder:"CODE" help:"Preferred tray language (ar or en)"`
	ShowConsole bool   `name:"console" help:"Keep console window attached instead of hiding it"`
	Worker      bool   `name:"tray-worker" hidden:"1" help:"Run tray message loop detached without a console window"`
}

func (c *trayCmd) buildOptions() tray.Options {
	return tray.Options{
		HomeDir:    locations.GetBaseDir(locations.ConfigBaseDir),
		GUIAddress: c.GUIAddress,
		APIKey:     c.APIKey,
		Lang:       c.Lang,
	}
}

func (c *trayCmd) workerArgs(homeDir string) []string {
	var args []string
	if cleanHome := strings.TrimSpace(homeDir); cleanHome != "" {
		args = append(args, "--home="+cleanHome)
	}
	args = append(args, "tray", "--tray-worker")
	if v := strings.TrimSpace(c.GUIAddress); v != "" {
		args = append(args, "--gui-address="+v)
	}
	if v := strings.TrimSpace(c.APIKey); v != "" {
		args = append(args, "--api-key="+v)
	}
	if v := strings.TrimSpace(c.Lang); v != "" {
		args = append(args, "--lang="+v)
	}
	return args
}

func (c *trayCmd) Run() error {
	// Detach immediately on Windows so launching from Explorer, Run key, or Terminal
	// leaves ONLY the small notification-area icon and zero console/terminal window.
	if !c.ShowConsole && !c.Worker && runtime.GOOS == "windows" {
		if exePath, err := os.Executable(); err == nil && exePath != "" {
			if err := osutil.LaunchDetachedCommand(exePath, c.workerArgs(locations.GetBaseDir(locations.ConfigBaseDir))); err == nil {
				return nil
			}
		}
	}
	if !c.ShowConsole {
		osutil.HideConsole()
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return tray.Run(ctx, c.buildOptions())
}
