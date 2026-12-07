// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/stringutil"
)

const multiPathCooldownDuration = 45 * time.Second

// RouteKind categorizes a peer transport address by link class.
type RouteKind string

const (
	RouteKindLAN     RouteKind = "lan"
	RouteKindQUIC    RouteKind = "quic"
	RouteKindTCP     RouteKind = "tcp"
	RouteKindRelay   RouteKind = "relay"
	RouteKindUnknown RouteKind = "unknown"
)

// RouteCandidate describes a candidate dial/active address for a peer device.
type RouteCandidate struct {
	Address      string    `json:"address"`
	Kind         RouteKind `json:"kind"`
	PriorityRank int       `json:"priorityRank"`
	IsLAN        bool      `json:"isLAN"`
	IsRelay      bool      `json:"isRelay"`
	Active       bool      `json:"active"`
	Pinned       bool      `json:"pinned"`
	Cooldown     bool      `json:"cooldown,omitempty"`
	Reachable    bool      `json:"reachable"`
	LatencyMs    float64   `json:"latencyMs,omitempty"`
	LastError    string    `json:"lastError,omitempty"`
	LastProbedAt time.Time `json:"lastProbedAt,omitempty"`
}

// MultiPathInspector provides route inspection, RTT probing, and manual pinning
// with automatic failover for peer devices.
type MultiPathInspector interface {
	GetDeviceRoutes(deviceID protocol.DeviceID) []RouteCandidate
	ProbeRoutes(ctx context.Context, deviceID protocol.DeviceID) ([]RouteCandidate, error)
	PinRoute(deviceID protocol.DeviceID, addr string) error
}

type routeObservation struct {
	latencyMs    float64
	reachable    bool
	lastError    string
	lastProbedAt time.Time
	failCount    int
	cooldownEnd  time.Time
}

type multiPathTracker struct {
	mu        sync.RWMutex
	isLANHost func(host string) bool
	probeFn   func(ctx context.Context, uri *url.URL) (time.Duration, error)
	obs       map[protocol.DeviceID]map[string]*routeObservation
}

func newMultiPathTracker(isLANFn func(host string) bool) *multiPathTracker {
	if isLANFn == nil {
		isLANFn = defaultIsLANHost
	}
	return &multiPathTracker{
		isLANHost: isLANFn,
		probeFn:   defaultProbeRouteURI,
		obs:       make(map[protocol.DeviceID]map[string]*routeObservation),
	}
}

// ClassifyRouteCandidate parses rawAddr and computes its deterministic ranking tier:
// LAN (0) < QUIC Direct (1) < TCP Direct (2) < Relay (3).
func ClassifyRouteCandidate(rawAddr string, isLANFn func(host string) bool) RouteCandidate {
	addr := strings.TrimSpace(rawAddr)
	if isLANFn == nil {
		isLANFn = defaultIsLANHost
	}
	cand := RouteCandidate{
		Address:      addr,
		Kind:         RouteKindUnknown,
		PriorityRank: 4,
	}
	u, err := url.Parse(addr)
	if err != nil {
		return cand
	}
	scheme := strings.ToLower(u.Scheme)
	if strings.HasPrefix(scheme, "relay") {
		cand.Kind = RouteKindRelay
		cand.PriorityRank = 3
		cand.IsRelay = true
		return cand
	}
	if u.Host != "" && isLANFn(u.Host) {
		cand.Kind = RouteKindLAN
		cand.PriorityRank = 0
		cand.IsLAN = true
		return cand
	}
	if strings.HasPrefix(scheme, "quic") {
		cand.Kind = RouteKindQUIC
		cand.PriorityRank = 1
		return cand
	}
	if strings.HasPrefix(scheme, "tcp") {
		cand.Kind = RouteKindTCP
		cand.PriorityRank = 2
		return cand
	}
	return cand
}

// SortRouteCandidates orders candidates deterministically:
// healthy pinned routes first, then by PriorityRank (LAN < QUIC < TCP < Relay),
// then active/reachable/lower latency.
func SortRouteCandidates(cands []RouteCandidate, pinnedAddr string) {
	pinnedNorm := strings.TrimSpace(pinnedAddr)
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		aPinnedHealthy := pinnedNorm != "" && strings.EqualFold(a.Address, pinnedNorm) && !a.Cooldown
		bPinnedHealthy := pinnedNorm != "" && strings.EqualFold(b.Address, pinnedNorm) && !b.Cooldown
		if aPinnedHealthy != bPinnedHealthy {
			return aPinnedHealthy
		}
		if a.Cooldown != b.Cooldown {
			return !a.Cooldown
		}
		if a.PriorityRank != b.PriorityRank {
			return a.PriorityRank < b.PriorityRank
		}
		if a.Active != b.Active {
			return a.Active
		}
		if a.Reachable != b.Reachable {
			return a.Reachable
		}
		if a.LatencyMs > 0 && b.LatencyMs > 0 && a.LatencyMs != b.LatencyMs {
			return a.LatencyMs < b.LatencyMs
		}
		return a.Address < b.Address
	})
}

func (t *multiPathTracker) RecordDialFailure(deviceID protocol.DeviceID, addr string, err error, now time.Time) {
	if deviceID == protocol.EmptyDeviceID || strings.TrimSpace(addr) == "" {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	key := strings.TrimSpace(addr)
	t.mu.Lock()
	defer t.mu.Unlock()
	devMap := t.obs[deviceID]
	if devMap == nil {
		devMap = make(map[string]*routeObservation)
		t.obs[deviceID] = devMap
	}
	ob := devMap[key]
	if ob == nil {
		ob = &routeObservation{}
		devMap[key] = ob
	}
	ob.failCount++
	ob.reachable = false
	if err != nil {
		ob.lastError = err.Error()
	}
	ob.cooldownEnd = now.Add(multiPathCooldownDuration)
}

func (t *multiPathTracker) RecordDialSuccess(deviceID protocol.DeviceID, addr string, rtt time.Duration, now time.Time) {
	if deviceID == protocol.EmptyDeviceID || strings.TrimSpace(addr) == "" {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	key := strings.TrimSpace(addr)
	t.mu.Lock()
	defer t.mu.Unlock()
	devMap := t.obs[deviceID]
	if devMap == nil {
		devMap = make(map[string]*routeObservation)
		t.obs[deviceID] = devMap
	}
	ob := devMap[key]
	if ob == nil {
		ob = &routeObservation{}
		devMap[key] = ob
	}
	ob.failCount = 0
	ob.cooldownEnd = time.Time{}
	ob.reachable = true
	ob.lastError = ""
	if rtt > 0 {
		ob.latencyMs = float64(rtt.Microseconds()) / 1000.0
	}
	ob.lastProbedAt = now
}

func (t *multiPathTracker) ClearCooldown(deviceID protocol.DeviceID, addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	devMap := t.obs[deviceID]
	if devMap == nil {
		return
	}
	if addr == "" {
		for _, ob := range devMap {
			ob.failCount = 0
			ob.cooldownEnd = time.Time{}
		}
		return
	}
	if ob := devMap[strings.TrimSpace(addr)]; ob != nil {
		ob.failCount = 0
		ob.cooldownEnd = time.Time{}
	}
}

func (t *multiPathTracker) IsInCooldown(deviceID protocol.DeviceID, addr string, now time.Time) bool {
	if now.IsZero() {
		now = time.Now()
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	devMap := t.obs[deviceID]
	if devMap == nil {
		return false
	}
	ob := devMap[strings.TrimSpace(addr)]
	if ob == nil {
		return false
	}
	return !ob.cooldownEnd.IsZero() && now.Before(ob.cooldownEnd)
}

func (t *multiPathTracker) ApplyState(deviceID protocol.DeviceID, cands []RouteCandidate, pinnedAddr string, now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	pinnedNorm := strings.TrimSpace(pinnedAddr)

	t.mu.RLock()
	devMap := t.obs[deviceID]
	for i := range cands {
		if pinnedNorm != "" && strings.EqualFold(cands[i].Address, pinnedNorm) {
			cands[i].Pinned = true
		}
		if devMap != nil {
			if ob := devMap[cands[i].Address]; ob != nil {
				cands[i].Reachable = ob.reachable
				cands[i].LatencyMs = ob.latencyMs
				cands[i].LastError = ob.lastError
				cands[i].LastProbedAt = ob.lastProbedAt
				cands[i].Cooldown = !ob.cooldownEnd.IsZero() && now.Before(ob.cooldownEnd)
			}
		}
	}
	t.mu.RUnlock()

	SortRouteCandidates(cands, pinnedNorm)
}

func (t *multiPathTracker) OrderDialAddresses(deviceID protocol.DeviceID, addrs []string, pinnedAddr string, now time.Time) []string {
	unique := stringutil.UniqueTrimmedStrings(addrs)
	if len(unique) <= 1 {
		return unique
	}
	cands := make([]RouteCandidate, 0, len(unique))
	for _, a := range unique {
		cands = append(cands, ClassifyRouteCandidate(a, t.isLANHost))
	}
	t.ApplyState(deviceID, cands, pinnedAddr, now)
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.Address
	}
	return out
}

func (t *multiPathTracker) Probe(ctx context.Context, deviceID protocol.DeviceID, addrs []string, activeAddr string, devCfg config.DeviceConfiguration) ([]RouteCandidate, error) {
	unique := stringutil.UniqueTrimmedStrings(addrs)
	if len(unique) == 0 {
		return nil, nil
	}
	cands := make([]RouteCandidate, len(unique))
	var wg sync.WaitGroup
	for i, raw := range unique {
		c := ClassifyRouteCandidate(raw, t.isLANHost)
		if activeAddr != "" && strings.EqualFold(raw, activeAddr) {
			c.Active = true
		}
		if devCfg.PinnedAddress != "" && strings.EqualFold(raw, devCfg.PinnedAddress) {
			c.Pinned = true
		}
		cands[i] = c
		wg.Add(1)
		go func(idx int, addrStr string) {
			defer wg.Done()
			u, err := url.Parse(addrStr)
			if err != nil {
				t.RecordDialFailure(deviceID, addrStr, err, time.Now())
				return
			}
			pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			rtt, err := t.probeFn(pCtx, u)
			if err != nil {
				t.RecordDialFailure(deviceID, addrStr, err, time.Now())
				return
			}
			t.RecordDialSuccess(deviceID, addrStr, rtt, time.Now())
		}(i, raw)
	}
	wg.Wait()
	t.ApplyState(deviceID, cands, devCfg.PinnedAddress, time.Now())
	return cands, nil
}

// ValidatePinAddress validates a route address used for manual route pinning.
func ValidatePinAddress(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", errors.New("route address cannot contain whitespace")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid route address URI")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "tcp", "tcp4", "tcp6", "quic", "quic4", "quic6", "relay":
		return trimmed, nil
	default:
		return "", errors.New("unsupported route scheme (allowed: quic, tcp, relay)")
	}
}

func defaultIsLANHost(host string) bool {
	h := host
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		h = parsedHost
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func defaultProbeRouteURI(ctx context.Context, u *url.URL) (time.Duration, error) {
	if u == nil || u.Host == "" {
		return 0, errors.New("missing host")
	}
	scheme := strings.ToLower(u.Scheme)
	start := time.Now()
	switch {
	case strings.HasPrefix(scheme, "quic"):
		target := u.Host
		if _, _, err := net.SplitHostPort(target); err != nil {
			target = net.JoinHostPort(target, "22000")
		}
		d := &net.Dialer{Timeout: 2 * time.Second}
		conn, err := d.DialContext(ctx, "udp", target)
		if err != nil {
			return 0, err
		}
		_ = conn.Close()
		return max(time.Since(start), time.Millisecond), nil
	case strings.HasPrefix(scheme, "tcp"), strings.HasPrefix(scheme, "relay"):
		target := u.Host
		if _, _, err := net.SplitHostPort(target); err != nil {
			defPort := "22000"
			if strings.HasPrefix(scheme, "relay") {
				defPort = "22067"
			}
			target = net.JoinHostPort(target, defPort)
		}
		d := &net.Dialer{Timeout: 2 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", target)
		if err != nil {
			return 0, err
		}
		_ = conn.Close()
		return max(time.Since(start), time.Millisecond), nil
	default:
		return 0, errors.New("unsupported transport scheme")
	}
}

func (s *service) ensureMultiPathTracker() *multiPathTracker {
	s.multiPathMut.Lock()
	defer s.multiPathMut.Unlock()
	if s.multiPathTracker == nil {
		var isLAN func(string) bool
		if s.lanChecker != nil {
			isLAN = s.lanChecker.isLANHost
		}
		s.multiPathTracker = newMultiPathTracker(isLAN)
	}
	return s.multiPathTracker
}

func (s *service) collectDeviceRouteCandidates(ctx context.Context, devCfg config.DeviceConfiguration) ([]string, string) {
	var addrs []string
	for _, a := range devCfg.Addresses {
		if a == "dynamic" {
			if s.discoverer != nil {
				if cached, ok := s.discoverer.Cache()[devCfg.DeviceID]; ok {
					addrs = append(addrs, cached.Addresses...)
				} else if ctx != nil {
					if looked, err := s.discoverer.Lookup(ctx, devCfg.DeviceID); err == nil {
						addrs = append(addrs, looked...)
					}
				}
			}
		} else if a != "" {
			addrs = append(addrs, a)
		}
	}
	activeAddr := ""
	if activeRemotes := s.activeRemoteAddrs(devCfg.DeviceID); len(activeRemotes) > 0 {
		for _, candidate := range addrs {
			if u, err := url.Parse(candidate); err == nil {
				for _, hostPort := range activeRemotes {
					if strings.EqualFold(u.Host, hostPort) {
						activeAddr = candidate
						break
					}
				}
				if activeAddr != "" {
					break
				}
			}
		}
	}
	if devCfg.PinnedAddress != "" && !slices.Contains(addrs, devCfg.PinnedAddress) {
		addrs = append(addrs, devCfg.PinnedAddress)
	}
	return stringutil.UniqueTrimmedStrings(addrs), activeAddr
}

// GetDeviceRoutes returns ranked route candidates and cached telemetry for deviceID.
func (s *service) GetDeviceRoutes(deviceID protocol.DeviceID) []RouteCandidate {
	devCfg, ok := s.cfg.Device(deviceID)
	if !ok {
		return nil
	}
	tracker := s.ensureMultiPathTracker()
	addrs, activeAddr := s.collectDeviceRouteCandidates(nil, devCfg)
	cands := make([]RouteCandidate, 0, len(addrs))
	for _, a := range addrs {
		c := ClassifyRouteCandidate(a, tracker.isLANHost)
		if activeAddr != "" && strings.EqualFold(a, activeAddr) {
			c.Active = true
		}
		cands = append(cands, c)
	}
	tracker.ApplyState(deviceID, cands, devCfg.PinnedAddress, time.Now())
	return cands
}

// ProbeRoutes runs bounded reachability/latency probes across candidate addresses for deviceID.
func (s *service) ProbeRoutes(ctx context.Context, deviceID protocol.DeviceID) ([]RouteCandidate, error) {
	devCfg, ok := s.cfg.Device(deviceID)
	if !ok {
		return nil, errors.New("unknown device")
	}
	tracker := s.ensureMultiPathTracker()
	addrs, activeAddr := s.collectDeviceRouteCandidates(ctx, devCfg)
	return tracker.Probe(ctx, deviceID, addrs, activeAddr, devCfg)
}

// PinRoute persists a preferred route address on deviceID (empty clears pinning)
// and triggers an immediate connection refresh so the preference takes effect.
func (s *service) PinRoute(deviceID protocol.DeviceID, addr string) error {
	if deviceID == protocol.EmptyDeviceID || deviceID == s.myID {
		return errors.New("invalid remote device ID")
	}
	cleaned, err := ValidatePinAddress(addr)
	if err != nil {
		return err
	}
	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		for i := range cfg.Devices {
			if cfg.Devices[i].DeviceID == deviceID {
				cfg.Devices[i].PinnedAddress = cleaned
				if cleaned != "" && !slices.Contains(cfg.Devices[i].Addresses, "dynamic") && !slices.Contains(cfg.Devices[i].Addresses, cleaned) {
					cfg.Devices[i].Addresses = append(cfg.Devices[i].Addresses, cleaned)
				}
				return
			}
		}
	})
	if err != nil {
		return err
	}
	waiter.Wait()
	_ = s.cfg.Save()
	tracker := s.ensureMultiPathTracker()
	tracker.ClearCooldown(deviceID, cleaned)
	s.ForceDirectUpgrade(deviceID)
	return nil
}
