# Sync DS v4.1 — Complete UI/UX Redesign & Frictionless Flow Plan

> **Status:** Design & Architecture Specification (awaiting user approval before editing code)  
> **Skills Applied:** `frontend-design`, `ui-ux-pro-max`, `web-design-guidelines`, `writing-plans`, `architecture-patterns`  
> **Target Stack:** Go `embed.FS` (`go run build.go assets`), AngularJS `1.x`, Bootstrap 3 grid/modal primitives + CSS Custom Properties (`tokens.css` / `themes`), `CGO_ENABLED=0`  
> **Global Compatibility Rules:** Zero breaking changes to `SyncDS*Service` / `SyncthingController` `$scope` bindings; `100%` parity between `gui/default/assets/lang/lang-en.json` and `lang-ar.json`; full `RTL` (`dir="rtl"`) and `LTR` (`dir="ltr"`) symmetry; responsive down to `375px` mobile; no external bundler/npm runtime required.

---

## 1. Repository Audit Summary & Pain Points

Inspecting `gui/default/index.html` (`1461` lines), `gui/default/assets/css/tokens.css` (`97` lines), `overrides.css` (`1777` lines), `syncds-features.css` (`993` lines), `gui/{light,dark,black}/assets/css/theme.css`, `editDeviceModalView.html` (`399` lines), `editFolderModalView.html` (`553` lines), and `syncthingController.js` (`4257` lines) revealed the core UX friction points:

1. **Bootstrap 3 Stacked Long-Page Monolith (`index.html`):**
   - Overview KPIs, `Folders`, `This Device`, `Remote Devices`, alerts, and tools all stack vertically on a single scrolling page (`col-md-6` + `col-md-6`).
   - Users must scroll past all folders/devices or open nested `Actions` / `Settings` dropdowns to reach Security Audit Trail, Conflict Manager, Analytics, Backup & Recovery, or Alerts.
   - Heavy Bootstrap `.panel-default`, `.table-striped`, and hardcoded `.pull-left` / `.pull-right` floats dilute hierarchy and complicate clean RTL/LTR spacing.
2. **Hidden Discovery of Primary Creation Flows (`Add Folder` / `Add Device`):**
   - `+ Add Folder` sits at line `906` (bottom of left column) and `+ Add Remote Device` sits at line `1282` (bottom of right column) — easy to miss on large fleets.
   - No unified, always-accessible **Quick Create (`+ إضافة جديد`)** entry point in the top workspace bar.
3. **High-Friction Add Device Modal (`editDeviceModalView.html`):**
   - New users immediately see raw 56-character `Device ID` fields and irrelevant `Email` / `SMS` / `Copy` buttons for an empty ID before seeing `STINV1` Quick Invite, side-by-side QR pairing, or Nearby LAN one-click pairing.
4. **High-Friction Add Folder Modal (`editFolderModalView.html`):**
   - Opens into 5 technical tabs (`General`, `Sharing`, `File Versioning`, `Ignore Patterns`, `Advanced`) and forces users through `Folder Group`, intimidating `Folder ID` warnings, and tab-switching just to pick ignore presets or sharing devices.
   - Quick Ignore Presets (`ignorePresets`) live on tab 4 (`#folder-ignores`), separated from step-1 folder creation even though `$scope.currentFolder._presetIgnores` is already initialized in `addFolderInit()` (`syncthingController.js:2938`).

---

## 2. Design Direction & Design Tokens 2.0

### 2.1 Visual Philosophy (Swiss Operations App Shell)
- **Layout Archetype:** Collapsible **App Shell Sidebar + Top Command Header + Focused Workspace Views + Detail Drawers/Modals** (eliminating stacked 2-column clutter while supporting `Compact`, `Standard`, and `Operations Fleet` views).
- **Surface Discipline:** Clear separation between `canvas` (calm backdrop) and `surface` (crisp flat hairline cards with `1px solid var(--st-border-subtle)` and subtle hover elevation — never heavy SaaS shadow clutter or decorative gradient washes).
- **Color Palette (`Design Tokens 2.0`):**
  - **Light Theme (`tokens.css` & `gui/light/assets/css/theme.css`):**
    - `--st-bg-canvas`: `#f4f6f9` | `--st-bg-sidebar`: `#ffffff` | `--st-bg-surface`: `#ffffff` | `--st-bg-surface-alt`: `#f8fafc`
    - `--st-accent`: `#1d4ed8` (Cobalt) | `--st-accent-2`: `#0891b2` (Cyan) | `--st-accent-soft`: `rgba(29, 78, 216, 0.10)`
    - `--st-text-primary`: `#0f172a` | `--st-text-secondary`: `#334155` | `--st-text-muted`: `#475569` (≥ 4.5:1 contrast)
  - **Dark Theme (`gui/dark/assets/css/theme.css`):**
    - `--st-bg-canvas`: `#11141a` | `--st-bg-sidebar`: `#161b22` | `--st-bg-surface`: `#1c212b` | `--st-bg-surface-alt`: `#161a23`
    - `--st-accent`: `#38bdf8` | `--st-accent-2`: `#2dd4bf` | `--st-border-subtle`: `#262c38`
  - **Black OLED Theme (`gui/black/assets/css/theme.css`):**
    - `--st-bg-canvas`: `#000000` | `--st-bg-sidebar`: `#07090d` | `--st-bg-surface`: `#0c0f15` | `--st-border-subtle`: `#1b212d`
- **Typography & Numbers:**
  - Arabic RTL: `"IBM Plex Sans Arabic", "Cairo", "Segoe UI", Tahoma, sans-serif` (line-height `1.55`).
  - Technical IDs, paths, ports, IP addresses: `.st-ltr-value` (`direction: ltr; unicode-bidi: isolate; font-family: var(--st-font-mono)`).
  - Numeric rates, byte totals, percentages, timestamps: `font-variant-numeric: tabular-nums` (`.st-tabular`) across every KPI card, progress bar, and table column.
- **Motion & Accessibility (`web-design-guidelines`):**
  - Logical CSS properties everywhere (`padding-inline-*`, `margin-inline-*`, `inset-inline-start`, `border-inline-end`) so Arabic `RTL` mirrors automatically without custom override hacks.
  - Explicit property transitions (`transform`, `opacity`, `background-color`, `border-color`, `150ms–200ms`) — zero `transition: all`.
  - `@media (prefers-reduced-motion: reduce)` disables non-essential motion cleanly.
  - Every icon-only button carries `aria-label` + `<span aria-hidden="true">`; visible `:focus-visible` outlines (`2px solid var(--st-focus-ring)`).

---

## 3. New Workspace Architecture & Visual Structure

### 3.1 App Shell Wireframe (`Desktop ≥ 992px` & `RTL` Auto-Mirror)

```text
+----------------------------------------------------------------------------------+
| [Sync DS Logo] [Server Name + Service Pill]   [Ctrl+K Search] [+ Quick Create v] |
|                                               [Speed] [Theme] [Alerts] [Lock]    |
+-------------------+--------------------------------------------------------------+
| SIDEBAR (236px,   |  ACTIVE VIEW AREA (max-width: 1360px, clean whitespace)     |
| collapsible ->72) |                                                              |
|                   |  [View Title + Context Filters + Quick Density Toggle]       |
| * Overview        |                                                              |
| * Folders   (6)   |  (Overview): 4 Live KPI Cards + Live Fleet Strip +           |
| * Devices   (4)   |              Recent Activity Snapshot + Local Node Card      |
| * Security & Tools|                                                              |
|   - Audit Trail   |  (Folders):  Search + Status Chips -> Clean Modern Folder    |
|   - Conflicts (2) |              Cards/Rows (Progress bar, size, peers, ETA,     |
|   - Analytics     |              Rescan / Copy-Open Path / Share / Edit)         |
|   - Backups       |                                                              |
|   - Alerts        |  (Devices):  LAN / WAN / Relay Visual Cards + Live Rates +   |
|                   |              Completion Ring/Bar + 1-Click Diagnose / Pause  |
| [Settings] [Collapse]|                                                           |
+-------------------+--------------------------------------------------------------+
| Mobile < 768px: Top compact header + Sticky 5-tab Bottom Dock (Overview,         |
|                 Folders, Devices, + Create, Security/Menu Drawer)                |
+----------------------------------------------------------------------------------+
```

### 3.2 Workspace Views Breakdown (Non-Breaking AngularJS View Switcher)
Instead of rewriting AngularJS routing (which could break bookmarked URLs or directives), introduce a lightweight UI view state `$scope.workspaceView` persisted in `localStorage.syncdsWorkspaceView` (`'overview' | 'folders' | 'devices' | 'security'`, defaulting to `'overview'`, plus an optional `'all'` fallback if desired or clean segmented navigation):
1. **Overview (`نظرة عامة`):**
   - 4 live KPI cards: **Sync Health**, **Transfer Rate (`↓ / ↑`)**, **Connected Fleet (`LAN/WAN/Relay`)**, **Local Storage & Background Mode**.
   - **Actionable Pending Alerts Banner** (unaccepted folder/device offers right at the top).
   - **Quick Summary Grid:** Top active folders (syncing or needing attention) + Connected Devices mini-cards + Recent Activity stream (last 6 events) + Local Device compact card.
2. **Folders (`المجلدات`):**
   - Prominent header bar: live filter input, status chips (`All`, `Syncing`, `Paused`, `Attention`), `Rescan All`, `Pause/Resume All`, and `+ Add Folder`.
   - **Modern Folder Row/Card (`st-entity-card`):**
     - Header: Folder icon by type (`sendreceive` / `sendonly` / `receiveonly` / `receiveencrypted`), Folder Label + ID pill, status badge, percentage + ETA bar.
     - Always-visible quick actions row: **Rescan Now**, **Open / Copy Path** (loopback OS open via optional safe localhost helper OR copy path with toast feedback), **Conflicts** (badge when > 0), **Pause/Resume**, and **Settings (`Edit`)**.
     - Expandable details drawer (`lazy-collapse` preserved!): Global/Local state, shared device pills, `.stversions`, and error details.
3. **Devices (`الأجهزة`):**
   - Prominent header bar: filter input, status chips (`All`, `Connected`, `Disconnected`, `Paused`), `Refresh Fleet`, and `+ Add Device`.
   - **Live Visual Device Cards:** Identicon, Device Name, link badge (`LAN` green / `WAN` blue / `Relay` amber / `Offline` gray), live `↓ / ↑` transfer speed, completion progress bar + remaining bytes, shared folders chips, and 1-click **Diagnose**, **Pause/Resume**, **Edit**.
   - **This Device Card** neatly docked as a clean horizontal summary strip rather than competing with remote device cards.
4. **Security & Tools (`الأدوات والأمان`):**
   - Organized 6-tile **Operations Command Hub** replacing buried menu diving:
     1. **Security Audit Trail** (verified SHA-256 chain counter + 1-click open/export)
     2. **Conflict Manager** (live conflict count + 1-click resolve)
     3. **Sync Analytics & Disk Guard** (30-day transfer SVG + `.stversions` pruner)
     4. **Backup & Recovery** (encrypted `.stbackup`, snapshots, schedule status)
     5. **Remote Alerts** (`Telegram`, `Webhook HMAC-SHA256`, `SMTP Email` quick status)
     6. **Windows Service, Tray & Quick Lock RBAC** (Service status, Repair button, Admin/Viewer PIN status)

---

## 4. Frictionless Quick-Add Experience (Seconds-to-Pair & Share)

### 4.1 Unified `+ إضافة جديد` (`Quick Create`) Control
Located prominently in the top workspace header (plus a quick button in the Mobile Bottom Dock) via a clean dropdown/popover (`#quickCreateMenu`) offering 3 immediate actions:
1. **إضافة مجلد للمزامنة (`Add Sync Folder`)** → calls `$scope.addFolder()`
2. **ربط جهاز جديد (`Pair New Device`)** → calls `$scope.addDevice()`
3. **حزمة نشر / استعادة سريعة (`Quick Deploy / Restore`)** → opens `SyncDS-Deploy.ps1` / `#settings-backup`

### 4.2 Zero-Friction Add Device Wizard (`editDeviceModalView.html`)
When `editingDeviceNew()` is active, hide legacy clutter and present **1 focused screen** with 3 fast paths side-by-side:
1. **مسار أ: أجهزة الشبكة القريبة (`Nearby LAN / Pending Devices`)** *(Auto-highlighted at top when `discoveryNearby.length > 0`)*
   - Visual cards with `LAN` / `WAN` badge, short ID, and **1-Click "اختر واقترن" (`Pair Now`)** button (`selectDiscoveredDevice(entry)`) — zero copying of 56-character Device IDs!
2. **مسار ب: لصق رمز الدعوة `STINV1` أو استيراد ملف / عرض `QR Code` جنباً إلى جنب**
   - Paste `STINV1-…` → auto-fills Device ID, Name, Addresses, and shows included folders ready to share (`1-Click Pair`).
   - Collapsible inline **My Device QR & `STINV1` Copy Card** right beside the paste box (using `/rest/system/invite` + QR SVG/img via `qr` endpoint!) so two side-by-side PCs can pair without switching modals!
3. **مسار ج: إدخال يدوي مختصر (Device ID + Friendly Name + Immediate Folder Sharing Checkboxes)**
   - Hide `Copy / Email / SMS` share buttons when `editingDeviceNew()` is true.
   - Present clean checkbox pills (`Share Folders Immediately`) right below Name.
   - Tuck `Device Group`, `Addresses`, `Compression`, `Introducer`, `Auto Accept`, `Untrusted`, and `Rate Limits` inside a single collapsed accordion **"خيارات متقدمة للمحترفين (`Advanced Options`)"**.

### 4.3 1-Step Add Folder Wizard (`editFolderModalView.html`)
When `!editingFolderExisting() && !editingFolderDefaults()`, streamline creation into **1 clean screen** (hiding multi-tab overwhelm unless the user clicks `"تخصيص متقدم (5 تبويبات)"` or edits an existing folder):
1. **Choose Preset Role (`Smart Folder Templates`):**
   - `Two-Way Sync` / `One-Way Backup (Send Only)` / `Receive Mirror` (1 click sets defaults).
2. **Folder Name & Local Path (Single Clean Row):**
   - `Folder Label` (friendly name) + `Folder Path` with path autocomplete `<datalist id="directory-list">`.
   - `Folder ID` (already auto-generated as `xxxxx-xxxxx` by `$scope.addFolder`) and `Folder Group` move into the collapsed **Advanced Options** drawer (with a subtle read-only badge `ID: abcde-fghij` + edit button if someone intentionally needs to match an existing remote ID!).
3. **Share With Devices (Same Screen):**
   - Visual device pills (`currentSharing.unrelated`) with immediate toggle + optional 1-click E2EE key button if an untrusted device is selected.
4. **Smart Ignore Presets (Same Screen):**
   - Compact toggle pills on step 1 (`OS Junk`, `node_modules & Build`, `Media Cache`, `Temp & Locks`) bound directly to `$scope.currentFolder._presetIgnores` (already wired in `syncthingController.js`!), plus full ignore editor inside Advanced mode.
5. **Everything Else (`Versioning`, `Rescan Interval`, `Filesystem Watcher`, `Permissions`, `xattr`)** stays cleanly inside the collapsible **Advanced** tabs/section when editing or expanded.

---

## 5. Phased Implementation Roadmap & File Impact Matrix

> **Rule:** Every phase keeps `go run build.go assets`, `node --check`, `go vet ./...`, and Go/API unit tests green before moving to the next phase.

### Phase A — Design Tokens 2.0 & App Shell Architecture (`Overview`, `Sidebar`, `Topbar`, `Mobile Dock`)
- **Files Modified / Created:**
  - `gui/default/assets/css/tokens.css`, `gui/light/assets/css/theme.css`, `gui/dark/assets/css/theme.css`, `gui/black/assets/css/theme.css` (refined surface contrast, `--st-bg-sidebar`, logical spacing tokens).
  - `gui/default/assets/css/syncds-features.css` & `gui/default/assets/css/overrides.css` (App Shell grid `.st-app-shell`, `.st-sidebar`, `.st-topbar`, `.st-quick-create`, `.st-entity-card`, `.st-workspace-tabs`, strict `:focus-visible`, `@media (prefers-reduced-motion: reduce)`, logical RTL rules).
  - `gui/default/syncthing/syncds/workspaceController.js` *(New helper controller or inside `fleetController.js`)*: manages `workspaceView` (`overview` | `folders` | `devices` | `security`), `sidebarCollapsed` persisted in `localStorage`, and Quick-Create / Copy-or-Open folder helper.
  - `gui/default/index.html`: App Shell layout wrapping existing AngularJS bindings seamlessly (`ng-show`/`ng-if` per `workspaceView` without breaking `#folder-*`, `#device-*`, or Bootstrap modal triggers), unified `+ Quick Create` menu in topbar, and 5-action Mobile Bottom Dock.
- **Verification:** `node --check` on all JS files, `go run build.go assets`, visual check across `Light`/`Dark`/`Black` and `EN (LTR)`/`AR (RTL)` at `1440px`, `1024px`, `768px`, and `375px`.

### Phase B — Modernized Folders & Devices Workspace Cards + Safe Local Folder Open
- **Files Modified / Created:**
  - `lib/api/api_diagnostics.go` & `lib/api/syncds_routes.go` *(Optional lightweight loopback-only helper + unit test)*: `POST /rest/syncds/folder/open` (strictly checks loopback remote IP `127.0.0.1` / `::1` and validates `folderID` belongs to configured `s.cfg.Folders()`, opening folder in OS file manager; remote clients gracefully fall back to copying path).
  - `gui/default/index.html` & `gui/default/syncthing/syncds/fleetController.js`: Modern Folder Cards (progress bar, ETA, Rescan, Open/Copy Path, Conflicts badge, Edit) and Live Device Cards (`LAN`/`WAN`/`Relay` pill, speed, completion bar, Diagnose, Pause/Resume, Edit), plus unified Security & Tools hub view.
- **Verification:** Go unit test for `POST /rest/syncds/folder/open` (rejects non-loopback & invalid folder IDs cleanly), `go test ./lib/api/...`, `go vet ./...`.

### Phase C — Zero-Friction Add Device & 1-Step Add Folder Wizards
- **Files Modified:**
  - `gui/default/syncthing/device/editDeviceModalView.html`: Reorder new-device UX (`Nearby LAN` cards first + `STINV1` / Side-by-Side QR pairing + simplified Name + Folder Share pills + collapsed `Advanced Options`).
  - `gui/default/syncthing/folder/editFolderModalView.html`: Streamlined 1-step new-folder screen (`Smart Template` + `Label` + `Path` + `Share Devices` + `Quick Ignore Preset Pills`), tucking `Folder ID`, `Folder Group`, `Versioning`, and `Advanced` into a clean toggleable drawer while preserving full multi-tab editor for `editingFolderExisting()`.
  - `gui/default/syncthing/core/syncthingController.js` & `gui/default/syncthing/syncds/fleetController.js`: Expose `$scope.folderWizardAdvanced` / `$scope.deviceWizardQrVisible` state cleanly without changing save payloads (`saveFolder()`, `saveDevice()`).
- **Verification:** `node --check`, manual/E2E verification of adding a folder and pairing a device end-to-end, validating no Angular form `$invalid` regressions on `folderEditor` / `deviceEditor`.

### Phase D — Bilingual Translation Parity (`100%` EN/AR), Accessibility Audit, Assets Build & Release Verification
- **Files Modified:**
  - `gui/default/assets/lang/lang-en.json` & `gui/default/assets/lang/lang-ar.json` (100% synchronized new UI keys).
  - `README.md` (updated screenshots/highlights for v4.1 Workspace UI if requested).
- **Verification Gate:**
  - `node --check` on every `.js` file in `gui/default/syncthing/`.
  - `EN`/`AR` key parity script (`missAR: 0`, `missEN: 0`).
  - `go run build.go assets`, `go vet ./...` (`windows/amd64`, `linux/amd64`, `darwin/arm64`), and `go test -count=1 ./lib/... ./cmd/...`.
  - Clean `CGO_ENABLED=0` local binary build.

---

## 6. Review Focus (Critical Edge Cases Checked Upfront)
1. **Viewer Role RBAC Interaction:** When `quickLock.role === 'viewer'`, `+ Quick Create`, `Rescan`, `Pause`, and `Save` buttons show appropriate disabled/read-only state (or cleanly surface the backend `403` message if triggered).
2. **Existing Saved Bookmark & Modal Links:** `showSettings()`, `openDeviceDiagnostics()`, `openAuditTrail()`, `openConflictManager()`, `openAnalyticsModal()`, `openActivityModal()`, and `Ctrl+K` Command Palette switch or open modals regardless of whichever sidebar tab (`Overview`/`Folders`/`Devices`/`Security`) is active.
3. **Long Folder Paths & 56-Char Device IDs in Arabic `RTL`:** All paths, IDs, IP:port endpoints, and byte rates keep `.st-ltr-value` + `min-width: 0` + `text-overflow: ellipsis` so long Windows paths (`D:\Workspaces\VeryLongProjectFolder\...`) never cause horizontal overflow on `375px` mobile screens.
4. **Sidebar + Collapse State Compatibility:** Collapsing the sidebar (`72px` rail) preserves `tooltip` titles on icons, and resizing below `768px` switches seamlessly to the 5-item Mobile Bottom Dock + slide-out drawer without double scrollbars.
