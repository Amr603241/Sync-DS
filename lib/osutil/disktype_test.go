// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import "testing"

func TestDetectStorageClassInputs(t *testing.T) {
	if got := DetectStorageClass(""); got != StorageUnknown {
		t.Fatalf("empty path = %q, want %q", got, StorageUnknown)
	}

	if got := DetectStorageClass(`\\fileserver\share\team`); got != StorageNetwork {
		t.Fatalf("UNC path = %q, want %q", got, StorageNetwork)
	}

	if got := DetectStorageClass(`//nas/media`); got != StorageNetwork {
		t.Fatalf("slash UNC path = %q, want %q", got, StorageNetwork)
	}

	tempGot := DetectStorageClass(t.TempDir())
	switch tempGot {
	case StorageNVMe, StorageSSD, StorageHDD, StorageNetwork, StorageUnknown:
	default:
		t.Fatalf("unexpected storage class for temp dir: %q", tempGot)
	}
}

func TestClassifyStorageMetrics(t *testing.T) {
	cases := []struct {
		name              string
		driveType         uint32
		busType           uint32
		hasSeekPenalty    bool
		incursSeekPenalty bool
		want              StorageClass
	}{
		{name: "remote drive", driveType: winDriveRemote, want: StorageNetwork},
		{name: "nvme bus", driveType: winDriveFixed, busType: winBusTypeNVMe, want: StorageNVMe},
		{name: "sata no seek penalty", driveType: winDriveFixed, busType: 11, hasSeekPenalty: true, incursSeekPenalty: false, want: StorageSSD},
		{name: "sata hdd with seek penalty", driveType: winDriveFixed, busType: 11, hasSeekPenalty: true, incursSeekPenalty: true, want: StorageHDD},
		{name: "unknown fixed", driveType: winDriveFixed, busType: 0, hasSeekPenalty: false, want: StorageUnknown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyStorageDescriptor(tc.driveType, tc.busType, tc.hasSeekPenalty, tc.incursSeekPenalty)
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClassifyLinuxBlockHints(t *testing.T) {
	cases := []struct {
		devName    string
		rotational string
		want       StorageClass
	}{
		{devName: "nvme0n1", rotational: "0", want: StorageNVMe},
		{devName: "nvme1n1p2", rotational: "", want: StorageNVMe},
		{devName: "sda", rotational: "0", want: StorageSSD},
		{devName: "sdb1", rotational: "1", want: StorageHDD},
		{devName: "mmcblk0", rotational: "", want: StorageUnknown},
	}

	for _, tc := range cases {
		if got := classifyLinuxBlockHints(tc.devName, tc.rotational); got != tc.want {
			t.Fatalf("dev=%q rot=%q got %q, want %q", tc.devName, tc.rotational, got, tc.want)
		}
	}
}
