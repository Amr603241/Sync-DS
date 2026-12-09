angular.module('syncthing.syncds')
    .controller('SyncDSRemoteControlController', function ($scope, $http) {
        'use strict';

        var urlbase = window.urlbase || 'rest';
        $scope.rc = {
            busy: false,
            error: '',
            statusMsg: '',
            tunnel: { active: false, wanUrl: '', provider: '', installing: false, autoStartTunnel: true, tunnelToken: '', namedWanUrl: '' },
            shareLinks: [],
            clipboardText: '',
            clipboardAlg: 'plain-ui',
            scheduler: { enabled: false, quietStart: '23:00', quietEnd: '07:00', maxSendKbps: 0, maxRecvKbps: 0 },
            inQuietWindow: false
        };

        $scope.refreshRemoteHub = function () {
            $scope.rc.busy = true;
            $scope.rc.error = '';
            $http.get(urlbase + '/syncds/tunnel/status').then(function (resp) {
                var d = resp.data || {};
                $scope.rc.tunnel.active = !!d.active;
                $scope.rc.tunnel.wanUrl = d.wanUrl || '';
                $scope.rc.tunnel.provider = d.provider || '';
                $scope.rc.tunnel.installing = !!d.installing;
                $scope.rc.tunnel.autoStartTunnel = d.autoStartTunnel !== false;
            });
            $http.get(urlbase + '/syncds/share/links').then(function (resp) {
                $scope.rc.shareLinks = (resp.data && resp.data.links) || [];
            });
            $http.get(urlbase + '/syncds/scheduler').then(function (resp) {
                if (resp.data && resp.data.schedule) {
                    $scope.rc.scheduler = resp.data.schedule;
                    $scope.rc.inQuietWindow = !!resp.data.inQuietWindow;
                }
            }).finally(function () {
                $scope.rc.busy = false;
            });
        };

        $scope.startTunnel = function () {
            $scope.rc.busy = true;
            $scope.rc.error = '';
            $http.post(urlbase + '/syncds/tunnel/start', {
                tunnelToken: $scope.rc.tunnel.tunnelToken || '',
                namedWanUrl: $scope.rc.tunnel.namedWanUrl || '',
                autoStart: !!$scope.rc.tunnel.autoStartTunnel
            }).then(function (resp) {
                var d = resp.data || {};
                $scope.rc.tunnel.active = !!d.active;
                $scope.rc.tunnel.wanUrl = d.wanUrl || '';
                $scope.rc.statusMsg = d.active ? ('Tunnel active: ' + (d.wanUrl || 'ready')) : 'Tunnel starting...';
            }, function (err) {
                $scope.rc.error = (err.data && err.data.error) || 'Failed to start tunnel';
            }).finally(function () {
                $scope.rc.busy = false;
            });
        };

        $scope.stopTunnel = function () {
            $scope.rc.busy = true;
            $http.post(urlbase + '/syncds/tunnel/stop', {}).then(function () {
                $scope.rc.tunnel.active = false;
                $scope.rc.tunnel.wanUrl = '';
                $scope.rc.statusMsg = 'Tunnel stopped.';
            }, function (err) {
                $scope.rc.error = (err.data && err.data.error) || 'Failed to stop tunnel';
            }).finally(function () {
                $scope.rc.busy = false;
            });
        };

        var cachedClipKeyB64 = '';
        function b64ToBytes(b64) {
            var bin = atob(b64);
            var out = new Uint8Array(bin.length);
            for (var i = 0; i < bin.length; i++) { out[i] = bin.charCodeAt(i); }
            return out;
        }
        function bytesToB64(bytes) {
            var bin = '';
            for (var i = 0; i < bytes.length; i++) { bin += String.fromCharCode(bytes[i]); }
            return btoa(bin);
        }
        function withClipboardKey(cb) {
            if (cachedClipKeyB64) { return cb(b64ToBytes(cachedClipKeyB64)); }
            $http.get(urlbase + '/syncds/clipboard/key').then(function (resp) {
                cachedClipKeyB64 = (resp.data && resp.data.key) || '';
                if (cachedClipKeyB64) { cb(b64ToBytes(cachedClipKeyB64)); }
            });
        }

        $scope.sendClipboard = function () {
            var text = ($scope.rc.clipboardText || '').trim();
            if (!text || !window.crypto || !window.crypto.subtle) {
                return;
            }
            withClipboardKey(function (rawKey) {
                window.crypto.subtle.importKey('raw', rawKey, 'AES-GCM', false, ['encrypt']).then(function (cryptoKey) {
                    var iv = window.crypto.getRandomValues(new Uint8Array(12));
                    var encoded = new TextEncoder().encode(text);
                    return window.crypto.subtle.encrypt({ name: 'AES-GCM', iv: iv }, cryptoKey, encoded).then(function (ctBuf) {
                        var ct = new Uint8Array(ctBuf);
                        var combined = new Uint8Array(iv.length + ct.length);
                        combined.set(iv, 0);
                        combined.set(ct, iv.length);
                        return $http.post(urlbase + '/syncds/clipboard', {
                            ciphertext: bytesToB64(combined),
                            alg: 'aes-256-gcm',
                            senderDevice: 'Windows-Web'
                        });
                    });
                }).then(function () {
                    $scope.$evalAsync(function () {
                        $scope.rc.statusMsg = 'E2EE Clipboard pushed (AES-256-GCM, 5m TTL).';
                    });
                }, function () {
                    $scope.$evalAsync(function () {
                        $scope.rc.error = 'Failed encrypting clipboard payload';
                    });
                });
            });
        };

        $scope.fetchClipboard = function () {
            $http.get(urlbase + '/syncds/clipboard').then(function (resp) {
                var d = resp.data || {};
                if (!d.available || !d.ciphertext) {
                    $scope.rc.statusMsg = 'No active clipboard entry.';
                    return;
                }
                if (d.alg === 'aes-256-gcm' && window.crypto && window.crypto.subtle) {
                    withClipboardKey(function (rawKey) {
                        var raw = b64ToBytes(d.ciphertext);
                        if (raw.length < 28) { return; }
                        var iv = raw.slice(0, 12);
                        var ct = raw.slice(12);
                        window.crypto.subtle.importKey('raw', rawKey, 'AES-GCM', false, ['decrypt']).then(function (cryptoKey) {
                            return window.crypto.subtle.decrypt({ name: 'AES-GCM', iv: iv }, cryptoKey, ct);
                        }).then(function (plainBuf) {
                            $scope.$evalAsync(function () {
                                $scope.rc.clipboardText = new TextDecoder().decode(new Uint8Array(plainBuf));
                                $scope.rc.statusMsg = 'Decrypted E2EE clipboard from ' + (d.senderDevice || 'remote');
                            });
                        }, function () {
                            $scope.$evalAsync(function () {
                                $scope.rc.error = 'Clipboard key mismatch or corrupted payload';
                            });
                        });
                    });
                } else {
                    $scope.rc.clipboardText = '[E2EE Encrypted (' + (d.alg || 'xchacha20-poly1305') + ')] ' + d.ciphertext;
                    $scope.rc.statusMsg = 'Clipboard fetched from ' + (d.senderDevice || 'remote');
                }
            });
        };

        $scope.saveScheduler = function () {
            $http.post(urlbase + '/syncds/scheduler', $scope.rc.scheduler).then(function (resp) {
                $scope.rc.inQuietWindow = !!(resp.data && resp.data.inQuietWindow);
                $scope.rc.statusMsg = 'Smart sync schedule saved.';
            }, function (err) {
                $scope.rc.error = (err.data && err.data.error) || 'Failed saving schedule';
            });
        };

        $scope.refreshRemoteHub();
    });
