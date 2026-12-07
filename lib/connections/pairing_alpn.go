// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/relay/client"
)

const pairMaxFrameBytes = 8192

// PairStream abstracts *tls.Conn or internalConn for ALPN "syncds-pair/1" handshakes.
type PairStream interface {
	io.ReadWriteCloser
	RemoteAddr() net.Addr
	SetDeadline(time.Time) error
}

// PairingConnHandler handles incoming TLS streams negotiated with ALPNPair.
type PairingConnHandler func(ctx context.Context, stream PairStream, cs tls.ConnectionState)

// Pairer is optionally implemented by connections.Service to serve and dial ALPNPair.
type Pairer interface {
	RegisterPairingHandler(h PairingConnHandler)
	DialAndPair(ctx context.Context, addrs []string, pin string, myName string, bundleIDs []string) (PairResponse, error)
}

// PairChallenge is sent immediately by the PIN issuer over ALPNPair.
type PairChallenge struct {
	Nonce       string `json:"nonce,omitempty"`
	DeviceID    string `json:"deviceID,omitempty"`
	DeviceName  string `json:"deviceName,omitempty"`
	ExpiresUnix int64  `json:"expiresUnix,omitempty"`
	Error       string `json:"error,omitempty"`
}

// PairRequest is sent by the joining peer proving knowledge of the 6-digit PIN.
type PairRequest struct {
	Nonce       string   `json:"nonce"`
	ProofHex    string   `json:"proofHex"`
	DeviceID    string   `json:"deviceID"`
	DeviceName  string   `json:"deviceName,omitempty"`
	ListenAddrs []string `json:"listenAddrs,omitempty"`
	BundleIDs   []string `json:"bundleIds,omitempty"`
}

// PairResponse completes mutual quick pairing on ALPNPair.
type PairResponse struct {
	Accepted    bool     `json:"accepted"`
	Error       string   `json:"error,omitempty"`
	DeviceID    string   `json:"deviceID,omitempty"`
	DeviceName  string   `json:"deviceName,omitempty"`
	ListenAddrs []string `json:"listenAddrs,omitempty"`
	BundleIDs   []string `json:"bundleIds,omitempty"`
}

// RegisterPairingHandler installs the incoming ALPNPair session handler on connections.Service.
func (s *service) RegisterPairingHandler(h PairingConnHandler) {
	s.pairingHandlerMut.Lock()
	s.pairingHandler = h
	s.pairingHandlerMut.Unlock()
}

// DialAndPair dials a remote peer's direct addresses using ALPNPair and executes the
// 2-step 6-digit PIN proof exchange.
func (s *service) DialAndPair(ctx context.Context, addrs []string, pin string, myName string, bundleIDs []string) (PairResponse, error) {
	if s.tlsCfg == nil {
		return PairResponse{}, errors.New("TLS configuration unavailable")
	}
	myAddrs := s.ExternalAddresses()
	myAddrs = append(myAddrs, s.AllAddresses()...)
	return DialAndPairWithTLS(ctx, s.tlsCfg, addrs, pin, s.myID, myName, myAddrs, bundleIDs)
}

// DialAndPairWithTLS dials direct QUIC/TCP endpoints with ALPNPair and completes the PIN handshake.
func DialAndPairWithTLS(ctx context.Context, baseTLS *tls.Config, addrs []string, pin string, myID protocol.DeviceID, myName string, myAddrs, bundleIDs []string) (PairResponse, error) {
	if baseTLS == nil || len(baseTLS.Certificates) == 0 {
		return PairResponse{}, errors.New("local TLS device certificate unavailable")
	}
	if len(addrs) == 0 {
		return PairResponse{}, errors.New("no reachable addresses for pairing target")
	}

	tlsPair := cloneTLSWithSingleALPN(baseTLS, ALPNPair)
	tlsPair.InsecureSkipVerify = true
	var lastErr error

	for _, rawAddr := range addrs {
		uri, err := normalizePairTargetURI(rawAddr)
		if err != nil {
			lastErr = err
			continue
		}
		scheme := strings.ToLower(uri.Scheme)
		switch {
		case strings.HasPrefix(scheme, "quic"):
			targetURI := fixupPort(uri, config.DefaultQUICPort)
			resp, err := runPairClientOverDial(ctx, func(dctx context.Context) (PairStream, tls.ConnectionState, error) {
				udpAddr, rErr := net.ResolveUDPAddr(quicNetwork(targetURI), targetURI.Host)
				if rErr != nil {
					return nil, tls.ConnectionState{}, rErr
				}
				pc, lErr := net.ListenPacket("udp", ":0")
				if lErr != nil {
					return nil, tls.ConnectionState{}, lErr
				}
				tr := &quic.Transport{Conn: pc}
				sess, dErr := tr.Dial(dctx, udpAddr, tlsPair, quicConfig)
				if dErr != nil {
					_ = tr.Close()
					_ = pc.Close()
					return nil, tls.ConnectionState{}, dErr
				}
				stream, sErr := sess.OpenStreamSync(dctx)
				if sErr != nil {
					_ = sess.CloseWithError(1, sErr.Error())
					_ = tr.Close()
					_ = pc.Close()
					return nil, tls.ConnectionState{}, sErr
				}
				qConn := &quicTlsConn{Conn: sess, Stream: stream, createdConn: pc}
				return qConn, sess.ConnectionState().TLS, nil
			}, pin, myID, myName, myAddrs, bundleIDs)
			if err == nil {
				return resp, nil
			}
			lastErr = err

		case strings.HasPrefix(scheme, "tcp"):
			targetURI := fixupPort(uri, config.DefaultTCPPort)
			netw := "tcp"
			if scheme == "tcp4" || scheme == "tcp6" {
				netw = scheme
			}
			resp, err := runPairClientOverDial(ctx, func(dctx context.Context) (PairStream, tls.ConnectionState, error) {
				dialer := &net.Dialer{Timeout: 5 * time.Second}
				raw, dErr := dialer.DialContext(dctx, netw, targetURI.Host)
				if dErr != nil {
					return nil, tls.ConnectionState{}, dErr
				}
				tc := tls.Client(raw, tlsPair)
				if hErr := tc.HandshakeContext(dctx); hErr != nil {
					_ = tc.Close()
					return nil, tls.ConnectionState{}, hErr
				}
				return tc, tc.ConnectionState(), nil
			}, pin, myID, myName, myAddrs, bundleIDs)
			if err == nil {
				return resp, nil
			}
			lastErr = err

		case strings.HasPrefix(scheme, "relay"):
			resp, err := runPairClientOverDial(ctx, func(dctx context.Context) (PairStream, tls.ConnectionState, error) {
				return relayPairDialFunc(dctx, uri, tlsPair, baseTLS.Certificates)
			}, pin, myID, myName, myAddrs, bundleIDs)
			if err == nil {
				return resp, nil
			}
			lastErr = err
		}
	}

	if lastErr == nil {
		lastErr = errors.New("could not reach pairing target over QUIC, TCP, or Relay")
	}
	return PairResponse{}, lastErr
}

var relayPairDialFunc = defaultRelayPairDial

func defaultRelayPairDial(ctx context.Context, uri *url.URL, tlsPair *tls.Config, certs []tls.Certificate) (PairStream, tls.ConnectionState, error) {
	rawPeer := strings.TrimSpace(uri.Query().Get("peer"))
	if rawPeer == "" {
		rawPeer = strings.TrimSpace(uri.Query().Get("deviceID"))
	}
	peerID, err := protocol.DeviceIDFromString(rawPeer)
	if err != nil {
		return nil, tls.ConnectionState{}, errors.New("relay pairing requires target peer deviceID (?peer=...)")
	}
	relayURI := *uri
	q := relayURI.Query()
	q.Del("peer")
	q.Del("deviceID")
	relayURI.RawQuery = q.Encode()

	inv, err := client.GetInvitationFromRelay(ctx, &relayURI, peerID, certs, 10*time.Second)
	if err != nil {
		return nil, tls.ConnectionState{}, err
	}
	conn, err := client.JoinSession(ctx, inv)
	if err != nil {
		return nil, tls.ConnectionState{}, err
	}
	var tc *tls.Conn
	if inv.ServerSocket {
		tc = tls.Server(conn, tlsPair)
	} else {
		tc = tls.Client(conn, tlsPair)
	}
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = tc.Close()
		return nil, tls.ConnectionState{}, err
	}
	return tc, tc.ConnectionState(), nil
}

// NormalizePairAddressWithPeer attaches peer=<deviceID> to relay:// URIs when absent.
func NormalizePairAddressWithPeer(raw string, peerID protocol.DeviceID) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || peerID == protocol.EmptyDeviceID {
		return trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.HasPrefix(strings.ToLower(u.Scheme), "relay") {
		return trimmed
	}
	q := u.Query()
	if q.Get("peer") == "" && q.Get("deviceID") == "" {
		q.Set("peer", peerID.String())
		u.RawQuery = q.Encode()
	}
	return u.String()
}

type pairDialFn func(context.Context) (PairStream, tls.ConnectionState, error)

func runPairClientOverDial(ctx context.Context, dialFn pairDialFn, pin string, myID protocol.DeviceID, myName string, myAddrs, bundleIDs []string) (PairResponse, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	stream, cs, err := dialFn(dialCtx)
	if err != nil {
		return PairResponse{}, err
	}
	defer stream.Close()

	if len(cs.PeerCertificates) != 1 {
		return PairResponse{}, errors.New("pairing peer presented invalid TLS certificate")
	}
	peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
	if peerID == myID {
		return PairResponse{}, errors.New("cannot pair device with itself")
	}

	_ = stream.SetDeadline(time.Now().Add(10 * time.Second))

	line, err := readLineLimited(stream, pairMaxFrameBytes)
	if err != nil {
		return PairResponse{}, fmt.Errorf("read pair challenge: %w", err)
	}
	var challenge PairChallenge
	if err := json.Unmarshal(line, &challenge); err != nil {
		return PairResponse{}, fmt.Errorf("decode pair challenge: %w", err)
	}
	if challenge.Error != "" {
		return PairResponse{}, errors.New(challenge.Error)
	}
	if challenge.DeviceID != "" && challenge.DeviceID != peerID.String() {
		return PairResponse{}, errors.New("peer device ID mismatch in pairing challenge")
	}

	proof := backup.ComputePairChallengeProof(pin, challenge.Nonce, peerID.String(), myID.String())
	req := PairRequest{
		Nonce:       challenge.Nonce,
		ProofHex:    proof,
		DeviceID:    myID.String(),
		DeviceName:  strings.TrimSpace(myName),
		ListenAddrs: trimUniqueNonEmpty(myAddrs, 8),
		BundleIDs:   bundleIDs,
	}
	if err := WritePairJSONLine(stream, req); err != nil {
		return PairResponse{}, fmt.Errorf("write pair request: %w", err)
	}

	respLine, err := readLineLimited(stream, pairMaxFrameBytes)
	if err != nil {
		return PairResponse{}, fmt.Errorf("read pair response: %w", err)
	}
	var resp PairResponse
	if err := json.Unmarshal(respLine, &resp); err != nil {
		return PairResponse{}, fmt.Errorf("decode pair response: %w", err)
	}
	if !resp.Accepted {
		if resp.Error == "" {
			resp.Error = "pairing rejected by peer"
		}
		return PairResponse{}, errors.New(resp.Error)
	}
	resp.DeviceID = peerID.String()
	return resp, nil
}

// ReadPairJSONLine reads a bounded JSON line from a PairStream.
func ReadPairJSONLine(r io.Reader, dst any) error {
	line, err := readLineLimited(r, pairMaxFrameBytes)
	if err != nil {
		return err
	}
	return json.Unmarshal(line, dst)
}

// WritePairJSONLine writes a bounded JSON line to a PairStream.
func WritePairJSONLine(w io.Writer, v any) error {
	bs, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(bs)+1 > pairMaxFrameBytes {
		return errors.New("pairing message exceeds max frame size")
	}
	_, err = w.Write(append(bs, '\n'))
	return err
}

func normalizePairTargetURI(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty endpoint")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "tcp://" + trimmed
	}
	return url.Parse(trimmed)
}

func trimUniqueNonEmpty(in []string, max int) []string {
	if len(in) == 0 {
		return nil
	}
	direct := make([]string, 0, min(len(in), max))
	relays := make([]string, 0, 2)
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if strings.HasPrefix(strings.ToLower(s), "relay://") {
			if len(relays) < 2 {
				relays = append(relays, s)
			}
			continue
		}
		direct = append(direct, s)
		if len(direct) >= max {
			break
		}
	}
	for _, r := range relays {
		if len(direct) >= max {
			break
		}
		direct = append(direct, r)
	}
	return direct
}
