// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/syncthing/syncthing/internal/slogutil"
	"github.com/syncthing/syncthing/lib/installer"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/svcutil"
)

type syncthingWindowsService struct {
	cmd *serveCmd
}

func (s *syncthingWindowsService) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const acceptedCmds = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Ensure headless execution under Windows SCM and persist logs/errors cleanly.
	s.cmd.NoBrowser = true
	s.cmd.HideConsole = true

	dataDir := locations.GetBaseDir(locations.DataBaseDir)
	osutil.ClearServiceLastError(dataDir)
	startTime := time.Now()
	if fileDst, logFile := s.cmd.openLogFileWriter(); fileDst != nil {
		slogutil.SetOutput(fileDst)
		slog.Info("Windows service logging initialized", slogutil.FilePath(logFile))
	}

	done := make(chan svcutil.ExitStatus, 1)
	go func() {
		done <- s.cmd.runSyncthingApp(ctx)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: acceptedCmds}

	for {
		select {
		case status := <-done:
			changes <- svc.Status{State: svc.StopPending}
			if status == svcutil.ExitError {
				if lines := slogutil.ErrorRecorder.Since(startTime); len(lines) > 0 {
					osutil.WriteServiceLastError(dataDir, lines[len(lines)-1].Message)
				} else {
					osutil.WriteServiceLastError(dataDir, "Sync DS service exited unexpectedly; inspect syncthing.log for details")
				}
				if exePath, exeErr := os.Executable(); exeErr == nil && rollbackFailedUpgradeBinary(exePath, time.Since(startTime)) {
					slog.Warn("Rolled back failed upgrade binary; restarting Windows service")
					_ = launchDetachedServiceRestart()
				}
			}
			if shouldAutoRestartService(status) {
				if err := launchDetachedServiceRestart(); err != nil {
					slog.Warn("Failed to launch detached Windows service restart helper; falling back to SCM recovery", slogutil.Error(err))
					changes <- svc.Status{State: svc.Stopped}
					return false, 1
				}
			}
			changes <- svc.Status{State: svc.Stopped}
			if status == svcutil.ExitError {
				return false, 1
			}
			return false, 0

		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				status := <-done
				changes <- svc.Status{State: svc.Stopped}
				if status == svcutil.ExitError {
					return false, 1
				}
				return false, 0
			default:
				slog.Debug("Unexpected Windows service control request", "cmd", req.Cmd)
			}
		}
	}
}

func runWindowsService(c *serveCmd) error {
	if err := svc.Run(osutil.DefaultServiceName, &syncthingWindowsService{cmd: c}); err != nil {
		slog.Error("Windows service execution failed", slogutil.Error(err))
		return err
	}
	return nil
}

func launchDetachedServiceRestart() error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	return osutil.LaunchDetachedCommand(exePath, []string{"service", "restart-after-exit"})
}

func restartWindowsServiceAfterStop(ctx context.Context, serviceName string) error {
	if serviceName == "" {
		serviceName = osutil.DefaultServiceName
	}
	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("open service %q: %w", serviceName, err)
	}
	defer s.Close()

	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		st, err := s.Query()
		if err != nil {
			return fmt.Errorf("query service %q: %w", serviceName, err)
		}
		if st.State == svc.Stopped {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for service %q to stop: %w", serviceName, ctx.Err())
		case <-ticker.C:
		}
	}

	if err := s.Start(); err != nil {
		return fmt.Errorf("start service %q: %w", serviceName, err)
	}
	return nil
}

func syncPlatformInstallVersion(version string) {
	installer.SyncDisplayVersionIfInstalled(version)
}
