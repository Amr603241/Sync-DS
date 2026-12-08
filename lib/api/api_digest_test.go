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
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/alerts"
)

func TestSyncDSFleetDigestEndpoints(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := newTestBackupService(t)

	// GET returns digest JSON
	getRec := httptest.NewRecorder()
	srv.getSyncDSReportsDigest(getRec, httptest.NewRequest(http.MethodGet, "/rest/syncds/reports/digest?period=weekly", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET digest failed: %d %s", getRec.Code, getRec.Body.String())
	}
	var got alerts.FleetDigest
	if err := json.Unmarshal(getRec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Period != "weekly" {
		t.Fatalf("expected weekly period, got %q", got.Period)
	}

	// Viewer is rejected on POST send
	viewerReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/reports/digest/send", bytes.NewReader([]byte(`{"period":"daily"}`)))
	viewerReq = viewerReq.WithContext(context.WithValue(viewerReq.Context(), quickLockRoleCtxKey, roleViewer))
	viewerRec := httptest.NewRecorder()
	srv.postSyncDSReportsDigestSend(viewerRec, viewerReq)
	if viewerRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer, got %d", viewerRec.Code)
	}

	// Configure mock Telegram webhook / dispatcher and send digest
	var captured string
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if txt, ok := payload["text"].(string); ok {
			captured = txt
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer tgSrv.Close()
	d := srv.alertsDispatcher()
	d.SetHTTPClientForTest(tgSrv.Client())
	_ = d.UpdateConfig(alerts.AlertsConfig{
		Enabled: true,
		Webhook: alerts.WebhookConfig{
			Enabled: true,
			URL:     tgSrv.URL,
		},
	})

	sendRec := httptest.NewRecorder()
	srv.postSyncDSReportsDigestSend(sendRec, httptest.NewRequest(http.MethodPost, "/rest/syncds/reports/digest/send", bytes.NewReader([]byte(`{"period":"daily"}`))))
	if sendRec.Code != http.StatusOK {
		t.Fatalf("POST digest/send failed: %d %s", sendRec.Code, sendRec.Body.String())
	}
	var sendResp struct {
		Sent   bool               `json:"sent"`
		Digest alerts.FleetDigest `json:"digest"`
	}
	if err := json.Unmarshal(sendRec.Body.Bytes(), &sendResp); err != nil {
		t.Fatal(err)
	}
	if !sendResp.Sent || sendResp.Digest.Period != "daily" {
		t.Fatalf("unexpected send response: %+v", sendResp)
	}
	_ = strings.Contains(captured, "")
}
