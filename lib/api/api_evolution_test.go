// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

func TestSealSTINV2RoundTripAndTamper(t *testing.T) {
	curve := ecdh.X25519()
	clientPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	clientPubB64 := base64.RawURLEncoding.EncodeToString(clientPriv.PublicKey().Bytes())
	plaintext := []byte(`{"apiKey":"super-secret-key","lanUrl":"http://192.168.1.10:8384"}`)

	stinv2, err := sealSTINV2(clientPubB64, plaintext)
	if err != nil {
		t.Fatalf("sealSTINV2: %v", err)
	}
	if !strings.HasPrefix(stinv2, "STINV2:") {
		t.Fatalf("expected STINV2 prefix, got %q", stinv2)
	}

	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(stinv2, "STINV2:"))
	if err != nil {
		t.Fatalf("DecodeString: %v", err)
	}
	if len(raw) < 32+chacha20poly1305.NonceSizeX+chacha20poly1305.Overhead {
		t.Fatalf("envelope too short: %d", len(raw))
	}
	srvPub, err := curve.NewPublicKey(raw[:32])
	if err != nil {
		t.Fatalf("NewPublicKey: %v", err)
	}
	shared, err := clientPriv.ECDH(srvPub)
	if err != nil {
		t.Fatalf("ECDH: %v", err)
	}
	kdf := hkdf.New(sha256.New, shared, []byte("syncds-stinv2-salt"), []byte("syncds-stinv2-key"))
	symKey := make([]byte, chacha20poly1305.KeySize)
	if _, err := io.ReadFull(kdf, symKey); err != nil {
		t.Fatalf("HKDF: %v", err)
	}
	decrypted, err := openSyncDSPayload(symKey, raw[32:])
	if err != nil {
		t.Fatalf("openSyncDSPayload: %v", err)
	}
	if !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("mismatch: got %s want %s", decrypted, plaintext)
	}

	// Tampering with ciphertext must fail authentication.
	raw[len(raw)-1] ^= 0xFF
	if _, err := openSyncDSPayload(symKey, raw[32:]); err == nil {
		t.Fatal("expected tamper error, got nil")
	}
}

func TestVaultTokenRevokeAll(t *testing.T) {
	mgr := newVaultTokenManager()
	tok, _ := mgr.Issue("folder-1", time.Minute)
	if !mgr.Verify(tok, "folder-1") {
		t.Fatal("expected freshly issued token to verify")
	}
	mgr.RevokeAll()
	if mgr.Verify(tok, "folder-1") {
		t.Fatal("expected revoked token to fail verification")
	}
}

func TestQuietWindowWrapAround(t *testing.T) {
	cfg := syncScheduleConfig{
		Enabled:    true,
		QuietStart: "23:00",
		QuietEnd:   "07:00",
	}
	if !isWithinQuietWindow(cfg, time.Date(2026, 12, 9, 23, 30, 0, 0, time.UTC)) {
		t.Fatal("expected 23:30 to be inside 23:00-07:00")
	}
	if !isWithinQuietWindow(cfg, time.Date(2026, 12, 9, 3, 15, 0, 0, time.UTC)) {
		t.Fatal("expected 03:15 to be inside 23:00-07:00")
	}
	if isWithinQuietWindow(cfg, time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)) {
		t.Fatal("expected 14:00 to be outside 23:00-07:00")
	}
}

func TestClipboardTTLExpiry(t *testing.T) {
	svc := &service{}
	body := bytes.NewBufferString(`{"ciphertext":"abc123","nonce":"n1","senderDevice":"Pixel"}`)
	req := httptest.NewRequest(http.MethodPost, "/rest/syncds/clipboard", body)
	rec := httptest.NewRecorder()
	svc.postSyncDSClipboard(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("postSyncDSClipboard status = %d", rec.Code)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/rest/syncds/clipboard", nil)
	getRec := httptest.NewRecorder()
	svc.getSyncDSClipboard(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("getSyncDSClipboard status = %d", getRec.Code)
	}
	var res map[string]any
	if err := json.Unmarshal(getRec.Body.Bytes(), &res); err != nil {
		t.Fatalf("json: %v", err)
	}
	if res["available"] != true || res["ciphertext"] != "abc123" {
		t.Fatalf("unexpected clipboard response: %v", res)
	}

	// Expire entry and ensure it clears automatically.
	globalClipboard.mu.Lock()
	globalClipboard.entry.ExpiresAt = time.Now().UTC().Add(-time.Second)
	globalClipboard.mu.Unlock()

	getRec2 := httptest.NewRecorder()
	svc.getSyncDSClipboard(getRec2, httptest.NewRequest(http.MethodGet, "/rest/syncds/clipboard", nil))
	var res2 map[string]any
	_ = json.Unmarshal(getRec2.Body.Bytes(), &res2)
	if res2["available"] != false {
		t.Fatalf("expected expired clipboard entry to return available=false, got %v", res2)
	}
}
