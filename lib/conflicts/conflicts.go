// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package conflicts

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/fs"
	"github.com/syncthing/syncthing/lib/osutil"
)

const MaxScanItems = 500

var (
	ErrFolderNotFound = errors.New("folder not found")
	ErrNotFound       = errors.New("conflict file not found")
	ErrInvalidRequest = errors.New("invalid conflict resolution request")
	conflictSuffixRe  = regexp.MustCompile(`^(.*)\.sync-conflict-(\d{8}-\d{6})-([A-Za-z0-9]+)(.*)$`)
)

// Item describes a Syncthing conflict file and its paired original file metadata.
type Item struct {
	FolderID        string    `json:"folderID"`
	FolderLabel     string    `json:"folderLabel"`
	ConflictPath    string    `json:"conflictPath"`
	OriginalPath    string    `json:"originalPath"`
	ConflictDevice  string    `json:"conflictDevice,omitempty"`
	ConflictSize    int64     `json:"conflictSize"`
	ConflictModTime time.Time `json:"conflictModTime"`
	OriginalExists  bool      `json:"originalExists"`
	OriginalSize    int64     `json:"originalSize"`
	OriginalModTime time.Time `json:"originalModTime,omitzero"`
	NewerIsConflict bool      `json:"newerIsConflict"`
}

// ScanResult contains discovered conflict items and whether scanning stopped at MaxScanItems.
type ScanResult struct {
	Conflicts []Item `json:"conflicts"`
	Truncated bool   `json:"truncated"`
}

// ResolveRequest defines an action on a specific conflict file within a configured folder.
type ResolveRequest struct {
	FolderID     string `json:"folderID"`
	ConflictPath string `json:"conflictPath"`
	Action       string `json:"action"` // "delete_conflict" or "keep_conflict"
}

// ResolveResult summarizes a completed conflict resolution.
type ResolveResult struct {
	OK           bool   `json:"ok"`
	Action       string `json:"action"`
	FolderID     string `json:"folderID"`
	ConflictPath string `json:"conflictPath"`
	OriginalPath string `json:"originalPath"`
}

// InferOriginal parses a Syncthing conflict relative path into its original relative path and short device tag.
func InferOriginal(conflictRel string) (originalRel, deviceShort string, ok bool) {
	base := filepath.Base(conflictRel)
	dir := filepath.Dir(conflictRel)
	m := conflictSuffixRe.FindStringSubmatch(base)
	if len(m) != 5 {
		if idx := strings.Index(base, ".sync-conflict-"); idx > 0 {
			origBase := base[:idx] + filepath.Ext(base)
			if dir == "." {
				return origBase, "", true
			}
			return filepath.Join(dir, origBase), "", true
		}
		return "", "", false
	}
	origBase := m[1] + m[4]
	if origBase == "" {
		return "", "", false
	}
	if dir == "." {
		return origBase, m[3], true
	}
	return filepath.Join(dir, origBase), m[3], true
}

// Scan walks configured folders (or a single filterFolder) for regular `.sync-conflict-` files.
func Scan(ctx context.Context, folders map[string]config.FolderConfiguration, filterFolder string) (ScanResult, error) {
	targetFolders := folders
	if filterFolder != "" {
		f, ok := folders[filterFolder]
		if !ok {
			return ScanResult{}, fmt.Errorf("%w: %q", ErrFolderNotFound, filterFolder)
		}
		targetFolders = map[string]config.FolderConfiguration{filterFolder: f}
	}

	items := make([]Item, 0)
	truncated := false
	errStop := errors.New("conflict scan limit reached")

	folderIDs := make([]string, 0, len(targetFolders))
	for id := range targetFolders {
		folderIDs = append(folderIDs, id)
	}
	sort.Strings(folderIDs)

	for _, id := range folderIDs {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		fCfg := targetFolders[id]
		if fCfg.Path == "" {
			continue
		}
		folderFS := fCfg.Filesystem()
		if folderFS == nil {
			continue
		}

		label := fCfg.Label
		if label == "" {
			label = fCfg.ID
		}

		walkErr := folderFS.Walk(".", func(relPath string, info fs.FileInfo, err error) error {
			if ctx != nil && ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return nil
			}
			name := filepath.Base(relPath)
			if info.IsDir() {
				if relPath != "." && (name == ".stversions" || name == ".stfolder" || name == ".git") {
					return fs.SkipDir
				}
				return nil
			}
			if info.IsSymlink() || !strings.Contains(name, ".sync-conflict-") {
				return nil
			}
			origPath, devShort, ok := InferOriginal(relPath)
			if !ok {
				return nil
			}

			item := Item{
				FolderID:        fCfg.ID,
				FolderLabel:     label,
				ConflictPath:    filepath.ToSlash(relPath),
				OriginalPath:    filepath.ToSlash(origPath),
				ConflictDevice:  devShort,
				ConflictSize:    info.Size(),
				ConflictModTime: info.ModTime().UTC(),
			}
			if origInfo, err := folderFS.Stat(origPath); err == nil && !origInfo.IsDir() {
				item.OriginalExists = true
				item.OriginalSize = origInfo.Size()
				item.OriginalModTime = origInfo.ModTime().UTC()
				item.NewerIsConflict = item.ConflictModTime.After(item.OriginalModTime)
			} else {
				item.NewerIsConflict = true
			}

			items = append(items, item)
			if len(items) >= MaxScanItems {
				truncated = true
				return errStop
			}
			return nil
		})
		if errors.Is(walkErr, errStop) {
			break
		}
	}

	return ScanResult{
		Conflicts: items,
		Truncated: truncated,
	}, nil
}

// Resolve deletes a conflict file or promotes it safely over the paired original file.
func Resolve(fCfg config.FolderConfiguration, req ResolveRequest) (ResolveResult, error) {
	cleanConflict := filepath.Clean(filepath.FromSlash(strings.TrimSpace(req.ConflictPath)))
	if cleanConflict == "" || cleanConflict == "." || !filepath.IsLocal(cleanConflict) || !strings.Contains(filepath.Base(cleanConflict), ".sync-conflict-") {
		return ResolveResult{}, fmt.Errorf("%w: invalid conflict file path", ErrInvalidRequest)
	}

	origPath, _, ok := InferOriginal(cleanConflict)
	if !ok || !filepath.IsLocal(origPath) {
		return ResolveResult{}, fmt.Errorf("%w: could not resolve original target path", ErrInvalidRequest)
	}

	folderFS := fCfg.Filesystem()
	if folderFS == nil {
		return ResolveResult{}, fmt.Errorf("%w: folder filesystem unavailable", ErrInvalidRequest)
	}
	if err := osutil.TraversesSymlink(folderFS, filepath.Dir(cleanConflict)); err != nil {
		return ResolveResult{}, fmt.Errorf("%w: conflict path traverses a symlink: %v", ErrInvalidRequest, err)
	}
	if err := osutil.TraversesSymlink(folderFS, filepath.Dir(origPath)); err != nil {
		return ResolveResult{}, fmt.Errorf("%w: original path traverses a symlink: %v", ErrInvalidRequest, err)
	}
	info, err := folderFS.Lstat(cleanConflict)
	if err != nil {
		return ResolveResult{}, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	if info.IsDir() || info.IsSymlink() {
		return ResolveResult{}, fmt.Errorf("%w: conflict path must be a regular file", ErrInvalidRequest)
	}

	switch req.Action {
	case "delete_conflict":
		if err := folderFS.Remove(cleanConflict); err != nil {
			return ResolveResult{}, err
		}
	case "keep_conflict":
		if err := replaceOriginalWithConflict(folderFS, cleanConflict, origPath); err != nil {
			return ResolveResult{}, err
		}
	default:
		return ResolveResult{}, fmt.Errorf("%w: unsupported action %q", ErrInvalidRequest, req.Action)
	}

	return ResolveResult{
		OK:           true,
		Action:       req.Action,
		FolderID:     fCfg.ID,
		ConflictPath: filepath.ToSlash(cleanConflict),
		OriginalPath: filepath.ToSlash(origPath),
	}, nil
}

func replaceOriginalWithConflict(folderFS fs.Filesystem, conflictPath, origPath string) error {
	var backupOrig string
	if origInfo, err := folderFS.Lstat(origPath); err == nil {
		if origInfo.IsDir() || origInfo.IsSymlink() {
			return fmt.Errorf("%w: original target must be a regular file", ErrInvalidRequest)
		}
		backupOrig = fmt.Sprintf("%s.syncds-swap-%d", origPath, time.Now().UnixNano())
		if err := folderFS.Rename(origPath, backupOrig); err != nil {
			return err
		}
	}
	if err := folderFS.Rename(conflictPath, origPath); err != nil {
		if backupOrig != "" {
			_ = folderFS.Rename(backupOrig, origPath)
		}
		return err
	}
	if backupOrig != "" {
		_ = folderFS.Remove(backupOrig)
	}
	return nil
}
