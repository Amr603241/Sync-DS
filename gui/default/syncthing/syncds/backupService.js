angular.module('syncthing.syncds')
    .factory('SyncDSBackupService', function ($http, SyncDSUtils) {
        'use strict';

        return {
            listSnapshots: function () {
                return $http.get(urlbase + '/system/backup/snapshots').then(function (resp) {
                    return resp.data || { snapshots: [] };
                });
            },

            createSnapshot: function () {
                return $http.post(urlbase + '/system/backup/snapshots', {});
            },

            restoreSnapshot: function (name) {
                return $http.post(urlbase + '/system/backup/snapshots/restore', { name: name });
            },

            deleteSnapshot: function (name) {
                return $http.delete(urlbase + '/system/backup/snapshots', { params: { name: name } });
            },

            exportBundle: function (payload) {
                return $http.post(urlbase + '/system/backup/export', payload, { responseType: 'arraybuffer' }).then(function (resp) {
                    var filename = resp.headers('X-Backup-Filename');
                    if (!filename) {
                        var cd = resp.headers('Content-Disposition') || '';
                        var m = /filename="?([^"]+)"?/i.exec(cd);
                        filename = (m && m[1]) || (payload.passphrase ? 'syncthing-backup.stbackup' : 'syncthing-backup.zip');
                    }
                    var mime = payload.passphrase ? 'application/octet-stream' : 'application/zip';
                    SyncDSUtils.triggerBlobDownload(new Blob([resp.data], { type: mime }), filename);
                    return filename;
                });
            },

            inspectBundle: function (dataBase64, passphrase) {
                return $http.post(urlbase + '/system/backup/restore', {
                    dataBase64: dataBase64,
                    passphrase: passphrase || '',
                    dryRun: true
                }).then(function (resp) {
                    return resp.data;
                });
            },

            restoreBundle: function (dataBase64, passphrase) {
                return $http.post(urlbase + '/system/backup/restore', {
                    dataBase64: dataBase64,
                    passphrase: passphrase || '',
                    dryRun: false
                });
            },

            getScheduleStatus: function () {
                return $http.get(urlbase + '/system/backup/schedule').then(function (resp) {
                    return resp.data || null;
                });
            },

            runScheduleNow: function () {
                return $http.post(urlbase + '/system/backup/schedule/run', {}).then(function (resp) {
                    return resp.data || null;
                });
            },

            enableSmartSchedule: function (opts) {
                return $http.post(urlbase + '/system/backup/schedule/enable', opts || {}).then(function (resp) {
                    return resp.data || null;
                });
            },

            exportDeviceRoster: function () {
                return $http.get(urlbase + '/system/backup/devices', { responseType: 'arraybuffer' }).then(function (resp) {
                    var filename = resp.headers('X-Roster-Filename') || 'sync-ds-devices.syncds-devices.json';
                    SyncDSUtils.triggerBlobDownload(new Blob([resp.data], { type: 'application/json' }), filename);
                    return filename;
                });
            },

            importDeviceRoster: function (dataRaw, mode, dryRun) {
                return $http.post(urlbase + '/system/backup/devices/import', {
                    dataRaw: dataRaw,
                    mode: mode || 'merge',
                    dryRun: !!dryRun
                }).then(function (resp) {
                    return resp.data || {};
                });
            }
        };
    });
