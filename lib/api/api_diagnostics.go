// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

// DeviceDiagnostic summarizes the live connectivity health and troubleshooting hint for a remote device.
type DeviceDiagnostic struct {
	DeviceID            string            `json:"deviceID"`
	Name                string            `json:"name"`
	Connected           bool              `json:"connected"`
	Paused              bool              `json:"paused"`
	LinkType            string            `json:"linkType"`
	ActiveAddress       string            `json:"activeAddress,omitempty"`
	TransportType       string            `json:"transportType,omitempty"`
	Crypto              string            `json:"crypto,omitempty"`
	IsLocal             bool              `json:"isLocal"`
	ConfiguredAddresses []string          `json:"configuredAddresses"`
	DiscoveredAddresses []string          `json:"discoveredAddresses,omitempty"`
	DialErrors          map[string]string `json:"dialErrors,omitempty"`
	ReasonCode          string            `json:"reasonCode"`
	Detail              string            `json:"detail,omitempty"`
}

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

	conns := make(map[string]model.ConnectionStats)
	if s.model != nil {
		if raw, ok := s.model.ConnectionStats()["connections"].(map[string]model.ConnectionStats); ok {
			conns = raw
		}
	}

	dialStatus := make(map[string]string)
	if s.connectionsService != nil {
		for addr, st := range s.connectionsService.ConnectionStatus() {
			if st.Error != nil && *st.Error != "" {
				dialStatus[addr] = *st.Error
			}
		}
	}

	discoveryCache := make(map[protocol.DeviceID][]string)
	if s.discoverer != nil {
		for devID, entry := range s.discoverer.Cache() {
			if len(entry.Addresses) > 0 {
				discoveryCache[devID] = entry.Addresses
			}
		}
	}

	opts := s.cfg.Options()
	devices := s.cfg.Devices()
	results := make([]DeviceDiagnostic, 0, len(devices))

	for devID, devCfg := range devices {
		if devID == s.id {
			continue
		}
		if filterID != protocol.EmptyDeviceID && devID != filterID {
			continue
		}

		diag := DeviceDiagnostic{
			DeviceID:            devID.String(),
			Name:                devCfg.Name,
			Paused:              devCfg.Paused,
			ConfiguredAddresses: append([]string(nil), devCfg.Addresses...),
			DiscoveredAddresses: append([]string(nil), discoveryCache[devID]...),
			DialErrors:          make(map[string]string),
		}

		conn := conns[devID.String()]
		diag.Connected = conn.Connected
		diag.ActiveAddress = conn.Address
		diag.TransportType = conn.Type
		diag.Crypto = conn.Crypto
		diag.IsLocal = conn.IsLocal

		switch {
		case devCfg.Paused:
			diag.LinkType = "paused"
			diag.ReasonCode = "paused"
		case conn.Connected:
			switch {
			case strings.Contains(strings.ToLower(conn.Type), "relay"):
				diag.LinkType = "relay"
				diag.ReasonCode = "connected_relay"
			case conn.IsLocal:
				diag.LinkType = "direct-lan"
				diag.ReasonCode = "connected_lan"
			default:
				diag.LinkType = "direct-wan"
				diag.ReasonCode = "connected_wan"
			}
		default:
			diag.LinkType = "disconnected"
			// Gather relevant dial errors for this device's configured + discovered endpoints
			allAddrs := make([]string, 0, len(devCfg.Addresses)+len(diag.DiscoveredAddresses))
			allAddrs = append(allAddrs, devCfg.Addresses...)
			allAddrs = append(allAddrs, diag.DiscoveredAddresses...)

			var firstErr string
			for _, addr := range allAddrs {
				if addr == "" || addr == "dynamic" {
					continue
				}
				if errStr, ok := dialStatus[addr]; ok && errStr != "" {
					diag.DialErrors[addr] = errStr
					if firstErr == "" {
						firstErr = errStr
					}
				}
			}

			diag.ReasonCode, diag.Detail = classifyDisconnectReason(devCfg.Addresses, diag.DiscoveredAddresses, firstErr, opts.RelaysEnabled, opts.GlobalAnnEnabled, opts.LocalAnnEnabled)
		}

		if len(diag.DialErrors) == 0 {
			diag.DialErrors = nil
		}
		results = append(results, diag)
	}

	sendJSON(w, map[string]any{
		"devices": results,
	})
}

func classifyDisconnectReason(configured, discovered []string, firstErr string, relaysEnabled, globalAnn, localAnn bool) (string, string) {
	hasStatic := false
	for _, a := range configured {
		if a != "" && a != "dynamic" {
			hasStatic = true
			break
		}
	}
	if !hasStatic && len(discovered) == 0 {
		if !globalAnn && !localAnn {
			return "discovery_disabled", "Both global and local discovery are disabled and no static addresses are configured."
		}
		return "no_addresses", "No reachable addresses found via discovery; ensure the remote peer is online."
	}

	lower := strings.ToLower(firstErr)
	switch {
	case lower == "":
		if !relaysEnabled {
			return "connecting_no_relay", "Attempting direct connection (relays are disabled)."
		}
		return "connecting", "Waiting for handshake or peer availability."
	case strings.Contains(lower, "refused"):
		return "connection_refused", firstErr
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return "dial_timeout", firstErr
	case strings.Contains(lower, "tls") || strings.Contains(lower, "certificate") || strings.Contains(lower, "device id"):
		return "tls_mismatch", firstErr
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "dns"):
		return "dns_error", firstErr
	default:
		return "dial_error", fmt.Sprintf("%s", firstErr)
	}
}
