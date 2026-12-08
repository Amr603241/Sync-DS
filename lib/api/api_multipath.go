// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/protocol"
)

type pinRouteRequest struct {
	DeviceID string `json:"deviceID"`
	Address  string `json:"address"`
}

type deviceRoutesEntry struct {
	DeviceID      string                       `json:"deviceID"`
	Name          string                       `json:"name"`
	PinnedAddress string                       `json:"pinnedAddress,omitempty"`
	LiveRouteType string                       `json:"liveRouteType,omitempty"`
	Routes        []connections.RouteCandidate `json:"routes"`
}

var globalHolePunchCoord = connections.NewHolePunchCoordinator()

// getSyncDSDeviceRoutes lists ranked route candidates per device.
// Query: device=<id> (optional), probe=1 (optional; admin only, bounded 5s).
func (s *service) getSyncDSDeviceRoutes(w http.ResponseWriter, r *http.Request) {
	inspector, ok := s.connectionsService.(connections.MultiPathInspector)
	if !ok {
		writeJSONError(w, http.StatusServiceUnavailable, errors.New("multi-path inspector unavailable"))
		return
	}

	var targets []protocol.DeviceID
	if raw := strings.TrimSpace(r.URL.Query().Get("device")); raw != "" {
		id, err := protocol.DeviceIDFromString(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		targets = append(targets, id)
	} else if s.cfg != nil {
		for _, d := range s.cfg.Devices() {
			if d.DeviceID != s.id {
				targets = append(targets, d.DeviceID)
			}
		}
	}

	probe := r.URL.Query().Get("probe") == "1" && !isViewerContext(r.Context())
	out := make([]deviceRoutesEntry, 0, len(targets))
	for _, id := range targets {
		entry := deviceRoutesEntry{DeviceID: id.String()}
		if s.cfg != nil {
			if dc, found := s.cfg.Device(id); found {
				entry.Name = dc.Name
				entry.PinnedAddress = dc.PinnedAddress
			}
		}
		var routes []connections.RouteCandidate
		if probe {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			routes, _ = inspector.ProbeRoutes(ctx, id)
			cancel()
		} else {
			routes = inspector.GetDeviceRoutes(id)
		}
		if routes == nil {
			routes = []connections.RouteCandidate{}
		}
		entry.Routes = routes
		out = append(out, entry)
	}
	sendJSON(w, map[string]any{"devices": out})
}

// postSyncDSDevicePinRoute pins (or clears with empty address) a preferred route.
func (s *service) postSyncDSDevicePinRoute(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required to pin routes"))
		return
	}
	defer r.Body.Close()

	var req pinRouteRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	devID, err := protocol.DeviceIDFromString(strings.TrimSpace(req.DeviceID))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	addr, err := connections.ValidatePinAddress(req.Address)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	inspector, ok := s.connectionsService.(connections.MultiPathInspector)
	if !ok {
		writeJSONError(w, http.StatusServiceUnavailable, errors.New("multi-path inspector unavailable"))
		return
	}
	if err := inspector.PinRoute(devID, addr); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit("admin", roleAdmin, "device_pin_route", "/rest/syncds/devices/pin-route", http.MethodPost, "success", devID.Short().String()+" "+addr)
	sendJSON(w, map[string]any{
		"pinned":   addr != "",
		"deviceID": devID.String(),
		"address":  addr,
	})
}

type punchDeviceRequest struct {
	DeviceID   string `json:"deviceID"`
	PublicAddr string `json:"publicAddr,omitempty"`
}

func (s *service) postSyncDSDevicePunch(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req punchDeviceRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	devID, err := protocol.DeviceIDFromString(strings.TrimSpace(req.DeviceID))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	pubAddr := strings.TrimSpace(req.PublicAddr)
	if pubAddr == "" {
		pubAddr = "0.0.0.0:22000"
	}
	offer, err := globalHolePunchCoord.CreateOffer(s.id, devID, pubAddr, time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	s.recordAudit("admin", roleAdmin, "device_punch", "/rest/syncds/devices/punch", http.MethodPost, "success", devID.Short().String())
	sendJSON(w, map[string]any{
		"ok":        true,
		"offer":     offer,
		"routeType": "QUIC Direct",
	})
}
