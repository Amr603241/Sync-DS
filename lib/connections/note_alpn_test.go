// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"crypto/tls"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

func TestNotePayloadValidationAndRateLimiter(t *testing.T) {
	// 4 KiB cap
	oversized := PeerNotePayload{
		Type:    "note",
		Message: strings.Repeat("a", noteMaxPayloadBytes),
	}
	if err := ValidatePeerNotePayload(&oversized); err == nil {
		t.Fatal("expected oversized note payload to be rejected")
	}

	// Valid urgent_sync
	valid := PeerNotePayload{
		Type:     "urgent_sync",
		FolderID: "work-docs",
		Message:  "Please sync latest contract\x00\x07",
	}
	if err := ValidatePeerNotePayload(&valid); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if strings.ContainsAny(valid.Message, "\x00\x07") {
		t.Fatalf("expected control chars stripped, got %q", valid.Message)
	}

	// Rate limiter <= 10/min per peer
	rl := NewNoteRateLimiter(10, time.Minute)
	peerA := protocol.DeviceID{1, 2}
	peerB := protocol.DeviceID{3, 4}
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)

	for i := 0; i < 10; i++ {
		if !rl.Allow(peerA, now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("expected attempt %d to be allowed", i+1)
		}
	}
	if rl.Allow(peerA, now.Add(20*time.Second)) {
		t.Fatal("expected 11th note within 1m to be rate-limited")
	}
	if !rl.Allow(peerB, now.Add(20*time.Second)) {
		t.Fatal("expected peerB to have independent rate-limit bucket")
	}
	if !rl.Allow(peerA, now.Add(65*time.Second)) {
		t.Fatal("expected peerA to recover after 1m window")
	}
}

func TestSendPeerNoteOverALPNStream(t *testing.T) {
	certSrv, idSrv := mustPairALPNTestCert(t, "NoteSrv")
	certCli, idCli := mustPairALPNTestCert(t, "NoteCli")

	srvTLS := listenerTLSConfig(&tls.Config{
		Certificates: []tls.Certificate{certSrv},
		ClientAuth:   tls.RequestClientCert,
		NextProtos:   []string{"bep/1.0"},
		MinVersion:   tls.VersionTLS13,
	}, "bep/1.0")
	cliTLS := &tls.Config{
		Certificates:       []tls.Certificate{certCli},
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", srvTLS)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	received := make(chan PeerNotePayload, 1)
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		tc := conn.(*tls.Conn)
		if err := tc.Handshake(); err != nil {
			return
		}
		cs := tc.ConnectionState()
		if cs.NegotiatedProtocol != ALPNNote {
			return
		}
		var p PeerNotePayload
		if err := ReadPairJSONLine(tc, &p); err != nil {
			return
		}
		received <- p
		_ = WritePairJSONLine(tc, PeerNoteAck{Accepted: true})
	}()

	addr := "tcp://" + net.JoinHostPort("127.0.0.1", strings.Split(ln.Addr().String(), ":")[1])
	err = SendPeerNoteWithTLS(context.Background(), cliTLS, []string{addr}, idSrv, PeerNotePayload{
		Type:     "urgent_sync",
		FolderID: "docs",
		Message:  "Need invoice ASAP",
	})
	if err != nil {
		t.Fatalf("SendPeerNoteWithTLS failed: %v", err)
	}
	got := <-received
	if got.Type != "urgent_sync" || got.FolderID != "docs" || got.Message != "Need invoice ASAP" {
		t.Fatalf("unexpected received payload: %+v (cli=%v)", got, idCli)
	}
}
