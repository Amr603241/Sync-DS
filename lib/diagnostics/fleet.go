// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"math"
	"sort"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

// FleetCompletionInput holds aggregated completion metrics for one remote device.
type FleetCompletionInput struct {
	CompletionPct float64 `json:"completionPct"`
	GlobalBytes   int64   `json:"globalBytes"`
	NeedBytes     int64   `json:"needBytes"`
	NeedItems     int     `json:"needItems"`
}

// DeviceBenchmarkMetric carries cached P2P throughput and latency measurements.
type DeviceBenchmarkMetric struct {
	RTTMs        float64 `json:"rttMs"`
	MeasuredMbps float64 `json:"measuredMbps"`
}

// FleetInput supplies configuration and live runtime state to BuildFleetSummary.
type FleetInput struct {
	LocalID        protocol.DeviceID
	Devices        map[protocol.DeviceID]config.DeviceConfiguration
	Options        config.OptionsConfiguration
	NATType        string
	Connections    map[string]model.ConnectionStats
	DialStatus     map[string]string
	DiscoveryCache map[protocol.DeviceID][]string
	Completions    map[protocol.DeviceID]FleetCompletionInput
	Benchmarks     map[protocol.DeviceID]DeviceBenchmarkMetric
	ConflictCount  int
	FolderCount    int
	Now            time.Time
}

// FleetDevice represents a single remote node card inside the live Fleet Operations grid.
type FleetDevice struct {
	DeviceID          string  `json:"deviceID"`
	Name              string  `json:"name"`
	Connected         bool    `json:"connected"`
	Paused            bool    `json:"paused"`
	LinkType          string  `json:"linkType"`
	LinkClass         string  `json:"linkClass"`
	ActiveAddress     string  `json:"activeAddress,omitempty"`
	TransportType     string  `json:"transportType,omitempty"`
	RTTMs             float64 `json:"rttMs,omitempty"`
	MeasuredMbps      float64 `json:"measuredMbps,omitempty"`
	CompletionPct     float64 `json:"completionPct"`
	GlobalBytes       int64   `json:"globalBytes"`
	NeedBytes         int64   `json:"needBytes"`
	NeedItems         int     `json:"needItems"`
	InBytesTotal      int64   `json:"inBytesTotal"`
	OutBytesTotal     int64   `json:"outBytesTotal"`
	ReasonCode        string  `json:"reasonCode"`
	Detail            string  `json:"detail,omitempty"`
	DirectBlockReason string  `json:"directBlockReason,omitempty"`
	FixAction         string  `json:"fixAction,omitempty"`
}

// FleetSummary summarizes fleet link types, sync completion, and conflicts.
type FleetSummary struct {
	GeneratedAt          time.Time     `json:"generatedAt"`
	TotalDevices         int           `json:"totalDevices"`
	ConnectedCount       int           `json:"connectedCount"`
	LANCount             int           `json:"lanCount"`
	WANCount             int           `json:"wanCount"`
	RelayCount           int           `json:"relayCount"`
	PausedCount          int           `json:"pausedCount"`
	DisconnectedCount    int           `json:"disconnectedCount"`
	FolderCount          int           `json:"folderCount"`
	ConflictCount        int           `json:"conflictCount"`
	OverallCompletionPct float64       `json:"overallCompletionPct"`
	Devices              []FleetDevice `json:"devices"`
}

// BuildFleetSummary aggregates device health, link topology, completion, and conflicts.
func BuildFleetSummary(in FleetInput) FleetSummary {
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	healthList := BuildDeviceHealth(
		in.LocalID,
		in.Devices,
		in.Options,
		in.Connections,
		in.DialStatus,
		in.DiscoveryCache,
		protocol.EmptyDeviceID,
	)

	summary := FleetSummary{
		GeneratedAt:   now,
		TotalDevices:  len(healthList),
		FolderCount:   in.FolderCount,
		ConflictCount: in.ConflictCount,
		Devices:       make([]FleetDevice, 0, len(healthList)),
	}

	var totalPct float64
	var totalGlobal, totalNeed int64

	for _, h := range healthList {
		linkClass := mapLinkClass(h.LinkType)
		switch linkClass {
		case "lan":
			summary.LANCount++
			summary.ConnectedCount++
		case "wan":
			summary.WANCount++
			summary.ConnectedCount++
		case "relay":
			summary.RelayCount++
			summary.ConnectedCount++
		case "paused":
			summary.PausedCount++
		default:
			summary.DisconnectedCount++
		}

		var comp FleetCompletionInput
		var devID protocol.DeviceID
		if parsedID, err := protocol.DeviceIDFromString(h.DeviceID); err == nil {
			devID = parsedID
			comp = in.Completions[devID]
		}
		conn := in.Connections[h.DeviceID]

		var blockReason, fixAction string
		if linkClass == "relay" || linkClass == "disconnected" {
			var discovered []string
			if devID != protocol.EmptyDeviceID {
				discovered = in.DiscoveryCache[devID]
			}
			blockReason, fixAction = ClassifyDirectFailure(in.NATType, h.DialErrors, in.Options, discovered)
		}

		var bench DeviceBenchmarkMetric
		if devID != protocol.EmptyDeviceID && len(in.Benchmarks) > 0 {
			bench = in.Benchmarks[devID]
		}
		rttMs := conn.RTTMs
		if rttMs <= 0 && bench.RTTMs > 0 {
			rttMs = bench.RTTMs
		}

		summary.Devices = append(summary.Devices, FleetDevice{
			DeviceID:          h.DeviceID,
			Name:              h.Name,
			Connected:         h.Connected,
			Paused:            h.Paused,
			LinkType:          h.LinkType,
			LinkClass:         linkClass,
			ActiveAddress:     h.ActiveAddress,
			TransportType:     h.TransportType,
			RTTMs:             math.Round(rttMs*10) / 10,
			MeasuredMbps:      math.Round(bench.MeasuredMbps*100) / 100,
			CompletionPct:     math.Round(comp.CompletionPct*10) / 10,
			GlobalBytes:       comp.GlobalBytes,
			NeedBytes:         comp.NeedBytes,
			NeedItems:         comp.NeedItems,
			InBytesTotal:      conn.InBytesTotal,
			OutBytesTotal:     conn.OutBytesTotal,
			ReasonCode:        h.ReasonCode,
			Detail:            h.Detail,
			DirectBlockReason: blockReason,
			FixAction:         fixAction,
		})

		totalPct += comp.CompletionPct
		totalGlobal += comp.GlobalBytes
		totalNeed += comp.NeedBytes
	}

	sort.Slice(summary.Devices, func(i, j int) bool {
		if summary.Devices[i].Connected != summary.Devices[j].Connected {
			return summary.Devices[i].Connected
		}
		if summary.Devices[i].Paused != summary.Devices[j].Paused {
			return !summary.Devices[i].Paused
		}
		return summary.Devices[i].Name < summary.Devices[j].Name
	})

	switch {
	case totalGlobal > 0:
		done := float64(totalGlobal-totalNeed) / float64(totalGlobal) * 100
		if done < 0 {
			done = 0
		} else if done > 100 {
			done = 100
		}
		summary.OverallCompletionPct = math.Round(done*10) / 10
	case len(summary.Devices) > 0:
		summary.OverallCompletionPct = math.Round((totalPct/float64(len(summary.Devices)))*10) / 10
	default:
		summary.OverallCompletionPct = 100
	}

	return summary
}

func mapLinkClass(linkType string) string {
	switch linkType {
	case "direct-lan":
		return "lan"
	case "direct-wan":
		return "wan"
	case "relay":
		return "relay"
	case "paused":
		return "paused"
	default:
		return "disconnected"
	}
}
