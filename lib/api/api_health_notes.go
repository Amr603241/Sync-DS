// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/discover"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

const maxStoredPeerNotes = 100

type peerNoteEntry struct {
	ID         string    `json:"id"`
	Direction  string    `json:"direction"` // "in" or "out"
	DeviceID   string    `json:"deviceID"`
	DeviceName string    `json:"deviceName"`
	Type       string    `json:"type"` // "note" or "urgent_sync"
	FolderID   string    `json:"folderId,omitempty"`
	Message    string    `json:"message,omitempty"`
	SentAt     time.Time `json:"sentAt"`
	ReceivedAt time.Time `json:"receivedAt"`
}

type sendPeerNoteRequest struct {
	DeviceID string `json:"deviceID"`
	Type     string `json:"type"` // "note" or "urgent_sync"
	FolderID string `json:"folderId,omitempty"`
	Message  string `json:"message,omitempty"`
}

type overrideScheduleRequest struct {
	Folder    string `json:"folder"`
	DurationM int    `json:"durationM,omitempty"`
}

func (s *service) ensureNoteLimiter() *connections.NoteRateLimiter {
	s.notesMu.Lock()
	defer s.notesMu.Unlock()
	if s.noteLimiter == nil {
		s.noteLimiter = connections.NewNoteRateLimiter(connections.NoteRateLimitPerMinute, time.Minute)
	}
	return s.noteLimiter
}

func (s *service) ensureSyncScheduler() *model.SyncScheduler {
	s.notesMu.Lock()
	defer s.notesMu.Unlock()
	if s.syncScheduler == nil {
		s.syncScheduler = model.NewSyncScheduler()
	}
	return s.syncScheduler
}

func (s *service) appendPeerNote(entry peerNoteEntry) {
	s.notesMu.Lock()
	defer s.notesMu.Unlock()
	s.peerNotes = append([]peerNoteEntry{entry}, s.peerNotes...)
	if len(s.peerNotes) > maxStoredPeerNotes {
		s.peerNotes = s.peerNotes[:maxStoredPeerNotes]
	}
}

func (s *service) computeCurrentHealthReport() diagnostics.HealthScoreReport {
	in := diagnostics.HealthScoreInput{
		Now:        time.Now().UTC(),
		MinFreePct: -1,
	}
	if s.cfg != nil {
		guiCfg := s.cfg.GUI()
		in.HasGUIAuth = guiCfg.User != "" && guiCfg.Password != ""
		if s.lockMgr != nil {
			in.HasQuickLock = s.lockMgr.status(guiCfg).PINConfigured
		}

		var connStatsMap map[string]model.ConnectionStats
		if s.model != nil {
			if raw, ok := s.model.ConnectionStats()["connections"].(map[string]model.ConnectionStats); ok {
				connStatsMap = raw
			}
		}
		for _, dev := range s.cfg.Devices() {
			if dev.DeviceID == s.id {
				continue
			}
			if dev.Paused {
				in.DeviceLinks = append(in.DeviceLinks, "paused")
				continue
			}
			cs, ok := connStatsMap[dev.DeviceID.String()]
			if !ok || !cs.Connected {
				in.DeviceLinks = append(in.DeviceLinks, "disconnected")
				continue
			}
			if strings.Contains(strings.ToLower(cs.Type), "relay") {
				in.DeviceLinks = append(in.DeviceLinks, "relay")
			} else if cs.IsLocal {
				in.DeviceLinks = append(in.DeviceLinks, "direct-lan")
			} else {
				in.DeviceLinks = append(in.DeviceLinks, "direct-wan")
			}
		}

		for _, f := range s.cfg.Folders() {
			if f.Paused {
				continue
			}
			if s.model != nil {
				if errs, err := s.model.FolderErrors(f.ID); err == nil {
					in.FailedItemCount += len(errs)
				}
				if _, _, fErr := s.model.State(f.ID); fErr != nil {
					in.HasDiskError = true
				}
			}
			if _, err := os.Stat(f.Path); err == nil {
				if usage, uErr := disk.Usage(f.Path); uErr == nil && usage.Total > 0 {
					freePct := 100.0 - usage.UsedPercent
					if in.MinFreePct < 0 || freePct < in.MinFreePct {
						in.MinFreePct = freePct
					}
				}
			}
		}
	}
	if mgr := s.snapshotManager(); mgr != nil {
		if snaps, err := mgr.ListSnapshots(); err == nil && len(snaps) > 0 {
			in.LastBackupAt = snaps[0].CreatedAt
		}
	}
	return diagnostics.ComputeHealthScore(in)
}

func (s *service) getSyncDSHealthScore(w http.ResponseWriter, _ *http.Request) {
	sendJSON(w, s.computeCurrentHealthReport())
}

func (s *service) postSyncDSHealthFixAll(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}

	var actionsTaken []string
	if s.connectionsService != nil && s.cfg != nil {
		if upg, ok := s.connectionsService.(connections.DirectUpgrader); ok {
			for _, dev := range s.cfg.Devices() {
				if dev.DeviceID != s.id && !dev.Paused {
					if upg.ForceDirectUpgrade(dev.DeviceID) {
						actionsTaken = append(actionsTaken, "force_direct_upgrade:"+dev.DeviceID.Short().String())
					}
				}
			}
		}
	}

	// Run non-destructive Connection Doctor (UPnP + discovery refresh; firewall only if permitted).
	docDeps := diagnostics.DoctorDeps{
		IsWindows:      runtime.GOOS == "windows",
		RepairFirewall: doctorFirewallRepair,
	}
	if s.cfg != nil {
		docDeps.NATEnabled = func() bool { return s.cfg.Options().NATEnabled }
		docDeps.EnableNAT = func() error {
			waiter, err := s.cfg.Modify(func(c *config.Configuration) { c.Options.NATEnabled = true })
			if err != nil {
				return err
			}
			waiter.Wait()
			return s.cfg.Save()
		}
	}
	if s.discoverer != nil {
		docDeps.TriggerDiscovery = func(id protocol.DeviceID) {
			if trig, ok := s.discoverer.(discover.RefreshTriggerer); ok {
				trig.TriggerRefresh(id)
			}
		}
	}
	docCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	docRep := diagnostics.RunConnectionDoctor(docCtx, protocol.EmptyDeviceID, docDeps)
	cancel()
	if docRep.Success {
		actionsTaken = append(actionsTaken, "connection_doctor")
	}

	if mgr := s.snapshotManager(); mgr != nil {
		if _, err := mgr.CreateSnapshot(s.resolveBackupPaths(), "auto-health-fix", false, ""); err == nil {
			actionsTaken = append(actionsTaken, "config_snapshot")
		}
	}

	s.recordAudit("admin", roleAdmin, "health_fix_all", "/rest/syncds/health/fix-all", http.MethodPost, "success", strings.Join(actionsTaken, ","))
	sendJSON(w, map[string]any{
		"actionsTaken": actionsTaken,
		"health":       s.computeCurrentHealthReport(),
	})
}

func (s *service) getSyncDSNotes(w http.ResponseWriter, _ *http.Request) {
	s.notesMu.Lock()
	notes := slices.Clone(s.peerNotes)
	s.notesMu.Unlock()
	if notes == nil {
		notes = []peerNoteEntry{}
	}
	sendJSON(w, map[string]any{"notes": notes})
}

func (s *service) postSyncDSNotesSend(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req sendPeerNoteRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	devID, err := protocol.DeviceIDFromString(strings.TrimSpace(req.DeviceID))
	if err != nil || devID == s.id {
		writeJSONError(w, http.StatusBadRequest, errors.New("invalid target device ID"))
		return
	}
	payload := connections.PeerNotePayload{
		Type:     req.Type,
		FolderID: req.FolderID,
		Message:  req.Message,
		SentAt:   time.Now().UTC(),
	}
	if err := connections.ValidatePeerNotePayload(&payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	messenger, ok := s.connectionsService.(connections.NoteMessenger)
	if !ok {
		writeJSONError(w, http.StatusServiceUnavailable, errors.New("peer note transport unavailable"))
		return
	}
	var addrs []string
	var devName string
	if s.cfg != nil {
		if dc, found := s.cfg.Device(devID); found {
			devName = dc.Name
			for _, a := range dc.Addresses {
				if a != "" && a != "dynamic" {
					addrs = append(addrs, a)
				}
			}
		}
	}
	if s.discoverer != nil {
		if looked, lErr := s.discoverer.Lookup(r.Context(), devID); lErr == nil {
			addrs = append(addrs, looked...)
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := messenger.SendPeerNote(ctx, devID, addrs, payload); err != nil {
		writeJSONError(w, http.StatusBadGateway, err)
		return
	}

	entry := peerNoteEntry{
		ID:         time.Now().UTC().Format("20060102150405.000000"),
		Direction:  "out",
		DeviceID:   devID.String(),
		DeviceName: devName,
		Type:       payload.Type,
		FolderID:   payload.FolderID,
		Message:    payload.Message,
		SentAt:     payload.SentAt,
		ReceivedAt: time.Now().UTC(),
	}
	s.appendPeerNote(entry)
	sendJSON(w, map[string]any{"sent": true, "entry": entry})
}

func (s *service) handleNoteConnection(_ context.Context, stream connections.PairStream, cs tls.ConnectionState) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(10 * time.Second))

	if len(cs.PeerCertificates) != 1 {
		_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: false, Error: "client certificate required"})
		return
	}
	peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
	if peerID == s.id || s.cfg == nil {
		_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: false, Error: "unauthorized device"})
		return
	}
	devCfg, paired := s.cfg.Device(peerID)
	if !paired {
		_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: false, Error: "only paired devices may send notes"})
		return
	}
	if !s.ensureNoteLimiter().Allow(peerID, time.Now()) {
		_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: false, Error: "rate limit exceeded (max 10/min)"})
		return
	}

	var payload connections.PeerNotePayload
	if err := connections.ReadPairJSONLine(stream, &payload); err != nil {
		_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: false, Error: "invalid note payload"})
		return
	}
	if err := connections.ValidatePeerNotePayload(&payload); err != nil {
		_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: false, Error: err.Error()})
		return
	}

	if payload.Type == "urgent_sync" && s.model != nil {
		if fCfg, ok := s.cfg.Folder(payload.FolderID); ok && fCfg.SharedWith(peerID) {
			_ = s.model.ScanFolderSubdirs(payload.FolderID, nil)
		}
	}

	entry := peerNoteEntry{
		ID:         time.Now().UTC().Format("20060102150405.000000"),
		Direction:  "in",
		DeviceID:   peerID.String(),
		DeviceName: devCfg.Name,
		Type:       payload.Type,
		FolderID:   payload.FolderID,
		Message:    payload.Message,
		SentAt:     payload.SentAt,
		ReceivedAt: time.Now().UTC(),
	}
	s.appendPeerNote(entry)
	if s.evLogger != nil {
		s.evLogger.Log(events.StateChanged, map[string]any{
			"syncdsNote": entry,
		})
	}
	_ = connections.WritePairJSONLine(stream, connections.PeerNoteAck{Accepted: true})
}

func (s *service) postSyncDSFolderOverrideSchedule(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req overrideScheduleRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	folderID := strings.TrimSpace(req.Folder)
	if folderID == "" || s.cfg == nil {
		writeJSONError(w, http.StatusBadRequest, errors.New("folder is required"))
		return
	}
	if _, ok := s.cfg.Folder(folderID); !ok {
		writeJSONError(w, http.StatusNotFound, errors.New("folder not found"))
		return
	}

	dur := time.Hour
	if req.DurationM > 0 && req.DurationM <= 24*60 {
		dur = time.Duration(req.DurationM) * time.Minute
	}
	until := s.ensureSyncScheduler().SetManualOverride(folderID, dur, time.Now())

	waiter, err := s.cfg.Modify(func(c *config.Configuration) {
		for i := range c.Folders {
			if c.Folders[i].ID == folderID {
				c.Folders[i].Paused = false
				return
			}
		}
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	_ = s.cfg.Save()

	if s.model != nil {
		_ = s.model.ScanFolderSubdirs(folderID, nil)
	}
	sendJSON(w, map[string]any{
		"overridden":    true,
		"folder":        folderID,
		"overrideUntil": until,
	})
}
