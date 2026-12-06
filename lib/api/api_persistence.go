// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
)

// DaemonStatus summarizes Syncthing's persistence, auto-start, and Windows
// service state for the Web GUI and API consumers.
type DaemonStatus struct {
	Platform         string                 `json:"platform"`
	Mode             string                 `json:"mode"`
	AlwaysOnEnabled  bool                   `json:"alwaysOnEnabled"`
	AutoStart        osutil.AutoStartStatus `json:"autoStart"`
	Service          osutil.ServiceStatus   `json:"service"`
	CanManageService bool                   `json:"canManageService"`
}

type autoStartUpdateRequest struct {
	Enabled bool `json:"enabled"`
}

type daemonUpdateRequest struct {
	Action          string `json:"action,omitempty"`
	AlwaysOnEnabled *bool  `json:"alwaysOnEnabled,omitempty"`
	Elevate         bool   `json:"elevate,omitempty"`
}

type daemonActionResponse struct {
	DaemonStatus
	ElevationRequested bool `json:"elevationRequested,omitempty"`
}

func resolveLaunchDirArgs() []string {
	confDir := filepath.Clean(locations.GetBaseDir(locations.ConfigBaseDir))
	dataDir := filepath.Clean(locations.GetBaseDir(locations.DataBaseDir))
	if confDir == "" && dataDir == "" {
		return nil
	}
	if confDir == dataDir && confDir != "." {
		return []string{"--home=" + confDir}
	}
	var args []string
	if confDir != "" && confDir != "." {
		args = append(args, "--config="+confDir)
	}
	if dataDir != "" && dataDir != "." {
		args = append(args, "--data="+dataDir)
	}
	return args
}

func (s *service) autoStartManager() osutil.AutoStartManager {
	if s.autoStartMgr != nil {
		return s.autoStartMgr
	}
	return osutil.DefaultAutoStartManager("SyncDS")
}

func (s *service) serviceManager() osutil.ServiceManager {
	if s.serviceMgr != nil {
		return s.serviceMgr
	}
	return osutil.DefaultServiceManager(osutil.DefaultServiceName)
}

func (s *service) buildDaemonStatus(r *http.Request) DaemonStatus {
	ctx := r.Context()
	autoStart, err := s.autoStartManager().Status(ctx)
	if err != nil {
		autoStart.Supported = runtime.GOOS == "windows"
	}
	svcStatus, err := s.serviceManager().Status(ctx)
	if err != nil {
		svcStatus.Supported = runtime.GOOS == "windows"
	}
	alwaysOn := s.cfg.Options().AlwaysOnMode

	mode := "standard"
	switch {
	case svcStatus.IsWindowsService || (svcStatus.Installed && svcStatus.Running):
		mode = "service"
	case alwaysOn:
		mode = "watchdog"
	}

	return DaemonStatus{
		Platform:         runtime.GOOS,
		Mode:             mode,
		AlwaysOnEnabled:  alwaysOn,
		AutoStart:        autoStart,
		Service:          svcStatus,
		CanManageService: svcStatus.IsElevated,
	}
}

func (s *service) getSystemAutoStart(w http.ResponseWriter, r *http.Request) {
	status, err := s.autoStartManager().Status(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sendJSON(w, status)
}

func (s *service) postSystemAutoStart(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req autoStartUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mgr := s.autoStartManager()
	if err := mgr.SetEnabled(r.Context(), req.Enabled, resolveLaunchDirArgs()); err != nil {
		if errors.Is(err, osutil.ErrAutoStartUnsupported) {
			http.Error(w, err.Error(), http.StatusNotImplemented)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	status, err := mgr.Status(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sendJSON(w, status)
}

func (s *service) getSystemDaemon(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, s.buildDaemonStatus(r))
}

func (s *service) postSystemDaemon(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req daemonUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.AlwaysOnEnabled != nil {
		target := *req.AlwaysOnEnabled
		waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
			cfg.Options.AlwaysOnMode = target
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		waiter.Wait()
		if err := s.cfg.Save(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if req.Action == "" {
		sendJSON(w, daemonActionResponse{DaemonStatus: s.buildDaemonStatus(r)})
		return
	}

	svcMgr := s.serviceManager()
	ctx := r.Context()
	exePath, exeErr := os.Executable()
	dirArgs := resolveLaunchDirArgs()

	var actionErr error
	switch req.Action {
	case "install":
		if exeErr != nil {
			http.Error(w, exeErr.Error(), http.StatusInternalServerError)
			return
		}
		actionErr = svcMgr.Install(ctx, exePath, dirArgs)
	case "uninstall":
		actionErr = svcMgr.Uninstall(ctx)
	case "start":
		actionErr = svcMgr.Start(ctx)
	case "stop":
		actionErr = svcMgr.Stop(ctx)
	case "installAndStart":
		if exeErr != nil {
			http.Error(w, exeErr.Error(), http.StatusInternalServerError)
			return
		}
		actionErr = svcMgr.Install(ctx, exePath, dirArgs)
		if actionErr == nil {
			actionErr = svcMgr.Start(ctx)
		}
	default:
		http.Error(w, "unsupported daemon action: "+req.Action, http.StatusBadRequest)
		return
	}

	if actionErr != nil {
		if errors.Is(actionErr, osutil.ErrServiceUnsupported) {
			http.Error(w, actionErr.Error(), http.StatusNotImplemented)
			return
		}
		if errors.Is(actionErr, osutil.ErrElevationRequired) {
			if req.Elevate && exeErr == nil {
				elevatedArgs := buildElevatedServiceArgs(req.Action, dirArgs)
				if err := osutil.RunElevated(exePath, elevatedArgs); err != nil {
					http.Error(w, err.Error(), http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusAccepted)
				sendJSON(w, daemonActionResponse{
					DaemonStatus:       s.buildDaemonStatus(r),
					ElevationRequested: true,
				})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":             actionErr.Error(),
				"elevationRequired": true,
			})
			return
		}
		http.Error(w, actionErr.Error(), http.StatusInternalServerError)
		return
	}

	sendJSON(w, daemonActionResponse{DaemonStatus: s.buildDaemonStatus(r)})
}

func buildElevatedServiceArgs(action string, dirArgs []string) []string {
	var args []string
	args = append(args, dirArgs...)
	switch action {
	case "installAndStart":
		args = append(args, "service", "install", "--start")
	default:
		args = append(args, "service", action)
	}
	return args
}
