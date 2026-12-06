// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"context"
	"testing"
)

func TestWindowsServiceStatus(t *testing.T) {
	t.Parallel()

	mgr := DefaultServiceManager("SyncthingNonExistentTestService_12345")
	status, err := mgr.Status(context.Background())
	if err != nil {
		t.Fatalf("Status failed unexpectedly: %v", err)
	}
	if !status.Supported {
		t.Fatalf("expected Supported=true on Windows")
	}
	if status.Installed {
		t.Fatalf("expected Installed=false for non-existent service")
	}
}
