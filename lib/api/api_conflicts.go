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
	"strings"

	"github.com/syncthing/syncthing/lib/conflicts"
)

type ConflictItem = conflicts.Item
type conflictResolveRequest = conflicts.ResolveRequest

func (s *service) getSystemConflicts(w http.ResponseWriter, r *http.Request) {
	filterFolder := strings.TrimSpace(r.URL.Query().Get("folder"))
	res, err := conflicts.Scan(r.Context(), s.cfg.Folders(), filterFolder)
	if err != nil {
		if errors.Is(err, conflicts.ErrFolderNotFound) {
			writeJSONError(w, http.StatusNotFound, err)
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, res)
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

	result, err := conflicts.Resolve(fCfg, req)
	if err != nil {
		switch {
		case errors.Is(err, conflicts.ErrInvalidRequest):
			writeJSONError(w, http.StatusBadRequest, err)
		case errors.Is(err, conflicts.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err)
		default:
			writeJSONError(w, http.StatusInternalServerError, err)
		}
		return
	}

	if s.model != nil {
		subDir := filepath.Dir(filepath.FromSlash(result.OriginalPath))
		if subDir == "." {
			_ = s.model.ScanFolderSubdirs(req.FolderID, nil)
		} else {
			_ = s.model.ScanFolderSubdirs(req.FolderID, []string{subDir})
		}
	}

	sendJSON(w, result)
}
