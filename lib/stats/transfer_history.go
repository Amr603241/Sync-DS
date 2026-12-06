// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package stats

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	analyticsRetentionDays  = 30
	analyticsDefaultDays    = 14
	analyticsMaxTopFolders  = 8
	analyticsDBKey          = "syncds.analytics.daily.v1"
	analyticsSampleInterval = 15 * time.Second
	analyticsFlushInterval  = 60 * time.Second
	analyticsDateLayout     = "2006-01-02"
)

// DailyTransferStat aggregates transferred bytes and synced items for one calendar day.
type DailyTransferStat struct {
	Date        string           `json:"date"`
	BytesIn     int64            `json:"bytesIn"`
	BytesOut    int64            `json:"bytesOut"`
	FilesSynced int64            `json:"filesSynced"`
	Folders     map[string]int64 `json:"folders,omitempty"`
}

// FolderTransferRank summarizes synced file counts per folder across the requested window.
type FolderTransferRank struct {
	FolderID    string `json:"folderID"`
	FilesSynced int64  `json:"filesSynced"`
}

// AnalyticsSummary is the API response model for Sync DS transfer analytics.
type AnalyticsSummary struct {
	Days       int                  `json:"days"`
	TotalIn    int64                `json:"totalIn"`
	TotalOut   int64                `json:"totalOut"`
	TotalFiles int64                `json:"totalFiles"`
	Daily      []DailyTransferStat  `json:"daily"`
	TopFolders []FolderTransferRank `json:"topFolders"`
}

// TransferHistory records rolling 30-day sync throughput and file activity in miscDB.
type TransferHistory struct {
	kv             *db.Typed
	evLogger       events.Logger
	totalInOut     func() (int64, int64)
	now            func() time.Time
	sampleInterval time.Duration
	flushInterval  time.Duration

	mu        sync.Mutex
	loaded    bool
	dirty     bool
	hasSample bool
	lastIn    int64
	lastOut   int64
	days      map[string]*DailyTransferStat
}

// NewTransferHistory creates a TransferHistory service backed by miscDB and events.
func NewTransferHistory(kv *db.Typed, evLogger events.Logger) *TransferHistory {
	return newTransferHistoryWithFuncs(kv, evLogger, protocol.TotalInOut, time.Now, analyticsSampleInterval, analyticsFlushInterval)
}

func newTransferHistoryWithFuncs(
	kv *db.Typed,
	evLogger events.Logger,
	totalInOut func() (int64, int64),
	now func() time.Time,
	sampleInterval, flushInterval time.Duration,
) *TransferHistory {
	if totalInOut == nil {
		totalInOut = protocol.TotalInOut
	}
	if now == nil {
		now = time.Now
	}
	if sampleInterval <= 0 {
		sampleInterval = analyticsSampleInterval
	}
	if flushInterval <= 0 {
		flushInterval = analyticsFlushInterval
	}
	return &TransferHistory{
		kv:             kv,
		evLogger:       evLogger,
		totalInOut:     totalInOut,
		now:            now,
		sampleInterval: sampleInterval,
		flushInterval:  flushInterval,
		days:           make(map[string]*DailyTransferStat),
	}
}

// Serve subscribes to sync completion events and periodically samples total bytes.
func (h *TransferHistory) Serve(ctx context.Context) error {
	h.mu.Lock()
	h.ensureLoadedLocked()
	in, out := h.totalInOut()
	h.lastIn = in
	h.lastOut = out
	h.hasSample = true
	h.mu.Unlock()

	var sub events.Subscription
	var evCh <-chan events.Event
	if h.evLogger != nil {
		sub = h.evLogger.Subscribe(events.ItemFinished)
		evCh = sub.C()
		defer sub.Unsubscribe()
	}

	sampleTicker := time.NewTicker(h.sampleInterval)
	defer sampleTicker.Stop()

	flushTicker := time.NewTicker(h.flushInterval)
	defer flushTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			h.mu.Lock()
			h.sampleBytesLocked()
			h.flushLocked()
			h.mu.Unlock()
			return nil

		case ev, ok := <-evCh:
			if !ok {
				evCh = nil
				continue
			}
			if folderID, ok := extractFinishedFolder(ev); ok {
				h.RecordFileSynced(folderID)
			}

		case <-sampleTicker.C:
			h.mu.Lock()
			h.sampleBytesLocked()
			h.mu.Unlock()

		case <-flushTicker.C:
			h.mu.Lock()
			h.sampleBytesLocked()
			h.flushLocked()
			h.mu.Unlock()
		}
	}
}

// RecordTransfer adds transferred byte deltas to today's bucket.
func (h *TransferHistory) RecordTransfer(bytesIn, bytesOut int64) {
	if bytesIn <= 0 && bytesOut <= 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureLoadedLocked()
	bucket := h.todayBucketLocked()
	if bytesIn > 0 {
		bucket.BytesIn += bytesIn
	}
	if bytesOut > 0 {
		bucket.BytesOut += bytesOut
	}
	h.dirty = true
}

// RecordFileSynced increments today's synced item count for the given folder.
func (h *TransferHistory) RecordFileSynced(folderID string) {
	if folderID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureLoadedLocked()
	bucket := h.todayBucketLocked()
	bucket.FilesSynced++
	if bucket.Folders == nil {
		bucket.Folders = make(map[string]int64)
	}
	bucket.Folders[folderID]++
	h.dirty = true
}

// Flush samples current counters and writes dirty analytics buckets to miscDB.
func (h *TransferHistory) Flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureLoadedLocked()
	h.sampleBytesLocked()
	h.flushLocked()
}

// Summary returns continuous daily analytics for the requested window (1..30 days).
func (h *TransferHistory) Summary(days int) AnalyticsSummary {
	if days <= 0 {
		days = analyticsDefaultDays
	}
	if days > analyticsRetentionDays {
		days = analyticsRetentionDays
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.ensureLoadedLocked()
	h.sampleBytesLocked()

	now := h.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	daily := make([]DailyTransferStat, 0, days)
	var folderTotals map[string]int64
	var totalIn, totalOut, totalFiles int64

	for offset := days - 1; offset >= 0; offset-- {
		dayKey := today.AddDate(0, 0, -offset).Format(analyticsDateLayout)
		if existing, ok := h.days[dayKey]; ok {
			entry := DailyTransferStat{
				Date:        dayKey,
				BytesIn:     existing.BytesIn,
				BytesOut:    existing.BytesOut,
				FilesSynced: existing.FilesSynced,
			}
			if len(existing.Folders) > 0 {
				if folderTotals == nil {
					folderTotals = make(map[string]int64, len(existing.Folders))
				}
				for folderID, count := range existing.Folders {
					folderTotals[folderID] += count
				}
			}
			daily = append(daily, entry)
			totalIn += entry.BytesIn
			totalOut += entry.BytesOut
			totalFiles += entry.FilesSynced
		} else {
			daily = append(daily, DailyTransferStat{Date: dayKey})
		}
	}

	var topFolders []FolderTransferRank
	if len(folderTotals) > 0 {
		topFolders = make([]FolderTransferRank, 0, len(folderTotals))
		for folderID, count := range folderTotals {
			if count > 0 {
				topFolders = append(topFolders, FolderTransferRank{
					FolderID:    folderID,
					FilesSynced: count,
				})
			}
		}
		slices.SortFunc(topFolders, func(a, b FolderTransferRank) int {
			if c := cmp.Compare(b.FilesSynced, a.FilesSynced); c != 0 {
				return c
			}
			return cmp.Compare(a.FolderID, b.FolderID)
		})
		if len(topFolders) > analyticsMaxTopFolders {
			topFolders = topFolders[:analyticsMaxTopFolders]
		}
	} else {
		topFolders = []FolderTransferRank{}
	}

	return AnalyticsSummary{
		Days:       days,
		TotalIn:    totalIn,
		TotalOut:   totalOut,
		TotalFiles: totalFiles,
		Daily:      daily,
		TopFolders: topFolders,
	}
}

func (h *TransferHistory) String() string {
	return "stats.TransferHistory"
}

func (h *TransferHistory) ensureLoadedLocked() {
	if h.loaded {
		return
	}
	h.loaded = true
	if h.kv == nil {
		return
	}
	raw, ok, err := h.kv.String(analyticsDBKey)
	if err != nil {
		slog.Warn("Failed to load Sync DS transfer analytics", "error", err)
		return
	}
	if !ok || raw == "" {
		return
	}
	var stored []DailyTransferStat
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		slog.Warn("Failed to decode Sync DS transfer analytics", "error", err)
		return
	}
	for _, entry := range stored {
		if entry.Date == "" {
			continue
		}
		cloned := entry
		if len(entry.Folders) > 0 {
			cloned.Folders = maps.Clone(entry.Folders)
		}
		h.days[entry.Date] = &cloned
	}
	h.pruneLocked()
}

func (h *TransferHistory) sampleBytesLocked() {
	in, out := h.totalInOut()
	if !h.hasSample {
		h.lastIn = in
		h.lastOut = out
		h.hasSample = true
		return
	}
	var deltaIn, deltaOut int64
	if in > h.lastIn {
		deltaIn = in - h.lastIn
	}
	if out > h.lastOut {
		deltaOut = out - h.lastOut
	}
	h.lastIn = in
	h.lastOut = out
	if deltaIn == 0 && deltaOut == 0 {
		return
	}
	bucket := h.todayBucketLocked()
	bucket.BytesIn += deltaIn
	bucket.BytesOut += deltaOut
	h.dirty = true
}

func (h *TransferHistory) todayBucketLocked() *DailyTransferStat {
	key := h.now().Format(analyticsDateLayout)
	bucket, ok := h.days[key]
	if !ok {
		bucket = &DailyTransferStat{
			Date:    key,
			Folders: make(map[string]int64),
		}
		h.days[key] = bucket
		h.pruneLocked()
	}
	return bucket
}

func (h *TransferHistory) pruneLocked() {
	now := h.now()
	cutoff := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -(analyticsRetentionDays - 1)).
		Format(analyticsDateLayout)
	for key := range h.days {
		if key < cutoff {
			delete(h.days, key)
			h.dirty = true
		}
	}
}

func (h *TransferHistory) flushLocked() {
	if !h.dirty || h.kv == nil {
		return
	}
	h.pruneLocked()
	entries := make([]DailyTransferStat, 0, len(h.days))
	for _, stat := range h.days {
		entries = append(entries, *stat)
	}
	slices.SortFunc(entries, func(a, b DailyTransferStat) int {
		return cmp.Compare(a.Date, b.Date)
	})
	raw, err := json.Marshal(entries)
	if err != nil {
		slog.Warn("Failed to encode Sync DS transfer analytics", "error", err)
		return
	}
	if err := h.kv.PutString(analyticsDBKey, string(raw)); err != nil {
		slog.Warn("Failed to persist Sync DS transfer analytics", "error", err)
		return
	}
	h.dirty = false
}

func extractFinishedFolder(ev events.Event) (string, bool) {
	if ev.Type != events.ItemFinished {
		return "", false
	}
	data, ok := ev.Data.(map[string]any)
	if !ok {
		return "", false
	}
	if errVal, hasErr := data["error"]; hasErr && errVal != nil {
		if errStr, isStr := errVal.(string); !isStr || errStr != "" {
			return "", false
		}
	}
	folderID, _ := data["folder"].(string)
	if folderID == "" {
		return "", false
	}
	return folderID, true
}
