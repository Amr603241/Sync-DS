// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/connections"
	"github.com/syncthing/syncthing/lib/discover"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/protocol"
)

type pairPINCreateRequest struct {
	BundleIDs []string `json:"bundleIds,omitempty"`
}

type pairJoinRequest struct {
	PIN       string   `json:"pin"`
	HostHint  string   `json:"hostHint,omitempty"`
	DeviceID  string   `json:"deviceID,omitempty"`
	BundleIDs []string `json:"bundleIds,omitempty"`
}

func (s *service) pairingManager() *backup.PairingManager {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.pairingMgr == nil {
		s.pairingMgr = backup.NewPairingManager()
	}
	return s.pairingMgr
}

func (s *service) getSyncDSPairPIN(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required for pairing"))
		return
	}
	st := s.pairingManager().Status(time.Now().UTC())
	sendJSON(w, s.enrichPairStatus(st))
}

func (s *service) postSyncDSPairPIN(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required for pairing"))
		return
	}
	defer r.Body.Close()

	var req pairPINCreateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	myName := s.localDeviceName()
	st, err := s.pairingManager().GeneratePIN(s.id, myName, req.BundleIDs, time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}

	if trig, ok := s.discoverer.(discover.RefreshTriggerer); ok {
		trig.TriggerRefresh(protocol.EmptyDeviceID)
	}

	s.ensureGUILANReachable()
	sendJSON(w, s.enrichPairStatus(st))
}

func (s *service) deleteSyncDSPairPIN(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required for pairing"))
		return
	}
	s.pairingManager().Revoke()
	sendJSON(w, map[string]any{"active": false})
}

func (s *service) postSyncDSPairJoin(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required for pairing"))
		return
	}
	defer r.Body.Close()

	var req pairJoinRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	pin := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, req.PIN)
	if len(pin) != 6 {
		writeJSONError(w, http.StatusBadRequest, errors.New("pairing PIN must be exactly 6 digits"))
		return
	}

	var addrs []string
	var source string
	var targetID protocol.DeviceID
	if rawDev := strings.TrimSpace(req.DeviceID); rawDev != "" {
		parsedID, err := protocol.DeviceIDFromString(rawDev)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, errors.New("invalid peer device ID"))
			return
		}
		targetID = parsedID
	}
	if hint := strings.TrimSpace(req.HostHint); hint != "" {
		if targetID != protocol.EmptyDeviceID {
			hint = connections.NormalizePairAddressWithPeer(hint, targetID)
		}
		addrs = append(addrs, hint)
		if strings.HasPrefix(strings.ToLower(hint), "relay://") {
			source = "relay_hint"
		} else {
			source = "direct_hint"
		}
	}
	if targetID != protocol.EmptyDeviceID && s.discoverer != nil {
		if looked, err := s.discoverer.Lookup(r.Context(), targetID); err == nil {
			for _, a := range looked {
				addrs = append(addrs, connections.NormalizePairAddressWithPeer(a, targetID))
			}
			if source == "" && len(addrs) > 0 {
				source = "wan_discovery"
			}
		}
	}
	if len(addrs) == 0 {
		if pd, ok := s.discoverer.(discover.PairDiscoverer); ok {
			if peer, found := pd.LookupPairPeerByPIN(pin, time.Now().UTC()); found && len(peer.Addresses) > 0 {
				addrs = append(addrs, peer.Addresses...)
				source = "lan_beacon"
			}
		}
	}

	if len(addrs) == 0 {
		writeJSONError(w, http.StatusNotFound, errors.New("no matching peer found for 6-digit PIN on LAN; enter host:port, relay URI, or Device ID for WAN pairing"))
		return
	}

	myName := s.localDeviceName()
	var resp connections.PairResponse
	var err error
	if pairer, ok := s.connectionsService.(connections.Pairer); ok {
		resp, err = pairer.DialAndPair(r.Context(), addrs, pin, myName, req.BundleIDs)
	} else if len(s.deviceCerts) > 0 {
		tlsCfg := &tls.Config{
			Certificates: s.deviceCerts,
			MinVersion:   tls.VersionTLS13,
		}
		resp, err = connections.DialAndPairWithTLS(r.Context(), tlsCfg, addrs, pin, s.id, myName, nil, req.BundleIDs)
	} else {
		err = errors.New("pairing transport service is unavailable")
	}
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err)
		return
	}

	peerID, err := protocol.DeviceIDFromString(resp.DeviceID)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, fmt.Errorf("invalid peer device ID returned: %w", err))
		return
	}

	mergedAddrs := mergePairAddresses(addrs, resp.ListenAddrs)
	if err := s.upsertPairedDevice(peerID, resp.DeviceName, mergedAddrs, req.BundleIDs); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}

	if trig, ok := s.discoverer.(discover.RefreshTriggerer); ok {
		trig.TriggerRefresh(peerID)
	}
	if upg, ok := s.connectionsService.(connections.DirectUpgrader); ok {
		upg.ForceDirectUpgrade(peerID)
	}

	sendJSON(w, map[string]any{
		"paired":     true,
		"source":     source,
		"deviceID":   peerID.String(),
		"name":       resp.DeviceName,
		"addresses":  mergedAddrs,
		"bundleIds":  resp.BundleIDs,
	})
}

func (s *service) handlePairConnection(_ context.Context, stream connections.PairStream, cs tls.ConnectionState) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(15 * time.Second))

	if len(cs.PeerCertificates) != 1 {
		_ = connections.WritePairJSONLine(stream, connections.PairChallenge{Error: "client certificate required"})
		return
	}
	peerID := protocol.NewDeviceID(cs.PeerCertificates[0].Raw)
	if peerID == s.id {
		_ = connections.WritePairJSONLine(stream, connections.PairChallenge{Error: "cannot pair device with itself"})
		return
	}

	now := time.Now().UTC()
	beacon, active := s.pairingManager().ActiveBeacon(now)
	if !active {
		_ = connections.WritePairJSONLine(stream, connections.PairChallenge{Error: "no active 6-digit pairing session"})
		return
	}

	if err := connections.WritePairJSONLine(stream, connections.PairChallenge{
		Nonce:       beacon.Nonce,
		DeviceID:    s.id.String(),
		DeviceName:  s.localDeviceName(),
		ExpiresUnix: beacon.ExpiresUnix,
	}); err != nil {
		return
	}

	var req connections.PairRequest
	if err := connections.ReadPairJSONLine(stream, &req); err != nil {
		return
	}

	outcome, err := s.pairingManager().VerifyProof(req.Nonce, req.ProofHex, peerID.String(), time.Now().UTC())
	if err != nil {
		_ = connections.WritePairJSONLine(stream, connections.PairResponse{
			Accepted: false,
			Error:    err.Error(),
		})
		return
	}

	addAddrs := mergePairAddresses(nil, req.ListenAddrs)
	if err := s.upsertPairedDevice(peerID, req.DeviceName, addAddrs, outcome.BundleIDs); err != nil {
		_ = connections.WritePairJSONLine(stream, connections.PairResponse{
			Accepted: false,
			Error:    "failed to save paired device configuration",
		})
		return
	}

	if trig, ok := s.discoverer.(discover.RefreshTriggerer); ok {
		trig.TriggerRefresh(peerID)
	}
	if upg, ok := s.connectionsService.(connections.DirectUpgrader); ok {
		upg.ForceDirectUpgrade(peerID)
	}

	var myAddrs []string
	if s.connectionsService != nil {
		myAddrs = append(myAddrs, s.connectionsService.ExternalAddresses()...)
		myAddrs = append(myAddrs, s.connectionsService.AllAddresses()...)
	}

	_ = connections.WritePairJSONLine(stream, connections.PairResponse{
		Accepted:    true,
		DeviceID:    s.id.String(),
		DeviceName:  s.localDeviceName(),
		ListenAddrs: mergePairAddresses(nil, myAddrs),
		BundleIDs:   outcome.BundleIDs,
	})
}

func (s *service) upsertPairedDevice(peerID protocol.DeviceID, peerName string, discoveredAddrs []string, bundleIDs []string) error {
	if s.cfg == nil || peerID == protocol.EmptyDeviceID || peerID == s.id {
		return errors.New("invalid configuration or peer device")
	}
	peerName = strings.TrimSpace(peerName)
	addrs := []string{"dynamic"}
	for _, a := range discoveredAddrs {
		a = strings.TrimSpace(a)
		if a == "" || a == "dynamic" || slices.Contains(addrs, a) {
			continue
		}
		addrs = append(addrs, a)
		if len(addrs) >= 6 {
			break
		}
	}

	waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
		found := false
		for i := range cfg.Devices {
			if cfg.Devices[i].DeviceID == peerID {
				found = true
				if cfg.Devices[i].Name == "" && peerName != "" {
					cfg.Devices[i].Name = peerName
				}
				cfg.Devices[i].Paused = false
				for _, a := range addrs {
					if !slices.Contains(cfg.Devices[i].Addresses, a) {
						cfg.Devices[i].Addresses = append(cfg.Devices[i].Addresses, a)
					}
				}
				break
			}
		}
		if !found {
			dev := cfg.Defaults.Device.Copy()
			dev.DeviceID = peerID
			if peerName != "" {
				dev.Name = peerName
			}
			dev.Addresses = addrs
			cfg.Devices = append(cfg.Devices, dev)
		}

		if len(bundleIDs) > 0 {
			folderTargets := backup.ResolveBundleFolderIDs(cfg.Options.FolderBundles, bundleIDs)
			for _, fid := range bundleIDs {
				folderTargets[fid] = true
			}
			for i := range cfg.Folders {
				if _, match := folderTargets[cfg.Folders[i].ID]; !match {
					continue
				}
				alreadyShared := false
				for _, fd := range cfg.Folders[i].Devices {
					if fd.DeviceID == peerID {
						alreadyShared = true
						break
					}
				}
				if !alreadyShared {
					cfg.Folders[i].Devices = append(cfg.Folders[i].Devices, config.FolderDeviceConfiguration{
						DeviceID: peerID,
					})
				}
			}
		}
	})
	if err != nil {
		return err
	}
	waiter.Wait()
	_ = s.cfg.Save()
	return nil
}

func (s *service) localDeviceName() string {
	if s.cfg == nil {
		return ""
	}
	if dev, ok := s.cfg.Device(s.id); ok && strings.TrimSpace(dev.Name) != "" {
		return dev.Name
	}
	return s.id.Short().String()
}

func (s *service) enrichPairStatus(st backup.PairingStatus) map[string]any {
	var wanHint string
	var relayHint string
	var wanHints []string
	if st.Active && s.connectionsService != nil {
		seen := map[string]bool{}
		addHint := func(a string) {
			a = strings.TrimSpace(a)
			if a == "" || seen[a] {
				return
			}
			low := strings.ToLower(a)
			if strings.HasPrefix(low, "relay://") {
				norm := connections.NormalizePairAddressWithPeer(a, s.id)
				if !seen[norm] {
					seen[norm] = true
					if relayHint == "" {
						relayHint = norm
					}
					wanHints = append(wanHints, norm)
				}
				return
			}
			if strings.HasPrefix(low, "quic://") || strings.HasPrefix(low, "tcp://") {
				seen[a] = true
				if wanHint == "" {
					wanHint = a
				}
				wanHints = append(wanHints, a)
			}
		}
		for _, a := range s.connectionsService.ExternalAddresses() {
			addHint(a)
		}
		if wanHint == "" || relayHint == "" {
			for _, a := range s.connectionsService.AllAddresses() {
				addHint(a)
			}
		}
		if wanHint == "" && relayHint != "" {
			wanHint = relayHint
		}
	}
	return map[string]any{
		"active":            st.Active,
		"pin":               st.PIN,
		"deviceID":          st.DeviceID,
		"deviceName":        st.DeviceName,
		"bundleIds":         st.BundleIDs,
		"expiresAt":         st.ExpiresAt,
		"ttlSeconds":        st.TTLSeconds,
		"failedAttempts":    st.FailedAttempts,
		"remainingAttempts": st.RemainingAttempts,
		"wanHint":           wanHint,
		"relayHint":         relayHint,
		"wanHints":          wanHints,
	}
}

func mergePairAddresses(primary, secondary []string) []string {
	var direct []string
	var relays []string
	seen := make(map[string]bool)
	for _, list := range [][]string{primary, secondary} {
		for _, a := range list {
			a = strings.TrimSpace(a)
			if a == "" || a == "dynamic" || seen[a] {
				continue
			}
			seen[a] = true
			if strings.HasPrefix(strings.ToLower(a), "relay://") {
				if len(relays) < 2 {
					relays = append(relays, a)
				}
				continue
			}
			direct = append(direct, a)
			if len(direct) >= 6 {
				return direct
			}
		}
	}
	for _, r := range relays {
		if len(direct) >= 6 {
			break
		}
		direct = append(direct, r)
	}
	return direct
}

type monitorPairRequest struct {
	PIN          string `json:"pin"`
	ClientPubKey string `json:"clientPubKey,omitempty"`
}

var monitorPairLimiter = struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
}{
	attempts: make(map[string][]time.Time),
}

func allowMonitorPairAttempt(remoteAddr string, now time.Time) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil || host == "" {
		host = strings.TrimSpace(remoteAddr)
	}
	monitorPairLimiter.mu.Lock()
	defer monitorPairLimiter.mu.Unlock()
	cutoff := now.Add(-1 * time.Minute)
	recent := monitorPairLimiter.attempts[host][:0]
	for _, ts := range monitorPairLimiter.attempts[host] {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	if len(recent) >= 8 {
		monitorPairLimiter.attempts[host] = recent
		return false
	}
	monitorPairLimiter.attempts[host] = append(recent, now)
	return true
}

func isLoopbackHost(host string) bool {
	h := extractBareHost(host)
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == ""
}

func extractBareHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if strings.Contains(h, "://") {
		if u, err := url.Parse(h); err == nil && u.Host != "" {
			h = strings.ToLower(u.Hostname())
		}
	}
	if strings.HasPrefix(h, "[") {
		if end := strings.Index(h, "]"); end > 0 {
			return h[1:end]
		}
	}
	if strings.Count(h, ":") == 1 {
		if hostPart, _, err := net.SplitHostPort(h); err == nil {
			h = hostPart
		}
	}
	return strings.Trim(h, "[]")
}

func isUnroutableHost(host string) bool {
	h := extractBareHost(host)
	if h == "" || h == "localhost" || h == "0.0.0.0" || h == "::" || h == "::1" || strings.HasPrefix(h, "127.") || strings.HasPrefix(h, "169.254.") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
	}
	return false
}

func isTailscaleCGNAT(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
}

func (s *service) ensureGUILANReachable() {
	if s.cfg == nil {
		return
	}
	guiCfg := s.cfg.GUI()
	if !guiCfg.Enabled || guiCfg.Network() != "tcp" {
		return
	}
	host, port, err := net.SplitHostPort(guiCfg.Address())
	if err != nil || !isLoopbackHost(host) {
		return
	}
	if port == "" {
		port = "8384"
	}
	newAddr := net.JoinHostPort("0.0.0.0", port)
	// Delay slightly so the current pairing HTTP response finishes before the listener restarts on 0.0.0.0.
	go func() {
		time.Sleep(150 * time.Millisecond)
		if waiter, err := s.cfg.Modify(func(cfg *config.Configuration) {
			if cfg.GUI.RawAddress == guiCfg.RawAddress || isLoopbackHost(cfg.GUI.RawAddress) {
				cfg.GUI.RawAddress = newAddr
			}
		}); err == nil {
			waiter.Wait()
			_ = s.cfg.Save()
		}
		_ = doctorFirewallRepair()
	}()
}

func resolveMonitorEndpoints(r *http.Request, scheme, port string, externalAddrs []string) (string, string) {
	var lanURL, wanURL string
	var preferredLanIP, fallbackLanIP, meshIP string

	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP.IsLoopback() {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsUnspecified() || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if isTailscaleCGNAT(ip4) || strings.HasPrefix(s, "10.") {
				if meshIP == "" {
					meshIP = s
				}
				continue
			}
			if !ip4.IsPrivate() {
				continue
			}
			// Prefer 192.168.x.x (typical Wi-Fi/Ethernet) over 172.16-31.x.x (often WSL/Docker/Hyper-V).
			if strings.HasPrefix(s, "192.168.") {
				if preferredLanIP == "" {
					preferredLanIP = s
				}
			} else if fallbackLanIP == "" {
				fallbackLanIP = s
			}
		}
	}
	primaryLanIP := preferredLanIP
	if primaryLanIP == "" {
		primaryLanIP = fallbackLanIP
	}
	if primaryLanIP == "" && meshIP != "" {
		primaryLanIP = meshIP
		meshIP = ""
	}

	reqHost := ""
	reqScheme := scheme
	if r != nil {
		if fwdHost := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); fwdHost != "" {
			reqHost = fwdHost
			if fwdProto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); fwdProto != "" {
				reqScheme = fwdProto
			} else {
				reqScheme = "https"
			}
		} else {
			reqHost = strings.TrimSpace(r.Host)
		}
	}
	if reqHost != "" && !isUnroutableHost(reqHost) {
		hostOnly := reqHost
		if h, _, err := net.SplitHostPort(reqHost); err == nil {
			hostOnly = h
		}
		if ip := net.ParseIP(hostOnly); ip != nil && ip.IsPrivate() {
			lanURL = fmt.Sprintf("%s://%s", scheme, reqHost)
		} else {
			if reqScheme == "" {
				reqScheme = "https"
			}
			wanURL = fmt.Sprintf("%s://%s", reqScheme, reqHost)
		}
	}
	if lanURL == "" && primaryLanIP != "" {
		lanURL = fmt.Sprintf("%s://%s:%s", scheme, primaryLanIP, port)
	}

	// Priority 1: Explicit ?wanUrl= query override or Cloudflare Tunnel env var
	if r != nil {
		if qWan := strings.TrimSpace(r.URL.Query().Get("wanUrl")); qWan != "" {
			if u, err := url.Parse(qWan); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
				wanURL = strings.TrimRight(u.String(), "/")
			}
		}
	}
	if active := getTunnelManager().ActiveWanURL(); active != "" {
		wanURL = active
	}
	for _, envKey := range []string{"SYNCDS_TUNNEL_URL", "CLOUDFLARE_TUNNEL_URL"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			wanURL = strings.TrimRight(v, "/")
			break
		}
	}
	// Priority 2: EasyTier (10.x.x.x) or Tailscale (100.64.0.0/10) mesh interface
	if wanURL == "" && meshIP != "" {
		wanURL = fmt.Sprintf("%s://%s:%s", scheme, meshIP, port)
	}
	// Priority 3: External public address from Sync DS connections
	if wanURL == "" {
		for _, raw := range externalAddrs {
			if u, err := url.Parse(strings.TrimSpace(raw)); err == nil {
				h := u.Hostname()
				if ip := net.ParseIP(h); ip != nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsUnspecified() {
					wanURL = fmt.Sprintf("%s://%s:%s", scheme, h, port)
					break
				}
			}
		}
	}
	if isUnroutableHost(lanURL) {
		lanURL = ""
	}
	if isUnroutableHost(wanURL) {
		wanURL = ""
	}
	return lanURL, wanURL
}

func resolveActiveMacAddress() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	fallbackMac := ""
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			mac := strings.ToUpper(iface.HardwareAddr.String())
			if strings.HasPrefix(ip4.String(), "192.168.") {
				return mac
			}
			if fallbackMac == "" {
				fallbackMac = mac
			}
		}
	}
	return fallbackMac
}

func (s *service) buildMonitorBundle(r *http.Request) map[string]any {
	guiCfg := s.cfg.GUI()
	scheme := "http"
	if guiCfg.UseTLS() {
		scheme = "https"
	}
	port := "8384"
	if _, p, err := net.SplitHostPort(guiCfg.Address()); err == nil && p != "" {
		port = p
	} else if s.listenerAddr != nil {
		if _, p2, err2 := net.SplitHostPort(s.listenerAddr.String()); err2 == nil && p2 != "" {
			port = p2
		}
	}

	var extAddrs []string
	if s.connectionsService != nil {
		extAddrs = s.connectionsService.ExternalAddresses()
	}
	lanURL, wanURL := resolveMonitorEndpoints(r, scheme, port, extAddrs)

	certSha := ""
	if guiCfg.UseTLS() {
		if pemBytes, err := os.ReadFile(locations.Get(locations.HTTPSCertFile)); err == nil {
			if block, _ := pem.Decode(pemBytes); block != nil {
				sum := sha256.Sum256(block.Bytes)
				certSha = strings.ToUpper(hex.EncodeToString(sum[:]))
			}
		}
	}

	macAddr := resolveActiveMacAddress()
	wanURLs := getTunnelManager().ActiveWanURLs()
	if wanURL != "" && (len(wanURLs) == 0 || wanURLs[0] != wanURL) {
		wanURLs = append([]string{wanURL}, wanURLs...)
	}

	payload := map[string]string{
		"lanUrl":        lanURL,
		"wanUrl":        wanURL,
		"wanUrls":       strings.Join(wanURLs, ","),
		"apiKey":        guiCfg.APIKey,
		"tlsCertSha256": certSha,
		"deviceID":      s.id.String(),
		"deviceName":    s.localDeviceName(),
		"macAddress":    macAddr,
	}
	inviteToken := ""
	if rawJSON, err := json.Marshal(payload); err == nil {
		inviteToken = "STINV1:" + base64.RawURLEncoding.EncodeToString(rawJSON)
	}

	return map[string]any{
		"lanUrl":        lanURL,
		"wanUrl":        wanURL,
		"wanUrls":       wanURLs,
		"apiKey":        guiCfg.APIKey,
		"tlsCertSha256": certSha,
		"deviceName":    s.localDeviceName(),
		"deviceID":      s.id.String(),
		"macAddress":    macAddr,
		"inviteToken":   inviteToken,
	}
}

func (s *service) getSyncDSMonitorQR(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	s.ensureGUILANReachable()
	bundle := s.buildMonitorBundle(r)
	q := url.Values{}
	if v, _ := bundle["lanUrl"].(string); v != "" {
		q.Set("url", v)
	}
	if v, _ := bundle["wanUrl"].(string); v != "" {
		q.Set("fallback", v)
	}
	if v, _ := bundle["apiKey"].(string); v != "" {
		q.Set("key", v)
	}
	if v, _ := bundle["tlsCertSha256"].(string); v != "" {
		q.Set("cert", v)
	}
	if v, _ := bundle["deviceName"].(string); v != "" {
		q.Set("name", v)
	}
	if v, _ := bundle["macAddress"].(string); v != "" {
		q.Set("mac", v)
	}
	qrURI := "syncds://pair?" + q.Encode()
	bundle["qrUri"] = qrURI
	bundle["qrImagePath"] = "qr/?text=" + url.QueryEscape(qrURI)
	sendJSON(w, bundle)
}

func (s *service) postNoAuthMonitorPair(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	now := time.Now().UTC()
	if !allowMonitorPairAttempt(r.RemoteAddr, now) {
		writeJSONError(w, http.StatusTooManyRequests, errors.New("too many pairing attempts; wait 1 minute"))
		return
	}

	var req monitorPairRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	pin := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, req.PIN)
	if len(pin) != 6 {
		writeJSONError(w, http.StatusBadRequest, errors.New("pairing PIN must be exactly 6 digits"))
		return
	}

	st := s.pairingManager().Status(now)
	if !st.Active || st.ExpiresAt.Before(now) || st.PIN == "" || subtle.ConstantTimeCompare([]byte(pin), []byte(st.PIN)) != 1 {
		writeJSONError(w, http.StatusForbidden, errors.New("invalid or expired pairing PIN"))
		return
	}

	bundle := s.buildMonitorBundle(r)
	if strings.TrimSpace(req.ClientPubKey) != "" {
		bundle["clipboardKey"] = getOrCreateNodeClipboardKey()
		rawBundle, err := json.Marshal(bundle)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		stinv2, err := sealSTINV2(req.ClientPubKey, rawBundle)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		// Return sealed STINV2 envelope and non-secret connection metadata only.
		sendJSON(w, map[string]any{
			"stinv2":        stinv2,
			"lanUrl":        bundle["lanUrl"],
			"wanUrl":        bundle["wanUrl"],
			"wanUrls":       bundle["wanUrls"],
			"tlsCertSha256": bundle["tlsCertSha256"],
			"deviceName":    bundle["deviceName"],
			"deviceID":      bundle["deviceID"],
			"macAddress":    bundle["macAddress"],
		})
		return
	}
	sendJSON(w, bundle)
}
