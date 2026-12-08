angular.module('syncthing.syncds')
    .controller('SyncDSPairingCtrl', function ($scope, $http, $timeout, $translate, SyncDSUtils) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;
        var pinTimer = null;

        $scope.quickPinState = {
            active: false,
            pin: '',
            wanHint: '',
            ttlSeconds: 0,
            remainingAttempts: 5,
            busy: false,
            joinPin: '',
            joinHostHint: '',
            joinDeviceID: '',
            selectedBundles: {},
            message: '',
            error: ''
        };

        $scope.fsPicker = {
            loading: false,
            inspecting: false,
            currentPath: '',
            parentPath: '',
            storageClass: '',
            roots: [],
            bookmarks: [],
            entries: [],
            preview: null,
            selectedIgnores: {},
            dropHint: '',
            error: ''
        };

        $scope.bundlesState = {
            loading: false,
            saving: false,
            bundles: [],
            draft: {
                id: '',
                name: '',
                folders: {},
                compression: 'auto',
                autoTunePuller: true
            },
            shareDeviceIDs: {},
            activeShareBundleId: '',
            msg: '',
            error: ''
        };

        function stopPinCountdown() {
            if (pinTimer) {
                $timeout.cancel(pinTimer);
                pinTimer = null;
            }
        }

        function tickPinCountdown() {
            stopPinCountdown();
            if (!$scope.quickPinState.active || $scope.quickPinState.ttlSeconds <= 0) {
                $scope.quickPinState.active = false;
                $scope.quickPinState.pin = '';
                return;
            }
            pinTimer = $timeout(function () {
                $scope.quickPinState.ttlSeconds = Math.max(0, $scope.quickPinState.ttlSeconds - 1);
                if ($scope.quickPinState.ttlSeconds === 0) {
                    $scope.quickPinState.active = false;
                    $scope.quickPinState.pin = '';
                } else {
                    tickPinCountdown();
                }
            }, 1000);
        }

        $scope.formatQuickPinDisplay = function (pin) {
            if (!pin || pin.length !== 6) {
                return pin || '';
            }
            return pin.substring(0, 3) + ' · ' + pin.substring(3, 6);
        };

        $scope.pairModalTab = 'pin';
        $scope.monitorQrState = {
            loading: false,
            qrUri: '',
            qrImagePath: '',
            lanUrl: '',
            wanUrl: '',
            inviteToken: '',
            copied: false,
            copiedInvite: false,
            error: ''
        };

        $scope.refreshMonitorQR = function () {
            $scope.monitorQrState.loading = true;
            $scope.monitorQrState.error = '';
            $http.get('rest/syncds/monitor/qr').then(function (resp) {
                var d = resp.data || {};
                $scope.monitorQrState.loading = false;
                $scope.monitorQrState.qrUri = d.qrUri || '';
                $scope.monitorQrState.qrImagePath = d.qrImagePath || '';
                $scope.monitorQrState.lanUrl = d.lanUrl || '';
                $scope.monitorQrState.wanUrl = d.wanUrl || '';
                $scope.monitorQrState.inviteToken = d.inviteToken || '';
            }, function (err) {
                $scope.monitorQrState.loading = false;
                $scope.monitorQrState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.copyMonitorInviteToken = function () {
            if (!$scope.monitorQrState.inviteToken) {
                return;
            }
            if (navigator.clipboard && navigator.clipboard.writeText) {
                navigator.clipboard.writeText($scope.monitorQrState.inviteToken).then(function () {
                    $timeout(function () {
                        $scope.monitorQrState.copiedInvite = true;
                    });
                });
            }
        };

        $scope.copyMonitorQrUri = function () {
            if (!$scope.monitorQrState.qrUri) {
                return;
            }
            if (navigator.clipboard && navigator.clipboard.writeText) {
                navigator.clipboard.writeText($scope.monitorQrState.qrUri).then(function () {
                    $timeout(function () {
                        $scope.monitorQrState.copied = true;
                    });
                });
            }
        };

        $scope.openUnifiedPairingModal = function (tab) {
            $scope.pairModalTab = tab || 'pin';
            $scope.monitorQrState.copied = false;
            $scope.monitorQrState.copiedInvite = false;
            if (typeof $scope.refreshLocalInvite === 'function') {
                $scope.refreshLocalInvite();
            }
            $scope.refreshMonitorQR();
            $('#unifiedPairingModal').modal('show');
        };

        $scope.generateQuickPairPIN = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            var bundleIds = [];
            angular.forEach($scope.quickPinState.selectedBundles, function (checked, id) {
                if (checked) {
                    bundleIds.push(id);
                }
            });
            $scope.quickPinState.busy = true;
            $scope.quickPinState.error = '';
            $scope.quickPinState.message = '';
            $http.post('rest/syncds/pair/pin', { bundleIds: bundleIds }).then(function (resp) {
                var d = resp.data || {};
                $scope.quickPinState.busy = false;
                $scope.quickPinState.active = !!d.active;
                $scope.quickPinState.pin = d.pin || '';
                $scope.quickPinState.wanHint = d.wanHint || '';
                $scope.quickPinState.ttlSeconds = d.ttlSeconds || 300;
                $scope.quickPinState.remainingAttempts = d.remainingAttempts || 5;
                if ($scope.quickPinState.active) {
                    tickPinCountdown();
                }
                $scope.refreshMonitorQR();
            }, function (err) {
                $scope.quickPinState.busy = false;
                $scope.quickPinState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.revokeQuickPairPIN = function () {
            stopPinCountdown();
            $http.delete('rest/syncds/pair/pin').then(function () {
                $scope.quickPinState.active = false;
                $scope.quickPinState.pin = '';
                $scope.quickPinState.ttlSeconds = 0;
            });
        };

        $scope.joinWithQuickPairPIN = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            var rawPin = String($scope.quickPinState.joinPin || '').replace(/\D+/g, '');
            if (rawPin.length !== 6) {
                $scope.quickPinState.error = $translate.instant('Please enter a valid 6-digit pairing PIN.');
                return;
            }
            var bundleIds = [];
            angular.forEach($scope.quickPinState.selectedBundles, function (checked, id) {
                if (checked) {
                    bundleIds.push(id);
                }
            });
            $scope.quickPinState.busy = true;
            $scope.quickPinState.error = '';
            $scope.quickPinState.message = '';
            $http.post('rest/syncds/pair/join', {
                pin: rawPin,
                hostHint: ($scope.quickPinState.joinHostHint || '').trim(),
                deviceID: ($scope.quickPinState.joinDeviceID || '').trim(),
                bundleIds: bundleIds
            }).then(function (resp) {
                var d = resp.data || {};
                $scope.quickPinState.busy = false;
                $scope.quickPinState.joinPin = '';
                $scope.quickPinState.message = $translate.instant('Paired successfully with {{name}}!', {
                    name: d.name || d.deviceID || ''
                });
                if (typeof $scope.refresh === 'function') {
                    $scope.refresh();
                }
                if (typeof $scope.refreshFleetSummary === 'function') {
                    $scope.refreshFleetSummary();
                }
            }, function (err) {
                $scope.quickPinState.busy = false;
                $scope.quickPinState.error = extractHttpErrorMessage(err);
            });
        };

        // Visual Folder Picker & Auto-Ignore Preview
        $scope.openVisualFolderPicker = function (initialPath, dropHint) {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            $scope.fsPicker.dropHint = dropHint || '';
            $scope.fsPicker.error = '';
            $scope.fsPicker.preview = null;
            $('#folderPickerModal').modal('show');
            $scope.browseFolderPath(initialPath || '');
        };

        $scope.openFolderDropWizard = function (folderHint) {
            $scope.openVisualFolderPicker('', folderHint || '');
        };

        $scope.browseFolderPath = function (targetPath) {
            $scope.fsPicker.loading = true;
            $scope.fsPicker.error = '';
            var url = 'rest/syncds/fs/browse';
            if (targetPath) {
                url += '?path=' + encodeURIComponent(targetPath);
            }
            $http.get(url).then(function (resp) {
                var d = resp.data || {};
                $scope.fsPicker.loading = false;
                $scope.fsPicker.currentPath = d.currentPath || '';
                $scope.fsPicker.parentPath = d.parentPath || '';
                $scope.fsPicker.storageClass = d.storageClass || '';
                $scope.fsPicker.roots = d.roots || [];
                $scope.fsPicker.bookmarks = d.bookmarks || [];
                $scope.fsPicker.entries = d.entries || [];
                if ($scope.fsPicker.currentPath) {
                    $scope.inspectPickerPath($scope.fsPicker.currentPath);
                } else {
                    $scope.fsPicker.preview = null;
                }
            }, function (err) {
                $scope.fsPicker.loading = false;
                $scope.fsPicker.error = extractHttpErrorMessage(err);
            });
        };

        $scope.inspectPickerPath = function (targetPath) {
            if (!targetPath) {
                return;
            }
            $scope.fsPicker.inspecting = true;
            $http.post('rest/syncds/fs/inspect', {
                path: targetPath,
                maxScanMs: 1200
            }).then(function (resp) {
                var d = resp.data || {};
                $scope.fsPicker.inspecting = false;
                $scope.fsPicker.preview = d;
                $scope.fsPicker.selectedIgnores = {};
                if (d.suggestedIgnores && d.suggestedIgnores.length > 0) {
                    for (var i = 0; i < d.suggestedIgnores.length; i++) {
                        $scope.fsPicker.selectedIgnores[d.suggestedIgnores[i].pattern] = true;
                    }
                }
            }, function () {
                $scope.fsPicker.inspecting = false;
            });
        };

        $scope.confirmFolderPickerSelection = function () {
            var chosen = $scope.fsPicker.currentPath;
            if (!chosen) {
                return;
            }
            var extraIgnores = [];
            angular.forEach($scope.fsPicker.selectedIgnores, function (checked, pat) {
                if (checked && pat) {
                    extraIgnores.push(pat);
                }
            });

            var applyIntoCurrentFolder = function () {
                if (!$scope.currentFolder) {
                    return;
                }
                $scope.currentFolder.path = chosen;
                $scope.currentFolder.autoTunePuller = true;
                if (!$scope.currentFolder.label) {
                    var parts = chosen.replace(/[/\\]+$/, '').split(/[/\\]/);
                    $scope.currentFolder.label = parts[parts.length - 1] || '';
                }
                if (extraIgnores.length > 0 && $scope.ignores) {
                    var existing = ($scope.ignores.text || '').split('\n').filter(function (l) { return l.trim() !== ''; });
                    for (var i = 0; i < extraIgnores.length; i++) {
                        if (existing.indexOf(extraIgnores[i]) === -1) {
                            existing.push(extraIgnores[i]);
                        }
                    }
                    $scope.ignores.text = existing.join('\n');
                }
            };

            $('#folderPickerModal').modal('hide');
            if (!$('#editFolder').hasClass('in') && typeof $scope.addFolder === 'function') {
                $scope.addFolder();
                $timeout(applyIntoCurrentFolder, 120);
            } else {
                applyIntoCurrentFolder();
            }
        };

        // Smart Folder Bundles
        $scope.refreshBundles = function () {
            if (!$scope.authenticated) {
                return;
            }
            $scope.bundlesState.loading = true;
            $http.get('rest/syncds/bundles').then(function (resp) {
                $scope.bundlesState.loading = false;
                $scope.bundlesState.bundles = (resp.data && resp.data.bundles) || [];
            }, function (err) {
                $scope.bundlesState.loading = false;
                $scope.bundlesState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.openBundlesModal = function () {
            $scope.bundlesState.msg = '';
            $scope.bundlesState.error = '';
            $scope.refreshBundles();
            $('#bundlesModal').modal('show');
        };

        $scope.saveFolderBundle = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            var fids = [];
            angular.forEach($scope.bundlesState.draft.folders, function (checked, id) {
                if (checked) {
                    fids.push(id);
                }
            });
            $scope.bundlesState.saving = true;
            $scope.bundlesState.msg = '';
            $scope.bundlesState.error = '';
            $http.post('rest/syncds/bundles', {
                id: $scope.bundlesState.draft.id || '',
                name: $scope.bundlesState.draft.name,
                folderIds: fids,
                compression: $scope.bundlesState.draft.compression || 'auto',
                autoTunePuller: !!$scope.bundlesState.draft.autoTunePuller
            }).then(function (resp) {
                $scope.bundlesState.saving = false;
                $scope.bundlesState.bundles = (resp.data && resp.data.bundles) || [];
                $scope.bundlesState.draft = { id: '', name: '', folders: {}, compression: 'auto', autoTunePuller: true };
                $scope.bundlesState.msg = $translate.instant('Folder bundle saved.');
            }, function (err) {
                $scope.bundlesState.saving = false;
                $scope.bundlesState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.deleteFolderBundle = function (bundleId) {
            if (!bundleId || ($scope.quickLock && $scope.quickLock.role === 'viewer')) {
                return;
            }
            $http.delete('rest/syncds/bundles?id=' + encodeURIComponent(bundleId)).then(function (resp) {
                $scope.bundlesState.bundles = (resp.data && resp.data.bundles) || [];
            }, function (err) {
                $scope.bundlesState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.shareFolderBundle = function (bundleId) {
            if (!bundleId || ($scope.quickLock && $scope.quickLock.role === 'viewer')) {
                return;
            }
            var devIds = [];
            angular.forEach($scope.bundlesState.shareDeviceIDs, function (checked, did) {
                if (checked) {
                    devIds.push(did);
                }
            });
            if (devIds.length === 0) {
                $scope.bundlesState.error = $translate.instant('Select at least one target device to share the bundle with.');
                return;
            }
            $scope.bundlesState.saving = true;
            $scope.bundlesState.error = '';
            $scope.bundlesState.msg = '';
            $http.post('rest/syncds/bundles/share', {
                bundleId: bundleId,
                deviceIds: devIds
            }).then(function (resp) {
                $scope.bundlesState.saving = false;
                var d = resp.data || {};
                $scope.bundlesState.msg = $translate.instant('Shared {{count}} folders successfully.', { count: d.foldersShared || 0 });
                if (typeof $scope.refresh === 'function') {
                    $scope.refresh();
                }
            }, function (err) {
                $scope.bundlesState.saving = false;
                $scope.bundlesState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.$on('$destroy', function () {
            stopPinCountdown();
        });
    });
