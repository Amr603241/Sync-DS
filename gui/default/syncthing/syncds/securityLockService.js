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

            resetPinWithPassword: function (payload) {
                return $http.post(urlbase + '/noauth/unlock/reset-pin', payload).then(function (resp) {
                    return resp.data;
                });
            },

            savePin: function (payload) {
                return $http.post(urlbase + '/system/lock/pin', payload).then(function (resp) {
                    return resp.data;
                });
            },

            getAuditTrail: function (limit, action, extra) {
                var params = { limit: limit || 100 };
                if (action) { params.action = action; }
                if (extra && extra.role) { params.role = extra.role; }
                if (extra && extra.query) { params.q = extra.query; }
                if (extra && extra.from) { params.from = extra.from; }
                if (extra && extra.to) { params.to = extra.to; }
                return $http.get(urlbase + '/syncds/audit', { params: params }).then(function (resp) {
                    return resp.data || { entries: [], chainValid: true };
                });
            },

            generateStrongKey: function (length) {
                var len = length || 24;
                var alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%&*-_';
                if (!window.crypto || !window.crypto.getRandomValues) {
                    throw new Error('Cryptographically secure random generator is unavailable in this browser.');
                }
                var out = '';
                var maxValid = Math.floor(0x100000000 / alphabet.length) * alphabet.length;
                var buf = new Uint32Array(1);
                while (out.length < len) {
                    window.crypto.getRandomValues(buf);
                    if (buf[0] < maxValid) {
                        out += alphabet.charAt(buf[0] % alphabet.length);
                    }
                }
                return out;
            },

            evaluateKeyStrength: function (key) {
                if (!key) { return { level: 'none', score: 0 }; }
                var score = 0;
                if (key.length >= 10) { score++; }
                if (key.length >= 16) { score++; }
                if (/[A-Z]/.test(key) && /[a-z]/.test(key)) { score++; }
                if (/[0-9]/.test(key)) { score++; }
                if (/[^A-Za-z0-9]/.test(key)) { score++; }
                if (score >= 4) { return { level: 'strong', score: score }; }
                if (score >= 2) { return { level: 'fair', score: score }; }
                return { level: 'weak', score: score };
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
