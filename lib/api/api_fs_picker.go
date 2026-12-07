// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/diagnostics"
	stfs "github.com/syncthing/syncthing/lib/fs"
	"github.com/syncthing/syncthing/lib/osutil"
)

type fsBookmark struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type fsDirEntry struct {
	Name              string `json:"name"`
	Path              string `json:"path"`
	AlreadyConfigured bool   `json:"alreadyConfigured"`
}

type fsInspectRequest struct {
	Path      string `json:"path"`
	MaxScanMs int    `json:"maxScanMs,omitempty"`
}

func (s *service) getSyncDSFSBrowse(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required to browse host filesystem"))
		return
	}

	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	roots := listHostFSRoots()
	bookmarks := listHostBookmarks()

	if rawPath == "" {
		sendJSON(w, map[string]any{
			"currentPath": "",
			"parentPath":  "",
			"roots":       roots,
			"bookmarks":   bookmarks,
			"entries":     []fsDirEntry{},
		})
		return
	}

	if strings.HasPrefix(rawPath, `\\`) || strings.HasPrefix(rawPath, `//`) {
		writeJSONError(w, http.StatusBadRequest, errors.New("UNC paths are rejected; map drive locally or select drive root"))
		return
	}

	cleanPath := filepath.Clean(rawPath)
	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	vol := filepath.VolumeName(absPath) + string(filepath.Separator)
	if rel, rErr := filepath.Rel(vol, absPath); rErr == nil && rel != "." {
		rootFS := stfs.NewFilesystem(stfs.FilesystemTypeBasic, vol)
		if tErr := osutil.TraversesSymlink(rootFS, rel); tErr != nil {
			if _, isSym := errors.AsType[*osutil.TraversesSymlinkError](tErr); isSym {
				writeJSONError(w, http.StatusForbidden, errors.New("symlink paths cannot be browsed"))
				return
			}
		}
	}

	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		writeJSONError(w, http.StatusBadRequest, errors.New("path does not exist or is not a directory"))
		return
	}

	configuredSet := make(map[string]bool)
	if s.cfg != nil {
		for _, f := range s.cfg.Folders() {
			if fp, fErr := filepath.Abs(filepath.Clean(f.Path)); fErr == nil {
				configuredSet[strings.ToLower(fp)] = true
			}
		}
	}

	dirEntries, err := os.ReadDir(absPath)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err)
		return
	}

	entries := make([]fsDirEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		if !de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := de.Name()
		if runtime.GOOS == "windows" && (strings.EqualFold(name, "$Recycle.Bin") || strings.EqualFold(name, "System Volume Information")) {
			continue
		}
		full := filepath.Join(absPath, name)
		entries = append(entries, fsDirEntry{
			Name:              name,
			Path:              full,
			AlreadyConfigured: configuredSet[strings.ToLower(full)],
		})
		if len(entries) >= 500 {
			break
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}

	sendJSON(w, map[string]any{
		"currentPath":  absPath,
		"parentPath":   parent,
		"storageClass": osutil.DetectStorageClass(absPath),
		"roots":        roots,
		"bookmarks":    bookmarks,
		"entries":      entries,
	})
}

func (s *service) postSyncDSFSInspect(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req fsInspectRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	maxDur := 1500 * time.Millisecond
	if req.MaxScanMs > 0 && req.MaxScanMs <= 5000 {
		maxDur = time.Duration(req.MaxScanMs) * time.Millisecond
	}

	res, err := diagnostics.InspectFolderForSetup(r.Context(), req.Path, maxDur, 25000)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	sendJSON(w, res)
}

func listHostFSRoots() []fsBookmark {
	if runtime.GOOS == "windows" {
		var roots []fsBookmark
		for drive := 'A'; drive <= 'Z'; drive++ {
			root := string(drive) + `:\`
			if st, err := os.Stat(root); err == nil && st.IsDir() {
				roots = append(roots, fsBookmark{
					Name: string(drive) + ":",
					Path: root,
					Kind: string(osutil.DetectStorageClass(root)),
				})
			}
		}
		return roots
	}
	return []fsBookmark{{Name: "/", Path: "/", Kind: "root"}}
}

func listHostBookmarks() []fsBookmark {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	candidates := []struct {
		name string
		path string
		kind string
	}{
		{"Home", home, "home"},
		{"Desktop", filepath.Join(home, "Desktop"), "desktop"},
		{"Documents", filepath.Join(home, "Documents"), "documents"},
		{"Downloads", filepath.Join(home, "Downloads"), "downloads"},
	}
	var out []fsBookmark
	for _, c := range candidates {
		if st, err := os.Stat(c.path); err == nil && st.IsDir() {
			out = append(out, fsBookmark{
				Name: c.name,
				Path: c.path,
				Kind: c.kind,
			})
		}
	}
	return out
}
