// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package versioner

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/fs"
	"github.com/syncthing/syncthing/lib/osutil"
)

const (
	maxCompareBytes = 256 << 10 // 256 KiB text diff cap
	maxDiffLines    = 400
)

var (
	ErrInvalidVersionPath = errors.New("invalid relative file path")
	ErrVersionSymlink     = errors.New("symlink traversal is not permitted")
	ErrVersionNotFound    = errors.New("versioned file not found")
)

// TimelineEntry represents one archived version flattened for chronological display.
type TimelineEntry struct {
	FilePath    string    `json:"filePath"`
	FileName    string    `json:"fileName"`
	Ext         string    `json:"ext"`
	VersionTime time.Time `json:"versionTime"`
	ModTime     time.Time `json:"modTime"`
	Size        int64     `json:"size"`
}

// DiffLine is a single line in a bounded unified-style comparison.
type DiffLine struct {
	Kind string `json:"kind"` // "ctx", "add", "del"
	Text string `json:"text"`
}

// CompareResult holds either a bounded UTF-8 text diff or binary metadata comparison.
type CompareResult struct {
	FilePath       string     `json:"filePath"`
	VersionTime    time.Time  `json:"versionTime"`
	IsText         bool       `json:"isText"`
	Reason         string     `json:"reason,omitempty"` // "binary", "too_large", "current_missing"
	CurrentMissing bool       `json:"currentMissing"`
	CurrentSize    int64      `json:"currentSize"`
	VersionSize    int64      `json:"versionSize"`
	SizeDelta      int64      `json:"sizeDelta"`
	CurrentModTime time.Time  `json:"currentModTime,omitempty"`
	VersionModTime time.Time  `json:"versionModTime,omitempty"`
	DiffLines      []DiffLine `json:"diffLines,omitempty"`
	Truncated      bool       `json:"truncated,omitempty"`
}

// BuildTimeline flattens a Versioner GetVersions map into descending chronological order
// with optional substring query and extension filter.
func BuildTimeline(versions map[string][]FileVersion, query, extFilter string, limit int) []TimelineEntry {
	if limit <= 0 {
		limit = 200
	} else if limit > 1000 {
		limit = 1000
	}
	q := strings.ToLower(strings.TrimSpace(query))
	extF := strings.ToLower(strings.TrimSpace(extFilter))
	if extF != "" && !strings.HasPrefix(extF, ".") {
		extF = "." + extF
	}

	out := make([]TimelineEntry, 0, len(versions))
	for filePath, list := range versions {
		normPath := filepath.ToSlash(filePath)
		if q != "" && !strings.Contains(strings.ToLower(normPath), q) {
			continue
		}
		ext := strings.ToLower(filepath.Ext(normPath))
		if extF != "" && ext != extF {
			continue
		}
		base := filepath.Base(normPath)
		for _, fv := range list {
			out = append(out, TimelineEntry{
				FilePath:    normPath,
				FileName:    base,
				Ext:         strings.TrimPrefix(ext, "."),
				VersionTime: fv.VersionTime,
				ModTime:     fv.ModTime,
				Size:        fv.Size,
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].VersionTime.Equal(out[j].VersionTime) {
			return out[i].VersionTime.After(out[j].VersionTime)
		}
		return out[i].FilePath < out[j].FilePath
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// CompareVersionWithCurrent safely compares an archived version inside .stversions
// against the current file on disk, enforcing containment and symlink checks.
func CompareVersionWithCurrent(folderCfg config.FolderConfiguration, relFilePath string, versionTime time.Time) (CompareResult, error) {
	relClean, err := validateRelativeVersionPath(relFilePath)
	if err != nil {
		return CompareResult{}, err
	}

	folderRoot := filepath.Clean(folderCfg.Path)
	stVersionsDir := resolveStVersionsDir(folderCfg, folderRoot)

	// Guard against symlink traversal in both live folder and .stversions.
	liveFS := fs.NewFilesystem(fs.FilesystemTypeBasic, folderRoot)
	if tErr := osutil.TraversesSymlink(liveFS, relClean); tErr != nil {
		if _, isSym := errors.AsType[*osutil.TraversesSymlinkError](tErr); isSym {
			return CompareResult{}, ErrVersionSymlink
		}
	}

	versionAbs, verInfo, err := locateVersionedFile(stVersionsDir, relClean, versionTime)
	if err != nil {
		return CompareResult{}, err
	}

	verFS := fs.NewFilesystem(fs.FilesystemTypeBasic, stVersionsDir)
	if relVer, rErr := filepath.Rel(stVersionsDir, versionAbs); rErr == nil {
		if tErr := osutil.TraversesSymlink(verFS, relVer); tErr != nil {
			if _, isSym := errors.AsType[*osutil.TraversesSymlinkError](tErr); isSym {
				return CompareResult{}, ErrVersionSymlink
			}
		}
	}

	res := CompareResult{
		FilePath:       filepath.ToSlash(relClean),
		VersionTime:    versionTime,
		VersionSize:    verInfo.Size(),
		VersionModTime: verInfo.ModTime(),
	}

	liveAbs := filepath.Join(folderRoot, relClean)
	liveInfo, liveErr := os.Lstat(liveAbs)
	if liveErr != nil {
		if os.IsNotExist(liveErr) {
			res.CurrentMissing = true
			res.Reason = "current_missing"
			res.SizeDelta = -res.VersionSize
			verData, isText, tooLarge, rErr := readBoundedText(versionAbs)
			if rErr == nil && isText && !tooLarge {
				res.IsText = true
				lines := splitNormalizedLines(verData)
				for _, l := range lines {
					if len(res.DiffLines) >= maxDiffLines {
						res.Truncated = true
						break
					}
					res.DiffLines = append(res.DiffLines, DiffLine{Kind: "del", Text: l})
				}
			}
			return res, nil
		}
		return CompareResult{}, liveErr
	}
	if liveInfo.Mode()&os.ModeSymlink != 0 || liveInfo.IsDir() {
		return CompareResult{}, ErrVersionSymlink
	}

	res.CurrentSize = liveInfo.Size()
	res.CurrentModTime = liveInfo.ModTime()
	res.SizeDelta = res.CurrentSize - res.VersionSize

	verData, verText, verTooLarge, err := readBoundedText(versionAbs)
	if err != nil {
		return CompareResult{}, err
	}
	curData, curText, curTooLarge, err := readBoundedText(liveAbs)
	if err != nil {
		return CompareResult{}, err
	}
	if verTooLarge || curTooLarge {
		res.IsText = false
		res.Reason = "too_large"
		return res, nil
	}
	if !verText || !curText {
		res.IsText = false
		res.Reason = "binary"
		return res, nil
	}

	res.IsText = true
	diff, trunc := computeBoundedLineDiff(splitNormalizedLines(verData), splitNormalizedLines(curData), maxDiffLines)
	res.DiffLines = diff
	res.Truncated = trunc
	return res, nil
}

func validateRelativeVersionPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrInvalidVersionPath
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) || filepath.IsAbs(trimmed) {
		return "", ErrInvalidVersionPath
	}
	slashed := strings.ReplaceAll(trimmed, `\`, "/")
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", ErrInvalidVersionPath
		}
	}
	cleaned := filepath.Clean(filepath.FromSlash(slashed))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", ErrInvalidVersionPath
	}
	return cleaned, nil
}

func resolveStVersionsDir(folderCfg config.FolderConfiguration, folderRoot string) string {
	fsPath := strings.TrimSpace(folderCfg.Versioning.FSPath)
	if fsPath != "" {
		if filepath.IsAbs(fsPath) {
			return filepath.Clean(fsPath)
		}
		return filepath.Clean(filepath.Join(folderRoot, fsPath))
	}
	if vp := strings.TrimSpace(folderCfg.Versioning.Params["versionsPath"]); vp != "" {
		if filepath.IsAbs(vp) {
			return filepath.Clean(vp)
		}
		return filepath.Clean(filepath.Join(folderRoot, vp))
	}
	return filepath.Join(folderRoot, DefaultPath)
}

func locateVersionedFile(stVersionsDir, relClean string, vt time.Time) (string, os.FileInfo, error) {
	candidates := []string{
		filepath.Join(stVersionsDir, TagFilename(relClean, vt.Local().Format(TimeFormat))),
		filepath.Join(stVersionsDir, TagFilename(relClean, vt.UTC().Format(TimeFormat))),
		filepath.Join(stVersionsDir, relClean), // Trashcan preserves original name
	}
	for _, c := range candidates {
		abs := filepath.Clean(c)
		if rel, err := filepath.Rel(stVersionsDir, abs); err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		info, err := os.Lstat(abs)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", nil, ErrVersionSymlink
		}
		if !info.IsDir() {
			return abs, info, nil
		}
	}
	return "", nil, ErrVersionNotFound
}

func readBoundedText(path string) (data string, isText bool, tooLarge bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, false, err
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxCompareBytes+1))
	if err != nil {
		return "", false, false, err
	}
	if len(buf) > maxCompareBytes {
		return "", false, true, nil
	}
	if bytes.IndexByte(buf, 0) >= 0 || !utf8.Valid(buf) {
		return "", false, false, nil
	}
	return string(buf), true, false, nil
}

func splitNormalizedLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func computeBoundedLineDiff(oldLines, newLines []string, maxOut int) ([]DiffLine, bool) {
	// Cap DP matrix for very large line counts to stay fast & bounded.
	const maxMatrixLines = 250
	if len(oldLines) > maxMatrixLines || len(newLines) > maxMatrixLines {
		out := make([]DiffLine, 0, maxOut)
		for _, l := range oldLines {
			if len(out) >= maxOut {
				return out, true
			}
			out = append(out, DiffLine{Kind: "del", Text: l})
		}
		for _, l := range newLines {
			if len(out) >= maxOut {
				return out, true
			}
			out = append(out, DiffLine{Kind: "add", Text: l})
		}
		return out, false
	}

	n, m := len(oldLines), len(newLines)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]DiffLine, 0, n+m)
	i, j := 0, 0
	for i < n || j < m {
		if len(out) >= maxOut {
			return out, true
		}
		if i < n && j < m && oldLines[i] == newLines[j] {
			out = append(out, DiffLine{Kind: "ctx", Text: oldLines[i]})
			i++
			j++
		} else if j < m && (i == n || dp[i][j+1] >= dp[i+1][j]) {
			out = append(out, DiffLine{Kind: "add", Text: newLines[j]})
			j++
		} else {
			out = append(out, DiffLine{Kind: "del", Text: oldLines[i]})
			i++
		}
	}
	return out, false
}
