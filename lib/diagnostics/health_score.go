// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"fmt"
	"time"
)

// HealthScoreInput captures the deterministic inputs for ComputeHealthScore.
type HealthScoreInput struct {
	Now             time.Time
	DeviceLinks     []string // "direct-lan", "direct-wan", "relay", "paused", "disconnected"
	MinFreePct      float64  // negative means unknown/not checked
	HasDiskError    bool
	ConflictCount   int
	FailedItemCount int
	LastBackupAt    time.Time
	HasGUIAuth      bool
	HasQuickLock    bool
}

type HealthCategoryScore struct {
	Score int `json:"score"`
	Max   int `json:"max"`
}

type HealthBreakdown struct {
	Connectivity HealthCategoryScore `json:"connectivity"`
	Storage      HealthCategoryScore `json:"storage"`
	Integrity    HealthCategoryScore `json:"integrity"`
	Security     HealthCategoryScore `json:"security"`
}

type HealthWarning struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Severity    string `json:"severity"` // "warning", "critical"
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	AutoFixable bool   `json:"autoFixable"`
}

type HealthScoreReport struct {
	Score            int             `json:"score"`
	Grade            string          `json:"grade"` // "excellent", "good", "attention"
	Breakdown        HealthBreakdown `json:"breakdown"`
	Warnings         []HealthWarning `json:"warnings"`
	AutoFixableCount int             `json:"autoFixableCount"`
	ComputedAt       time.Time       `json:"computedAt"`
}

// ComputeHealthScore computes the weighted 0-100 Sync Health Score and actionable digest.
func ComputeHealthScore(in HealthScoreInput) HealthScoreReport {
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	rep := HealthScoreReport{
		ComputedAt: now,
		Breakdown: HealthBreakdown{
			Connectivity: HealthCategoryScore{Max: 35},
			Storage:      HealthCategoryScore{Max: 25},
			Integrity:    HealthCategoryScore{Max: 25},
			Security:     HealthCategoryScore{Max: 15},
		},
	}

	// 1. Connectivity (35 pts)
	connScore := 35
	relayCount, offlineCount := 0, 0
	if len(in.DeviceLinks) > 0 {
		sum := 0
		activePeers := 0
		for _, link := range in.DeviceLinks {
			switch link {
			case "direct-lan", "direct-wan":
				sum += 35
				activePeers++
			case "relay":
				sum += 20
				relayCount++
				activePeers++
			case "paused":
				sum += 35
				activePeers++
			default: // disconnected
				offlineCount++
				activePeers++
			}
		}
		if activePeers > 0 {
			connScore = sum / activePeers
		}
	}
	rep.Breakdown.Connectivity.Score = connScore
	if offlineCount > 0 || relayCount > 0 {
		sev := "warning"
		if offlineCount > 0 {
			sev = "critical"
		}
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "connectivity",
			Category:    "connectivity",
			Severity:    sev,
			Title:       "Suboptimal or disconnected peer links",
			Detail:      fmt.Sprintf("%d offline, %d relayed", offlineCount, relayCount),
			AutoFixable: true,
		})
	}

	// 2. Storage & Disk Free (25 pts)
	storScore := 25
	if in.HasDiskError {
		storScore = 0
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "storage_error",
			Category:    "storage",
			Severity:    "critical",
			Title:       "Folder storage or disk access error",
			Detail:      "One or more folders reported disk or path errors.",
			AutoFixable: false,
		})
	} else if in.MinFreePct >= 0 && in.MinFreePct < 5.0 {
		storScore = 5
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "disk_low_critical",
			Category:    "storage",
			Severity:    "critical",
			Title:       "Critically low free disk space",
			Detail:      fmt.Sprintf("Minimum free space is %.1f%% (< 5%%).", in.MinFreePct),
			AutoFixable: false,
		})
	} else if in.MinFreePct >= 0 && in.MinFreePct < 10.0 {
		storScore = 15
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "disk_low",
			Category:    "storage",
			Severity:    "warning",
			Title:       "Low free disk space",
			Detail:      fmt.Sprintf("Minimum free space is %.1f%% (< 10%%).", in.MinFreePct),
			AutoFixable: false,
		})
	}
	rep.Breakdown.Storage.Score = storScore

	// 3. Sync Integrity & Conflicts (25 pts)
	issues := max(0, in.ConflictCount) + max(0, in.FailedItemCount)
	intScore := max(0, 25-issues*5)
	rep.Breakdown.Integrity.Score = intScore
	if in.ConflictCount > 0 {
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "conflicts",
			Category:    "integrity",
			Severity:    "warning",
			Title:       "Unresolved file conflicts",
			Detail:      fmt.Sprintf("%d conflict file(s) await manual resolution.", in.ConflictCount),
			AutoFixable: false, // Never silently delete user conflict files
		})
	}
	if in.FailedItemCount > 0 {
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "failed_items",
			Category:    "integrity",
			Severity:    "warning",
			Title:       "Pending sync item errors",
			Detail:      fmt.Sprintf("%d item(s) failed to sync.", in.FailedItemCount),
			AutoFixable: false,
		})
	}

	// 4. Backup & Security Posture (15 pts)
	secScore := 0
	if !in.LastBackupAt.IsZero() && now.Sub(in.LastBackupAt) <= 7*24*time.Hour {
		secScore += 8
	} else {
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "backup_stale",
			Category:    "security",
			Severity:    "warning",
			Title:       "Configuration backup snapshot is older than 7 days",
			Detail:      "Create a fresh encrypted backup snapshot of your Sync DS config.",
			AutoFixable: true,
		})
	}
	if in.HasGUIAuth || in.HasQuickLock {
		secScore += 7
	} else {
		rep.Warnings = append(rep.Warnings, HealthWarning{
			ID:          "gui_unprotected",
			Category:    "security",
			Severity:    "warning",
			Title:       "GUI authentication or Quick Lock not configured",
			Detail:      "Set a GUI password or Quick Lock PIN in Settings -> Security.",
			AutoFixable: false,
		})
	}
	rep.Breakdown.Security.Score = secScore

	total := connScore + storScore + intScore + secScore
	rep.Score = total
	switch {
	case total >= 85:
		rep.Grade = "excellent"
	case total >= 65:
		rep.Grade = "good"
	default:
		rep.Grade = "attention"
	}

	for _, w := range rep.Warnings {
		if w.AutoFixable {
			rep.AutoFixableCount++
		}
	}
	return rep
}
