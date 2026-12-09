// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/svcutil"
)

type DiskTelemetry struct {
	Mount   string  `json:"mount"`
	TotalGB float64 `json:"totalGb"`
	FreeGB  float64 `json:"freeGb"`
	UsedPct int     `json:"usedPct"`
}

type RemoteTelemetry struct {
	Hostname    string          `json:"hostname"`
	OS          string          `json:"os"`
	CPUCores    int             `json:"cpuCores"`
	MemoryTotalMB uint64        `json:"memoryTotalMb"`
	MemoryUsedMB  uint64        `json:"memoryUsedMb"`
	MemoryPct   int             `json:"memoryPct"`
	UptimeSec   uint64          `json:"uptimeSec"`
	Disks       []DiskTelemetry `json:"disks"`
	MacAddress  string          `json:"macAddress,omitempty"`
	LanURL      string          `json:"lanUrl,omitempty"`
	WanURL      string          `json:"wanUrl,omitempty"`
	WanURLs     []string        `json:"wanUrls,omitempty"`
}

type RemoteAuditEntry struct {
	ID         int64     `json:"id"`
	Command    string    `json:"command"`
	RemoteAddr string    `json:"remoteAddr"`
	Status     string    `json:"status"`
	Timestamp  time.Time `json:"timestamp"`
}

var (
	remoteAuditMu  sync.Mutex
	remoteAuditSeq int64
	remoteAuditLog []RemoteAuditEntry

	// remotePowerExec is overridden in unit tests to avoid invoking OS power actions.
	remotePowerExec = executeHostPowerCommand
)

func appendRemoteAudit(cmd, remoteAddr, status string) {
	remoteAuditMu.Lock()
	defer remoteAuditMu.Unlock()
	remoteAuditSeq++
	entry := RemoteAuditEntry{
		ID:         remoteAuditSeq,
		Command:    cmd,
		RemoteAddr: remoteAddr,
		Status:     status,
		Timestamp:  time.Now().UTC(),
	}
	remoteAuditLog = append(remoteAuditLog, entry)
	if len(remoteAuditLog) > 50 {
		remoteAuditLog = remoteAuditLog[len(remoteAuditLog)-50:]
	}
}

func snapshotRemoteAudit() []RemoteAuditEntry {
	remoteAuditMu.Lock()
	defer remoteAuditMu.Unlock()
	out := make([]RemoteAuditEntry, len(remoteAuditLog))
	for i := range remoteAuditLog {
		// Return newest first
		out[i] = remoteAuditLog[len(remoteAuditLog)-1-i]
	}
	return out
}

func (s *service) getSyncDSRemoteTelemetry(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	host, _ := os.Hostname()
	bundle := s.buildMonitorBundle(r)
	lanURL, _ := bundle["lanUrl"].(string)
	wanURL, _ := bundle["wanUrl"].(string)
	wanURLs, _ := bundle["wanUrls"].([]string)
	macAddr, _ := bundle["macAddress"].(string)

	memTotal, memUsed, uptime, disks := readSystemHardwareStats()
	memPct := 0
	if memTotal > 0 {
		memPct = int((memUsed * 100) / memTotal)
	}

	sendJSON(w, RemoteTelemetry{
		Hostname:      host,
		OS:            runtime.GOOS + "/" + runtime.GOARCH,
		CPUCores:      runtime.NumCPU(),
		MemoryTotalMB: memTotal,
		MemoryUsedMB:  memUsed,
		MemoryPct:     memPct,
		UptimeSec:     uptime,
		Disks:         disks,
		MacAddress:    macAddr,
		LanURL:        lanURL,
		WanURL:        wanURL,
		WanURLs:       wanURLs,
	})
}

func (s *service) getSyncDSRemoteAudit(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	sendJSON(w, map[string]any{
		"entries": snapshotRemoteAudit(),
	})
}

func (s *service) postSyncDSRemotePower(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	cmd := strings.TrimSpace(strings.ToLower(req.Command))
	switch cmd {
	case "lock", "sleep", "restart", "shutdown":
		if err := remotePowerExec(cmd); err != nil {
			appendRemoteAudit(cmd, r.RemoteAddr, "error: "+err.Error())
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		appendRemoteAudit(cmd, r.RemoteAddr, "executed")
		sendJSON(w, map[string]any{"ok": true, "command": cmd})

	case "restart_syncds":
		appendRemoteAudit(cmd, r.RemoteAddr, "restarting")
		s.flushResponse(fmt.Sprintf(`{"ok":true,"command":%q}`, cmd), w)
		s.fatal(&svcutil.FatalErr{
			Err:    errors.New("restart_syncds requested from remote monitor"),
			Status: svcutil.ExitRestart,
		})

	default:
		appendRemoteAudit(cmd, r.RemoteAddr, "rejected")
		writeJSONError(w, http.StatusBadRequest, errors.New("unsupported power command"))
	}
}
