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

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/svcutil"
)

type syncdsCommandRequest struct {
	Command string `json:"command"`
	Target  string `json:"target,omitempty"`
}

func (s *service) postSyncDSCommand(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req syncdsCommandRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	cmd := strings.TrimSpace(strings.ToLower(req.Command))
	target := strings.TrimSpace(req.Target)

	switch cmd {
	case "pause_all", "resume_all":
		paused := cmd == "pause_all"
		waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
			for i := range cfg.Folders {
				cfg.Folders[i].Paused = paused
			}
			for i := range cfg.Devices {
				if cfg.Devices[i].DeviceID != s.id {
					cfg.Devices[i].Paused = paused
				}
			}
		})
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		waiter.Wait()
		_ = s.cfg.Save()
		sendJSON(w, map[string]any{"ok": true, "command": cmd})

	case "pause_device", "resume_device":
		if target == "" {
			writeJSONError(w, http.StatusBadRequest, errors.New("target deviceID is required"))
			return
		}
		devID, err := protocol.DeviceIDFromString(target)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		paused := cmd == "pause_device"
		var found bool
		waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
			for i := range cfg.Devices {
				if cfg.Devices[i].DeviceID == devID {
					cfg.Devices[i].Paused = paused
					found = true
				}
			}
		})
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		waiter.Wait()
		if !found {
			writeJSONError(w, http.StatusNotFound, errors.New("device not found"))
			return
		}
		_ = s.cfg.Save()
		sendJSON(w, map[string]any{"ok": true, "command": cmd, "target": target})

	case "pause_folder", "resume_folder":
		if target == "" {
			writeJSONError(w, http.StatusBadRequest, errors.New("target folderID is required"))
			return
		}
		paused := cmd == "pause_folder"
		var found bool
		waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
			for i := range cfg.Folders {
				if cfg.Folders[i].ID == target {
					cfg.Folders[i].Paused = paused
					found = true
				}
			}
		})
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		waiter.Wait()
		if !found {
			writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
			return
		}
		_ = s.cfg.Save()
		sendJSON(w, map[string]any{"ok": true, "command": cmd, "target": target})

	case "rescan_all":
		if s.model != nil {
			for _, f := range s.cfg.Folders() {
				if !f.Paused {
					_ = s.model.ScanFolderSubdirs(f.ID, nil)
				}
			}
		}
		sendJSON(w, map[string]any{"ok": true, "command": cmd})

	case "restart_pc_service":
		s.flushResponse(`{"ok": true, "command": "restart_pc_service"}`, w)
		s.fatal(&svcutil.FatalErr{
			Err:    errors.New("restart initiated via syncds command"),
			Status: svcutil.ExitRestart,
		})

	default:
		writeJSONError(w, http.StatusBadRequest, errors.New("unsupported command"))
	}
}
