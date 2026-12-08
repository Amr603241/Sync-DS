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
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/conflicts"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/model"
	"github.com/syncthing/syncthing/lib/protocol"
)

func (s *service) collectDiagnosticsInputs() (map[string]model.ConnectionStats, map[string]string, map[protocol.DeviceID][]string) {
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
	return conns, dialStatus, discoveryCache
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

	conns, dialStatus, discoveryCache := s.collectDiagnosticsInputs()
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

func (s *service) getSyncDSFleetSummary(w http.ResponseWriter, r *http.Request) {
	conns, dialStatus, discoveryCache := s.collectDiagnosticsInputs()
	devices := s.cfg.Devices()
	folders := s.cfg.Folders()
	completions := make(map[protocol.DeviceID]diagnostics.FleetCompletionInput, len(devices))

	if s.model != nil {
		for devID := range devices {
			if devID == s.id {
				continue
			}
			var agg diagnostics.FleetCompletionInput
			var folderHits int
			for _, f := range folders {
				sharedWithDev := false
				for _, fd := range f.Devices {
					if fd.DeviceID == devID {
						sharedWithDev = true
						break
					}
				}
				if !sharedWithDev {
					continue
				}
				comp, err := s.model.Completion(devID, f.ID)
				if err != nil {
					continue
				}
				folderHits++
				agg.GlobalBytes += comp.GlobalBytes
				agg.NeedBytes += comp.NeedBytes
				agg.NeedItems += comp.NeedItems
				agg.CompletionPct += comp.CompletionPct
			}
			switch {
			case agg.GlobalBytes > 0:
				done := float64(agg.GlobalBytes-agg.NeedBytes) / float64(agg.GlobalBytes) * 100
				if done < 0 {
					done = 0
				} else if done > 100 {
					done = 100
				}
				agg.CompletionPct = done
			case folderHits > 0:
				agg.CompletionPct /= float64(folderHits)
			default:
				agg.CompletionPct = 100
			}
			completions[devID] = agg
		}
	}

	conflictCount := 0
	if scanRes, err := conflicts.Scan(r.Context(), folders, ""); err == nil {
		conflictCount = len(scanRes.Conflicts)
	}

	natType := ""
	if s.connectionsService != nil {
		natType = s.connectionsService.NATType()
	}

	s.benchMetricsMu.RLock()
	var benchmarks map[protocol.DeviceID]diagnostics.DeviceBenchmarkMetric
	if len(s.benchMetrics) > 0 {
		benchmarks = make(map[protocol.DeviceID]diagnostics.DeviceBenchmarkMetric, len(s.benchMetrics))
		for k, v := range s.benchMetrics {
			benchmarks[k] = v
		}
	}
	s.benchMetricsMu.RUnlock()

	summary := diagnostics.BuildFleetSummary(diagnostics.FleetInput{
		LocalID:        s.id,
		Devices:        devices,
		Options:        s.cfg.Options(),
		NATType:        natType,
		Connections:    conns,
		DialStatus:     dialStatus,
		DiscoveryCache: discoveryCache,
		Completions:    completions,
		Benchmarks:     benchmarks,
		ConflictCount:  conflictCount,
		FolderCount:    len(folders),
		Now:            time.Now().UTC(),
	})
	sendJSON(w, summary)
}

func (s *service) buildPortTargets() []diagnostics.PortTarget {
	targets := make([]diagnostics.PortTarget, 0, 4)

	guiPort := 8384
	guiAddr := s.cfg.GUI().Address()
	if _, pStr, err := net.SplitHostPort(guiAddr); err == nil {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			guiPort = p
		}
	}
	targets = append(targets, diagnostics.PortTarget{Port: guiPort, Role: "gui", Protocol: "tcp"})

	opts := s.cfg.Options()
	seenSync := make(map[int]bool)
	for _, rawAddr := range opts.RawListenAddresses {
		p := 0
		if rawAddr == "default" {
			p = 22000
		} else if u, err := url.Parse(rawAddr); err == nil && u.Port() != "" {
			p, _ = strconv.Atoi(u.Port())
		}
		if p > 0 && !seenSync[p] {
			seenSync[p] = true
			targets = append(targets, diagnostics.PortTarget{Port: p, Role: "sync", Protocol: "tcp"})
		}
	}
	if len(seenSync) == 0 {
		targets = append(targets, diagnostics.PortTarget{Port: 22000, Role: "sync", Protocol: "tcp"})
	}

	if opts.LocalAnnEnabled && opts.LocalAnnPort > 0 {
		targets = append(targets, diagnostics.PortTarget{Port: opts.LocalAnnPort, Role: "discovery", Protocol: "udp"})
	}
	return targets
}

func (s *service) getSyncDSPortsDiagnose(w http.ResponseWriter, r *http.Request) {
	report := diagnostics.DiagnosePorts(r.Context(), os.Getpid(), s.buildPortTargets())
	sendJSON(w, report)
}

type resolveGUIPortRequest struct {
	TargetPort int `json:"targetPort,omitempty"`
}

func (s *service) postSyncDSPortsResolveGUI(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req resolveGUIPortRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil && err != io.EOF {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	nextPort := req.TargetPort
	if nextPort <= 0 {
		report := diagnostics.DiagnosePorts(r.Context(), os.Getpid(), s.buildPortTargets())
		for _, p := range report.Ports {
			if p.Role == "gui" && p.SuggestedPort > 0 {
				nextPort = p.SuggestedPort
				break
			}
		}
		if nextPort <= 0 {
			nextPort = diagnostics.FindNextAvailablePort("tcp", 8384, nil)
		}
	}
	if nextPort < 1024 || nextPort > 65535 {
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("no valid fallback port available (%d)", nextPort))
		return
	}

	curAddr := s.cfg.GUI().Address()
	host, _, err := net.SplitHostPort(curAddr)
	if err != nil || host == "" {
		host = "127.0.0.1"
	}
	newAddr := net.JoinHostPort(host, strconv.Itoa(nextPort))

	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		cfg.GUI.RawAddress = newAddr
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

	scheme := "http"
	if s.cfg.GUI().UseTLS() {
		scheme = "https"
	}
	sendJSON(w, map[string]any{
		"address":         newAddr,
		"port":            nextPort,
		"url":             scheme + "://" + newAddr,
		"requiresRestart": true,
	})
}

func (s *service) buildStorageInputs() []diagnostics.FolderStorageInput {
	folders := s.cfg.Folders()
	inputs := make([]diagnostics.FolderStorageInput, 0, len(folders))
	for _, f := range folders {
		inputs = append(inputs, diagnostics.FolderStorageInput{
			ID:             f.ID,
			Label:          f.Label,
			Path:           f.Path,
			MinDiskFreePct: f.MinDiskFree.BaseValue(),
		})
	}
	return inputs
}

func (s *service) getSyncDSStorageHealth(w http.ResponseWriter, _ *http.Request) {
	report := diagnostics.AnalyzeStorageHealth(s.buildStorageInputs(), time.Now())
	sendJSON(w, report)
}

type storagePruneRequest struct {
	FolderID      string `json:"folderId,omitempty"`
	OlderThanDays int    `json:"olderThanDays"`
	DryRun        bool   `json:"dryRun"`
}

func (s *service) postSyncDSStoragePrune(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req storagePruneRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if req.OlderThanDays <= 0 {
		req.OlderThanDays = 30
	}
	res, err := diagnostics.PruneOldVersions(s.buildStorageInputs(), strings.TrimSpace(req.FolderID), req.OlderThanDays, req.DryRun, time.Now())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	sendJSON(w, res)
}

type folderOpenRequest struct {
	FolderID string `json:"folderId"`
}

func isLoopbackRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	// Reject proxied remote clients even if reverse proxy sits on localhost.
	if strings.TrimSpace(r.Header.Get("X-Forwarded-For")) != "" || strings.TrimSpace(r.Header.Get("Forwarded")) != "" {
		return false
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func validateOpenableLocalDir(dirPath string) (string, error) {
	raw := strings.TrimSpace(dirPath)
	if raw == "" {
		return "", fmt.Errorf("folder path is empty")
	}
	if strings.HasPrefix(raw, `\\`) || strings.HasPrefix(raw, `//`) {
		return "", fmt.Errorf("network/UNC paths cannot be opened automatically")
	}
	clean := filepath.Clean(raw)
	if !filepath.IsAbs(clean) || strings.HasPrefix(clean, `\\`) {
		return "", fmt.Errorf("folder path must be an absolute local directory")
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("folder path inaccessible: %w", err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("folder path is not a directory")
	}
	return clean, nil
}

func openLocalFolderInOS(dirPath string) error {
	clean, err := validateOpenableLocalDir(dirPath)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", clean)
	case "darwin":
		cmd = exec.Command("open", "--", clean)
	default:
		cmd = exec.Command("xdg-open", "--", clean)
	}
	return cmd.Start()
}

func (s *service) postSyncDSFolderOpen(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	if !isLoopbackRequest(r) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"remoteClient": true,
			"error":        "Opening local folders is restricted to localhost sessions; copy the folder path instead",
		})
		return
	}
	var req folderOpenRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	folderID := strings.TrimSpace(req.FolderID)
	if folderID == "" {
		writeJSONError(w, http.StatusBadRequest, fmt.Errorf("folderId is required"))
		return
	}
	folderCfg, ok := s.cfg.Folder(folderID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Errorf("folder %q not found", folderID))
		return
	}
	if !s.requireVaultUnlock(w, r, folderID) {
		return
	}
	cleanDir, err := validateOpenableLocalDir(folderCfg.Path)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	opener := s.openFolderFn
	if opener == nil {
		opener = openLocalFolderInOS
	}
	if err := opener(cleanDir); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	sendJSON(w, map[string]any{
		"opened":   true,
		"folderId": folderCfg.ID,
		"path":     folderCfg.Path,
	})
}
