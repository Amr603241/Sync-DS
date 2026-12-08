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
	"path/filepath"

	"github.com/syncthing/syncthing/lib/diagnostics"
)

func (s *service) postSyncDSLabStorageBench(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		http.Error(w, "viewer role is read-only", http.StatusForbidden)
		return
	}

	var req struct {
		Folder string `json:"folder"`
		Path   string `json:"path"`
		SizeMB int    `json:"sizeMB"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	targetDir := ""
	if req.Folder != "" {
		f, ok := s.cfg.Folder(req.Folder)
		if !ok {
			http.Error(w, "folder not found", http.StatusNotFound)
			return
		}
		targetDir = f.Path
	} else if req.Path != "" {
		targetDir = req.Path
	} else if folders := s.cfg.FolderList(); len(folders) > 0 {
		targetDir = folders[0].Path
	} else {
		targetDir = filepath.Dir(s.resolveBackupPaths().ConfigFile)
	}

	res, err := diagnostics.RunStorageBenchmark(targetDir, req.SizeMB)
	if err != nil {
		s.recordAudit("admin", roleAdmin, "lab_storage_bench", targetDir, r.Method, "error", err.Error())
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.recordAudit("admin", roleAdmin, "lab_storage_bench", res.Path, r.Method, "success",
		fmt.Sprintf("size=%dMB write=%.1fMB/s read=%.1fMB/s", res.SizeMB, res.WriteMBps, res.ReadMBps))

	sendJSON(w, res)
}
