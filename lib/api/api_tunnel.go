// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var tryCloudflareURLRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)
var tunnelTokenValidRe = regexp.MustCompile(`^[A-Za-z0-9._=-]+$`)

func validateTunnelToken(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "", nil
	}
	if len(t) < 16 || len(t) > 2048 || strings.HasPrefix(t, "-") || !tunnelTokenValidRe.MatchString(t) {
		return "", errors.New("invalid cloudflare tunnel token format")
	}
	return t, nil
}

func validateTunnelURL(raw string) (string, error) {
	uStr := strings.TrimRight(strings.TrimSpace(raw), "/")
	if uStr == "" {
		return "", nil
	}
	if strings.ContainsAny(uStr, "\r\n\x00 ") {
		return "", errors.New("invalid control character in tunnel URL")
	}
	lower := strings.ToLower(uStr)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", errors.New("tunnel URL must use http or https")
	}
	if isUnroutableHost(uStr) {
		return "", errors.New("tunnel URL host is not routable")
	}
	return uStr, nil
}

type persistentTunnelConfig struct {
	AutoStartTunnel bool   `json:"autoStartTunnel"`
	TunnelToken     string `json:"tunnelToken,omitempty"`
	NamedWanURL     string `json:"namedWanUrl,omitempty"`
	LastWanURL      string `json:"lastWanUrl,omitempty"`
}

// TunnelStatus describes the live state of the Sync DS persistent remote tunnel.
type TunnelStatus struct {
	Enabled         bool     `json:"enabled"`
	Active          bool     `json:"active"`
	Installing      bool     `json:"installing,omitempty"`
	AutoStartTunnel bool     `json:"autoStartTunnel"`
	HasToken        bool     `json:"hasToken,omitempty"`
	WanURL          string   `json:"wanUrl,omitempty"`
	WanURLs         []string `json:"wanUrls,omitempty"`
	Provider        string   `json:"provider,omitempty"`
	LastError       string   `json:"lastError,omitempty"`
}

// TunnelManager supervises a persistent cloudflared tunnel (Named Token or
// Quick Tunnel with Auto-Heal) and exposes active EasyTier/Tailscale mesh URLs.
type TunnelManager struct {
	mu          sync.Mutex
	enabled     bool
	active      bool
	installing  bool
	autoStart   bool
	tunnelToken string
	namedWanURL string
	wanURL      string
	provider    string
	lastErr     string
	stateFile   string
	cancel      context.CancelFunc

	lookPath    func(file string) (string, error)
	statFile    func(name string) (os.FileInfo, error)
	autoInstall bool
}

func NewTunnelManager() *TunnelManager {
	return &TunnelManager{
		lookPath:    exec.LookPath,
		statFile:    os.Stat,
		autoInstall: true,
	}
}

func detectAllMeshURLs(scheme, port string) []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var urls []string
	seen := make(map[string]bool)
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil || ip4.IsUnspecified() || ip4.IsLinkLocalUnicast() {
			continue
		}
		s := ip4.String()
		if isTailscaleCGNAT(ip4) || strings.HasPrefix(s, "10.") {
			u := fmt.Sprintf("%s://%s:%s", scheme, s, port)
			if !seen[u] {
				seen[u] = true
				urls = append(urls, u)
			}
		}
	}
	return urls
}

func detectActiveMeshURL(scheme, port string) string {
	urls := detectAllMeshURLs(scheme, port)
	if len(urls) > 0 {
		return urls[0]
	}
	return ""
}

func (tm *TunnelManager) SetStateFile(path string) {
	tm.mu.Lock()
	tm.stateFile = path
	tm.mu.Unlock()
	tm.loadStateLockedSafe()
}

func (tm *TunnelManager) loadStateLockedSafe() {
	tm.mu.Lock()
	sf := tm.stateFile
	tm.mu.Unlock()
	if sf == "" {
		return
	}
	raw, err := os.ReadFile(sf)
	if err != nil {
		return
	}
	var cfg persistentTunnelConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return
	}
	tm.mu.Lock()
	tm.autoStart = cfg.AutoStartTunnel
	tm.tunnelToken = strings.TrimSpace(cfg.TunnelToken)
	tm.namedWanURL = strings.TrimRight(strings.TrimSpace(cfg.NamedWanURL), "/")
	if tm.wanURL == "" && cfg.NamedWanURL != "" {
		tm.wanURL = tm.namedWanURL
	}
	tm.mu.Unlock()
}

func (tm *TunnelManager) saveStateLocked() {
	if tm.stateFile == "" {
		return
	}
	cfg := persistentTunnelConfig{
		AutoStartTunnel: tm.autoStart,
		TunnelToken:     tm.tunnelToken,
		NamedWanURL:     tm.namedWanURL,
		LastWanURL:      tm.wanURL,
	}
	if b, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.MkdirAll(filepath.Dir(tm.stateFile), 0o755)
		_ = os.WriteFile(tm.stateFile, b, 0o600)
	}
}

func (tm *TunnelManager) collectWanURLsLocked() []string {
	var out []string
	seen := make(map[string]bool)
	add := func(u string) {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u != "" && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	add(tm.namedWanURL)
	add(tm.wanURL)
	for _, mesh := range detectAllMeshURLs("http", "8384") {
		add(mesh)
	}
	return out
}

func (tm *TunnelManager) Status() TunnelStatus {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	all := tm.collectWanURLsLocked()
	primary := ""
	if len(all) > 0 {
		primary = all[0]
	}
	active := tm.active || (len(all) > 0 && primary != "")
	provider := tm.provider
	if provider == "" && len(all) > 0 && tm.tunnelToken == "" && tm.wanURL == "" {
		provider = "mesh"
	}
	return TunnelStatus{
		Enabled:         tm.enabled,
		Active:          active,
		Installing:      tm.installing,
		AutoStartTunnel: tm.autoStart,
		HasToken:        tm.tunnelToken != "",
		WanURL:          primary,
		WanURLs:         all,
		Provider:        provider,
		LastError:       tm.lastErr,
	}
}

func (tm *TunnelManager) ActiveWanURL() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	all := tm.collectWanURLsLocked()
	if len(all) > 0 {
		return all[0]
	}
	return ""
}

func (tm *TunnelManager) ActiveWanURLs() []string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.collectWanURLsLocked()
}

func (tm *TunnelManager) StartWithOptions(targetURL, token, namedWanURL string, autoStart bool) TunnelStatus {
	tm.mu.Lock()
	if tm.cancel != nil {
		tm.cancel()
		tm.cancel = nil
	}
	tm.enabled = true
	tm.autoStart = autoStart
	tm.lastErr = ""
	if strings.TrimSpace(token) != "" {
		tm.tunnelToken = strings.TrimSpace(token)
	}
	if strings.TrimSpace(namedWanURL) != "" {
		tm.namedWanURL = strings.TrimRight(strings.TrimSpace(namedWanURL), "/")
		tm.wanURL = tm.namedWanURL
	}
	activeToken := tm.tunnelToken
	tm.saveStateLocked()

	ctx, cancel := context.WithCancel(context.Background())
	tm.cancel = cancel
	if activeToken != "" {
		tm.provider = "cloudflare-named"
	} else {
		tm.provider = "cloudflared"
	}

	bin, err := tm.findCloudflaredLocked()
	if err != nil {
		if !tm.autoInstall {
			tm.active = false
			tm.installing = false
			tm.lastErr = "cloudflared not installed on PATH; install cloudflared or use EasyTier/Tailscale"
			tm.mu.Unlock()
			return tm.Status()
		}
		tm.active = false
		tm.installing = true
		tm.lastErr = "جاري تنزيل وتشغيل cloudflared تلقائياً..."
		tm.mu.Unlock()
		go tm.downloadAndSupervise(ctx, targetURL, activeToken)
		return tm.Status()
	}
	tm.installing = false
	tm.mu.Unlock()

	go tm.supervise(ctx, bin, targetURL, activeToken)
	return tm.Status()
}

func (tm *TunnelManager) Start(targetURL string) TunnelStatus {
	tm.mu.Lock()
	token := tm.tunnelToken
	named := tm.namedWanURL
	auto := tm.autoStart
	tm.mu.Unlock()
	return tm.StartWithOptions(targetURL, token, named, auto)
}

func (tm *TunnelManager) Stop() TunnelStatus {
	tm.mu.Lock()
	if tm.cancel != nil {
		tm.cancel()
		tm.cancel = nil
	}
	tm.enabled = false
	tm.active = false
	tm.installing = false
	tm.autoStart = false
	tm.wanURL = ""
	tm.lastErr = ""
	tm.saveStateLocked()
	tm.mu.Unlock()
	return tm.Status()
}

func cloudflaredInstallPath() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "tools", "cloudflared.exe")
	}
	if runtime.GOOS == "windows" {
		return `C:\Program Files\SyncDS\tools\cloudflared.exe`
	}
	return filepath.Join(os.TempDir(), "syncds-cloudflared")
}

func (tm *TunnelManager) findCloudflaredLocked() (string, error) {
	if p, err := tm.lookPath("cloudflared"); err == nil {
		return p, nil
	}
	candidates := []string{
		cloudflaredInstallPath(),
		`C:\Program Files\SyncDS\tools\cloudflared.exe`,
		`C:\Program Files (x86)\cloudflared\cloudflared.exe`,
		`C:\Program Files\cloudflared\cloudflared.exe`,
	}
	for _, candidate := range candidates {
		if tm.statFile != nil {
			if _, err := tm.statFile(candidate); err == nil {
				return candidate, nil
			}
		}
		if p, err := tm.lookPath(candidate); err == nil {
			return p, nil
		}
	}
	return "", errors.New("cloudflared not found")
}

func (tm *TunnelManager) downloadAndSupervise(ctx context.Context, targetURL, token string) {
	dlURL := "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe"
	if runtime.GOOS == "linux" {
		dlURL = "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64"
	}
	dest := cloudflaredInstallPath()
	_ = os.MkdirAll(filepath.Dir(dest), 0o755)
	tmp := dest + ".tmp"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		tm.setInstallFailed(err.Error())
		return
	}
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		tm.setInstallFailed("فشل تنزيل cloudflared: " + err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		tm.setInstallFailed(fmt.Sprintf("فشل تنزيل cloudflared (%d)", resp.StatusCode))
		return
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		tm.setInstallFailed(err.Error())
		return
	}
	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, 128<<20))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if copyErr != nil {
			tm.setInstallFailed(copyErr.Error())
		} else {
			tm.setInstallFailed(closeErr.Error())
		}
		return
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		tm.setInstallFailed(err.Error())
		return
	}

	tm.mu.Lock()
	tm.installing = false
	tm.lastErr = ""
	tm.mu.Unlock()
	tm.supervise(ctx, dest, targetURL, token)
}

func (tm *TunnelManager) setInstallFailed(msg string) {
	tm.mu.Lock()
	tm.installing = false
	tm.active = false
	tm.lastErr = msg
	tm.mu.Unlock()
}

func (tm *TunnelManager) supervise(ctx context.Context, bin, targetURL, token string) {
	for {
		if ctx.Err() != nil {
			return
		}
		var args []string
		if token != "" {
			args = []string{"tunnel", "--no-autoupdate", "run", "--token", token}
		} else {
			args = []string{"tunnel", "--no-autoupdate", "--url", targetURL}
			if strings.HasPrefix(strings.ToLower(targetURL), "https://") {
				args = append(args, "--no-tls-verify")
			}
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		stderr, err := cmd.StderrPipe()
		if err != nil {
			tm.setError(err.Error())
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		if err := cmd.Start(); err != nil {
			tm.setError(err.Error())
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		if token != "" {
			tm.mu.Lock()
			tm.active = true
			tm.installing = false
			tm.lastErr = ""
			tm.mu.Unlock()
		}

		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			if token == "" {
				if m := tryCloudflareURLRe.FindString(line); m != "" {
					tm.mu.Lock()
					tm.wanURL = m
					tm.active = true
					tm.installing = false
					tm.lastErr = ""
					tm.saveStateLocked()
					tm.mu.Unlock()
				}
			}
		}
		err = cmd.Wait()
		tm.mu.Lock()
		tm.active = false
		if err != nil && ctx.Err() == nil {
			tm.lastErr = err.Error()
		}
		tm.mu.Unlock()

		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (tm *TunnelManager) setError(msg string) {
	tm.mu.Lock()
	tm.active = false
	tm.installing = false
	tm.lastErr = msg
	tm.mu.Unlock()
}

var (
	sharedTunnelMgrOnce sync.Once
	sharedTunnelMgr     *TunnelManager
)

func getTunnelManager() *TunnelManager {
	sharedTunnelMgrOnce.Do(func() {
		sharedTunnelMgr = NewTunnelManager()
	})
	return sharedTunnelMgr
}

// AutoStartTunnelOnBoot loads persistent tunnel state from homeDir and starts
// the tunnel automatically in background when configured with autoStartTunnel.
func AutoStartTunnelOnBoot(homeDir, guiAddr string, useTLS bool) {
	if homeDir == "" {
		return
	}
	tm := getTunnelManager()
	tm.SetStateFile(filepath.Join(homeDir, "tunnel_state.json"))
	st := tm.Status()
	if !st.AutoStartTunnel && !st.HasToken {
		return
	}
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	target := scheme + "://" + strings.Replace(guiAddr, "0.0.0.0", "127.0.0.1", 1)
	tm.StartWithOptions(target, "", "", true)
}

func (s *service) getSyncDSTunnelStatus(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	sendJSON(w, getTunnelManager().Status())
}

func (s *service) postSyncDSTunnelStart(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var body struct {
		TargetURL   string `json:"targetUrl,omitempty"`
		TunnelToken string `json:"tunnelToken,omitempty"`
		NamedWanURL string `json:"namedWanUrl,omitempty"`
		AutoStart   *bool  `json:"autoStart,omitempty"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)

	cleanToken, err := validateTunnelToken(body.TunnelToken)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	cleanNamed, err := validateTunnelURL(body.NamedWanURL)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}

	target := strings.TrimSpace(body.TargetURL)
	if target != "" {
		lower := strings.ToLower(target)
		if strings.ContainsAny(target, "\r\n\x00 ") || (!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")) {
			writeJSONError(w, http.StatusBadRequest, errors.New("invalid targetUrl"))
			return
		}
	}
	if target == "" {
		guiCfg := s.cfg.GUI()
		scheme := "http"
		if guiCfg.UseTLS() {
			scheme = "https"
		}
		target = scheme + "://" + guiCfg.Address()
		if strings.Contains(target, "0.0.0.0") {
			target = strings.Replace(target, "0.0.0.0", "127.0.0.1", 1)
		}
	}
	autoStart := true
	if body.AutoStart != nil {
		autoStart = *body.AutoStart
	}
	sendJSON(w, getTunnelManager().StartWithOptions(target, cleanToken, cleanNamed, autoStart))
}

func (s *service) postSyncDSTunnelStop(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	sendJSON(w, getTunnelManager().Stop())
}
