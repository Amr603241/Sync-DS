# Sync DS v4.0.0-ds.1 — Comprehensive Architecture & Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:subagent-driven-development` or `superpowers:executing-plans` (or native sequential TDD execution) to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. Strictly follow Test-Driven Development (failing test → verify failure → minimal clean implementation → verify pass → commit).

**Goal:** Transform **Sync DS** from `v3.1.3-ds.1` into an enterprise-ready **`v4.0.0-ds.1`** peer-to-peer synchronization platform featuring: (0) codebase modularization & Web Interface Guidelines compliance, (1) a standalone zero-dependency Pure-Go Windows Setup Installer (`Setup EXE`), (2) a `Ctrl+K` Global Command Search & Live Fleet Operations Dashboard, (3) 1-Click E2EE Untrusted Folder Encryption + Admin/Viewer RBAC + Audit Trail, and (4) a Proactive Remote Alerting Dispatcher (Telegram / Webhook / SMTP Email) & Performance Telemetry.

**Current Version:** `v3.1.3-ds.1` (`main` @ `de43aeaa7`)  
**Target Version:** `v4.0.0-ds.1`  
**Architecture:** Clean Architecture / Ports-and-Adapters separation: pure domain logic in `lib/security`, `lib/alerts`, `lib/installer`, and `lib/diagnostics`; HTTP controllers & middleware in `lib/api`; CLI & setup binaries in `cmd/syncthing` and `cmd/sync-ds-setup`; modular AngularJS feature controllers in `gui/default/syncthing/syncds/`.  
**Tech Stack:** Go 1.27 (`CGO_ENABLED=0` cross-compilation), `golang.org/x/sys/windows` (Win32 COM `IShellLinkW`, Registry, Shell/UAC, SCM), `golang.org/x/crypto/bcrypt`, AngularJS (`syncthing.syncds`), HTML5/CSS3 tokens + `web-design-guidelines`.

---

## Whole-Repository Audit Findings (Pre-Implementation Baseline)

1. **Monolithic Frontend Controller Debt (`golang-troubleshooting` / `architecture-patterns`):**
   - `gui/default/syncthing/core/syncthingController.js` has reached **`5,084` lines (`220 KB`)** by accumulating Sync DS handlers (`manageWindowsService`, `deployKitState`, `bwScheduleDraft`, `portDiagState`, `storageHealthState`, `conflictsState`, `analyticsState`, `backupState`) inside one root controller.
2. **Windows Service Session `0` vs Desktop Session `1` Visibility (`golang-troubleshooting`):**
   - When `SyncDS` runs as `LocalSystem` (`Session 0`), `registryAutoStartManager.Status()` queries `LocalSystem`'s `HKCU`, reporting `"trayEnabled": false` even when the interactive user has `HKCU\...\Run\SyncDSTray` enabled.
   - `sync-ds doctor` observed stale Windows Firewall `Block` rules (`Found 2 active Block firewall rule(s) referencing Sync DS`) left over from prior interactive Windows Defender Firewall prompts that need deterministic cleanup during installer/repair.
   - No Inno Setup (`iscc`), WiX (`candle`/`light`), or NSIS (`makensis`) toolchain is installed on the build host, so a **Pure-Go embedded-payload installer (`cmd/sync-ds-setup`)** is required to guarantee single-command builds in [`script/publish_release.ps1`](script/publish_release.ps1).
3. **Web Interface Guidelines Audit (`web-design-guidelines`):**
   - Icon-only action buttons (e.g., rule delete button in `settingsModalView.html`, icon buttons in Sync DS toolbars) lack `aria-label`.
   - Inline QoS schedule inputs lack explicit `<label>` or `aria-label` attributes; placeholders should end with `…`; numeric telemetry columns (`telemetryStrip`, `analyticsModalView`, `diskguard`) need `font-variant-numeric: tabular-nums`; animations in `overrides.css` (`1,777` lines) / `syncds-features.css` (`821` lines) need explicit property transitions + `@media (prefers-reduced-motion: reduce)` guards.

---

## Global Constraints
- **Zero CGo on Windows:** All new packages (`cmd/sync-ds-setup`, `lib/installer`, `lib/alerts`, `lib/security`) MUST compile with `CGO_ENABLED=0` across `windows/amd64`, `windows/arm64`, `linux/amd64`, `linux/arm64`, and `darwin/arm64`.
- **100% i18n Key Parity:** Every user-facing string in HTML/JS MUST be translated identically in `gui/default/assets/lang/lang-ar.json` and `gui/default/assets/lang/lang-en.json` with RTL/LTR Bidi isolation (`st-ltr-value`).
- **No Secret Leakage:** Passphrases, SMTP passwords, Telegram bot tokens, webhook secrets, folder encryption keys, and API keys MUST be masked (`"***"`) in logs, diagnostic exports, backups, and `/rest/system/audit` entries.
- **Data Safety First:** Installers, RBAC guards, E2EE wizards, and storage pruners MUST never overwrite user config/keys silently without taking a pre-change safety snapshot (`SnapshotManager`).

## Review Focus (Critical Edge Cases & Failure Modes)
1. **Service `Session 0` Reading User `SyncDSTray` State + Machine Autostart:** Running `SyncDS` as `LocalSystem` must accurately report Tray registration via `HKLM\Software\Microsoft\Windows\CurrentVersion\Run\SyncDSTray` (or active console user HKCU fallback) rather than reading `LocalSystem`'s empty `HKCU`.
2. **Setup EXE Silent Upgrade While `SyncDS` Service & `SyncDSTray` Are Live:** Running `sync-ds-setup.exe /SILENT` over an existing `v3.1.x` install must stop `SyncDSTray` + `SyncDS`, back up `config.xml`, replace `C:\SyncDS\sync-ds.exe`, prune stale firewall `Block` rules, repair/start `SyncDS`, and relaunch `SyncDSTray` cleanly.
3. **RBAC Read-Only Viewer vs Admin Privilege Escalation Bypass:** Direct `POST/PATCH/DELETE/PUT` calls to `/rest/config/*`, `/rest/system/backup/*`, `/rest/system/daemon`, `/rest/system/conflicts/resolve`, and `/rest/syncds/alerts*` MUST return `403 Forbidden` (not merely hide UI buttons!) when locked in Viewer-only mode until unlocked by Admin PIN.
4. **Telegram/Webhook/Email Alert Storms on Flapping Connections:** A flapping LAN/WAN device or repeated scan error must respect per-rule cooldowns (`MinIntervalMinutes`) and deduplication keys so it never floods users with hundreds of duplicate messages.
5. **E2EE Untrusted Folder Password Mismatch / Accidental Plaintext Reveal:** Adding an encrypted share must validate non-empty strong passphrases (≥ 8 chars), never write plaintext passwords into audit logs or connection profiles, and clearly warn that losing the password permanently prevents decryption on untrusted peers.

---

## Phase 0: Modular Refactoring, Windows Firewall/Session Fixes & Web Guidelines Hygiene

### Task 0.1: Split Sync DS Features out of `syncthingController.js` into Dedicated Controllers
**Files:**
- Create: `gui/default/syncthing/syncds/persistenceController.js`, `gui/default/syncthing/syncds/insightsController.js`, `gui/default/syncthing/syncds/fleetController.js`
- Modify: `gui/default/syncthing/core/syncthingController.js`, `gui/default/index.html`
- Test: `node --check` on every `.js` file under `gui/default/syncthing/`

**Interfaces:**
- Consumes existing Angular services (`SyncDSPersistenceService`, `SyncDSInsightsService`, `SyncDSInviteService`, `SyncDSBackupService`, `SyncDSSecurityService`).
- Produces standalone modular controllers (`SyncDSPersistenceCtrl`, `SyncDSInsightsCtrl`, `SyncDSFleetCtrl`) bound via `ng-controller` inside their respective modals/sections, reducing `syncthingController.js` by ≥ 900 lines.

- [ ] **Step 1:** Run baseline `node --check` across all existing Sync DS JS modules.
  - Expected: Exit `0`.
- [ ] **Step 2:** Extract Persistence + QoS Schedules + Daemon management handlers into `gui/default/syncthing/syncds/persistenceController.js` and Diagnostics + Conflicts + Storage/Analytics handlers into `gui/default/syncthing/syncds/insightsController.js` and Pairing + Deploy Kit + Roster into `fleetController.js`.
- [ ] **Step 3:** Wire `<script>` tags in `gui/default/index.html` and remove duplicate handlers from `syncthingController.js`.
- [ ] **Step 4:** Verify syntax (`node --check` on all `.js` files) and embed assets (`go run build.go assets`).

### Task 0.2: Fix Session `0` Tray Autostart Reporting & Stale Firewall `Block` Rule Cleanup
**Files:**
- Modify: `lib/osutil/autostart.go`, `lib/osutil/autostart_windows.go`, `lib/osutil/service_paths_windows.go`, `cmd/syncthing/doctor_windows.go`
- Test: `lib/osutil/autostart_windows_test.go`, `cmd/syncthing/doctor_test.go`

**Interfaces:**
- Adds `TrayScope string` (`"hkcu_run"` | `"hklm_run"`) and `SetMachineTrayEnabled(ctx, enabled, args)` in `lib/osutil/autostart_windows.go` so `Session 0` services check both `HKLM\Software\Microsoft\Windows\CurrentVersion\Run\SyncDSTray` and user HKCU cleanly.
- Adds `EnsureSyncDSFirewallRules(exePath string) error` in `lib/osutil/service_paths_windows.go` that removes conflicting `Block` rules referencing `sync-ds.exe` before adding clean `Allow` rules (TCP `22000`, UDP `21027`, private GUI `8384`).

- [ ] **Step 1:** Write failing test `TestEnsureSyncDSFirewallArgsBuilder` and `TestMachineTrayRunKeyRoundtrip` in `lib/osutil/autostart_windows_test.go`.
- [ ] **Step 2:** Run `go test ./lib/osutil/...` — verify fail (`undefined`).
- [ ] **Step 3:** Implement HKLM tray status fallback + `buildFirewallCleanupCommands(exePath)` + `EnsureSyncDSFirewallRules(exePath)` and invoke it inside `WindowsServiceManager.Repair()`.
- [ ] **Step 4:** Run `go test -count=1 ./lib/osutil/... ./cmd/syncthing/...` — verify PASS.

### Task 0.3: Web Interface Guidelines Compliance Pass (`web-design-guidelines`)
**Files:**
- Modify: `gui/default/syncthing/settings/settingsModalView.html`, `gui/default/syncthing/core/analyticsModalView.html`, `gui/default/syncthing/device/deviceDiagnosticsModalView.html`, `gui/default/assets/css/syncds-features.css`, `gui/default/assets/css/overrides.css`

- [ ] **Step 1:** Add `aria-label` to all icon-only buttons, explicit `<label>`/`aria-label` to inline schedule inputs, `…` in placeholders, `loading="lazy"`/`alt` verification on images.
- [ ] **Step 2:** Add `.st-tabular { font-variant-numeric: tabular-nums; }` to numeric columns in Telemetry Strip, Analytics KPIs, Storage Health, and Port Diagnostics; replace `transition: all` with explicit property transitions; add `@media (prefers-reduced-motion: reduce)` rules in `syncds-features.css`.
- [ ] **Step 3:** Re-run the accessibility grep audit (`<img` without `alt`, icon buttons without `aria-label`) — expected `0` violations in Sync DS views.

---

## Phase 1: Professional Pure-Go Windows Setup Installer (`Setup EXE`)

### Task 1.1: Core Installer Engine & Shortcut / Add-Remove Programs Registration (`lib/installer`)
**Files:**
- Create: `lib/installer/installer.go`, `lib/installer/installer_windows.go`, `lib/installer/installer_others.go`, `lib/installer/shortcuts_windows.go`, `lib/installer/installer_test.go`

**Interfaces:**
- Produces:
  ```go
  type InstallOptions struct {
      InstallDir       string // default C:\SyncDS
      DataDirMode      string // "shared" | "portable" | custom path
      InstallService   bool
      EnableTray       bool
      CreateShortcuts  bool
      ConfigureFirewall bool
      Silent           bool
      PayloadZip       []byte // embedded windows-amd64 or arm64 zip
  }
  func Install(ctx context.Context, opts InstallOptions) (InstallReport, error)
  func Uninstall(ctx context.Context, installDir string, purgeData bool) error
  ```
- Writes standard Windows **Add/Remove Programs** registry entries (`HKLM\Software\Microsoft\Windows\CurrentVersion\Uninstall\SyncDS`: `DisplayName`, `DisplayVersion`, `Publisher = "Amr Al-Maidan (Data Space)"`, `UninstallString`, `DisplayIcon`, `QuietUninstallString`), creates Start Menu (`Sync DS\Sync DS Dashboard.url`, `Sync DS System Tray.lnk`, `Uninstall Sync DS.lnk`) & Desktop shortcut via PowerShell/Win32 `WScript.Shell` / COM, stops running `SyncDSTray`/`SyncDS` cleanly before overwriting `sync-ds.exe`, runs `EnsureServiceDirectoryPermissions`, removes stale firewall `Block` rules, installs & starts `SyncDS` service, registers machine/user `SyncDSTray`, and launches windowless tray.

- [ ] **Step 1:** Write failing unit tests in `lib/installer/installer_test.go` (`TestBuildUninstallRegistryMetadata`, `TestExtractPayloadBinary`, `TestInstallDirectoryValidation`) validating zip extraction + safety snapshot before overwrite + uninstall metadata.
- [ ] **Step 2:** Run `go test ./lib/installer/...` — verify fail.
- [ ] **Step 3:** Implement `lib/installer/` (`windows` and `!windows` stub).
- [ ] **Step 4:** Run `go test -count=1 ./lib/installer/...` and `GOOS=linux go vet ./lib/installer/...` — verify PASS.

### Task 1.2: Standalone `sync-ds-setup` Binary & Minimal Native Win32 Setup Wizard UI (`cmd/sync-ds-setup`)
**Files:**
- Create: `cmd/sync-ds-setup/main.go`, `cmd/sync-ds-setup/wizard_windows.go`, `cmd/sync-ds-setup/wizard_others.go`, `cmd/sync-ds-setup/payload_embed.go`
- Modify: `script/publish_release.ps1`

**Interfaces:**
- Consumes `lib/installer.Install` & `lib/installer.Uninstall` and embeds `sync-ds.exe` payload via `//go:embed`.
- Supports flags: `/SILENT`, `/VERYSILENT`, `/DIR=<path>`, `/DATAMODE=shared|portable`, `/UNINSTALL`, and interactive Arabic/English Win32 setup dialog (native Win32 dialog + UAC self-elevation via `osutil.RunElevatedWithResult` if not Administrator!) when double-clicked with no args.
- Update [`script/publish_release.ps1`](script/publish_release.ps1) to build & ECDSA-sign `sync-ds-setup-windows-amd64-<Version>.exe` alongside the 5 archives and include its hash in `SHA256SUMS`.

- [ ] **Step 1:** Write `cmd/sync-ds-setup/main_test.go` testing `/SILENT /DIR=... /DATAMODE=portable /UNINSTALL` CLI flag parser (`parseInstallerFlags`).
- [ ] **Step 2:** Implement `cmd/sync-ds-setup/` (interactive wizard + silent installer + UAC auto-elevation + uninstall path).
- [ ] **Step 3:** Test building `sync-ds-setup.exe` locally (`go build ./cmd/sync-ds-setup`) and dry-run flag parsing (`go test -count=1 ./cmd/sync-ds-setup/...`).

---

## Phase 2: `Ctrl+K` Global Command Search & Live Fleet Operations Dashboard

### Task 2.1: Live Fleet & Performance Summary Backend Endpoint (`lib/diagnostics/fleet.go`)
**Files:**
- Create: `lib/diagnostics/fleet.go`, `lib/diagnostics/fleet_test.go`
- Modify: `lib/api/api_diagnostics.go`, `lib/api/syncds_routes.go`

**Interfaces:**
- Produces `GET /rest/syncds/fleet/summary` returning:
  ```go
  type FleetSummary struct {
      GeneratedAt     time.Time          `json:"generatedAt"`
      LocalDeviceID   string             `json:"localDeviceId"`
      ConnectedCount  int                `json:"connectedCount"`
      TotalDevices    int                `json:"totalDevices"`
      TotalFolders    int                `json:"totalFolders"`
      ConflictCount   int                `json:"conflictCount"`
      Devices         []FleetDeviceCard  `json:"devices"` // linkType, inRateBps, outRateBps, completionPct, latencyHint
  }
  ```

- [ ] **Step 1:** Write failing test `TestBuildFleetSummary` in `lib/diagnostics/fleet_test.go` verifying LAN/WAN/Relay grouping, completion aggregation, and device filtering.
- [ ] **Step 2:** Implement `lib/diagnostics/fleet.go` and mount `/rest/syncds/fleet/summary` in `syncds_routes.go` + test in `lib/api/api_diagnostics_test.go`.
- [ ] **Step 3:** Run `go test -count=1 ./lib/diagnostics/... ./lib/api/...` — verify PASS.

### Task 2.2: `Ctrl+K` Global Search Command Palette, Live Fleet Cards & Dashboard Layout Presets
**Files:**
- Create: `gui/default/syncthing/core/commandPaletteModalView.html`, `gui/default/syncthing/syncds/commandPaletteService.js`
- Modify: `gui/default/syncthing/syncds/fleetController.js`, `gui/default/index.html`, `gui/default/assets/css/syncds-features.css`

**What it builds:**
- Global keyboard shortcut `Ctrl+K` (and top-bar Search pill with `⌘/Ctrl+K` hint) opening an instant client-side fuzzy search modal over: **Folders**, **Devices**, **Recent Activity**, **Conflicts**, and **Quick Actions** (`Backup`, `Lock`, `Analytics`, `Settings`, `Repair Service`).
- **Dashboard View Presets** (`Compact`, `Standard`, `Operations Telemetry`) saved in `localStorage` + collapsible **Live Fleet Overview Grid** showing each remote device's live transport link badge (`LAN`/`WAN`/`Relay`), completion bar, and `Pause`/`Diagnose` quick buttons with full keyboard navigation (`Up`/`Down`/`Enter`/`Esc`) and `aria-activedescendant`.

- [ ] **Step 1:** Implement pure search ranking & command index builder in `commandPaletteService.js` (syntax checked via `node --check`).
- [ ] **Step 2:** Build accessible `commandPaletteModalView.html` + `Live Fleet Grid` + `Layout Preset` switcher in `index.html` and `syncds-features.css`.
- [ ] **Step 3:** Verify all `.js` files with `node --check` and inspect aria labels/focus rings per `web-design-guidelines`.

---

## Phase 3: Enterprise Security — 1-Click E2EE Wizard, Admin/Viewer RBAC & Audit Trail

### Task 3.1: Tamper-Evident Audit Log (`lib/security/audit.go`) & RBAC Dual-Role Lock (`lib/api/api_lock.go`, `lib/api/api_audit.go`)
**Files:**
- Create: `lib/security/audit.go`, `lib/security/audit_test.go`, `lib/api/api_audit.go`, `lib/api/api_audit_test.go`
- Modify: `lib/config/guiconfiguration.go`, `lib/api/api_lock.go`, `lib/api/api.go`, `lib/api/syncds_routes.go`

**Interfaces:**
- Produces append-only JSONL audit store (`audit-syncds.jsonl` in `DataBaseDir`) with SHA-256 hash chaining per line (`PrevHash` -> `EntryHash`) so tampering is detectable via `VerifyChain()`:
  ```go
  type AuditEntry struct {
      Timestamp time.Time `json:"timestamp"`
      ActorRole string    `json:"actorRole"` // "admin" | "viewer" | "system" | "cli"
      SourceIP  string    `json:"sourceIp,omitempty"`
      Action    string    `json:"action"`    // e.g. "config.save", "device.add", "conflict.resolve", "backup.restore"
      Target    string    `json:"target,omitempty"`
      Outcome   string    `json:"outcome"`   // "success" | "denied" | "error"
      PrevHash  string    `json:"prevHash"`
      EntryHash string    `json:"entryHash"`
  }
  ```
- Extends `GUIConfiguration` with optional `QuickLockViewerPINHash` (bcrypt) and `QuickLockViewerModeEnabled bool`:
  - Unlocking with Viewer PIN grants `"viewer"` role: all `GET` read endpoints allowed, ALL mutating `POST/PUT/PATCH/DELETE` config/service/backup/conflict endpoints return `403 Forbidden` (logged in Audit Trail as `outcome: "denied"`!) until unlocked with Admin PIN (`"admin"` role).
- Mounts `GET /rest/syncds/audit?limit=100&verify=1` and `GET /rest/syncds/audit/export` (CSV/JSONL) in `syncds_routes.go`.

- [ ] **Step 1:** Write failing TDD tests in `lib/security/audit_test.go` (`TestAuditLogHashChainAndTamperDetection`, `TestAuditSecretRedaction`) verifying valid chains pass `VerifyChain()`, modified lines fail `VerifyChain()`, and passphrases/keys are redacted.
- [ ] **Step 2:** Write failing API tests in `lib/api/api_audit_test.go` verifying Viewer-role lock allows `GET /rest/system/status` (`200`) while blocking `POST /rest/config` / `POST /rest/system/daemon` (`403`) and recording denied attempts in audit log.
- [ ] **Step 3:** Implement `lib/security/audit.go`, update `quickLockManager` (`api_lock.go` + `api.go` middleware), and implement `api_audit.go`.
- [ ] **Step 4:** Run `go test -count=1 ./lib/security/... ./lib/api/...` — verify PASS.

### Task 3.2: 1-Click E2EE Untrusted Folder Wizard & Audit Viewer UI
**Files:**
- Create: `gui/default/syncthing/core/auditTrailModalView.html`
- Modify: `gui/default/syncthing/folder/editFolderModalView.html`, `gui/default/syncthing/core/quickLockOverlayView.html`, `gui/default/syncthing/syncds/securityLockService.js`, `gui/default/syncthing/syncds/insightsController.js`

**What it builds:**
- **E2EE Untrusted Peer Share Assistant** inside `editFolderModalView.html` -> Sharing tab: toggle **"Encrypt files for this untrusted peer"** beside any remote device, enter/generate a strong encryption password (strength meter + explicit copy confirmation + zero plaintext leakage warning), mapping cleanly to Syncthing's `folder.devices[].encryptionPassword` field!
- **Dual-Mode Lock Screen** (`Admin Unlock` / `Read-Only Viewer Unlock`) in `quickLockOverlayView.html` and top-bar lock badge (`Admin` / `Viewer Only`).
- **Audit Log Viewer Modal** (`auditTrailModalView.html`) showing timestamped action history, chain integrity badge (`Verified Intact` / `Tampered`), role filter, and 1-click JSONL/CSV export.

- [ ] **Step 1:** Wire `securityLockService.js` (`getAuditTrail`, `verifyAuditTrail`, `exportAuditTrail`, `unlock(pin, role)`).
- [ ] **Step 2:** Add E2EE helper + Viewer PIN settings + Audit Modal HTML & tests (`node --check`).

---

## Phase 4: Remote Alerting Engine (`lib/alerts/`), Telemetry, Localization & `v4.0.0-ds.1` Release

### Task 4.1: Multi-Channel Alert Dispatcher (`Telegram`, `Webhook`, `SMTP Email`)
**Files:**
- Create: `lib/alerts/dispatcher.go`, `lib/alerts/dispatcher_test.go`, `lib/api/api_alerts.go`, `lib/api/api_alerts_test.go`
- Modify: `lib/config/optionsconfiguration.go`, `lib/api/api.go`, `lib/api/syncds_routes.go`

**Interfaces:**
- Config persisted cleanly in `OptionsConfiguration`:
  ```go
  type AlertConfiguration struct {
      Enabled            bool     `json:"enabled" xml:"enabled"`
      CooldownMinutes    int      `json:"cooldownMinutes" xml:"cooldownMinutes" default:"15"`
      Triggers           []string `json:"triggers" xml:"trigger"` // "service_error","device_offline","conflict_new","disk_critical","update_available"
      TelegramEnabled    bool     `json:"telegramEnabled" xml:"telegramEnabled"`
      TelegramBotToken   string   `json:"telegramBotToken,omitempty" xml:"telegramBotToken"`
      TelegramChatID     string   `json:"telegramChatId,omitempty" xml:"telegramChatId"`
      WebhookEnabled     bool     `json:"webhookEnabled" xml:"webhookEnabled"`
      WebhookURL         string   `json:"webhookUrl,omitempty" xml:"webhookUrl"`
      WebhookSecret      string   `json:"webhookSecret,omitempty" xml:"webhookSecret"` // HMAC-SHA256 X-SyncDS-Signature
      EmailEnabled       bool     `json:"emailEnabled" xml:"emailEnabled"`
      SMTPHost           string   `json:"smtpHost,omitempty" xml:"smtpHost"`
      SMTPPort           int      `json:"smtpPort,omitempty" xml:"smtpPort" default:"587"`
      SMTPUsername       string   `json:"smtpUsername,omitempty" xml:"smtpUsername"`
      SMTPPassword       string   `json:"smtpPassword,omitempty" xml:"smtpPassword"`
      EmailTo            string   `json:"emailTo,omitempty" xml:"emailTo"`
  }
  ```
- Dispatcher deduplicates repeated alert keys (`DedupeKey`) within `CooldownMinutes`, signs webhooks with `HMAC-SHA256`, masks secrets when returning `GET /rest/syncds/alerts` (never echoes `telegramBotToken` or `smtpPassword` plaintext!), subscribes cleanly to `events.Logger` + periodic storage/conflict probes, and exposes `POST /rest/syncds/alerts/test`!

- [ ] **Step 1:** Write failing TDD tests in `lib/alerts/dispatcher_test.go` (`TestDispatcherCooldownDeduplication`, `TestWebhookHMACSignature`, `TestTelegramMockDelivery`, `TestSecretMasking`) using `httptest.NewServer`.
- [ ] **Step 2:** Run `go test ./lib/alerts/...` — verify fail.
- [ ] **Step 3:** Implement `lib/alerts/dispatcher.go`, extend `OptionsConfiguration` + `config_test.go` + `Copy()`, mount `GET/POST /rest/syncds/alerts` and `POST /rest/syncds/alerts/test`, and add UI tab/card in `settingsModalView.html`.
- [ ] **Step 4:** Run `go test -count=1 ./lib/alerts/... ./lib/config/... ./lib/api/...` — verify PASS.

### Task 4.2: Complete Translations, Documentation, Full Verification & `v4.0.0-ds.1` Release
**Files:**
- Modify: `gui/default/assets/lang/lang-ar.json`, `gui/default/assets/lang/lang-en.json`, `README.md`, `script/publish_release.ps1`

- [ ] **Step 1:** Add all Phase 0–4 keys to `lang-ar.json` & `lang-en.json`; assert 100% key parity (`missingAR: 0, missingEN: 0`) via Node script.
- [ ] **Step 2:** Run `node --check` on every `.js` file, `go run build.go assets`, `go vet ./...` across `windows/amd64`, `linux/amd64`, and `darwin/arm64`.
- [ ] **Step 3:** Run full Go test suites (`go test -count=1 ./lib/... ./cmd/syncthing/... ./cmd/sync-ds-setup/...`), verifying `0` failures.
- [ ] **Step 4:** Update `README.md` for `v4.0.0-ds.1` (Setup EXE instructions, `Ctrl+K` Search, E2EE Wizard, RBAC + Audit Log, Remote Alerts), commit cleanly, tag `v4.0.0-ds.1`, and publish signed multi-platform archives + `sync-ds-setup-windows-amd64-v4.0.0-ds.1.exe` + `SHA256SUMS` via `.\script\publish_release.ps1 -Version v4.0.0-ds.1`.

---

## Self-Review Checklist
- **Spec Coverage:** Covers all 4 user-approved tracks (`Setup EXE` in Phase 1, `UX/Search/Fleet` in Phase 2, `E2EE/RBAC/Audit` in Phase 3, `Alerts/Telemetry` in Phase 4) plus codebase modularization & Web Interface Guidelines audit in Phase 0.
- **No Unresolved Placeholders:** Every package path, struct, endpoint, CLI command, and test case name is explicitly defined without TBDs or vague descriptions.
- **Platform & Build Safety:** Verified build tools (`iscc`/`candle` absent on host → Pure-Go `cmd/sync-ds-setup` + `CGO_ENABLED=0`), keeping cross-platform builds clean.
