// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/syncthing/syncthing/internal/db"
	"github.com/syncthing/syncthing/internal/db/sqlite"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/stats"
)

func TestGetSystemAnalyticsEndpoint(t *testing.T) {
	t.Parallel()

	kv, err := sqlite.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = kv.Close() })
	miscDB := db.NewMiscDB(kv)

	cfg := config.New(protocol.LocalDeviceID)
	cfg.Folders = append(cfg.Folders, config.FolderConfiguration{
		ID:    "proj-a",
		Label: "Project Alpha",
		Path:  t.TempDir(),
	})
	wrapper := config.Wrap(t.TempDir()+"/config.xml", cfg, protocol.LocalDeviceID, events.NoopLogger)

	th := stats.NewTransferHistory(miscDB, nil)
	th.RecordTransfer(4096, 8192)
	th.RecordFileSynced("proj-a")
	th.RecordFileSynced("proj-a")
	th.RecordFileSynced("unlabeled-folder")

	svc := &service{
		cfg:    wrapper,
		miscDB: miscDB,
	}
	svc.SetTransferHistory(th)

	req := httptest.NewRequest(http.MethodGet, "/rest/system/analytics?days=7", nil)
	rec := httptest.NewRecorder()
	svc.getSystemAnalytics(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp analyticsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Days != 7 || len(resp.Daily) != 7 {
		t.Fatalf("unexpected days response: days=%d len=%d", resp.Days, len(resp.Daily))
	}
	if resp.TotalIn != 4096 || resp.TotalOut != 8192 || resp.TotalFiles != 3 {
		t.Fatalf("unexpected totals: %+v", resp)
	}
	if len(resp.TopFolders) != 2 || resp.TopFolders[0].Label != "Project Alpha" || resp.TopFolders[0].FilesSynced != 2 {
		t.Fatalf("unexpected top folders: %+v", resp.TopFolders)
	}
	if resp.TopFolders[1].FolderID != "unlabeled-folder" || resp.TopFolders[1].Label != "unlabeled-folder" {
		t.Fatalf("expected fallback folder label, got %+v", resp.TopFolders[1])
	}
}
