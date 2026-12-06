// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package tray

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// IconState represents the visual state of the Windows system tray icon.
type IconState string

const (
	StateIdle            IconState = "idle"
	StateSyncing         IconState = "syncing"
	StatePaused          IconState = "paused"
	StateConflictError   IconState = "conflict_error"
	StateUpdateAvailable IconState = "update_available"
)

var (
	// ErrTrayUnsupported indicates tray execution is only available on Windows.
	ErrTrayUnsupported = errors.New("system tray icon is only supported on Windows")
	// ErrTrayAlreadyRunning indicates another Sync DS tray instance owns the singleton mutex.
	ErrTrayAlreadyRunning = errors.New("Sync DS system tray is already running")
)

// Options configures the Sync DS system tray runtime.
type Options struct {
	HomeDir    string
	GUIAddress string
	APIKey     string
	Lang       string
}

// Snapshot holds live daemon, sync, conflict, and upgrade status for the tray.
type Snapshot struct {
	State            IconState `json:"state"`
	APIReachable     bool      `json:"apiReachable"`
	ServiceSupported bool      `json:"serviceSupported"`
	ServiceInstalled bool      `json:"serviceInstalled"`
	ServiceRunning   bool      `json:"serviceRunning"`
	PausedAll        bool      `json:"pausedAll"`
	SyncingFolders   int       `json:"syncingFolders"`
	TotalFolders     int       `json:"totalFolders"`
	ConnectedDevices int       `json:"connectedDevices"`
	TotalDevices     int       `json:"totalDevices"`
	CompletionPct    float64   `json:"completionPct"`
	InRateBps        int64     `json:"inRateBps"`
	OutRateBps       int64     `json:"outRateBps"`
	ConflictCount    int       `json:"conflictCount"`
	FolderErrors     int       `json:"folderErrors"`
	LatestVersion    string    `json:"latestVersion,omitempty"`
	NewerAvailable   bool      `json:"newerAvailable"`
	Version          string    `json:"version,omitempty"`
	DaemonLastError  string    `json:"daemonLastError,omitempty"`
	Lang             string    `json:"lang,omitempty"`
}

// NotificationEvent describes a tray balloon/toast alert triggered by state change.
type NotificationEvent struct {
	Title     string
	Body      string
	IsWarning bool
}

// ComputeIconState resolves the highest-priority icon state from a live Snapshot.
func ComputeIconState(s Snapshot) IconState {
	if s.ConflictCount > 0 || s.FolderErrors > 0 {
		return StateConflictError
	}
	if !s.APIReachable || s.PausedAll {
		return StatePaused
	}
	if s.NewerAvailable && s.LatestVersion != "" && s.SyncingFolders == 0 {
		return StateUpdateAvailable
	}
	if s.SyncingFolders > 0 || (s.CompletionPct > 0 && s.CompletionPct < 99.95) {
		return StateSyncing
	}
	if s.NewerAvailable && s.LatestVersion != "" {
		return StateUpdateAvailable
	}
	return StateIdle
}

// DetectNotification determines whether transitioning from prev to curr warrants a Windows toast/balloon.
func DetectNotification(prev, curr Snapshot, loc Strings) *NotificationEvent {
	if !prev.APIReachable && !curr.APIReachable {
		return nil
	}
	if curr.ConflictCount > prev.ConflictCount {
		return &NotificationEvent{
			Title:     loc.NotifConflictTitle,
			Body:      fmt.Sprintf(loc.NotifConflictBody, curr.ConflictCount),
			IsWarning: true,
		}
	}
	if !prev.NewerAvailable && curr.NewerAvailable && curr.LatestVersion != "" {
		return &NotificationEvent{
			Title: loc.NotifUpdateTitle,
			Body:  fmt.Sprintf(loc.NotifUpdateBody, curr.LatestVersion),
		}
	}
	if prev.APIReachable && curr.APIReachable && prev.SyncingFolders > 0 && curr.SyncingFolders == 0 && curr.ConflictCount == 0 && curr.FolderErrors == 0 && !curr.PausedAll {
		return &NotificationEvent{
			Title: loc.NotifSyncDoneTitle,
			Body:  loc.NotifSyncDoneBody,
		}
	}
	return nil
}

// BuildTooltip formats a compact Win32 tray tooltip within the 127 UTF-16 unit limit.
func BuildTooltip(s Snapshot, loc Strings) string {
	var msg string
	switch ComputeIconState(s) {
	case StateConflictError:
		msg = fmt.Sprintf("Sync DS — %s (%d)", loc.StateConflicts, s.ConflictCount+s.FolderErrors)
	case StateSyncing:
		msg = fmt.Sprintf("Sync DS — %.0f%% • ↓%s ↑%s", s.CompletionPct, FormatRate(s.InRateBps), FormatRate(s.OutRateBps))
	case StatePaused:
		if !s.APIReachable {
			msg = "Sync DS — " + loc.StateStopped
		} else {
			msg = "Sync DS — " + loc.StatePaused
		}
	case StateUpdateAvailable:
		msg = fmt.Sprintf("Sync DS — %s (%s)", loc.StateUpdate, s.LatestVersion)
	default:
		msg = fmt.Sprintf("Sync DS — %s (%d/%d)", loc.StateSynced, s.ConnectedDevices, s.TotalDevices)
	}
	return truncateRunes(msg, 120)
}

// FormatRate renders bytes/sec in concise human-readable units.
func FormatRate(bps int64) string {
	if bps < 1024 {
		return fmt.Sprintf("%d B/s", max(bps, 0))
	}
	kb := float64(bps) / 1024
	if kb < 1024 {
		return fmt.Sprintf("%.0f KB/s", kb)
	}
	return fmt.Sprintf("%.1f MB/s", kb/1024)
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen-1]) + "…"
}

// Run starts the platform system tray event loop until ctx is cancelled or the user exits.
func Run(ctx context.Context, opts Options) error {
	return runPlatformTray(ctx, opts)
}
