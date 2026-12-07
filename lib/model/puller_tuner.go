// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"runtime"
	"strings"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/semaphore"
)

const defaultAssumptionRAMMiB uint64 = 8192

// PullerTuning defines dynamic block pipeline & I/O concurrency parameters
// matched to the folder's storage hardware, network link class, and host memory.
type PullerTuning struct {
	StorageClass    osutil.StorageClass `json:"storageClass"`
	LinkClass       string              `json:"linkClass"`
	PendingKiB      int                 `json:"pendingKiB"`
	Copiers         int                 `json:"copiers"`
	MaxWrites       int                 `json:"maxWrites"`
	RecommendedMode string              `json:"recommendedMode"`
}

// ComputePullerTuning balances pending block pipeline depth (BDP), copier
// workers, and write concurrency safely for the storage class and link type.
func ComputePullerTuning(storage osutil.StorageClass, linkClass string, rttMs float64, ramMiB uint64) PullerTuning {
	link := strings.ToLower(strings.TrimSpace(linkClass))
	if link == "" {
		link = "wan"
	}
	if ramMiB == 0 {
		ramMiB = defaultAssumptionRAMMiB
	}

	out := PullerTuning{
		StorageClass:    storage,
		LinkClass:       link,
		PendingKiB:      defaultPullerPendingKiB,
		Copiers:         defaultCopiers,
		MaxWrites:       16,
		RecommendedMode: "balanced",
	}

	cpus := runtime.NumCPU()
	if cpus < 2 {
		cpus = 2
	}

	switch {
	case strings.Contains(link, "relay"):
		out.PendingKiB = 4096
		out.Copiers = 2
		out.MaxWrites = 8
		out.RecommendedMode = "relay-conservative"

	case storage == osutil.StorageHDD:
		// Limit simultaneous random writes and queue depth to reduce disk head thrashing.
		out.PendingKiB = 6144
		out.Copiers = 2
		out.MaxWrites = 4
		out.RecommendedMode = "hdd-sequential"

	case storage == osutil.StorageNetwork:
		out.PendingKiB = 8192
		out.Copiers = 2
		out.MaxWrites = 6
		out.RecommendedMode = "network-share-safe"

	case storage == osutil.StorageNVMe && (link == "wan" || rttMs >= 30.0):
		// Higher Bandwidth-Delay Product pipeline for fast NVMe over WAN links.
		out.PendingKiB = 65536
		out.Copiers = min(max(4, cpus/2), 8)
		out.MaxWrites = 48
		out.RecommendedMode = "bdp-wan-pipelined"

	case storage == osutil.StorageNVMe:
		out.PendingKiB = 49152
		out.Copiers = min(max(4, cpus/2), 8)
		out.MaxWrites = 64
		out.RecommendedMode = "nvme-high-throughput"

	case storage == osutil.StorageSSD:
		out.PendingKiB = 32768
		out.Copiers = min(max(2, cpus/2), 6)
		out.MaxWrites = 24
		out.RecommendedMode = "ssd-balanced"

	default:
		out.PendingKiB = defaultPullerPendingKiB
		out.Copiers = defaultCopiers
		out.MaxWrites = 16
		out.RecommendedMode = "balanced"
	}

	// Hard physical-RAM safety cap (~0.8% of RAM per auto-tuned folder, floor 4 MiB, cap 64 MiB)
	// so constrained devices never OOM when syncing multiple folders simultaneously.
	if ramMiB <= 2048 {
		if out.PendingKiB > 8192 {
			out.PendingKiB = 8192
		}
		if out.Copiers > 2 {
			out.Copiers = 2
		}
		if out.MaxWrites > 8 {
			out.MaxWrites = 8
		}
	} else if maxByRAMKiB := int(ramMiB * 8); out.PendingKiB > maxByRAMKiB && maxByRAMKiB >= 4096 {
		out.PendingKiB = maxByRAMKiB
	}

	if out.PendingKiB < 2048 {
		out.PendingKiB = 2048
	}
	if out.PendingKiB > 65536 {
		out.PendingKiB = 65536
	}
	return out
}

func applyPullerTuningToLimiters(t PullerTuning, reqLimiter, writeLimiter *semaphore.Semaphore) {
	if reqLimiter != nil && t.PendingKiB > 0 {
		reqLimiter.SetCapacity(t.PendingKiB * 1024)
	}
	if writeLimiter != nil && t.MaxWrites > 0 {
		writeLimiter.SetCapacity(t.MaxWrites)
	}
}

func detectFolderLinkClass(m *model, cfg config.FolderConfiguration) string {
	if m == nil {
		return "wan"
	}
	m.mut.RLock()
	defer m.mut.RUnlock()

	best := "wan"
	foundConnected := false
	for _, dev := range cfg.Devices {
		if dev.DeviceID == m.id {
			continue
		}
		connIDs, ok := m.deviceConnIDs[dev.DeviceID]
		if !ok || len(connIDs) == 0 {
			continue
		}
		for _, cid := range connIDs {
			conn, exists := m.connections[cid]
			if !exists {
				continue
			}
			foundConnected = true
			if conn.IsLocal() {
				return "lan"
			}
			if !strings.Contains(strings.ToLower(conn.Type()), "relay") {
				best = "wan"
			} else if best != "wan" {
				best = "relay"
			}
		}
		if foundConnected && best == "wan" {
			// Check if we only saw relay on the first connected device.
			hasDirect := false
			for _, cid := range connIDs {
				if conn, exists := m.connections[cid]; exists && !strings.Contains(strings.ToLower(conn.Type()), "relay") {
					hasDirect = true
					break
				}
			}
			if !hasDirect {
				best = "relay"
			}
		}
	}
	return best
}
