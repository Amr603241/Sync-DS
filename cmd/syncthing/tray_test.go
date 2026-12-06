// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import "testing"

func TestTrayCmdBuildOptions(t *testing.T) {
	t.Parallel()
	cmd := trayCmd{
		GUIAddress: "http://127.0.0.1:8384",
		APIKey:     "abc123",
		Lang:       "ar",
	}
	opts := cmd.buildOptions()
	if opts.GUIAddress != "http://127.0.0.1:8384" || opts.APIKey != "abc123" || opts.Lang != "ar" {
		t.Fatalf("unexpected tray options: %+v", opts)
	}
}
