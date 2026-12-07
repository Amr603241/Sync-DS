// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"path/filepath"
	"strings"
	"sync"
)

const maxTrackedRequests = 8192

var compressibleExtensions = map[string]struct{}{
	".txt":    {},
	".log":    {},
	".csv":    {},
	".tsv":    {},
	".json":   {},
	".jsonl":  {},
	".ndjson": {},
	".xml":    {},
	".yaml":   {},
	".yml":    {},
	".toml":   {},
	".ini":    {},
	".conf":   {},
	".cfg":    {},
	".sql":    {},
	".sqlite": {},
	".db":     {},
	".mdb":    {},
	".md":     {},
	".html":   {},
	".htm":    {},
	".css":    {},
	".js":     {},
	".ts":     {},
	".tsx":    {},
	".jsx":    {},
	".go":     {},
	".py":     {},
	".java":   {},
	".c":      {},
	".cpp":    {},
	".h":      {},
	".rs":     {},
	".svg":    {},
	".tar":    {},
	".bmp":    {},
	".wav":    {},
	".ps1":    {},
	".sh":     {},
	".bat":    {},
}

// ShouldCompressFilename returns true when the filename extension corresponds
// to text, structured data, or uncompressed formats that benefit from fast LZ4.
// Pre-compressed archives, media, and executables return false to save CPU.
func ShouldCompressFilename(name string) bool {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(name)))
	if ext == "" {
		return false
	}
	_, ok := compressibleExtensions[ext]
	return ok
}

type boundedRequestNameTracker struct {
	mu    sync.Mutex
	names map[int32]string
	order []int32
}

func (t *boundedRequestNameTracker) Put(id int32, name string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.names == nil {
		t.names = make(map[int32]string, 128)
	}
	if _, exists := t.names[id]; !exists {
		for len(t.names) >= maxTrackedRequests && len(t.order) > 0 {
			oldest := t.order[0]
			t.order = t.order[1:]
			delete(t.names, oldest)
		}
		t.order = append(t.order, id)
	}
	t.names[id] = name

	// Compact queue slice periodically if Pop trimmed it sparsely.
	if cap(t.order) > maxTrackedRequests*2 && len(t.order) <= maxTrackedRequests/2 {
		compacted := make([]int32, len(t.order), maxTrackedRequests)
		copy(compacted, t.order)
		t.order = compacted
	}
}

func (t *boundedRequestNameTracker) Pop(id int32) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.names == nil {
		return "", false
	}
	name, ok := t.names[id]
	if ok {
		delete(t.names, id)
		// Drop stale head entries lazily so Len() tracks active items accurately.
		for len(t.order) > 0 {
			if _, present := t.names[t.order[0]]; present {
				break
			}
			t.order = t.order[1:]
		}
	}
	return name, ok
}

func (t *boundedRequestNameTracker) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.names)
}
