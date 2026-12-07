// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

func mustTestTLSCert(t *testing.T, cn string) (tls.Certificate, protocol.DeviceID) {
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
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
	return cert, protocol.NewDeviceID(der)
}

func TestListenerTLSConfigIncludesSyncDSALPNs(t *testing.T) {
	base := &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"bep/1.0"},
	}
	derived := listenerTLSConfig(base, "bep/1.0")
	if len(base.NextProtos) != 1 {
		t.Fatal("base tls.Config NextProtos must not be mutated in place")
	}
	want := []string{"bep/1.0", ALPNPair, ALPNBenchmark, ALPNNote}
	if len(derived.NextProtos) != len(want) {
		t.Fatalf("NextProtos = %v, want %v", derived.NextProtos, want)
	}
	for i := range want {
		if derived.NextProtos[i] != want[i] {
			t.Fatalf("NextProtos[%d] = %q, want %q", i, derived.NextProtos[i], want[i])
		}
	}
}

func TestRunBenchmarkSessionRejectsUnpairedPeer(t *testing.T) {
	serverCert, serverID := mustTestTLSCert(t, "server")
	strangerCert, _ := mustTestTLSCert(t, "stranger")

	cfg := config.New(serverID)
	w := config.Wrap(filepath.Join(t.TempDir(), "config.xml"), cfg, serverID, events.NoopLogger)

	s := &service{
		cfg:             w,
		myID:            serverID,
		bepProtocolName: "bep/1.0",
	}

	srvTLS := listenerTLSConfig(&tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAnyClientCert,
	}, "bep/1.0")

	ln, err := tls.Listen("tcp", "127.0.0.1:0", srvTLS)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		tc := conn.(*tls.Conn)
		_ = tc.Handshake()
		s.handleBenchmarkConn(context.Background(), newInternalConn(tc, connTypeTCPServer, true, 10), tc.ConnectionState())
	}()

	cliTLS := &tls.Config{
		Certificates:       []tls.Certificate{strangerCert},
		InsecureSkipVerify: true,
		NextProtos:         []string{ALPNBenchmark},
	}
	_, err = runBenchmarkOverDial(context.Background(), func(ctx context.Context) (net.Conn, tls.ConnectionState, error) {
		tc, err := tls.Dial("tcp", ln.Addr().String(), cliTLS)
		if err != nil {
			return nil, tls.ConnectionState{}, err
		}
		return tc, tc.ConnectionState(), nil
	}, serverID, "tcp", 400*time.Millisecond)
	if err == nil {
		t.Fatal("expected benchmark server to reject unpaired device")
	}
	<-done
}

func TestRunBenchmarkSessionPairedLoopback(t *testing.T) {
	serverCert, serverID := mustTestTLSCert(t, "server")
	clientCert, clientID := mustTestTLSCert(t, "client")

	cfg := config.New(serverID)
	cfg.Devices = append(cfg.Devices, config.DeviceConfiguration{DeviceID: clientID, Name: "PairedClient"})
	w := config.Wrap(filepath.Join(t.TempDir(), "config.xml"), cfg, serverID, events.NoopLogger)

	s := &service{
		cfg:             w,
		myID:            serverID,
		bepProtocolName: "bep/1.0",
	}

	srvTLS := listenerTLSConfig(&tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAnyClientCert,
	}, "bep/1.0")

	ln, err := tls.Listen("tcp", "127.0.0.1:0", srvTLS)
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
		if err := tc.Handshake(); err != nil {
			_ = tc.Close()
			return
		}
		s.handleBenchmarkConn(context.Background(), newInternalConn(tc, connTypeTCPServer, true, 10), tc.ConnectionState())
	}()

	cliTLS := &tls.Config{
		Certificates:       []tls.Certificate{clientCert},
		InsecureSkipVerify: true,
		NextProtos:         []string{ALPNBenchmark},
	}
	res, err := runBenchmarkOverDial(context.Background(), func(ctx context.Context) (net.Conn, tls.ConnectionState, error) {
		tc, err := tls.Dial("tcp", ln.Addr().String(), cliTLS)
		if err != nil {
			return nil, tls.ConnectionState{}, err
		}
		return tc, tc.ConnectionState(), nil
	}, serverID, "tcp4", 600*time.Millisecond)
	if err != nil {
		t.Fatalf("benchmark failed: %v", err)
	}
	if res.PingCount < 3 || res.MinRTTMs <= 0 && res.AvgRTTMs < 0 {
		t.Fatalf("unexpected RTT metrics: %+v", res)
	}
	if res.UploadMbps <= 0 || res.DownloadMbps <= 0 || res.BytesMeasured <= 0 {
		t.Fatalf("expected positive upload/download throughput and measured bytes, got %+v", res)
	}
}
