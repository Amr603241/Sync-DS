// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"errors"
	"time"
)

// ErrIdleUnsupported is returned on platforms or headless environments where
// user input idle time cannot be determined.
var ErrIdleUnsupported = errors.New("system idle detection unsupported")

// SystemIdleDuration returns how long the local user session has been idle
// without keyboard/mouse input.
func SystemIdleDuration() (time.Duration, error) {
	return systemIdleDuration()
}
