// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"slices"
	"testing"
)

func TestTrayCmdBuildOptionsAndWorkerArgs(t *testing.T) {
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

	gotArgs := cmd.workerArgs(`C:\ProgramData\SyncDS`)
	wantArgs := []string{
		`--home=C:\ProgramData\SyncDS`,
		"tray",
		"--tray-worker",
		"--gui-address=http://127.0.0.1:8384",
		"--api-key=abc123",
		"--lang=ar",
	}
	if !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("workerArgs mismatch: got %v, want %v", gotArgs, wantArgs)
	}
}
