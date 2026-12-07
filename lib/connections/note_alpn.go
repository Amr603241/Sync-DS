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
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/quic-go/quic-go"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	// ALPNNote negotiates paired peer notes and urgent sync pings.
	ALPNNote               = "syncds-note/1"
	noteMaxPayloadBytes    = 4096
	noteMaxMessageRunes    = 500
	NoteRateLimitPerMinute = 10
)

// PeerNotePayload is exchanged over ALPNNote between paired devices.
type PeerNotePayload struct {
	Type     string    `json:"type"` // "note" or "urgent_sync"
	FolderID string    `json:"folderId,omitempty"`
	Message  string    `json:"message,omitempty"`
	SentAt   time.Time `json:"sentAt"`
}

// PeerNoteAck acknowledges receipt/rejection of a peer note or urgent ping.
type PeerNoteAck struct {
	Accepted bool   `json:"accepted"`
	Error    string `json:"error,omitempty"`
}

// NoteConnHandler handles incoming TLS streams negotiated with ALPNNote.
type NoteConnHandler func(ctx context.Context, stream PairStream, cs tls.ConnectionState)

// NoteMessenger is optionally implemented by connections.Service to serve and send peer notes.
type NoteMessenger interface {
	RegisterNoteHandler(h NoteConnHandler)
	SendPeerNote(ctx context.Context, expectedID protocol.DeviceID, addrs []string, payload PeerNotePayload) error
}

// NoteRateLimiter enforces a per-peer sliding-window cap on incoming ALPNNote messages.
type NoteRateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[protocol.DeviceID][]time.Time
}

// NewNoteRateLimiter creates a sliding-window limiter (defaulting to 10/min).
func NewNoteRateLimiter(maxPerWindow int, window time.Duration) *NoteRateLimiter {
	if maxPerWindow <= 0 {
		maxPerWindow = NoteRateLimitPerMinute
	}
	if window <= 0 {
		window = time.Minute
	}
	return &NoteRateLimiter{
		max:    maxPerWindow,
		window: window,
		hits:   make(map[protocol.DeviceID][]time.Time),
	}
}

// Allow checks and records one incoming note attempt from peerID at now.
func (r *NoteRateLimiter) Allow(peerID protocol.DeviceID, now time.Time) bool {
	if now.IsZero() {
		now = time.Now()
	}
	cutoff := now.Add(-r.window)
	r.mu.Lock()
	defer r.mu.Unlock()

	list := r.hits[peerID]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= r.max {
		r.hits[peerID] = kept
		return false
	}
	kept = append(kept, now)
	r.hits[peerID] = kept
	return true
}

// ValidatePeerNotePayload enforces the 4 KiB cap, allowed types, and control-char stripping.
func ValidatePeerNotePayload(p *PeerNotePayload) error {
	if p == nil {
		return errors.New("empty note payload")
	}
	p.Type = strings.ToLower(strings.TrimSpace(p.Type))
	if p.Type != "note" && p.Type != "urgent_sync" {
		return errors.New("note type must be 'note' or 'urgent_sync'")
	}
	if len(p.Message) >= noteMaxPayloadBytes || len(p.FolderID) > 256 {
		return errors.New("note payload exceeds 4 KiB limit")
	}
	p.FolderID = stripControlRunes(strings.TrimSpace(p.FolderID), 128)
	p.Message = stripControlRunes(strings.TrimSpace(p.Message), noteMaxMessageRunes)

	if p.Type == "urgent_sync" && p.FolderID == "" {
		return errors.New("urgent_sync requires folderId")
	}
	if p.Type == "note" && p.Message == "" {
		return errors.New("note message cannot be empty")
	}
	if p.SentAt.IsZero() {
		p.SentAt = time.Now().UTC()
	}

	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if len(raw)+1 > noteMaxPayloadBytes {
		return errors.New("note payload exceeds 4 KiB limit")
	}
	return nil
}

func stripControlRunes(s string, maxRunes int) string {
	var b strings.Builder
	count := 0
	for _, r := range s {
		if unicode.IsControl(r) && r != ' ' {
			continue
		}
		if maxRunes > 0 && count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	if !utf8.ValidString(b.String()) {
		return strings.ToValidUTF8(b.String(), "")
	}
	return b.String()
}

// RegisterNoteHandler installs the incoming ALPNNote session handler on connections.Service.
func (s *service) RegisterNoteHandler(h NoteConnHandler) {
	s.noteHandlerMut.Lock()
	s.noteHandler = h
	s.noteHandlerMut.Unlock()
}

// SendPeerNote dials expectedID over QUIC/TCP/Relay using ALPNNote and delivers payload.
func (s *service) SendPeerNote(ctx context.Context, expectedID protocol.DeviceID, addrs []string, payload PeerNotePayload) error {
	if s.tlsCfg == nil {
		return errors.New("TLS configuration unavailable")
	}
	if len(addrs) == 0 && s.discoverer != nil {
		if looked, err := s.discoverer.Lookup(ctx, expectedID); err == nil {
			addrs = looked
		}
	}
	return SendPeerNoteWithTLS(ctx, s.tlsCfg, addrs, expectedID, payload)
}

// SendPeerNoteWithTLS delivers payload over a direct or relay ALPNNote TLS stream.
func SendPeerNoteWithTLS(ctx context.Context, baseTLS *tls.Config, addrs []string, expectedID protocol.DeviceID, payload PeerNotePayload) error {
	if baseTLS == nil || len(baseTLS.Certificates) == 0 {
		return errors.New("local TLS device certificate unavailable")
	}
	if err := ValidatePeerNotePayload(&payload); err != nil {
		return err
	}
	if len(addrs) == 0 {
		return errors.New("no reachable addresses for target peer")
	}

	tlsNote := cloneTLSWithSingleALPN(baseTLS, ALPNNote)
	tlsNote.InsecureSkipVerify = true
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
			err = runNoteClientOverDial(ctx, func(dctx context.Context) (PairStream, tls.ConnectionState, error) {
				udpAddr, rErr := net.ResolveUDPAddr(quicNetwork(targetURI), targetURI.Host)
				if rErr != nil {
					return nil, tls.ConnectionState{}, rErr
				}
				pc, lErr := net.ListenPacket("udp", ":0")
				if lErr != nil {
					return nil, tls.ConnectionState{}, lErr
				}
				tr := &quic.Transport{Conn: pc}
				sess, dErr := tr.Dial(dctx, udpAddr, tlsNote, quicConfig)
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
				return &quicTlsConn{Conn: sess, Stream: stream, createdConn: pc}, sess.ConnectionState().TLS, nil
			}, expectedID, payload)
			if err == nil {
				return nil
			}
			lastErr = err

		case strings.HasPrefix(scheme, "tcp"):
			targetURI := fixupPort(uri, config.DefaultTCPPort)
			netw := "tcp"
			if scheme == "tcp4" || scheme == "tcp6" {
				netw = scheme
			}
			err = runNoteClientOverDial(ctx, func(dctx context.Context) (PairStream, tls.ConnectionState, error) {
				raw, dErr := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(dctx, netw, targetURI.Host)
				if dErr != nil {
					return nil, tls.ConnectionState{}, dErr
				}
				tc := tls.Client(raw, tlsNote)
				if hErr := tc.HandshakeContext(dctx); hErr != nil {
					_ = tc.Close()
					return nil, tls.ConnectionState{}, hErr
				}
				return tc, tc.ConnectionState(), nil
			}, expectedID, payload)
			if err == nil {
				return nil
			}
			lastErr = err

		case strings.HasPrefix(scheme, "relay"):
			withPeer := NormalizePairAddressWithPeer(rawAddr, expectedID)
			uWithPeer, pErr := normalizePairTargetURI(withPeer)
			if pErr != nil {
				lastErr = pErr
				continue
			}
			err = runNoteClientOverDial(ctx, func(dctx context.Context) (PairStream, tls.ConnectionState, error) {
				return relayPairDialFunc(dctx, uWithPeer, tlsNote, baseTLS.Certificates)
			}, expectedID, payload)
			if err == nil {
				return nil
			}
			lastErr = err
		}
	}

	if lastErr == nil {
		lastErr = errors.New("could not deliver peer note over QUIC, TCP, or Relay")
	}
	return lastErr
}

func runNoteClientOverDial(ctx context.Context, dialFn pairDialFn, expectedID protocol.DeviceID, payload PeerNotePayload) error {
	dialCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	stream, cs, err := dialFn(dialCtx)
	if err != nil {
		return err
	}
	defer stream.Close()

	if len(cs.PeerCertificates) != 1 {
		return errors.New("peer presented invalid TLS certificate")
	}
	peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
	if expectedID != protocol.EmptyDeviceID && peerID != expectedID {
		return errors.New("peer device ID mismatch")
	}
	_ = stream.SetDeadline(time.Now().Add(8 * time.Second))

	bs, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if len(bs)+1 > noteMaxPayloadBytes {
		return errors.New("note payload exceeds 4 KiB limit")
	}
	if _, err := stream.Write(append(bs, '\n')); err != nil {
		return fmt.Errorf("write note: %w", err)
	}

	ackLine, err := readLineLimited(stream, noteMaxPayloadBytes)
	if err != nil {
		return fmt.Errorf("read note ack: %w", err)
	}
	var ack PeerNoteAck
	if err := json.Unmarshal(ackLine, &ack); err != nil {
		return fmt.Errorf("decode note ack: %w", err)
	}
	if !ack.Accepted {
		if ack.Error == "" {
			ack.Error = "note rejected by peer"
		}
		return errors.New(ack.Error)
	}
	return nil
}
