// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"net/http"
	"strings"

	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

type DeviceDiagnostic = diagnostics.DeviceHealth

func (s *service) getSystemDiagnosticsDevices(w http.ResponseWriter, r *http.Request) {
	filterIDStr := strings.TrimSpace(r.URL.Query().Get("device"))
	var filterID protocol.DeviceID
	if filterIDStr != "" {
		parsed, err := protocol.DeviceIDFromString(filterIDStr)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		filterID = parsed
	}

	var conns map[string]model.ConnectionStats
	if s.model != nil {
		if raw, ok := s.model.ConnectionStats()["connections"].(map[string]model.ConnectionStats); ok {
			conns = raw
		}
	}

	var dialStatus map[string]string
	if s.connectionsService != nil {
		rawStatus := s.connectionsService.ConnectionStatus()
		dialStatus = make(map[string]string, len(rawStatus))
		for addr, st := range rawStatus {
			if st.Error != nil && *st.Error != "" {
				dialStatus[addr] = *st.Error
			}
		}
	}

	var discoveryCache map[protocol.DeviceID][]string
	if s.discoverer != nil {
		rawCache := s.discoverer.Cache()
		discoveryCache = make(map[protocol.DeviceID][]string, len(rawCache))
		for devID, entry := range rawCache {
			if len(entry.Addresses) > 0 {
				discoveryCache[devID] = entry.Addresses
			}
		}
	}

	results := diagnostics.BuildDeviceHealth(
		s.id,
		s.cfg.Devices(),
		s.cfg.Options(),
		conns,
		dialStatus,
		discoveryCache,
		filterID,
	)

	sendJSON(w, map[string]any{
		"devices": results,
	})
}
