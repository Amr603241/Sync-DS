// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/syncthing/syncthing/lib/osutil"
)

const (
	suggestFolderMaxRunes = 64
	suggestFolderFallback = "Sync-Folder"
	suggestFolderDirName  = "SyncDS-Folders"
)

// suggestPathBaseDir returns the OS default parent for new folders
// (C:\SyncDS-Folders on Windows, ~/SyncDS-Folders elsewhere). Overridable in tests.
var suggestPathBaseDir = func() string {
	if runtime.GOOS == "windows" {
		drive := strings.TrimSpace(os.Getenv("SystemDrive"))
		if len(drive) != 2 || drive[1] != ':' {
			drive = "C:"
		}
		return drive + `\` + suggestFolderDirName
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "/tmp"
	}
	return filepath.Join(home, suggestFolderDirName)
}

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// sanitizeSuggestedFolderName converts a user label into a single safe path
// component. Traversal (".."), separators, and UNC prefixes are rejected outright;
// reserved/control characters are stripped.
func sanitizeSuggestedFolderName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") {
		return "", errors.New("UNC paths are not allowed")
	}
	if strings.HasPrefix(trimmed, "..") || (trimmed != "" && strings.Trim(trimmed, ".") == "") {
		return "", errors.New("path traversal is not allowed")
	}
	if strings.ContainsAny(trimmed, `/\`) {
		return "", errors.New("folder name cannot contain path separators")
	}

	var b strings.Builder
	for _, r := range trimmed {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
			continue
		}
		b.WriteRune(r)
	}
	name := strings.Trim(b.String(), " .")
	if utf8.RuneCountInString(name) > suggestFolderMaxRunes {
		name = strings.TrimRight(string([]rune(name)[:suggestFolderMaxRunes]), " .")
	}
	if name == "" {
		return suggestFolderFallback, nil
	}
	stem := name
	if i := strings.IndexByte(stem, '.'); i > 0 {
		stem = stem[:i]
	}
	if windowsReservedNames[strings.ToUpper(stem)] {
		name += "_"
	}
	return name, nil
}

func (s *service) getSyncDSFSSuggestPath(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	rawName := r.URL.Query().Get("name")
	safeName, err := sanitizeSuggestedFolderName(rawName)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	base := filepath.Clean(suggestPathBaseDir())
	configured := make(map[string]bool)
	if s.cfg != nil {
		for _, f := range s.cfg.Folders() {
			if p, pErr := filepath.Abs(filepath.Clean(f.Path)); pErr == nil {
				configured[strings.ToLower(p)] = true
			}
		}
	}

	candidateName := safeName
	candidate := filepath.Join(base, candidateName)
	for i := 2; i <= 50; i++ {
		_, statErr := os.Lstat(candidate)
		if os.IsNotExist(statErr) && !configured[strings.ToLower(candidate)] {
			break
		}
		candidateName = fmt.Sprintf("%s-%d", safeName, i)
		candidate = filepath.Join(base, candidateName)
	}

	// Containment double-check: the result must remain a direct child of base.
	if filepath.Dir(candidate) != base {
		writeJSONError(w, http.StatusBadRequest, errors.New("suggested path escaped base directory"))
		return
	}

	sendJSON(w, map[string]any{
		"name":         rawName,
		"safeName":     candidateName,
		"path":         candidate,
		"baseDir":      base,
		"storageClass": string(osutil.DetectStorageClass(nearestExistingAncestor(candidate))),
	})
}

func nearestExistingAncestor(p string) string {
	cur := p
	for range 64 {
		if st, err := os.Stat(cur); err == nil && st.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		cur = parent
	}
	return cur
}
