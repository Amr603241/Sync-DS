// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNextRestartDelay(t *testing.T) {
	t.Parallel()

	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: 0, want: 1 * time.Second},
		{attempt: 1, want: 1 * time.Second},
		{attempt: 2, want: 2 * time.Second},
		{attempt: 3, want: 4 * time.Second},
		{attempt: 4, want: 8 * time.Second},
		{attempt: 5, want: 15 * time.Second},
		{attempt: 6, want: 30 * time.Second},
		{attempt: 7, want: 60 * time.Second},
		{attempt: 25, want: 60 * time.Second},
	}

	for _, tc := range cases {
		if got := nextRestartDelay(tc.attempt); got != tc.want {
			t.Errorf("nextRestartDelay(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}

func TestBuildHealthURL(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{in: "http://127.0.0.1:8384/", want: "http://127.0.0.1:8384/rest/noauth/health"},
		{in: "https://127.0.0.1:8384", want: "https://127.0.0.1:8384/rest/noauth/health"},
		{in: "unix:///tmp/st.sock", want: ""},
		{in: "invalid", want: ""},
	}

	for _, tc := range cases {
		if got := buildHealthURL(tc.in); got != tc.want {
			t.Errorf("buildHealthURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestHealthWatchdogTriggersOnFailures(t *testing.T) {
	t.Parallel()

	var healthy atomic.Bool
	healthy.Store(false)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if healthy.Load() {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	triggered := make(chan struct{}, 1)
	startHealthWatchdog(ctx, healthWatchdogConfig{
		healthURL:   srv.URL + "/rest/noauth/health",
		gracePeriod: 10 * time.Millisecond,
		interval:    15 * time.Millisecond,
		timeout:     200 * time.Millisecond,
		maxFailures: 2,
	}, func() {
		select {
		case triggered <- struct{}{}:
		default:
		}
	})

	select {
	case <-triggered:
	case <-ctx.Done():
		t.Fatal("timed out waiting for health watchdog to trigger")
	}
}
