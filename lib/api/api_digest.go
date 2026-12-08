// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/syncthing/syncthing/lib/alerts"
	"github.com/syncthing/syncthing/lib/build"
)

func (s *service) buildCurrentFleetDigest(period string) alerts.FleetDigest {
	myID := s.cfg.MyID()
	deviceName := myID.Short().String()
	if dev, ok := s.cfg.Device(myID); ok && dev.Name != "" {
		deviceName = dev.Name
	}

	folders := s.cfg.FolderList()
	devices := s.cfg.DeviceList()

	onlineDevices := 0
	outOfSyncFolders := 0
	var totalBytes int64

	if s.model != nil {
		for _, dev := range devices {
			if dev.DeviceID != myID && s.model.ConnectedTo(dev.DeviceID) {
				onlineDevices++
			}
		}
		for _, f := range folders {
			if need, err := s.model.NeedSize(f.ID, myID); err == nil && (need.Files > 0 || need.Directories > 0 || need.Bytes > 0) {
				outOfSyncFolders++
			}
			if glob, err := s.model.GlobalSize(f.ID); err == nil {
				totalBytes += glob.Bytes
			}
		}
	}

	recentAlerts := 0
	if al := s.auditTrail(); al != nil {
		if res, err := al.List(20, "alert"); err == nil {
			recentAlerts = len(res.Entries)
		}
	}

	return alerts.BuildFleetDigest(alerts.FleetDigestInput{
		Period:           period,
		DeviceName:       deviceName,
		Version:          build.Version,
		FolderCount:      len(folders),
		OutOfSyncFolders: outOfSyncFolders,
		DeviceCount:      len(devices),
		OnlineDevices:    onlineDevices,
		TotalBytesSynced: totalBytes,
		RecentAlertCount: recentAlerts,
		GeneratedAt:      time.Now().UTC(),
	})
}

func (s *service) getSyncDSReportsDigest(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	sendJSON(w, s.buildCurrentFleetDigest(period))
}

func (s *service) postSyncDSReportsDigestSend(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		http.Error(w, "viewer role is read-only", http.StatusForbidden)
		return
	}

	var req struct {
		Period string `json:"period"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	dgt := s.buildCurrentFleetDigest(req.Period)
	d := s.alertsDispatcher()
	report := d.Notify(r.Context(), alerts.AlertEvent{
		Type:      "fleet_digest",
		Severity:  "info",
		Title:     "Sync DS Fleet Digest (" + dgt.Period + ")",
		Message:   dgt.Summary,
		Timestamp: dgt.GeneratedAt,
	}, true)

	s.recordAudit("admin", roleAdmin, "fleet_digest_send", dgt.Period, r.Method, "success", dgt.Summary)

	sendJSON(w, map[string]any{
		"sent":            report.AnySent(),
		"delivered":       len(report.SentChannels),
		"sentChannels":    report.SentChannels,
		"errors":          report.Errors,
		"digest":          dgt,
		"telegramPreview": alerts.FormatDigestTelegram(dgt, "markdown"),
		"emailPreview":    alerts.FormatDigestEmail(dgt, "plain"),
	})
}
