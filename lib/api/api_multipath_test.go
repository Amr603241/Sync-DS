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
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

type fakeMultiPathConn struct {
	connections.Service
	routes map[protocol.DeviceID][]connections.RouteCandidate
	pinned map[protocol.DeviceID]string
}

func (f *fakeMultiPathConn) GetDeviceRoutes(id protocol.DeviceID) []connections.RouteCandidate {
	return f.routes[id]
}

func (f *fakeMultiPathConn) ProbeRoutes(_ context.Context, id protocol.DeviceID) ([]connections.RouteCandidate, error) {
	return f.routes[id], nil
}

func (f *fakeMultiPathConn) PinRoute(id protocol.DeviceID, addr string) error {
	if f.pinned == nil {
		f.pinned = make(map[protocol.DeviceID]string)
	}
	f.pinned[id] = addr
	return nil
}

func TestMultiPathRoutesAndPinRBAC(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	peerID := protocol.NewDeviceID([]byte("multipath-peer-cert-0001"))
	rawCfg := config.New(protocol.LocalDeviceID)
	rawCfg.Devices = append(rawCfg.Devices, config.DeviceConfiguration{DeviceID: peerID, Name: "PeerA", Addresses: []string{"dynamic", "quic://192.168.1.44:22000"}})
	cfgDir, err := os.MkdirTemp("", "syncds-mp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) }) // best-effort: tolerate transient Windows locks
	cfg := config.Wrap(filepath.Join(cfgDir, "mp.xml"), rawCfg, protocol.LocalDeviceID, events.NoopLogger)
	go cfg.Serve(ctx)

	fakeConn := &fakeMultiPathConn{
		routes: map[protocol.DeviceID][]connections.RouteCandidate{
			peerID: {
				{Address: "quic://192.168.1.44:22000", Kind: connections.RouteKindLAN, PriorityRank: 0, IsLAN: true, Reachable: true, LatencyMs: 1.8},
				{Address: "relay://198.51.100.3:22067", Kind: connections.RouteKindRelay, PriorityRank: 3, IsRelay: true, Reachable: true, LatencyMs: 42.0},
			},
		},
	}

	srv := &service{
		id:                 protocol.LocalDeviceID,
		cfg:                cfg,
		connectionsService: fakeConn,
	}

	// GET routes succeeds for admin or viewer (read-only)
	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/devices/routes?device="+peerID.String(), nil)
	rec := httptest.NewRecorder()
	srv.getSyncDSDeviceRoutes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET routes, got %d: %s", rec.Code, rec.Body.String())
	}
	var getOut struct {
		Devices []struct {
			DeviceID string                       `json:"deviceID"`
			Routes   []connections.RouteCandidate `json:"routes"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &getOut); err != nil {
		t.Fatalf("decode GET routes: %v", err)
	}
	if len(getOut.Devices) != 1 || len(getOut.Devices[0].Routes) != 2 {
		t.Fatalf("expected 1 device with 2 routes, got %+v", getOut)
	}

	// Viewer cannot pin routes (403 Forbidden)
	body, _ := json.Marshal(map[string]string{
		"deviceID": peerID.String(),
		"address":  "quic://192.168.1.44:22000",
	})
	viewerReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/devices/pin-route", bytes.NewReader(body))
	viewerReq = viewerReq.WithContext(contextWithQuickLockRole(viewerReq.Context(), roleViewer))
	viewerRec := httptest.NewRecorder()
	srv.postSyncDSDevicePinRoute(viewerRec, viewerReq)
	if viewerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Viewer pin-route, got %d", viewerRec.Code)
	}

	// Admin can pin route
	adminReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/devices/pin-route", bytes.NewReader(body))
	adminRec := httptest.NewRecorder()
	srv.postSyncDSDevicePinRoute(adminRec, adminReq)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for Admin pin-route, got %d: %s", adminRec.Code, adminRec.Body.String())
	}
	if fakeConn.pinned[peerID] != "quic://192.168.1.44:22000" {
		t.Fatalf("expected pinned address recorded, got %q", fakeConn.pinned[peerID])
	}

	// Reject invalid address scheme
	badBody, _ := json.Marshal(map[string]string{
		"deviceID": peerID.String(),
		"address":  "javascript:alert(1)",
	})
	badReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/devices/pin-route", bytes.NewReader(badBody))
	badRec := httptest.NewRecorder()
	srv.postSyncDSDevicePinRoute(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid address scheme, got %d", badRec.Code)
	}
}
