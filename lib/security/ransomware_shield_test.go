// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package security

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRansomwareShieldDetectsExtensionCanaryEntropyAndBurst(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("suspicious extension triggers quarantine", func(t *testing.T) {
		rs := NewRansomwareShield()
		inc := rs.RecordFileEvent("docs", "report.docx.locked", "modify", nil, now)
		if inc == nil || inc.Reason != "ransomware_extension" {
			t.Fatalf("expected ransomware_extension incident, got %+v", inc)
		}
		if !rs.IsQuarantined("docs") {
			t.Fatal("expected docs folder to be quarantined")
		}
		rs.ClearQuarantine("docs")
		if rs.IsQuarantined("docs") {
			t.Fatal("expected quarantine cleared")
		}
	})

	t.Run("canary tamper triggers quarantine", func(t *testing.T) {
		rs := NewRansomwareShield()
		inc := rs.RecordFileEvent("photos", CanaryFileName, "delete", nil, now)
		if inc == nil || inc.Reason != "canary_tampered" {
			t.Fatalf("expected canary_tampered, got %+v", inc)
		}
	})

	t.Run("high entropy payload triggers quarantine", func(t *testing.T) {
		rs := NewRansomwareShield()
		buf := make([]byte, 2048)
		if _, err := rand.Read(buf); err != nil {
			t.Fatal(err)
		}
		inc := rs.RecordFileEvent("vault", "data.bin", "modify", buf, now)
		if inc == nil || inc.Reason != "high_entropy_encryption" || inc.Entropy < 7.35 {
			t.Fatalf("expected high_entropy_encryption, got %+v", inc)
		}
	})

	t.Run("burst rename/delete triggers quarantine", func(t *testing.T) {
		rs := NewRansomwareShield()
		for i := 0; i < 19; i++ {
			if inc := rs.RecordFileEvent("work", fmt.Sprintf("f%d.txt", i), "rename", nil, now.Add(time.Duration(i)*100*time.Millisecond)); inc != nil {
				t.Fatalf("unexpected early trigger at %d", i)
			}
		}
		inc := rs.RecordFileEvent("work", "f19.txt", "delete", nil, now.Add(2*time.Second))
		if inc == nil || inc.Reason != "mass_rename_or_delete_burst" {
			t.Fatalf("expected mass_rename_or_delete_burst, got %+v", inc)
		}
	})
}

func TestEnsureCanaryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := EnsureCanaryFile(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, CanaryFileName)); err != nil {
		t.Fatalf("expected canary file created: %v", err)
	}
}
