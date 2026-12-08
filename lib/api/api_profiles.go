// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/stats"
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
	Profile                   string                `json:"profile"`
	AutoNetworkProfileEnabled bool                  `json:"autoNetworkProfileEnabled"`
	CurrentNetworkCategory    string                `json:"currentNetworkCategory,omitempty"`
	CurrentNetworkMetered     bool                  `json:"currentNetworkMetered"`
	NetworkProfileMap         map[string]string     `json:"networkProfileMap,omitempty"`
	MaxSendKbps               int                   `json:"maxSendKbps"`
	MaxRecvKbps               int                   `json:"maxRecvKbps"`
	LimitBandwidthInLan       bool                  `json:"limitBandwidthInLan"`
	QuietHoursEnabled         bool                  `json:"quietHoursEnabled"`
	QuietHoursStart           string                `json:"quietHoursStart"`
	QuietHoursEnd             string                `json:"quietHoursEnd"`
	InQuietHours              bool                  `json:"inQuietHours"`
	Schedules                 []stats.BandwidthRule `json:"schedules"`
	ActiveSchedule            *stats.BandwidthRule  `json:"activeSchedule,omitempty"`
	Snoozed                   bool                  `json:"snoozed"`
	SnoozeUntil               string                `json:"snoozeUntil,omitempty"`
	Presets                   []bandwidthPreset     `json:"presets"`
}

type bandwidthProfileUpdateRequest struct {
	Profile                   string                 `json:"profile"`
	AutoNetworkProfileEnabled *bool                  `json:"autoNetworkProfileEnabled,omitempty"`
	NetworkProfileMap         map[string]string      `json:"networkProfileMap,omitempty"`
	MaxSendKbps               *int                   `json:"maxSendKbps,omitempty"`
	MaxRecvKbps               *int                   `json:"maxRecvKbps,omitempty"`
	LimitBandwidthInLan       *bool                  `json:"limitBandwidthInLan,omitempty"`
	QuietHoursEnabled         *bool                  `json:"quietHoursEnabled,omitempty"`
	QuietHoursStart           string                 `json:"quietHoursStart,omitempty"`
	QuietHoursEnd             string                 `json:"quietHoursEnd,omitempty"`
	Schedules                 *[]stats.BandwidthRule `json:"schedules,omitempty"`
	SnoozeMinutes             *int                   `json:"snoozeMinutes,omitempty"`
}

func toStatsBandwidthRules(in []config.BandwidthScheduleRule) []stats.BandwidthRule {
	out := make([]stats.BandwidthRule, len(in))
	for i, r := range in {
		out[i] = stats.BandwidthRule{
			ID:          r.ID,
			Name:        r.Name,
			Enabled:     r.Enabled,
			Days:        append([]int(nil), r.Days...),
			StartHHMM:   r.StartHHMM,
			EndHHMM:     r.EndHHMM,
			MaxSendKbps: r.MaxSendKbps,
			MaxRecvKbps: r.MaxRecvKbps,
			Profile:     r.Profile,
		}
	}
	return out
}

func toConfigBandwidthRules(in []stats.BandwidthRule) []config.BandwidthScheduleRule {
	out := make([]config.BandwidthScheduleRule, len(in))
	for i, r := range in {
		id := strings.TrimSpace(r.ID)
		if id == "" {
			id = fmt.Sprintf("rule-%d", i+1)
		}
		out[i] = config.BandwidthScheduleRule{
			ID:          id,
			Name:        strings.TrimSpace(r.Name),
			Enabled:     r.Enabled,
			Days:        append([]int(nil), r.Days...),
			StartHHMM:   strings.TrimSpace(r.StartHHMM),
			EndHHMM:     strings.TrimSpace(r.EndHHMM),
			MaxSendKbps: r.MaxSendKbps,
			MaxRecvKbps: r.MaxRecvKbps,
			Profile:     strings.TrimSpace(r.Profile),
		}
	}
	return out
}

func parseSnoozeUntil(raw string) time.Time {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return t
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

	rules := toStatsBandwidthRules(opts.BandwidthSchedules)
	snoozeTime := parseSnoozeUntil(opts.BandwidthSnoozeUntil)
	decision := stats.EvaluateBandwidthSchedule(time.Now(), rules, snoozeTime)
	netSnap := osutil.DetectNetworkSnapshot(context.Background())

	return bandwidthProfileState{
		Profile:                   profile,
		AutoNetworkProfileEnabled: opts.AutoNetworkProfileEnabled,
		CurrentNetworkCategory:    string(netSnap.Category),
		CurrentNetworkMetered:     netSnap.Metered,
		NetworkProfileMap:         networkProfileMapFromOptions(opts),
		MaxSendKbps:               opts.MaxSendKbps,
		MaxRecvKbps:               opts.MaxRecvKbps,
		LimitBandwidthInLan:       opts.LimitBandwidthInLan,
		QuietHoursEnabled:         opts.QuietHoursEnabled,
		QuietHoursStart:           start,
		QuietHoursEnd:             end,
		InQuietHours:              opts.QuietHoursEnabled && isWithinQuietHours(time.Now(), start, end),
		Schedules:                 rules,
		ActiveSchedule:            decision.ActiveRule,
		Snoozed:                   decision.Snoozed,
		SnoozeUntil:               opts.BandwidthSnoozeUntil,
		Presets: []bandwidthPreset{
			bandwidthPresets["unlimited"],
			bandwidthPresets["balanced"],
			bandwidthPresets["eco"],
		},
	}
}

func networkProfileMapFromOptions(opts config.OptionsConfiguration) map[string]string {
	office := strings.TrimSpace(opts.OfficeLANProfile)
	if office == "" {
		office = "unlimited"
	}
	home := strings.TrimSpace(opts.HomeNetworkProfile)
	if home == "" {
		home = "balanced"
	}
	metered := strings.TrimSpace(opts.MeteredNetworkProfile)
	if metered == "" {
		metered = "eco"
	}
	return map[string]string{
		string(osutil.NetOfficeLAN): office,
		string(osutil.NetHome):      home,
		string(osutil.NetMetered):   metered,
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
	if req.Schedules != nil {
		for _, rule := range *req.Schedules {
			if err := stats.ValidateBandwidthRule(rule); err != nil {
				writeJSONError(w, http.StatusBadRequest, err)
				return
			}
		}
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
		if req.AutoNetworkProfileEnabled != nil {
			cfg.Options.AutoNetworkProfileEnabled = *req.AutoNetworkProfileEnabled
		}
		if len(req.NetworkProfileMap) > 0 {
			if p, ok := bandwidthPresets[strings.ToLower(strings.TrimSpace(req.NetworkProfileMap[string(osutil.NetOfficeLAN)]))]; ok {
				cfg.Options.OfficeLANProfile = p.ID
			}
			if p, ok := bandwidthPresets[strings.ToLower(strings.TrimSpace(req.NetworkProfileMap[string(osutil.NetHome)]))]; ok {
				cfg.Options.HomeNetworkProfile = p.ID
			}
			if p, ok := bandwidthPresets[strings.ToLower(strings.TrimSpace(req.NetworkProfileMap[string(osutil.NetMetered)]))]; ok {
				cfg.Options.MeteredNetworkProfile = p.ID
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
		if req.Schedules != nil {
			cfg.Options.BandwidthSchedules = toConfigBandwidthRules(*req.Schedules)
		}
		if req.SnoozeMinutes != nil {
			if *req.SnoozeMinutes <= 0 {
				cfg.Options.BandwidthSnoozeUntil = ""
			} else {
				cfg.Options.BandwidthSnoozeUntil = time.Now().UTC().Add(time.Duration(*req.SnoozeMinutes) * time.Minute).Format(time.RFC3339)
			}
		}
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	_ = s.applyScheduledBandwidth(time.Now())
	if err := s.cfg.Save(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	s.maybeCreateAutoSnapshot()
	sendJSON(w, s.buildBandwidthProfileState())
}

func (s *service) applyScheduledBandwidth(now time.Time) bool {
	if s.cfg == nil {
		return false
	}
	opts := s.cfg.Options()
	if len(opts.BandwidthSchedules) == 0 {
		return false
	}
	rules := toStatsBandwidthRules(opts.BandwidthSchedules)
	dec := stats.EvaluateBandwidthSchedule(now, rules, parseSnoozeUntil(opts.BandwidthSnoozeUntil))
	if !dec.Matched {
		return false
	}
	if opts.MaxSendKbps == dec.MaxSendKbps && opts.MaxRecvKbps == dec.MaxRecvKbps {
		return false
	}
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		cfg.Options.MaxSendKbps = dec.MaxSendKbps
		cfg.Options.MaxRecvKbps = dec.MaxRecvKbps
		if dec.Profile != "" {
			cfg.Options.BandwidthProfile = dec.Profile
		}
	})
	if err != nil {
		return false
	}
	waiter.Wait()
	return true
}

func (s *service) applyAutoNetworkProfile(snap osutil.NetworkSnapshot, now time.Time, stabilizer *osutil.NetworkStabilizer) bool {
	if s.cfg == nil || stabilizer == nil {
		return false
	}
	opts := s.cfg.Options()
	if !opts.AutoNetworkProfileEnabled {
		return false
	}

	// Do not override explicit active schedules unless snoozed.
	if len(opts.BandwidthSchedules) > 0 {
		dec := stats.EvaluateBandwidthSchedule(now, toStatsBandwidthRules(opts.BandwidthSchedules), parseSnoozeUntil(opts.BandwidthSnoozeUntil))
		if dec.Matched && !dec.Snoozed {
			return false
		}
	}

	cat, switched := stabilizer.Observe(snap, now)
	if !switched {
		return false
	}

	mapping := networkProfileMapFromOptions(opts)
	targetProfile, ok := mapping[string(cat)]
	if !ok {
		return false
	}
	preset, ok := bandwidthPresets[targetProfile]
	if !ok {
		return false
	}
	if opts.BandwidthProfile == preset.ID && opts.MaxSendKbps == preset.MaxSendKbps && opts.MaxRecvKbps == preset.MaxRecvKbps {
		return false
	}

	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		cfg.Options.BandwidthProfile = preset.ID
		cfg.Options.MaxSendKbps = preset.MaxSendKbps
		cfg.Options.MaxRecvKbps = preset.MaxRecvKbps
	})
	if err != nil {
		return false
	}
	waiter.Wait()
	return true
}

func (s *service) runBandwidthScheduleLoop(ctx context.Context) {
	_ = s.applyScheduledBandwidth(time.Now())
	netStab := osutil.NewNetworkStabilizer(15 * time.Second)
	if s.applyAutoNetworkProfile(osutil.DetectNetworkSnapshot(ctx), time.Now(), netStab) {
		_ = s.cfg.Save()
	}

	schedTicker := time.NewTicker(time.Minute)
	defer schedTicker.Stop()
	netTicker := time.NewTicker(5 * time.Second)
	defer netTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case t := <-netTicker.C:
			if s.applyAutoNetworkProfile(osutil.DetectNetworkSnapshot(ctx), t, netStab) {
				_ = s.cfg.Save()
			}
		case t := <-schedTicker.C:
			if s.applyScheduledBandwidth(t) {
				_ = s.cfg.Save()
			}
		}
	}
}

type turboTransferState struct {
	Mode                 string `json:"mode"`
	MaxSendKbps          int    `json:"maxSendKbps"`
	MaxRecvKbps          int    `json:"maxRecvKbps"`
	MaxFolderConcurrency int    `json:"maxFolderConcurrency"`
	SetLowPriority       bool   `json:"setLowPriority"`
}

func (s *service) currentTurboState() turboTransferState {
	opts := s.cfg.Options()
	mode := strings.ToLower(strings.TrimSpace(opts.TurboTransferMode))
	if mode != "turbo" && mode != "low_power" {
		mode = "balanced"
	}
	return turboTransferState{
		Mode:                 mode,
		MaxSendKbps:          opts.MaxSendKbps,
		MaxRecvKbps:          opts.MaxRecvKbps,
		MaxFolderConcurrency: opts.RawMaxFolderConcurrency,
		SetLowPriority:       opts.SetLowPriority,
	}
}

func (s *service) getSyncDSTurboMode(w http.ResponseWriter, _ *http.Request) {
	sendJSON(w, s.currentTurboState())
}

func (s *service) postSyncDSTurboMode(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		http.Error(w, "viewer role is read-only", http.StatusForbidden)
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "turbo", "balanced", "low_power":
	default:
		http.Error(w, "invalid mode (expected turbo, balanced, or low_power)", http.StatusBadRequest)
		return
	}

	waiter, err := s.cfg.Modify(func(c *config.Configuration) {
		c.Options.TurboTransferMode = mode
		switch mode {
		case "turbo":
			c.Options.BandwidthProfile = "unlimited"
			c.Options.MaxSendKbps = 0
			c.Options.MaxRecvKbps = 0
			c.Options.RawMaxFolderConcurrency = -1
			c.Options.SetLowPriority = false
			for i := range c.Folders {
				c.Folders[i].AutoTunePuller = true
			}
			for i := range c.Devices {
				c.Devices[i].Compression = config.CompressionMetadata
				c.Devices[i].RawNumConnections = 6
			}
		case "low_power":
			c.Options.BandwidthProfile = "eco"
			c.Options.MaxSendKbps = 512
			c.Options.MaxRecvKbps = 512
			c.Options.RawMaxFolderConcurrency = 1
			c.Options.SetLowPriority = true
			for i := range c.Devices {
				c.Devices[i].RawNumConnections = 1
			}
		default: // balanced
			c.Options.BandwidthProfile = "unlimited"
			c.Options.MaxSendKbps = 0
			c.Options.MaxRecvKbps = 0
			c.Options.RawMaxFolderConcurrency = 0
			c.Options.SetLowPriority = true
			for i := range c.Devices {
				c.Devices[i].Compression = config.CompressionMetadata
				c.Devices[i].RawNumConnections = 3
			}
		}
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	waiter.Wait()
	_ = s.cfg.Save()
	s.recordAudit("admin", roleAdmin, "turbo_mode_set", mode, r.Method, "success", "applied performance preset")
	sendJSON(w, s.currentTurboState())
}
