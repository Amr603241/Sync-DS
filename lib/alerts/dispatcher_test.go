// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package alerts

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDispatcherTelegramWebhookHMACEmailAndCooldown(t *testing.T) {
	t.Parallel()

	var tgCalls atomic.Int32
	var whCalls atomic.Int32
	var gotSig string
	var gotBody []byte

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tgCalls.Add(1)
		if !strings.Contains(r.URL.Path, "/botsecret-tg-token/sendMessage") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tgSrv.Close()

	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		whCalls.Add(1)
		gotSig = r.Header.Get("X-SyncDS-Signature-256")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer whSrv.Close()

	var emailCalls atomic.Int32
	var lastEmailTo string

	dir := t.TempDir()
	disp, err := NewDispatcher(dir)
	if err != nil {
		t.Fatalf("NewDispatcher failed: %v", err)
	}
	disp.telegramAPIBase = tgSrv.URL
	disp.sendMailFn = func(addr, _, _, from string, to []string, msg []byte) error {
		emailCalls.Add(1)
		lastEmailTo = strings.Join(to, ",")
		if !strings.Contains(string(msg), "Conflict Alert") || addr != "smtp.example.com:587" || from != "sync@example.com" {
			t.Fatalf("unexpected email args addr=%s from=%s msg=%s", addr, from, string(msg))
		}
		return nil
	}

	err = disp.UpdateConfig(AlertsConfig{
		Enabled:         true,
		CooldownMinutes: 15,
		Telegram: TelegramConfig{
			Enabled:  true,
			BotToken: "secret-tg-token",
			ChatID:   "-100999",
		},
		Webhook: WebhookConfig{
			Enabled:    true,
			URL:        whSrv.URL + "/hook",
			HMACSecret: "my-hmac-key",
		},
		Email: EmailConfig{
			Enabled:  true,
			SMTPHost: "smtp.example.com",
			SMTPPort: 587,
			Username: "sync@example.com",
			Password: "smtp-password-123",
			From:     "sync@example.com",
			To:       "ops@example.com",
		},
	})
	if err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}

	// Verify secrets are masked in RedactedConfig and preserved on "***" update
	red := disp.RedactedConfig()
	if red.Telegram.BotToken != SecretMask || red.Webhook.HMACSecret != SecretMask || red.Email.Password != SecretMask {
		t.Fatalf("expected masked secrets in RedactedConfig, got %+v", red)
	}
	red.CooldownMinutes = 20
	if err := disp.UpdateConfig(red); err != nil {
		t.Fatalf("UpdateConfig with masked secrets failed: %v", err)
	}
	if disp.rawConfig().Telegram.BotToken != "secret-tg-token" || disp.rawConfig().Email.Password != "smtp-password-123" {
		t.Fatalf("masked update overwrote secrets")
	}

	evt := AlertEvent{
		Type:      "conflict",
		Severity:  "warning",
		Title:     "Conflict Alert",
		Message:   "Conflict file detected in Docs",
		FolderID:  "docs",
		Timestamp: time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC),
	}
	rep := disp.Notify(context.Background(), evt, false)
	if rep.SkippedCooldown || !rep.AnySent() || len(rep.Errors) != 0 {
		t.Fatalf("unexpected Notify report: %+v", rep)
	}
	if tgCalls.Load() != 1 || whCalls.Load() != 1 || emailCalls.Load() != 1 || lastEmailTo != "ops@example.com" {
		t.Fatalf("unexpected delivery counts tg=%d wh=%d email=%d", tgCalls.Load(), whCalls.Load(), emailCalls.Load())
	}

	// Verify Webhook HMAC-SHA256 signature
	mac := hmac.New(sha256.New, []byte("my-hmac-key"))
	mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("HMAC mismatch: got %q, want %q", gotSig, wantSig)
	}
	var decoded AlertEvent
	if err := json.Unmarshal(gotBody, &decoded); err != nil || decoded.Type != "conflict" {
		t.Fatalf("unexpected webhook JSON body: %s err=%v", string(gotBody), err)
	}

	// Second immediate notification with same key must be suppressed by cooldown
	rep2 := disp.Notify(context.Background(), evt, false)
	if !rep2.SkippedCooldown || tgCalls.Load() != 1 {
		t.Fatalf("expected second alert suppressed by cooldown: %+v tg=%d", rep2, tgCalls.Load())
	}

	// Force=true bypasses cooldown (Test Alert button)
	rep3 := disp.Notify(context.Background(), evt, true)
	if rep3.SkippedCooldown || tgCalls.Load() != 2 {
		t.Fatalf("expected forced test alert to bypass cooldown: %+v tg=%d", rep3, tgCalls.Load())
	}
}
