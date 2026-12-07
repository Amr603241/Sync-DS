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
	"errors"
	"math/big"
	"net"
	"net/url"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/protocol"
)

func mustPairALPNTestCert(t *testing.T, cn string) (tls.Certificate, protocol.DeviceID) {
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

func TestDialAndPairRelayFallbackAndLockout(t *testing.T) {
	certSrv, idSrv := mustPairALPNTestCert(t, "RelayIssuer")
	certCli, idCli := mustPairALPNTestCert(t, "RelayJoiner")

	mgr := backup.NewPairingManager()
	st, err := mgr.GeneratePIN(idSrv, "HQ-Node", []string{"bundle-1"}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}

	srvBaseTLS := &tls.Config{
		Certificates: []tls.Certificate{certSrv},
		ClientAuth:   tls.RequestClientCert,
		NextProtos:   []string{"bep/1.0"},
		MinVersion:   tls.VersionTLS13,
	}
	srvTLS := listenerTLSConfig(srvBaseTLS, "bep/1.0")
	cliTLS := &tls.Config{
		Certificates:       []tls.Certificate{certCli},
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS13,
	}

	prevRelayDialer := relayPairDialFunc
	defer func() { relayPairDialFunc = prevRelayDialer }()

	relayPairDialFunc = func(ctx context.Context, uri *url.URL, tlsPair *tls.Config, _ []tls.Certificate) (PairStream, tls.ConnectionState, error) {
		if uri.Query().Get("peer") != idSrv.String() {
			return nil, tls.ConnectionState{}, errors.New("missing peer query on relay URI")
		}
		c1, c2 := net.Pipe()
		go func() {
			defer c2.Close()
			sc := tls.Server(c2, srvTLS)
			if err := sc.HandshakeContext(ctx); err != nil {
				return
			}
			defer sc.Close()
			cs := sc.ConnectionState()
			if cs.NegotiatedProtocol != ALPNPair || len(cs.PeerCertificates) != 1 {
				return
			}
			peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
			beacon, ok := mgr.ActiveBeacon(time.Now().UTC())
			if !ok {
				_ = WritePairJSONLine(sc, PairChallenge{Error: "locked or inactive"})
				return
			}
			_ = WritePairJSONLine(sc, PairChallenge{
				Nonce:       beacon.Nonce,
				DeviceID:    idSrv.String(),
				DeviceName:  "HQ-Node",
				ExpiresUnix: beacon.ExpiresUnix,
			})
			var req PairRequest
			if err := ReadPairJSONLine(sc, &req); err != nil {
				return
			}
			out, vErr := mgr.VerifyProof(req.Nonce, req.ProofHex, peerID.String(), time.Now().UTC())
			if vErr != nil {
				_ = WritePairJSONLine(sc, PairResponse{Accepted: false, Error: vErr.Error()})
				return
			}
			_ = WritePairJSONLine(sc, PairResponse{
				Accepted:    true,
				DeviceID:    idSrv.String(),
				DeviceName:  "HQ-Node",
				ListenAddrs: []string{"relay://198.51.100.10:22067/?id=RELAYID"},
				BundleIDs:   out.BundleIDs,
			})
		}()

		cc := tls.Client(c1, tlsPair)
		if err := cc.HandshakeContext(ctx); err != nil {
			_ = cc.Close()
			return nil, tls.ConnectionState{}, err
		}
		return cc, cc.ConnectionState(), nil
	}

	relayAddr := NormalizePairAddressWithPeer("relay://198.51.100.10:22067/?id=RELAYID", idSrv)
	wrongPIN := "000000"
	if wrongPIN == st.PIN {
		wrongPIN = "999999"
	}

	// 1) Wrong PIN succeeds in reaching relay, fails verification.
	if _, err := DialAndPairWithTLS(context.Background(), cliTLS, []string{relayAddr}, wrongPIN, idCli, "RemoteLaptop", []string{"relay://198.51.100.10:22067/?id=RELAYID"}, nil); err == nil {
		t.Fatal("expected wrong PIN over relay to fail")
	}

	// 2) Correct PIN succeeds over relay stream and preserves relay ListenAddrs.
	resp, err := DialAndPairWithTLS(context.Background(), cliTLS, []string{relayAddr}, st.PIN, idCli, "RemoteLaptop", []string{"relay://198.51.100.10:22067/?id=RELAYID"}, nil)
	if err != nil {
		t.Fatalf("expected relay quick pair to succeed, got %v", err)
	}
	if !resp.Accepted || resp.DeviceID != idSrv.String() || len(resp.ListenAddrs) == 0 {
		t.Fatalf("unexpected relay PairResponse: %+v", resp)
	}

	// 3) Brute-force lockout preserves 5-attempt cap.
	st2, err := mgr.GeneratePIN(idSrv, "HQ-Node", nil, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	badPIN := "111111"
	if badPIN == st2.PIN {
		badPIN = "222222"
	}
	for i := 0; i < backup.MaxPairAttempts; i++ {
		_, _ = DialAndPairWithTLS(context.Background(), cliTLS, []string{relayAddr}, badPIN, idCli, "RemoteLaptop", nil, nil)
	}
	if _, err := DialAndPairWithTLS(context.Background(), cliTLS, []string{relayAddr}, st2.PIN, idCli, "RemoteLaptop", nil, nil); err == nil {
		t.Fatal("expected PIN to be locked after 5 failed attempts")
	}
}
