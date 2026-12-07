// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"net"
	"testing"
)

func TestIsRestrictedIPAndPublicOnlyDialControl(t *testing.T) {
	t.Parallel()

	for _, ipStr := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.5", "169.254.169.254", "100.64.0.1", "::1", "fe80::1", "fc00::1"} {
		if !IsRestrictedIP(net.ParseIP(ipStr)) {
			t.Fatalf("expected %s to be restricted", ipStr)
		}
		if err := PublicOnlyDialerControl("tcp4", net.JoinHostPort(ipStr, "443"), nil); err == nil {
			t.Fatalf("expected PublicOnlyDialerControl to block %s", ipStr)
		}
	}
	for _, ipStr := range []string{"8.8.8.8", "1.1.1.1", "140.82.121.3"} {
		if IsRestrictedIP(net.ParseIP(ipStr)) {
			t.Fatalf("did not expect public IP %s to be restricted", ipStr)
		}
		if err := PublicOnlyDialerControl("tcp4", net.JoinHostPort(ipStr, "443"), nil); err != nil {
			t.Fatalf("expected public IP %s allowed, got %v", ipStr, err)
		}
	}
}

func TestQuoteWindowsArgEscapesBackslashesBeforeQuotes(t *testing.T) {
	t.Parallel()

	// Trailing backslash inside spaces must be doubled so closing quote isn't escaped under CommandLineToArgvW
	gotTrailing := quoteWindowsArg(`C:\My Folder\`)
	if gotTrailing != `"C:\My Folder\\"` {
		t.Fatalf("trailing backslash broken: got %q, want %q", gotTrailing, `"C:\My Folder\\"`)
	}

	// Backslashes before embedded quote must be doubled
	gotEmbed := quoteWindowsArg(`foo\"bar baz`)
	if gotEmbed != `"foo\\\"bar baz"` {
		t.Fatalf("embedded backslash+quote broken: got %q, want %q", gotEmbed, `"foo\\\"bar baz"`)
	}
}
