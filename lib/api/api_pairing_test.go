// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func mustPairTestCert(t *testing.T, cn string) (tls.Certificate, protocol.DeviceID) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}, protocol.NewDeviceID(der)
}

func TestPairingEndpointsAndMutualExchange(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	certA, idA := mustPairTestCert(t, "NodeA")
	certB, idB := mustPairTestCert(t, "NodeB")

	dirA, err := os.MkdirTemp("", "syncds-pair-a-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dirA) })
	cfgA := config.New(idA)
	wA := config.Wrap(filepath.Join(dirA, "a.xml"), cfgA, idA, events.NoopLogger)
	go wA.Serve(ctx)

	dirB, err := os.MkdirTemp("", "syncds-pair-b-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dirB) })
	cfgB := config.New(idB)
	wB := config.Wrap(filepath.Join(dirB, "b.xml"), cfgB, idB, events.NoopLogger)
	go wB.Serve(ctx)

	srvA := &service{
		id:          idA,
		cfg:         wA,
		deviceCerts: []tls.Certificate{certA},
	}
	srvB := &service{
		id:          idB,
		cfg:         wB,
		deviceCerts: []tls.Certificate{certB},
	}

	// Viewer role must not read PIN or mint PIN.
	reqGet := httptest.NewRequest(http.MethodGet, "/rest/syncds/pair/pin", nil)
	reqGet = reqGet.WithContext(contextWithQuickLockRole(reqGet.Context(), roleViewer))
	recGet := httptest.NewRecorder()
	srvA.getSyncDSPairPIN(recGet, reqGet)
	if recGet.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Viewer GET /rest/syncds/pair/pin, got %d", recGet.Code)
	}

	// Admin on A generates 6-digit PIN.
	reqGen := httptest.NewRequest(http.MethodPost, "/rest/syncds/pair/pin", bytes.NewBufferString(`{"bundleIds":["work"]}`))
	recGen := httptest.NewRecorder()
	srvA.postSyncDSPairPIN(recGen, reqGen)
	if recGen.Code != http.StatusOK {
		t.Fatalf("POST /rest/syncds/pair/pin status=%d body=%s", recGen.Code, recGen.Body.String())
	}
	var genOut struct {
		PIN    string `json:"pin"`
		Active bool   `json:"active"`
	}
	if err := json.Unmarshal(recGen.Body.Bytes(), &genOut); err != nil {
		t.Fatal(err)
	}
	if len(genOut.PIN) != 6 || !genOut.Active {
		t.Fatalf("unexpected generated PIN payload: %+v", genOut)
	}

	// Start TLS listener simulating Node A's ALPN syncds-pair/1 listener.
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{certA},
		ClientAuth:   tls.RequireAnyClientCert,
		NextProtos:   []string{connections.ALPNPair},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		tc := conn.(*tls.Conn)
		_ = tc.Handshake()
		srvA.handlePairConnection(ctx, tc, tc.ConnectionState())
	}()

	// Admin on B joins via PIN + hostHint pointing to Node A's listener.
	joinBody, _ := json.Marshal(map[string]any{
		"pin":      genOut.PIN,
		"hostHint": "tcp://" + ln.Addr().String(),
	})
	reqJoin := httptest.NewRequest(http.MethodPost, "/rest/syncds/pair/join", bytes.NewReader(joinBody))
	recJoin := httptest.NewRecorder()
	srvB.postSyncDSPairJoin(recJoin, reqJoin)
	if recJoin.Code != http.StatusOK {
		t.Fatalf("POST /rest/syncds/pair/join status=%d body=%s", recJoin.Code, recJoin.Body.String())
	}

	// Confirm both A and B added each other in their configs!
	if _, ok := wA.Device(idB); !ok {
		t.Fatal("expected Node A config to contain Node B after quick pair")
	}
	if _, ok := wB.Device(idA); !ok {
		t.Fatal("expected Node B config to contain Node A after quick pair")
	}

	// DELETE revokes active PIN cleanly.
	reqDel := httptest.NewRequest(http.MethodDelete, "/rest/syncds/pair/pin", nil)
	recDel := httptest.NewRecorder()
	srvA.deleteSyncDSPairPIN(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("DELETE /rest/syncds/pair/pin status=%d", recDel.Code)
	}
}

func TestMonitorBundleIncludesWanUrlAndInviteToken(t *testing.T) {
	t.Setenv("SYNCDS_TUNNEL_URL", "https://my-node.trycloudflare.com/")
	s, _ := newTestShareService(t)
	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/monitor/qr", nil)
	rec := httptest.NewRecorder()
	s.getSyncDSMonitorQR(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /rest/syncds/monitor/qr status=%d body=%s", rec.Code, rec.Body.String())
	}

	var out struct {
		LanURL      string `json:"lanUrl"`
		WanURL      string `json:"wanUrl"`
		InviteToken string `json:"inviteToken"`
		QRURI       string `json:"qrUri"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.WanURL != "https://my-node.trycloudflare.com" {
		t.Fatalf("expected wanUrl from tunnel env, got %q", out.WanURL)
	}
	if len(out.InviteToken) < 10 || out.InviteToken[:7] != "STINV1:" {
		t.Fatalf("expected STINV1: inviteToken, got %q", out.InviteToken)
	}
	if out.QRURI == "" {
		t.Fatal("expected non-empty qrUri")
	}
}

func TestResolveMonitorEndpointsForwardedAndTailscale(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/monitor/qr", nil)
	req.Header.Set("X-Forwarded-Host", "sync.example.com")
	req.Header.Set("X-Forwarded-Proto", "https")
	_, wan := resolveMonitorEndpoints(req, "http", "8384", nil)
	if wan != "https://sync.example.com" {
		t.Fatalf("expected X-Forwarded-Host wanUrl, got %q", wan)
	}

	reqOverride := httptest.NewRequest(http.MethodGet, "/rest/syncds/monitor/qr?wanUrl=https://abc.trycloudflare.com/", nil)
	_, wanOverride := resolveMonitorEndpoints(reqOverride, "http", "8384", nil)
	if wanOverride != "https://abc.trycloudflare.com" {
		t.Fatalf("expected ?wanUrl override, got %q", wanOverride)
	}

	if !isTailscaleCGNAT(net.ParseIP("100.64.0.1")) || !isTailscaleCGNAT(net.ParseIP("100.127.255.254")) {
		t.Fatal("expected Tailscale CGNAT range 100.64.0.0/10 to match")
	}
	if isTailscaleCGNAT(net.ParseIP("192.168.1.10")) {
		t.Fatal("did not expect 192.168.1.10 to match Tailscale CGNAT")
	}
}

func TestResolveMonitorEndpointsNeverReturnsWildcardHost(t *testing.T) {
	for _, host := range []string{"0.0.0.0:8384", "[::]:8384", "127.0.0.1:8384", "localhost:8384"} {
		req := httptest.NewRequest(http.MethodGet, "/rest/syncds/monitor/qr", nil)
		req.Host = host
		lan, wan := resolveMonitorEndpoints(req, "http", "8384", nil)
		for _, out := range []string{lan, wan} {
			if out == "" {
				continue
			}
			if isUnroutableHost(out) {
				t.Fatalf("for Host=%q, expected routable URL, got unroutable %q", host, out)
			}
		}
	}
}

func TestUploadEndpointGuardsTraversal(t *testing.T) {
	s, _ := newTestShareService(t)
	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/fs/upload?folder=default&path=../escape.txt", bytes.NewBufferString("bad"))
	rec := httptest.NewRecorder()
	s.postSyncDSFSUpload(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Fatalf("expected 400/403 on path traversal, got %d", rec.Code)
	}
}
