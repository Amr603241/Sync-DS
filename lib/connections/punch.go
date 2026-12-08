// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

type PeerPunchOffer struct {
	FromDevice string    `json:"fromDevice"`
	ToDevice   string    `json:"toDevice"`
	PublicAddr string    `json:"publicAddr"`
	Nonce      string    `json:"nonce"`
	CreatedAt  time.Time `json:"createdAt"`
}

type PeerPunchAck struct {
	FromDevice string `json:"fromDevice"`
	ToDevice   string `json:"toDevice"`
	PublicAddr string `json:"publicAddr"`
	Nonce      string `json:"nonce"`
	Accepted   bool   `json:"accepted"`
}

type PunchResult struct {
	DeviceID        string `json:"deviceID"`
	DirectCandidate string `json:"directCandidate"`
	RouteType       string `json:"routeType"`
	Ready           bool   `json:"ready"`
}

type HolePunchCoordinator struct {
	mu      sync.Mutex
	pending map[string]PeerPunchOffer
}

func NewHolePunchCoordinator() *HolePunchCoordinator {
	return &HolePunchCoordinator{
		pending: make(map[string]PeerPunchOffer),
	}
}

func (h *HolePunchCoordinator) CreateOffer(from, to protocol.DeviceID, publicAddr string, now time.Time) (PeerPunchOffer, error) {
	addr := strings.TrimSpace(publicAddr)
	if addr == "" {
		return PeerPunchOffer{}, errors.New("publicAddr is required")
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return PeerPunchOffer{}, errors.New("publicAddr must be host:port")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var rawNonce [12]byte
	if _, err := rand.Read(rawNonce[:]); err != nil {
		return PeerPunchOffer{}, err
	}
	offer := PeerPunchOffer{
		FromDevice: from.String(),
		ToDevice:   to.String(),
		PublicAddr: addr,
		Nonce:      hex.EncodeToString(rawNonce[:]),
		CreatedAt:  now,
	}

	h.mu.Lock()
	for k, v := range h.pending {
		if now.Sub(v.CreatedAt) > 30*time.Second {
			delete(h.pending, k)
		}
	}
	h.pending[offer.Nonce] = offer
	h.mu.Unlock()
	return offer, nil
}

func (h *HolePunchCoordinator) HandleAck(ack PeerPunchAck, now time.Time) (PunchResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	h.mu.Lock()
	offer, ok := h.pending[ack.Nonce]
	if ok {
		delete(h.pending, ack.Nonce)
	}
	h.mu.Unlock()

	if !ok || now.Sub(offer.CreatedAt) > 30*time.Second {
		return PunchResult{}, errors.New("punch offer expired or unknown")
	}
	if !ack.Accepted || ack.FromDevice != offer.ToDevice {
		return PunchResult{}, errors.New("punch ack rejected or peer mismatch")
	}
	cand := "quic://" + strings.TrimSpace(ack.PublicAddr)
	return PunchResult{
		DeviceID:        ack.FromDevice,
		DirectCandidate: cand,
		RouteType:       ClassifyLiveRoute(cand),
		Ready:           true,
	}, nil
}

// ClassifyLiveRoute returns "LAN", "QUIC Direct", "TCP Direct", or "Relay".
func ClassifyLiveRoute(rawURI string) string {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil {
		return "Relay"
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "relay" {
		return "Relay"
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return "LAN"
	}
	if scheme == "quic" {
		return "QUIC Direct"
	}
	if scheme == "tcp" {
		return "TCP Direct"
	}
	return "Relay"
}
