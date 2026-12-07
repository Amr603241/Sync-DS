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
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/svcutil"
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
	Enabled     *bool `json:"enabled,omitempty"`
	TrayEnabled *bool `json:"trayEnabled,omitempty"`
}

type daemonUpdateRequest struct {
	Action          string `json:"action,omitempty"`
	AlwaysOnEnabled *bool  `json:"alwaysOnEnabled,omitempty"`
	Elevate         bool   `json:"elevate,omitempty"`
	ServiceHomeMode string `json:"serviceHomeMode,omitempty"`
}

type daemonActionResponse struct {
	DaemonStatus
	ElevationRequested bool `json:"elevationRequested,omitempty"`
	ElevationCancelled bool `json:"elevationCancelled,omitempty"`
	HandoffRestarting  bool `json:"handoffRestarting,omitempty"`
}

func resolveLaunchDirArgs() []string {
	exePath, _ := os.Executable()
	return osutil.ResolveServiceDirArgs(osutil.ServiceDirOptions{
		ExePath: exePath,
		ConfDir: locations.GetBaseDir(locations.ConfigBaseDir),
		DataDir: locations.GetBaseDir(locations.DataBaseDir),
	})
}

func resolveServiceLaunchDirArgs(mode, exePath string) []string {
	return osutil.ResolveServiceDirArgs(osutil.ServiceDirOptions{
		OverrideHome: mode,
		ExePath:      exePath,
		ConfDir:      locations.GetBaseDir(locations.ConfigBaseDir),
		DataDir:      locations.GetBaseDir(locations.DataBaseDir),
	})
}

func (s *service) elevateServiceCommand(ctx context.Context, exePath string, args []string) (osutil.ElevationResult, error) {
	if s.runElevated != nil {
		return s.runElevated(ctx, exePath, args)
	}
	return osutil.RunElevatedServiceWithResult(ctx, exePath, args)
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

func (s *service) postSystemAutoStart(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req autoStartUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mgr := s.autoStartManager()
	dirArgs := resolveLaunchDirArgs()
	if req.Enabled != nil {
		if err := mgr.SetEnabled(r.Context(), *req.Enabled, dirArgs); err != nil {
			if errors.Is(err, osutil.ErrAutoStartUnsupported) {
				http.Error(w, err.Error(), http.StatusNotImplemented)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if req.TrayEnabled != nil {
		if err := mgr.SetTrayEnabled(r.Context(), *req.TrayEnabled, dirArgs); err != nil {
			if errors.Is(err, osutil.ErrAutoStartUnsupported) {
				http.Error(w, err.Error(), http.StatusNotImplemented)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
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

	homeMode := strings.ToLower(strings.TrimSpace(req.ServiceHomeMode))
	switch homeMode {
	case "", "shared", "portable":
		req.ServiceHomeMode = homeMode
	default:
		http.Error(w, "invalid serviceHomeMode; only 'shared' or 'portable' are allowed via API", http.StatusBadRequest)
		return
	}

	svcMgr := s.serviceManager()
	ctx := r.Context()
	exePath, exeErr := os.Executable()
	dirArgs := resolveServiceLaunchDirArgs(req.ServiceHomeMode, exePath)
	curSvcStatus, _ := svcMgr.Status(ctx)
	useHandoff := s.shouldUseServiceHandoff(req.Action, curSvcStatus, dirArgs)
	selfServiceAsync := s.shouldUseSelfServiceAsync(req.Action, curSvcStatus)
	handoffPID := 0
	if useHandoff {
		handoffPID = os.Getpid()
		// Prevent user-session desktop autostart from fighting the Windows service on reboot.
		_ = s.autoStartManager().SetEnabled(ctx, false, nil)
	}

	var actionErr error
	switch req.Action {
	case "install":
		if exeErr != nil {
			http.Error(w, exeErr.Error(), http.StatusInternalServerError)
			return
		}
		actionErr = svcMgr.Install(ctx, exePath, dirArgs)
	case "repair":
		if exeErr != nil {
			http.Error(w, exeErr.Error(), http.StatusInternalServerError)
			return
		}
		if selfServiceAsync {
			args := append(append([]string(nil), dirArgs...), "service", "repair", "--start")
			if mode := strings.TrimSpace(req.ServiceHomeMode); mode != "" {
				args = append(args, "--service-home="+mode)
			}
			s.scheduleDetachedServiceAction(exePath, args)
			sendJSON(w, daemonActionResponse{
				DaemonStatus:      s.buildDaemonStatus(r),
				HandoffRestarting: true,
			})
			return
		}
		actionErr = svcMgr.Repair(ctx, exePath, dirArgs)
		if actionErr == nil {
			if useHandoff {
				actionErr = launchDirectHandoffStart(exePath, dirArgs, handoffPID)
			} else {
				actionErr = svcMgr.Start(ctx)
			}
		}
	case "uninstall":
		if selfServiceAsync && exeErr == nil {
			s.scheduleDetachedServiceAction(exePath, []string{"service", "uninstall"})
			sendJSON(w, daemonActionResponse{DaemonStatus: s.buildDaemonStatus(r)})
			return
		}
		actionErr = svcMgr.Uninstall(ctx)
	case "start":
		if useHandoff && exeErr == nil {
			if !curSvcStatus.IsElevated {
				actionErr = osutil.ErrElevationRequired
			} else {
				actionErr = launchDirectHandoffStart(exePath, dirArgs, handoffPID)
			}
		} else {
			actionErr = svcMgr.Start(ctx)
		}
	case "stop":
		if selfServiceAsync && exeErr == nil {
			s.scheduleDetachedServiceAction(exePath, []string{"service", "stop"})
			sendJSON(w, daemonActionResponse{DaemonStatus: s.buildDaemonStatus(r)})
			return
		}
		actionErr = svcMgr.Stop(ctx)
	case "installAndStart":
		if exeErr != nil {
			http.Error(w, exeErr.Error(), http.StatusInternalServerError)
			return
		}
		actionErr = svcMgr.Install(ctx, exePath, dirArgs)
		if actionErr == nil {
			if useHandoff {
				actionErr = launchDirectHandoffStart(exePath, dirArgs, handoffPID)
			} else {
				actionErr = svcMgr.Start(ctx)
			}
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
				elevatedArgs := buildElevatedServiceArgs(req.Action, req.ServiceHomeMode, dirArgs, handoffPID)
				res, err := s.elevateServiceCommand(ctx, exePath, elevatedArgs)
				if err != nil {
					if errors.Is(err, osutil.ErrElevationCancelled) {
						writeJSONStatus(w, http.StatusForbidden, map[string]any{
							"error":              err.Error(),
							"elevationRequired":  true,
							"elevationCancelled": true,
						})
						return
					}
					writeJSONStatus(w, http.StatusInternalServerError, map[string]any{
						"error":           err.Error(),
						"elevationFailed": true,
						"exitCode":        res.ExitCode,
						"output":          res.Output,
					})
					return
				}
				if useHandoff {
					s.scheduleServiceHandoffShutdown()
				}
				sendJSON(w, daemonActionResponse{
					DaemonStatus:       s.buildDaemonStatus(r),
					ElevationRequested: true,
					HandoffRestarting:  useHandoff,
				})
				return
			}
			writeJSONStatus(w, http.StatusForbidden, map[string]any{
				"error":             actionErr.Error(),
				"elevationRequired": true,
			})
			return
		}
		http.Error(w, actionErr.Error(), http.StatusInternalServerError)
		return
	}

	if useHandoff {
		s.scheduleServiceHandoffShutdown()
	}
	sendJSON(w, daemonActionResponse{
		DaemonStatus:      s.buildDaemonStatus(r),
		HandoffRestarting: useHandoff,
	})
}

func (s *service) shouldUseSelfServiceAsync(action string, svcStatus osutil.ServiceStatus) bool {
	if s.exitChan == nil || !svcStatus.Supported || !svcStatus.IsWindowsService {
		return false
	}
	return action == "repair" || action == "stop" || action == "uninstall"
}

func (s *service) scheduleDetachedServiceAction(exePath string, args []string) {
	time.AfterFunc(250*time.Millisecond, func() {
		_ = osutil.LaunchDetachedCommand(exePath, args)
	})
}

func (s *service) shouldUseServiceHandoff(action string, svcStatus osutil.ServiceStatus, dirArgs []string) bool {
	if s.exitChan == nil || !svcStatus.Supported || svcStatus.IsWindowsService {
		return false
	}
	if action != "start" && action != "installAndStart" && action != "repair" {
		return false
	}
	targetHome := osutil.ExtractServiceHomeDir(dirArgs)
	curData := filepath.Clean(locations.GetBaseDir(locations.DataBaseDir))
	if targetHome == "" || curData == "" || curData == "." {
		return true
	}
	return strings.EqualFold(filepath.Clean(targetHome), curData)
}

func launchDirectHandoffStart(exePath string, dirArgs []string, waitPID int) error {
	var args []string
	args = append(args, dirArgs...)
	args = append(args, "service", "handoff-start", "--wait-pid="+strconv.Itoa(waitPID))
	if homeDir := osutil.ExtractServiceHomeDir(dirArgs); homeDir != "" {
		args = append(args, "--service-home="+homeDir)
	}
	return osutil.LaunchDetachedCommand(exePath, args)
}

func (s *service) scheduleServiceHandoffShutdown() {
	if s.exitChan == nil {
		return
	}
	time.AfterFunc(250*time.Millisecond, func() {
		s.fatal(&svcutil.FatalErr{
			Status: svcutil.ExitSuccess,
			Err:    errors.New("handing off control to SyncDS Windows service"),
		})
	})
}

func writeJSONStatus(w http.ResponseWriter, statusCode int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func buildElevatedServiceArgs(action, serviceHomeMode string, dirArgs []string, handoffPID int) []string {
	var args []string
	args = append(args, dirArgs...)
	switch action {
	case "installAndStart":
		args = append(args, "service", "install", "--start")
	case "repair":
		args = append(args, "service", "repair", "--start")
	default:
		args = append(args, "service", action)
	}
	if handoffPID > 0 && (action == "start" || action == "installAndStart" || action == "repair") {
		args = append(args, "--handoff-pid="+strconv.Itoa(handoffPID))
	}
	if mode := strings.TrimSpace(serviceHomeMode); mode != "" && (action == "install" || action == "installAndStart" || action == "repair") {
		args = append(args, "--service-home="+mode)
	}
	return args
}
