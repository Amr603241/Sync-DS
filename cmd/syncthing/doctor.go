// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/build"
	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/diagnostics"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/protocol"
)

type doctorCmd struct {
	JSON bool `help:"Output the diagnostic report as JSON"`
}

type doctorStatus string

const (
	doctorPass doctorStatus = "pass"
	doctorWarn doctorStatus = "warn"
	doctorFail doctorStatus = "fail"
)

type doctorCheck struct {
	ID      string       `json:"id"`
	Title   string       `json:"title"`
	Status  doctorStatus `json:"status"`
	Summary string       `json:"summary"`
	Detail  string       `json:"detail,omitempty"`
}

type doctorSummary struct {
	Total int `json:"total"`
	Pass  int `json:"pass"`
	Warn  int `json:"warn"`
	Fail  int `json:"fail"`
}

type doctorReport struct {
	Product   string        `json:"product"`
	Version   string        `json:"version"`
	ConfigDir string        `json:"configDir"`
	DataDir   string        `json:"dataDir"`
	Checks    []doctorCheck `json:"checks"`
	Summary   doctorSummary `json:"summary"`
}

func (c *doctorCmd) Run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	report := runDoctorDiagnostics(ctx)

	if c.JSON {
		bs, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(bs))
	} else {
		printDoctorText(report)
	}

	if report.Summary.Fail > 0 {
		return fmt.Errorf("%d diagnostic check(s) failed", report.Summary.Fail)
	}
	return nil
}

func runDoctorDiagnostics(ctx context.Context) doctorReport {
	report := doctorReport{
		Product:   "Sync DS",
		Version:   build.LongVersion,
		ConfigDir: locations.GetBaseDir(locations.ConfigBaseDir),
		DataDir:   locations.GetBaseDir(locations.DataBaseDir),
	}

	identityCheck, cfg := checkIdentityAndConfig()
	report.Checks = append(report.Checks, identityCheck)
	report.Checks = append(report.Checks, checkPortsAndListeners(cfg))
	report.Checks = append(report.Checks, checkFirewallRules(ctx))
	report.Checks = append(report.Checks, checkServiceAndAutoStart(ctx))
	report.Checks = append(report.Checks, checkFoldersDiskSpace(cfg)...)

	for _, chk := range report.Checks {
		report.Summary.Total++
		switch chk.Status {
		case doctorPass:
			report.Summary.Pass++
		case doctorWarn:
			report.Summary.Warn++
		case doctorFail:
			report.Summary.Fail++
		}
	}
	return report
}

func checkIdentityAndConfig() (doctorCheck, config.Wrapper) {
	certFile := locations.Get(locations.CertFile)
	keyFile := locations.Get(locations.KeyFile)
	cfgFile := locations.Get(locations.ConfigFile)

	certMissing := false
	if _, err := os.Stat(certFile); os.IsNotExist(err) {
		certMissing = true
	}
	if _, err := os.Stat(keyFile); os.IsNotExist(err) {
		certMissing = true
	}

	var cfgMissing bool
	if _, err := os.Stat(cfgFile); os.IsNotExist(err) {
		cfgMissing = true
	}

	if certMissing && cfgMissing {
		return doctorCheck{
			ID:      "identity_config",
			Title:   "Identity & Configuration",
			Status:  doctorWarn,
			Summary: "Not initialized yet in active configuration directory",
			Detail:  fmt.Sprintf("Run Sync DS once or 'sync-ds generate' to initialize %s", reportPathOrPlaceholder(cfgFile)),
		}, nil
	}

	var myID protocol.DeviceID
	if !certMissing {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return doctorCheck{
				ID:      "identity_config",
				Title:   "Identity & Configuration",
				Status:  doctorFail,
				Summary: "Failed to load device certificate/key pair",
				Detail:  err.Error(),
			}, nil
		}
		if len(cert.Certificate) > 0 {
			myID = protocol.NewDeviceID(cert.Certificate[0])
		}
	}

	if cfgMissing {
		return doctorCheck{
			ID:      "identity_config",
			Title:   "Identity & Configuration",
			Status:  doctorWarn,
			Summary: fmt.Sprintf("Device certificate valid (%s), config.xml missing", myID.Short()),
			Detail:  cfgFile,
		}, nil
	}

	cfg, _, err := config.Load(cfgFile, myID, events.NoopLogger)
	if err != nil {
		return doctorCheck{
			ID:      "identity_config",
			Title:   "Identity & Configuration",
			Status:  doctorFail,
			Summary: "Configuration file failed validation",
			Detail:  err.Error(),
		}, nil
	}

	raw := cfg.RawCopy()
	return doctorCheck{
		ID:      "identity_config",
		Title:   "Identity & Configuration",
		Status:  doctorPass,
		Summary: fmt.Sprintf("Valid identity %s (%d folders, %d devices)", myID.Short(), len(raw.Folders), len(raw.Devices)),
		Detail:  cfgFile,
	}, cfg
}

func checkPortsAndListeners(cfg config.Wrapper) doctorCheck {
	guiPort := "8384"
	syncPorts := []string{"22000"}
	localAnnouncePort := "21027"

	if cfg != nil {
		guiAddr := cfg.GUI().Address()
		if _, p, err := net.SplitHostPort(guiAddr); err == nil && p != "" {
			guiPort = p
		}
		rawOpts := cfg.Options()
		var parsedSync []string
		for _, rawAddr := range rawOpts.RawListenAddresses {
			if rawAddr == "default" {
				parsedSync = append(parsedSync, "22000")
				continue
			}
			if u, err := url.Parse(rawAddr); err == nil && u.Port() != "" {
				parsedSync = append(parsedSync, u.Port())
			}
		}
		if len(parsedSync) > 0 {
			syncPorts = parsedSync
		}
		if rawOpts.LocalAnnPort > 0 {
			localAnnouncePort = strconv.Itoa(rawOpts.LocalAnnPort)
		}
	}

	var details []string
	var busyCount int

	guiStatus, guiBusy := probeTCPPort(guiPort)
	if guiBusy {
		busyCount++
	}
	details = append(details, fmt.Sprintf("GUI %s (%s)", guiPort, guiStatus))

	seen := map[string]bool{}
	for _, p := range syncPorts {
		if seen[p] {
			continue
		}
		seen[p] = true
		st, busy := probeTCPPort(p)
		if busy {
			busyCount++
		}
		details = append(details, fmt.Sprintf("Sync %s (%s)", p, st))
	}

	udpStatus, udpBusy := probeUDPPort(localAnnouncePort)
	if udpBusy {
		busyCount++
	}
	details = append(details, fmt.Sprintf("Discovery UDP %s (%s)", localAnnouncePort, udpStatus))

	if busyCount > 0 {
		var targets []diagnostics.PortTarget
		if p, err := strconv.Atoi(guiPort); err == nil {
			targets = append(targets, diagnostics.PortTarget{Port: p, Role: "gui", Protocol: "tcp"})
		}
		for pStr := range seen {
			if p, err := strconv.Atoi(pStr); err == nil {
				targets = append(targets, diagnostics.PortTarget{Port: p, Role: "sync", Protocol: "tcp"})
			}
		}
		portRep := diagnostics.DiagnosePorts(context.Background(), os.Getpid(), targets)
		for _, diag := range portRep.Ports {
			if diag.ConflictDetail != "" {
				details = append(details, fmt.Sprintf("%s %d conflict: %s (suggested: %d)", strings.ToUpper(diag.Role), diag.Port, diag.ConflictDetail, diag.SuggestedPort))
			}
		}
	}

	status := doctorPass
	summary := "Core Sync DS ports inspected"
	if busyCount > 0 {
		status = doctorWarn
		summary = fmt.Sprintf("%d port(s) unavailable for binding or held without loopback listener", busyCount)
	}
	return doctorCheck{
		ID:      "ports_listeners",
		Title:   "Network Ports",
		Status:  status,
		Summary: summary,
		Detail:  strings.Join(details, "; "),
	}
}

func probeTCPPort(port string) (string, bool) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 150*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return "active/listening", false
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err == nil {
		_ = ln.Close()
		return "available", false
	}
	return "in use or restricted", true
}

func probeUDPPort(port string) (string, bool) {
	pc, err := net.ListenPacket("udp4", ":"+port)
	if err == nil {
		_ = pc.Close()
		return "available", false
	}
	return "bound or in use", false
}

func checkServiceAndAutoStart(ctx context.Context) doctorCheck {
	svcMgr := osutil.DefaultServiceManager(osutil.DefaultServiceName)
	svcSt, svcErr := svcMgr.Status(ctx)

	autoMgr := osutil.DefaultAutoStartManager("SyncDS")
	autoSt, autoErr := autoMgr.Status(ctx)

	var parts []string
	if svcErr == nil {
		svcName := svcSt.ServiceName
		if svcName == "" {
			svcName = osutil.DefaultServiceName
		}
		if svcSt.Supported {
			if svcSt.Installed {
				state := "stopped"
				if svcSt.Running {
					state = "running"
				}
				parts = append(parts, fmt.Sprintf("Windows Service '%s': installed (%s)", svcName, state))
			} else {
				parts = append(parts, fmt.Sprintf("Windows Service '%s': not installed", svcName))
			}
		} else {
			parts = append(parts, "Windows Service: not applicable on this OS")
		}
	}
	if autoErr == nil && autoSt.Supported {
		state := "disabled"
		if autoSt.Enabled {
			state = "enabled"
		}
		parts = append(parts, fmt.Sprintf("AutoStart (%s): %s", autoSt.Scope, state))
	}

	return doctorCheck{
		ID:      "service_autostart",
		Title:   "Background Service & AutoStart",
		Status:  doctorPass,
		Summary: strings.Join(parts, " | "),
	}
}

func checkFoldersDiskSpace(cfg config.Wrapper) []doctorCheck {
	if cfg == nil {
		return []doctorCheck{{
			ID:      "folder_disk_space",
			Title:   "Folders & Disk Space",
			Status:  doctorPass,
			Summary: "No configured folders to inspect yet",
		}}
	}

	folders := cfg.Folders()
	if len(folders) == 0 {
		return []doctorCheck{{
			ID:      "folder_disk_space",
			Title:   "Folders & Disk Space",
			Status:  doctorPass,
			Summary: "0 folders configured",
		}}
	}

	var checks []doctorCheck
	for _, f := range folders {
		label := f.Label
		if label == "" {
			label = f.ID
		}
		folderFS := f.Filesystem()
		if _, err := folderFS.Stat("."); err != nil {
			checks = append(checks, doctorCheck{
				ID:      "folder_" + f.ID,
				Title:   "Folder: " + label,
				Status:  doctorWarn,
				Summary: "Folder path not accessible",
				Detail:  fmt.Sprintf("%s (%v)", f.Path, err),
			})
			continue
		}

		usage, err := folderFS.Usage(".")
		if err != nil {
			checks = append(checks, doctorCheck{
				ID:      "folder_" + f.ID,
				Title:   "Folder: " + label,
				Status:  doctorPass,
				Summary: "Folder path accessible (free space unavailable on filesystem)",
				Detail:  f.Path,
			})
			continue
		}

		spaceErr := f.CheckAvailableSpace(0)
		freeGiB := float64(usage.Free) / (1024 * 1024 * 1024)
		totalGiB := float64(usage.Total) / (1024 * 1024 * 1024)
		detail := fmt.Sprintf("%s — %.2f GiB free / %.2f GiB total (minDiskFree: %s)", f.Path, freeGiB, totalGiB, f.MinDiskFree.String())
		if spaceErr != nil {
			checks = append(checks, doctorCheck{
				ID:      "folder_" + f.ID,
				Title:   "Folder: " + label,
				Status:  doctorFail,
				Summary: "Available disk space is below minDiskFree threshold",
				Detail:  detail,
			})
			continue
		}

		checks = append(checks, doctorCheck{
			ID:      "folder_" + f.ID,
			Title:   "Folder: " + label,
			Status:  doctorPass,
			Summary: fmt.Sprintf("%.2f GiB free", freeGiB),
			Detail:  detail,
		})
	}
	return checks
}

func printDoctorText(r doctorReport) {
	fmt.Printf("Sync DS Doctor (%s)\n", r.Version)
	fmt.Printf("Config Dir: %s\n", r.ConfigDir)
	fmt.Printf("Data Dir:   %s\n\n", r.DataDir)
	for _, chk := range r.Checks {
		tag := "[OK]"
		switch chk.Status {
		case doctorWarn:
			tag = "[WARN]"
		case doctorFail:
			tag = "[FAIL]"
		}
		fmt.Printf("%-6s %s: %s\n", tag, chk.Title, chk.Summary)
		if chk.Detail != "" {
			fmt.Printf("       %s\n", chk.Detail)
		}
	}
	fmt.Printf("\nSummary: %d total (%d pass, %d warn, %d fail)\n", r.Summary.Total, r.Summary.Pass, r.Summary.Warn, r.Summary.Fail)
}

func reportPathOrPlaceholder(p string) string {
	if p == "" {
		return "config directory"
	}
	return p
}
