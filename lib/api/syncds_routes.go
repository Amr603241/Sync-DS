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
	restMux.HandlerFunc(http.MethodGet, "/rest/system/autostart", s.getSystemAutoStart)                   // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/daemon", s.getSystemDaemon)                         // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/backup/snapshots", s.getSystemBackupSnapshots)      // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/backup/schedule", s.getSystemBackupSchedule)        // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/backup/devices", s.getSystemBackupDevices)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/profile", s.getSystemProfile)                       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/diagnostics/devices", s.getSystemDiagnosticsDevices) // [device]
	restMux.HandlerFunc(http.MethodGet, "/rest/system/bandwidth-profile", s.getSystemBandwidthProfile)    // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/bandwidth-schedule", s.getSystemBandwidthProfile)   // -
	restMux.HandlerFunc(http.MethodGet, "/rest/system/activity", s.getSystemActivity)                     // [limit]
	restMux.HandlerFunc(http.MethodGet, "/rest/system/conflicts", s.getSystemConflicts)                   // [folder]
	restMux.HandlerFunc(http.MethodGet, "/rest/system/analytics", s.getSystemAnalytics)                   // [days]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/ports/diagnose", s.getSyncDSPortsDiagnose)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/storage/health", s.getSyncDSStorageHealth)          // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/fleet/summary", s.getSyncDSFleetSummary)            // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/audit", s.getSyncDSAudit)                         // [limit, action]
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/audit/export", s.getSyncDSAuditExport)            // -
	restMux.HandlerFunc(http.MethodGet, "/rest/syncds/alerts", s.getSyncDSAlerts)                       // -
	restMux.HandlerFunc(http.MethodGet, "/rest/noauth/lock", s.getNoAuthLockStatus)                       // -

	// POST handlers
	restMux.HandlerFunc(http.MethodPost, "/rest/system/autostart", s.postSystemAutoStart)                         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/daemon", s.postSystemDaemon)                               // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/export", s.postSystemBackupExport)                  // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/restore", s.postSystemBackupRestore)                // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/snapshots", s.postSystemBackupSnapshot)             // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/snapshots/restore", s.postSystemBackupSnapshotRestore) // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/schedule/run", s.postSystemBackupScheduleRun)       // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/devices/import", s.postSystemBackupDevicesImport)   // -
	restMux.HandlerFunc(http.MethodPost, "/rest/backup/deploy-kit", s.postBackupDeployKit)                       // [download]
	restMux.HandlerFunc(http.MethodPost, "/rest/system/backup/deploy-kit", s.postBackupDeployKit)                // [download]
	restMux.HandlerFunc(http.MethodPost, "/rest/system/invite/parse", s.postSystemInviteParse)                    // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/bandwidth-profile", s.postSystemBandwidthProfile)          // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/bandwidth-schedule", s.postSystemBandwidthProfile)         // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/lock", s.postSystemLock)                                   // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/lock/pin", s.postSystemLockPIN)                            // -
	restMux.HandlerFunc(http.MethodPost, "/rest/system/conflicts/resolve", s.postSystemConflictsResolve)          // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/ports/resolve-gui", s.postSyncDSPortsResolveGUI)           // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/storage/prune", s.postSyncDSStoragePrune)                  // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/folder/open", s.postSyncDSFolderOpen)                    // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/alerts", s.postSyncDSAlerts)                               // -
	restMux.HandlerFunc(http.MethodPost, "/rest/syncds/alerts/test", s.postSyncDSAlertsTest)                      // -
	restMux.HandlerFunc(http.MethodPost, "/rest/noauth/unlock", s.postNoAuthUnlock)                               // -

	// DELETE handlers
	restMux.HandlerFunc(http.MethodDelete, "/rest/system/backup/snapshots", s.deleteSystemBackupSnapshot) // name
}
