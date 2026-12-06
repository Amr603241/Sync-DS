// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package osutil

import "context"

type unsupportedAutoStartManager struct{}

// DefaultAutoStartManager returns an AutoStartManager that reports
// auto-start management as unsupported on non-Windows platforms.
func DefaultAutoStartManager(_ string) AutoStartManager {
	return unsupportedAutoStartManager{}
}

// DefaultAutoStartManagerForExecutable returns an AutoStartManager bound to exePath.
func DefaultAutoStartManagerForExecutable(_, _ string) AutoStartManager {
	return unsupportedAutoStartManager{}
}

func (unsupportedAutoStartManager) Status(_ context.Context) (AutoStartStatus, error) {
	return AutoStartStatus{Supported: false}, nil
}

func (unsupportedAutoStartManager) SetEnabled(_ context.Context, _ bool, _ []string) error {
	return ErrAutoStartUnsupported
}

func (unsupportedAutoStartManager) SetTrayEnabled(_ context.Context, _ bool, _ []string) error {
	return ErrAutoStartUnsupported
}

func (unsupportedAutoStartManager) SetMachineTrayEnabled(_ context.Context, _ bool, _ []string) error {
	return ErrAutoStartUnsupported
}
