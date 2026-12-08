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
	"os"
	"path/filepath"
	"testing"
)

func TestRansomwareShieldScanQuarantineAndMassRestore(t *testing.T) {
	s, folderDir := newTestShareService(t)
	if err := os.WriteFile(filepath.Join(folderDir, "doc.txt.locked"), []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	verDir := filepath.Join(folderDir, ".stversions")
	if err := os.MkdirAll(verDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(verDir, "doc~20261208-120000.txt"), []byte("clean original"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/security/shield/scan", nil)
	scanRec := httptest.NewRecorder()
	s.postSyncDSSecurityShieldScan(scanRec, scanReq)
	if scanRec.Code != http.StatusOK {
		t.Fatalf("scan failed: %d %s", scanRec.Code, scanRec.Body.String())
	}

	fcfg, _ := s.cfg.Folder("default")
	if !fcfg.Paused {
		t.Fatal("expected folder to be auto-paused on ransomware detection")
	}

	body, _ := json.Marshal(shieldRestoreRequest{FolderID: "default"})
	restReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/security/shield/restore", bytes.NewReader(body))
	restRec := httptest.NewRecorder()
	s.postSyncDSSecurityShieldRestore(restRec, restReq)
	if restRec.Code != http.StatusOK {
		t.Fatalf("restore failed: %d %s", restRec.Code, restRec.Body.String())
	}

	restoredBytes, err := os.ReadFile(filepath.Join(folderDir, "doc.txt"))
	if err != nil || string(restoredBytes) != "clean original" {
		t.Fatalf("expected restored clean original, got err=%v content=%q", err, string(restoredBytes))
	}
	fcfg, _ = s.cfg.Folder("default")
	if fcfg.Paused {
		t.Fatal("expected folder unpaused after restore")
	}
}
