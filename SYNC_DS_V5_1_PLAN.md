# Sync DS v5.1.0-ds.1 — Comprehensive UI Overhaul, Next-Gen Multi-Path Connectivity & Power Features Plan

> **For agentic workers:** Implement phase-by-phase following strict TDD (failing test -> verify failure -> clean implementation -> verify pass -> commit). Do NOT skip cross-OS `go vet`, `node --check`, EN/AR 100% i18n parity, or automated headless Chrome CDP overflow verification (`0` overflows across `1440×900`, `1024×768`, `390×844` in `RTL` and `LTR`).

**Goal:** Deliver Sync DS **v5.1.0-ds.1** with a unified Hairline/Glass card hierarchy, Segmented Pill Tabs with strict zero-overflow RTL/LTR rules, Multi-Link Failover & 1-Click Connection Doctor, Relay-Assisted WAN 6-Digit Pairing, a 3-Click Smart Folder Creator + Folder Clone, and four major power features: Visual File Version Timeline, Smart Idle/Time Sync Scheduler, 100% Sync Health Score, and Peer Note / Urgent Sync Ping.

**Architecture:** Clean layered extensions over existing Sync DS v5.0 subsystems (`lib/connections` ALPN multiplexing `syncds-pair/1` & `syncds-bench/1`, `lib/diagnostics`, `lib/versioner`, `lib/osutil`, `lib/config`, `lib/api/syncds_routes.go`, and modular AngularJS controllers/services in `gui/default/syncthing/syncds/`). Each domain owns narrow interfaces, zero-cycle dependencies, per-platform OS shims (`*_windows.go`, `*_linux.go`, `*_others.go`), and full Light / Dark / Black OLED theme parity via Design Tokens 2.0.

**Tech Stack:** Go 1.27 (`stdlib`, `quic-go`, `golang.org/x/crypto`), AngularJS 1.x + Bootstrap 3 grid + Design Tokens 2.0 CSS (`tokens.css`, `overrides.css`, `syncds-features.css`), Chrome CDP E2E & Geometry Verification.

**Baseline Branch / Tag:** `main` (`v5.0.2-ds.1` / post-`v5.0.0-ds.1` UI & password-recovery baseline).

---

## Global Constraints

1. **Zero Text Overflow & Strict RTL/LTR Parity:** Every flex/grid text, path, `Device ID`, or badge container MUST use `min-width: 0`, `.st-ltr-value` (`unicode-bidi: isolate` without forcing `display: inline-block`), `.st-tabular`, and logical CSS properties (`margin-inline-*`, `padding-inline-*`, `border-inline-start`). Automated browser audit MUST report `Total issues detected: 0` across `1440×900`, `1024×768`, and `390×844` (`ar` and `en`).
2. **Design Tokens 2.0 Consistency:** All cards, segmented pill tabs, timelines, badges, and health meters MUST consume `--st-*` semantic variables from `tokens.css` across `Auto`, `Light`, `Dark`, and `Black OLED` themes with `>= 4.5:1` text contrast and `prefers-reduced-motion` support.
3. **Security & RBAC Discipline:** Every mutating REST endpoint MUST remain behind `basicAuthAndSessionMiddleware`, CSRF protection, and `quickLockMiddleware` Admin RBAC (`Viewer` receives `403 Forbidden`). Unauthenticated LAN/WAN paths must stay restricted to signed/salted proofs (`ALPNPair`, `ALPNNote`) — never trust raw unverified payloads, path traversal, or `shell=True`.
4. **Cross-Platform Buildability:** Every OS-specific API (Windows `GetLastInputInfo`, firewall/UPnP checks, Linux `/proc`/DBus fallback, macOS `ioreg`) MUST provide `*_windows.go`, `*_linux.go`, and `*_others.go` stubs tested via `GOOS=windows/linux/darwin go vet ./...`.
5. **100% EN/AR Translation Parity:** Every new UI label, tooltip, error, and button MUST exist in both `gui/default/assets/lang/lang-en.json` and `lang-ar.json` using `{{var}}` interpolation (`missAR: 0`, `missEN: 0`).

---

## Review Focus (Top Failure Modes Guarded by Tests)

1. **Grid / Flex Expansion on Unbreakable Strings in RTL Mobile (`375px–390px`):** Tested via headless Chrome CDP checks on cards containing 60+ char Windows/Linux paths, `Device ID`s, and long Arabic labels (`0` bounds escapes, `0` horizontal scroll).
2. **Peer Note / Urgent Sync Ping Flooding & Spoofing (`ALPN syncds-note/1`):** Bounded max payload (`4 KiB`), per-peer sliding-window rate limit, strict verification against paired `cfg.Devices()` TLS identity, and sanitized plain-text rendering in AngularJS (`{{...}}`, never `ng-bind-html`).
3. **Idle-Only Scheduler Deadlock or Flap:** Hysteresis (`30s` grace) around OS idle detection + explicit manual "Sync Now / Override Schedule" trigger so critical Urgent Sync Pings or user-initiated rescans aren't silently stranded.
4. **File Version Timeline Traversal / Non-Text Binary Compare:** Strict `filepath.Clean` + `.stversions` containment checks and binary magic/size guard (`<= 256 KiB` UTF-8 text preview; metadata-only summary for binary/large files) before serving `/rest/syncds/versions/compare`.
5. **1-Click Connection Doctor Permission Elevation / Non-Loopback Safety:** Firewall repair only runs locally on Windows via sanitized `osutil.EnsureSyncDSFirewallRules` (`exec.Command`), gracefully reports actionable non-admin elevation guidance if UAC is required, and UPnP/discovery probes honor bounded `5s` context timeouts.

---

## File Structure Map

### Backend (`lib/` & `cmd/`)
- **Multi-Path, Direct Doctor & Relay-Assisted Pairing:**
  - Create: `lib/connections/multipath.go`, `lib/connections/multipath_test.go` (route candidate tracking, per-route RTT probing, pinned route preference)
  - Create: `lib/connections/note_alpn.go`, `lib/connections/note_alpn_test.go` (`ALPNNote = "syncds-note/1"` verified peer notes + urgent sync pings)
  - Modify: `lib/connections/pairing_alpn.go`, `lib/backup/pairing.go` (Relay-Assisted WAN Quick Pair address expansion + relay fallback framing)
  - Create: `lib/diagnostics/connection_doctor.go`, `lib/diagnostics/connection_doctor_test.go` (1-Click UPnP/NAT-PMP + firewall + discovery `<2s` refresh + direct upgrade)
  - Create: `lib/diagnostics/health_score.go`, `lib/diagnostics/health_score_test.go` (100-point Sync Health Score + Auto-Fixable Digest)
- **Visual Version Timeline & Compare:**
  - Create: `lib/versioner/timeline.go`, `lib/versioner/timeline_test.go` (flattened timeline index, safe text/metadata compare with size/UTF-8 guards)
- **Smart Sync Scheduler & Idle-Only Mode:**
  - Create: `lib/osutil/idle.go`, `lib/osutil/idle_windows.go`, `lib/osutil/idle_linux.go`, `lib/osutil/idle_others.go`, `lib/osutil/idle_test.go`
  - Modify: `lib/config/folderconfiguration.go`, `lib/config/deviceconfiguration.go` (`FolderConfiguration.SyncSchedule`, `DeviceConfiguration.PinnedAddress`)
  - Create: `lib/model/scheduler.go`, `lib/model/scheduler_test.go` (per-folder schedule + idle window evaluator & pause/resume coordinator)
- **REST API Handlers (`lib/api/`):**
  - Create: `lib/api/api_multipath.go`, `lib/api/api_multipath_test.go` (`GET /rest/syncds/devices/routes`, `POST /rest/syncds/devices/pin-route`, `POST /rest/syncds/diagnostics/auto-fix`)
  - Create: `lib/api/api_versions_timeline.go`, `lib/api/api_versions_timeline_test.go` (`GET /rest/syncds/versions/timeline`, `GET /rest/syncds/versions/compare`)
  - Create: `lib/api/api_health_notes.go`, `lib/api/api_health_notes_test.go` (`GET /rest/syncds/health/score`, `POST /rest/syncds/health/fix-all`, `GET /rest/syncds/notes`, `POST /rest/syncds/notes/send`)
  - Modify: `lib/api/api_pairing.go`, `lib/api/api_fs_picker.go` (relay-assisted WAN pair candidate lookup + smart default folder path suggestion `C:\SyncDS-Folders\<Name>`)
  - Modify: `lib/api/syncds_routes.go`

### Frontend (`gui/default/`)
- **Design System, Cards & Segmented Tabs Overhaul:**
  - Modify: `gui/default/assets/css/tokens.css`, `gui/default/assets/css/overrides.css`, `gui/default/assets/css/syncds-features.css`
  - Modify: `gui/default/index.html` (Unified Hairline/Glass cards for Overview KPIs, Folders, Devices, Security & Tools; Sync Health Score banner/ring; Urgent Ping & Note quick action)
  - Modify: `gui/default/syncthing/settings/settingsModalView.html`, `gui/default/syncthing/folder/editFolderModalView.html`, `gui/default/syncthing/device/editDeviceModalView.html`, `gui/default/syncthing/settings/advancedSettingsModalView.html` (Segmented Pill Tabs, 3-Click Smart Folder Creator, Folder Clone, Smart Sync Schedule controls, Multi-Path Route Selector)
- **New Modals & Controllers:**
  - Create: `gui/default/syncthing/folder/versionTimelineModalView.html`, `gui/default/syncthing/folder/versionTimelineController.js`
  - Create: `gui/default/syncthing/device/peerNotesModalView.html`, `gui/default/syncthing/syncds/healthAndNotesController.js`
  - Modify: `gui/default/syncthing/syncds/topologyView.html`, `gui/default/syncthing/syncds/topologyController.js`, `gui/default/syncthing/syncds/pairingService.js`, `gui/default/syncthing/core/syncthingController.js`
  - Modify: `gui/default/assets/lang/lang-en.json`, `gui/default/assets/lang/lang-ar.json`

---

## Phased Execution Plan

### Phase 1: Visual Overhaul — Unified Cards, Segmented Pill Tabs & Zero-Overflow Hardening
**Goal:** Elevate every dashboard card and modal navigation bar to unified Hairline/Glass visual hierarchy while guaranteeing `0` overflows at `375px`, `390px`, `1024px`, and `1440px` in RTL and LTR.

- **Task 1.1: Segmented Pill Tabs (`overrides.css` & `syncds-features.css`)**
  - Replace traditional Bootstrap 3 `.nav-tabs` borders with modern `.st-segmented-tabs` (`nav-tabs` upgrade inside modals): subtle elevated track (`var(--st-bg-surface-alt)`), rounded pill active indicator (`var(--st-bg-surface)` + `var(--st-shadow-sm)` + `--st-accent` ink), live counters/badges, keyboard focus rings, and smooth horizontal snap-scroll on narrow viewports (`<= 600px`) with scroll-fade affordance and zero outer-container expansion.
- **Task 1.2: Unified Hairline/Glass Card Hierarchy (`index.html`, `syncds-features.css`)**
  - Standardize Folder, Device, Overview KPI, and Security & Tools cards into consistent 3-tier structure:
    1. **Card Header:** Icon badge + truncated Title/ID (`.st-entity-titles`, `min-width: 0`) + semantic status pill (`flex-shrink: 0`).
    2. **Live Progress & Metrics Strip:** Hairline 3px progress bar + compact tabular-nums grid (`Files`, `Size`, `Throughput/Link`, `Disk Class`, `Sync Schedule pill`).
    3. **Quick Action Bar:** Uniform `32px` action buttons (`Open`, `Sync`, `Versions Timeline`, `Clone`, `Edit`, `Details`) using `flex-wrap: wrap; gap: 6px`.
  - Verify via headless Chrome CDP audit across `375×812`, `390×844`, `1024×768`, and `1440×900` (`ar` + `en`, `Light` + `Dark` + `Black OLED`).

---

### Phase 2: Next-Gen Connectivity — Multi-Link Failover, 1-Click Doctor & Relay-Assisted Quick Pair
**Goal:** Turn P2P link management from passive status into active multi-path optimization and effortless WAN/LAN recovery.

- **Task 2.1: Multi-Link Route Tracker & Pin Fastest Route (`lib/connections/multipath.go`, `lib/config/deviceconfiguration.go`, `lib/api/api_multipath.go`)**
  - **Interfaces:** `MultiPathInspector` (`GetDeviceRoutes(id) []RouteCandidate`, `ProbeRoutes(ctx, id) []RouteCandidate`, `PinRoute(id, addr) error`), adding optional `PinnedAddress string` on `DeviceConfiguration`.
  - **TDD Tests (`multipath_test.go`, `api_multipath_test.go`):** Probe ranking (`LAN` < `QUIC Direct` < `TCP Direct` < `Relay`), automatic failover when pinned route fails, Viewer RBAC `403` on pin mutation.
- **Task 2.2: 1-Click Connection Doctor & Auto-Port/UPnP Fixer (`lib/diagnostics/connection_doctor.go`)**
  - **Orchestration (`RunConnectionDoctor(ctx, deviceID)`):** Steps cleanly through (1) UPnP/NAT-PMP port mapping re-check & enabling `NATEnabled`, (2) Windows Firewall rule verification/repair via `osutil.EnsureSyncDSFirewallRules`, (3) `<2s` local/global discovery announce & cache invalidation, (4) `ForceDirectUpgrade(deviceID)` immediate redial, returning structured step-by-step repair report.
  - **TDD Tests (`connection_doctor_test.go`):** Mocked NAT/firewall/discovery/upgrader collaborators verifying each step and structured UAC guidance when unprivileged.
- **Task 2.3: Relay-Assisted WAN 6-Digit Quick Pair (`lib/connections/pairing_alpn.go`, `lib/backup/pairing.go`, `lib/api/api_pairing.go`)**
  - Enhance `DialAndPair` and `PairingStatus` to include local + relay candidate hints (`relay://...`) and optional global discovery lookup by DeviceID/Relay pool so a peer entering a **6-Digit PIN** (with optional short host/node hint or discovered relay peer) completes salted `ALPNPair` verification seamlessly across WAN as well as LAN.
  - **TDD Tests:** In-memory pipe & loopback relay-fallback test verifying successful 6-digit PIN proof across relay stream and brute-force lockout preservation.

---

### Phase 3: Instant Smart Folder Creator (3 Clicks) & Folder Clone
**Goal:** Reduce adding & configuring a new folder with optimal hardware/ignore/E2EE settings to 3 clean actions.

- **Task 3.1: Smart Default Path Suggestion & Folder Clone Backend (`lib/api/api_fs_picker.go`, `lib/config/folderconfiguration.go`)**
  - Add `/rest/syncds/fs/suggest-path?name=<label>` returning clean OS default (`C:\SyncDS-Folders\<SafeName>` on Windows, `~/SyncDS-Folders/<SafeName>` on Unix) + disk class preview (`NVMe/SSD/HDD`).
  - **TDD Tests (`api_fs_picker_test.go`):** Path sanitization (rejecting `..`, invalid characters, UNC traversal).
- **Task 3.2: 3-Click Smart Folder Creator & Clone UI (`gui/default/syncthing/folder/editFolderModalView.html`, `pairingService.js`, `index.html`)**
  - Inside New Folder modal:
    1. **Step/Row 1 (Template Card):** `Work Sync (Two-Way)`, `Encrypted Vault (E2EE)`, `Safe Backup (Send-Only)`, `Media & Photos` + **"Clone From Existing Folder"** dropdown!
    2. **Step/Row 2 (Smart Path & Auto-Ignore):** Auto-suggested path (`C:\SyncDS-Folders\<Name>`) + **Browse Visually** button + live Disk Class/Size pill + 1-click **Smart Auto-Ignore** toggle.
    3. **Step/Row 3 (Share & E2EE):** Quick device pills + inline E2EE password generator toggle when Encrypted Vault is selected.
  - Add **Clone (`استنساخ`)** action on Folder card bar in `index.html` opening `#editFolder` pre-populated with cloned folder's type, versioning, ignore patterns, auto-tune settings, and shared devices (prompting only for new Folder Label & Path).

---

### Phase 4: The Four Brand-New Power Features
**Goal:** Deliver high-impact daily productivity & reliability capabilities cleanly isolated into modular services.

- **Task 4.1: Visual File Version Timeline & 1-Click Compare/Restore (`lib/versioner/timeline.go`, `lib/api/api_versions_timeline.go`, `versionTimelineModalView.html`)**
  - **Backend:** Indexes `.stversions` across `Simple`, `Staggered`, `Trashcan` versioners into flat chronological timeline (`GET /rest/syncds/versions/timeline?folder=...&q=...`) with search filter & file extension type; adds `GET /rest/syncds/versions/compare` producing bounded line diff for small UTF-8 text files (`<= 256 KiB`) or size/mtime metadata delta for binaries, with strict symlink & `.stversions` boundary validation.
  - **Frontend:** Timeline modal launched directly from each Folder card (`سجل الإصدارات / Version History`), showing version cards with timestamp, size badge, Compare diff preview, and 1-click **Restore This Version** (`POST /rest/folder/versions`).
  - **TDD Tests:** Traversal prevention tests, UTF-8 text diff tests, binary metadata fallback tests, empty versioner handling.

- **Task 4.2: Smart Sync Scheduler & Idle-Only Mode (`lib/osutil/idle*.go`, `lib/config/folderconfiguration.go`, `lib/model/scheduler.go`)**
  - **OS Idle Detector:** Cross-platform `osutil.SystemIdleDuration() (time.Duration, error)` (`GetLastInputInfo` on Windows, `/proc` / session idle on Linux, `IORegistry` / `HIDIdleTime` on macOS fallback).
  - **Folder Policy:** `SyncScheduleConfig` struct (`Enabled bool`, `IdleOnly bool`, `IdleThresholdS int`, `Days []string`, `StartHHMM string`, `EndHHMM string`) on `FolderConfiguration`.
  - **Scheduler Coordinator:** Periodically evaluates schedule + idle state (with `30s` hysteresis) to pause/resume scheduled folders automatically, while allowing manual **"Sync Now (Override 1h)"**!
  - **TDD Tests:** Window wrap-around (`22:00–06:00`), idle threshold hysteresis, manual override precedence, Viewer RBAC `403`.

- **Task 4.3: Sync Health Score (0–100%) & Auto-Fix All (`lib/diagnostics/health_score.go`, `lib/api/api_health_notes.go`)**
  - **Scoring Engine (`ComputeHealthScore`):** Deterministic weighted 100-point rubric:
    * **Connectivity (35 pts):** LAN/Direct WAN (`35`), Relay (`20`), Disconnected peers (`proportional deduction`).
    * **Storage & Disk Free (25 pts):** Free space `>10%` & healthy disks (`25`), low-space warnings (`10`–`0`).
    * **Sync Integrity & Conflicts (25 pts):** Pending errors/conflicts count (`-5` each, capped).
    * **Backup & Security Posture (15 pts):** Auto-backup freshness (`<= 7d`), GUI auth / Quick Lock configured.
  - Returns scored breakdown + actionable warnings (`autoFixable: true/false`), plus `POST /rest/syncds/health/fix-all` to safely execute non-destructive repairs (trigger direct upgrade + connection doctor + fresh config backup snapshot; never silently deletes user files/conflicts!).
  - **Frontend:** Live circular/pill `Health Score 96%` widget in Overview header with expandable Digest drawer + **"Fix All Automatically"** button.

- **Task 4.4: Quick Peer Note & Urgent Sync Ping (`lib/connections/note_alpn.go`, `lib/api/api_health_notes.go`, `peerNotesModalView.html`)**
  - **Protocol (`ALPNNote = "syncds-note/1"`):** Paired-only mutual TLS/QUIC stream accepting `{ type: "note"|"urgent_sync", folderId, message, sentAt }` (max `4 KiB`, rate-limited per peer `<= 10/min`).
  - **Behavior:** Incoming `urgent_sync` records peer notification in UI Feed (`SyncEvents`) AND immediately triggers `model.ScanFolderSubdirs(folderID, nil)` if the folder is shared with that authenticated peer! Incoming text notes display cleanly in the Notifications Bell + Peer Notes modal.
  - **TDD Tests:** Untrusted/unpaired device rejection, 4 KiB payload cap, rate-limit enforcement, urgent scan trigger verification.

---

### Phase 5: Integration, Cross-OS Verification, i18n, Live Browser Audit & Release (`v5.1.0-ds.1`)
1. Add all new EN & AR localization keys (`lang-en.json`, `lang-ar.json`, 100% parity, `{{var}}` interpolations).
2. Run `node --check` on all `.js` files, verify `rel="noopener noreferrer"` on external links.
3. Run `go run build.go assets`, cross-OS `go vet ./...` (`windows/amd64`, `linux/amd64`, `darwin/arm64`), and `go test -count=1 ./...` across all modified/core packages.
4. Run live headless Chrome CDP geometry audit across `1440×900`, `1024×768`, `390×844`, and `375×812` in `ar` (RTL) & `en` (LTR) covering ALL existing + new v5.1 views & modals -> verify `Total issues detected: 0`.
5. Update `README.md`, commit clean phase/release commits on `main`, tag `v5.1.0-ds.1`, and publish signed multi-platform release via `.\script\publish_release.ps1`.
