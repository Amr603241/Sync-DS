// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"fmt"
	"sync"
	"testing"

	"github.com/syncthing/syncthing/internal/gen/bep"
)

func TestShouldCompressFilenameMatrix(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		// Compressible text, logs, structured configs, SQL/DB snapshots
		{"backups/2026-dump.sql", true},
		{"data/records.csv", true},
		{"configs/app.JSON", true},
		{"logs/syncds.log", true},
		{"docs/readme.md", true},
		{"schema/users.sqlite", true},
		{"archive/bundle.tar", true},

		// Pre-compressed archives, media, binaries (skip LZ4)
		{"releases/sync-ds.zip", false},
		{"backups/archive.7Z", false},
		{"media/clip.mp4", false},
		{"photos/img_001.jpg", false},
		{"photos/screen.PNG", false},
		{"audio/track.mp3", false},
		{"docs/report.pdf", false},
		{"dist/sync-ds.exe", false},
		{"unknown-no-ext", false},
	}

	for _, tc := range cases {
		if got := ShouldCompressFilename(tc.name); got != tc.want {
			t.Fatalf("ShouldCompressFilename(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTrackedRequestNamesBoundedAndConcurrent(t *testing.T) {
	var tracker boundedRequestNameTracker

	// Fill beyond maxTrackedRequests and confirm size stays bounded.
	for i := int32(0); i < maxTrackedRequests+250; i++ {
		tracker.Put(i, fmt.Sprintf("file-%d.sql", i))
	}
	if got := tracker.Len(); got > maxTrackedRequests {
		t.Fatalf("tracker len = %d, exceeds max %d", got, maxTrackedRequests)
	}

	// Oldest entries should have been evicted.
	if name, ok := tracker.Pop(0); ok || name != "" {
		t.Fatalf("expected evicted id 0, got (%q, %v)", name, ok)
	}

	// Latest entry should still exist and be popped once.
	lastID := int32(maxTrackedRequests + 249)
	if name, ok := tracker.Pop(lastID); !ok || name != fmt.Sprintf("file-%d.sql", lastID) {
		t.Fatalf("expected last entry, got (%q, %v)", name, ok)
	}
	if _, ok := tracker.Pop(lastID); ok {
		t.Fatal("expected entry to be deleted on Pop")
	}

	// Concurrent access check for race detector.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(base int32) {
			defer wg.Done()
			for j := int32(0); j < 200; j++ {
				id := base*1000 + j
				tracker.Put(id, "test.json")
				tracker.Pop(id)
			}
		}(int32(g))
	}
	wg.Wait()
}

func TestShouldCompressMessageAutoMode(t *testing.T) {
	c := &rawConnection{
		compression: CompressionAuto,
	}

	largePayload := make([]byte, 1024)
	c.reqNames.Put(10, "export/accounting.sql")
	if !c.shouldCompressMessage(&bep.Response{Id: 10, Data: largePayload}) {
		t.Fatal("expected CompressionAuto to compress .sql response payload")
	}

	c.reqNames.Put(11, "media/video.mp4")
	if c.shouldCompressMessage(&bep.Response{Id: 11, Data: largePayload}) {
		t.Fatal("expected CompressionAuto to skip .mp4 response payload")
	}

	// ClusterConfig / metadata messages >= threshold should still compress.
	if !c.shouldCompressMessage(&bep.Index{Folder: "test-folder-with-enough-bytes-padding-to-exceed-128-bytes-" + string(make([]byte, 128))}) {
		t.Fatal("expected CompressionAuto to compress large metadata messages")
	}
}
