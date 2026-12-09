// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"net/http"

	"github.com/julienschmidt/httprouter"
)

// registerSyncDSRoutes mounts all Sync DS extended endpoints onto the REST router.
func (s *service) registerSyncDSRoutes(restMux *httprouter.Router) {
	// GET handlers
	restMux.HandlerFunc(http.MethodGet, "/rest/system/daemon", s.getSystemDaemon)                         // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/backup/snapshots", s.getSystemBackupSnapshots)      // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/backup/schedule", s.getSystemBackupSchedule)        // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/backup/devices", s.getSystemBackupDevices)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/profile", s.getSystemProfile)                       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/diagnostics/devices", s.getSystemDiagnosticsDevices) // [device]
	restMux.HandlerFunc(http.MethodGet, "/rest/system/bandwidth-profile", s.getSystemBandwidthProfile)    // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/activity", s.getSystemActivity)                     // [limit]
	restMux.HandlerFunc(http.MethodGet, "/rest/system/conflicts", s.getSystemConflicts)                   // [folder]
	restMux.HandlerFunc(http.MethodGet, "/rest/system/analytics", s.getSystemAnalytics)                   // [days]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/ports/diagnose", s.getSyncDSPortsDiagnose)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/storage/health", s.getSyncDSStorageHealth)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/fleet/summary", s.getSyncDSFleetSummary)            // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/audit", s.getSyncDSAudit)                         // [limit, action]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/audit/export", s.getSyncDSAuditExport)            // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/alerts", s.getSyncDSAlerts)                       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/pair/pin", s.getSyncDSPairPIN)                  // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/fs/browse", s.getSyncDSFSBrowse)                 // [path]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/transfers/live", s.getSyncDSTransfersLive)       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/bundles", s.getSyncDSBundles)                    // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/devices/routes", s.getSyncDSDeviceRoutes)        // [device, probe]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/fs/suggest-path", s.getSyncDSFSSuggestPath)      // [name]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/versions/timeline", s.getSyncDSVersionsTimeline) // [folder, q, ext]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/versions/compare", s.getSyncDSVersionsCompare)   // [folder, file, versionTime]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/health/score", s.getSyncDSHealthScore)           // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/notes", s.getSyncDSNotes)                        // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/reports/digest", s.getSyncDSReportsDigest)       // [period]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/turbo-mode", s.getSyncDSTurboMode)             // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/monitor/qr", s.getSyncDSMonitorQR)             // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/tunnel/status", s.getSyncDSTunnelStatus)       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/remote/telemetry", s.getSyncDSRemoteTelemetry) // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/remote/audit", s.getSyncDSRemoteAudit)         // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/security/shield", s.getSyncDSSecurityShield)   // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/folders/virtual-mode", s.getSyncDSFolderVirtualMode) // [folderID]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/fs/download", s.getSyncDSFSDownload)           // [folder, path]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/fs/stream", s.getSyncDSFSStream)               // [folder, path]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/versions/list", s.getSyncDSVersionsList)       // [folder, q]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/alerts/feed", s.getSyncDSAlertsFeed)           // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/share/links", s.getSyncDSShareLinks)           // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/folders/encryption", s.getSyncDSFoldersEncryption) // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/clipboard", s.getSyncDSClipboard)                // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/clipboard/key", s.getSyncDSClipboardKey)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/scheduler", s.getSyncDSScheduler)                // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/widget/summary", s.getSyncDSWidgetSummary)       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/noauth/share/", s.getNoAuthShareDownload)             // /{token}
	restMux.HandlerFunc(http.MethodGet, "/rest/noauth/lock", s.getNoAuthLockStatus)                    // -

	// POST handlers
	restMux.HandlerFunc(http.MethodPost, "/rest/system/autostart", s.postSystemAutoStart)                         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/daemon", s.postSystemDaemon)                               // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/export", s.postSystemBackupExport)                  // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/restore", s.postSystemBackupRestore)                // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/snapshots", s.postSystemBackupSnapshot)             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/snapshots/restore", s.postSystemBackupSnapshotRestore) // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/schedule/run", s.postSystemBackupScheduleRun)       // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/schedule/enable", s.postSystemBackupScheduleEnable) // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/devices/import", s.postSystemBackupDevicesImport)   // -
	restMux.HandlerFunc(http.MethodPost, "/rest/backup/deploy-kit", s.postBackupDeployKit)                       // [download]
	restMux.HandlerFunc(http.MethodPost, "/rest/system/invite/parse", s.postSystemInviteParse)                    // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/bandwidth-profile", s.postSystemBandwidthProfile)          // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/bandwidth-schedule", s.postSystemBandwidthProfile)         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/lock", s.postSystemLock)                                   // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/lock/pin", s.postSystemLockPIN)                            // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/vault/verify-pin", s.postSyncDSVaultVerifyPIN)             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/vault/lock", s.postSyncDSVaultLock)                        // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/folders/encryption", s.postSyncDSFoldersEncryption)        // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/clipboard", s.postSyncDSClipboard)                         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/scheduler", s.postSyncDSScheduler)                         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/conflicts/resolve", s.postSystemConflictsResolve)          // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/ports/resolve-gui", s.postSyncDSPortsResolveGUI)           // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/storage/prune", s.postSyncDSStoragePrune)                  // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/folder/open", s.postSyncDSFolderOpen)                    // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/folder/archive-old", s.postSyncDSFolderArchiveOld)       // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/alerts", s.postSyncDSAlerts)                               // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/alerts/test", s.postSyncDSAlertsTest)                      // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/pair/pin", s.postSyncDSPairPIN)                            // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/pair/join", s.postSyncDSPairJoin)                          // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/fs/inspect", s.postSyncDSFSInspect)                        // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/transfers/boost", s.postSyncDSTransfersBoost)              // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/bundles", s.postSyncDSBundles)                             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/bundles/share", s.postSyncDSBundlesShare)                  // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/devices/upgrade-link", s.postSyncDSDeviceUpgradeLink)      // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/devices/benchmark", s.postSyncDSDeviceBenchmark)           // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/devices/pin-route", s.postSyncDSDevicePinRoute)            // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/devices/punch", s.postSyncDSDevicePunch)                   // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/security/shield/scan", s.postSyncDSSecurityShieldScan)     // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/security/shield/restore", s.postSyncDSSecurityShieldRestore) // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/folders/virtual-mode", s.postSyncDSFolderVirtualMode)        // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/files/hydrate", s.postSyncDSFileHydrate)                     // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/files/dehydrate", s.postSyncDSFileDehydrate)                 // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/diagnostics/auto-fix", s.postSyncDSDiagnosticsAutoFix)     // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/health/fix-all", s.postSyncDSHealthFixAll)                 // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/notes/send", s.postSyncDSNotesSend)                      // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/reports/digest/send", s.postSyncDSReportsDigestSend)     // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/lab/storage-bench", s.postSyncDSLabStorageBench)         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/turbo-mode", s.postSyncDSTurboMode)                      // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/folders/override-schedule", s.postSyncDSFolderOverrideSchedule) // -
	restMux.HandlerFunc(http.MethodPost, "/rest/noauth/unlock", s.postNoAuthUnlock)                               // -
	restMux.HandlerFunc(http.MethodPost, "/rest/noauth/unlock/reset-pin", s.postNoAuthUnlockResetPIN)             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/noauth/monitor/pair", s.postNoAuthMonitorPair)                    // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/versions/restore", s.postSyncDSVersionsRestore)             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/share/link", s.postSyncDSShareLink)                        // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/fs/upload", s.postSyncDSFSUpload)                        // [folder, path]
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/tunnel/start", s.postSyncDSTunnelStart)                    // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/tunnel/stop", s.postSyncDSTunnelStop)                      // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/command", s.postSyncDSCommand)                             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/remote/power", s.postSyncDSRemotePower)                    // -

	// DELETE handlers
	restMux.HandlerFunc(http.MethodDelete, "/rest/system/backup/snapshots", s.deleteSystemBackupSnapshot) // name
	restMux.HandlerFunc(http.MethodDelete, "/rest/syncds/pair/pin", s.deleteSyncDSPairPIN)                // -
	restMux.HandlerFunc(http.MethodDelete, "/rest/syncds/bundles", s.deleteSyncDSBundles)                 // id
}
