// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package main

import (
	"context"

	"github.com/syncthing/syncthing/lib/osutil"
)

func runWindowsService(_ *serveCmd) error {
	return osutil.ErrServiceUnsupported
}

func restartWindowsServiceAfterStop(_ context.Context, _ string) error {
	return osutil.ErrServiceUnsupported
}

func syncPlatformInstallVersion(_ string) {}
