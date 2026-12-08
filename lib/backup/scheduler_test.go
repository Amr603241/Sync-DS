// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
)

func TestScheduledBackupRunAndRetention(t *testing.T) {
	paths, devID := createTestConfigDir(t, false)
	targetDir := filepath.Join(t.TempDir(), "scheduled-out")

	cfg := config.New(devID)
	cfg.Options.ScheduledBackupEnabled = true
	cfg.Options.ScheduledBackupInterval = "daily"
	cfg.Options.ScheduledBackupDir = targetDir
	cfg.Options.ScheduledBackupPassphrase = "schedule-secret-pass"
	cfg.Options.ScheduledBackupRetention = 2

	w := config.Wrap(paths.ConfigFile, cfg, devID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	sched := NewScheduler(w, paths, nil, events.NoopLogger, "v2.1.0-test")

	// 1. MaybeRunDue triggers immediately on first run when overdue
	ran, st, err := sched.MaybeRunDue(context.Background())
	if err != nil {
		t.Fatalf("MaybeRunDue: %v", err)
	}
	if !ran || !st.LastEncrypted || !strings.HasSuffix(st.LastFile, ".stbackup") {
		t.Fatalf("unexpected first scheduled backup status: ran=%v status=%+v", ran, st)
	}

	// Verify generated file is valid & encrypted with the configured passphrase
	raw, err := os.ReadFile(st.LastFile)
	if err != nil {
		t.Fatalf("read scheduled backup: %v", err)
	}
	inspected, err := InspectBundle(raw, "schedule-secret-pass")
	if err != nil || inspected.DeviceID != devID {
		t.Fatalf("InspectBundle scheduled backup failed: err=%v inspected=%+v", err, inspected)
	}

	// 2. Immediate second MaybeRunDue should skip because 24h has not elapsed
	ranAgain, _, err := sched.MaybeRunDue(context.Background())
	if err != nil || ranAgain {
		t.Fatalf("expected second MaybeRunDue to skip, ran=%v err=%v", ranAgain, err)
	}

	// 3. Running manually twice more enforces retention = 2
	for i := 0; i < 2; i++ {
		time.Sleep(1100 * time.Millisecond)
		if _, err := sched.RunNow(context.Background()); err != nil {
			t.Fatalf("RunNow %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 retained scheduled backups, got %d", len(entries))
	}
}

func TestScheduledBackup6hAndDefaultDirFallback(t *testing.T) {
	paths, devID := createTestConfigDir(t, false)
	cfg := config.New(devID)
	cfg.Options.ScheduledBackupEnabled = true
	cfg.Options.ScheduledBackupInterval = "6h"
	cfg.Options.ScheduledBackupDir = "" // Should auto-fallback to DefaultScheduledBackupDir

	w := config.Wrap(paths.ConfigFile, cfg, devID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	fallbackBase := filepath.Join(t.TempDir(), "DefaultAutoBackups")
	prevDefault := defaultScheduledBackupDirFn
	defaultScheduledBackupDirFn = func(ConfigPaths) string { return fallbackBase }
	defer func() { defaultScheduledBackupDirFn = prevDefault }()

	sched := NewScheduler(w, paths, nil, events.NoopLogger, "v5.1.0-test")
	st := sched.Status()
	if st.DefaultTargetDir != fallbackBase || st.TargetDir != fallbackBase || st.Interval != "6h" {
		t.Fatalf("expected 6h and default fallback dir %q, got %+v", fallbackBase, st)
	}

	ran, res, err := sched.MaybeRunDue(context.Background())
	if err != nil || !ran {
		t.Fatalf("expected fallback MaybeRunDue to succeed, ran=%v err=%v", ran, err)
	}
	if !strings.HasPrefix(res.LastFile, fallbackBase) {
		t.Fatalf("expected backup written inside %q, got %q", fallbackBase, res.LastFile)
	}

	// Simulate >2x interval elapsed -> Overdue becomes true
	sched.mu.Lock()
	sched.memState.LastRunAt = time.Now().UTC().Add(-13 * time.Hour) // > 2 * 6h
	sched.loadedMem = true
	sched.mu.Unlock()
	overdueSt := sched.Status()
	if !overdueSt.Overdue || overdueSt.OverdueHours < 1 {
		t.Fatalf("expected Overdue=true when >2x interval elapsed, got %+v", overdueSt)
	}
}
