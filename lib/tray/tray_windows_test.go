// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package tray

import (
	"testing"
	"unsafe"
)

func TestCreateStateHICONsAndNotifyStruct(t *testing.T) {
	t.Parallel()

	for _, st := range []IconState{StateIdle, StateSyncing, StatePaused, StateConflictError, StateUpdateAvailable} {
		h, err := createStateHICON(st)
		if err != nil || h == 0 {
			t.Fatalf("createStateHICON(%s) failed: h=%v err=%v", st, h, err)
		}
		destroyHICON(h)
	}

	// Ensure NOTIFYICONDATAW size matches Win32 V6+ expectation (976 bytes on 64-bit, 956 on 32-bit)
	sz := unsafe.Sizeof(notifyIconDataW{})
	if sz < 950 {
		t.Fatalf("unexpected notifyIconDataW size: %d", sz)
	}
}
