// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package security

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const CanaryFileName = ".syncds-canary"

var knownRansomwareExts = map[string]bool{
	".locked":    true,
	".encrypted": true,
	".crypt":     true,
	".crypted":   true,
	".enc":       true,
	".locky":     true,
	".ryk":       true,
	".akira":     true,
	".lockbit":   true,
	".wannacry":  true,
}

type ShieldIncident struct {
	ID            string    `json:"id"`
	FolderID      string    `json:"folderID"`
	Reason        string    `json:"reason"`
	TriggerPath   string    `json:"triggerPath"`
	Entropy       float64   `json:"entropy,omitempty"`
	TriggeredAt   time.Time `json:"triggeredAt"`
	Resolved      bool      `json:"resolved"`
}

type ShieldStatus struct {
	Enabled            bool             `json:"enabled"`
	QuarantinedFolders []string         `json:"quarantinedFolders"`
	Incidents          []ShieldIncident `json:"incidents"`
}

type RansomwareShield struct {
	mu          sync.Mutex
	enabled     bool
	burstWindow time.Duration
	burstLimit  int
	events      map[string][]time.Time
	quarantined map[string]bool
	incidents   []ShieldIncident
}

func NewRansomwareShield() *RansomwareShield {
	return &RansomwareShield{
		enabled:     true,
		burstWindow: 15 * time.Second,
		burstLimit:  20,
		events:      make(map[string][]time.Time),
		quarantined: make(map[string]bool),
	}
}

func ShannonEntropy(data []byte) float64 {
	if len(data) == 0 {
		return 0
	}
	var counts [256]int
	for _, b := range data {
		counts[b]++
	}
	total := float64(len(data))
	entropy := 0.0
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / total
		entropy -= p * math.Log2(p)
	}
	return entropy
}

func IsSuspiciousExtension(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	return knownRansomwareExts[ext]
}

func (rs *RansomwareShield) RecordFileEvent(folderID, relPath, op string, sample []byte, now time.Time) *ShieldIncident {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.enabled || folderID == "" {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var reason string
	var ent float64

	base := filepath.Base(relPath)
	if base == CanaryFileName && (op == "modify" || op == "delete" || op == "rename") {
		reason = "canary_tampered"
	} else if IsSuspiciousExtension(relPath) && op != "delete" {
		reason = "ransomware_extension"
	} else if len(sample) >= 512 {
		ent = ShannonEntropy(sample)
		if ent >= 7.35 {
			reason = "high_entropy_encryption"
		}
	}

	if reason == "" && (op == "rename" || op == "delete") {
		cutoff := now.Add(-rs.burstWindow)
		hist := rs.events[folderID][:0]
		for _, ts := range rs.events[folderID] {
			if ts.After(cutoff) {
				hist = append(hist, ts)
			}
		}
		hist = append(hist, now)
		rs.events[folderID] = hist
		if len(hist) >= rs.burstLimit {
			reason = "mass_rename_or_delete_burst"
		}
	}

	if reason == "" {
		return nil
	}

	rs.quarantined[folderID] = true
	inc := ShieldIncident{
		ID:          now.Format("20060102T150405.000"),
		FolderID:    folderID,
		Reason:      reason,
		TriggerPath: relPath,
		Entropy:     math.Round(ent*100) / 100,
		TriggeredAt: now,
	}
	rs.incidents = append([]ShieldIncident{inc}, rs.incidents...)
	if len(rs.incidents) > 50 {
		rs.incidents = rs.incidents[:50]
	}
	return &inc
}

func (rs *RansomwareShield) IsQuarantined(folderID string) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.quarantined[folderID]
}

func (rs *RansomwareShield) ClearQuarantine(folderID string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	delete(rs.quarantined, folderID)
	delete(rs.events, folderID)
	for i := range rs.incidents {
		if rs.incidents[i].FolderID == folderID {
			rs.incidents[i].Resolved = true
		}
	}
}

func (rs *RansomwareShield) Status() ShieldStatus {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	q := make([]string, 0, len(rs.quarantined))
	for fid, active := range rs.quarantined {
		if active {
			q = append(q, fid)
		}
	}
	incCopy := make([]ShieldIncident, len(rs.incidents))
	copy(incCopy, rs.incidents)
	return ShieldStatus{
		Enabled:            rs.enabled,
		QuarantinedFolders: q,
		Incidents:          incCopy,
	}
}

func EnsureCanaryFile(folderRoot string) error {
	if strings.TrimSpace(folderRoot) == "" {
		return nil
	}
	p := filepath.Join(folderRoot, CanaryFileName)
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	return os.WriteFile(p, []byte("SYNCDS-CANARY-DO-NOT-MODIFY\n"), 0o600)
}
