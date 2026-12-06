// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

func TestReleaseConflictingSyncInstancesGracefulShutdown(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	lockPath := filepath.Join(home, "syncthing.lock")
	lf := flock.New(lockPath)
	ok, err := lf.TryLock()
	if err != nil || !ok {
		t.Fatalf("failed to lock test lockfile: ok=%v err=%v", ok, err)
	}
	defer func() { _ = lf.Unlock() }()

	var shutdownCalled atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/system/shutdown" && r.Header.Get("X-API-Key") == "k123" {
			shutdownCalled.Store(true)
			_ = lf.Unlock()
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().String()
	cfgXML := `<configuration><gui tls="false"><address>` + addr + `</address><apikey>k123</apikey></gui></configuration>`
	if err := os.WriteFile(filepath.Join(home, "config.xml"), []byte(cfgXML), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ReleaseConflictingSyncInstances(ctx, home); err != nil {
		t.Fatalf("ReleaseConflictingSyncInstances failed: %v", err)
	}
	if !shutdownCalled.Load() {
		t.Fatal("expected graceful /rest/system/shutdown call")
	}
}
