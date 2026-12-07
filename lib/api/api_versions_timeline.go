// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/versioner"
)

func (s *service) getSyncDSVersionsTimeline(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	folderID := strings.TrimSpace(qs.Get("folder"))
	if folderID == "" || s.cfg == nil {
		writeJSONError(w, http.StatusBadRequest, errors.New("folder query parameter is required"))
		return
	}
	fCfg, ok := s.cfg.Folder(folderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}

	var rawVersions map[string][]versioner.FileVersion
	if s.model != nil {
		v, err := s.model.GetFolderVersions(folderID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		rawVersions = v
	} else if fCfg.Versioning.Type != "" && fCfg.Versioning.Type != "external" {
		ver, err := versioner.New(fCfg)
		if err == nil {
			v, gErr := ver.GetVersions()
			if gErr == nil {
				rawVersions = v
			}
		}
	}

	entries := versioner.BuildTimeline(rawVersions, qs.Get("q"), qs.Get("ext"), 250)
	sendJSON(w, map[string]any{
		"folderID":       folderID,
		"versioningType": fCfg.Versioning.Type,
		"total":          len(entries),
		"entries":        entries,
	})
}

func (s *service) getSyncDSVersionsCompare(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	folderID := strings.TrimSpace(qs.Get("folder"))
	filePath := qs.Get("file")
	rawVT := strings.TrimSpace(qs.Get("versionTime"))
	if folderID == "" || rawVT == "" || s.cfg == nil {
		writeJSONError(w, http.StatusBadRequest, errors.New("folder, file, and versionTime are required"))
		return
	}
	fCfg, ok := s.cfg.Folder(folderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}
	vt, err := time.Parse(time.RFC3339, rawVT)
	if err != nil {
		vt, err = time.Parse(time.RFC3339Nano, rawVT)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, errors.New("invalid versionTime format (RFC3339 required)"))
			return
		}
	}

	res, err := versioner.CompareVersionWithCurrent(fCfg, filePath, vt)
	if err != nil {
		switch {
		case errors.Is(err, versioner.ErrInvalidVersionPath):
			writeJSONError(w, http.StatusBadRequest, err)
		case errors.Is(err, versioner.ErrVersionSymlink):
			writeJSONError(w, http.StatusForbidden, err)
		case errors.Is(err, versioner.ErrVersionNotFound):
			writeJSONError(w, http.StatusNotFound, err)
		default:
			writeJSONError(w, http.StatusInternalServerError, err)
		}
		return
	}
	sendJSON(w, res)
}
