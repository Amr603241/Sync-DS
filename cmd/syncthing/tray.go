// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"os/signal"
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
}

func (c *trayCmd) buildOptions() tray.Options {
	return tray.Options{
		HomeDir:    locations.GetBaseDir(locations.ConfigBaseDir),
		GUIAddress: c.GUIAddress,
		APIKey:     c.APIKey,
		Lang:       c.Lang,
	}
}

func (c *trayCmd) Run() error {
	if !c.ShowConsole {
		osutil.HideConsole()
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return tray.Run(ctx, c.buildOptions())
}
