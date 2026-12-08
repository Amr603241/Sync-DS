<#
.SYNOPSIS
Builds, ECDSA-signs, hashes, and publishes Sync DS multi-platform releases to GitHub.

.EXAMPLE
.\script\publish_release.ps1 -Version v3.0.0-ds.1 -KeyPath C:\Keys\syncds-signing.pem
.\script\publish_release.ps1 -Version v3.0.0-ds.1 -DryRun
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Version,

    [string]$KeyPath = "",

    [string]$Repo = "Amr603241/Sync-DS",

    [switch]$SkipTests,

    [switch]$DryRun
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Assert-LastExitCode([string]$Step) {
    if ($LASTEXITCODE -ne 0) {
        throw "Step '$Step' failed with exit code $LASTEXITCODE"
    }
}

$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $repoRoot

$stagingDir = Join-Path $repoRoot "dist-release"
$tempKeyFile = $null
$setupPayloadPath = Join-Path $repoRoot "cmd\sync-ds-setup\payload.zip"

try {
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        if (Test-Path "C:\Program Files\Go\bin\go.exe") {
            $env:PATH = "C:\Program Files\Go\bin;" + $env:PATH
        } else {
            throw "Go toolchain not found in PATH."
        }
    }
    if (-not $DryRun -and -not (Get-Command gh -ErrorAction SilentlyContinue)) {
        throw "GitHub CLI (gh) is required when not running in -DryRun mode."
    }

    Write-Host "==> Embedding GUI assets..." -ForegroundColor Cyan
    go run build.go assets
    Assert-LastExitCode "build.go assets"

    Write-Host "==> Running go vet..." -ForegroundColor Cyan
    go vet ./...
    Assert-LastExitCode "go vet"

    if (-not $SkipTests) {
        Write-Host "==> Running Sync DS verification test suites..." -ForegroundColor Cyan
        go test -count=1 ./lib/build/... ./lib/upgrade/... ./lib/backup/... ./lib/conflicts/... ./lib/diagnostics/... ./lib/stats/... ./lib/config/... ./lib/osutil/... ./lib/tray/... ./lib/installer/... ./lib/security/... ./lib/alerts/... ./lib/api/... ./cmd/syncthing/... ./cmd/sync-ds-setup/...
        Assert-LastExitCode "go test"
    }

    if ($DryRun) {
        Write-Host "==> DryRun mode complete. Verified assets, vet, and tests for version $Version." -ForegroundColor Green
        return
    }

    if (-not [string]::IsNullOrWhiteSpace($KeyPath)) {
        if (-not (Test-Path $KeyPath)) {
            throw "Signing key file not found: $KeyPath"
        }
        $resolvedKey = (Resolve-Path $KeyPath).Path
    } elseif (-not [string]::IsNullOrWhiteSpace($env:SYNC_DS_SIGNING_KEY)) {
        $tempKeyFile = Join-Path ([System.IO.Path]::GetTempPath()) ("syncds-sign-" + [Guid]::NewGuid().ToString("N") + ".pem")
        [System.IO.File]::WriteAllText($tempKeyFile, $env:SYNC_DS_SIGNING_KEY.Trim() + "`n", [System.Text.UTF8Encoding]::new($false))
        $resolvedKey = $tempKeyFile
    } elseif (Test-Path (Join-Path $env:USERPROFILE ".syncds-signing-key.pem")) {
        $resolvedKey = (Resolve-Path (Join-Path $env:USERPROFILE ".syncds-signing-key.pem")).Path
        Write-Host "==> Using local Sync DS signing key: $resolvedKey" -ForegroundColor Cyan
    } else {
        throw "Provide -KeyPath, set SYNC_DS_SIGNING_KEY, or place key at $env:USERPROFILE\.syncds-signing-key.pem."
    }

    if (Test-Path $stagingDir) {
        Remove-Item -Recurse -Force $stagingDir
    }
    New-Item -ItemType Directory -Force -Path $stagingDir | Out-Null

    $targets = @(
        @{ GoOS = "windows"; GoArch = "amd64"; Cmd = "zip" },
        @{ GoOS = "windows"; GoArch = "arm64"; Cmd = "zip" },
        @{ GoOS = "linux";   GoArch = "amd64"; Cmd = "tar" },
        @{ GoOS = "linux";   GoArch = "arm64"; Cmd = "tar" },
        @{ GoOS = "darwin";  GoArch = "arm64"; Cmd = "tar" }
    )

    $archives = @()
    foreach ($t in $targets) {
        Write-Host "==> Building $($t.GoOS)/$($t.GoArch) ($($t.Cmd))..." -ForegroundColor Cyan
        $outLines = go run build.go -goos $t.GoOS -goarch $t.GoArch -version $Version $t.Cmd sync-ds
        Assert-LastExitCode "build $($t.GoOS)/$($t.GoArch)"
        $archiveName = ($outLines | Select-Object -Last 1).Trim()
        if (-not (Test-Path $archiveName)) {
            throw "Expected archive not produced: $archiveName"
        }
        $destPath = Join-Path $stagingDir (Split-Path $archiveName -Leaf)
        Move-Item -Force $archiveName $destPath
        Write-Host "==> Signing $(Split-Path $destPath -Leaf)..." -ForegroundColor Cyan
        go run -tags tools ./script/signrelease.go $destPath $resolvedKey
        Assert-LastExitCode "sign $archiveName"
        $archives += $destPath
    }

    $winAmd64Archive = $archives | Where-Object { (Split-Path $_ -Leaf) -like "sync-ds-windows-amd64-*.zip" } | Select-Object -First 1
    if ($winAmd64Archive) {
        Write-Host "==> Building standalone sync-ds-setup-windows-amd64-$Version.exe..." -ForegroundColor Cyan
        Copy-Item -Force $winAmd64Archive $setupPayloadPath
        $setupOut = Join-Path $stagingDir "sync-ds-setup-windows-amd64-$Version.exe"
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        $env:CGO_ENABLED = "0"
        go build -tags embedpayload -ldflags "-s -w -H windowsgui -X main.setupVersion=$Version" -o $setupOut ./cmd/sync-ds-setup
        Assert-LastExitCode "build sync-ds-setup-windows-amd64"
        Remove-Item env:GOOS, env:GOARCH, env:CGO_ENABLED -ErrorAction SilentlyContinue
        Remove-Item -Force $setupPayloadPath -ErrorAction SilentlyContinue

        Write-Host "==> Signing $(Split-Path $setupOut -Leaf)..." -ForegroundColor Cyan
        go run -tags tools ./script/signrelease.go $setupOut $resolvedKey
        Assert-LastExitCode "sign sync-ds-setup"
        $archives += $setupOut
        if (Test-Path "$setupOut.asc") {
            $archives += "$setupOut.asc"
        }
    }

    Write-Host "==> Generating SHA256SUMS (UTF-8 LF)..." -ForegroundColor Cyan
    $sumLines = foreach ($a in $archives) {
        $hash = (Get-FileHash -Path $a -Algorithm SHA256).Hash.ToLowerInvariant()
        "$hash  $(Split-Path $a -Leaf)"
    }
    $sumsPath = Join-Path $stagingDir "SHA256SUMS"
    [System.IO.File]::WriteAllText($sumsPath, ($sumLines -join "`n") + "`n", [System.Text.UTF8Encoding]::new($false))

    Write-Host "==> Signing SHA256SUMS..." -ForegroundColor Cyan
    go run -tags tools ./script/signrelease.go $sumsPath $resolvedKey
    Assert-LastExitCode "sign SHA256SUMS"
    $releaseFiles = $archives + $sumsPath
    if (Test-Path "$sumsPath.asc") {
        $releaseFiles += "$sumsPath.asc"
    }
    $prevErrPref = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    gh release view $Version -R $Repo 2>$null | Out-Null
    $exists = ($LASTEXITCODE -eq 0)
    $ErrorActionPreference = $prevErrPref

    if ($exists) {
        Write-Host "==> Updating existing GitHub Release $Version..." -ForegroundColor Cyan
        gh release upload $Version -R $Repo --clobber @releaseFiles
        Assert-LastExitCode "gh release upload"
    } else {
        Write-Host "==> Publishing new GitHub Release $Version..." -ForegroundColor Cyan
        gh release create $Version -R $Repo --title "Sync DS $Version" --generate-notes @releaseFiles
        Assert-LastExitCode "gh release create"
    }

    Write-Host "==> Rebuilding local host sync-ds.exe..." -ForegroundColor Cyan
    go run build.go build sync-ds
    Assert-LastExitCode "rebuild local sync-ds.exe"

    Write-Host "Release $Version published successfully to https://github.com/$Repo/releases/tag/$Version" -ForegroundColor Green
} finally {
    if (Test-Path $setupPayloadPath) {
        Remove-Item -Force $setupPayloadPath -ErrorAction SilentlyContinue
    }
    if ($tempKeyFile -and (Test-Path $tempKeyFile)) {
        Remove-Item -Force $tempKeyFile -ErrorAction SilentlyContinue
    }
    if (Test-Path $stagingDir) {
        Remove-Item -Recurse -Force $stagingDir -ErrorAction SilentlyContinue
    }
    Pop-Location
}
