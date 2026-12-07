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
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type windowsServiceManager struct {
	serviceName string
	displayName string
	description string
}

// DefaultServiceManager returns a ServiceManager backed by the Windows
// Service Control Manager (SCM).
func DefaultServiceManager(serviceName string) ServiceManager {
	if serviceName == "" {
		serviceName = DefaultServiceName
	}
	return &windowsServiceManager{
		serviceName: serviceName,
		displayName: DefaultServiceDisplayName,
		description: DefaultServiceDescription,
	}
}

// IsRunningAsWindowsService reports whether the current process was started by
// the Windows Service Control Manager.
func IsRunningAsWindowsService() (bool, error) {
	return svc.IsWindowsService()
}

// IsElevated reports whether the current process has Administrator privileges.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// RunElevatedServiceWithResult runs sync-ds.exe elevated with a temporary log file
// so service install/repair/start errors are captured cleanly and returned to callers.
func RunElevatedServiceWithResult(ctx context.Context, exePath string, args []string) (ElevationResult, error) {
	tmpFile, err := os.CreateTemp("", "syncds-elevate-*.log")
	if err != nil {
		return RunElevatedWithResult(ctx, exePath, args)
	}
	logPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(logPath)

	elevatedArgs := append([]string{"--elevate-log=" + logPath}, args...)
	res, runErr := RunElevatedWithResult(ctx, exePath, elevatedArgs)
	if bs, readErr := os.ReadFile(logPath); readErr == nil {
		if msg := strings.TrimSpace(string(bs)); msg != "" {
			res.Output = msg
			if runErr != nil && !errors.Is(runErr, ErrElevationCancelled) {
				runErr = fmt.Errorf("%w (exit %d): %s", ErrElevationFailed, res.ExitCode, msg)
			}
		}
	}
	return res, runErr
}

// RunElevatedWithResult invokes exePath via PowerShell ProcessStartInfo Verb='RunAs',
// waiting for completion and returning exit code + UAC cancellation detection.
func RunElevatedWithResult(ctx context.Context, exePath string, args []string) (ElevationResult, error) {
	if err := ctx.Err(); err != nil {
		return ElevationResult{}, err
	}
	script := buildElevatedPowerShellScript(exePath, args)
	encoded := encodeUTF16LEBase64(script)

	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encoded)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			return ElevationResult{ExitCode: -1, Output: strings.TrimSpace(stderr.String())}, fmt.Errorf("launch UAC elevation helper: %w", err)
		}
	}

	logOutput := strings.TrimSpace(stdout.String())
	for _, a := range args {
		if after, ok := strings.CutPrefix(a, "--elevate-log="); ok {
			if bs, readErr := os.ReadFile(strings.Trim(after, `"`)); readErr == nil {
				if trimmed := strings.TrimSpace(string(bs)); trimmed != "" {
					logOutput = trimmed
				}
			}
		}
	}
	return interpretElevationOutcome(exitCode, logOutput, strings.TrimSpace(stderr.String()))
}

func buildElevatedPowerShellScript(exePath string, args []string) string {
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		quoted = append(quoted, quoteWindowsArg(a))
	}
	payloadBytes, _ := json.Marshal(struct {
		FileName  string `json:"fileName"`
		Arguments string `json:"arguments"`
	}{
		FileName:  exePath,
		Arguments: strings.Join(quoted, " "),
	})
	payloadB64 := base64.StdEncoding.EncodeToString(payloadBytes)

	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
try {
    $cfg = ([System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('%s')) | ConvertFrom-Json)
    $psi = [System.Diagnostics.ProcessStartInfo]::new()
    $psi.FileName = [string]$cfg.fileName
    $psi.Arguments = [string]$cfg.arguments
    $psi.Verb = 'runas'
    $psi.UseShellExecute = $true
    $proc = [System.Diagnostics.Process]::Start($psi)
    if ($null -eq $proc) {
        [Console]::Error.WriteLine('Failed to start elevated process')
        exit 1
    }
    $proc.WaitForExit()
    exit $proc.ExitCode
} catch [System.ComponentModel.Win32Exception] {
    $code = $_.Exception.NativeErrorCode
    if ($code -eq 1223) {
        [Console]::Error.WriteLine('UAC_CANCELLED')
        exit 1223
    }
    [Console]::Error.WriteLine($_.Exception.Message)
    if ($code -eq 0) { $code = 1 }
    exit $code
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}`, payloadB64)
}

func encodeUTF16LEBase64(script string) string {
	u16 := utf16.Encode([]rune(script))
	buf := make([]byte, len(u16)*2)
	for i, r := range u16 {
		binary.LittleEndian.PutUint16(buf[i*2:], r)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func interpretElevationOutcome(exitCode int, logOutput, stderr string) (ElevationResult, error) {
	detail := strings.TrimSpace(logOutput)
	if detail == "" {
		detail = strings.TrimSpace(stderr)
	}
	res := ElevationResult{
		ExitCode: exitCode,
		Output:   detail,
	}
	if exitCode == 1223 || strings.Contains(stderr, "UAC_CANCELLED") {
		return res, ErrElevationCancelled
	}
	if exitCode != 0 {
		if detail != "" {
			return res, fmt.Errorf("%w (exit %d): %s", ErrElevationFailed, exitCode, detail)
		}
		return res, fmt.Errorf("%w (exit %d)", ErrElevationFailed, exitCode)
	}
	return res, nil
}

func (m *windowsServiceManager) Status(ctx context.Context) (ServiceStatus, error) {
	if err := ctx.Err(); err != nil {
		return ServiceStatus{}, fmt.Errorf("service status cancelled: %w", err)
	}

	isSvc, _ := svc.IsWindowsService()
	status := ServiceStatus{
		Supported:        true,
		IsWindowsService: isSvc,
		IsElevated:       IsElevated(),
		ServiceName:      m.serviceName,
		DisplayName:      m.displayName,
	}

	scmHandle, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return status, fmt.Errorf("connect SCM for status: %w", err)
	}
	scm := &mgr.Mgr{Handle: scmHandle}
	defer scm.Disconnect()

	namePtr, err := windows.UTF16PtrFromString(m.serviceName)
	if err != nil {
		return status, fmt.Errorf("encode service name: %w", err)
	}
	svcHandle, err := windows.OpenService(scm.Handle, namePtr, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return status, nil
		}
		return status, fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	s := &mgr.Service{Name: m.serviceName, Handle: svcHandle}
	defer s.Close()

	status.Installed = true
	if cur, err := s.Query(); err == nil {
		status.Running = cur.State == svc.Running || cur.State == svc.StartPending
		status.Win32ExitCode = cur.Win32ExitCode
		status.ServiceSpecificExitCode = cur.ServiceSpecificExitCode
	}
	if cfg, err := s.Config(); err == nil {
		status.BinaryPath = cfg.BinaryPathName
		status.ServiceHome = ExtractServiceHomeDirFromBinaryPath(cfg.BinaryPathName)
		switch cfg.StartType {
		case mgr.StartAutomatic:
			status.StartType = "automatic"
		case mgr.StartManual:
			status.StartType = "manual"
		case mgr.StartDisabled:
			status.StartType = "disabled"
		}
		if curExe, exeErr := os.Executable(); exeErr == nil && curExe != "" {
			if svcExe := extractExecutableFromBinaryPath(cfg.BinaryPathName); svcExe != "" && !strings.EqualFold(filepath.Clean(svcExe), filepath.Clean(curExe)) {
				status.RepairRecommended = true
				status.RepairReason = fmt.Sprintf("service points to %s instead of current %s", svcExe, curExe)
			}
		}
		if status.StartType == "disabled" {
			status.RepairRecommended = true
			if status.RepairReason == "" {
				status.RepairReason = "service start type is disabled"
			}
		}
	}
	if !status.Running {
		lastErr := ReadServiceLastError(status.ServiceHome)
		if lastErr == "" {
			lastErr = readRecentServiceEventError(ctx, m.serviceName, m.displayName)
		}
		if lastErr == "" && status.Win32ExitCode != 0 {
			lastErr = fmt.Sprintf("Windows service exited with Win32 code %d (service code %d)", status.Win32ExitCode, status.ServiceSpecificExitCode)
		}
		status.LastError = lastErr
		if status.LastError != "" && !status.RepairRecommended {
			status.RepairRecommended = true
			status.RepairReason = status.LastError
		}
	}
	return status, nil
}

func (m *windowsServiceManager) Install(ctx context.Context, exePath string, serveArgs []string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service install cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	if homeDir := ExtractServiceHomeDir(serveArgs); homeDir != "" {
		if err := EnsureServiceDirectoryPermissions(homeDir); err != nil {
			return err
		}
	}
	_ = EnsureSyncDSFirewallRules(exePath)

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	expectedCmd := BuildLaunchCommand(exePath, serveArgs)
	if existing, err := scm.OpenService(m.serviceName); err == nil {
		cfg, cfgErr := existing.Config()
		existing.Close()
		if cfgErr == nil && strings.EqualFold(strings.TrimSpace(cfg.BinaryPathName), strings.TrimSpace(expectedCmd)) && cfg.StartType == mgr.StartAutomatic {
			return nil
		}
		return m.repairWithSCM(ctx, scm, exePath, serveArgs)
	}

	return m.createWithSCM(scm, exePath, serveArgs)
}

func (m *windowsServiceManager) Repair(ctx context.Context, exePath string, serveArgs []string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service repair cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	if homeDir := ExtractServiceHomeDir(serveArgs); homeDir != "" {
		if err := EnsureServiceDirectoryPermissions(homeDir); err != nil {
			return err
		}
		ClearServiceLastError(homeDir)
	}
	_ = EnsureSyncDSFirewallRules(exePath)

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	return m.repairWithSCM(ctx, scm, exePath, serveArgs)
}

func (m *windowsServiceManager) createWithSCM(scm *mgr.Mgr, exePath string, serveArgs []string) error {
	args := append([]string{"serve", "--no-console", "--no-browser"}, serveArgs...)
	s, err := scm.CreateService(m.serviceName, exePath, mgr.Config{
		DisplayName:      m.displayName,
		Description:      m.description,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
	}, args...)
	if err != nil {
		return fmt.Errorf("create service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	applyDefaultServiceRecovery(s)
	return nil
}

func (m *windowsServiceManager) repairWithSCM(ctx context.Context, scm *mgr.Mgr, exePath string, serveArgs []string) error {
	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return m.createWithSCM(scm, exePath, serveArgs)
		}
		return fmt.Errorf("open service %q for repair: %w", m.serviceName, err)
	}
	defer s.Close()

	if err := stopServiceAndWait(ctx, s); err != nil {
		return err
	}

	cfg, err := s.Config()
	if err != nil {
		cfg = mgr.Config{}
	}
	cfg.BinaryPathName = BuildLaunchCommand(exePath, serveArgs)
	cfg.DisplayName = m.displayName
	cfg.Description = m.description
	cfg.StartType = mgr.StartAutomatic
	cfg.DelayedAutoStart = true
	if err := s.UpdateConfig(cfg); err != nil {
		return fmt.Errorf("update service %q config: %w", m.serviceName, err)
	}
	applyDefaultServiceRecovery(s)
	return nil
}

func applyDefaultServiceRecovery(s *mgr.Service) {
	recoveryActions := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
	}
	_ = s.SetRecoveryActions(recoveryActions, 86400)
	_ = s.SetRecoveryActionsOnNonCrashFailures(true)
}

func extractExecutableFromBinaryPath(binaryPath string) string {
	tokens := splitWindowsCmdLine(binaryPath)
	if len(tokens) == 0 {
		return ""
	}
	return tokens[0]
}

func readRecentServiceEventError(ctx context.Context, serviceName, displayName string) string {
	qCtx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()

	psEscape := func(v string) string {
		return strings.ReplaceAll(v, `'`, `''`)
	}
	psCmd := fmt.Sprintf(
		"$svc='%s'; $disp='%s'; Get-WinEvent -FilterHashtable @{LogName='System'; Id=7000,7001,7009,7023,7024,7031,7034; StartTime=(Get-Date).AddDays(-7)} -MaxEvents 20 -ErrorAction SilentlyContinue | Where-Object { $_.Message -like \"*$svc*\" -or $_.Message -like \"*$disp*\" } | Select-Object -First 1 -ExpandProperty Message",
		psEscape(serviceName), psEscape(displayName),
	)
	cmd := exec.CommandContext(qCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psCmd)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return msg
}

func (m *windowsServiceManager) Uninstall(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service uninstall cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	if err := stopServiceAndWait(ctx, s); err != nil {
		return err
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service %q: %w", m.serviceName, err)
	}
	return nil
}

func (m *windowsServiceManager) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service start cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		return fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	cur, err := s.Query()
	if err == nil && cur.State == svc.Running {
		return nil
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start service %q: %w", m.serviceName, err)
	}
	return nil
}

func (m *windowsServiceManager) Stop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("service stop cancelled: %w", err)
	}
	if !IsElevated() {
		return ErrElevationRequired
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService(m.serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return fmt.Errorf("open service %q: %w", m.serviceName, err)
	}
	defer s.Close()

	return stopServiceAndWait(ctx, s)
}

func stopServiceAndWait(ctx context.Context, s *mgr.Service) error {
	cur, err := s.Query()
	if err == nil && cur.State == svc.Stopped {
		return nil
	}
	status, err := s.Control(svc.Stop)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return fmt.Errorf("send stop control: %w", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for status.State != svc.Stopped {
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for Windows service to stop")
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for service stop cancelled: %w", ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
		status, err = s.Query()
		if err != nil {
			return fmt.Errorf("query service state: %w", err)
		}
	}
	return nil
}
