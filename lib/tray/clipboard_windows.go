// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package tray

import (
	"fmt"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32Clip          = windows.NewLazySystemDLL("user32.dll")
	kernel32Clip        = windows.NewLazySystemDLL("kernel32.dll")
	procOpenClipboard   = user32Clip.NewProc("OpenClipboard")
	procCloseClipboard  = user32Clip.NewProc("CloseClipboard")
	procEmptyClipboard  = user32Clip.NewProc("EmptyClipboard")
	procSetClipboard    = user32Clip.NewProc("SetClipboardData")
	procGlobalAlloc     = kernel32Clip.NewProc("GlobalAlloc")
	procGlobalFree      = kernel32Clip.NewProc("GlobalFree")
	procGlobalLock      = kernel32Clip.NewProc("GlobalLock")
	procGlobalUnlock    = kernel32Clip.NewProc("GlobalUnlock")
	procRtlMoveMemory   = kernel32Clip.NewProc("RtlMoveMemory")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// CopyTextToClipboard writes UTF-16 text directly to the Windows clipboard using Win32 APIs.
func CopyTextToClipboard(text string) error {
	r, _, err := procOpenClipboard.Call(0)
	if r == 0 {
		return fmt.Errorf("open clipboard: %w", err)
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("empty clipboard: %w", err)
	}

	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0)
	byteLen := uintptr(len(u16) * 2)

	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("allocate clipboard memory: %w", err)
	}

	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("lock clipboard memory: %w", err)
	}
	_, _, _ = procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&u16[0])), byteLen)
	_, _, _ = procGlobalUnlock.Call(hMem)

	res, _, err := procSetClipboard.Call(cfUnicodeText, hMem)
	if res == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("set clipboard data: %w", err)
	}
	return nil
}
