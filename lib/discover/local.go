// Copyright (C) 2014 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package discover

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thejerf/suture/v4"
	"google.golang.org/protobuf/proto"

	"github.com/syncthing/syncthing/internal/gen/discoproto"
	"github.com/syncthing/syncthing/internal/slogutil"
	"github.com/syncthing/syncthing/lib/beacon"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/rand"
	"github.com/syncthing/syncthing/lib/svcutil"
)

type localClient struct {
	*suture.Supervisor
	*cache

	myID     protocol.DeviceID
	addrList AddressLister
	name     string
	evLogger events.Logger

	beacon          beacon.Interface
	localBcastStart time.Time
	localBcastTick  <-chan time.Time
	forcedBcastTick chan time.Time

	pairMut      sync.RWMutex
	pairProvider PairBeaconProvider
	pairPeers    map[string]DiscoveredPairPeer
}

const (
	BroadcastInterval = 30 * time.Second
	CacheLifeTime     = 3 * BroadcastInterval
	Magic             = uint32(0x2EA7D90B) // same as in BEP
	v13Magic          = uint32(0x7D79BC40) // previous version
	// PairBeaconMagic identifies Sync DS v5 ephemeral salted 6-digit PIN LAN beacons.
	PairBeaconMagic = uint32(0x53445031) // "SDP1"
)

// SyncDSPairBeacon is broadcast over LAN while a 6-digit quick pairing PIN is active.
// It carries only a salted SHA256 hash + nonce, never the plaintext 6 digits.
type SyncDSPairBeacon struct {
	Version     int      `json:"v"`
	DeviceID    string   `json:"id"`
	DeviceName  string   `json:"n,omitempty"`
	Addresses   []string `json:"a,omitempty"`
	PINHash     string   `json:"h"`
	Nonce       string   `json:"no"`
	BundleIDs   []string `json:"b,omitempty"`
	ExpiresUnix int64    `json:"exp"`
}

// DiscoveredPairPeer represents an active LAN peer advertising a pairing beacon.
type DiscoveredPairPeer struct {
	DeviceID   string
	DeviceName string
	Addresses  []string
	PINHash    string
	Nonce      string
	BundleIDs  []string
	ExpiresAt  time.Time
}

// PairBeaconProvider returns an active SyncDSPairBeacon when the local node has an active 6-digit PIN.
type PairBeaconProvider func() (SyncDSPairBeacon, bool)

func NewLocal(id protocol.DeviceID, addr string, addrList AddressLister, evLogger events.Logger) (FinderService, error) {
	c := &localClient{
		Supervisor:      suture.New("local", svcutil.SpecWithDebugLogger()),
		myID:            id,
		addrList:        addrList,
		evLogger:        evLogger,
		localBcastTick:  time.NewTicker(BroadcastInterval).C,
		forcedBcastTick: make(chan time.Time, 1),
		localBcastStart: time.Now(),
		cache:           newCache(),
		pairPeers:       make(map[string]DiscoveredPairPeer),
	}

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	if host == "" {
		// A broadcast client
		c.name = "IPv4 local"
		bcPort, err := strconv.Atoi(port)
		if err != nil {
			return nil, err
		}
		c.beacon = beacon.NewBroadcast(bcPort)
	} else {
		// A multicast client
		c.name = "IPv6 local"
		c.beacon = beacon.NewMulticast(addr)
	}
	c.Add(c.beacon)
	c.Add(svcutil.AsService(c.recvAnnouncements, fmt.Sprintf("%s/recv", c)))

	c.Add(svcutil.AsService(c.sendLocalAnnouncements, fmt.Sprintf("%s/sendLocal", c)))

	return c, nil
}

// Lookup returns a list of addresses the device is available at.
func (c *localClient) Lookup(_ context.Context, device protocol.DeviceID) (addresses []string, err error) {
	if cache, ok := c.Get(device); ok {
		if time.Since(cache.when) < CacheLifeTime {
			addresses = cache.Addresses
		}
	}

	return
}

func (c *localClient) String() string {
	return c.name
}

func (c *localClient) Error() error {
	return c.beacon.Error()
}

// TriggerAnnounce schedules an immediate local multicast/broadcast announcement
// without blocking if one is already pending.
func (c *localClient) TriggerAnnounce() {
	if c == nil || c.forcedBcastTick == nil {
		return
	}
	select {
	case c.forcedBcastTick <- time.Now():
	default:
	}
}

// announcementPkt appends the local discovery packet to send to msg. Returns
// true if the packet should be sent, false if there is nothing useful to
// send.
func (c *localClient) announcementPkt(instanceID int64, msg []byte) ([]byte, bool) {
	addrs := c.addrList.AllAddresses()

	// remove all addresses which are not dialable
	addrs = filterUndialableLocal(addrs)

	// do not leak relay tokens to discovery
	addrs = sanitizeRelayAddresses(addrs)

	if len(addrs) == 0 {
		// Nothing to announce
		return msg, false
	}

	pkt := &discoproto.Announce{
		Id:         c.myID[:],
		Addresses:  addrs,
		InstanceId: instanceID,
	}
	bs, _ := proto.Marshal(pkt)

	if pktLen := 4 + len(bs); cap(msg) < pktLen {
		msg = make([]byte, 0, pktLen)
	}
	msg = msg[:4]
	binary.BigEndian.PutUint32(msg, Magic)
	msg = append(msg, bs...)

	return msg, true
}

// SetPairBeaconProvider registers an optional provider supplying salted quick-pair beacons.
func (c *localClient) SetPairBeaconProvider(fn PairBeaconProvider) {
	c.pairMut.Lock()
	c.pairProvider = fn
	c.pairMut.Unlock()
}

// LookupPairPeerByPIN checks discovered active LAN beacons against the 6-digit PIN hash.
func (c *localClient) LookupPairPeerByPIN(pin string, now time.Time) (DiscoveredPairPeer, bool) {
	pin = strings.TrimSpace(pin)
	if len(pin) != 6 {
		return DiscoveredPairPeer{}, false
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	c.pairMut.Lock()
	defer c.pairMut.Unlock()
	for id, peer := range c.pairPeers {
		if !now.Before(peer.ExpiresAt) {
			delete(c.pairPeers, id)
			continue
		}
		if matchesSaltedPairHash(pin, peer.Nonce, peer.PINHash) {
			return peer, true
		}
	}
	return DiscoveredPairPeer{}, false
}

func (c *localClient) pairBeaconPacket() ([]byte, bool) {
	c.pairMut.RLock()
	fn := c.pairProvider
	c.pairMut.RUnlock()
	if fn == nil {
		return nil, false
	}
	pkt, ok := fn()
	if !ok || pkt.PINHash == "" || pkt.Nonce == "" {
		return nil, false
	}
	if len(pkt.Addresses) == 0 && c.addrList != nil {
		addrs := filterUndialableLocal(c.addrList.AllAddresses())
		pkt.Addresses = sanitizeRelayAddresses(addrs)
	}
	raw, err := json.Marshal(pkt)
	if err != nil || len(raw) > 1024 {
		return nil, false
	}
	out := make([]byte, 4+len(raw))
	binary.BigEndian.PutUint32(out, PairBeaconMagic)
	copy(out[4:], raw)
	return out, true
}

func (c *localClient) handlePairBeacon(src net.Addr, payload []byte) {
	var pkt SyncDSPairBeacon
	if err := json.Unmarshal(payload, &pkt); err != nil {
		return
	}
	if pkt.DeviceID == "" || pkt.DeviceID == c.myID.String() || pkt.PINHash == "" || pkt.Nonce == "" {
		return
	}
	exp := time.Unix(pkt.ExpiresUnix, 0).UTC()
	now := time.Now().UTC()
	if !now.Before(exp) {
		return
	}
	if maxExp := now.Add(6 * time.Minute); exp.After(maxExp) {
		exp = maxExp
	}

	var validAddresses []string
	for _, addr := range pkt.Addresses {
		uri, err := url.Parse(addr)
		if err != nil {
			continue
		}
		if len(uri.Host) > 0 {
			host, port, err := net.SplitHostPort(uri.Host)
			if err != nil {
				continue
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsUnspecified() || ip.IsLoopback() {
				if srcIP, _, sErr := net.SplitHostPort(src.String()); sErr == nil {
					uri.Host = net.JoinHostPort(srcIP, port)
				}
			}
			validAddresses = append(validAddresses, uri.String())
		}
	}
	validAddresses = sanitizeRelayAddresses(validAddresses)

	c.pairMut.Lock()
	if c.pairPeers == nil {
		c.pairPeers = make(map[string]DiscoveredPairPeer)
	}
	c.pairPeers[pkt.DeviceID] = DiscoveredPairPeer{
		DeviceID:   pkt.DeviceID,
		DeviceName: pkt.DeviceName,
		Addresses:  validAddresses,
		PINHash:    pkt.PINHash,
		Nonce:      pkt.Nonce,
		BundleIDs:  pkt.BundleIDs,
		ExpiresAt:  exp,
	}
	c.pairMut.Unlock()
}

func matchesSaltedPairHash(pin, nonce, expectedHex string) bool {
	sum := sha256.Sum256([]byte("syncds-pair:" + pin + ":" + strings.TrimSpace(nonce)))
	want, err := hex.DecodeString(strings.TrimSpace(expectedHex))
	return err == nil && hmac.Equal(sum[:], want)
}

func (c *localClient) sendLocalAnnouncements(ctx context.Context) error {
	var msg []byte
	var ok bool
	instanceID := rand.Int63()
	for {
		if msg, ok = c.announcementPkt(instanceID, msg[:0]); ok {
			c.beacon.Send(msg)
		}
		if pMsg, pOK := c.pairBeaconPacket(); pOK {
			c.beacon.Send(pMsg)
		}

		select {
		case <-c.localBcastTick:
		case <-c.forcedBcastTick:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *localClient) recvAnnouncements(ctx context.Context) error {
	b := c.beacon
	warnedAbout := make(map[string]bool)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		buf, addr := b.Recv()
		if addr == nil {
			continue
		}
		if len(buf) < 4 {
			slog.DebugContext(ctx, "received short packet", "address", addr.String())
			continue
		}

		magic := binary.BigEndian.Uint32(buf)
		switch magic {
		case Magic:
			// All good

		case v13Magic:
			// Old version
			if !warnedAbout[addr.String()] {
				slog.ErrorContext(ctx, "Incompatible (v0.13) local discovery packet - upgrade that device to connect", slogutil.Address(addr))
				warnedAbout[addr.String()] = true
			}
			continue

		case PairBeaconMagic:
			c.handlePairBeacon(addr, buf[4:])
			continue

		default:
			slog.DebugContext(ctx, "Incorrect magic", "magic", magic, "address", addr)
			continue
		}

		var pkt discoproto.Announce
		err := proto.Unmarshal(buf[4:], &pkt)
		if err != nil && !errors.Is(err, io.EOF) {
			slog.DebugContext(ctx, "Failed to unmarshal local announcement", "address", addr, slogutil.Error(err), "packet", hex.Dump(buf[4:]))
			continue
		}

		id, _ := protocol.DeviceIDFromBytes(pkt.Id)
		slog.DebugContext(ctx, "Received local announcement", "address", addr, "device", id)

		var newDevice bool
		if !bytes.Equal(pkt.Id, c.myID[:]) {
			newDevice = c.registerDevice(addr, &pkt)
		}

		if newDevice {
			// Force a transmit to announce ourselves, if we are ready to do
			// so right away.
			select {
			case c.forcedBcastTick <- time.Now():
			default:
			}
		}
	}
}

func (c *localClient) registerDevice(src net.Addr, device *discoproto.Announce) bool {
	// Remember whether we already had a valid cache entry for this device.
	// If the instance ID has changed the remote device has restarted since
	// we last heard from it, so we should treat it as a new device.

	id, err := protocol.DeviceIDFromBytes(device.Id)
	if err != nil {
		l.Debugf("discover: Failed to parse device ID %x: %v", device.Id, err)
		return false
	}

	ce, existsAlready := c.Get(id)
	isNewDevice := !existsAlready || time.Since(ce.when) > CacheLifeTime || ce.instanceID != device.InstanceId

	// Any empty or unspecified addresses should be set to the source address
	// of the announcement. We also skip any addresses we can't parse.

	l.Debugln("discover: Registering addresses for", id)
	var validAddresses []string
	for _, addr := range device.Addresses {
		u, err := url.Parse(addr)
		if err != nil {
			continue
		}

		tcpAddr, err := net.ResolveTCPAddr("tcp", u.Host)
		if err != nil {
			continue
		}

		if len(tcpAddr.IP) == 0 || tcpAddr.IP.IsUnspecified() {
			srcAddr, err := net.ResolveTCPAddr("tcp", src.String())
			if err != nil {
				continue
			}

			// Do not use IPv6 source address if requested scheme is tcp4
			if u.Scheme == "tcp4" && srcAddr.IP.To4() == nil {
				continue
			}

			// Do not use IPv4 source address if requested scheme is tcp6
			if u.Scheme == "tcp6" && srcAddr.IP.To4() != nil {
				continue
			}

			host, _, err := net.SplitHostPort(src.String())
			if err != nil {
				continue
			}
			u.Host = net.JoinHostPort(host, strconv.Itoa(tcpAddr.Port))
			l.Debugf("discover: Reconstructed URL is %v", u)
			validAddresses = append(validAddresses, u.String())
			l.Debugf("discover: Replaced address %v in %s to get %s", tcpAddr.IP, addr, u.String())
		} else {
			validAddresses = append(validAddresses, addr)
			l.Debugf("discover: Accepted address %s verbatim", addr)
		}
	}

	c.Set(id, CacheEntry{
		Addresses:  validAddresses,
		when:       time.Now(),
		found:      true,
		instanceID: device.InstanceId,
	})

	if isNewDevice {
		c.evLogger.Log(events.DeviceDiscovered, map[string]any{
			"device": id.String(),
			"addrs":  validAddresses,
		})
	}

	return isNewDevice
}

// filterUndialableLocal returns the list of addresses after removing any
// localhost, multicast, broadcast or port-zero addresses.
func filterUndialableLocal(addrs []string) []string {
	filtered := addrs[:0]
	for _, addr := range addrs {
		u, err := url.Parse(addr)
		if err != nil {
			continue
		}

		tcpAddr, err := net.ResolveTCPAddr("tcp", u.Host)
		if err != nil {
			continue
		}

		switch {
		case len(tcpAddr.IP) == 0:
		case tcpAddr.Port == 0:
		case tcpAddr.IP.IsGlobalUnicast(), tcpAddr.IP.IsLinkLocalUnicast(), tcpAddr.IP.IsUnspecified():
			filtered = append(filtered, addr)
		}
	}
	return filtered
}

func sanitizeRelayAddresses(addrs []string) []string {
	filtered := addrs[:0]
	allowlist := []string{"id"}

	for _, addr := range addrs {
		u, err := url.Parse(addr)
		if err != nil {
			continue
		}

		if u.Scheme == "relay" {
			s := url.Values{}
			q := u.Query()

			for _, w := range allowlist {
				if q.Has(w) {
					s.Add(w, q.Get(w))
				}
			}

			u.RawQuery = s.Encode()
			addr = u.String()
		}

		filtered = append(filtered, addr)
	}
	return filtered
}
