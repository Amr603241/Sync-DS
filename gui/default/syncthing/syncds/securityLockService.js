angular.module('syncthing.syncds')
    .factory('SyncDSSecurityService', function ($http) {
        'use strict';

        return {
            getStatus: function () {
                return $http.get(urlbase + '/noauth/lock').then(function (resp) {
                    return resp.data;
                });
            },

            lock: function () {
                return $http.post(urlbase + '/system/lock', {}).then(function (resp) {
                    return resp.data;
                });
            },

            unlock: function (pin) {
                return $http.post(urlbase + '/noauth/unlock', { pin: pin }).then(function (resp) {
                    return resp.data;
                });
            },

            savePin: function (payload) {
                return $http.post(urlbase + '/system/lock/pin', payload).then(function (resp) {
                    return resp.data;
                });
            },

            startInactivityWatcher: function (shouldCheckFn, getMinutesFn, onLockFn) {
                var lastUserActivityAt = Date.now();
                var markUserActivity = function () {
                    lastUserActivityAt = Date.now();
                };
                if (window.addEventListener) {
                    window.addEventListener('mousemove', markUserActivity, true);
                    window.addEventListener('keydown', markUserActivity, true);
                    window.addEventListener('click', markUserActivity, true);
                    window.addEventListener('touchstart', markUserActivity, true);
                }
                var timerId = setInterval(function () {
                    if (!shouldCheckFn()) {
                        return;
                    }
                    var mins = getMinutesFn() || 0;
                    if (mins > 0 && (Date.now() - lastUserActivityAt) >= mins * 60000) {
                        onLockFn();
                    }
                }, 15000);

                return function dispose() {
                    clearInterval(timerId);
                    if (window.removeEventListener) {
                        window.removeEventListener('mousemove', markUserActivity, true);
                        window.removeEventListener('keydown', markUserActivity, true);
                        window.removeEventListener('click', markUserActivity, true);
                        window.removeEventListener('touchstart', markUserActivity, true);
                    }
                };
            }
        };
    });
