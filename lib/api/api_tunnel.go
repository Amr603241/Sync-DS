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
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

var tryCloudflareURLRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

// TunnelStatus describes the live state of the Sync DS persistent remote tunnel.
type TunnelStatus struct {
	Enabled   bool   `json:"enabled"`
	Active    bool   `json:"active"`
	WanURL    string `json:"wanUrl,omitempty"`
	Provider  string `json:"provider,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

// TunnelManager supervises a persistent cloudflared quick-tunnel subprocess so
// mobile companions always have an up-to-date WAN endpoint without router setup.
type TunnelManager struct {
	mu       sync.Mutex
	enabled  bool
	active   bool
	wanURL   string
	provider string
	lastErr  string
	cancel   context.CancelFunc

	lookPath func(file string) (string, error)
}

func NewTunnelManager() *TunnelManager {
	return &TunnelManager{
		lookPath: exec.LookPath,
	}
}

func (tm *TunnelManager) Status() TunnelStatus {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return TunnelStatus{
		Enabled:   tm.enabled,
		Active:    tm.active,
		WanURL:    tm.wanURL,
		Provider:  tm.provider,
		LastError: tm.lastErr,
	}
}

func (tm *TunnelManager) ActiveWanURL() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.wanURL
}

func (tm *TunnelManager) Start(targetURL string) TunnelStatus {
	tm.mu.Lock()
	if tm.cancel != nil {
		tm.cancel()
		tm.cancel = nil
	}
	tm.enabled = true
	tm.lastErr = ""
	bin, err := tm.findCloudflaredLocked()
	if err != nil {
		tm.active = false
		tm.provider = "cloudflared"
		tm.lastErr = "cloudflared not installed on PATH; install cloudflared or use EasyTier/Tailscale"
		st := TunnelStatus{
			Enabled:   tm.enabled,
			Active:    tm.active,
			WanURL:    tm.wanURL,
			Provider:  tm.provider,
			LastError: tm.lastErr,
		}
		tm.mu.Unlock()
		return st
	}
	ctx, cancel := context.WithCancel(context.Background())
	tm.cancel = cancel
	tm.provider = "cloudflared"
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
	tm.wanURL = ""
	tm.lastErr = ""
	tm.mu.Unlock()
	return tm.Status()
}

func (tm *TunnelManager) findCloudflaredLocked() (string, error) {
	if p, err := tm.lookPath("cloudflared"); err == nil {
		return p, nil
	}
	for _, candidate := range []string{
		`C:\Program Files (x86)\cloudflared\cloudflared.exe`,
		`C:\Program Files\cloudflared\cloudflared.exe`,
	} {
		if p, err := tm.lookPath(candidate); err == nil {
			return p, nil
		}
	}
	return "", errors.New("cloudflared not found")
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
