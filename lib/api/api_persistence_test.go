// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/svcutil"
)

type fakeAutoStartMgr struct {
	mu           sync.Mutex
	enabled      bool
	cmd          string
	trayEnabled  bool
	trayCmd      string
	machineTray  bool
	trayScope    string
}

func (f *fakeAutoStartMgr) Status(_ context.Context) (osutil.AutoStartStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	scope := f.trayScope
	if scope == "" && f.trayEnabled {
		scope = "hkcu_run"
	}
	return osutil.AutoStartStatus{
		Supported:   true,
		Enabled:     f.enabled,
		Command:     f.cmd,
		TrayEnabled: f.trayEnabled || f.machineTray,
		TrayCommand: f.trayCmd,
		Scope:       "hkcu_run",
		TrayScope:   scope,
	}, nil
}

func (f *fakeAutoStartMgr) SetEnabled(_ context.Context, enabled bool, args []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enabled = enabled
	if enabled {
		f.cmd = osutil.BuildLaunchCommand(`C:\Syncthing\syncthing.exe`, args)
	} else {
		f.cmd = ""
	}
	return nil
}

func (f *fakeAutoStartMgr) SetTrayEnabled(_ context.Context, enabled bool, args []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trayEnabled = enabled
	if enabled {
		f.trayCmd = osutil.BuildTrayCommand(`C:\Syncthing\syncthing.exe`, args)
		f.trayScope = "hkcu_run"
	} else if !f.machineTray {
		f.trayCmd = ""
		f.trayScope = ""
	}
	return nil
}

func (f *fakeAutoStartMgr) SetMachineTrayEnabled(_ context.Context, enabled bool, args []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.machineTray = enabled
	if enabled {
		f.trayCmd = osutil.BuildTrayCommand(`C:\Syncthing\syncthing.exe`, args)
		if !f.trayEnabled {
			f.trayScope = "hklm_run"
		}
	} else if !f.trayEnabled {
		f.trayCmd = ""
		f.trayScope = ""
	}
	return nil
}

type fakeServiceMgr struct {
	mu        sync.Mutex
	installed bool
	running   bool
	elevated  bool
}

func (f *fakeServiceMgr) Status(_ context.Context) (osutil.ServiceStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return osutil.ServiceStatus{
		Supported:   true,
		Installed:   f.installed,
		Running:     f.running,
		IsElevated:  f.elevated,
		ServiceName: osutil.DefaultServiceName,
		DisplayName: osutil.DefaultServiceDisplayName,
	}, nil
}

func (f *fakeServiceMgr) Install(_ context.Context, _ string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.elevated {
		return osutil.ErrElevationRequired
	}
	f.installed = true
	return nil
}

func (f *fakeServiceMgr) Repair(_ context.Context, _ string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.elevated {
		return osutil.ErrElevationRequired
	}
	f.installed = true
	return nil
}

func (f *fakeServiceMgr) Uninstall(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.elevated {
		return osutil.ErrElevationRequired
	}
	f.running = false
	f.installed = false
	return nil
}

func (f *fakeServiceMgr) Start(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.elevated {
		return osutil.ErrElevationRequired
	}
	f.running = true
	return nil
}

func (f *fakeServiceMgr) Stop(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.elevated {
		return osutil.ErrElevationRequired
	}
	f.running = false
	return nil
}

func newTestPersistenceService(t *testing.T, elevated bool) (*service, config.Wrapper) {
	t.Helper()
	cfg := config.New(protocol.LocalDeviceID)
	cfgPath := filepath.Join(t.TempDir(), "config.xml")
	w := config.Wrap(cfgPath, cfg, protocol.LocalDeviceID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	srv := &service{
		id:           protocol.LocalDeviceID,
		cfg:          w,
		autoStartMgr: &fakeAutoStartMgr{},
		serviceMgr:   &fakeServiceMgr{elevated: elevated},
	}
	return srv, w
}

func TestAutoStartEndpoints(t *testing.T) {
	t.Parallel()
	srv, _ := newTestPersistenceService(t, false)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/rest/system/daemon", nil)
	srv.getSystemDaemon(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET daemon status = %d, want 200", rec.Code)
	}
	var daemonSt DaemonStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &daemonSt); err != nil {
		t.Fatal(err)
	}
	st := daemonSt.AutoStart
	var postAutoStartSt osutil.AutoStartStatus
	if !st.Supported || st.Enabled {
		t.Fatalf("unexpected initial autostart status: %+v", st)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/autostart", bytes.NewBufferString(`{"enabled":true,"trayEnabled":true}`))
	srv.postSystemAutoStart(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST autostart status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &postAutoStartSt); err != nil {
		t.Fatal(err)
	}
	if !postAutoStartSt.Enabled || postAutoStartSt.Command == "" || !postAutoStartSt.TrayEnabled || !strings.Contains(postAutoStartSt.TrayCommand, " tray") {
		t.Fatalf("expected enabled autostart and tray with commands, got %+v", postAutoStartSt)
	}
}

func TestDaemonEndpointsAndShutdownGuard(t *testing.T) {
	t.Parallel()
	srv, _ := newTestPersistenceService(t, true)

	// Enable always-on mode via POST /rest/system/daemon
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"alwaysOnEnabled":true}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST daemon status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var resp daemonActionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.AlwaysOnEnabled || resp.Mode != "watchdog" {
		t.Fatalf("expected alwaysOnEnabled=true mode=watchdog, got %+v", resp)
	}

	// Shutdown without ?force=true must be blocked with 409 Conflict
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/shutdown", nil)
	srv.postSystemShutdown(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("POST shutdown without force = %d, want 409", rec.Code)
	}

	// Install & Start Windows Service via elevated manager
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"action":"installAndStart"}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST daemon installAndStart = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Service.Installed || !resp.Service.Running || resp.Mode != "service" {
		t.Fatalf("expected running service mode, got %+v", resp)
	}
}

func TestDaemonElevationRequired(t *testing.T) {
	t.Parallel()
	srv, _ := newTestPersistenceService(t, false)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"action":"install"}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when non-elevated, got %d", rec.Code)
	}

	// Test UAC cancellation outcome
	srv.runElevated = func(_ context.Context, _ string, _ []string) (osutil.ElevationResult, error) {
		return osutil.ElevationResult{ExitCode: 1223}, osutil.ErrElevationCancelled
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"action":"repair","elevate":true,"serviceHomeMode":"shared"}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"elevationCancelled":true`) {
		t.Fatalf("expected 403 with elevationCancelled=true, got %d: %s", rec.Code, rec.Body.String())
	}

	// Test elevated failure captures real error
	srv.runElevated = func(_ context.Context, _ string, _ []string) (osutil.ElevationResult, error) {
		return osutil.ElevationResult{ExitCode: 5, Output: "icacls access denied"}, fmt.Errorf("%w: icacls access denied", osutil.ErrElevationFailed)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"action":"repair","elevate":true}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "icacls access denied") {
		t.Fatalf("expected 500 with real output, got %d: %s", rec.Code, rec.Body.String())
	}

	// Test elevated repair succeeds and returns refreshed status
	var capturedArgs []string
	svcFake := srv.serviceMgr.(*fakeServiceMgr)
	srv.runElevated = func(_ context.Context, _ string, args []string) (osutil.ElevationResult, error) {
		capturedArgs = append([]string(nil), args...)
		svcFake.mu.Lock()
		svcFake.installed = true
		svcFake.running = true
		svcFake.mu.Unlock()
		return osutil.ElevationResult{ExitCode: 0}, nil
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"action":"repair","elevate":true,"serviceHomeMode":"portable"}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK after successful elevated repair, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(strings.Join(capturedArgs, " "), "--service-home=portable") {
		t.Fatalf("expected --service-home=portable in elevated args, got %v", capturedArgs)
	}

	// Test interactive -> Windows service lock handoff when exitChan is wired
	srv.exitChan = make(chan *svcutil.FatalErr, 1)
	var handoffArgs []string
	srv.runElevated = func(_ context.Context, _ string, args []string) (osutil.ElevationResult, error) {
		handoffArgs = append([]string(nil), args...)
		return osutil.ElevationResult{ExitCode: 0}, nil
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewBufferString(`{"action":"repair","elevate":true}`))
	srv.postSystemDaemon(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK during handoff, got %d: %s", rec.Code, rec.Body.String())
	}
	var handoffResp daemonActionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &handoffResp); err != nil {
		t.Fatal(err)
	}
	if !handoffResp.HandoffRestarting || !strings.Contains(strings.Join(handoffArgs, " "), "--handoff-pid=") {
		t.Fatalf("expected handoffRestarting=true with --handoff-pid, resp=%+v args=%v", handoffResp, handoffArgs)
	}
	fatalErr := <-srv.exitChan
	if fatalErr.Status != svcutil.ExitSuccess {
		t.Fatalf("expected ExitSuccess handoff shutdown, got %v", fatalErr.Status)
	}

	if !srv.shouldUseSelfServiceAsync("repair", osutil.ServiceStatus{Supported: true, IsWindowsService: true}) {
		t.Fatal("expected self-service repair to use async detached execution")
	}
	if srv.shouldUseSelfServiceAsync("start", osutil.ServiceStatus{Supported: true, IsWindowsService: true}) {
		t.Fatal("did not expect start action to defer async")
	}
}

func TestDaemonRejectsArbitraryServiceHomeMode(t *testing.T) {
	t.Parallel()
	srv, _ := newTestPersistenceService(t, true)

	for _, bad := range []string{`C:\Users\Evil\Home`, `..\escape`, `shared" --home=C:\Evil`} {
		body, _ := json.Marshal(daemonUpdateRequest{Action: "repair", ServiceHomeMode: bad})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/rest/system/daemon", bytes.NewReader(body))
		srv.postSystemDaemon(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for arbitrary serviceHomeMode %q, got %d (%s)", bad, rec.Code, rec.Body.String())
		}
	}
}
