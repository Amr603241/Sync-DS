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
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

var stVersionSuffixRe = regexp.MustCompile(`~\d{8}-\d{6}(\.[^.]+)?$`)

type stVersionEntry struct {
	VersionFile  string `json:"versionFile"`
	RelativePath string `json:"relativePath"`
	Size         int64  `json:"size"`
	ModTime      string `json:"modTime"`
}

func (s *service) getSyncDSFSStream(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	folderID := r.URL.Query().Get("folder")
	relPath := r.URL.Query().Get("path")
	filePath, info, err := s.resolveSharedFolderFile(folderID, relPath)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err)
		return
	}
	f, err := os.Open(filePath)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err)
		return
	}
	defer f.Close()

	ctype := mime.TypeByExtension(filepath.Ext(filePath))
	if ctype == "" {
		buf := make([]byte, 512)
		n, _ := f.Read(buf)
		_, _ = f.Seek(0, io.SeekStart)
		ctype = http.DetectContentType(buf[:n])
	}
	base := filepath.Base(filePath)
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", base))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, base, info.ModTime(), f)
}

func stripStVersionTimestamp(rel string) string {
	loc := stVersionSuffixRe.FindStringSubmatchIndex(rel)
	if loc == nil {
		return rel
	}
	ext := ""
	if loc[2] >= 0 && loc[3] > loc[2] {
		ext = rel[loc[2]:loc[3]]
	}
	return rel[:loc[0]] + ext
}

func (s *service) getSyncDSVersionsList(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	folderID := strings.TrimSpace(r.URL.Query().Get("folder"))
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	fcfg, ok := s.cfg.Folder(folderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}

	versionsRoot := filepath.Join(fcfg.Path, ".stversions")
	entries := make([]stVersionEntry, 0)
	if info, err := os.Stat(versionsRoot); err == nil && info.IsDir() {
		_ = filepath.WalkDir(versionsRoot, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(versionsRoot, p)
			if err != nil {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			restoredRel := stripStVersionTimestamp(relSlash)
			if query != "" && !strings.Contains(strings.ToLower(restoredRel), query) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			entries = append(entries, stVersionEntry{
				VersionFile:  relSlash,
				RelativePath: restoredRel,
				Size:         fi.Size(),
				ModTime:      fi.ModTime().UTC().Format(time.RFC3339),
			})
			if len(entries) >= 200 {
				return io.EOF
			}
			return nil
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].ModTime > entries[j].ModTime
	})
	sendJSON(w, map[string]any{
		"folderID": folderID,
		"versions": entries,
	})
}

func (s *service) postSyncDSVersionsRestore(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req struct {
		FolderID    string `json:"folderID"`
		VersionFile string `json:"versionFile"`
		TargetPath  string `json:"targetPath,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	fcfg, ok := s.cfg.Folder(strings.TrimSpace(req.FolderID))
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}
	verCleaned := filepath.Clean(filepath.FromSlash(strings.TrimSpace(req.VersionFile)))
	if filepath.IsAbs(verCleaned) || verCleaned == "." || verCleaned == ".." || strings.HasPrefix(verCleaned, ".."+string(os.PathSeparator)) {
		writeJSONError(w, http.StatusBadRequest, errors.New("invalid versionFile"))
		return
	}

	versionsRoot, _ := filepath.Abs(filepath.Join(fcfg.Path, ".stversions"))
	srcAbs := filepath.Join(versionsRoot, verCleaned)
	relSrc, err := filepath.Rel(versionsRoot, srcAbs)
	if err != nil || relSrc == "." || strings.HasPrefix(relSrc, "..") {
		writeJSONError(w, http.StatusForbidden, errors.New("path traversal blocked"))
		return
	}

	targetRel := strings.TrimSpace(req.TargetPath)
	if targetRel == "" {
		targetRel = stripStVersionTimestamp(filepath.ToSlash(relSrc))
	}
	targetCleaned := filepath.Clean(filepath.FromSlash(targetRel))
	if filepath.IsAbs(targetCleaned) || targetCleaned == "." || targetCleaned == ".." || strings.HasPrefix(targetCleaned, ".."+string(os.PathSeparator)) {
		writeJSONError(w, http.StatusBadRequest, errors.New("invalid targetPath"))
		return
	}
	rootAbs, _ := filepath.Abs(fcfg.Path)
	dstAbs := filepath.Join(rootAbs, targetCleaned)
	relDst, err := filepath.Rel(rootAbs, dstAbs)
	if err != nil || relDst == "." || strings.HasPrefix(relDst, "..") {
		writeJSONError(w, http.StatusForbidden, errors.New("target path traversal blocked"))
		return
	}

	srcFile, err := os.Open(srcAbs)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, err)
		return
	}
	defer srcFile.Close()

	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(dstAbs), ".syncds-restore-*.tmp")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	tmpName := tmp.Name()
	_, copyErr := io.Copy(tmp, srcFile)
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpName)
		writeJSONError(w, http.StatusInternalServerError, errors.New("failed copying version file"))
		return
	}
	if err := os.Rename(tmpName, dstAbs); err != nil {
		_ = os.Remove(tmpName)
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}

	s.recordAudit("admin", roleAdmin, "version_restore", fcfg.ID, r.Method, "ok", filepath.ToSlash(relDst))
	sendJSON(w, map[string]any{
		"ok":           true,
		"folderID":     fcfg.ID,
		"restoredPath": filepath.ToSlash(relDst),
	})
}

type alertFeedItem struct {
	ID       string `json:"id"`
	Severity string `json:"severity"` // "critical" | "warning" | "info"
	Category string `json:"category"` // "ransomware" | "folder" | "tunnel" | "storage"
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	FolderID string `json:"folderID,omitempty"`
}

func (s *service) getSyncDSAlertsFeed(w http.ResponseWriter, r *http.Request) {
	items := make([]alertFeedItem, 0)

	shield := globalRansomwareShield.Status()
	for _, qf := range shield.QuarantinedFolders {
		items = append(items, alertFeedItem{
			ID:       "ransom_" + qf,
			Severity: "critical",
			Category: "ransomware",
			Title:    "تم عزل مجلد بواسطة درع الفدية",
			Detail:   "المجلد " + qf + " موقوف لحمايته من نشاط مشبوه.",
			FolderID: qf,
		})
	}

	rawCfg := s.cfg.RawCopy()
	for _, f := range rawCfg.Folders {
		if f.Paused {
			items = append(items, alertFeedItem{
				ID:       "paused_" + f.ID,
				Severity: "warning",
				Category: "folder",
				Title:    "مجلد متوقف مؤقتاً: " + f.ID,
				Detail:   "المزامنة متوقفة للمجلد " + f.ID,
				FolderID: f.ID,
			})
		}
		if usage, uErr := disk.Usage(f.Path); uErr == nil && usage.Total > 0 {
			freePct := 100.0 - usage.UsedPercent
			if freePct < 10.0 {
				items = append(items, alertFeedItem{
					ID:       "disk_low_" + f.ID,
					Severity: "critical",
					Category: "storage",
					Title:    "مساحة القرص منخفضة للمجلد: " + f.ID,
					Detail:   fmt.Sprintf("المساحة المتبقية %.1f%% فقط", freePct),
					FolderID: f.ID,
				})
			}
		}
		if s.model != nil {
			if _, _, err := s.model.State(f.ID); err != nil {
				items = append(items, alertFeedItem{
					ID:       "folder_err_" + f.ID,
					Severity: "critical",
					Category: "folder",
					Title:    "خطأ مزامنة في المجلد: " + f.ID,
					Detail:   err.Error(),
					FolderID: f.ID,
				})
			}
		}
	}

	ts := getTunnelManager().Status()
	if ts.LastError != "" && !ts.Active {
		items = append(items, alertFeedItem{
			ID:       "tunnel_err",
			Severity: "warning",
			Category: "tunnel",
			Title:    "خطأ في نفق الوصول الخارجي",
			Detail:   ts.LastError,
		})
	}

	sendJSON(w, map[string]any{
		"alerts": items,
		"count":  len(items),
	})
}
