# Sync DS v6.0.0-ds.1 — Comprehensive Redesign & Architecture Plan

> **Status:** Proposed for User Approval (No source code modified yet)  
> **Baseline:** `v5.2.0-ds.1` (`main`)  
> **Target Release:** `v6.0.0-ds.1`

---

## Global Constraints & Engineering Standards

- **Backend:** Go 1.27 (`go vet ./...` across `windows/amd64`, `linux/amd64`, `darwin/arm64`; `go test -count=1 ./...`; strict TDD for every backend change).
- **Frontend:** AngularJS + Vanilla CSS Design Tokens 3.0 (`Light`, `Dark Slate`, `Black OLED`), `100%` EN/AR (`RTL`) parity, zero text overflow across `1440x900`, `1024x768`, `390x844`, and `375x812` (`Total issues detected = 0` in Headless Chrome CDP DOM audit).
- **Security:** Keep `Admin` vs `Viewer` RBAC enforcement, `Vault Guard` PIN protection, symlink/path-traversal guards, and `rel="noopener noreferrer"` on all external links.
- **No Unnecessary Churn:** Preserve existing REST endpoints and config XML/JSON compatibility while introducing cleaner v6 workspace views and unified endpoints.

---

## Pillar 1: Auto-Upgrade & Release Checker Fix (Root Cause & Resolution)

### 1.1 Root-Cause Findings (Verified in Code)
1. **Unused `shaVerified` Flag in `lib/upgrade/upgrade_supported.go`:**
   - `upgradeTo` fetches `SHA256SUMS` from the release assets, verifies the downloaded archive with `subtle.ConstantTimeCompare`, sets `shaVerified = true`, and passes it to `verifyUpgrade(archiveName, tempName, sig, shaVerified)`.
   - However, `verifyUpgrade` (`lib/upgrade/upgrade_supported.go:818-825`) ignores `shaVerified` and unconditionally returns `missing cryptographic release signature (release.sig)` whenever `sig == nil`.
2. **GitHub Actions Billing Lock & Missing Local Private Key:**
   - `SYNC_DS_SIGNING_KEY` is stored in GitHub Secrets, but GitHub Actions (`Release Sync DS` run `48006353647`) is blocked (`account is locked due to a billing issue`), and no local `.pem` private key exists in the workspace for `script/publish_release.ps1`.
3. **Major Version (`v6.0.0-ds.1`) & Prerelease Tag Behavior:**
   - `CompareVersions` (`lib/upgrade/upgrade_common.go:115`) returns `MajorNewer` when comparing `v6.0.0-ds.1` against `v5.x`, which suppresses unattended auto-upgrades and routes the GUI to `majorUpgradeModalView`.
   - `versionParts` parses `-ds.1` as prerelease metadata (`["ds", 1]`); while `isLikelyPrereleaseTag` correctly ignores `-ds.N`, `SelectLatestRelease` and the GUI version badge must handle `-ds.N` suffixes consistently.

### 1.2 Engineering Fix (TDD)
- **Task 1.1 (`lib/upgrade/upgrade_supported.go` + `lib/upgrade/upgrade_test.go`):**
  - Update `verifyUpgrade(archiveName, tempName string, sig []byte, shaVerified bool)`:
    - If `sig != nil`: always enforce `signature.Verify(SigningKey, sig, mr)` (tampered signature must still fail even if `shaVerified == true`).
    - If `sig == nil`: allow upgrade **only when** `shaVerified == true` (verified via `SHA256SUMS` over TLS from the allowlisted `github.com/Amr603241/Sync-DS` / `api.github.com` hosts); otherwise return `missing cryptographic release signature (release.sig)`.
  - Add unit tests in `lib/upgrade/upgrade_test.go` covering all 4 combinations (`valid sig`, `bad sig + shaVerified`, `nil sig + shaVerified`, `nil sig + !shaVerified`).
- **Task 1.2 (Dedicated Sync DS Signing Keypair + `script/publish_release.ps1`):**
  - Generate a new Sync DS ECDSA keypair via `stsigtool`, embed the public key in `lib/upgrade/signingkey.pem`, and store the private key safely outside git (`%USERPROFILE%\.syncds-signing-key.pem`) with `script/publish_release.ps1` auto-detecting it if `-KeyPath` / `SYNC_DS_SIGNING_KEY` is omitted.
- **Task 1.3 (1-Click In-App Auto-Update & Windows Service Restart):**
  - Enhance `GET /rest/system/upgrade` & `POST /rest/system/upgrade` (`lib/api/api.go`) + `cmd/syncthing/main.go` monitor/service restart (`svcutil.ExitUpgrade`) so the new v6 top bar & Settings/About update card shows release notes, download/verification state, and performs 1-click upgrade + automatic Windows restart/reconnect polling.

---

## Pillar 2: Brand-New Workspace Architecture & 6 Modern Pages

### 2.1 App Shell & Design System (`Design Tokens 3.0`)
- Replace the cramped Bootstrap 3 single-page container stack in `gui/default/index.html` with a **Multi-Section Modern App Shell** inspired by **Linear / Raycast / Tailscale**:
  - **Persistent Collapsible Sidebar** (desktop) + **Bottom/Drawer Nav** (mobile `375px`), with RTL-aware logical CSS (`margin-inline`, `padding-inline`, `inset-inline`).
  - **Slim Top Command Bar:** Current device pill, live connection/sync indicator, `Ctrl+K` quick command trigger, theme switcher (`Light` / `Dark Slate` / `Black OLED`), language toggle (`AR` / `EN`), and Quick Lock / Admin role badge.
  - **Typography & Overflow Discipline:** Clean hierarchy (`14px` base, tabular numbers `.st-tabular`, `.st-ltr-value` for paths/IDs/IPs, `Zero Text Overflow` with ellipsis + tooltips).

### 2.2 The 6 Dedicated Workspace Pages
1. **Dashboard (`#view-dashboard`):**
   - 4 high-signal KPI cards (Synced Data, Active Peers, Folder Health, Current Throughput).
   - Live Connection & NAT/QUIC status strip + Live File Transfer Stream + Sync Health Score.
2. **Folders Workspace (`#view-folders`):**
   - Instant search + status filter chips + **Grid / Table View** toggle.
   - Clean, uncluttered folder cards: path, size, progress bar, and **at most 3 primary actions** (`Pause/Resume`, `Rescan`, `Open/Browse`) with a `...` overflow menu for `Edit`, `Versions`, `Archive Old`, `Remove` (eliminating button crowding).
3. **Devices & Live Topology (`#view-devices`):**
   - Unified interactive SVG/Canvas Live Topology Map + clean device cards showing transport badge (`LAN` / `QUIC` / `WAN` / `Relay`), RTT latency, 1-click **Speed Test**, **Route Upgrade**, and **Unified Instant Pair** button.
4. **Security, Vault & Backups (`#view-security`):**
   - Dedicated workspace for Quick Lock & Admin/Viewer PINs, **Sensitive Folder Vault Guard** status, **Auto-Backup Scheduler** + `.stbackup` Dry-Run preview & restore, and searchable/exportable **SHA-256 Audit Trail**.
5. **Network & Storage Lab (`#view-lab`):**
   - Full-page diagnostics hub combining Storage Throughput Benchmark (`NVMe/SSD/HDD`), P2P Speed Test, Port/Firewall Doctor, Activity Log, Remote Alerts (Telegram/Email/Webhook), and Daily/Weekly Fleet Digest.
6. **Unified Settings Page (`#view-settings`):**
   - Migrates the cramped `#settings` modal into a full-page settings workspace with left-hand category navigation (`General`, `Connections & Turbo`, `GUI & Themes`, `Alerts & Digest`, `Backup & Export`, `Updates & About`).

---

## Pillar 3: Zero-Friction Connectivity & Instant Pairing

- **Unified Instant Pair (`gui/default/syncthing/syncds/pairingModalView.html` + `lib/api/api_pairing.go`):**
  - Single streamlined modal/drawer with 3 tabs:
    1. **6-Digit PIN (`LAN + WAN Relay`):** Zero IP/Device-ID typing; automatic relay fallback + background peer exchange.
    2. **1-Click LAN Discovery:** Live list of discovered local Sync DS peers with a single **"Connect Now"** button.
    3. **Smart Invite (`STINV1` + QR Code):** Copyable invite card and scannable QR code for mobile/remote devices.
- **Always-Direct Connection Engine (`lib/connections/` + `lib/diagnostics/`):**
  - Automatic `IPv4/IPv6` dual-stack discovery, fast `QUIC` handshake preference, silent **Relay-to-Direct** connection upgrade when a direct path opens, and 1-click Windows Firewall / `UPnP` port auto-fix.

---

## Pillar 4: Turbo Transfer Engine & 2-Step Folder Setup

- **Turbo Transfer Mode (`lib/config/` + `lib/model/` + `lib/api/api_profiles.go`):**
  - 1-click performance preset (`Balanced` / `Turbo` / `Low-Power`) that configures `AutoTunePuller` (`NVMe/SSD/HDD` concurrency), `Smart Auto Compression` (skip incompressible media/archives, compress text/DBs), and multi-stream QUIC/TCP tuning (`connections` per peer).
- **2-Step Smart Folder Wizard (`gui/default/syncthing/folder/`):**
  - **Step 1 (Pick & Smart Defaults):** Visual folder picker or drag-and-drop path input, auto-suggested Folder Label/ID, smart `.stignore` presets (`Dev/Node/Git`, `Media`, `Documents`), and optional `Vault Guard` toggle.
  - **Step 2 (Share & Mode):** Select target devices, choose sync mode (`Standard Two-Way`, `Send Only Backup`, `Receive Encrypted E2EE`), and create immediately.

---

## Pillar 5: Feature Polish & Experience Unification

- Integrate **Visual `.stversions` Timeline**, **Smart Sync Schedule & Idle-Only Mode**, **Remote Alerts**, and **`Ctrl+K v2` Command Palette** directly into the 6-page shell so there are zero overlapping modals, zero duplicate buttons, and consistent keyboard/RTL navigation.

---

## Implementation Phases & Target Files

### Phase 1: Auto-Upgrade Fix & Signing Key Infrastructure
- **Files:** `lib/upgrade/upgrade_supported.go`, `lib/upgrade/upgrade_test.go`, `lib/upgrade/signingkey.pem`, `script/publish_release.ps1`, `lib/api/api.go`, `cmd/syncthing/main.go`.
- **Verification:** `go test -count=1 ./lib/upgrade/... ./lib/api/...` + simulated upgrade test from `SHA256SUMS`-verified archive.

### Phase 2: App Shell & Design Tokens 3.0 + 6 Workspace Pages
- **Files:** `gui/default/assets/css/tokens.css`, `gui/default/assets/css/overrides.css`, `gui/default/assets/css/syncds-features.css`, `gui/default/index.html`, `gui/default/syncthing/core/syncthingController.js`, `gui/default/syncthing/settings/settingsPageView.html`.
- **Verification:** `node --check`, `go run build.go assets`, Headless Chrome CDP DOM audit (`0` issues across `Light`, `Dark`, `Black OLED`, `AR/EN`, `1440px` to `375px`).

### Phase 3: Unified Instant Pair, Always-Direct Engine, Turbo Transfer & 2-Step Folder Wizard
- **Files:** `lib/api/api_pairing.go`, `lib/api/api_profiles.go`, `lib/config/folderconfiguration.go`, `gui/default/syncthing/syncds/pairingModalView.html`, `gui/default/syncthing/folder/folderWizardModalView.html`, `gui/default/syncthing/syncds/networkLabModalView.html`.
- **Verification:** Go TDD unit/API tests + `node --check` + CDP audit.

### Phase 4: i18n, Cross-OS Vet, Full Test Suite, Signed Release `v6.0.0-ds.1`
- **Files:** `gui/default/assets/lang/lang-en.json`, `gui/default/assets/lang/lang-ar.json`, `README.md`.
- **Verification:** `100%` EN/AR parity (`0` missing), `go vet ./...` (`windows/amd64`, `linux/amd64`, `darwin/arm64`), full `go test -count=1`, CDP audit (`Total issues detected: 0`), signed `v6.0.0-ds.1` release on GitHub (`release.sig` + `SHA256SUMS` + `sync-ds-setup-windows-amd64-v6.0.0-ds.1.exe`).
