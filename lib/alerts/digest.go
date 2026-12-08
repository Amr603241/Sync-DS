// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package alerts

import (
	"fmt"
	"html"
	"strings"
	"time"
)

// FleetDigestInput captures fleet telemetry used to build a periodic digest.
type FleetDigestInput struct {
	Period           string
	DeviceName       string
	Version          string
	FolderCount      int
	OutOfSyncFolders int
	DeviceCount      int
	OnlineDevices    int
	TotalBytesSynced int64
	RecentAlertCount int
	GeneratedAt      time.Time
}

// FleetDigest represents a daily or weekly fleet health summary.
type FleetDigest struct {
	Period           string    `json:"period"`
	DeviceName       string    `json:"deviceName"`
	Version          string    `json:"version"`
	FolderCount      int       `json:"folderCount"`
	OutOfSyncFolders int       `json:"outOfSyncFolders"`
	DeviceCount      int       `json:"deviceCount"`
	OnlineDevices    int       `json:"onlineDevices"`
	OfflineDevices   int       `json:"offlineDevices"`
	TotalBytesSynced int64     `json:"totalBytesSynced"`
	RecentAlertCount int       `json:"recentAlertCount"`
	GeneratedAt      time.Time `json:"generatedAt"`
	Summary          string    `json:"summary"`
}

func formatDigestBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

// BuildFleetDigest constructs a normalized FleetDigest from input metrics.
func BuildFleetDigest(in FleetDigestInput) FleetDigest {
	period := strings.ToLower(strings.TrimSpace(in.Period))
	if period != "weekly" {
		period = "daily"
	}
	now := in.GeneratedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	offline := in.DeviceCount - in.OnlineDevices
	if offline < 0 {
		offline = 0
	}
	summary := fmt.Sprintf(
		"%s (%s) — Folders: %d (%d out of sync), Devices: %d/%d online, Transferred: %s, Alerts: %d",
		in.DeviceName, period, in.FolderCount, in.OutOfSyncFolders,
		in.OnlineDevices, in.DeviceCount, formatDigestBytes(in.TotalBytesSynced), in.RecentAlertCount,
	)
	return FleetDigest{
		Period:           period,
		DeviceName:       in.DeviceName,
		Version:          in.Version,
		FolderCount:      in.FolderCount,
		OutOfSyncFolders: in.OutOfSyncFolders,
		DeviceCount:      in.DeviceCount,
		OnlineDevices:    in.OnlineDevices,
		OfflineDevices:   offline,
		TotalBytesSynced: in.TotalBytesSynced,
		RecentAlertCount: in.RecentAlertCount,
		GeneratedAt:      now.UTC(),
		Summary:          summary,
	}
}

// FormatDigestTelegram formats a FleetDigest for Telegram (markdown or html).
func FormatDigestTelegram(d FleetDigest, format string) string {
	title := fmt.Sprintf("Sync DS Fleet Digest (%s)", strings.ToUpper(d.Period))
	if strings.EqualFold(format, "html") {
		return fmt.Sprintf(
			"<b>%s</b>\nHost: <code>%s</code> (%s)\nFolders: <b>%d</b> (Out of sync: <b>%d</b>)\nDevices: <b>%d/%d</b> online\nTransferred: <b>%s</b>\nRecent alerts: <b>%d</b>",
			html.EscapeString(title),
			html.EscapeString(d.DeviceName),
			html.EscapeString(d.Version),
			d.FolderCount,
			d.OutOfSyncFolders,
			d.OnlineDevices,
			d.DeviceCount,
			html.EscapeString(formatDigestBytes(d.TotalBytesSynced)),
			d.RecentAlertCount,
		)
	}
	return fmt.Sprintf(
		"*%s*\nHost: `%s` (%s)\nFolders: *%d* (Out of sync: *%d*)\nDevices: *%d/%d* online\nTransferred: *%s*\nRecent alerts: *%d*",
		title, d.DeviceName, d.Version, d.FolderCount, d.OutOfSyncFolders,
		d.OnlineDevices, d.DeviceCount, formatDigestBytes(d.TotalBytesSynced), d.RecentAlertCount,
	)
}

// FormatDigestEmail formats a FleetDigest for email delivery (html or plain).
func FormatDigestEmail(d FleetDigest, format string) string {
	if strings.EqualFold(format, "plain") {
		return fmt.Sprintf(
			"Sync DS Fleet Digest (%s)\nHost: %s (%s)\nGenerated: %s\nFolders: %d (Out of sync: %d)\nDevices: %d/%d online\nTransferred: %s\nRecent alerts: %d\n",
			strings.ToUpper(d.Period), d.DeviceName, d.Version, d.GeneratedAt.Format(time.RFC3339),
			d.FolderCount, d.OutOfSyncFolders, d.OnlineDevices, d.DeviceCount,
			formatDigestBytes(d.TotalBytesSynced), d.RecentAlertCount,
		)
	}
	return fmt.Sprintf(
		"<!doctype html><html><body style=\"font-family:sans-serif;color:#111827;\"><h2>Sync DS Fleet Digest (%s)</h2><p><strong>Host:</strong> %s (%s)<br/><strong>Generated:</strong> %s</p><ul><li><strong>Folders:</strong> %d (Out of sync: %d)</li><li><strong>Devices:</strong> %d/%d online</li><li><strong>Transferred:</strong> %s</li><li><strong>Recent alerts:</strong> %d</li></ul></body></html>",
		html.EscapeString(strings.ToUpper(d.Period)),
		html.EscapeString(d.DeviceName),
		html.EscapeString(d.Version),
		html.EscapeString(d.GeneratedAt.Format(time.RFC3339)),
		d.FolderCount,
		d.OutOfSyncFolders,
		d.OnlineDevices,
		d.DeviceCount,
		html.EscapeString(formatDigestBytes(d.TotalBytesSynced)),
		d.RecentAlertCount,
	)
}
