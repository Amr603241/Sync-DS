angular.module('syncthing.syncds')
    .factory('SyncDSPersistenceService', function ($http) {
        'use strict';

        return {
            getDaemonStatus: function () {
                return $http.get(urlbase + '/system/daemon').then(function (resp) {
                    return resp.data;
                });
            },

            setAutoStart: function (enabled, trayEnabled) {
                var payload = { enabled: !!enabled };
                if (typeof trayEnabled === 'boolean') {
                    payload.trayEnabled = trayEnabled;
                }
                return $http.post(urlbase + '/system/autostart', payload);
            },

            manageWindowsService: function (action, elevate, serviceHomeMode) {
                return $http.post(urlbase + '/system/daemon', {
                    action: action,
                    elevate: !!elevate,
                    serviceHomeMode: serviceHomeMode || ''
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

            saveBandwidthSchedule: function (schedules, snoozeMinutes) {
                var payload = {};
                if (Array.isArray(schedules)) {
                    payload.schedules = schedules;
                }
                if (typeof snoozeMinutes === 'number') {
                    payload.snoozeMinutes = snoozeMinutes;
                }
                return $http.post(urlbase + '/system/bandwidth-schedule', payload).then(function (resp) {
                    return resp.data || {};
                });
            },

            setTheme: function (theme) {
                return $http.patch(urlbase + '/config/gui', { theme: theme });
            },

            getAlertsConfig: function () {
                return $http.get(urlbase + '/syncds/alerts').then(function (resp) {
                    return resp.data || {};
                });
            },

            saveAlertsConfig: function (cfg) {
                return $http.post(urlbase + '/syncds/alerts', cfg).then(function (resp) {
                    return resp.data || {};
                });
            },

            testAlertsConfig: function () {
                return $http.post(urlbase + '/syncds/alerts/test', {}).then(function (resp) {
                    return resp.data || {};
                });
            }
        };
    });
