// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"golang.org/x/sys/windows"
)

// LaunchDetachedCommand starts exePath with args completely detached with no console window.
func LaunchDetachedCommand(exePath string, args []string) error {
	cmd := exec.Command(exePath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NO_WINDOW,
	}
	return cmd.Start()
}

// WaitForPIDExit waits up to timeout until waitPID has exited or ctx is cancelled.
func WaitForPIDExit(ctx context.Context, waitPID int, timeout time.Duration) {
	if waitPID <= 0 || waitPID == os.Getpid() {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(waitPID))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		ev, _ := windows.WaitForSingleObject(h, 150)
		if ev == windows.WAIT_OBJECT_0 {
			return
		}
	}
}

// ReleaseConflictingSyncInstances ensures homeDir\syncthing.lock is free before starting
// the SyncDS Windows service by gracefully shutting down any interactive Sync DS / Syncthing
// process holding it (or terminating unresponsive conflicting user instances as a fallback).
func ReleaseConflictingSyncInstances(ctx context.Context, homeDir string) error {
	cleanHome := strings.TrimSpace(homeDir)
	if cleanHome == "" || cleanHome == "." {
		return nil
	}
	lockPath := filepath.Join(cleanHome, "syncthing.lock")
	if isLockFree(lockPath) {
		return nil
	}

	// Attempt graceful shutdown over local GUI API first
	requestGracefulLocalShutdown(ctx, cleanHome)

	if waitForLockFree(ctx, lockPath, 5500*time.Millisecond) {
		return nil
	}

	// Fallback: terminate non-service user-session sync-ds.exe / syncthing.exe processes
	terminateConflictingUserSyncProcesses(ctx)

	if waitForLockFree(ctx, lockPath, 2500*time.Millisecond) {
		return nil
	}
	return fmt.Errorf("lock file %q is still held by another process", lockPath)
}

func isLockFree(lockPath string) bool {
	if _, err := os.Stat(lockPath); os.IsNotExist(err) {
		return true
	}
	lf := flock.New(lockPath)
	locked, err := lf.TryLock()
	if err != nil {
		return false
	}
	if locked {
		_ = lf.Unlock()
		return true
	}
	return false
}

func waitForLockFree(ctx context.Context, lockPath string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if isLockFree(lockPath) {
			return true
		}
		select {
		case <-ctx.Done():
			return isLockFree(lockPath)
		case <-time.After(200 * time.Millisecond):
		}
	}
	return isLockFree(lockPath)
}

func requestGracefulLocalShutdown(ctx context.Context, homeDir string) {
	cfgPath := filepath.Join(homeDir, "config.xml")
	bs, err := os.ReadFile(cfgPath)
	if err != nil {
		return
	}
	var parsed struct {
		GUI struct {
			TLS     bool   `xml:"tls,attr"`
			Address string `xml:"address"`
			APIKey  string `xml:"apikey"`
		} `xml:"gui"`
	}
	if err := xml.Unmarshal(bs, &parsed); err != nil {
		return
	}
	addr := strings.TrimSpace(parsed.GUI.Address)
	if addr == "" {
		addr = "127.0.0.1:8384"
	}
	addr = strings.Replace(addr, "0.0.0.0:", "127.0.0.1:", 1)
	addr = strings.Replace(addr, "[::]:", "127.0.0.1:", 1)
	scheme := "http"
	if parsed.GUI.TLS {
		scheme = "https"
	}

	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, scheme+"://"+addr+"/rest/system/shutdown?force=true", bytes.NewReader(nil))
	if err != nil {
		return
	}
	if parsed.GUI.APIKey != "" {
		req.Header.Set("X-API-Key", strings.TrimSpace(parsed.GUI.APIKey))
	}
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		},
	}
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

func terminateConflictingUserSyncProcesses(ctx context.Context) {
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	myPID := os.Getpid()
	myPPID := os.Getppid()

	// Exclude tray worker processes and Session 0 services so only user-mode sync daemons are stopped.
	psScript := fmt.Sprintf(
		"Get-CimInstance Win32_Process -Filter \"Name='sync-ds.exe' OR Name='syncthing.exe'\" -ErrorAction SilentlyContinue | Where-Object { $_.ProcessId -ne %d -and $_.ProcessId -ne %d -and $_.SessionId -gt 0 -and $_.CommandLine -notmatch '\\btray\\b' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }",
		myPID, myPPID,
	)
	cmd := exec.CommandContext(qCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Run(); err == nil {
		return
	}

	// Fallback to tasklist if CIM is unavailable on locked-down hosts.
	fallbackCmd := exec.CommandContext(qCtx, "tasklist", "/FO", "CSV", "/NH", "/V")
	fallbackCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := fallbackCmd.Output()
	if err != nil {
		return
	}
	r := csv.NewReader(strings.NewReader(string(out)))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return
	}
	for _, row := range rows {
		if len(row) < 4 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(row[0]))
		if name != "sync-ds.exe" && name != "syncthing.exe" {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(row[1]))
		if err != nil || pid <= 0 || pid == myPID || pid == myPPID {
			continue
		}
		sessionNum, _ := strconv.Atoi(strings.TrimSpace(row[3]))
		if sessionNum == 0 && strings.EqualFold(strings.TrimSpace(row[2]), "Services") {
			continue
		}
		killCmd := exec.CommandContext(qCtx, "taskkill", "/F", "/T", "/PID", strconv.Itoa(pid))
		killCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		_ = killCmd.Run()
	}
}
