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
	"strings"

	"github.com/syncthing/syncthing/lib/model"
)

var globalVirtualSyncMgr = model.NewVirtualSyncManager()

type virtualModeRequest struct {
	FolderID           string `json:"folderID"`
	Enabled            bool   `json:"enabled"`
	DehydrateAfterDays int    `json:"dehydrateAfterDays,omitempty"`
}

type virtualFileOpRequest struct {
	FolderID string `json:"folderID"`
	Path     string `json:"path"`
}

func (s *service) getSyncDSFolderVirtualMode(w http.ResponseWriter, r *http.Request) {
	fid := strings.TrimSpace(r.URL.Query().Get("folderID"))
	if fid == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("folderID is required"))
		return
	}
	sendJSON(w, globalVirtualSyncMgr.Policy(fid))
}

func (s *service) postSyncDSFolderVirtualMode(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req virtualModeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	fid := strings.TrimSpace(req.FolderID)
	if fid == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("folderID is required"))
		return
	}
	if _, ok := s.cfg.Folder(fid); !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}
	pol := globalVirtualSyncMgr.SetPolicy(fid, req.Enabled, req.DehydrateAfterDays)
	sendJSON(w, pol)
}

func (s *service) postSyncDSFileHydrate(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req virtualFileOpRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	fcfg, ok := s.cfg.Folder(strings.TrimSpace(req.FolderID))
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}
	if err := globalVirtualSyncMgr.Hydrate(fcfg.ID, fcfg.Path, req.Path); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	sendJSON(w, map[string]any{"ok": true, "folderID": fcfg.ID, "path": req.Path, "hydrated": true})
}

func (s *service) postSyncDSFileDehydrate(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req virtualFileOpRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	fcfg, ok := s.cfg.Folder(strings.TrimSpace(req.FolderID))
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}
	stub, err := globalVirtualSyncMgr.Dehydrate(fcfg.ID, fcfg.Path, req.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	sendJSON(w, map[string]any{"ok": true, "folderID": fcfg.ID, "stub": stub})
}
