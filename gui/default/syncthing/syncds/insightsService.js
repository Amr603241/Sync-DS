angular.module('syncthing.syncds')
    .factory('SyncDSInsightsService', function ($http) {
        'use strict';

        return {
            getDeviceDiagnostics: function (deviceID) {
                var params = deviceID ? { device: deviceID } : {};
                return $http.get(urlbase + '/system/diagnostics/devices', { params: params }).then(function (resp) {
                    return (resp.data && resp.data.devices) || [];
                });
            },

            getDeviceRoutes: function (deviceID, probe) {
                var params = {};
                if (deviceID) { params.device = deviceID; }
                if (probe) { params.probe = '1'; }
                return $http.get(urlbase + '/syncds/devices/routes', { params: params }).then(function (resp) {
                    return (resp.data && resp.data.devices) || [];
                });
            },

            pinDeviceRoute: function (deviceID, address) {
                return $http.post(urlbase + '/syncds/devices/pin-route', {
                    deviceID: deviceID,
                    address: address || ''
                }).then(function (resp) {
                    return resp.data || {};
                });
            },

            runConnectionDoctor: function (deviceID) {
                return $http.post(urlbase + '/syncds/diagnostics/auto-fix', {
                    deviceID: deviceID || ''
                }).then(function (resp) {
                    return resp.data || {};
                });
            },

            getActivityFeed: function (limit) {
                return $http.get(urlbase + '/system/activity', { params: { limit: limit || 60 } }).then(function (resp) {
                    return (resp.data && resp.data.items) || [];
                });
            },

            checkUpgrade: function () {
                return $http.get(urlbase + '/system/upgrade').then(function (resp) {
                    return resp.data || null;
                });
            },

            getConflicts: function () {
                return $http.get(urlbase + '/system/conflicts').then(function (resp) {
                    return resp.data || {};
                });
            },

            resolveConflict: function (folderID, conflictPath, action) {
                return $http.post(urlbase + '/system/conflicts/resolve', {
                    folderID: folderID,
                    conflictPath: conflictPath,
                    action: action
                });
            },

            getAnalytics: function (days) {
                return $http.get(urlbase + '/system/analytics?days=' + encodeURIComponent(days || 14)).then(function (resp) {
                    return resp.data || {};
                });
            },

            getPortDiagnostics: function () {
                return $http.get(urlbase + '/syncds/ports/diagnose').then(function (resp) {
                    return resp.data || { ports: [], hasConflict: false };
                });
            },

            getFleetSummary: function () {
                return $http.get(urlbase + '/syncds/fleet/summary').then(function (resp) {
                    return resp.data || { devices: [] };
                });
            },

            resolveGUIPort: function (targetPort) {
                return $http.post(urlbase + '/syncds/ports/resolve-gui', {
                    targetPort: targetPort || 0
                }).then(function (resp) {
                    return resp.data || {};
                });
            },

            getStorageHealth: function () {
                return $http.get(urlbase + '/syncds/storage/health').then(function (resp) {
                    return resp.data || { folders: [] };
                });
            },

            pruneOldVersions: function (olderThanDays, dryRun, folderId) {
                return $http.post(urlbase + '/syncds/storage/prune', {
                    olderThanDays: olderThanDays || 30,
                    dryRun: !!dryRun,
                    folderId: folderId || ''
                }).then(function (resp) {
                    return resp.data || {};
                });
            },

            verifyVaultPIN: function (folderId, pin) {
                return $http.post(urlbase + '/syncds/vault/verify-pin', {
                    folder: folderId || '',
                    pin: pin || ''
                }).then(function (resp) {
                    return resp.data || {};
                });
            },

            openLocalFolder: function (folderId, vaultToken) {
                var headers = vaultToken ? { 'X-SyncDS-Vault-Token': vaultToken } : undefined;
                return $http.post(urlbase + '/syncds/folder/open', {
                    folderId: folderId
                }, headers ? { headers: headers } : undefined).then(function (resp) {
                    return resp.data || {};
                });
            },

            buildAnalyticsBars: function (daily) {
                if (!daily || daily.length === 0) {
                    return [];
                }
                var maxBytes = 1;
                var i;
                for (i = 0; i < daily.length; i++) {
                    if (daily[i].bytesIn > maxBytes) {
                        maxBytes = daily[i].bytesIn;
                    }
                    if (daily[i].bytesOut > maxBytes) {
                        maxBytes = daily[i].bytesOut;
                    }
                }
                var plotLeft = 30;
                var plotWidth = 584;
                var baselineY = 150;
                var maxBarH = 124;
                var groupWidth = plotWidth / daily.length;
                var barWidth = Math.max(4, Math.min(16, Math.floor((groupWidth - 6) / 2)));
                var labelStep = daily.length > 16 ? 3 : (daily.length > 9 ? 2 : 1);
                var bars = [];
                for (i = 0; i < daily.length; i++) {
                    var d = daily[i];
                    var centerX = plotLeft + (i + 0.5) * groupWidth;
                    var hIn = d.bytesIn > 0 ? Math.max(3, Math.round((d.bytesIn / maxBytes) * maxBarH)) : 0;
                    var hOut = d.bytesOut > 0 ? Math.max(3, Math.round((d.bytesOut / maxBytes) * maxBarH)) : 0;
                    var tip = d.date + ' — ↓ ' + unitPrefixed(d.bytesIn, true) + 'B / ↑ ' + unitPrefixed(d.bytesOut, true) + 'B (' + (d.filesSynced || 0) + ' files)';
                    bars.push({
                        date: d.date,
                        shortDate: (d.date && d.date.length >= 10) ? d.date.slice(5) : d.date,
                        showLabel: (i % labelStep === 0) || (i === daily.length - 1),
                        labelX: Math.round(centerX),
                        barWidth: barWidth,
                        xIn: Math.round(centerX - barWidth - 1),
                        yIn: baselineY - hIn,
                        hIn: hIn,
                        xOut: Math.round(centerX + 1),
                        yOut: baselineY - hOut,
                        hOut: hOut,
                        tooltip: tip
                    });
                }
                return bars;
            }
        };
    });
