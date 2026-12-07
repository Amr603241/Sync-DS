// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/events"
	modelmocks "github.com/syncthing/syncthing/lib/model/mocks"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestHealthScoreFixAllAndViewerRBAC(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfgDir, err := os.MkdirTemp("", "syncds-health-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })

	peerID := protocol.NewDeviceID([]byte("health-peer-cert-0001"))
	raw := config.New(protocol.LocalDeviceID)
	raw.Devices = append(raw.Devices, config.DeviceConfiguration{DeviceID: peerID, Name: "Peer"})
	cfg := config.Wrap(filepath.Join(cfgDir, "h.xml"), raw, protocol.LocalDeviceID, events.NoopLogger)
	go cfg.Serve(ctx)

	mdl := new(modelmocks.Model)
	fakeConn := &fakeUpgraderAndBenchConn{}
	srv := &service{
		id:                 protocol.LocalDeviceID,
		cfg:                cfg,
		model:              mdl,
		connectionsService: fakeConn,
	}

	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/health/score", nil)
	rec := httptest.NewRecorder()
	srv.getSyncDSHealthScore(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health/score status=%d body=%s", rec.Code, rec.Body.String())
	}
	var rep diagnostics.HealthScoreReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Score < 0 || rep.Score > 100 {
		t.Fatalf("invalid health score: %+v", rep)
	}

	// Viewer cannot run fix-all
	vReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/health/fix-all", nil)
	vReq = vReq.WithContext(contextWithQuickLockRole(vReq.Context(), roleViewer))
	vRec := httptest.NewRecorder()
	srv.postSyncDSHealthFixAll(vRec, vReq)
	if vRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Viewer fix-all, got %d", vRec.Code)
	}

	// Admin fix-all triggers direct upgrade without deleting user files
	prevFW := doctorFirewallRepair
	doctorFirewallRepair = func() error { return nil }
	defer func() { doctorFirewallRepair = prevFW }()

	aReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/health/fix-all", nil)
	aRec := httptest.NewRecorder()
	srv.postSyncDSHealthFixAll(aRec, aReq)
	if aRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on fix-all, got %d: %s", aRec.Code, aRec.Body.String())
	}
	if fakeConn.upgradedID != peerID {
		t.Fatalf("expected ForceDirectUpgrade for %v, got %v", peerID, fakeConn.upgradedID)
	}
}

func TestHandleNoteConnectionRejectsUnpairedAndTriggersUrgentScan(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfgDir, err := os.MkdirTemp("", "syncds-notes-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })

	pairedCert, pairedID := mustPairTestCert(t, "PairedPeer")
	unpairedCert, _ := mustPairTestCert(t, "Stranger")

	raw := config.New(protocol.LocalDeviceID)
	raw.Devices = append(raw.Devices, config.DeviceConfiguration{DeviceID: pairedID, Name: "PairedPeer"})
	raw.Folders = append(raw.Folders, config.FolderConfiguration{
		ID:   "shared-docs",
		Path: t.TempDir(),
		Devices: []config.FolderDeviceConfiguration{
			{DeviceID: protocol.LocalDeviceID},
			{DeviceID: pairedID},
		},
	})
	cfg := config.Wrap(filepath.Join(cfgDir, "n.xml"), raw, protocol.LocalDeviceID, events.NoopLogger)
	go cfg.Serve(ctx)

	mdl := new(modelmocks.Model)
	mdl.ScanFolderSubdirsReturns(nil)
	srv := &service{
		id:       protocol.LocalDeviceID,
		cfg:      cfg,
		model:    mdl,
		evLogger: events.NoopLogger,
	}

	runStream := func(cert tls.Certificate, payload connections.PeerNotePayload) connections.PeerNoteAck {
		c1, c2 := net.Pipe()
		defer c1.Close()
		leaf, _ := x509.ParseCertificate(cert.Certificate[0])
		go srv.handleNoteConnection(ctx, c2, tls.ConnectionState{
			NegotiatedProtocol: connections.ALPNNote,
			PeerCertificates:   []*x509.Certificate{leaf},
		})
		_ = connections.WritePairJSONLine(c1, payload)
		var ack connections.PeerNoteAck
		_ = connections.ReadPairJSONLine(c1, &ack)
		return ack
	}

	// Unpaired peer must be rejected
	ackStranger := runStream(unpairedCert, connections.PeerNotePayload{
		Type:     "note",
		Message:  "hello",
		SentAt:   time.Now().UTC(),
	})
	if ackStranger.Accepted {
		t.Fatal("expected unpaired peer note to be rejected")
	}

	// Paired urgent_sync triggers immediate folder scan
	ackPaired := runStream(pairedCert, connections.PeerNotePayload{
		Type:     "urgent_sync",
		FolderID: "shared-docs",
		Message:  "Sync contract now!",
		SentAt:   time.Now().UTC(),
	})
	if !ackPaired.Accepted {
		t.Fatalf("expected paired urgent_sync to be accepted, got %+v", ackPaired)
	}
	if mdl.ScanFolderSubdirsCallCount() != 1 {
		t.Fatalf("expected ScanFolderSubdirs called once, got %d", mdl.ScanFolderSubdirsCallCount())
	}

	// GET /rest/syncds/notes returns recorded note
	rec := httptest.NewRecorder()
	srv.getSyncDSNotes(rec, httptest.NewRequest(http.MethodGet, "/rest/syncds/notes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET notes status=%d", rec.Code)
	}
	var notesOut struct {
		Notes []peerNoteEntry `json:"notes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &notesOut); err != nil {
		t.Fatal(err)
	}
	if len(notesOut.Notes) != 1 || notesOut.Notes[0].FolderID != "shared-docs" {
		t.Fatalf("unexpected notes list: %+v", notesOut.Notes)
	}

	// Viewer cannot override schedule
	ovBody := []byte(`{"folder":"shared-docs"}`)
	ovReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/folders/override-schedule", bytes.NewReader(ovBody))
	ovReq = ovReq.WithContext(contextWithQuickLockRole(ovReq.Context(), roleViewer))
	ovRec := httptest.NewRecorder()
	srv.postSyncDSFolderOverrideSchedule(ovRec, ovReq)
	if ovRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Viewer override-schedule, got %d", ovRec.Code)
	}
}
