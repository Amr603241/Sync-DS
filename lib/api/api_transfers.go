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
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/discover"
	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

type liveTransferItem struct {
	Folder      string `json:"folder"`
	FolderLabel string `json:"folderLabel"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	Modified    string `json:"modified,omitempty"`
	State       string `json:"state"` // "inFlight" or "queued"
	Compression string `json:"compression,omitempty"`
}

type transferBoostRequest struct {
	Folder string `json:"folder"`
	File   string `json:"file"`
}

type bundleShareRequest struct {
	BundleID  string   `json:"bundleId"`
	DeviceIDs []string `json:"deviceIds"`
}

type deviceActionRequest struct {
	DeviceID  string `json:"deviceID"`
	DurationS int    `json:"durationS,omitempty"`
}

func (s *service) getSyncDSTransfersLive(w http.ResponseWriter, r *http.Request) {
	inFlight := make([]liveTransferItem, 0)
	queued := make([]liveTransferItem, 0)

	type folderTransferStat struct {
		ID         string `json:"id"`
		Label      string `json:"label"`
		InFlight   int    `json:"inFlight"`
		Queued     int    `json:"queued"`
		Compression string `json:"compression,omitempty"`
	}
	folderStats := make([]folderTransferStat, 0)

	if s.cfg != nil && s.model != nil {
		folders := s.cfg.Folders()
		for _, f := range folders {
			if f.Paused {
				continue
			}
			prog, qFiles, _, err := s.model.NeedFolderFiles(f.ID, 1, 25)
			if err != nil {
				continue
			}
			label := strings.TrimSpace(f.Label)
			if label == "" {
				label = f.ID
			}
			for _, pf := range prog {
				inFlight = append(inFlight, liveTransferItem{
					Folder:      f.ID,
					FolderLabel: label,
					Name:        pf.Name,
					Size:        pf.Size,
					Modified:    pf.ModTime().UTC().Format(time.RFC3339),
					State:       "inFlight",
				})
			}
			for _, qf := range qFiles {
				queued = append(queued, liveTransferItem{
					Folder:      f.ID,
					FolderLabel: label,
					Name:        qf.Name,
					Size:        qf.Size,
					Modified:    qf.ModTime().UTC().Format(time.RFC3339),
					State:       "queued",
				})
			}
			if len(prog) > 0 || len(qFiles) > 0 {
				folderStats = append(folderStats, folderTransferStat{
					ID:       f.ID,
					Label:    label,
					InFlight: len(prog),
					Queued:   len(qFiles),
				})
			}
		}
	}

	var totalInBytes, totalOutBytes int64
	if s.model != nil {
		if total, ok := s.model.ConnectionStats()["total"].(model.ConnectionStats); ok {
			totalInBytes = total.InBytesTotal
			totalOutBytes = total.OutBytesTotal
		}
	}

	sendJSON(w, map[string]any{
		"generatedAt":   time.Now().UTC(),
		"inFlight":      inFlight,
		"queued":        queued,
		"folderStats":   folderStats,
		"inBytesTotal":  totalInBytes,
		"outBytesTotal": totalOutBytes,
	})
}

func (s *service) postSyncDSTransfersBoost(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req transferBoostRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	folder := strings.TrimSpace(req.Folder)
	file := strings.TrimSpace(req.File)
	if folder == "" || file == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("folder and file are required"))
		return
	}
	if s.model == nil {
		writeJSONError(w, http.StatusServiceUnavailable, errors.New("model service unavailable"))
		return
	}
	s.model.BringToFront(folder, file)
	sendJSON(w, map[string]any{
		"boosted": true,
		"folder":  folder,
		"file":    file,
	})
}

func (s *service) getSyncDSBundles(w http.ResponseWriter, _ *http.Request) {
	var bundles []config.FolderBundleConfig
	if s.cfg != nil {
		bundles = append([]config.FolderBundleConfig(nil), s.cfg.Options().FolderBundles...)
	}
	if bundles == nil {
		bundles = []config.FolderBundleConfig{}
	}
	sendJSON(w, map[string]any{"bundles": bundles})
}

func (s *service) postSyncDSBundles(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req config.FolderBundleConfig
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if s.cfg == nil {
		writeJSONError(w, http.StatusServiceUnavailable, errors.New("config unavailable"))
		return
	}

	norm, err := backup.NormalizeFolderBundle(req, s.cfg.Folders())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		cfg.Options.FolderBundles = backup.UpsertFolderBundle(cfg.Options.FolderBundles, norm)
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	_ = s.cfg.Save()
	sendJSON(w, map[string]any{
		"bundle":  norm,
		"bundles": s.cfg.Options().FolderBundles,
	})
}

func (s *service) deleteSyncDSBundles(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" || s.cfg == nil {
		writeJSONError(w, http.StatusBadRequest, errors.New("bundle id is required"))
		return
	}

	removed := false
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		cfg.Options.FolderBundles, removed = backup.DeleteFolderBundle(cfg.Options.FolderBundles, id)
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	if !removed {
		writeJSONError(w, http.StatusNotFound, errors.New("bundle not found"))
		return
	}
	_ = s.cfg.Save()
	sendJSON(w, map[string]any{
		"deleted": true,
		"bundles": s.cfg.Options().FolderBundles,
	})
}

func (s *service) postSyncDSBundlesShare(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req bundleShareRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.BundleID) == "" || len(req.DeviceIDs) == 0 {
		writeJSONError(w, http.StatusBadRequest, errors.New("bundleId and deviceIds are required"))
		return
	}

	targetDevs := make([]protocol.DeviceID, 0, len(req.DeviceIDs))
	for _, rawID := range req.DeviceIDs {
		did, err := protocol.DeviceIDFromString(strings.TrimSpace(rawID))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		if did != s.id && !slices.Contains(targetDevs, did) {
			targetDevs = append(targetDevs, did)
		}
	}
	if len(targetDevs) == 0 {
		writeJSONError(w, http.StatusBadRequest, errors.New("at least one remote deviceID is required"))
		return
	}

	bundleFolders := backup.ResolveBundleFolderIDs(s.cfg.Options().FolderBundles, []string{req.BundleID})
	if len(bundleFolders) == 0 {
		writeJSONError(w, http.StatusNotFound, errors.New("bundle not found or empty"))
		return
	}

	sharedCount := 0
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		for i := range cfg.Folders {
			if !bundleFolders[cfg.Folders[i].ID] {
				continue
			}
			sharedCount++
			for _, devID := range targetDevs {
				already := false
				for _, fd := range cfg.Folders[i].Devices {
					if fd.DeviceID == devID {
						already = true
						break
					}
				}
				if !already {
					cfg.Folders[i].Devices = append(cfg.Folders[i].Devices, config.FolderDeviceConfiguration{
						DeviceID: devID,
					})
				}
			}
		}
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	waiter.Wait()
	_ = s.cfg.Save()
	sendJSON(w, map[string]any{
		"shared":        true,
		"bundleId":      req.BundleID,
		"foldersShared": sharedCount,
		"devicesCount":  len(targetDevs),
	})
}

func (s *service) postSyncDSDeviceUpgradeLink(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req deviceActionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	devID, err := protocol.DeviceIDFromString(strings.TrimSpace(req.DeviceID))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	if trig, ok := s.discoverer.(discover.RefreshTriggerer); ok {
		trig.TriggerRefresh(devID)
	}
	upgraded := false
	if upg, ok := s.connectionsService.(connections.DirectUpgrader); ok {
		upgraded = upg.ForceDirectUpgrade(devID)
	}

	sendJSON(w, map[string]any{
		"scheduled": upgraded,
		"deviceID":  devID.String(),
	})
}

func (s *service) postSyncDSDeviceBenchmark(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req deviceActionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	devID, err := protocol.DeviceIDFromString(strings.TrimSpace(req.DeviceID))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	bench, ok := s.connectionsService.(connections.Benchmarker)
	if !ok {
		writeJSONError(w, http.StatusServiceUnavailable, errors.New("benchmark service is unavailable"))
		return
	}

	dur := 2 * time.Second
	if req.DurationS > 0 {
		if req.DurationS > 15 {
			req.DurationS = 15
		}
		dur = time.Duration(req.DurationS) * time.Second
	}

	res, err := bench.BenchmarkDevice(r.Context(), devID, dur)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err)
		return
	}

	bestMbps := math.Max(res.DownloadMbps, res.UploadMbps)
	s.benchMetricsMu.Lock()
	if s.benchMetrics == nil {
		s.benchMetrics = make(map[protocol.DeviceID]diagnostics.DeviceBenchmarkMetric)
	}
	s.benchMetrics[devID] = diagnostics.DeviceBenchmarkMetric{
		RTTMs:        res.AvgRTTMs,
		MeasuredMbps: bestMbps,
	}
	s.benchMetricsMu.Unlock()

	sendJSON(w, res)
}
