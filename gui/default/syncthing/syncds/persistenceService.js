angular.module('syncthing.syncds')
    .factory('SyncDSPersistenceService', function ($http) {
        'use strict';

        return {
            getDaemonStatus: function () {
                return $http.get(urlbase + '/system/daemon').then(function (resp) {
                    return resp.data;
                });
            },

            setAutoStart: function (enabled) {
                return $http.post(urlbase + '/system/autostart', { enabled: !!enabled });
            },

            manageWindowsService: function (action, elevate) {
                return $http.post(urlbase + '/system/daemon', {
                    action: action,
                    elevate: !!elevate
                }).then(function (resp) {
                    return resp.data;
                });
            },

            getBandwidthProfile: function () {
                return $http.get(urlbase + '/system/bandwidth-profile').then(function (resp) {
                    return resp.data || { profile: 'unlimited' };
                });
            },

            setBandwidthProfile: function (profile) {
                return $http.post(urlbase + '/system/bandwidth-profile', { profile: profile }).then(function (resp) {
                    return resp.data || { profile: profile };
                });
            },

            setTheme: function (theme) {
                return $http.patch(urlbase + '/config/gui', { theme: theme });
            }
        };
    });
