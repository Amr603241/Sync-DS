// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
)

func TestBackupScheduleEnableEndpointAndRBAC(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfgDir, err := os.MkdirTemp("", "syncds-bsched-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })

	// Seed valid PEM config & keypair files for ExportBundle
	cfgFile := filepath.Join(cfgDir, "config.xml")
	cert, devID := mustPairTestCert(t, "SchedTest")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	keyDER, _ := x509.MarshalECPrivateKey(cert.PrivateKey.(*ecdsa.PrivateKey))
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	_ = os.WriteFile(filepath.Join(cfgDir, "cert.pem"), certPEM, 0o644)
	_ = os.WriteFile(filepath.Join(cfgDir, "key.pem"), keyPEM, 0o600)

	raw := config.New(devID)
	cfg := config.Wrap(cfgFile, raw, devID, events.NoopLogger)
	go cfg.Serve(ctx)

	targetDir := filepath.Join(cfgDir, "auto-backups")
	srv := &service{
		id:          devID,
		cfg:         cfg,
		evLogger:    events.NoopLogger,
		backupPaths: &backup.ConfigPaths{ConfigFile: cfgFile, CertFile: filepath.Join(cfgDir, "cert.pem"), KeyFile: filepath.Join(cfgDir, "key.pem")},
	}

	body, _ := json.Marshal(map[string]any{
		"interval":   "6h",
		"targetDir":  targetDir,
		"passphrase": "strong-backup-pass",
	})

	// Viewer cannot enable/run scheduled backups
	vReq := httptest.NewRequest(http.MethodPost, "/rest/system/backup/schedule/enable", bytes.NewReader(body))
	vReq = vReq.WithContext(contextWithQuickLockRole(vReq.Context(), roleViewer))
	vRec := httptest.NewRecorder()
	srv.postSystemBackupScheduleEnable(vRec, vReq)
	if vRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Viewer, got %d", vRec.Code)
	}

	// Admin enables and runs immediately
	aReq := httptest.NewRequest(http.MethodPost, "/rest/system/backup/schedule/enable", bytes.NewReader(body))
	aRec := httptest.NewRecorder()
	srv.postSystemBackupScheduleEnable(aRec, aReq)
	if aRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", aRec.Code, aRec.Body.String())
	}
	var st backup.ScheduleStatus
	if err := json.Unmarshal(aRec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Interval != "6h" || !st.LastEncrypted || st.LastFile == "" {
		t.Fatalf("unexpected enabled schedule status: %+v", st)
	}
}
