// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/fs"
)

const maxConflictScanItems = 500

var conflictSuffixExpr = regexp.MustCompile(`^(.*)\.sync-conflict-(\d{8}-\d{6})-([A-Za-z0-9]+)(.*)$`)

// ConflictItem describes a Syncthing conflict file and its paired original file metadata.
type ConflictItem struct {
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

type conflictResolveRequest struct {
	FolderID     string `json:"folderID"`
	ConflictPath string `json:"conflictPath"`
	Action       string `json:"action"` // "delete_conflict" or "keep_conflict"
}

func inferOriginalFromConflict(conflictRel string) (originalRel, deviceShort string, ok bool) {
	base := filepath.Base(conflictRel)
	dir := filepath.Dir(conflictRel)
	m := conflictSuffixExpr.FindStringSubmatch(base)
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

func (s *service) getSystemConflicts(w http.ResponseWriter, r *http.Request) {
	filterFolder := strings.TrimSpace(r.URL.Query().Get("folder"))
	folders := s.cfg.Folders()
	if filterFolder != "" {
		f, ok := folders[filterFolder]
		if !ok {
			writeJSONError(w, http.StatusNotFound, fmt.Errorf("folder %q not found", filterFolder))
			return
		}
		folders = map[string]config.FolderConfiguration{filterFolder: f}
	}

	items := make([]ConflictItem, 0)
	truncated := false
	errStop := errors.New("conflict scan limit reached")

	folderIDs := make([]string, 0, len(folders))
	for id := range folders {
		folderIDs = append(folderIDs, id)
	}
	sort.Strings(folderIDs)

	for _, id := range folderIDs {
		if r.Context().Err() != nil {
			break
		}
		fCfg := folders[id]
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
			if r.Context().Err() != nil {
				return r.Context().Err()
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
			origPath, devShort, ok := inferOriginalFromConflict(relPath)
			if !ok {
				return nil
			}

			item := ConflictItem{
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
			if len(items) >= maxConflictScanItems {
				truncated = true
				return errStop
			}
			return nil
		})
		if errors.Is(walkErr, errStop) {
			break
		}
	}

	sendJSON(w, map[string]any{
		"conflicts": items,
		"truncated": truncated,
	})
}

func (s *service) postSystemConflictsResolve(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req conflictResolveRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	fCfg, ok := s.cfg.Folder(req.FolderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Errorf("folder %q not found", req.FolderID))
		return
	}
	cleanConflict := filepath.Clean(filepath.FromSlash(strings.TrimSpace(req.ConflictPath)))
	if cleanConflict == "" || cleanConflict == "." || !filepath.IsLocal(cleanConflict) || !strings.Contains(filepath.Base(cleanConflict), ".sync-conflict-") {
		writeJSONError(w, http.StatusBadRequest, errors.New("invalid conflict file path"))
		return
	}

	origPath, _, ok := inferOriginalFromConflict(cleanConflict)
	if !ok || !filepath.IsLocal(origPath) {
		writeJSONError(w, http.StatusBadRequest, errors.New("could not resolve original target path"))
		return
	}

	folderFS := fCfg.Filesystem()
	info, err := folderFS.Lstat(cleanConflict)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err)
		return
	}
	if info.IsDir() || info.IsSymlink() {
		writeJSONError(w, http.StatusBadRequest, errors.New("conflict path must be a regular file"))
		return
	}

	switch req.Action {
	case "delete_conflict":
		if err := folderFS.Remove(cleanConflict); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
	case "keep_conflict":
		if err := replaceOriginalWithConflict(folderFS, cleanConflict, origPath); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
	default:
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("unsupported action %q", req.Action))
		return
	}

	if s.model != nil {
		subDir := filepath.Dir(origPath)
		if subDir == "." {
			_ = s.model.ScanFolderSubdirs(req.FolderID, nil)
		} else {
			_ = s.model.ScanFolderSubdirs(req.FolderID, []string{subDir})
		}
	}

	sendJSON(w, map[string]any{
		"ok":           true,
		"action":       req.Action,
		"folderID":     req.FolderID,
		"conflictPath": filepath.ToSlash(cleanConflict),
		"originalPath": filepath.ToSlash(origPath),
	})
}

func replaceOriginalWithConflict(folderFS fs.Filesystem, conflictPath, origPath string) error {
	var backupOrig string
	if _, err := folderFS.Lstat(origPath); err == nil {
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
