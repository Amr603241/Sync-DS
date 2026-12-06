// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type windowsServiceManager struct {
	serviceName string
	displayName string
	description string
}

// DefaultServiceManager returns a ServiceManager backed by the Windows
// Service Control Manager (SCM).
func DefaultServiceManager(serviceName string) ServiceManager {
	if serviceName == "" {
		serviceName = DefaultServiceName
	}
	return &windowsServiceManager{
		serviceName: serviceName,
		displayName: DefaultServiceDisplayName,
		description: DefaultServiceDescription,
	}
}

// IsRunningAsWindowsService reports whether the current process was started by
// the Windows Service Control Manager.
func IsRunningAsWindowsService() (bool, error) {
	return svc.IsWindowsService()
}

// IsElevated reports whether the current process has Administrator privileges.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// RunElevated launches the specified executable with UAC elevation ("runas").
func RunElevated(exePath string, args []string) error {
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return fmt.Errorf("encode runas verb: %w", err)
	}
	exePtr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return fmt.Errorf("encode executable path: %w", err)
	}
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		quoted = append(quoted, quoteWindowsArg(a))
	}
	argsPtr, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return fmt.Errorf("encode arguments: %w", err)
	}
	if err := windows.ShellExecute(0, verbPtr, exePtr, argsPtr, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("shell execute elevated: %w", err)
	}
	return nil
}

func (m *windowsServiceManager) Status(ctx context.Context) (ServiceStatus, error) {
	if err := ctx.Err(); err != nil {
		return ServiceStatus{}, fmt.Errorf("service status cancelled: %w", err)
	}

	isSvc, _ := svc.IsWindowsService()
	status := ServiceStatus{
		Supported:        true,
		IsWindowsService: isSvc,
		IsElevated:       IsElevated(),
		ServiceName:      m.serviceName,
		DisplayName:      m.displayName,
	}

	scmHandle, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return status, fmt.Errorf("connect SCM for status: %w", err)
	}
	scm := &mgr.Mgr{Handle: scmHandle}
	defer scm.Disconnect()

	namePtr, err := windows.UTF16PtrFromString(m.serviceName)
	if err != nil {
		return status, fmt.Errorf("encode service name: %w", err)
	}
	svcHandle, err := windows.OpenService(scm.Handle, namePtr, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return status, nil
		}
		return status, fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	s := &mgr.Service{Name: m.serviceName, Handle: svcHandle}
	defer s.Close()

	status.Installed = true
	if cur, err := s.Query(); err == nil {
		status.Running = cur.State == svc.Running || cur.State == svc.StartPending
	}
	if cfg, err := s.Config(); err == nil {
		switch cfg.StartType {
		case mgr.StartAutomatic:
			status.StartType = "automatic"
		case mgr.StartManual:
			status.StartType = "manual"
		case mgr.StartDisabled:
			status.StartType = "disabled"
		}
	}
	return status, nil
}

func (m *windowsServiceManager) Install(ctx context.Context, exePath string, serveArgs []string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service install cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	if existing, err := scm.OpenService(m.serviceName); err == nil {
		existing.Close()
		return nil // Already installed
	}

	args := append([]string{"serve", "--no-console", "--no-browser"}, serveArgs...)
	s, err := scm.CreateService(m.serviceName, exePath, mgr.Config{
		DisplayName:      m.displayName,
		Description:      m.description,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}, args...)
	if err != nil {
		return fmt.Errorf("create service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	// Configure automatic recovery on unexpected failure: restart after 5 seconds.
	recoveryActions := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
	}
	_ = s.SetRecoveryActions(recoveryActions, 86400)
	_ = s.SetRecoveryActionsOnNonCrashFailures(true)
	return nil
}

func (m *windowsServiceManager) Uninstall(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service uninstall cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	if err := stopServiceAndWait(ctx, s); err != nil {
		return err
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service %q: %w", m.serviceName, err)
	}
	return nil
}

func (m *windowsServiceManager) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service start cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		return fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	cur, err := s.Query()
	if err == nil && cur.State == svc.Running {
		return nil
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start service %q: %w", m.serviceName, err)
	}
	return nil
}

func (m *windowsServiceManager) Stop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service stop cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	return stopServiceAndWait(ctx, s)
}

func stopServiceAndWait(ctx context.Context, s *mgr.Service) error {
	cur, err := s.Query()
	if err == nil && cur.State == svc.Stopped {
		return nil
	}
	status, err := s.Control(svc.Stop)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return fmt.Errorf("send stop control: %w", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for status.State != svc.Stopped {
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for Windows service to stop")
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for service stop cancelled: %w", ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
		status, err = s.Query()
		if err != nil {
			return fmt.Errorf("query service state: %w", err)
		}
	}
	return nil
}
