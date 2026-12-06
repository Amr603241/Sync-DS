// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package main

import (
	"context"
	"log/slog"

	"golang.org/x/sys/windows/svc"

	"github.com/syncthing/syncthing/internal/slogutil"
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

	// Ensure headless execution under Windows SCM.
	s.cmd.NoBrowser = true
	s.cmd.HideConsole = true

	done := make(chan svcutil.ExitStatus, 1)
	go func() {
		done <- s.cmd.runSyncthingApp(ctx)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: acceptedCmds}

	for {
		select {
		case status := <-done:
			changes <- svc.Status{State: svc.StopPending}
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
