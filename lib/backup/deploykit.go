// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"fmt"
	"strings"
)

const defaultDeployReleaseZip = "https://github.com/Amr603241/Sync-DS/releases/latest/download/sync-ds-windows-amd64.zip"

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

// GenerateDeployScript builds a standalone Windows PowerShell onboarding script
// paired with a verified STINV1 invite token (containing zero private keys).
func GenerateDeployScript(opts DeployKitOptions) (DeployKitBundle, error) {
	parsed, err := ParseInviteToken(strings.TrimSpace(opts.InviteToken))
	if err != nil {
		return DeployKitBundle{}, err
	}

	installDir := strings.TrimSpace(opts.InstallDir)
	if installDir == "" {
		installDir = `C:\SyncDS`
	}

	homeMode := strings.ToLower(strings.TrimSpace(opts.ServiceHomeMode))
	switch homeMode {
	case "", "shared":
		homeMode = "shared"
	case "portable":
		homeMode = "portable"
	default:
		// Keep custom path
	}

	downloadURL := strings.TrimSpace(opts.DownloadURL)
	if downloadURL == "" {
		downloadURL = defaultDeployReleaseZip
	}

	var folderIDs []string
	for _, f := range parsed.Folders {
		if f.ID != "" {
			folderIDs = append(folderIDs, f.ID)
		}
	}

	psSafe := func(v string) string {
		return strings.ReplaceAll(v, `'`, `''`)
	}

	boolPS := func(v bool) string {
		if v {
			return "$true"
		}
		return "$false"
	}

	script := fmt.Sprintf(`#Requires -RunAsAdministrator
<#
.SYNOPSIS
Sync DS One-Click Multi-PC Deployment Script
Pairs this workstation with hub device %s (%s).
#>
$ErrorActionPreference = 'Stop'

$InstallDir = '%s'
$ServiceHomeMode = '%s'
$InviteToken = '%s'
$DownloadUrl = '%s'
$EnableTray = %s
$InstallService = %s
$ConfigureFirewall = %s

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
    foreach ($ruleName in @('Sync DS TCP 22000', 'Sync DS UDP 21027', 'Sync DS GUI 8384')) {
        & netsh advfirewall firewall delete rule name="$ruleName" 2>$null | Out-Null
    }
    & netsh advfirewall firewall add rule name="Sync DS TCP 22000" dir=in action=allow program="$TargetExe" protocol=TCP localport=22000 profile=any | Out-Null
    & netsh advfirewall firewall add rule name="Sync DS UDP 21027" dir=in action=allow program="$TargetExe" protocol=UDP localport=21027 profile=any | Out-Null
    & netsh advfirewall firewall add rule name="Sync DS GUI 8384" dir=in action=allow program="$TargetExe" protocol=TCP localport=8384 profile=domain,private | Out-Null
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
`,
		psSafe(parsed.Name),
		psSafe(parsed.DeviceID),
		psSafe(installDir),
		psSafe(homeMode),
		psSafe(strings.TrimSpace(opts.InviteToken)),
		psSafe(downloadURL),
		boolPS(opts.EnableTray),
		boolPS(opts.InstallService),
		boolPS(opts.ConfigureFirewall),
	)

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
