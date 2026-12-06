// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package diagnostics

import (
	"context"
	"net"
	"os"
	"testing"
)

func TestParseNetshExcludedRangesAndFindNextPort(t *testing.T) {
	t.Parallel()

	sample := `
Protocol tcp Port Exclusion Ranges

Start Port    End Port
----------    --------
      5357        5357
      8380        8400
     49152       49251     *
`
	ranges := ParseNetshExcludedRanges(sample)
	if len(ranges) != 3 || ranges[1].Start != 8380 || ranges[1].End != 8400 {
		t.Fatalf("unexpected parsed ranges: %+v", ranges)
	}

	next := FindNextAvailablePort("tcp", 8384, ranges)
	if next <= 8400 {
		t.Fatalf("expected suggested port outside Hyper-V range 8380..8400, got %d", next)
	}
}

func TestDiagnosePortsDetectsConflict(t *testing.T) {
	t.Parallel()

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	// Verify own PID attribution vs external conflict
	repSelf := DiagnosePorts(context.Background(), os.Getpid(), []PortTarget{
		{Port: busyPort, Role: "gui", Protocol: "tcp"},
	})
	if len(repSelf.Ports) != 1 || !repSelf.Ports[0].Available {
		t.Fatalf("expected port owned by current PID %d to report Available=true, got %+v", os.Getpid(), repSelf.Ports)
	}

	repOther := DiagnosePorts(context.Background(), os.Getpid()+99999, []PortTarget{
		{Port: busyPort, Role: "gui", Protocol: "tcp"},
	})
	if !repOther.HasConflict || repOther.Ports[0].Available || repOther.Ports[0].SuggestedPort <= busyPort {
		t.Fatalf("expected external conflict detection with suggested fallback port, got %+v", repOther)
	}
}
