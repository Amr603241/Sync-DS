// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	syncthingfs "github.com/syncthing/syncthing/lib/fs"
)

const (
	StorageStatusOK       = "ok"
	StorageStatusWarn     = "warn"
	StorageStatusCritical = "critical"
)

// FolderStorageInput describes a folder configured in Sync DS for disk and versions analysis.
type FolderStorageInput struct {
	ID             string
	Label          string
	Path           string
	MinDiskFreePct float64
}

// FolderStorageHealth summarizes drive capacity and reclaimable .stversions / conflict usage.
type FolderStorageHealth struct {
	ID               string  `json:"id"`
	Label            string  `json:"label"`
	Path             string  `json:"path"`
	Accessible       bool    `json:"accessible"`
	DriveTotalBytes  uint64  `json:"driveTotalBytes"`
	DriveFreeBytes   uint64  `json:"driveFreeBytes"`
	FreePct          float64 `json:"freePct"`
	Status           string  `json:"status"`
	VersionsFiles    int     `json:"versionsFiles"`
	VersionsBytes    int64   `json:"versionsBytes"`
	Prunable30dFiles int     `json:"prunable30dFiles"`
	Prunable30dBytes int64   `json:"prunable30dBytes"`
	ConflictFiles    int     `json:"conflictFiles"`
	ConflictBytes    int64   `json:"conflictBytes"`
	Error            string  `json:"error,omitempty"`
}

// StorageHealthReport aggregates storage telemetry across all configured folders.
type StorageHealthReport struct {
	CheckedAt          time.Time             `json:"checkedAt"`
	Folders            []FolderStorageHealth `json:"folders"`
	TotalVersionsBytes int64                 `json:"totalVersionsBytes"`
	TotalConflictBytes int64                 `json:"totalConflictBytes"`
	WarningCount       int                   `json:"warningCount"`
	CriticalCount      int                   `json:"criticalCount"`
}

// PruneResult summarizes a safe `.stversions` cleanup pass.
type PruneResult struct {
	DryRun         bool     `json:"dryRun"`
	OlderThanDays  int      `json:"olderThanDays"`
	DeletedFiles   int      `json:"deletedFiles"`
	ReclaimedBytes int64    `json:"reclaimedBytes"`
	FoldersTouched []string `json:"foldersTouched,omitempty"`
}

// AnalyzeStorageHealth inspects free disk space, `.stversions` footprint, and `.sync-conflict-*` bloat.
func AnalyzeStorageHealth(folders []FolderStorageInput, now time.Time) StorageHealthReport {
	report := StorageHealthReport{
		CheckedAt: now.UTC(),
		Folders:   make([]FolderStorageHealth, 0, len(folders)),
	}
	cutoff30d := now.Add(-30 * 24 * time.Hour)

	for _, f := range folders {
		label := f.Label
		if label == "" {
			label = f.ID
		}
		item := FolderStorageHealth{
			ID:     f.ID,
			Label:  label,
			Path:   f.Path,
			Status: StorageStatusOK,
		}

		info, err := os.Stat(f.Path)
		if err != nil || !info.IsDir() {
			item.Accessible = false
			item.Status = StorageStatusWarn
			if err != nil {
				item.Error = err.Error()
			} else {
				item.Error = "path is not a directory"
			}
			report.WarningCount++
			report.Folders = append(report.Folders, item)
			continue
		}
		item.Accessible = true

		basicFS := syncthingfs.NewFilesystem(syncthingfs.FilesystemTypeBasic, f.Path)
		if usage, uErr := basicFS.Usage("."); uErr == nil && usage.Total > 0 {
			item.DriveTotalBytes = uint64(usage.Total)
			item.DriveFreeBytes = uint64(usage.Free)
			item.FreePct = (float64(usage.Free) / float64(usage.Total)) * 100.0
			minCrit := f.MinDiskFreePct
			if minCrit <= 0 {
				minCrit = 2.0
			}
			switch {
			case item.FreePct <= minCrit || item.DriveFreeBytes < 512<<20:
				item.Status = StorageStatusCritical
				report.CriticalCount++
			case item.FreePct < 10.0 || item.DriveFreeBytes < 5<<30:
				item.Status = StorageStatusWarn
				report.WarningCount++
			}
		}

		versionsDir := filepath.Join(f.Path, ".stversions")
		if vInfo, vErr := os.Lstat(versionsDir); vErr == nil && vInfo.IsDir() && vInfo.Mode()&os.ModeSymlink == 0 {
			_ = filepath.WalkDir(versionsDir, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				fi, fErr := d.Info()
				if fErr != nil {
					return nil
				}
				item.VersionsFiles++
				item.VersionsBytes += fi.Size()
				if fi.ModTime().Before(cutoff30d) {
					item.Prunable30dFiles++
					item.Prunable30dBytes += fi.Size()
				}
				return nil
			})
		}

		// Scan top-level and nested conflict files quickly without descending into .stversions twice
		_ = filepath.WalkDir(f.Path, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".stversions" || d.Name() == ".stfolder" || d.Type()&os.ModeSymlink != 0 {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.Contains(d.Name(), ".sync-conflict-") {
				if fi, fErr := d.Info(); fErr == nil {
					item.ConflictFiles++
					item.ConflictBytes += fi.Size()
				}
			}
			return nil
		})

		report.TotalVersionsBytes += item.VersionsBytes
		report.TotalConflictBytes += item.ConflictBytes
		report.Folders = append(report.Folders, item)
	}
	return report
}

// PruneOldVersions safely deletes archived files strictly inside `<folder>/.stversions`
// older than olderThanDays while never touching primary live files.
func PruneOldVersions(folders []FolderStorageInput, folderID string, olderThanDays int, dryRun bool, now time.Time) (PruneResult, error) {
	if olderThanDays < 1 {
		return PruneResult{}, fmt.Errorf("olderThanDays must be at least 1 (got %d)", olderThanDays)
	}

	res := PruneResult{
		DryRun:        dryRun,
		OlderThanDays: olderThanDays,
	}
	cutoff := now.Add(-time.Duration(olderThanDays) * 24 * time.Hour)

	for _, f := range folders {
		if folderID != "" && f.ID != folderID {
			continue
		}
		versionsRoot := filepath.Join(f.Path, ".stversions")
		vInfo, err := os.Lstat(versionsRoot)
		if err != nil || !vInfo.IsDir() || vInfo.Mode()&os.ModeSymlink != 0 {
			continue
		}

		touched := false
		var dirsToClean []string
		_ = filepath.WalkDir(versionsRoot, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if p != versionsRoot {
					dirsToClean = append(dirsToClean, p)
				}
				return nil
			}
			fi, fErr := d.Info()
			if fErr != nil || !fi.ModTime().Before(cutoff) {
				return nil
			}
			res.DeletedFiles++
			res.ReclaimedBytes += fi.Size()
			touched = true
			if !dryRun {
				_ = os.Remove(p)
			}
			return nil
		})

		if !dryRun && touched {
			// Remove any empty subdirectories inside .stversions bottom-up
			for i := len(dirsToClean) - 1; i >= 0; i-- {
				_ = os.Remove(dirsToClean[i])
			}
		}
		if touched {
			res.FoldersTouched = append(res.FoldersTouched, f.ID)
		}
	}
	return res, nil
}
