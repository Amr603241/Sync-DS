// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"context"
	"errors"
)

const (
	DefaultServiceName        = "SyncDS"
	DefaultServiceDisplayName = "Sync DS Background Service"
	DefaultServiceDescription = "Continuous decentralized file synchronization service by Data Space (Sync DS)."
)

var (
	// ErrServiceUnsupported indicates that Windows Service management is not supported on this OS.
	ErrServiceUnsupported = errors.New("windows service management is not supported on this platform")
	// ErrElevationRequired indicates that Administrator privileges are required for SCM mutations.
	ErrElevationRequired = errors.New("administrator privileges are required to manage the Windows service")
)

// ServiceStatus describes the current state of the Syncthing Windows Service.
type ServiceStatus struct {
	Supported        bool   `json:"supported"`
	Installed        bool   `json:"installed"`
	Running          bool   `json:"running"`
	StartType        string `json:"startType,omitempty"`
	IsWindowsService bool   `json:"isWindowsService"`
	IsElevated       bool   `json:"isElevated"`
	ServiceName      string `json:"serviceName,omitempty"`
	DisplayName      string `json:"displayName,omitempty"`
}

// ServiceManager manages installation, lifecycle, and inspection of the
// native Windows background service.
type ServiceManager interface {
	Status(ctx context.Context) (ServiceStatus, error)
	Install(ctx context.Context, exePath string, serveArgs []string) error
	Uninstall(ctx context.Context) error
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}
