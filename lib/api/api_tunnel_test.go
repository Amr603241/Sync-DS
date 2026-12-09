// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTunnelManagerStatusAndMissingBinary(t *testing.T) {
	tm := NewTunnelManager()
	tm.lookPath = func(string) (string, error) {
		return "", errors.New("not found")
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
