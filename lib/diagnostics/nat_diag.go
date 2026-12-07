// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"strings"

	"github.com/syncthing/syncthing/lib/config"
)

// ClassifyDirectFailure identifies the primary cause preventing direct P2P
// QUIC/TCP connectivity and pairs it with a remediation action identifier.
func ClassifyDirectFailure(natType string, dialErrs map[string]string, opts config.OptionsConfiguration, discovered []string) (reasonCode string, fixAction string) {
	if !opts.GlobalAnnEnabled && !opts.LocalAnnEnabled && len(discovered) == 0 {
		return "discovery_disabled", "enable_discovery"
	}

	natLower := strings.ToLower(strings.TrimSpace(natType))
	if strings.Contains(natLower, "symmetric") {
		return "symmetric_nat", "enable_upnp_or_port_forward"
	}

	for addr, errStr := range dialErrs {
		if strings.HasPrefix(strings.ToLower(addr), "relay://") {
			continue
		}
		errLower := strings.ToLower(errStr)
		if strings.Contains(errLower, "timeout") ||
			strings.Contains(errLower, "refused") ||
			strings.Contains(errLower, "access is denied") ||
			strings.Contains(errLower, "blocked") {
			return "firewall_blocked", "run_firewall_repair"
		}
	}

	if !opts.NATEnabled {
		return "upnp_disabled", "enable_upnp"
	}

	hasDirectCandidate := false
	for _, addr := range discovered {
		low := strings.ToLower(strings.TrimSpace(addr))
		if low != "" && !strings.HasPrefix(low, "relay://") {
			hasDirectCandidate = true
			break
		}
	}
	if !hasDirectCandidate {
		return "no_external_addr", "refresh_discovery"
	}

	return "nat_traversal_pending", "force_direct_upgrade"
}
