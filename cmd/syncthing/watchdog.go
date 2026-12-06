// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"time"
)

const (
	watchdogDefaultGrace       = 45 * time.Second
	watchdogDefaultInterval    = 30 * time.Second
	watchdogDefaultTimeout     = 5 * time.Second
	watchdogDefaultMaxFailures = 3
	watchdogStableRunThreshold = 5 * time.Minute
)

var restartBackoffSchedule = []time.Duration{
	1 * time.Second,
	2 * time.Second,
	4 * time.Second,
	8 * time.Second,
	15 * time.Second,
	30 * time.Second,
	60 * time.Second,
}

// nextRestartDelay returns an exponential backoff duration capped at 60 seconds
// for always-on monitor restarts.
func nextRestartDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return restartBackoffSchedule[0]
	}
	idx := attempt - 1
	if idx >= len(restartBackoffSchedule) {
		return restartBackoffSchedule[len(restartBackoffSchedule)-1]
	}
	return restartBackoffSchedule[idx]
}

type healthWatchdogConfig struct {
	healthURL   string
	gracePeriod time.Duration
	interval    time.Duration
	timeout     time.Duration
	maxFailures int
}

func buildHealthURL(guiBaseURL string) string {
	u, err := url.Parse(guiBaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Scheme == "unix" || u.Scheme == "unixs" {
		return ""
	}
	u.Path = path.Join(u.Path, "rest/noauth/health")
	return u.String()
}

// startHealthWatchdog periodically probes Syncthing's /rest/noauth/health
// endpoint and invokes onUnhealthy once consecutive failures reach maxFailures.
func startHealthWatchdog(ctx context.Context, cfg healthWatchdogConfig, onUnhealthy func()) {
	if cfg.healthURL == "" || onUnhealthy == nil {
		return
	}
	if cfg.gracePeriod <= 0 {
		cfg.gracePeriod = watchdogDefaultGrace
	}
	if cfg.interval <= 0 {
		cfg.interval = watchdogDefaultInterval
	}
	if cfg.timeout <= 0 {
		cfg.timeout = watchdogDefaultTimeout
	}
	if cfg.maxFailures <= 0 {
		cfg.maxFailures = watchdogDefaultMaxFailures
	}

	client := &http.Client{
		Timeout: cfg.timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		},
	}

	go func() {
		graceTimer := time.NewTimer(cfg.gracePeriod)
		select {
		case <-ctx.Done():
			graceTimer.Stop()
			return
		case <-graceTimer.C:
		}

		ticker := time.NewTicker(cfg.interval)
		defer ticker.Stop()

		failures := 0
		for {
			if probeHealth(ctx, client, cfg.healthURL) {
				failures = 0
			} else {
				failures++
				slog.Warn("Health watchdog probe failed", "url", cfg.healthURL, "consecutiveFailures", failures, "maxFailures", cfg.maxFailures)
				if failures >= cfg.maxFailures {
					onUnhealthy()
					return
				}
			}

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func probeHealth(ctx context.Context, client *http.Client, healthURL string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
