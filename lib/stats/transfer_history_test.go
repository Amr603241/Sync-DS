// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package stats

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/internal/db/sqlite"
	"github.com/syncthing/syncthing/lib/events"
)

func TestTransferHistoryAggregationRetentionAndPersistence(t *testing.T) {
	t.Parallel()

	kv, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kv.Close() })
	miscDB := db.NewMiscDB(kv)

	baseTime := time.Date(2026, 6, 15, 10, 0, 0, 0, time.Local)
	current := baseTime
	var inBytes, outBytes atomic.Int64

	th := newTransferHistoryWithFuncs(
		miscDB,
		nil,
		func() (int64, int64) { return inBytes.Load(), outBytes.Load() },
		func() time.Time { return current },
		10*time.Millisecond,
		20*time.Millisecond,
	)

	// Record expired day (35 days ago -> must be pruned)
	current = baseTime.AddDate(0, 0, -35)
	th.RecordTransfer(999, 999)
	th.RecordFileSynced("old-folder")

	// Record 2 days ago
	current = baseTime.AddDate(0, 0, -2)
	th.RecordTransfer(1024, 512)
	th.RecordFileSynced("docs")
	th.RecordFileSynced("photos")

	// Today
	current = baseTime
	th.RecordTransfer(2048, 4096)
	th.RecordFileSynced("docs")
	th.RecordFileSynced("docs")
	th.Flush()

	// Reload from fresh instance sharing the same miscDB
	th2 := newTransferHistoryWithFuncs(
		miscDB,
		nil,
		func() (int64, int64) { return inBytes.Load(), outBytes.Load() },
		func() time.Time { return current },
		10*time.Millisecond,
		20*time.Millisecond,
	)
	summary := th2.Summary(7)
	if summary.Days != 7 || len(summary.Daily) != 7 {
		t.Fatalf("expected 7 daily entries, got days=%d len=%d", summary.Days, len(summary.Daily))
	}
	if summary.TotalIn != 3072 || summary.TotalOut != 4608 {
		t.Fatalf("unexpected totals in=%d out=%d", summary.TotalIn, summary.TotalOut)
	}
	if summary.TotalFiles != 4 {
		t.Fatalf("expected 4 synced files in window, got %d", summary.TotalFiles)
	}
	if len(summary.TopFolders) != 2 || summary.TopFolders[0].FolderID != "docs" || summary.TopFolders[0].FilesSynced != 3 {
		t.Fatalf("unexpected topFolders: %+v", summary.TopFolders)
	}

	// Verify expired bucket was pruned even for max window
	full := th2.Summary(30)
	if full.TotalIn != 3072 {
		t.Fatalf("expected expired bucket pruned, got TotalIn=%d", full.TotalIn)
	}
}

func TestTransferHistoryServeEventsAndSampling(t *testing.T) {
	t.Parallel()

	kv, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kv.Close() })
	miscDB := db.NewMiscDB(kv)

	evLogger := events.NewLogger()
	loggerCtx, loggerCancel := context.WithCancel(context.Background())
	t.Cleanup(loggerCancel)
	go func() { _ = evLogger.Serve(loggerCtx) }()

	var inBytes, outBytes atomic.Int64
	inBytes.Store(100)
	outBytes.Store(200)

	th := newTransferHistoryWithFuncs(
		miscDB,
		evLogger,
		func() (int64, int64) { return inBytes.Load(), outBytes.Load() },
		time.Now,
		15*time.Millisecond,
		30*time.Millisecond,
	)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- th.Serve(ctx)
	}()

	time.Sleep(30 * time.Millisecond)
	inBytes.Add(500)
	outBytes.Add(750)
	evLogger.Log(events.ItemFinished, map[string]any{
		"folder": "work-sync",
		"item":   "report.pdf",
		"type":   "file",
		"action": "update",
		"error":  nil,
	})
	// Errored ItemFinished should not count
	evLogger.Log(events.ItemFinished, map[string]any{
		"folder": "work-sync",
		"item":   "broken.pdf",
		"type":   "file",
		"action": "update",
		"error":  "permission denied",
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sum := th.Summary(1)
		if sum.TotalIn >= 500 && sum.TotalOut >= 750 && sum.TotalFiles == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Serve returned error: %v", err)
	}

	// Verify persisted flush on cancellation
	reloaded := NewTransferHistory(miscDB, nil)
	sum := reloaded.Summary(1)
	if sum.TotalIn != 500 || sum.TotalOut != 750 || sum.TotalFiles != 1 {
		t.Fatalf("unexpected persisted summary after shutdown: %+v", sum)
	}
}

func BenchmarkTransferHistorySummary(b *testing.B) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	th := newTransferHistoryWithFuncs(
		nil,
		nil,
		func() (int64, int64) { return 0, 0 },
		func() time.Time { return now },
		time.Second,
		time.Second,
	)
	for i := range 30 {
		cur := now.AddDate(0, 0, -i)
		th.now = func() time.Time { return cur }
		th.RecordTransfer(1024*int64(i+1), 2048*int64(i+1))
		th.RecordFileSynced("docs")
	}
	th.now = func() time.Time { return now }

	b.ResetTimer()
	for range b.N {
		sum := th.Summary(30)
		if len(sum.Daily) != 30 {
			b.Fatalf("expected 30 days, got %d", len(sum.Daily))
		}
	}
}
