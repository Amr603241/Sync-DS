angular.module('syncthing.syncds')
    .factory('SyncDSInviteService', function ($http, SyncDSUtils) {
        'use strict';

        return {
            fetchProfile: function (folderIds) {
                var params = {};
                if (Array.isArray(folderIds) && folderIds.length > 0) {
                    params.folders = folderIds.join(',');
                }
                return $http.get(urlbase + '/system/profile', { params: params }).then(function (resp) {
                    return resp.data || {};
                });
            },

            downloadProfile: function (myID) {
                return $http.get(urlbase + '/system/profile', { responseType: 'arraybuffer' }).then(function (resp) {
                    var shortId = (myID || '').split('-')[0] || 'device';
                    var filename = 'syncthing-profile-' + shortId + '.syncthing-profile.json';
                    SyncDSUtils.triggerBlobDownload(new Blob([resp.data], { type: 'application/json' }), filename);
                });
            },

            parseInviteToken: function (token) {
                return $http.post(urlbase + '/system/invite/parse', { token: token }).then(function (resp) {
                    return resp.data;
                });
            },

            deviceLinkKind: function (deviceCfg, connections) {
                if (!deviceCfg || !connections) {
                    return '';
                }
                var conn = connections[deviceCfg.deviceID];
                if (!conn || !conn.connected) {
                    return '';
                }
                var t = (conn.type || '').toLowerCase();
                if (t.indexOf('relay') !== -1) {
                    return 'relay';
                }
                if (conn.isLocal) {
                    return 'lan';
                }
                return 'wan';
            }
        };
    });
