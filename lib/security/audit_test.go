// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditLogHashChainAndTamperDetection(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	log, err := NewAuditLog(dir)
	if err != nil {
		t.Fatalf("NewAuditLog failed: %v", err)
	}

	e1, err := log.Record(AuditEntry{
		Actor:   "admin",
		Role:    "admin",
		Action:  "config_save",
		Target:  "/rest/config",
		Method:  "POST",
		Outcome: "ok",
		Detail:  "token=supersecret123&passphrase=myPass! updated",
	})
	if err != nil {
		t.Fatalf("Record e1 failed: %v", err)
	}
	if strings.Contains(e1.Detail, "supersecret123") || strings.Contains(e1.Detail, "myPass!") {
		t.Fatalf("expected secrets to be masked in audit detail, got %q", e1.Detail)
	}
	if !strings.Contains(e1.Detail, "***") {
		t.Fatalf("expected *** mask in detail %q", e1.Detail)
	}

	e2, err := log.Record(AuditEntry{
		Actor:   "viewer",
		Role:    "viewer",
		Action:  "rbac_denied",
		Target:  "/rest/system/restart",
		Method:  "POST",
		Outcome: "denied",
		Detail:  "read-only viewer role attempted mutation",
	})
	if err != nil {
		t.Fatalf("Record e2 failed: %v", err)
	}
	if e2.PrevHash != e1.EntryHash {
		t.Fatalf("chain mismatch: e2.PrevHash=%q != e1.EntryHash=%q", e2.PrevHash, e1.EntryHash)
	}

	// Reopen from disk to ensure tail hash persistence works across restarts
	reopened, err := NewAuditLog(dir)
	if err != nil {
		t.Fatalf("reopen NewAuditLog failed: %v", err)
	}
	e3, err := reopened.Record(AuditEntry{
		Actor:   "admin",
		Role:    "admin",
		Action:  "unlock",
		Target:  "gui",
		Method:  "POST",
		Outcome: "ok",
	})
	if err != nil {
		t.Fatalf("Record e3 failed: %v", err)
	}
	if e3.PrevHash != e2.EntryHash {
		t.Fatalf("reopened chain mismatch: e3.PrevHash=%q != e2.EntryHash=%q", e3.PrevHash, e2.EntryHash)
	}

	ver, err := VerifyChain(filepath.Join(dir, AuditFileName))
	if err != nil {
		t.Fatalf("VerifyChain failed: %v", err)
	}
	if !ver.Valid || ver.VerifiedCount != 3 {
		t.Fatalf("expected valid chain with 3 entries, got %+v", ver)
	}

	// Tamper with line 2 on disk and confirm VerifyChain catches it
	raw, err := os.ReadFile(filepath.Join(dir, AuditFileName))
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), `"outcome":"denied"`, `"outcome":"ok"`, 1)
	if err := os.WriteFile(filepath.Join(dir, AuditFileName), []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}

	tamperVer, err := VerifyChain(filepath.Join(dir, AuditFileName))
	if err != nil {
		t.Fatalf("VerifyChain on tampered file errored: %v", err)
	}
	if tamperVer.Valid || tamperVer.BrokenAtLine != 2 {
		t.Fatalf("expected tamper detection at line 2, got %+v", tamperVer)
	}
}

func TestMaskSecretsQuotedJSONAndTokens(t *testing.T) {
	t.Parallel()
	in := `{"pin": "2580", "apiKey": "SECRET-API-99", "botToken":"123:ABC", "url":"https://api.telegram.org/bot123:ABC/sendMessage"}`
	got := MaskSecrets(in)
	for _, secret := range []string{"2580", "SECRET-API-99", "123:ABC"} {
		if strings.Contains(got, secret) {
			t.Fatalf("MaskSecrets leaked %q in %q", secret, got)
		}
	}
}

func TestAuditQueryFilterAndSafeCSVExport(t *testing.T) {
	dir := t.TempDir()
	al, err := NewAuditLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	if _, err := al.Record(AuditEntry{Timestamp: t1, Actor: "viewer", Role: "viewer", Action: "rbac_denied", Target: "/rest/config", Outcome: "denied", Detail: "=CMD|'/C calc'!A0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := al.Record(AuditEntry{Timestamp: t2, Actor: "admin", Role: "admin", Action: "unlock", Target: "/rest/noauth/unlock", Outcome: "ok", Detail: "PIN verified"}); err != nil {
		t.Fatal(err)
	}
	if _, err := al.Record(AuditEntry{Timestamp: t3, Actor: "admin", Role: "admin", Action: "backup_export", Target: "/rest/system/backup/export", Outcome: "ok", Detail: "+formula-test"}); err != nil {
		t.Fatal(err)
	}

	// Filter by role=admin and query="PIN"
	res, err := al.ListFiltered(AuditQueryOptions{Limit: 100, Role: "admin", Query: "PIN"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 1 || res.Entries[0].Action != "unlock" {
		t.Fatalf("expected 1 unlock entry, got %+v", res.Entries)
	}

	// Filter by date range [t2..t3]
	resDate, err := al.ListFiltered(AuditQueryOptions{Limit: 100, From: t2.Add(-time.Hour), To: t3.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(resDate.Entries) != 2 {
		t.Fatalf("expected 2 entries in date range, got %d", len(resDate.Entries))
	}

	// CSV export sanitizes formula-injection prefixes (=, +, -, @)
	csvBytes, err := al.ExportCSV(AuditQueryOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	csvStr := string(csvBytes)
	if !strings.Contains(csvStr, "'=CMD") || !strings.Contains(csvStr, "'+formula-test") {
		t.Fatalf("expected CSV formula cells to be prefixed with single quote, got:\n%s", csvStr)
	}
}
