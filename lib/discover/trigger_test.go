// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package discover

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

type mockTriggerFinder struct {
	triggered int
}

func (m *mockTriggerFinder) Lookup(_ context.Context, _ protocol.DeviceID) ([]string, error) {
	return nil, nil
}
func (*mockTriggerFinder) Error() error                    { return nil }
func (*mockTriggerFinder) String() string                  { return "mock-trigger" }
func (*mockTriggerFinder) Cache() map[protocol.DeviceID]CacheEntry { return nil }
func (m *mockTriggerFinder) TriggerAnnounce() {
	m.triggered++
}

func TestLocalClientTriggerAnnounceNonBlocking(t *testing.T) {
	c := &localClient{
		forcedBcastTick: make(chan time.Time, 1),
	}

	// Multiple back-to-back calls must not block even before sendLocalAnnouncements drains.
	c.TriggerAnnounce()
	c.TriggerAnnounce()
	c.TriggerAnnounce()

	select {
	case <-c.forcedBcastTick:
	default:
		t.Fatal("expected buffered forcedBcastTick notification")
	}
}

func TestManagerTriggerRefreshClearsCacheAndCallsFinders(t *testing.T) {
	tf := &mockTriggerFinder{}
	devID := protocol.DeviceID{1, 2, 3}

	cache := newCache()
	cache.Set(devID, CacheEntry{found: false, when: time.Now()})

	m := &manager{
		finders: map[string]cachedFinder{
			"local-v4": {
				Finder:       tf,
				cache:        cache,
				cacheTime:    time.Minute,
				negCacheTime: time.Minute,
			},
		},
	}

	m.TriggerRefresh(devID)

	if tf.triggered != 1 {
		t.Fatalf("triggered = %d, want 1", tf.triggered)
	}
	if _, ok := cache.Get(devID); ok {
		t.Fatal("expected cached negative lookup for deviceID to be invalidated on TriggerRefresh")
	}
}

func TestLocalClientPairBeaconRoundTripAndLookup(t *testing.T) {
	myID := protocol.DeviceID{1, 1, 1}
	peerID := protocol.DeviceID{2, 2, 2}

	c := &localClient{
		myID:      myID,
		pairPeers: make(map[string]DiscoveredPairPeer),
	}

	nonce := "0123456789abcdef"
	pin := "482915"
	sum := sha256.Sum256([]byte("syncds-pair:" + pin + ":" + nonce))
	pkt := SyncDSPairBeacon{
		Version:     1,
		DeviceID:    peerID.String(),
		DeviceName:  "Branch-NAS",
		Addresses:   []string{"tcp://0.0.0.0:22000"},
		PINHash:     hex.EncodeToString(sum[:]),
		Nonce:       nonce,
		BundleIDs:   []string{"team"},
		ExpiresUnix: time.Now().UTC().Add(3 * time.Minute).Unix(),
	}

	raw, err := json.Marshal(pkt)
	if err != nil {
		t.Fatal(err)
	}
	wire := make([]byte, 4+len(raw))
	binary.BigEndian.PutUint32(wire, PairBeaconMagic)
	copy(wire[4:], raw)

	srcAddr := &net.UDPAddr{IP: net.ParseIP("192.168.10.44"), Port: 21027}
	c.handlePairBeacon(srcAddr, wire[4:])

	foundPeer, ok := c.LookupPairPeerByPIN(pin, time.Now().UTC())
	if !ok {
		t.Fatal("expected LookupPairPeerByPIN to resolve peer from salted beacon")
	}
	if foundPeer.DeviceID != peerID.String() || len(foundPeer.Addresses) == 0 || foundPeer.Addresses[0] != "tcp://192.168.10.44:22000" {
		t.Fatalf("unexpected resolved pair peer: %+v", foundPeer)
	}

	if _, wrongOK := c.LookupPairPeerByPIN("000000", time.Now().UTC()); wrongOK {
		t.Fatal("expected wrong PIN not to match")
	}
}
