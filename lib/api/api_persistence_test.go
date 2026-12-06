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
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/protocol"
)

type fakeAutoStartMgr struct {
	mu      sync.Mutex
	enabled bool
	cmd     string
}

func (f *fakeAutoStartMgr) Status(_ context.Context) (osutil.AutoStartStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return osutil.AutoStartStatus{
		Supported: true,
		Enabled:   f.enabled,
		Command:   f.cmd,
		Scope:     "hkcu_run",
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
	req := httptest.NewRequest(http.MethodGet, "/rest/system/autostart", nil)
	srv.getSystemAutoStart(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET autostart status = %d, want 200", rec.Code)
	}
	var st osutil.AutoStartStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Supported || st.Enabled {
		t.Fatalf("unexpected initial autostart status: %+v", st)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/autostart", bytes.NewBufferString(`{"enabled":true}`))
	srv.postSystemAutoStart(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST autostart status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Command == "" {
		t.Fatalf("expected enabled autostart with command, got %+v", st)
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
}
