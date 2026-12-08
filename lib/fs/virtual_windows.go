// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package fs

import (
	"golang.org/x/sys/windows"
)

func setVirtualOfflineAttribute(absPath string, offline bool) error {
	ptr, err := windows.UTF16PtrFromString(absPath)
	if err != nil {
		return err
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return err
	}
	if offline {
		attrs |= windows.FILE_ATTRIBUTE_OFFLINE
	} else {
		attrs &^= windows.FILE_ATTRIBUTE_OFFLINE
	}
	return windows.SetFileAttributes(ptr, attrs)
}
