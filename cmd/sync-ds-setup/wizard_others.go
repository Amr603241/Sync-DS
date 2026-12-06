// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package main

import (
	"fmt"

	"github.com/syncthing/syncthing/lib/installer"
)

func runInteractiveOrElevated(cfg setupConfig) error {
	_ = cfg
	return installer.ErrUnsupportedPlatform
}

func showErrorDialog(title, msg string) {
	fmt.Printf("%s: %s\n", title, msg)
}
