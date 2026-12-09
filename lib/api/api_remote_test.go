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
)

func TestRemoteTelemetryAndPowerAllowlist(t *testing.T) {
	s, _ := newTestShareService(t)

	// Telemetry returns real CPU cores and JSON payload
	reqTel := httptest.NewRequest(http.MethodGet, "/rest/syncds/remote/telemetry", nil)
	recTel := httptest.NewRecorder()
	s.getSyncDSRemoteTelemetry(recTel, reqTel)
	if recTel.Code != http.StatusOK {
		t.Fatalf("GET /rest/syncds/remote/telemetry status=%d body=%s", recTel.Code, recTel.Body.String())
	}
	var tel RemoteTelemetry
	if err := json.Unmarshal(recTel.Body.Bytes(), &tel); err != nil {
		t.Fatal(err)
	}
	if tel.CPUCores <= 0 {
		t.Fatalf("expected positive cpuCores, got %d", tel.CPUCores)
	}

	// Power allows strict allowlist commands without shell execution
	prevExec := remotePowerExec
	defer func() { remotePowerExec = prevExec }()
	var executed []string
	remotePowerExec = func(cmd string) error {
		executed = append(executed, cmd)
		return nil
	}

	reqLock := httptest.NewRequest(http.MethodPost, "/rest/syncds/remote/power", bytes.NewBufferString(`{"command":"lock"}`))
	recLock := httptest.NewRecorder()
	s.postSyncDSRemotePower(recLock, reqLock)
	if recLock.Code != http.StatusOK {
		t.Fatalf("expected 200 on lock, got %d body=%s", recLock.Code, recLock.Body.String())
	}
	if len(executed) != 1 || executed[0] != "lock" {
		t.Fatalf("expected lock executed cleanly, got %v", executed)
	}

	// Reject arbitrary shell/injection commands
	reqBad := httptest.NewRequest(http.MethodPost, "/rest/syncds/remote/power", bytes.NewBufferString(`{"command":"lock && calc.exe"}`))
	recBad := httptest.NewRecorder()
	s.postSyncDSRemotePower(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on injection command, got %d", recBad.Code)
	}

	// Audit log contains both entries
	reqAudit := httptest.NewRequest(http.MethodGet, "/rest/syncds/remote/audit", nil)
	recAudit := httptest.NewRecorder()
	s.getSyncDSRemoteAudit(recAudit, reqAudit)
	if recAudit.Code != http.StatusOK {
		t.Fatalf("GET /rest/syncds/remote/audit status=%d", recAudit.Code)
	}
	var auditOut struct {
		Entries []RemoteAuditEntry `json:"entries"`
	}
	if err := json.Unmarshal(recAudit.Body.Bytes(), &auditOut); err != nil {
		t.Fatal(err)
	}
	if len(auditOut.Entries) < 2 {
		t.Fatalf("expected at least 2 audit entries, got %d", len(auditOut.Entries))
	}
}
