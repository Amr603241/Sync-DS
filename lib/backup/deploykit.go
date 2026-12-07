// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

const defaultDeployReleaseZip = "https://github.com/Amr603241/Sync-DS/releases/latest/download/sync-ds-windows-amd64.zip"

var allowedDeployDownloadHosts = map[string]struct{}{
	"github.com":                          {},
	"objects.githubusercontent.com":       {},
	"release-assets.githubusercontent.com": {},
	"api.github.com":                      {},
}

// DeployKitOptions configures the One-Click Multi-PC Deployment Kit script.
type DeployKitOptions struct {
	InviteToken       string `json:"inviteToken"`
	ServiceHomeMode   string `json:"serviceHomeMode,omitempty"`
	InstallDir        string `json:"installDir,omitempty"`
	EnableTray        bool   `json:"enableTray"`
	InstallService    bool   `json:"installService"`
	ConfigureFirewall bool   `json:"configureFirewall"`
	DownloadURL       string `json:"downloadUrl,omitempty"`
}

// DeployKitBundle is returned to CLI/API consumers containing the ready-to-run PowerShell script.
type DeployKitBundle struct {
	ScriptName       string   `json:"scriptName"`
	ScriptContent    string   `json:"scriptContent"`
	InviteToken      string   `json:"inviteToken"`
	SourceDeviceID   string   `json:"sourceDeviceId"`
	SourceDeviceName string   `json:"sourceDeviceName,omitempty"`
	FolderIDs        []string `json:"folderIds,omitempty"`
	ServiceHomeMode  string   `json:"serviceHomeMode"`
	InstallDir       string   `json:"installDir"`
}

func hasUnsafeScriptChars(v string) bool {
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case '"', '\'', '`', '$', ';', '&', '|', '<', '>', '\u2018', '\u2019', '\u201A', '\u201B', '\u201C', '\u201D', '\uFF07', '\uFF02':
			return true
		}
	}
	return false
}

func validateDeployWindowsPath(p string) error {
	if p == "" || hasUnsafeScriptChars(p) {
		return errors.New("path contains invalid or unsafe characters")
	}
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, `//`) || strings.Contains(p, "..") {
		return errors.New("UNC or traversal paths are not allowed")
	}
	// Require Windows drive root (e.g. C:\SyncDS)
	if len(p) < 3 || !((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return errors.New("path must be an absolute Windows drive path")
	}
	return nil
}

func validateDeployDownloadURL(raw string) error {
	if raw == "" || hasUnsafeScriptChars(raw) {
		return errors.New("downloadUrl contains invalid characters")
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil {
		return errors.New("downloadUrl must be an HTTPS URL without embedded credentials")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || host == "localhost" || net.ParseIP(host) != nil {
		return errors.New("downloadUrl must target an allowed public release host")
	}
	if _, ok := allowedDeployDownloadHosts[host]; !ok {
		return fmt.Errorf("downloadUrl host %q is not in the trusted release allowlist", host)
	}
	return nil
}

// GenerateDeployScript builds a standalone Windows PowerShell onboarding script
// paired with a verified STINV1 invite token (containing zero private keys).
func GenerateDeployScript(opts DeployKitOptions) (DeployKitBundle, error) {
	cleanToken := strings.TrimSpace(opts.InviteToken)
	parsed, err := ParseInviteToken(cleanToken)
	if err != nil {
		return DeployKitBundle{}, err
	}

	installDir := strings.TrimSpace(opts.InstallDir)
	if installDir == "" {
		installDir = `C:\SyncDS`
	}
	if err := validateDeployWindowsPath(installDir); err != nil {
		return DeployKitBundle{}, fmt.Errorf("invalid installDir: %w", err)
	}

	homeMode := strings.TrimSpace(opts.ServiceHomeMode)
	switch strings.ToLower(homeMode) {
	case "", "shared":
		homeMode = "shared"
	case "portable":
		homeMode = "portable"
	default:
		if err := validateDeployWindowsPath(homeMode); err != nil {
			return DeployKitBundle{}, fmt.Errorf("invalid serviceHomeMode: %w", err)
		}
	}

	downloadURL := strings.TrimSpace(opts.DownloadURL)
	if downloadURL == "" {
		downloadURL = defaultDeployReleaseZip
	}
	if err := validateDeployDownloadURL(downloadURL); err != nil {
		return DeployKitBundle{}, err
	}

	var folderIDs []string
	for _, f := range parsed.Folders {
		if f.ID != "" {
			folderIDs = append(folderIDs, f.ID)
		}
	}

	payloadJSON, err := json.Marshal(struct {
		InstallDir        string `json:"installDir"`
		ServiceHomeMode   string `json:"serviceHomeMode"`
		InviteToken       string `json:"inviteToken"`
		DownloadURL       string `json:"downloadUrl"`
		EnableTray        bool   `json:"enableTray"`
		InstallService    bool   `json:"installService"`
		ConfigureFirewall bool   `json:"configureFirewall"`
	}{
		InstallDir:        installDir,
		ServiceHomeMode:   homeMode,
		InviteToken:       cleanToken,
		DownloadURL:       downloadURL,
		EnableTray:        opts.EnableTray,
		InstallService:    opts.InstallService,
		ConfigureFirewall: opts.ConfigureFirewall,
	})
	if err != nil {
		return DeployKitBundle{}, err
	}
	payloadB64 := base64.StdEncoding.EncodeToString(payloadJSON)

	script := fmt.Sprintf(`#Requires -RunAsAdministrator
<#
.SYNOPSIS
Sync DS One-Click Multi-PC Deployment Script
#>
$ErrorActionPreference = 'Stop'

$DeployPayloadBase64 = '%s'
$DeployCfg = ([System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($DeployPayloadBase64)) | ConvertFrom-Json)

$InstallDir = [string]$DeployCfg.installDir
$ServiceHomeMode = [string]$DeployCfg.serviceHomeMode
$InviteToken = [string]$DeployCfg.inviteToken
$DownloadUrl = [string]$DeployCfg.downloadUrl
$EnableTray = [bool]$DeployCfg.enableTray
$InstallService = [bool]$DeployCfg.installService
$ConfigureFirewall = [bool]$DeployCfg.configureFirewall

Write-Host '==> Preparing Sync DS installation directory...' -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$TargetExe = Join-Path $InstallDir 'sync-ds.exe'

$LocalExe = Join-Path $PSScriptRoot 'sync-ds.exe'
if (Test-Path $LocalExe) {
    if ($LocalExe -ne $TargetExe) {
        Copy-Item -Force $LocalExe $TargetExe
    }
} elseif (-not (Test-Path $TargetExe)) {
    Write-Host "==> Downloading Sync DS binary from $DownloadUrl ..." -ForegroundColor Cyan
    $TmpZip = Join-Path $env:TEMP ('syncds-deploy-' + [Guid]::NewGuid().ToString('N') + '.zip')
    $TmpExtract = Join-Path $env:TEMP ('syncds-extract-' + [Guid]::NewGuid().ToString('N'))
    Invoke-WebRequest -Uri $DownloadUrl -OutFile $TmpZip -UseBasicParsing
    Expand-Archive -Path $TmpZip -DestinationPath $TmpExtract -Force
    $FoundExe = Get-ChildItem -Path $TmpExtract -Filter 'sync-ds.exe' -Recurse | Select-Object -First 1
    if (-not $FoundExe) { throw 'sync-ds.exe not found inside downloaded release archive.' }
    Copy-Item -Force $FoundExe.FullName $TargetExe
    Remove-Item -Force $TmpZip -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $TmpExtract -ErrorAction SilentlyContinue
}

if ($ServiceHomeMode -eq 'portable') {
    $DataDir = $InstallDir
    Set-Content -Path (Join-Path $InstallDir '.syncds-portable') -Value '1' -Encoding ASCII -Force
} elseif ($ServiceHomeMode -eq 'shared') {
    $DataDir = Join-Path $env:ProgramData 'SyncDS'
} else {
    $DataDir = $ServiceHomeMode
}

New-Item -ItemType Directory -Force -Path $DataDir | Out-Null
# Grant NT AUTHORITY\SYSTEM (*S-1-5-18) and BUILTIN\Administrators (*S-1-5-32-544) full inherited permissions
& icacls $DataDir /grant "*S-1-5-18:(OI)(CI)F" /grant "*S-1-5-32-544:(OI)(CI)F" /T /C /Q | Out-Null

$CfgFile = Join-Path $DataDir 'config.xml'
if (-not (Test-Path $CfgFile)) {
    Write-Host '==> Generating initial Sync DS device identity and config...' -ForegroundColor Cyan
    & $TargetExe "--home=$DataDir" generate | Out-Null
}

if ($ConfigureFirewall) {
    Write-Host '==> Configuring Windows Firewall rules for Sync DS...' -ForegroundColor Cyan
    foreach ($ruleName in @('Sync DS TCP 22000', 'Sync DS UDP 22000', 'Sync DS UDP 21027', 'Sync DS GUI 8384', 'SyncDS Sync TCP (22000)', 'SyncDS QUIC UDP (22000)', 'SyncDS Local Discovery (21027)', 'SyncDS Web GUI (8384)')) {
        & netsh advfirewall firewall delete rule name="$ruleName" 2>$null | Out-Null
    }
    Get-NetFirewallApplicationFilter -ErrorAction SilentlyContinue | ForEach-Object {
        $prog = [string]$_.Program
        if ($prog -and $prog.ToLowerInvariant() -eq $TargetExe.ToLowerInvariant()) {
            $r = $_ | Get-NetFirewallRule -ErrorAction SilentlyContinue
            if ($r -and $r.Action -eq 'Block') { $r | Remove-NetFirewallRule -ErrorAction SilentlyContinue }
        }
    }
    & netsh advfirewall firewall add rule name="SyncDS Sync TCP (22000)" dir=in action=allow program="$TargetExe" protocol=TCP localport=22000 profile=any | Out-Null
    & netsh advfirewall firewall add rule name="SyncDS QUIC UDP (22000)" dir=in action=allow program="$TargetExe" protocol=UDP localport=22000 profile=any | Out-Null
    & netsh advfirewall firewall add rule name="SyncDS Local Discovery (21027)" dir=in action=allow program="$TargetExe" protocol=UDP localport=21027 profile=any | Out-Null
    & netsh advfirewall firewall add rule name="SyncDS Web GUI (8384)" dir=in action=allow program="$TargetExe" protocol=TCP localport=8384 profile=domain,private | Out-Null
}

if ($InstallService) {
    Write-Host '==> Installing/repairing and starting SyncDS Windows Service...' -ForegroundColor Cyan
    & $TargetExe "--home=$DataDir" service repair "--service-home=$ServiceHomeMode" --start
    if ($LASTEXITCODE -ne 0) { throw "Failed to install/start SyncDS Windows Service (exit $LASTEXITCODE)." }
}

if ($EnableTray) {
    Write-Host '==> Enabling Sync DS System Tray icon at Windows login...' -ForegroundColor Cyan
    $RunKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
    if (-not (Test-Path $RunKey)) { New-Item -Path $RunKey -Force | Out-Null }
    Set-ItemProperty -Path $RunKey -Name 'SyncDSTray' -Value ('"' + $TargetExe + '" tray "--home=' + $DataDir + '"')
    Start-Process -FilePath $TargetExe -ArgumentList @('tray', "--home=$DataDir") -WindowStyle Hidden
}

Write-Host '==> Waiting for Sync DS GUI API readiness and pairing with hub device...' -ForegroundColor Cyan
[xml]$cfgXml = Get-Content $CfgFile
$ApiKey = $cfgXml.configuration.gui.apikey
$GuiAddr = $cfgXml.configuration.gui.address
if ([string]::IsNullOrWhiteSpace($GuiAddr)) { $GuiAddr = '127.0.0.1:8384' }
$Scheme = if ($cfgXml.configuration.gui.tls -eq 'true') { 'https' } else { 'http' }
$BaseUrl = "${Scheme}://${GuiAddr}"
$Headers = @{ 'X-API-Key' = $ApiKey; 'Content-Type' = 'application/json' }

$ready = $false
for ($i = 0; $i -lt 30; $i++) {
    try {
        Invoke-RestMethod -Uri "$BaseUrl/rest/noauth/health" -TimeoutSec 2 | Out-Null
        $ready = $true
        break
    } catch {
        Start-Sleep -Milliseconds 500
    }
}
if (-not $ready) { throw "Sync DS did not become healthy at $BaseUrl within 15s." }

$parsed = Invoke-RestMethod -Uri "$BaseUrl/rest/system/invite/parse" -Headers $Headers -Method Post -Body (@{ token = $InviteToken } | ConvertTo-Json -Compress)
$existing = Invoke-RestMethod -Uri "$BaseUrl/rest/config/devices" -Headers $Headers -Method Get
$alreadyPaired = $false
foreach ($d in $existing) {
    if ($d.deviceID -eq $parsed.deviceId) { $alreadyPaired = $true; break }
}
if (-not $alreadyPaired) {
    $newDev = @{
        deviceID  = $parsed.deviceId
        name      = if ($parsed.name) { $parsed.name } else { 'Sync DS Hub' }
        addresses = if ($parsed.addresses -and $parsed.addresses.Count -gt 0) { $parsed.addresses } else { @('dynamic') }
        autoAcceptFolders = $true
    } | ConvertTo-Json -Depth 4
    Invoke-RestMethod -Uri "$BaseUrl/rest/config/devices" -Headers $Headers -Method Post -Body $newDev | Out-Null
    Write-Host ("Paired successfully with hub device: " + $parsed.deviceId) -ForegroundColor Green
} else {
    Write-Host ("Hub device already configured: " + $parsed.deviceId) -ForegroundColor Yellow
}

Write-Host "Sync DS deployment completed! Open: $BaseUrl" -ForegroundColor Green
`, payloadB64)

	return DeployKitBundle{
		ScriptName:       "SyncDS-Deploy.ps1",
		ScriptContent:    "\xef\xbb\xbf" + script, // UTF-8 BOM for Windows PowerShell 5.1 safety
		InviteToken:      strings.TrimSpace(opts.InviteToken),
		SourceDeviceID:   parsed.DeviceID,
		SourceDeviceName: parsed.Name,
		FolderIDs:        folderIDs,
		ServiceHomeMode:  homeMode,
		InstallDir:       installDir,
	}, nil
}
