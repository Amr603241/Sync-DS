// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestTunnelManagerStatusAndMissingBinary(t *testing.T) {
	tm := NewTunnelManager()
	tm.autoInstall = false
	tm.lookPath = func(string) (string, error) {
		return "", errors.New("not found")
	}
	tm.statFile = func(string) (os.FileInfo, error) {
		return nil, os.ErrNotExist
	}

	st := tm.Start("http://127.0.0.1:8384")
	if !st.Enabled || st.Active || st.LastError == "" {
		t.Fatalf("unexpected tunnel status when binary missing: %+v", st)
	}

	stopped := tm.Stop()
	if stopped.Enabled || stopped.Active || stopped.WanURL != "" {
		t.Fatalf("expected clean stopped tunnel state, got %+v", stopped)
	}
}

func TestTunnelStatusHTTPHandler(t *testing.T) {
	s, _ := newTestShareService(t)
	req := httptest.NewRequest(http.MethodGet, "/rest/syncds/tunnel/status", nil)
	rec := httptest.NewRecorder()
	s.getSyncDSTunnelStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /rest/syncds/tunnel/status status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out TunnelStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
}

func TestPostSyncDSCommandPauseAndResumeAll(t *testing.T) {
	s, _ := newTestShareService(t)
	body, _ := json.Marshal(syncdsCommandRequest{Command: "pause_all"})
	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/command", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.postSyncDSCommand(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pause_all status=%d body=%s", rec.Code, rec.Body.String())
	}
	if f, ok := s.cfg.Folder("default"); !ok || !f.Paused {
		t.Fatalf("expected default folder paused after pause_all, got paused=%v ok=%v", f.Paused, ok)
	}

	body2, _ := json.Marshal(syncdsCommandRequest{Command: "resume_all"})
	req2 := httptest.NewRequest(http.MethodPost, "/rest/syncds/command", bytes.NewReader(body2))
	rec2 := httptest.NewRecorder()
	s.postSyncDSCommand(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("resume_all status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	if f, ok := s.cfg.Folder("default"); !ok || f.Paused {
		t.Fatalf("expected default folder resumed after resume_all, got paused=%v ok=%v", f.Paused, ok)
	}
}

func TestPersistentTunnelStateAndNamedToken(t *testing.T) {
	dir := t.TempDir()
	stateFile := dir + "/tunnel_state.json"

	tm := NewTunnelManager()
	tm.autoInstall = false
	tm.lookPath = func(string) (string, error) { return "", errors.New("no bin") }
	tm.SetStateFile(stateFile)

	st := tm.StartWithOptions("http://127.0.0.1:8384", "cf-token-xyz", "https://sync.example.com/", true)
	if !st.AutoStartTunnel || !st.HasToken || st.WanURL != "https://sync.example.com" {
		t.Fatalf("unexpected named tunnel status: %+v", st)
	}

	// Reload into a fresh manager (simulating reboot)
	tm2 := NewTunnelManager()
	tm2.SetStateFile(stateFile)
	st2 := tm2.Status()
	if !st2.AutoStartTunnel || !st2.HasToken || st2.WanURL != "https://sync.example.com" {
		t.Fatalf("expected persisted tunnel state after reload, got %+v", st2)
	}
}

func TestTunnelStartRejectsInjectionPayloads(t *testing.T) {
	s, _ := newTestShareService(t)
	badTokenBody := []byte(`{"tunnelToken":"--bad arg\ninject"}`)
	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/tunnel/start", bytes.NewReader(badTokenBody))
	rec := httptest.NewRecorder()
	s.postSyncDSTunnelStart(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for injected token, got %d", rec.Code)
	}

	badUrlBody := []byte(`{"namedWanUrl":"javascript:alert(1)"}`)
	req2 := httptest.NewRequest(http.MethodPost, "/rest/syncds/tunnel/start", bytes.NewReader(badUrlBody))
	rec2 := httptest.NewRecorder()
	s.postSyncDSTunnelStart(rec2, req2)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for javascript URL, got %d", rec2.Code)
	}
}
