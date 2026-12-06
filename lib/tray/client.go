// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package tray

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/osutil"
)

// Client communicates with the local Sync DS REST API and falls back to local
// SCM inspection when the background service is stopped.
type Client struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	ServiceMgr osutil.ServiceManager

	mu             sync.Mutex
	lastRateAt     time.Time
	lastInBytes    int64
	lastOutBytes   int64
	lastUpgradeAt  time.Time
	cachedUpgrade  upgradeInfo
}

type upgradeInfo struct {
	Running string `json:"running"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
}

// NewClient creates a tray API client using TLS-tolerant local loopback transport.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		HTTPClient: &http.Client{
			Timeout: 3 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // local loopback GUI may use self-signed cert
			},
		},
		ServiceMgr: osutil.DefaultServiceManager(osutil.DefaultServiceName),
	}
}

type xmlConfigGUI struct {
	GUI struct {
		TLS     bool   `xml:"tls,attr"`
		Address string `xml:"address"`
		APIKey  string `xml:"apikey"`
	} `xml:"gui"`
}

// ResolveConnectionConfig discovers GUI URL and API key from config.xml across standard/portable/shared homes.
func ResolveConnectionConfig(opts Options) (baseURL, apiKey string) {
	baseURL = "http://127.0.0.1:8384"
	if addr := strings.TrimSpace(opts.GUIAddress); addr != "" {
		baseURL = normalizeGUIURL(addr, false)
	}
	apiKey = strings.TrimSpace(opts.APIKey)

	for _, dir := range candidateHomeDirs(opts.HomeDir) {
		cfgPath := filepath.Join(dir, "config.xml")
		bs, err := os.ReadFile(cfgPath)
		if err != nil {
			continue
		}
		var parsed xmlConfigGUI
		if err := xml.Unmarshal(bs, &parsed); err != nil {
			continue
		}
		if strings.TrimSpace(opts.GUIAddress) == "" && strings.TrimSpace(parsed.GUI.Address) != "" {
			baseURL = normalizeGUIURL(parsed.GUI.Address, parsed.GUI.TLS)
		}
		if apiKey == "" && strings.TrimSpace(parsed.GUI.APIKey) != "" {
			apiKey = strings.TrimSpace(parsed.GUI.APIKey)
		}
		break
	}
	return baseURL, apiKey
}

func candidateHomeDirs(explicit string) []string {
	var dirs []string
	if clean := strings.TrimSpace(explicit); clean != "" {
		dirs = append(dirs, filepath.Clean(clean))
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if shared := osutil.ResolveSharedServiceHome(""); shared != "" {
		dirs = append(dirs, shared)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		dirs = append(dirs, filepath.Join(localAppData, "Syncthing"))
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		dirs = append(dirs, filepath.Join(cfgDir, "Syncthing"))
	}
	return dirs
}

func normalizeGUIURL(addr string, tlsEnabled bool) string {
	trimmed := strings.TrimSpace(addr)
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return strings.TrimRight(trimmed, "/")
	}
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	trimmed = strings.Replace(trimmed, "0.0.0.0:", "127.0.0.1:", 1)
	trimmed = strings.Replace(trimmed, "[::]:", "127.0.0.1:", 1)
	return scheme + "://" + strings.TrimRight(trimmed, "/")
}

// FetchSnapshot queries local endpoints and service status to produce a live Snapshot.
func (c *Client) FetchSnapshot(ctx context.Context) Snapshot {
	snap := Snapshot{}
	if c.ServiceMgr != nil {
		if st, err := c.ServiceMgr.Status(ctx); err == nil {
			snap.ServiceSupported = st.Supported
			snap.ServiceInstalled = st.Installed
			snap.ServiceRunning = st.Running
			snap.DaemonLastError = st.LastError
		}
	}

	var sysStatus struct {
		Lang string `json:"guiLanguage"`
	}
	if err := c.getJSON(ctx, "/rest/system/status", &sysStatus); err != nil {
		snap.State = ComputeIconState(snap)
		return snap
	}
	snap.APIReachable = true
	snap.Lang = sysStatus.Lang

	var ver struct {
		Version string `json:"version"`
	}
	if err := c.getJSON(ctx, "/rest/system/version", &ver); err == nil {
		snap.Version = ver.Version
	}

	var conns struct {
		Total struct {
			InBytesTotal  int64 `json:"inBytesTotal"`
			OutBytesTotal int64 `json:"outBytesTotal"`
		} `json:"total"`
		Connections map[string]struct {
			Connected bool `json:"connected"`
			Paused    bool `json:"paused"`
		} `json:"connections"`
	}
	if err := c.getJSON(ctx, "/rest/system/connections", &conns); err == nil {
		snap.TotalDevices = len(conns.Connections)
		for _, conn := range conns.Connections {
			if conn.Connected {
				snap.ConnectedDevices++
			}
		}
		c.updateRates(&snap, conns.Total.InBytesTotal, conns.Total.OutBytesTotal)
	}

	var folders []struct {
		ID     string `json:"id"`
		Paused bool   `json:"paused"`
	}
	if err := c.getJSON(ctx, "/rest/config/folders", &folders); err == nil {
		snap.TotalFolders = len(folders)
		pausedCount := 0
		for _, f := range folders {
			if f.Paused {
				pausedCount++
				continue
			}
			var fs struct {
				State    string `json:"state"`
				Errors   int    `json:"errors"`
				PullErrs int    `json:"pullErrors"`
				NeedTot  int64  `json:"needTotalItems"`
			}
			if err := c.getJSON(ctx, "/rest/db/status?folder="+f.ID, &fs); err == nil {
				if fs.State == "syncing" || fs.State == "sync-preparing" || fs.NeedTot > 0 {
					snap.SyncingFolders++
				}
				if fs.Errors > 0 || fs.PullErrs > 0 || fs.State == "error" {
					snap.FolderErrors++
				}
			}
		}
		snap.PausedAll = snap.TotalFolders > 0 && pausedCount == snap.TotalFolders
	}

	var comp struct {
		Completion float64 `json:"completion"`
	}
	if err := c.getJSON(ctx, "/rest/db/completion", &comp); err == nil {
		snap.CompletionPct = comp.Completion
	} else if snap.SyncingFolders == 0 {
		snap.CompletionPct = 100
	}

	var conflicts struct {
		Count     int `json:"count"`
		Conflicts []any
	}
	if err := c.getJSON(ctx, "/rest/system/conflicts", &conflicts); err == nil {
		if conflicts.Count > 0 {
			snap.ConflictCount = conflicts.Count
		} else {
			snap.ConflictCount = len(conflicts.Conflicts)
		}
	}

	c.maybePopulateUpgrade(ctx, &snap, false)
	snap.State = ComputeIconState(snap)
	return snap
}

// CheckUpdates forces an immediate upgrade metadata check via the Sync DS API.
func (c *Client) CheckUpdates(ctx context.Context) (Snapshot, error) {
	snap := c.FetchSnapshot(ctx)
	if !snap.APIReachable {
		return snap, fmt.Errorf("Sync DS API is not reachable at %s", c.BaseURL)
	}
	c.maybePopulateUpgrade(ctx, &snap, true)
	snap.State = ComputeIconState(snap)
	return snap, nil
}

// TogglePauseAll pauses or resumes all folders and devices via Sync DS REST API.
func (c *Client) TogglePauseAll(ctx context.Context, pause bool) error {
	endpoint := "/rest/system/resume"
	if pause {
		endpoint = "/rest/system/pause"
	}
	return c.postJSON(ctx, endpoint, nil, nil)
}

// CreateInviteToken requests a one-click STINV1 pairing token from Sync DS.
func (c *Client) CreateInviteToken(ctx context.Context) (string, error) {
	var resp struct {
		InviteToken string `json:"inviteToken"`
	}
	if err := c.getJSON(ctx, "/rest/system/profile", &resp); err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.InviteToken) == "" {
		return "", fmt.Errorf("empty invite token returned")
	}
	return resp.InviteToken, nil
}

// ControlService performs start/stop/restart/repair on the SyncDS Windows service,
// prompting UAC automatically when the current tray session is not elevated.
func (c *Client) ControlService(ctx context.Context, action string) error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	mgr := c.ServiceMgr
	if mgr == nil {
		mgr = osutil.DefaultServiceManager(osutil.DefaultServiceName)
	}

	switch action {
	case "restart":
		if osutil.IsElevated() {
			if err := mgr.Stop(ctx); err != nil {
				return err
			}
			return mgr.Start(ctx)
		}
		if _, err := osutil.RunElevatedServiceWithResult(ctx, exePath, []string{"service", "stop"}); err != nil {
			return err
		}
		_, err := osutil.RunElevatedServiceWithResult(ctx, exePath, []string{"service", "start"})
		return err
	case "installAndStart":
		if osutil.IsElevated() {
			args := osutil.ResolveServiceDirArgs(osutil.ServiceDirOptions{ExePath: exePath})
			if err := mgr.Install(ctx, exePath, args); err != nil {
				return err
			}
			return mgr.Start(ctx)
		}
		_, err := osutil.RunElevatedServiceWithResult(ctx, exePath, []string{"service", "install", "--start"})
		return err
	case "repair":
		if osutil.IsElevated() {
			args := osutil.ResolveServiceDirArgs(osutil.ServiceDirOptions{ExePath: exePath})
			if err := mgr.Repair(ctx, exePath, args); err != nil {
				return err
			}
			return mgr.Start(ctx)
		}
		_, err := osutil.RunElevatedServiceWithResult(ctx, exePath, []string{"service", "repair", "--start"})
		return err
	case "start":
		if osutil.IsElevated() {
			return mgr.Start(ctx)
		}
		_, err := osutil.RunElevatedServiceWithResult(ctx, exePath, []string{"service", "start"})
		return err
	case "stop":
		if osutil.IsElevated() {
			return mgr.Stop(ctx)
		}
		_, err := osutil.RunElevatedServiceWithResult(ctx, exePath, []string{"service", "stop"})
		return err
	default:
		return fmt.Errorf("unsupported service action %q", action)
	}
}

func (c *Client) updateRates(snap *Snapshot, inBytes, outBytes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !c.lastRateAt.IsZero() {
		dt := now.Sub(c.lastRateAt).Seconds()
		if dt > 0.2 {
			if inBytes >= c.lastInBytes {
				snap.InRateBps = int64(float64(inBytes-c.lastInBytes) / dt)
			}
			if outBytes >= c.lastOutBytes {
				snap.OutRateBps = int64(float64(outBytes-c.lastOutBytes) / dt)
			}
		}
	}
	c.lastRateAt = now
	c.lastInBytes = inBytes
	c.lastOutBytes = outBytes
}

func (c *Client) maybePopulateUpgrade(ctx context.Context, snap *Snapshot, force bool) {
	c.mu.Lock()
	shouldFetch := force || c.lastUpgradeAt.IsZero() || time.Since(c.lastUpgradeAt) > 10*time.Minute
	cached := c.cachedUpgrade
	c.mu.Unlock()

	if shouldFetch {
		var upg upgradeInfo
		if err := c.getJSON(ctx, "/rest/system/upgrade", &upg); err == nil {
			c.mu.Lock()
			c.cachedUpgrade = upg
			c.lastUpgradeAt = time.Now()
			cached = upg
			c.mu.Unlock()
		}
	}
	snap.LatestVersion = cached.Latest
	snap.NewerAvailable = cached.Newer
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	if c.APIKey != "" {
		req.Header.Set("X-API-Key", c.APIKey)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode > 299 {
		bs, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bs)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}

func (c *Client) postJSON(ctx context.Context, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		bs, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(bs)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("X-API-Key", c.APIKey)
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode > 299 {
		bs, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bs)))
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
	}
	return nil
}
