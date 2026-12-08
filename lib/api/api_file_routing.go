// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/syncthing/syncthing/lib/diagnostics"
)

func (s *service) postSyncDSFolderArchiveOld(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		http.Error(w, "viewer role is read-only", http.StatusForbidden)
		return
	}

	var req struct {
		Folder        string `json:"folder"`
		OlderThanDays int    `json:"olderThanDays"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Folder == "" {
		http.Error(w, "folder is required", http.StatusBadRequest)
		return
	}

	folderCfg, ok := s.cfg.Folder(req.Folder)
	if !ok {
		http.Error(w, "folder not found", http.StatusNotFound)
		return
	}

	days := req.OlderThanDays
	if days <= 0 {
		days = folderCfg.ArchiveOlderThanDays
	}
	if days <= 0 {
		http.Error(w, "olderThanDays must be positive", http.StatusBadRequest)
		return
	}

	res, err := diagnostics.ArchiveOldFolderFiles(folderCfg.Path, days, time.Now())
	if err != nil {
		s.recordAudit("admin", roleAdmin, "folder_archive_old", folderCfg.ID, r.Method, "error", err.Error())
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	oversized := diagnostics.CountOversizedFiles(folderCfg.Path, folderCfg.MaxFileSizeMB)
	s.recordAudit("admin", roleAdmin, "folder_archive_old", folderCfg.ID, r.Method, "success",
		fmt.Sprintf("archived=%d days=%d", res.ArchivedFiles, days))

	sendJSON(w, struct {
		diagnostics.ArchiveResult
		OversizedFiles int `json:"oversizedFiles"`
	}{
		ArchiveResult:  res,
		OversizedFiles: oversized,
	})
}
