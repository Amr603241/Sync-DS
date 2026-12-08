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

	"github.com/syncthing/syncthing/lib/config"
)

func TestSensitiveFolderVaultGuard(t *testing.T) {
	t.Parallel()
	srv, cfg, _, _ := newTestBackupService(t)

	folderDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(folderDir, ".stfolder"), 0o755)
	_, err := cfg.Modify(func(c *config.Configuration) {
		_ = c.GUI.SetQuickLockPIN("2468")
		f := c.Defaults.Folder.Copy()
		f.ID = "vault-docs"
		f.Label = "Vault Docs"
		f.Path = folderDir
		f.SensitiveVault = true
		c.Folders = append(c.Folders, f)
	})
	if err != nil {
		t.Fatal(err)
	}

	srv.openFolderFn = func(string) error { return nil }

	openBody, _ := json.Marshal(map[string]string{"folderId": "vault-docs"})

	// 1. Opening sensitive vault without vault token -> 403 vault_pin_required
	req1 := httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/open", bytes.NewReader(openBody))
	req1.RemoteAddr = "127.0.0.1:55555"
	rec1 := httptest.NewRecorder()
	srv.postSyncDSFolderOpen(rec1, req1)
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 vault_pin_required, got %d: %s", rec1.Code, rec1.Body.String())
	}

	// 2. Wrong PIN -> 401
	badPinBody, _ := json.Marshal(map[string]string{"pin": "0000", "folder": "vault-docs"})
	recBad := httptest.NewRecorder()
	srv.postSyncDSVaultVerifyPIN(recBad, httptest.NewRequest(http.MethodPost, "/rest/syncds/vault/verify-pin", bytes.NewReader(badPinBody)))
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong PIN, got %d", recBad.Code)
	}

	// 3. Correct PIN -> 200 with vaultToken
	goodPinBody, _ := json.Marshal(map[string]string{"pin": "2468", "folder": "vault-docs"})
	recGood := httptest.NewRecorder()
	srv.postSyncDSVaultVerifyPIN(recGood, httptest.NewRequest(http.MethodPost, "/rest/syncds/vault/verify-pin", bytes.NewReader(goodPinBody)))
	if recGood.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid PIN, got %d: %s", recGood.Code, recGood.Body.String())
	}
	var pinResp struct {
		OK         bool   `json:"ok"`
		VaultToken string `json:"vaultToken"`
	}
	if err := json.Unmarshal(recGood.Body.Bytes(), &pinResp); err != nil {
		t.Fatal(err)
	}
	if !pinResp.OK || pinResp.VaultToken == "" {
		t.Fatalf("expected vaultToken in response, got %+v", pinResp)
	}

	// 4. Opening sensitive vault with X-SyncDS-Vault-Token -> 200
	req2 := httptest.NewRequest(http.MethodPost, "/rest/syncds/folder/open", bytes.NewReader(openBody))
	req2.RemoteAddr = "127.0.0.1:55555"
	req2.Header.Set("X-SyncDS-Vault-Token", pinResp.VaultToken)
	rec2 := httptest.NewRecorder()
	srv.postSyncDSFolderOpen(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid vault token, got %d: %s", rec2.Code, rec2.Body.String())
	}
}
