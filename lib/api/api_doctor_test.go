// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestDiagnosticsAutoFixRBACAndEnablesNAT(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	peerID := protocol.NewDeviceID([]byte("doctor-peer-cert-0001"))
	raw := config.New(protocol.LocalDeviceID)
	raw.Options.NATEnabled = false
	raw.Devices = append(raw.Devices, config.DeviceConfiguration{DeviceID: peerID, Name: "Peer"})
	cfgDir, err := os.MkdirTemp("", "syncds-doc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })
	cfg := config.Wrap(filepath.Join(cfgDir, "doc.xml"), raw, protocol.LocalDeviceID, events.NoopLogger)
	go cfg.Serve(ctx)

	prevFW := doctorFirewallRepair
	fwCalls := 0
	doctorFirewallRepair = func() error { fwCalls++; return nil }
	defer func() { doctorFirewallRepair = prevFW }()

	fakeConn := &fakeUpgraderAndBenchConn{}
	srv := &service{id: protocol.LocalDeviceID, cfg: cfg, connectionsService: fakeConn}

	body, _ := json.Marshal(map[string]string{"deviceID": peerID.String()})

	viewerReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/diagnostics/auto-fix", bytes.NewReader(body))
	viewerReq = viewerReq.WithContext(contextWithQuickLockRole(viewerReq.Context(), roleViewer))
	viewerRec := httptest.NewRecorder()
	srv.postSyncDSDiagnosticsAutoFix(viewerRec, viewerReq)
	if viewerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d", viewerRec.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/diagnostics/auto-fix", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.postSyncDSDiagnosticsAutoFix(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var rep diagnostics.DoctorReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Steps) != 4 {
		t.Fatalf("expected 4 steps, got %+v", rep.Steps)
	}
	if rep.Steps[0].ID != diagnostics.DoctorStepNAT || rep.Steps[0].Status != diagnostics.DoctorStatusFixed {
		t.Fatalf("expected NAT fixed first, got %+v", rep.Steps[0])
	}
	if !cfg.Options().NATEnabled {
		t.Fatal("expected NATEnabled to be persisted as true")
	}
	if fakeConn.upgradedID != peerID {
		t.Fatal("expected ForceDirectUpgrade to be invoked")
	}

	badReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/diagnostics/auto-fix", bytes.NewReader([]byte(`{"deviceID":"not-a-device"}`)))
	badRec := httptest.NewRecorder()
	srv.postSyncDSDiagnosticsAutoFix(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid device, got %d", badRec.Code)
	}
}
