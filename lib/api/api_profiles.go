// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
)

type bandwidthPreset struct {
	ID          string `json:"id"`
	MaxSendKbps int    `json:"maxSendKbps"`
	MaxRecvKbps int    `json:"maxRecvKbps"`
}

var bandwidthPresets = map[string]bandwidthPreset{
	"unlimited": {ID: "unlimited", MaxSendKbps: 0, MaxRecvKbps: 0},
	"balanced":  {ID: "balanced", MaxSendKbps: 2048, MaxRecvKbps: 4096},
	"eco":       {ID: "eco", MaxSendKbps: 512, MaxRecvKbps: 512},
}

type bandwidthProfileState struct {
	Profile             string            `json:"profile"`
	MaxSendKbps         int               `json:"maxSendKbps"`
	MaxRecvKbps         int               `json:"maxRecvKbps"`
	LimitBandwidthInLan bool              `json:"limitBandwidthInLan"`
	QuietHoursEnabled   bool              `json:"quietHoursEnabled"`
	QuietHoursStart     string            `json:"quietHoursStart"`
	QuietHoursEnd       string            `json:"quietHoursEnd"`
	InQuietHours        bool              `json:"inQuietHours"`
	Presets             []bandwidthPreset `json:"presets"`
}

type bandwidthProfileUpdateRequest struct {
	Profile             string `json:"profile"`
	MaxSendKbps         *int   `json:"maxSendKbps,omitempty"`
	MaxRecvKbps         *int   `json:"maxRecvKbps,omitempty"`
	LimitBandwidthInLan *bool  `json:"limitBandwidthInLan,omitempty"`
	QuietHoursEnabled   *bool  `json:"quietHoursEnabled,omitempty"`
	QuietHoursStart     string `json:"quietHoursStart,omitempty"`
	QuietHoursEnd       string `json:"quietHoursEnd,omitempty"`
}

func (s *service) buildBandwidthProfileState() bandwidthProfileState {
	opts := s.cfg.Options()
	profile := inferBandwidthProfile(opts)
	start := opts.QuietHoursStart
	if start == "" {
		start = "23:00"
	}
	end := opts.QuietHoursEnd
	if end == "" {
		end = "07:00"
	}

	return bandwidthProfileState{
		Profile:             profile,
		MaxSendKbps:         opts.MaxSendKbps,
		MaxRecvKbps:         opts.MaxRecvKbps,
		LimitBandwidthInLan: opts.LimitBandwidthInLan,
		QuietHoursEnabled:   opts.QuietHoursEnabled,
		QuietHoursStart:     start,
		QuietHoursEnd:       end,
		InQuietHours:        opts.QuietHoursEnabled && isWithinQuietHours(time.Now(), start, end),
		Presets: []bandwidthPreset{
			bandwidthPresets["unlimited"],
			bandwidthPresets["balanced"],
			bandwidthPresets["eco"],
		},
	}
}

func inferBandwidthProfile(opts config.OptionsConfiguration) string {
	switch strings.ToLower(strings.TrimSpace(opts.BandwidthProfile)) {
	case "unlimited", "balanced", "eco", "custom":
		return strings.ToLower(strings.TrimSpace(opts.BandwidthProfile))
	}
	if opts.MaxSendKbps == 0 && opts.MaxRecvKbps == 0 {
		return "unlimited"
	}
	if opts.MaxSendKbps == bandwidthPresets["balanced"].MaxSendKbps && opts.MaxRecvKbps == bandwidthPresets["balanced"].MaxRecvKbps {
		return "balanced"
	}
	if opts.MaxSendKbps == bandwidthPresets["eco"].MaxSendKbps && opts.MaxRecvKbps == bandwidthPresets["eco"].MaxRecvKbps {
		return "eco"
	}
	return "custom"
}

func isValidHHMM(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	_, err := time.Parse("15:04", s)
	return err == nil
}

func isWithinQuietHours(now time.Time, startStr, endStr string) bool {
	startT, err1 := time.Parse("15:04", startStr)
	endT, err2 := time.Parse("15:04", endStr)
	if err1 != nil || err2 != nil {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	start := startT.Hour()*60 + startT.Minute()
	end := endT.Hour()*60 + endT.Minute()
	if start == end {
		return false
	}
	if start < end {
		return cur >= start && cur < end
	}
	return cur >= start || cur < end
}

func (s *service) getSystemBandwidthProfile(w http.ResponseWriter, _ *http.Request) {
	sendJSON(w, s.buildBandwidthProfileState())
}

func (s *service) postSystemBandwidthProfile(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req bandwidthProfileUpdateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	profile := strings.ToLower(strings.TrimSpace(req.Profile))
	if profile != "" && profile != "unlimited" && profile != "balanced" && profile != "eco" && profile != "custom" {
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("unknown bandwidth profile %q", req.Profile))
		return
	}
	if req.QuietHoursStart != "" && !isValidHHMM(req.QuietHoursStart) {
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("invalid quietHoursStart %q (expected HH:MM)", req.QuietHoursStart))
		return
	}
	if req.QuietHoursEnd != "" && !isValidHHMM(req.QuietHoursEnd) {
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("invalid quietHoursEnd %q (expected HH:MM)", req.QuietHoursEnd))
		return
	}

	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		if preset, ok := bandwidthPresets[profile]; ok {
			cfg.Options.BandwidthProfile = preset.ID
			cfg.Options.MaxSendKbps = preset.MaxSendKbps
			cfg.Options.MaxRecvKbps = preset.MaxRecvKbps
		} else if profile == "custom" {
			cfg.Options.BandwidthProfile = "custom"
			if req.MaxSendKbps != nil && *req.MaxSendKbps >= 0 {
				cfg.Options.MaxSendKbps = *req.MaxSendKbps
			}
			if req.MaxRecvKbps != nil && *req.MaxRecvKbps >= 0 {
				cfg.Options.MaxRecvKbps = *req.MaxRecvKbps
			}
		}
		if req.LimitBandwidthInLan != nil {
			cfg.Options.LimitBandwidthInLan = *req.LimitBandwidthInLan
		}
		if req.QuietHoursEnabled != nil {
			cfg.Options.QuietHoursEnabled = *req.QuietHoursEnabled
		}
		if req.QuietHoursStart != "" {
			cfg.Options.QuietHoursStart = req.QuietHoursStart
		}
		if req.QuietHoursEnd != "" {
			cfg.Options.QuietHoursEnd = req.QuietHoursEnd
		}
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	if err := s.cfg.Save(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	s.maybeCreateAutoSnapshot()
	sendJSON(w, s.buildBandwidthProfileState())
}
