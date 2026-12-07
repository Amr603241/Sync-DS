// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/discover"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/protocol"
)

// doctorFirewallRepair is overridable in tests to avoid touching the host firewall.
var doctorFirewallRepair = func() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return osutil.EnsureSyncDSFirewallRules(exe)
}

type autoFixRequest struct {
	DeviceID string `json:"deviceID,omitempty"`
}

func (s *service) postSyncDSDiagnosticsAutoFix(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req autoFixRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	devID := protocol.EmptyDeviceID
	if raw := strings.TrimSpace(req.DeviceID); raw != "" {
		id, err := protocol.DeviceIDFromString(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		devID = id
	}

	deps := diagnostics.DoctorDeps{
		IsWindows:      runtime.GOOS == "windows",
		RepairFirewall: doctorFirewallRepair,
	}
	if s.cfg != nil {
		deps.NATEnabled = func() bool { return s.cfg.Options().NATEnabled }
		deps.EnableNAT = func() error {
			waiter, err := s.cfg.Modify(func(c *config.Configuration) {
				c.Options.NATEnabled = true
			})
			if err != nil {
				return err
			}
			waiter.Wait()
			return s.cfg.Save()
		}
	}
	if s.connectionsService != nil {
		deps.NATType = s.connectionsService.NATType
		if upg, ok := s.connectionsService.(connections.DirectUpgrader); ok {
			deps.ForceDirectUpgrade = upg.ForceDirectUpgrade
		}
	}
	if s.discoverer != nil {
		deps.TriggerDiscovery = func(id protocol.DeviceID) {
			if trig, ok := s.discoverer.(discover.RefreshTriggerer); ok {
				trig.TriggerRefresh(id)
			}
			if ann, ok := s.discoverer.(discover.AnnounceTriggerer); ok {
				ann.TriggerAnnounce()
			}
		}
	} else {
		deps.TriggerDiscovery = func(protocol.DeviceID) {}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	rep := diagnostics.RunConnectionDoctor(ctx, devID, deps)

	outcome := "success"
	if !rep.Success {
		outcome = "partial"
	}
	s.recordAudit("admin", roleAdmin, "connection_doctor", "/rest/syncds/diagnostics/auto-fix", http.MethodPost, outcome, rep.DeviceID)
	sendJSON(w, rep)
}
