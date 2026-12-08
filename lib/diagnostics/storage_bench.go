// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/syncthing/syncthing/lib/osutil"
)

// StorageBenchmarkResult summarizes sequential read/write throughput for a directory.
type StorageBenchmarkResult struct {
	Path         string  `json:"path"`
	StorageClass string  `json:"storageClass"`
	SizeMB       int     `json:"sizeMB"`
	WriteMBps    float64 `json:"writeMBps"`
	ReadMBps     float64 `json:"readMBps"`
	WriteMs      int64   `json:"writeMs"`
	ReadMs       int64   `json:"readMs"`
}

// RunStorageBenchmark performs a bounded sequential write and read benchmark in dir
// (clamped to 1..64 MiB) and removes the temporary file before returning.
func RunStorageBenchmark(dir string, sizeMB int) (StorageBenchmarkResult, error) {
	cleanDir, err := validateFolderRoot(dir)
	if err != nil {
		return StorageBenchmarkResult{}, err
	}
	if sizeMB <= 0 {
		sizeMB = 16
	}
	if sizeMB > 64 {
		sizeMB = 64
	}

	tmp, err := os.CreateTemp(cleanDir, ".syncds-bench-*")
	if err != nil {
		return StorageBenchmarkResult{}, err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	chunk := make([]byte, 1<<20)
	for i := range chunk {
		chunk[i] = byte(i*31 + 7)
	}

	startWrite := time.Now()
	for i := 0; i < sizeMB; i++ {
		if _, err := tmp.Write(chunk); err != nil {
			return StorageBenchmarkResult{}, fmt.Errorf("benchmark write failed: %w", err)
		}
	}
	_ = tmp.Sync()
	writeDur := time.Since(startWrite)
	if writeDur < time.Millisecond {
		writeDur = time.Millisecond
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return StorageBenchmarkResult{}, err
	}
	readBuf := make([]byte, 1<<20)
	startRead := time.Now()
	for {
		_, err := tmp.Read(readBuf)
		if err == io.EOF {
			break
		}
		if err != nil {
			return StorageBenchmarkResult{}, fmt.Errorf("benchmark read failed: %w", err)
		}
	}
	readDur := time.Since(startRead)
	if readDur < time.Millisecond {
		readDur = time.Millisecond
	}

	totalMB := float64(sizeMB)
	return StorageBenchmarkResult{
		Path:         cleanDir,
		StorageClass: string(osutil.DetectStorageClass(cleanDir)),
		SizeMB:       sizeMB,
		WriteMBps:    totalMB / writeDur.Seconds(),
		ReadMBps:     totalMB / readDur.Seconds(),
		WriteMs:      writeDur.Milliseconds(),
		ReadMs:       readDur.Milliseconds(),
	}, nil
}
