// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/syncthing/syncthing/lib/alerts"
)

func TestSyncDSAlertsRESTHandlers(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := newTestBackupService(t)

	// Configure Webhook + Telegram and confirm GET masks secret values
	wh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer wh.Close()
	srv.alertsDispatcher().SetHTTPClientForTest(wh.Client())

	payload, _ := json.Marshal(alerts.AlertsConfig{
		Enabled:         true,
		CooldownMinutes: 10,
		Webhook: alerts.WebhookConfig{
			Enabled:    true,
			URL:        wh.URL,
			HMACSecret: "top-secret-hmac",
		},
	})
	rec := httptest.NewRecorder()
	srv.postSyncDSAlerts(rec, httptest.NewRequest(http.MethodPost, "/rest/syncds/alerts", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("postSyncDSAlerts failed: %d %s", rec.Code, rec.Body.String())
	}

	var got alerts.AlertsConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Webhook.HMACSecret != alerts.SecretMask {
		t.Fatalf("expected masked HMAC secret, got %q", got.Webhook.HMACSecret)
	}

	// Send test alert across enabled channels
	rec = httptest.NewRecorder()
	srv.postSyncDSAlertsTest(rec, httptest.NewRequest(http.MethodPost, "/rest/syncds/alerts/test", bytes.NewBufferString(`{}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("postSyncDSAlertsTest failed: %d %s", rec.Code, rec.Body.String())
	}
	var rep alerts.DispatchReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.AnySent() || len(rep.SentChannels) != 1 || rep.SentChannels[0] != "webhook" {
		t.Fatalf("unexpected test alert report: %+v", rep)
	}
}
