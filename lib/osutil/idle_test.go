// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"errors"
	"testing"
	"time"
)

func TestSystemIdleDurationContract(t *testing.T) {
	dur, err := SystemIdleDuration()
	if err != nil {
		if !errors.Is(err, ErrIdleUnsupported) {
			t.Fatalf("unexpected error from SystemIdleDuration: %v", err)
		}
		return
	}
	if dur < 0 || dur > 365*24*time.Hour {
		t.Fatalf("unreasonable idle duration returned: %v", dur)
	}
}
