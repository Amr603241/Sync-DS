// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"testing"

	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/semaphore"
)

func TestComputePullerTuningMatrix(t *testing.T) {
	cases := []struct {
		name           string
		storage        osutil.StorageClass
		link           string
		rttMs          float64
		ramMiB         uint64
		wantMinPending int
		wantMaxPending int
		wantMinCopiers int
		wantMode       string
	}{
		{
			name:           "nvme_lan_16gb",
			storage:        osutil.StorageNVMe,
			link:           "lan",
			rttMs:          1.2,
			ramMiB:         16384,
			wantMinPending: 32768,
			wantMaxPending: 65536,
			wantMinCopiers: 4,
			wantMode:       "nvme-high-throughput",
		},
		{
			name:           "nvme_wan_high_bdp",
			storage:        osutil.StorageNVMe,
			link:           "wan",
			rttMs:          85.0,
			ramMiB:         16384,
			wantMinPending: 49152,
			wantMaxPending: 65536,
			wantMinCopiers: 4,
			wantMode:       "bdp-wan-pipelined",
		},
		{
			name:           "ssd_lan",
			storage:        osutil.StorageSSD,
			link:           "lan",
			rttMs:          2.0,
			ramMiB:         8192,
			wantMinPending: 16384,
			wantMaxPending: 32768,
			wantMinCopiers: 2,
			wantMode:       "ssd-balanced",
		},
		{
			name:           "hdd_lan_seek_friendly",
			storage:        osutil.StorageHDD,
			link:           "lan",
			rttMs:          1.5,
			ramMiB:         16384,
			wantMinPending: 4096,
			wantMaxPending: 8192,
			wantMinCopiers: 1,
			wantMode:       "hdd-sequential",
		},
		{
			name:           "relay_throttled",
			storage:        osutil.StorageNVMe,
			link:           "relay",
			rttMs:          120.0,
			ramMiB:         16384,
			wantMinPending: 2048,
			wantMaxPending: 4096,
			wantMinCopiers: 1,
			wantMode:       "relay-conservative",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputePullerTuning(tc.storage, tc.link, tc.rttMs, tc.ramMiB)
			if got.PendingKiB < tc.wantMinPending || got.PendingKiB > tc.wantMaxPending {
				t.Fatalf("PendingKiB = %d, want [%d..%d]", got.PendingKiB, tc.wantMinPending, tc.wantMaxPending)
			}
			if got.Copiers < tc.wantMinCopiers {
				t.Fatalf("Copiers = %d, want >= %d", got.Copiers, tc.wantMinCopiers)
			}
			if got.MaxWrites < 2 {
				t.Fatalf("MaxWrites = %d, want >= 2", got.MaxWrites)
			}
			if got.RecommendedMode != tc.wantMode {
				t.Fatalf("RecommendedMode = %q, want %q", got.RecommendedMode, tc.wantMode)
			}
		})
	}
}

func TestComputePullerTuningLowRAMSafetyCap(t *testing.T) {
	// Even on NVMe + high-BDP WAN, a 1 GiB RAM host must not allocate a 64 MiB pending buffer.
	lowRAM := ComputePullerTuning(osutil.StorageNVMe, "wan", 100, 1024)
	if lowRAM.PendingKiB > 8192 {
		t.Fatalf("low-RAM host PendingKiB = %d, expected safety clamp <= 8192 KiB", lowRAM.PendingKiB)
	}
}

func TestApplyPullerTuningResizesSemaphores(t *testing.T) {
	reqSem := semaphore.New(32768 * 1024)
	writeSem := semaphore.New(8)

	hdd := ComputePullerTuning(osutil.StorageHDD, "lan", 2.0, 16384)
	applyPullerTuningToLimiters(hdd, reqSem, writeSem)
	if got := reqSem.Available(); got != hdd.PendingKiB*1024 {
		t.Fatalf("requestLimiter available = %d, want %d", got, hdd.PendingKiB*1024)
	}
	if got := writeSem.Available(); got != hdd.MaxWrites {
		t.Fatalf("writeLimiter available = %d, want %d", got, hdd.MaxWrites)
	}
}
