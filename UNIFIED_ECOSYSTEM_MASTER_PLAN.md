# Sync DS & Sync DS Monitor — Unified Ecosystem Master Plan

> **For agentic workers:** Execute phase-by-phase using TDD (Go `go test` + Kotlin `testDebugUnitTest`), Headless Chrome CDP UI verification (`gui/default/`), and signed dual GitHub releases (`Amr603241/Sync-DS` & `Amr603241/SyncDS-Monitor`).

**Goal:** Harden both auto-updaters to zero-failure reliability and deliver next-generation Windows (`Sync DS`) and Android (`Sync DS Monitor`) capabilities as one cohesive ecosystem.

**Architecture:** Go 1.24+ backend (`lib/upgrade/`, `lib/api/`, `lib/connections/`, `lib/security/`, `lib/fs/`) + AngularJS/Bootstrap 3 Web GUI (`gui/default/`) paired with a Kotlin/Jetpack Compose Android companion (`SyncDS-Monitor` using Hilt, Room, Retrofit/OkHttp, WorkManager, and Jetpack Glance).

---

## Global Constraints
- **Repositories:**
  - Windows / Core: `C:\Users\amr60\Videos\سينك\syncthing` (`github.com/Amr603241/Sync-DS`)
  - Android Monitor: `C:\Users\amr60\Videos\سينك\SyncDS-Monitor` (`github.com/Amr603241/SyncDS-Monitor`, `com.dataspace.syncds.monitor`, `minSdk = 26`, `targetSdk = 36`)
- **Security & Integrity:** No unsigned binary upgrades in production; SSRF host allowlist enforced on all upgrade HTTP calls; `X-API-Key` and `TOFU` SHA-256 certificate pins stored only in `EncryptedSharedPreferences`.
- **UX & Localization:** Full Arabic (`RTL`) + English (`LTR`) support across Web GUI (`IBM Plex Sans Arabic`) and Android (`values/strings.xml` + `values-ar/strings.xml`).

---

## Pillar 1: Bulletproof Dual Auto-Updater

### 1A. Windows Auto-Updater (`Sync DS`) — Root-Cause Fixes
**Audited Issues Found:**
1. **`cmd/syncthing/main.go:576-577` (CRITICAL Service Bug):** `initialAutoUpgradeCheck()` inside `runSyncthingApp()` calls `os.Exit(svcutil.ExitUpgrade.AsInt())` directly instead of returning `svcutil.ExitUpgrade`. Under Windows Service (`syncthingWindowsService.Execute` in `cmd/syncthing/service_windows.go:59-80`), this bypasses `launchDetachedServiceRestart()`, skips `svc.Stopped` notification to SCM, and leaks lockfiles.
2. **`cmd/syncthing/main.go:320` (Premature Cleanup / No Startup Rollback):** `serveCmd.Run` calls `cleanupOldUpgradeBinary()` *before* config load, DB open, or `app.Start()`, destroying `sync-ds.exe.old*` before verifying the new binary can boot. Rollback currently only exists for `os.Rename(fname, binary)` failure.
3. **`lib/upgrade/upgrade_supported.go:513, 653` (SSRF / Allowlist Bypass):** `fetchSHA256Sums` and `readRelease` use `tlsutil.ShortLivedHTTPClient.Do(req)` directly instead of `upgradeClientGet` (`ssrfSafeUpgradeClient` + `validateUpgradeURL`).
4. **`lib/upgrade/upgrade_supported.go:474-482, 822-829` & `script/publish_release.ps1` (Unsigned `SHA256SUMS` & Silent Fallback):** `SHA256SUMS` is unsigned; if `fetchSHA256Sums` fails, `upgradeTo` silently proceeds with `expectedSHA256 = ""`, and `verifyUpgrade` accepts binaries without `release.sig` when `shaVerified == true`.
5. **`lib/installer/installer.go:105-110` & `lib/tray/tray_windows.go` (Locks, UAC & Stale Registry):**
   - Non-admin interactive installs in `C:\Program Files\SyncDS` fail `writeBinary` / `moveBinaryToBackup` without UAC elevation.
   - `sync-ds.exe tray --tray-worker` locks `.old`/`.old.<ts>` until logoff.
   - `HKLM\...\Uninstall\SyncDS\DisplayVersion` (`lib/installer/installer_windows.go:231-255`) is not updated after in-app upgrades.
   - `restartMonitorWindows` (`cmd/syncthing/monitor.go:382-389`) omits `configureChildProc` (`CREATE_NO_WINDOW`).

**Fixes & Implementation:**
- **Files:** `cmd/syncthing/main.go`, `cmd/syncthing/monitor.go`, `cmd/syncthing/service_windows.go`, `lib/upgrade/upgrade_supported.go`, `lib/tray/tray_windows.go`, `lib/installer/installer_windows.go`, `script/publish_release.ps1`.
- Return `svcutil.ExitUpgrade` from `initialAutoUpgradeCheck` so `syncthingWindowsService.Execute` cleanly triggers `launchDetachedServiceRestart()`.
- Move `cleanupOldUpgradeBinary()` to **after** `app.Start()` + 15s healthy heartbeat (`MarkUpgradeHealthy()`), and add a pre-start crash-loop watchdog in `monitor.go` / `service_windows.go`: if a newly upgraded binary exits non-zero within 15s of upgrade, automatically restore `sync-ds.exe.old` -> `sync-ds.exe` and restart.
- Route `fetchSHA256Sums` and `readRelease` through `upgradeClientGet` (`validateUpgradeURL` + `ssrfSafeUpgradeClient`).
- Sign `SHA256SUMS` in `script/publish_release.ps1` (`SHA256SUMS.sig`) and require valid ECDSA `release.sig` (or signed `SHA256SUMS.sig`) in `verifyUpgrade` unless `STRELEASE_ALLOW_UNSIGNED` is explicitly set in dev builds.
- Signal `tray --tray-worker` to exit cleanly before `ExitUpgrade` and relaunch after service start; update `DisplayVersion` in registry on post-upgrade boot; add `HideConsole` to `restartMonitorWindows`.

### 1B. Android Auto-Updater (`Sync DS Monitor`) — Root-Cause Fixes
**Audited Issues Found in `AppUpdateManager.kt`, `AndroidManifest.xml`, `SettingsScreen.kt`, `DashboardScreen.kt`:**
1. **Missing `canRequestPackageInstalls()` Flow:** `REQUEST_INSTALL_PACKAGES` is declared in `AndroidManifest.xml`, but `AppUpdateManager.downloadAndInstall()` never checks `packageManager.canRequestPackageInstalls()`, causing silent OS blocks on Android 8+ instead of launching `Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES` and retaining a `downloadedApkReady` state to resume installation without re-downloading.
2. **Missing `User-Agent` Header:** `checkForUpdates()` omits `User-Agent` on `api.github.com` requests.
3. **Progress & Atomic File Bugs:** `body.contentLength().coerceAtLeast(1L)` jumps progress to `100%` immediately when `Content-Length` is `-1` (should fall back to `GithubAssetDto.size`); writes directly to `syncds-monitor-update.apk` instead of `.tmp` + atomic rename; emits unthrottled progress updates without `ensureActive()` cancellation checks.
4. **Asset Matching & Tag Parsing:** Picks the first `.apk` blindly without preferring `release`/matching non-debug/size > 0; strips `-` suffixes in `isNewerVersion` without checking `draft`/`prerelease` flags.
5. **Silent UI & Concurrency:** `AppUpdateState.error`, `releaseNotes`, and `latestVersion` are hidden in `SettingsScreen.kt` / `DashboardScreen.kt`; `SettingsScreen` lacks `LinearProgressIndicator` and "Up to date" feedback; no `Mutex` guards overlapping update checks.

**Fixes & Implementation:**
- **Files:** `core/update/AppUpdateManager.kt`, `ui/screens/settings/SettingsScreen.kt`, `ui/screens/dashboard/DashboardScreen.kt`, `ui/screens/dashboard/DashboardViewModel.kt`, `res/values/strings.xml`, `res/values-ar/strings.xml`.
- Add `Mutex`, explicit `User-Agent: SyncDS-Monitor/<version>`, `draft`/`prerelease` filtering, `assetSizeBytes` fallback for progress, `.tmp` atomic write + startup stale APK cleanup, `canRequestPackageInstalls()` check with `needsInstallPermission` state + `openInstallPermissionSettings()`, and full error/changelog/progress UI in both Dashboard and Settings.

### 1C. Sync DS Monitor Pairing & Connection Overhaul (`1C`)
- **Backend (`lib/api/api_pairing.go`, `lib/api/syncds_routes.go`):**
  - Enhance `POST /rest/noauth/monitor/pair` with per-IP rate limiting, 5-minute 6-digit PIN TTL validation, and full bundle payload (`lanUrl`, `wanUrl`, `apiKey`, `tlsCertSha256`, `deviceName`, `deviceID`) without prior API Key.
  - Add `GET /rest/syncds/monitor/qr` returning `syncds://pair?...` payload + QR metadata for 1-scan onboarding.
- **Android (`LanDiscoveryScanner.kt`, `TofuTrustManager.kt`, `MonitorRepository.kt`, `ServerSetupScreen.kt`):**
  - Support 1-step 6-digit PIN pairing that auto-pins `tlsCertSha256` and saves both `lanUrl` and `wanUrl` (`fallbackUrl`).
  - Speed up discovery via Android `NsdManager` (`_http._tcp` / `_syncthing._tcp` mDNS) + parallel Wi-Fi-only subnet scan with `400ms` timeout.
  - Clear Arabic error messages for certs/keys/timeouts with Retry button and instant LAN <-> WAN failover.

---

## Pillar 2: Sync DS Next-Gen Power Features (Windows)

### 2.1 Smart Virtual Files / On-Demand Sync (`On-Demand Hydration`)
- **Files (New/Modified):** `lib/fs/virtual_windows.go`, `lib/model/virtual_sync.go`, `lib/api/api_virtualfiles.go`, `lib/api/syncds_routes.go`, `gui/default/syncthing/folder/`.
- **Design:**
  - Integrate Windows Cloud Filter API (`cfapi.dll` placeholder registration for folders opted into `virtualMode: true`) or lightweight `.syncds-stub` placeholder metadata index.
  - Endpoints: `POST /rest/syncds/folders/virtual-mode`, `POST /rest/syncds/files/hydrate` (download on-demand), `POST /rest/syncds/files/dehydrate` (free local disk space while keeping remote availability), and idle auto-dehydration policy (`dehydrateAfterDays`).

### 2.2 Ransomware Shield & Instant Snapshots
- **Files (New/Modified):** `lib/security/ransomware_shield.go`, `lib/api/api_ransomware.go`, `lib/api/syncds_routes.go`, `lib/model/model.go`, `gui/default/index.html`.
- **Design:**
  - Real-time anomaly detector watching `FolderSummary` / `watchaggregator` events for mass-encryption signatures (burst rate of renames/deletes + high Shannon entropy + known ransomware extensions + optional hidden `.syncds-canary` decoy files).
  - On trigger: immediately **pause affected folder(s) & quarantine outbound sync**, fire high-priority alert (`alerts.Dispatcher` + Android push), record immutable audit event, and offer **1-Click Mass Restore** from `.stversions` (`lib/versioner/timeline.go`) + config snapshot.

### 2.3 Multi-Stream Turbo & Smart Relay Bypass
- **Files (New/Modified):** `lib/connections/punch.go`, `lib/connections/upgrader.go`, `lib/connections/multipath.go`, `lib/api/api_multipath.go`.
- **Design:**
  - Coordinated UDP/QUIC hole-punching (`punch.go`) using relay-assisted rendezvous signaling (`PeerPunchOffer` / `PeerPunchAck`) to establish direct `quic://` connections behind symmetric/cone NATs without UPnP.
  - Surface live active route (`LAN` / `QUIC Direct` / `TCP Direct` / `Relay`), RTT, and real-time throughput per peer in both Web GUI Topology and Android Monitor.

### 2.4 1-Scan Mobile Companion Bridge
- **Files (New/Modified):** `lib/api/api_pairing.go`, `lib/api/syncds_routes.go`, `gui/default/syncthing/syncds/pairingModalView.html`, `gui/default/syncthing/syncds/pairingService.js`.
- **Design:**
  - `GET /rest/syncds/monitor/qr` generates a signed/structured `syncds://pair?url=<lan>&fallback=<wan>&key=<apiKey>&cert=<tlsSha256>&name=<deviceName>` QR payload via `/qr/?text=...`.
  - Displayed as a dedicated **"ربط تطبيق الجوال (1-Scan QR)"** card inside `pairingModalView.html` alongside the 6-digit PIN (`POST /rest/noauth/monitor/pair`).

---

## Pillar 3: Sync DS Monitor Pro Capabilities (Android)

### 3.1 Remote File Browser & Instant Share
- **Backend (`lib/api/api_fs_picker.go` / `api_share_links.go`):** Add `GET /rest/syncds/fs/download` (streaming file download with `Range` support + path traversal guard) and `POST /rest/syncds/share/link` (time-limited, password-protected temporary share token).
- **Android (`SyncDsApiService.kt`, `MonitorRepository.kt`, `ui/screens/browser/FileBrowserScreen.kt`, `MainActivity.kt`):**
  - Hierarchical folder browser (`GET rest/db/browse`), search, file metadata, direct `@Streaming` download to app cache/Downloads with `FileProvider` open/share, and 1-tap temporary password-protected share link generator.

### 3.2 Full Remote Command Center
- **Android (`ui/screens/commands/CommandCenterScreen.kt`, `MonitorRepository.kt`, `SyncDsApiService.kt`):**
  - Wrap **all** mutating repository methods in `withFailover(...)` (`fallbackUrl` support) and surface structured Snackbar/Toast results (`HealthFixAllResultDto.actionsTaken`, errors).
  - Enforce `getLockStatus()` (`GET rest/noauth/lock`) admin vs viewer guard before mutating actions.
  - Add remote actions: Add/Configure Folder, Pair New Device via 6-digit PIN from phone (`postPairJoin` / `postGeneratePairPin`), Folder Pause/Resume, Custom Bandwidth & Turbo parameters (`maxSendKbps`, `maxRecvKbps`), Override/Revert folder state, and Remote Service Restart / Shutdown with confirmation dialog.

### 3.3 Android Home Screen Widgets (`Jetpack Glance`)
- **Files (New/Modified):** `gradle/libs.versions.toml`, `app/build.gradle.kts`, `AndroidManifest.xml`, `res/xml/syncds_widget_info.xml`, `ui/widget/SyncDsGlanceWidget.kt`, `data/local/MonitorEntities.kt` (extend cached throughput, online/total devices, turbo mode, path type).
- **Capabilities:** Live health ring/score, online/offline device counts, upload/download rates, active path badge (`LAN`/`WAN`), and 1-tap widget buttons for **Refresh** and **Toggle Turbo**.

### 3.4 Smart Incident Center (Actionable Notifications)
- **Files (New/Modified):** `worker/NotificationHelper.kt`, `worker/NotificationActionReceiver.kt`, `worker/FleetMonitorWorker.kt`, `domain/usecase/EvaluateFleetAlertsUseCase.kt`, `MainActivity.kt`, `AndroidManifest.xml`.
- **Fixes & Capabilities:**
  - Request runtime `POST_NOTIFICATIONS` permission on Android 13+ during onboarding & in Settings.
  - Use unique `server.id`-scoped notification IDs and deep-link `PendingIntent`s (`route = "issues"` / `"devices"`).
  - Add `.addAction(...)` buttons: **Fix All** / **Run Doctor** on `HEALTH_DROP`, **Urgent Sync Ping** on `OFFLINE_DEVICE`, and **Acknowledge** (`AlertHistoryDao.acknowledgeAll()`) on `NEW_CONFLICT` executed cleanly via `NotificationActionReceiver` + `OneTimeWorkRequest`.
  - Use `withFailover(...)` inside `FleetMonitorWorker.doWork()`.

---

## Pillar 4: Phased Implementation, TDD & Dual Release Roadmap

| Phase | Scope | Verification Gate |
| :--- | :--- | :--- |
| **Phase 1: Dual Auto-Updater** | Fix Windows `initialAutoUpgradeCheck` exit flow, post-boot health check + `.old` rollback, SSRF-safe checksum/sig verification, tray unlock, and Android `AppUpdateManager` (`canRequestPackageInstalls`, atomic `.tmp`, `User-Agent`, UI progress/errors). | `go test ./lib/upgrade/... ./cmd/syncthing/...` + `.\gradlew.bat testDebugUnitTest` |
| **Phase 2: 1-Scan Bridge, Remote Browser & Command Center** | Implement `GET /rest/syncds/monitor/qr`, `/rest/syncds/fs/download`, `/rest/syncds/share/link`, Android `FileBrowserScreen`, `CommandCenterScreen`, `withFailover` on all mutations, and `getLockStatus()` guard. | Go API tests + Android unit/MockWebServer tests + live LAN/WAN test |
| **Phase 3: Ransomware Shield, Relay Punch, Widgets & Actionable Alerts** | Implement `ransomware_shield.go` + 1-click `.stversions` restore, `punch.go` UDP/QUIC hole punching, Android `SyncDsGlanceWidget`, `NotificationActionReceiver`, and `POST_NOTIFICATIONS` flow. | Go security/connection tests + Android `assembleDebug` + CDP UI audit |
| **Phase 4: Virtual Files, Full CDP Audit & Signed Dual Releases** | Implement Windows On-Demand Virtual Files (`cfapi` / placeholder hydration), full RTL/LTR Dark/Light/OLED CDP audit on `gui/default/`, `script/publish_release.ps1` signed release (`Amr603241/Sync-DS`), and `Sync-DS-Monitor` APK release (`Amr603241/SyncDS-Monitor`). | Full `go test ./...`, `.\gradlew.bat testDebugUnitTest assembleDebug`, CDP 0-error check, both GitHub Releases live. |
