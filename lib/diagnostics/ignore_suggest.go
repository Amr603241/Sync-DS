// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	stfs "github.com/syncthing/syncthing/lib/fs"
	"github.com/syncthing/syncthing/lib/osutil"
)

const (
	defaultInspectMaxDuration = 1500 * time.Millisecond
	defaultInspectMaxEntries  = 25000
)

// IgnoreSuggestion describes a recommended .stignore pattern detected during folder preview.
type IgnoreSuggestion struct {
	Pattern        string `json:"pattern"`
	Category       string `json:"category"`
	Description    string `json:"description"`
	MatchCount     int    `json:"matchCount"`
	EstimatedBytes int64  `json:"estimatedBytes"`
}

// FolderInspectResult summarizes folder size, file counts, storage hardware, and ignore hints.
type FolderInspectResult struct {
	Path             string              `json:"path"`
	Exists           bool                `json:"exists"`
	IsDir            bool                `json:"isDir"`
	TotalBytes       int64               `json:"totalBytes"`
	FileCount        int                 `json:"fileCount"`
	DirCount         int                 `json:"dirCount"`
	Truncated        bool                `json:"truncated"`
	ElapsedMs        int64               `json:"elapsedMs"`
	StorageClass     osutil.StorageClass `json:"storageClass"`
	SuggestedIgnores []IgnoreSuggestion  `json:"suggestedIgnores"`
}

type ignoreDirRule struct {
	dirName     string
	pattern     string
	category    string
	description string
}

var heavyDirRules = map[string]ignoreDirRule{
	"node_modules": {dirName: "node_modules", pattern: "/node_modules", category: "dependencies", description: "Node.js dependency cache"},
	".git":         {dirName: ".git", pattern: "/.git", category: "vcs", description: "Git repository metadata"},
	"__pycache__":  {dirName: "__pycache__", pattern: "**/__pycache__", category: "cache", description: "Python bytecode cache"},
	".venv":        {dirName: ".venv", pattern: "/.venv", category: "dependencies", description: "Python virtual environment"},
	".vs":          {dirName: ".vs", pattern: "/.vs", category: "cache", description: "Visual Studio workspace cache"},
}

type ignoreFileRule struct {
	pattern     string
	category    string
	description string
	match       func(lowerBase string) bool
}

var transientFileRules = []ignoreFileRule{
	{
		pattern:     "*.tmp",
		category:    "temp",
		description: "Temporary files",
		match:       func(b string) bool { return strings.HasSuffix(b, ".tmp") },
	},
	{
		pattern:     "~$*",
		category:    "temp",
		description: "Microsoft Office lock & recovery temp files",
		match:       func(b string) bool { return strings.HasPrefix(b, "~$") },
	},
	{
		pattern:     "Thumbs.db",
		category:    "os-junk",
		description: "Windows Explorer thumbnail database",
		match:       func(b string) bool { return b == "thumbs.db" },
	},
	{
		pattern:     ".DS_Store",
		category:    "os-junk",
		description: "macOS Finder directory metadata",
		match:       func(b string) bool { return b == ".ds_store" },
	},
	{
		pattern:     "*.vhdx",
		category:    "vm-image",
		description: "Large virtual disk images",
		match:       func(b string) bool { return strings.HasSuffix(b, ".vhdx") || strings.HasSuffix(b, ".vmdk") },
	},
	{
		pattern:     "*.iso",
		category:    "media-image",
		description: "Large optical disk images",
		match:       func(b string) bool { return strings.HasSuffix(b, ".iso") },
	},
	{
		pattern:     "*.crdownload",
		category:    "temp",
		description: "Incomplete browser download files",
		match:       func(b string) bool { return strings.HasSuffix(b, ".crdownload") || strings.HasSuffix(b, ".part") },
	},
}

// InspectFolderForSetup performs a time- and entry-bounded preview scan of rootPath
// to estimate size, classify underlying storage, and recommend smart .stignore rules.
func InspectFolderForSetup(ctx context.Context, rootPath string, maxDuration time.Duration, maxEntries int) (FolderInspectResult, error) {
	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return FolderInspectResult{}, errors.New("folder path is required")
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, `//`) {
		return FolderInspectResult{}, errors.New("network UNC paths are not permitted in setup inspector")
	}
	cleanRoot := filepath.Clean(trimmed)
	absRoot, err := filepath.Abs(cleanRoot)
	if err != nil {
		return FolderInspectResult{}, err
	}
	vol := filepath.VolumeName(absRoot) + string(filepath.Separator)
	if rel, rErr := filepath.Rel(vol, absRoot); rErr == nil && rel != "." {
		rootFS := stfs.NewFilesystem(stfs.FilesystemTypeBasic, vol)
		if tErr := osutil.TraversesSymlink(rootFS, rel); tErr != nil {
			if _, isSym := errors.AsType[*osutil.TraversesSymlinkError](tErr); isSym {
				return FolderInspectResult{}, errors.New("symlink folder paths are rejected for safety")
			}
		}
	}

	if maxDuration <= 0 || maxDuration > 5*time.Second {
		maxDuration = defaultInspectMaxDuration
	}
	if maxEntries <= 0 || maxEntries > 100000 {
		maxEntries = defaultInspectMaxEntries
	}

	res := FolderInspectResult{
		Path:         absRoot,
		StorageClass: osutil.DetectStorageClass(absRoot),
	}

	statInfo, statErr := os.Lstat(absRoot)
	if statErr != nil {
		return res, nil
	}
	res.Exists = true
	res.IsDir = statInfo.IsDir()
	if !res.IsDir {
		res.TotalBytes = statInfo.Size()
		return res, nil
	}

	start := time.Now()
	entries := 0
	accum := make(map[string]*IgnoreSuggestion)
	addSuggestion := func(pattern, category, desc string, sz int64) {
		s, ok := accum[pattern]
		if !ok {
			s = &IgnoreSuggestion{
				Pattern:     pattern,
				Category:    category,
				Description: desc,
			}
			accum[pattern] = s
		}
		s.MatchCount++
		s.EstimatedBytes += sz
	}

	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if ctx != nil && ctx.Err() != nil {
			res.Truncated = true
			return filepath.SkipAll
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path != absRoot {
			entries++
			if entries > maxEntries || time.Since(start) >= maxDuration {
				res.Truncated = true
				return filepath.SkipAll
			}
		}

		if d.IsDir() {
			if path != absRoot {
				res.DirCount++
			}
			return nil
		}

		res.FileCount++
		fi, iErr := d.Info()
		var sz int64
		if iErr == nil {
			sz = fi.Size()
			res.TotalBytes += sz
		}

		rel, _ := filepath.Rel(absRoot, path)
		relSlash := filepath.ToSlash(rel)
		segments := strings.Split(relSlash, "/")
		for _, seg := range segments[:max(0, len(segments)-1)] {
			if rule, ok := heavyDirRules[strings.ToLower(seg)]; ok {
				addSuggestion(rule.pattern, rule.category, rule.description, sz)
				break
			}
		}

		baseLower := strings.ToLower(d.Name())
		for _, r := range transientFileRules {
			if r.match(baseLower) {
				addSuggestion(r.pattern, r.category, r.description, sz)
				break
			}
		}
		return nil
	})

	res.ElapsedMs = time.Since(start).Milliseconds()
	suggestions := make([]IgnoreSuggestion, 0, len(accum))
	for _, s := range accum {
		suggestions = append(suggestions, *s)
	}
	sort.Slice(suggestions, func(i, j int) bool {
		if suggestions[i].EstimatedBytes != suggestions[j].EstimatedBytes {
			return suggestions[i].EstimatedBytes > suggestions[j].EstimatedBytes
		}
		return suggestions[i].Pattern < suggestions[j].Pattern
	})
	res.SuggestedIgnores = suggestions
	return res, nil
}
