// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import "strings"

// StorageClass identifies the underlying hardware/transport class of a local path.
type StorageClass string

const (
	StorageNVMe    StorageClass = "nvme"
	StorageSSD     StorageClass = "ssd"
	StorageHDD     StorageClass = "hdd"
	StorageNetwork StorageClass = "network"
	StorageUnknown StorageClass = "unknown"
)

const (
	winDriveRemote uint32 = 4
	winDriveFixed  uint32 = 3
	winBusTypeNVMe uint32 = 17
)

// DetectStorageClass inspects the underlying storage class for path, returning
// StorageUnknown if it cannot be determined safely without blocking.
func DetectStorageClass(path string) StorageClass {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return StorageUnknown
	}
	if isUNCPath(trimmed) {
		return StorageNetwork
	}
	return detectPlatformStorageClass(trimmed)
}

func isUNCPath(path string) bool {
	return strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, `//`)
}

func classifyStorageDescriptor(driveType, busType uint32, hasSeekPenalty, incursSeekPenalty bool) StorageClass {
	if driveType == winDriveRemote {
		return StorageNetwork
	}
	if busType == winBusTypeNVMe {
		return StorageNVMe
	}
	if hasSeekPenalty {
		if incursSeekPenalty {
			return StorageHDD
		}
		return StorageSSD
	}
	return StorageUnknown
}

func classifyLinuxBlockHints(devName, rotational string) StorageClass {
	devLower := strings.ToLower(strings.TrimSpace(devName))
	if strings.HasPrefix(devLower, "nvme") {
		return StorageNVMe
	}
	switch strings.TrimSpace(rotational) {
	case "0":
		return StorageSSD
	case "1":
		return StorageHDD
	default:
		return StorageUnknown
	}
}
