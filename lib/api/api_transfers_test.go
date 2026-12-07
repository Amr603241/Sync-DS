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
	"path/filepath"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/model"
	modelmocks "github.com/syncthing/syncthing/lib/model/mocks"
	"github.com/syncthing/syncthing/lib/protocol"
)

type fakeUpgraderAndBenchConn struct {
	connections.Service
	upgradedID   protocol.DeviceID
	benchResult  connections.BenchmarkResult
	benchCalled  bool
}

func (f *fakeUpgraderAndBenchConn) ForceDirectUpgrade(id protocol.DeviceID) bool {
	f.upgradedID = id
	return true
}

func (f *fakeUpgraderAndBenchConn) BenchmarkDevice(_ context.Context, id protocol.DeviceID, _ time.Duration) (connections.BenchmarkResult, error) {
	f.benchCalled = true
	res := f.benchResult
	res.DeviceID = id.String()
	return res, nil
}

func (f *fakeUpgraderAndBenchConn) ConnectionStatus() map[string]connections.ConnectionStatusEntry {
	return nil
}

func (f *fakeUpgraderAndBenchConn) NATType() string { return "Full Cone NAT" }

func TestSmartBundlesAndLiveTransfersEndpoints(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	peerID := protocol.DeviceID{2, 2, 2}
	cfg := config.New(protocol.LocalDeviceID)
	cfg.Devices = append(cfg.Devices, config.DeviceConfiguration{DeviceID: peerID, Name: "Accountant-PC"})
	cfg.Folders = append(cfg.Folders,
		config.FolderConfiguration{ID: "ledger", Label: "Ledger", Path: t.TempDir()},
		config.FolderConfiguration{ID: "payroll", Label: "Payroll", Path: t.TempDir()},
	)
	w := config.Wrap(filepath.Join(t.TempDir(), "config.xml"), cfg, protocol.LocalDeviceID, events.NoopLogger)
	go w.Serve(ctx)

	var boostedFolder, boostedFile string
	fakeModel := &modelmocks.Model{}
	fakeModel.BringToFrontStub = func(folder, file string) {
		boostedFolder = folder
		boostedFile = file
	}
	fakeModel.NeedFolderFilesStub = func(folder string, page, perpage int) ([]protocol.FileInfo, []protocol.FileInfo, []protocol.FileInfo, error) {
		if folder == "ledger" {
			return []protocol.FileInfo{{Name: "2026.db", Size: 4096}}, []protocol.FileInfo{{Name: "queued.csv", Size: 1024}}, nil, nil
		}
		return nil, nil, nil, nil
	}
	fakeModel.ConnectionStatsStub = func() map[string]any {
		return map[string]any{
			"total": model.ConnectionStats{},
			"connections": map[string]model.ConnectionStats{
				peerID.String(): {Connected: true, Type: "quic-client", Address: "192.168.1.50:22000", IsLocal: true, RTTMs: 2.5},
			},
		}
	}
	fakeModel.CompletionStub = func(_ protocol.DeviceID, _ string) (model.FolderCompletion, error) {
		return model.FolderCompletion{CompletionPct: 100}, nil
	}

	fakeConn := &fakeUpgraderAndBenchConn{
		benchResult: connections.BenchmarkResult{
			Transport:    "quic4",
			MinRTTMs:     1.1,
			AvgRTTMs:     1.4,
			UploadMbps:   812.5,
			DownloadMbps: 904.2,
		},
	}

	srv := &service{
		id:                 protocol.LocalDeviceID,
		cfg:                w,
		model:              fakeModel,
		connectionsService: fakeConn,
	}

	// 1. Live transfers & boost priority
	reqLive := httptest.NewRequest(http.MethodGet, "/rest/syncds/transfers/live", nil)
	recLive := httptest.NewRecorder()
	srv.getSyncDSTransfersLive(recLive, reqLive)
	if recLive.Code != http.StatusOK {
		t.Fatalf("GET /rest/syncds/transfers/live status=%d body=%s", recLive.Code, recLive.Body.String())
	}
	var liveOut struct {
		InFlight []struct {
			Folder string `json:"folder"`
			Name   string `json:"name"`
		} `json:"inFlight"`
		Queued []struct {
			Folder string `json:"folder"`
			Name   string `json:"name"`
		} `json:"queued"`
	}
	if err := json.Unmarshal(recLive.Body.Bytes(), &liveOut); err != nil {
		t.Fatal(err)
	}
	if len(liveOut.InFlight) != 1 || liveOut.InFlight[0].Name != "2026.db" || len(liveOut.Queued) != 1 || liveOut.Queued[0].Name != "queued.csv" {
		t.Fatalf("unexpected live transfers output: %+v", liveOut)
	}

	boostBody, _ := json.Marshal(map[string]string{"folder": "ledger", "file": "queued.csv"})
	reqBoost := httptest.NewRequest(http.MethodPost, "/rest/syncds/transfers/boost", bytes.NewReader(boostBody))
	recBoost := httptest.NewRecorder()
	srv.postSyncDSTransfersBoost(recBoost, reqBoost)
	if recBoost.Code != http.StatusOK || boostedFolder != "ledger" || boostedFile != "queued.csv" {
		t.Fatalf("boost failed: code=%d folder=%q file=%q", recBoost.Code, boostedFolder, boostedFile)
	}

	// 2. Smart Bundles create & share
	bundleBody, _ := json.Marshal(map[string]any{
		"name":      "Finance Pack",
		"folderIds": []string{"ledger", "payroll"},
	})
	reqBundle := httptest.NewRequest(http.MethodPost, "/rest/syncds/bundles", bytes.NewReader(bundleBody))
	recBundle := httptest.NewRecorder()
	srv.postSyncDSBundles(recBundle, reqBundle)
	if recBundle.Code != http.StatusOK {
		t.Fatalf("POST /rest/syncds/bundles status=%d body=%s", recBundle.Code, recBundle.Body.String())
	}

	shareBody, _ := json.Marshal(map[string]any{
		"bundleId":  "finance-pack",
		"deviceIds": []string{peerID.String()},
	})
	reqShare := httptest.NewRequest(http.MethodPost, "/rest/syncds/bundles/share", bytes.NewReader(shareBody))
	recShare := httptest.NewRecorder()
	srv.postSyncDSBundlesShare(recShare, reqShare)
	if recShare.Code != http.StatusOK {
		t.Fatalf("POST /rest/syncds/bundles/share status=%d body=%s", recShare.Code, recShare.Body.String())
	}
	ledgerCfg, _ := w.Folder("ledger")
	payrollCfg, _ := w.Folder("payroll")
	if !ledgerCfg.SharedWith(peerID) || !payrollCfg.SharedWith(peerID) {
		t.Fatal("expected bundle share to add peerID to both ledger and payroll folders")
	}

	// 3. Upgrade link & Benchmark updates FleetSummary
	upgBody, _ := json.Marshal(map[string]string{"deviceID": peerID.String()})
	reqUpg := httptest.NewRequest(http.MethodPost, "/rest/syncds/devices/upgrade-link", bytes.NewReader(upgBody))
	recUpg := httptest.NewRecorder()
	srv.postSyncDSDeviceUpgradeLink(recUpg, reqUpg)
	if recUpg.Code != http.StatusOK || fakeConn.upgradedID != peerID {
		t.Fatalf("upgrade-link failed: code=%d upgradedID=%s", recUpg.Code, fakeConn.upgradedID)
	}

	benchBody, _ := json.Marshal(map[string]any{"deviceID": peerID.String(), "durationS": 2})
	reqBench := httptest.NewRequest(http.MethodPost, "/rest/syncds/devices/benchmark", bytes.NewReader(benchBody))
	recBench := httptest.NewRecorder()
	srv.postSyncDSDeviceBenchmark(recBench, reqBench)
	if recBench.Code != http.StatusOK || !fakeConn.benchCalled {
		t.Fatalf("benchmark endpoint failed: code=%d called=%v", recBench.Code, fakeConn.benchCalled)
	}

	reqFleet := httptest.NewRequest(http.MethodGet, "/rest/syncds/fleet/summary", nil)
	recFleet := httptest.NewRecorder()
	srv.getSyncDSFleetSummary(recFleet, reqFleet)
	if recFleet.Code != http.StatusOK {
		t.Fatalf("fleet summary failed: %d", recFleet.Code)
	}
	var fleetOut struct {
		Devices []struct {
			DeviceID     string  `json:"deviceID"`
			MeasuredMbps float64 `json:"measuredMbps"`
			RTTMs        float64 `json:"rttMs"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(recFleet.Body.Bytes(), &fleetOut); err != nil {
		t.Fatal(err)
	}
	if len(fleetOut.Devices) != 1 || fleetOut.Devices[0].MeasuredMbps != 904.2 {
		t.Fatalf("expected fleet summary to include cached benchmark Mbps 904.2, got %+v", fleetOut.Devices)
	}
}
