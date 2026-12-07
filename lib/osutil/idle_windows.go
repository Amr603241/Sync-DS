// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32DLL             = windows.NewLazySystemDLL("user32.dll")
	kernel32IdleDLL       = windows.NewLazySystemDLL("kernel32.dll")
	procGetLastInputInfo  = user32DLL.NewProc("GetLastInputInfo")
	procGetTickCount      = kernel32IdleDLL.NewProc("GetTickCount")
)

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

func systemIdleDuration() (time.Duration, error) {
	var lii lastInputInfo
	lii.cbSize = uint32(unsafe.Sizeof(lii))
	r1, _, err := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if r1 == 0 {
		if err != nil {
			return 0, err
		}
		return 0, ErrIdleUnsupported
	}
	tick, _, _ := procGetTickCount.Call()
	// uint32 subtraction handles 49.7-day GetTickCount wrap-around cleanly.
	idleMs := uint32(tick) - lii.dwTime
	return time.Duration(idleMs) * time.Millisecond, nil
}
