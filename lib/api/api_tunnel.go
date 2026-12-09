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

// TunnelStatus describes the live state of the Sync DS persistent remote tunnel.
type TunnelStatus struct {
	Enabled    bool   `json:"enabled"`
	Active     bool   `json:"active"`
	Installing bool   `json:"installing,omitempty"`
	WanURL     string `json:"wanUrl,omitempty"`
	Provider   string `json:"provider,omitempty"`
	LastError  string `json:"lastError,omitempty"`
}

// TunnelManager supervises a persistent cloudflared quick-tunnel subprocess and
// surfaces active EasyTier/Tailscale mesh addresses when present.
type TunnelManager struct {
	mu         sync.Mutex
	enabled    bool
	active     bool
	installing bool
	wanURL     string
	provider   string
	lastErr    string
	cancel     context.CancelFunc

	lookPath    func(file string) (string, error)
	autoInstall bool
}

func NewTunnelManager() *TunnelManager {
	return &TunnelManager{
		lookPath:    exec.LookPath,
		autoInstall: true,
	}
}

func detectActiveMeshURL(scheme, port string) string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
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
			return fmt.Sprintf("%s://%s:%s", scheme, s, port)
		}
	}
	return ""
}

func (tm *TunnelManager) Status() TunnelStatus {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	st := TunnelStatus{
		Enabled:    tm.enabled,
		Active:     tm.active,
		Installing: tm.installing,
		WanURL:     tm.wanURL,
		Provider:   tm.provider,
		LastError:  tm.lastErr,
	}
	if st.WanURL == "" {
		if mesh := detectActiveMeshURL("http", "8384"); mesh != "" {
			st.WanURL = mesh
			st.Active = true
			if st.Provider == "" {
				st.Provider = "mesh"
			}
		}
	}
	return st
}

func (tm *TunnelManager) ActiveWanURL() string {
	tm.mu.Lock()
	url := tm.wanURL
	tm.mu.Unlock()
	if url != "" {
		return url
	}
	return detectActiveMeshURL("http", "8384")
}

func (tm *TunnelManager) Start(targetURL string) TunnelStatus {
	tm.mu.Lock()
	if tm.cancel != nil {
		tm.cancel()
		tm.cancel = nil
	}
	tm.enabled = true
	tm.lastErr = ""
	ctx, cancel := context.WithCancel(context.Background())
	tm.cancel = cancel
	tm.provider = "cloudflared"

	bin, err := tm.findCloudflaredLocked()
	if err != nil {
		if !tm.autoInstall {
			tm.active = false
			tm.installing = false
			tm.lastErr = "cloudflared not installed on PATH; install cloudflared or use EasyTier/Tailscale"
			st := TunnelStatus{
				Enabled:   tm.enabled,
				Active:    false,
				WanURL:    tm.wanURL,
				Provider:  tm.provider,
				LastError: tm.lastErr,
			}
			tm.mu.Unlock()
			return st
		}
		tm.active = false
		tm.installing = true
		tm.lastErr = "جاري تنزيل وتشغيل cloudflared تلقائياً..."
		tm.mu.Unlock()
		go tm.downloadAndSupervise(ctx, targetURL)
		return tm.Status()
	}
	tm.installing = false
	tm.mu.Unlock()

	go tm.supervise(ctx, bin, targetURL)
	return tm.Status()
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
	tm.wanURL = ""
	tm.lastErr = ""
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
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		if p, err := tm.lookPath(candidate); err == nil {
			return p, nil
		}
	}
	return "", errors.New("cloudflared not found")
}

func (tm *TunnelManager) downloadAndSupervise(ctx context.Context, targetURL string) {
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
	tm.supervise(ctx, dest, targetURL)
}

func (tm *TunnelManager) setInstallFailed(msg string) {
	tm.mu.Lock()
	tm.installing = false
	tm.active = false
	tm.lastErr = msg
	tm.mu.Unlock()
}

func (tm *TunnelManager) supervise(ctx context.Context, bin, targetURL string) {
	for {
		if ctx.Err() != nil {
			return
		}
		args := []string{"tunnel", "--no-autoupdate", "--url", targetURL}
		if strings.HasPrefix(strings.ToLower(targetURL), "https://") {
			args = append(args, "--no-tls-verify")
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

		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			if m := tryCloudflareURLRe.FindString(line); m != "" {
				tm.mu.Lock()
				tm.wanURL = m
				tm.active = true
				tm.installing = false
				tm.lastErr = ""
				tm.mu.Unlock()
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
		TargetURL string `json:"targetUrl,omitempty"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body)

	target := strings.TrimSpace(body.TargetURL)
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
	sendJSON(w, getTunnelManager().Start(target))
}

func (s *service) postSyncDSTunnelStop(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	sendJSON(w, getTunnelManager().Stop())
}
