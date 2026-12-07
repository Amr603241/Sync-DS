// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/backup"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/svcutil"
	"github.com/syncthing/syncthing/lib/tlsutil"
)

func newTestBackupService(t *testing.T) (*service, config.Wrapper, backup.ConfigPaths, *backup.SnapshotManager) {
	t.Helper()
	confDir := t.TempDir()
	paths := backup.ConfigPathsFromDir(confDir)

	cert, err := tlsutil.NewCertificate(paths.CertFile, paths.KeyFile, "syncthing", 3650, false)
	if err != nil {
		t.Fatalf("NewCertificate: %v", err)
	}
	devID := protocol.NewDeviceID(cert.Certificate[0])

	cfg := config.New(devID)
	cfg.GUI.APIKey = "super-secret-api-key"
	cfg.GUI.Password = "hashed-gui-password"
	for i := range cfg.Devices {
		if cfg.Devices[i].DeviceID == devID {
			cfg.Devices[i].Name = "Office Workstation"
		}
	}

	var buf bytes.Buffer
	if err := cfg.WriteXML(&buf); err != nil {
		t.Fatalf("WriteXML: %v", err)
	}
	if err := os.WriteFile(paths.ConfigFile, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	w := config.Wrap(paths.ConfigFile, cfg, devID, events.NoopLogger)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = w.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	snapMgr := backup.NewSnapshotManager(filepath.Join(t.TempDir(), "backups"), 5)
	exitCh := make(chan *svcutil.FatalErr, 1)

	srv := &service{
		id:          devID,
		cfg:         w,
		backupPaths: &paths,
		snapshotMgr: snapMgr,
		exitChan:    exitCh,
	}
	return srv, w, paths, snapMgr
}

func TestBackupExportDryRunAndRestoreEndpoints(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := newTestBackupService(t)

	// 1. Export encrypted backup
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/backup/export", bytes.NewBufferString(`{"passphrase":"vault-password","includeHttps":false}`))
	srv.postSystemBackupExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export failed: %d %s", rec.Code, rec.Body.String())
	}
	bundleBytes := rec.Body.Bytes()
	if !backup.IsEncrypted(bundleBytes) {
		t.Fatal("expected encrypted export payload")
	}

	// 2. Dry-run with wrong passphrase must fail 400
	badPayload, _ := json.Marshal(backupRestoreJSONRequest{
		DataBase64: base64.StdEncoding.EncodeToString(bundleBytes),
		Passphrase: "wrong",
		DryRun:     true,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/backup/restore", bytes.NewReader(badPayload))
	srv.postSystemBackupRestore(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on wrong passphrase, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Dry-run with right passphrase returns inspection metadata without modifying exitChan
	goodDryPayload, _ := json.Marshal(backupRestoreJSONRequest{
		DataBase64: base64.StdEncoding.EncodeToString(bundleBytes),
		Passphrase: "vault-password",
		DryRun:     true,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/backup/restore", bytes.NewReader(goodDryPayload))
	srv.postSystemBackupRestore(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on dryRun, got %d (%s)", rec.Code, rec.Body.String())
	}
	var inspectRes backupInspectResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &inspectRes); err != nil {
		t.Fatal(err)
	}
	if !inspectRes.Valid || !inspectRes.Encrypted || inspectRes.DeviceID != srv.id.String() {
		t.Fatalf("unexpected dryRun inspect response: %+v", inspectRes)
	}
	select {
	case err := <-srv.exitChan:
		t.Fatalf("dryRun must not trigger restart, got %v", err)
	default:
	}

	// 4. Actual restore creates pre-restore snapshot and triggers ExitRestart
	restorePayload, _ := json.Marshal(backupRestoreJSONRequest{
		DataBase64: base64.StdEncoding.EncodeToString(bundleBytes),
		Passphrase: "vault-password",
		DryRun:     false,
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/system/backup/restore", bytes.NewReader(restorePayload))
	srv.postSystemBackupRestore(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore failed: %d (%s)", rec.Code, rec.Body.String())
	}
	var restoreRes backup.RestoreResult
	if err := json.Unmarshal(rec.Body.Bytes(), &restoreRes); err != nil {
		t.Fatal(err)
	}
	if restoreRes.PreRestoreBackup == "" || !restoreRes.RestartRequired {
		t.Fatalf("unexpected restore result: %+v", restoreRes)
	}
	select {
	case ferr := <-srv.exitChan:
		if ferr.Status != svcutil.ExitRestart {
			t.Fatalf("expected ExitRestart, got %v", ferr.Status)
		}
	default:
		t.Fatal("expected restore to trigger ExitRestart")
	}
}

func TestBackupSnapshotsAndProfileEndpoints(t *testing.T) {
	t.Parallel()
	srv, _, _, _ := newTestBackupService(t)

	// 1. Create manual snapshot via POST /rest/system/backup/snapshots
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/rest/system/backup/snapshots", nil)
	srv.postSystemBackupSnapshot(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST snapshot failed: %d %s", rec.Code, rec.Body.String())
	}
	var snap backup.SnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(snap.Name, "snapshot-") {
		t.Fatalf("unexpected snapshot name %q", snap.Name)
	}

	// 2. List snapshots via GET /rest/system/backup/snapshots
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/backup/snapshots", nil)
	srv.getSystemBackupSnapshots(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET snapshots failed: %d", rec.Code)
	}
	var listRes backupSnapshotListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listRes); err != nil {
		t.Fatal(err)
	}
	if len(listRes.Snapshots) != 1 || listRes.Snapshots[0].Name != snap.Name {
		t.Fatalf("unexpected snapshot list: %+v", listRes)
	}

	// 3. Delete snapshot via DELETE /rest/system/backup/snapshots?name=...
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/rest/system/backup/snapshots?name="+snap.Name, nil)
	srv.deleteSystemBackupSnapshot(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE snapshot failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Connection profile endpoint must never leak secrets
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/rest/system/profile?download=1", nil)
	srv.getSystemProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET profile failed: %d %s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	if strings.Contains(bodyStr, "super-secret-api-key") || strings.Contains(bodyStr, "hashed-gui-password") {
		t.Fatalf("profile leaked sensitive credentials: %s", bodyStr)
	}
	var profile ConnectionProfile
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		t.Fatal(err)
	}
	if profile.DeviceID != srv.id.String() || profile.Name != "Office Workstation" || len(profile.Addresses) == 0 {
		t.Fatalf("unexpected connection profile: %+v", profile)
	}

	// 5. maybeCreateAutoSnapshot hook creates a snapshot when enabled
	srv.maybeCreateAutoSnapshot()
	snaps, err := srv.snapshotMgr.ListSnapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 || snaps[0].Reason != "config-change" {
		t.Fatalf("expected config-change auto snapshot, got %+v", snaps)
	}

	// 6. Multi-PC deploy-kit generation endpoint
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/rest/backup/deploy-kit", bytes.NewBufferString(`{"serviceHomeMode":"shared","installDir":"C:\\SyncDS"}`))
	srv.postBackupDeployKit(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST deploy-kit failed: %d %s", rec.Code, rec.Body.String())
	}
	var deployResp struct {
		ScriptName    string `json:"scriptName"`
		ScriptContent string `json:"scriptContent"`
		InviteToken   string `json:"inviteToken"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deployResp); err != nil {
		t.Fatal(err)
	}
	if deployResp.ScriptName != "SyncDS-Deploy.ps1" || deployResp.InviteToken == "" || !strings.Contains(deployResp.ScriptContent, "$DeployPayloadBase64") {
		t.Fatalf("unexpected deploy-kit response: %+v", deployResp)
	}
}
