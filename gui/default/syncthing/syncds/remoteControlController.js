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

        $scope.sendClipboard = function () {
            var text = ($scope.rc.clipboardText || '').trim();
            if (!text) {
                return;
            }
            var b64 = btoa(unescape(encodeURIComponent(text)));
            $http.post(urlbase + '/syncds/clipboard', {
                ciphertext: b64,
                alg: 'utf8-b64-web',
                senderDevice: 'Windows-Web'
            }).then(function () {
                $scope.rc.statusMsg = 'Clipboard pushed (expires in 5m).';
            }, function (err) {
                $scope.rc.error = (err.data && err.data.error) || 'Failed pushing clipboard';
            });
        };

        $scope.fetchClipboard = function () {
            $http.get(urlbase + '/syncds/clipboard').then(function (resp) {
                var d = resp.data || {};
                if (!d.available || !d.ciphertext) {
                    $scope.rc.statusMsg = 'No active clipboard entry.';
                    return;
                }
                if (d.alg === 'utf8-b64-web') {
                    try {
                        $scope.rc.clipboardText = decodeURIComponent(escape(atob(d.ciphertext)));
                    } catch (e) {
                        $scope.rc.clipboardText = d.ciphertext;
                    }
                } else {
                    $scope.rc.clipboardText = '[E2EE Encrypted (' + (d.alg || 'xchacha20-poly1305') + ')] ' + d.ciphertext;
                }
                $scope.rc.statusMsg = 'Clipboard fetched from ' + (d.senderDevice || 'remote');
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
