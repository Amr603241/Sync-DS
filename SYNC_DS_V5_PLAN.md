# Sync DS v5.0.0-ds.1 Implementation Plan

> **For agentic workers:** Follow strict TDD on every task (write failing test -> verify failure -> implement minimal clean code -> verify pass -> commit). Do not modify code outside the approved phase boundaries without user sign-off.

**Goal:** Deliver Sync DS **v5.0.0-ds.1** across four architectural pillars: (1) Next-Gen Live Topology UI, In-Flight Transfer Stream & Drag-Drop/Tab Progress; (2) Smart NAT Traversal, Relay-to-Direct Upgrade, Auto Network Profiles & <2s Zero-Config Discovery; (3) Dynamic Storage/BDP Puller Parallelism, Adaptive Content-Aware Compression & P2P Speed/Latency Benchmarking; and (4) 6-Digit Quick Pair PIN, Visual Folder Picker & Smart Folder Bundles + Auto-Ignore.

**Architecture:**
- **Backend Core (`lib/osutil`, `lib/protocol`, `lib/connections`, `lib/discover`, `lib/model`, `lib/diagnostics`, `lib/backup`, `lib/config`, `lib/api`):** Clean Ports & Adapters separation where platform probes (`disktype`, `netprofile`) expose cross-OS interfaces in `lib/osutil`, transport diagnostics/upgraders/benchmarks attach cleanly via existing QUIC/TCP TLS ALPN (`"bep/1.0"`, `"syncds-pair/1"`, `"syncds-bench/1"`) without opening new firewall ports or breaking compatibility with stock Syncthing nodes, and REST/SSE handlers under `/rest/syncds/*` follow Viewer secret redaction + CSRF + Admin authorization gates.
- **Frontend Workspace (`gui/default/syncthing/`, `gui/default/assets/css/`, `gui/default/assets/lang/`):** Modular AngularJS services/controllers (`topologyController.js`, `transfersController.js`, `pairingService.js`, `folderPickerService.js`) consuming live backend endpoints and SSE events, built on Design Tokens 2.0 (`tokens.css`) with full RTL/LTR logical CSS, keyboard navigation, `<button type="button">` native controls, `aria-label` accessibility, and `prefers-reduced-motion` support.

**Tech Stack:** Go 1.26+, `quic-go`, Syncthing BEP/Protobuf (`lz4`), Windows Win32/NLM APIs (`golang.org/x/sys/windows`), AngularJS 1.x, Design Tokens 2.0 (`CSS Custom Properties`), SVG/HTML5 Canvas, PowerShell release pipeline.

## Global Constraints
1. **Protocol Compatibility:** Keep `"bep/1.0"` 100% wire-compatible with Syncthing peers; new Sync DS v5 capabilities (`"syncds-pair/1"`, `"syncds-bench/1"`) MUST negotiate cleanly over TLS ALPN on the existing listen ports (`22000` TCP/UDP) and never reject stock `"bep/1.0"` peers.
2. **Security Boundaries:**
   - Every mutating `/rest/syncds/*` endpoint requires Admin + CSRF (`api_csrf.go`) + Quick Lock unlocked state; Viewer role remains strictly read-only and redacted (`CRIT-02`).
   - Quick Pair 6-Digit PINs (`10^6` space) MUST expire in `<= 5 minutes`, salt/hash PIN beacons (`SHA256` + nonce) on LAN multicast, verify mutual proof over authenticated TLS ALPN (`"syncds-pair/1"`), and auto-revoke after **5** failed verification attempts.
   - Visual Folder Picker and Drag-and-Drop path resolution MUST reject UNC injections/symlinks outside real local volumes when unsafe and sanitize all paths via `filepath.Clean` + symlink traversal checks (`TraversesSymlink`).
3. **Cross-Platform Builds:** Every package must compile cleanly under `GOOS=windows/amd64`, `GOOS=linux/amd64`, and `GOOS=darwin/arm64` (`go vet ./...` zero errors). OS-specific code uses `*_windows.go` / `*_linux.go` / `*_others.go` build-tag pairs in `lib/osutil`.
4. **Frontend Quality & Parity:** All new JS files must pass `node --check`; all new UI strings MUST maintain 100% EN/AR key parity in `lang-en.json` / `lang-ar.json` with `{{var}}` interpolation; follow `web-design-guidelines` (`<button type="button">`, visible `:focus-visible`, `rel="noopener noreferrer"`).

## Review Focus (Top 5 Real-World Failure Modes)
1. **6-Digit PIN Brute-Force or Cross-Subnet Confusion:** An attacker on shared Wi-Fi attempting rapid guesses against a 6-digit PIN, OR a user on WAN typing only 6 digits expecting Internet routing without an endpoint/relay hint. *Mitigation & Test:* Enforce global 5-attempt lockout + 5-min TTL + PAKE/HMAC challenge in `pairing_test.go`, and clearly separate `LAN Instant PIN` (zero-config multicast) from `WAN Pairing Code` (`PIN@Endpoint` / `STINV1`).
2. **Dynamic Puller Over-Allocating Memory on HDD / Low-RAM Hosts:** Auto-tuning `PullerMaxPendingKiB` up for high-BDP links could OOM 4 GiB machines or thrash spinning HDDs if storage detection misclassifies USB/HDD as NVMe. *Mitigation & Test:* Cap dynamic budget using available physical RAM + strict per-class ceilings (`HDD <= 8 MiB`, `SSD <= 32 MiB`, `NVMe <= 64 MiB`) and unit-test clamp bounds in `puller_tuner_test.go`.
3. **Adaptive Compression Mismatch / Map Growth on High-Throughput Streams:** Tracking `req.ID -> filename` in `rawConnection` could leak memory if a peer drops mid-request or returns errors out of order. *Mitigation & Test:* Delete entry on response write AND prune/evict stale request metadata; verify bounded map size and zero race under `-race` in `compression_smart_test.go`.
4. **Metered Hotspot Thrashing / Ping-Pong:** Flaky Wi-Fi/hotspot reconnects triggering rapid profile flips (`unlimited` -> `eco` -> `unlimited`) every few seconds. *Mitigation & Test:* Add hysteresis (`>= 15s` stability window) + explicit manual lock/snooze override tested in `netprofile_test.go`.
5. **Relay-to-Direct Probe Flooding or Dropping Live Transfers:** Aggressive relay-to-direct probing spawning redundant dial storms or tearing down an active transfer before the direct connection completes Hello & outperforms cutoff. *Mitigation & Test:* Probe only when active connection is `relay`, bounded by per-device backoff (`30s -> 2m -> 5m`), and rely on existing `closeWorsePriorityConnectionsLocked` handoff so active transfers drain smoothly.

---

## Phased Architecture & Implementation Tasks

---

### Phase 0: Cross-OS Hardware/Network Probes & Protocol Hooks (`lib/osutil`, `lib/protocol`, `lib/config`)

#### Task 0.1: Storage Class Detector (`NVMe` / `SSD` / `HDD` / `Network`)
**Files:**
- Create: `lib/osutil/disktype.go`, `lib/osutil/disktype_windows.go`, `lib/osutil/disktype_linux.go`, `lib/osutil/disktype_others.go`
- Test: `lib/osutil/disktype_test.go`

**Interfaces:**
- Produces:
  ```go
  type StorageClass string
  const (
      StorageNVMe    StorageClass = "nvme"
      StorageSSD     StorageClass = "ssd"
      StorageHDD     StorageClass = "hdd"
      StorageNetwork StorageClass = "network"
      StorageUnknown StorageClass = "unknown"
  )
  func DetectStorageClass(path string) StorageClass
  ```
  - Windows (`disktype_windows.go`): checks UNC/remote (`GetDriveTypeW == DRIVE_REMOTE` -> `StorageNetwork`), opens volume handle `\\.\X:` with `IOCTL_STORAGE_QUERY_PROPERTY` (`StorageDeviceSeekPenaltyProperty` + `StorageAdapterProperty` bus type `BusTypeNvme` -> `StorageNVMe` vs `NoSeekPenalty` -> `StorageSSD` vs `StorageHDD`), falling back gracefully to `StorageUnknown` without admin rights.
  - Linux (`disktype_linux.go`): resolves block device `/sys/block/<dev>/queue/rotational` and `nvme*` prefix (`nvme` -> `StorageNVMe`, `rotational==0` -> `StorageSSD`, `rotational==1` -> `StorageHDD`).

- [ ] **Step 1:** Write failing unit tests in `lib/osutil/disktype_test.go` testing temp path classification, UNC path -> `StorageNetwork`, and fallback behavior on invalid/non-existent paths.
- [ ] **Step 2:** Verify `go test -count=1 ./lib/osutil/...` fails (`undefined: DetectStorageClass`).
- [ ] **Step 3:** Implement `disktype*.go` across Windows, Linux, and `others`.
- [ ] **Step 4:** Verify `go test -count=1 ./lib/osutil/...` and cross-OS `go vet ./...` pass cleanly.

#### Task 0.2: OS Network Profile Classifier (LAN / Home / Metered Hotspot)
**Files:**
- Create: `lib/osutil/netprofile.go`, `lib/osutil/netprofile_windows.go`, `lib/osutil/netprofile_others.go`
- Test: `lib/osutil/netprofile_test.go`

**Interfaces:**
- Produces:
  ```go
  type NetworkCategory string
  const (
      NetOfficeLAN NetworkCategory = "office_lan"
      NetHome      NetworkCategory = "home"
      NetMetered   NetworkCategory = "metered"
      NetUnknown   NetworkCategory = "unknown"
  )
  type NetworkSnapshot struct {
      Category    NetworkCategory `json:"category"`
      Metered     bool            `json:"metered"`
      Interface   string          `json:"interface,omitempty"`
      ProfileName string          `json:"profileName,omitempty"`
      PrivateLAN  bool            `json:"privateLAN"`
  }
  func DetectNetworkSnapshot(ctx context.Context) NetworkSnapshot
  ```
  - Windows (`netprofile_windows.go`): inspects active non-loopback interfaces + Network Cost / Metered flags (`GetConnectionCost` / NLM COM or registry `OverDataLimit` / `DefaultMediaCost` + common tethering adapter hints e.g. USB RNDIS / Mobile Broadband `WWAN` / iPhone/Android tethering) and network domain/subnet category (`DomainAuthenticated` -> `NetOfficeLAN`, `Private` -> `NetHome`).

- [ ] **Step 1:** Write table-driven tests in `lib/osutil/netprofile_test.go` for classifier logic (metered adapter / cost -> `NetMetered`, domain LAN -> `NetOfficeLAN`, private Wi-Fi/ethernet -> `NetHome`, stability hysteresis helper).
- [ ] **Step 2:** Verify test failure before implementation.
- [ ] **Step 3:** Implement `netprofile*.go` with safe timeouts and non-blocking detection.
- [ ] **Step 4:** Verify tests & cross-OS `go vet ./...` pass.

#### Task 0.3: Adaptive Smart Compression (`CompressionAuto`) in BEP Protocol & Config
**Files:**
- Modify: `lib/config/compression.go` (or locate exact `Compression` enum file — verify exact path before editing), `lib/protocol/protocol.go`
- Create: `lib/protocol/compression_smart.go`
- Test: `lib/protocol/compression_smart_test.go`

**Interfaces:**
- Consumes: `bep.Request{ID, Name}`, `bep.Response{ID, Data}` in `lib/protocol/protocol.go`.
- Produces:
  - `CompressionAuto` config value (`"auto"`, mapped to `CompressionMetadata` when advertised in `ClusterConfig` to legacy Syncthing nodes, while enabling per-response smart LZ4 in `rawConnection` for v5 peers/local responses).
  - Bounded concurrent tracker (`pendingReqNames map[int32]string` with mutex + `sync` cleanup on completion/close + cap `maxTrackedRequests = 8192`) in `rawConnection` so `handleRequest` / `writeMessage` knows the file extension of `*bep.Response` by `msg.Id`.
  - `ShouldCompressFilename(name string) bool`: returns `true` for high-entropy-benefit formats (`.sql`, `.json`, `.xml`, `.csv`, `.txt`, `.log`, `.yaml`, `.yml`, `.md`, `.svg`, `.html`, `.css`, `.js`, `.ts`, `.go`, `.tar`, `.bmp`, `.wav`, `.db`, `.sqlite`) and `false` for already-compressed / binary media (`.zip`, `.7z`, `.rar`, `.gz`, `.bz2`, `.xz`, `.zst`, `.lz4`, `.mp4`, `.mkv`, `.avi`, `.mov`, `.mp3`, `.aac`, `.flac`, `.jpg`, `.jpeg`, `.png`, `.webp`, `.heic`, `.pdf`, `.docx`, `.xlsx`, `.pptx`, `.exe`, `.dll`).

- [ ] **Step 1:** Write failing tests in `lib/protocol/compression_smart_test.go` verifying extension matrix, bounded map cleanup on `Response` write, and wire compatibility with `CompressionNever`/`Metadata`/`Always`.
- [ ] **Step 2:** Verify test fails.
- [ ] **Step 3:** Implement `compression_smart.go`, wire `CompressionAuto` into `lib/config` + `shouldCompressMessage` in `lib/protocol/protocol.go`.
- [ ] **Step 4:** Verify `go test -race -count=1 ./lib/protocol/... ./lib/config/...` passes.

---

### Phase 1: High-Throughput Engine, P2P Benchmark & Smart Connectivity (`lib/model`, `lib/connections`, `lib/discover`, `lib/diagnostics`)

#### Task 1.1: Dynamic Parallelism, Storage/BDP Puller Tuner & Optimal Block Size Advisor
**Files:**
- Create: `lib/model/puller_tuner.go`
- Modify: `lib/model/folder_sendrecv.go` (dynamic limiter wrapper around `pullerRoutine`), `lib/config/folderconfiguration.go` (`AutoTunePuller bool` + `BlockSizePreset string`)
- Test: `lib/model/puller_tuner_test.go`

**Interfaces:**
- Consumes: `osutil.DetectStorageClass`, link RTT & type (`LAN`/`WAN`/`Relay`) from `connections.Service` / `model`.
- Produces:
  ```go
  type PullerTuning struct {
      StorageClass    osutil.StorageClass `json:"storageClass"`
      LinkClass       string              `json:"linkClass"`
      PendingKiB      int                 `json:"pendingKiB"`
      Copiers         int                 `json:"copiers"`
      MaxWrites       int                 `json:"maxWrites"`
      RecommendedMode string              `json:"recommendedMode"`
  }
  func ComputePullerTuning(storage osutil.StorageClass, linkClass string, rttMs float64, ramMiB uint64) PullerTuning
  ```
  - Rules: `HDD` + `LAN` -> moderate parallelism (`Copiers: 2`, `MaxWrites: 8`, `PendingKiB: 4096`) to eliminate disk seek thrashing; `NVMe` + `LAN` -> high pipeline (`Copiers: 4..8`, `MaxWrites: 32..64`, `PendingKiB: 32768` capped safely by host RAM); `WAN` high-RTT -> scales `PendingKiB` using Bandwidth-Delay Product (`>= 16384 KiB` on SSD/NVMe) so pipeline stays saturated; `Relay` -> conservative `2048 KiB`.
  - Updates `sendReceiveFolder` puller semaphore dynamically via `semaphore.ChangeCapacity(newCap)` between/during iterations without dropping in-flight blocks.

- [ ] **Step 1:** Write failing tests in `lib/model/puller_tuner_test.go` covering HDD vs NVMe vs Low-RAM safety caps and dynamic semaphore resizing.
- [ ] **Step 2:** Run `go test ./lib/model/...` to verify failure.
- [ ] **Step 3:** Implement `puller_tuner.go` and hook into `sendReceiveFolder` + `FolderConfiguration`.
- [ ] **Step 4:** Verify `go test -race -count=1 ./lib/model/...` passes.

#### Task 1.2: Adaptive Transport, Relay-to-Direct Upgrader & NAT Root-Cause Advisor
**Files:**
- Create: `lib/connections/upgrader.go`, `lib/diagnostics/nat_diag.go`
- Modify: `lib/connections/service.go` (expose per-connection RTT from `quic-go` / probe stats + trigger relay-to-direct upgrade pass), `lib/connections/quic_misc.go` (expose `SmoothedRTT() time.Duration` on `quicTlsConn`), `lib/diagnostics/fleet.go` (add `RTTMs float64`, `DirectBlockReason string`, `FixAction string` to `FleetDevice`)
- Test: `lib/connections/upgrader_test.go`, `lib/diagnostics/nat_diag_test.go`

**Interfaces:**
- Produces:
  - `ClassifyDirectFailure(natType string, dialErrs map[string]string, opts config.OptionsConfiguration, lan bool) (reasonCode string, fixAction string)` returning exact actionable codes: `"symmetric_nat"`, `"firewall_blocked"`, `"upnp_disabled"`, `"no_external_addr"`, `"relay_only_config"`.
  - Active relay upgrade ticker inside `connections.service`: for any peer currently connected ONLY via `relay`, bypasses passive long cooldown up to a capped backoff (`30s -> 60s -> 180s -> 300s`) and probes available direct `quic` / `tcp` endpoints; manual `ForceDirectUpgrade(deviceID)` triggers immediate discovery re-lookup + parallel direct dial (`scheduleDialNow`).

- [ ] **Step 1:** Write failing unit tests for NAT failure classification (`nat_diag_test.go`) and relay-upgrade eligibility/backoff (`upgrader_test.go`).
- [ ] **Step 2:** Verify failure.
- [ ] **Step 3:** Implement `upgrader.go`, `nat_diag.go`, and extend `connections.service` + `FleetSummary`.
- [ ] **Step 4:** Verify `go test -count=1 ./lib/connections/... ./lib/diagnostics/...` passes.

#### Task 1.3: Zero-Config Instant Discovery Burst (`< 2s` LAN/WAN Handoff) & Auto Network Profile Switcher Loop
**Files:**
- Modify: `lib/discover/local.go` (`TriggerAnnounce()` channel on `localClient`), `lib/discover/manager.go` (`TriggerRefresh(deviceID)`), `lib/api/api_profiles.go` (add `AutoSwitch bool`, `ProfileMappings` for `office_lan` / `home` / `metered`, 15s hysteresis background watcher hooked to `osutil.DetectNetworkSnapshot`)
- Test: `lib/discover/trigger_test.go`, `lib/api/api_profiles_auto_test.go`

**Interfaces:**
- Consumes: `osutil.DetectNetworkSnapshot`, `config.Wrapper`, `connections.Service`.
- Produces: `discover.Manager.TriggerRefresh(deviceID protocol.DeviceID)` waking both local UDP broadcast and global announce/lookup immediately; `AutoProfileManager` applying mapped `MaxSendKbps`/`MaxRecvKbps`/`LimitBandwidthInLan` when OS network category flips and manual override is not active.

- [ ] **Step 1:** Write failing tests verifying immediate multicast trigger (`trigger_test.go`) and network-flip hysteresis + profile application (`api_profiles_auto_test.go`).
- [ ] **Step 2:** Verify failure.
- [ ] **Step 3:** Implement triggers and auto-profile switcher.
- [ ] **Step 4:** Verify `go test -count=1 ./lib/discover/... ./lib/api/...` passes.

#### Task 1.4: Peer-to-Peer Speed & Latency Benchmark Stream (`ALPN "syncds-bench/1"`)
**Files:**
- Create: `lib/connections/benchmark.go`
- Modify: `lib/connections/service.go` (route TLS ALPN `"syncds-bench/1"` on incoming listeners + provide `BenchmarkDevice(ctx, deviceID, duration, direction)`), `lib/connections/quic_listen.go`, `lib/connections/tcp_listen.go` (accept multi-ALPN `NextProtos: ["bep/1.0", "syncds-pair/1", "syncds-bench/1"]`)
- Test: `lib/connections/benchmark_test.go`

**Interfaces:**
- Produces:
  ```go
  type BenchmarkResult struct {
      DeviceID      string    `json:"deviceID"`
      Transport     string    `json:"transport"`
      PingCount     int       `json:"pingCount"`
      MinRTTMs      float64   `json:"minRttMs"`
      AvgRTTMs      float64   `json:"avgRttMs"`
      P95RTTMs      float64   `json:"p95RttMs"`
      JitterMs      float64   `json:"jitterMs"`
      UploadMbps    float64   `json:"uploadMbps"`
      DownloadMbps  float64   `json:"downloadMbps"`
      BytesMeasured int64     `json:"bytesMeasured"`
      DurationMs    int64     `json:"durationMs"`
      MeasuredAt    time.Time `json:"measuredAt"`
  }
  func (s *service) BenchmarkDevice(ctx context.Context, deviceID protocol.DeviceID, duration time.Duration) (BenchmarkResult, error)
  ```
  - Protocol framing: binary JSON request header (`mode: "ping" | "up" | "down", durationMs, maxBytes <= 256 MiB, authDeviceID verified via mTLS peer cert!`) followed by 64 KiB pooled buffer burst with zero disk writes. Only configured, non-paused paired devices are allowed to connect over `"syncds-bench/1"`.

- [ ] **Step 1:** Write failing end-to-end TLS loopback test in `lib/connections/benchmark_test.go` testing echo RTT, upload/download throughput cap enforcement, and rejection of unpaired DeviceIDs.
- [ ] **Step 2:** Verify failure.
- [ ] **Step 3:** Implement `benchmark.go` and ALPN routing in `connections`.
- [ ] **Step 4:** Verify `go test -race -count=1 ./lib/connections/...` passes.

---

### Phase 2: 6-Digit Quick Pair PIN, Visual Folder Picker, Smart Bundles & Live Transfer API (`lib/backup`, `lib/diagnostics`, `lib/api`)

#### Task 2.1: 6-Digit Quick Pair PIN Manager & `"syncds-pair/1"` Exchange
**Files:**
- Create: `lib/backup/pairing.go`, `lib/connections/pairing_alpn.go`, `lib/api/api_pairing.go`
- Modify: `lib/discover/local.go` (optional ephemeral `SyncDSPairBeacon` carrying ONLY salted `SHA256(pin + nonce)` + device name + listen addrs while a PIN is active), `lib/api/syncds_routes.go`
- Test: `lib/backup/pairing_test.go`, `lib/api/api_pairing_test.go`

**Interfaces:**
- Produces:
  - `POST /rest/syncds/pair/pin` (Admin+CSRF) -> creates 6-digit PIN (`TTL: 300s`, `MaxAttempts: 5`), returns `{ pin, expiresAt, wanCode, lanBeaconActive }` + triggers immediate `local.TriggerAnnounce()`.
  - `DELETE /rest/syncds/pair/pin` -> revokes active PIN immediately.
  - `POST /rest/syncds/pair/join` (Admin+CSRF) `{ pin, hostHint?, bundleIDs? }` -> finds matching active LAN beacon via `SHA256(pin+nonce)` (or dials `hostHint` directly for WAN), runs salted challenge-response over TLS ALPN `"syncds-pair/1"`, adds peer DeviceID + listen addresses on BOTH sides cleanly (with user-approved folder bundle sharing if selected).

- [ ] **Step 1:** Write failing TDD tests (`pairing_test.go`, `api_pairing_test.go`) validating PIN generation, TTL expiry, 5-attempt brute-force lockout, salted beacon lookup without exposing raw PIN, and mutual config insertion.
- [ ] **Step 2:** Verify failure.
- [ ] **Step 3:** Implement `pairing.go`, `pairing_alpn.go`, `api_pairing.go`, and LAN beacon hook.
- [ ] **Step 4:** Verify `go test -race -count=1 ./lib/backup/... ./lib/connections/... ./lib/discover/... ./lib/api/...` passes.

#### Task 2.2: Visual Folder Picker, Stats Preview & Smart Auto-Ignore Scanner
**Files:**
- Create: `lib/diagnostics/ignore_suggest.go`, `lib/api/api_fs_picker.go`
- Modify: `lib/api/syncds_routes.go`
- Test: `lib/diagnostics/ignore_suggest_test.go`, `lib/api/api_fs_picker_test.go`

**Interfaces:**
- Produces:
  - `GET /rest/syncds/fs/browse?path=<dir>` (Admin): returns logical drives (`C:\`, `D:\` on Windows; `/` + `$HOME` on Unix), quick bookmarks (`Home`, `Desktop`, `Documents`, `Downloads`), sorted subdirectories, parent path, and permission flags (`writable`, `alreadyConfigured`).
  - `POST /rest/syncds/fs/inspect` (Admin+CSRF) `{ path, maxScanMs }`: bounded non-blocking walk (`<= 1500ms` / `<= 25,000` entries cap so huge disks never stall) returning `{ exists, totalBytes, fileCount, dirCount, truncated, storageClass, suggestedIgnores[] }`.
  - `SuggestIgnorePatterns(root string, sample []WalkSample) []IgnoreSuggestion` detecting heavy transient/temp trees (`node_modules`, `.git`, `__pycache__`, `.vs`, `target`, `bin/obj`, `*.tmp`, `~$*`, `Thumbs.db`, `*.vhdx`, `*.iso`) with estimated reclaimable bytes.

- [ ] **Step 1:** Write failing tests in `ignore_suggest_test.go` and `api_fs_picker_test.go` including UNC/symlink/traversal safety checks and scan time cap.
- [ ] **Step 2:** Verify failure.
- [ ] **Step 3:** Implement `ignore_suggest.go` & `api_fs_picker.go` reusing `osutil.TraversesSymlink` and `osutil.DetectStorageClass`.
- [ ] **Step 4:** Verify `go test -count=1 ./lib/diagnostics/... ./lib/api/...` passes.

#### Task 2.3: Smart Folder Bundles, Live Transfer Stream & Link Upgrade/Benchmark Endpoints
**Files:**
- Create: `lib/backup/bundles.go`, `lib/api/api_transfers.go`
- Modify: `lib/config/optionsconfiguration.go` (`FolderBundles []FolderBundleConfig`), `lib/api/syncds_routes.go`, `lib/api/api_diagnostics.go`
- Test: `lib/backup/bundles_test.go`, `lib/api/api_transfers_test.go`

**Interfaces:**
- Produces REST endpoints (Admin/Viewer rules per Global Constraints):
  - `GET /rest/syncds/transfers/live`: returns `{ inFlight: [...], queued: [...], totalActiveBytesPerSec, folderStats }` combining `model.FolderProgress` / `ConnectionStats` / `queue.Jobs` per-file progress & computed B/s rate.
  - `POST /rest/syncds/transfers/boost` `{ folder, file }` (Admin+CSRF): calls `model.BringToFront(folder, file)` and returns updated queue.
  - `GET /rest/syncds/bundles`, `POST /rest/syncds/bundles`, `POST /rest/syncds/bundles/share` (Admin+CSRF): create reusable bundles (`{ id, name, folderIDs[], compressionMode, autoTune }`) and share all member folders with target `deviceIDs[]` in 1 config commit.
  - `POST /rest/syncds/devices/upgrade-link` `{ deviceID, fixFirewall }` (Admin+CSRF): triggers `connections.ForceDirectUpgrade(deviceID)` (+ optional UAC firewall/UPnP re-announce) and returns updated `DeviceHealth`.
  - `POST /rest/syncds/devices/benchmark` `{ deviceID, durationS }` (Admin+CSRF): runs `connections.BenchmarkDevice`, updates cached `RTTMs`/`MeasuredMbps` in `FleetSummary`, returns `BenchmarkResult`.

- [ ] **Step 1:** Write failing tests in `bundles_test.go` and `api_transfers_test.go` verifying RBAC (`Viewer` denied on mutating routes), CSRF checks, bundle bulk-sharing, queue priority boost, and live transfer stream payload.
- [ ] **Step 2:** Verify failure.
- [ ] **Step 3:** Implement `bundles.go`, `api_transfers.go`, and wire routes into `syncds_routes.go`.
- [ ] **Step 4:** Verify `go test -count=1 ./lib/backup/... ./lib/api/...` passes.

---

### Phase 3: Next-Gen UI (`Live Topology Map`, `Live Transfer Stream`, `Quick Pair PIN`, `Visual Folder Picker`, `Tab Progress & Drag-Drop`)

#### Task 3.1: Live Transfer Stream Panel, Favicon/Tab Progress & Drag-and-Drop Folder Zone
**Files:**
- Create: `gui/default/syncthing/syncds/transfersController.js`, `gui/default/syncthing/syncds/tabProgressService.js`, `gui/default/syncthing/syncds/topologyView.html`
- Modify: `gui/default/index.html` (add `Live Topology` / `Transfers` workspace navigation, mini live stream bar in Overview, Drag-and-Drop drop overlay, `<script>` tags), `gui/default/assets/css/syncds-features.css`, `gui/default/assets/lang/lang-en.json`, `gui/default/assets/lang/lang-ar.json`

**Key UX Details:**
- **Favicon & Tab Title Progress (`tabProgressService.js`):** Renders a dynamic 32x32 `<canvas>` favicon ring in Sync DS Cobalt/Cyan when overall sync < 100% and sets `document.title = '[42%] Sync DS'`, restoring clean mark on completion (with throttled redraws `>= 1s` to avoid main-thread churn).
- **Live Transfer Stream:** Polls/subscribes SSE `DownloadProgress` + `/rest/syncds/transfers/live`, displaying each active file (`name`, `folder`, `peer`, `progressBar`, `speed`, `compression badge`), plus queued files with a **`Boost` (`أولوية قصوى`)** `<button type="button">` calling `POST /rest/syncds/transfers/boost`.
- **Drag-and-Drop Folder Zone:** Dropping a folder onto the workspace dropzone captures the directory name (`DataTransferItem.webkitGetAsEntry()`) and opens the **Add Folder + Visual Folder Picker** pre-searched to that folder name (explaining clearly why browser security requires 1-click drive confirmation if multiple matches exist).

- [ ] **Step 1:** Implement `tabProgressService.js` and `transfersController.js`, keeping all strings in `lang-en.json` and `lang-ar.json` with 100% key parity.
- [ ] **Step 2:** Verify JS syntax (`node --check`) and EN/AR key parity.

#### Task 3.2: Interactive Network Topology Map & Smart Network/Speed Controls
**Files:**
- Create: `gui/default/syncthing/syncds/topologyController.js`, `gui/default/syncthing/core/benchmarkModalView.html`
- Modify: `gui/default/index.html`, `gui/default/syncthing/syncds/fleetController.js`, `gui/default/assets/css/syncds-features.css`

**Key UX Details:**
- **Interactive SVG Topology Canvas (`topologyView.html` + `topologyController.js`):** Renders local hub node (`thisDevice`) at center and paired peers radially grouped with shared folder links, color-coded orthogonal/curved paths (`LAN` emerald, `QUIC/WAN` cobalt, `Relay` amber dashed, `Offline` muted), live directional transfer pulse dots (`↑`/`↓` disabled automatically under `prefers-reduced-motion: reduce`), inline RTT (`1.4 ms`) and speed badges (`412 Mbps`).
- **Click-to-Inspect Drawer / Actions:** Clicking any peer edge or node shows NAT root-cause diagnosis (`Symmetric NAT` / `Firewall` / `UPnP`) + **`Fix & Upgrade Direct`** button, **`Run Speed & Latency Test`** button (opening live P2P benchmark widget), and quick toggle for **Auto Network Profile Switcher** (`Office LAN` / `Home` / `Metered Hotspot`).

- [ ] **Step 1:** Build responsive SVG topology & node inspector drawer with keyboard focus navigation (`role="button"`/`<button>` nodes, `:focus-visible`, RTL-safe coordinates).
- [ ] **Step 2:** Verify `node --check` and layout responsiveness at `1440x900` & `390x844`.

#### Task 3.3: 6-Digit Quick Pair PIN Wizard, Visual Folder Picker Modal & Smart Folder Bundles UI
**Files:**
- Create: `gui/default/syncthing/syncds/pairingService.js`, `gui/default/syncthing/syncds/folderPickerModalView.html`, `gui/default/syncthing/syncds/bundlesModalView.html`
- Modify: `gui/default/syncthing/device/editDeviceModalView.html` (add **6-Digit Quick Pair PIN** tab/panel alongside Nearby LAN + `STINV1` + QR), `gui/default/syncthing/folder/editFolderModalView.html` (**Browse Folders Visually** button + live size/file preview + **Smart Auto-Ignore** suggestion chips + **Auto Storage/BDP Tuning** toggle + **Smart Compression (`auto`)** selector)
- Modify: `gui/default/assets/lang/lang-en.json`, `gui/default/assets/lang/lang-ar.json`, `gui/default/index.html`

**Key UX Details:**
- **6-Digit Quick Pair UI:** Split cleanly into two clear actions: **"Generate 6-Digit PIN"** (shows large tabular `482 · 915` countdown timer + copyable WAN hint) and **"Enter Peer's 6-Digit PIN"** (6-slot accessible input / single numeric input with instant auto-submit & bundle selection).
- **Visual Folder Picker Modal:** Drive pills (`C:\`, `D:\`, Network), Desktop/Documents/Downloads shortcuts, breadcrumb trail, live folder item count + size preview bar, storage class badge (`NVMe SSD` / `HDD`), and 1-click **"Apply Smart Auto-Ignores"** checkboxes.

- [ ] **Step 1:** Implement `pairingService.js`, `folderPickerModalView.html`, `bundlesModalView.html`, and wire into device/folder modals.
- [ ] **Step 2:** Verify `node --check` on all `.js` files, JSON parity on `lang-en.json`/`lang-ar.json`, and `web-design-guidelines` compliance.

---

### Phase 4: Integration, Cross-OS Verification, Live Screenshot & Official Release (`v5.0.0-ds.1`)

- [ ] **Step 1:** Run JS syntax check across all `gui/default/syncthing/**/*.js`, i18n EN/AR parity validation, and `go run build.go assets`.
- [ ] **Step 2:** Run `go vet ./...` for `windows/amd64`, `linux/amd64`, and `darwin/arm64`.
- [ ] **Step 3:** Run `go test -race -count=1 ./lib/osutil/... ./lib/protocol/... ./lib/connections/... ./lib/discover/... ./lib/model/... ./lib/diagnostics/... ./lib/backup/... ./lib/config/... ./lib/api/... ./cmd/...`.
- [ ] **Step 4:** Spin up isolated local `sync-ds.exe` verification instance, test live topology, 6-digit PIN pairing, visual picker, live transfer stream, and P2P benchmark; capture refreshed screenshots if requested.
- [ ] **Step 5:** Commit to `main`, tag `v5.0.0-ds.1`, and publish multi-platform signed release via `.\script\publish_release.ps1`.
