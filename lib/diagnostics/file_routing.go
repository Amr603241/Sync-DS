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
)

// ArchiveResult summarizes the outcome of archiving old folder files.
type ArchiveResult struct {
	ArchivedFiles   int    `json:"archivedFiles"`
	ArchivedBytes   int64  `json:"archivedBytes"`
	ArchiveDir      string `json:"archiveDir"`
	SkippedSymlinks int    `json:"skippedSymlinks"`
}

func isProtectedSyncThingEntry(name string) bool {
	switch name {
	case ".stfolder", ".stversions", ".starchive", ".stignore":
		return true
	default:
		return false
	}
}

func validateFolderRoot(root string) (string, error) {
	clean := filepath.Clean(root)
	if clean == "" || clean == "." {
		return "", fmt.Errorf("folder path is required")
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("folder root must not be a symlink")
	}
	if !info.IsDir() {
		return "", fmt.Errorf("folder path is not a directory")
	}
	return clean, nil
}

// CountOversizedFiles counts regular files in root strictly larger than maxSizeMB MiB.
func CountOversizedFiles(root string, maxSizeMB int) int {
	if maxSizeMB <= 0 {
		return 0
	}
	cleanRoot, err := validateFolderRoot(root)
	if err != nil {
		return 0
	}
	threshold := int64(maxSizeMB) << 20
	count := 0
	_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == cleanRoot {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isProtectedSyncThingEntry(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Size() > threshold {
			count++
		}
		return nil
	})
	return count
}

// ArchiveOldFolderFiles safely moves files older than olderThanDays into .starchive/<YYYY-MM-DD>/
// without deleting them permanently, skipping Syncthing internal metadata and symlinks.
func ArchiveOldFolderFiles(root string, olderThanDays int, now time.Time) (ArchiveResult, error) {
	if olderThanDays <= 0 {
		return ArchiveResult{}, fmt.Errorf("olderThanDays must be positive")
	}
	cleanRoot, err := validateFolderRoot(root)
	if err != nil {
		return ArchiveResult{}, err
	}
	if now.IsZero() {
		now = time.Now()
	}

	cutoff := now.Add(-time.Duration(olderThanDays) * 24 * time.Hour)
	dateBucket := now.UTC().Format("2006-01-02")
	archiveRoot := filepath.Join(cleanRoot, ".starchive", dateBucket)
	res := ArchiveResult{ArchiveDir: archiveRoot}

	err = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == cleanRoot {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			res.SkippedSymlinks++
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isProtectedSyncThingEntry(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		rel, err := filepath.Rel(cleanRoot, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("invalid relative path %q", rel)
		}
		dest := filepath.Join(archiveRoot, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.Rename(path, dest); err != nil {
			return err
		}
		res.ArchivedFiles++
		res.ArchivedBytes += info.Size()
		return nil
	})
	if err != nil {
		return res, err
	}
	return res, nil
}
