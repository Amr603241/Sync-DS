// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package osutil

import "context"

type unsupportedServiceManager struct{}

// DefaultServiceManager returns a ServiceManager that reports Windows Service
// management as unsupported on non-Windows platforms.
func DefaultServiceManager(_ string) ServiceManager {
	return unsupportedServiceManager{}
}

// IsRunningAsWindowsService always returns false on non-Windows platforms.
func IsRunningAsWindowsService() (bool, error) {
	return false, nil
}

// IsElevated reports false on non-Windows platforms.
func IsElevated() bool {
	return false
}

// RunElevated returns ErrServiceUnsupported on non-Windows platforms.
func RunElevated(_ string, _ []string) error {
	return ErrServiceUnsupported
}

// RunElevatedWithResult returns ErrServiceUnsupported on non-Windows platforms.
func RunElevatedWithResult(_ context.Context, _ string, _ []string) (ElevationResult, error) {
	return ElevationResult{}, ErrServiceUnsupported
}

// RunElevatedServiceWithResult returns ErrServiceUnsupported on non-Windows platforms.
func RunElevatedServiceWithResult(_ context.Context, _ string, _ []string) (ElevationResult, error) {
	return ElevationResult{}, ErrServiceUnsupported
}

func (unsupportedServiceManager) Status(_ context.Context) (ServiceStatus, error) {
	return ServiceStatus{Supported: false}, nil
}

func (unsupportedServiceManager) Install(_ context.Context, _ string, _ []string) error {
	return ErrServiceUnsupported
}

func (unsupportedServiceManager) Repair(_ context.Context, _ string, _ []string) error {
	return ErrServiceUnsupported
}

func (unsupportedServiceManager) Uninstall(_ context.Context) error {
	return ErrServiceUnsupported
}

func (unsupportedServiceManager) Start(_ context.Context) error {
	return ErrServiceUnsupported
}

func (unsupportedServiceManager) Stop(_ context.Context) error {
	return ErrServiceUnsupported
}
