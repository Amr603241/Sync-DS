// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !windows

package osutil

import (
	"context"
	"os"
	"strings"
)

func detectPlatformNetworkSnapshot(_ context.Context) NetworkSnapshot {
	ifaceName, privateLAN, meteredHint := inspectActiveInterfaces()
	domainJoined := false
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
		text := strings.ToLower(string(b))
		if strings.Contains(text, ".local") || strings.Contains(text, ".corp") || strings.Contains(text, ".internal") {
			domainJoined = true
		}
	}
	return classifyNetworkHints(ifaceName, meteredHint, domainJoined, privateLAN, "")
}
