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

func TestVirtualFilesModeDehydrateAndHydrateEndpoints(t *testing.T) {
	t.Parallel()
	s, _ := newTestShareService(t)

	modeBody, _ := json.Marshal(virtualModeRequest{
		FolderID:           "default",
		Enabled:            true,
		DehydrateAfterDays: 14,
	})
	mReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/folders/virtual-mode", bytes.NewReader(modeBody))
	mRec := httptest.NewRecorder()
	s.postSyncDSFolderVirtualMode(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("virtual-mode failed: %d %s", mRec.Code, mRec.Body.String())
	}

	opBody, _ := json.Marshal(virtualFileOpRequest{FolderID: "default", Path: "hello.txt"})
	dReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/files/dehydrate", bytes.NewReader(opBody))
	dRec := httptest.NewRecorder()
	s.postSyncDSFileDehydrate(dRec, dReq)
	if dRec.Code != http.StatusOK {
		t.Fatalf("dehydrate failed: %d %s", dRec.Code, dRec.Body.String())
	}

	hReq := httptest.NewRequest(http.MethodPost, "/rest/syncds/files/hydrate", bytes.NewReader(opBody))
	hRec := httptest.NewRecorder()
	s.postSyncDSFileHydrate(hRec, hReq)
	if hRec.Code != http.StatusOK {
		t.Fatalf("hydrate failed: %d %s", hRec.Code, hRec.Body.String())
	}
}
