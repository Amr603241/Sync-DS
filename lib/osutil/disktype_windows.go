// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ioctlStorageQueryProperty       = 0x002D1400
	storageDeviceProperty           = 0
	storageDeviceSeekPenaltyProp    = 7
	propertyStandardQuery           = 0
	winStorageBusTypeOffset         = 28
	winStorageSeekPenaltyByteOffset = 8
)

type winStoragePropertyQuery struct {
	PropertyID           uint32
	QueryType            uint32
	AdditionalParameters [1]byte
	_                    [3]byte
}

func detectPlatformStorageClass(path string) StorageClass {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	volName := filepath.VolumeName(abs)
	if strings.HasPrefix(volName, `\\`) {
		return StorageNetwork
	}
	if len(volName) < 2 || volName[1] != ':' {
		return StorageUnknown
	}

	rootPtr, err := windows.UTF16PtrFromString(volName + `\`)
	if err != nil {
		return StorageUnknown
	}
	driveType := windows.GetDriveType(rootPtr)
	if driveType == winDriveRemote {
		return StorageNetwork
	}

	volHandlePath := `\\.\` + volName
	handlePtr, err := windows.UTF16PtrFromString(volHandlePath)
	if err != nil {
		return StorageUnknown
	}
	// Access=0 allows querying storage device properties without elevation.
	h, err := windows.CreateFile(handlePtr, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return StorageUnknown
	}
	defer windows.CloseHandle(h)

	busType := queryStorageBusType(h)
	hasSeek, incursSeek := querySeekPenalty(h)
	return classifyStorageDescriptor(driveType, busType, hasSeek, incursSeek)
}

func queryStorageBusType(h windows.Handle) uint32 {
	q := winStoragePropertyQuery{
		PropertyID: storageDeviceProperty,
		QueryType:  propertyStandardQuery,
	}
	var out [512]byte
	var returned uint32
	err := windows.DeviceIoControl(
		h,
		ioctlStorageQueryProperty,
		(*byte)(unsafe.Pointer(&q)),
		uint32(unsafe.Sizeof(q)),
		&out[0],
		uint32(len(out)),
		&returned,
		nil,
	)
	if err != nil || returned < winStorageBusTypeOffset+4 {
		return 0
	}
	// STORAGE_DEVICE_DESCRIPTOR.BusType is a 32-bit enum at byte offset 28.
	return *(*uint32)(unsafe.Pointer(&out[winStorageBusTypeOffset]))
}

func querySeekPenalty(h windows.Handle) (ok bool, incurs bool) {
	q := winStoragePropertyQuery{
		PropertyID: storageDeviceSeekPenaltyProp,
		QueryType:  propertyStandardQuery,
	}
	var out [16]byte
	var returned uint32
	err := windows.DeviceIoControl(
		h,
		ioctlStorageQueryProperty,
		(*byte)(unsafe.Pointer(&q)),
		uint32(unsafe.Sizeof(q)),
		&out[0],
		uint32(len(out)),
		&returned,
		nil,
	)
	if err != nil || returned < winStorageSeekPenaltyByteOffset+1 {
		return false, false
	}
	return true, out[winStorageSeekPenaltyByteOffset] != 0
}
