angular.module('syncthing.syncds')
    .controller('SyncDSTransfersCtrl', function ($scope, $http, $timeout, SyncDSUtils, SyncDSTabProgressService) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;
        var lastRefreshAt = 0;
        var dragDepth = 0;

        $scope.liveTransfers = {
            loading: false,
            inFlight: [],
            queued: [],
            folderStats: [],
            inBytesTotal: 0,
            outBytesTotal: 0,
            boosting: {},
            error: ''
        };
        $scope.dragDropActive = false;

        $scope.refreshLiveTransfers = function (force) {
            if (!$scope.authenticated) {
                return;
            }
            var now = Date.now();
            if (!force && now - lastRefreshAt < 1500) {
                return;
            }
            lastRefreshAt = now;
            $scope.liveTransfers.loading = true;
            $http.get('rest/syncds/transfers/live').then(function (resp) {
                var d = resp.data || {};
                $scope.liveTransfers.loading = false;
                $scope.liveTransfers.error = '';
                $scope.liveTransfers.inFlight = d.inFlight || [];
                $scope.liveTransfers.queued = d.queued || [];
                $scope.liveTransfers.folderStats = d.folderStats || [];
                $scope.liveTransfers.inBytesTotal = d.inBytesTotal || 0;
                $scope.liveTransfers.outBytesTotal = d.outBytesTotal || 0;
                updateTabProgressFromState();
            }, function (err) {
                $scope.liveTransfers.loading = false;
                $scope.liveTransfers.error = extractHttpErrorMessage(err);
            });
        };

        $scope.boostTransferPriority = function (item) {
            if (!item || !item.folder || !item.name || ($scope.quickLock && $scope.quickLock.role === 'viewer')) {
                return;
            }
            var key = item.folder + '|' + item.name;
            $scope.liveTransfers.boosting[key] = true;
            $http.post('rest/syncds/transfers/boost', {
                folder: item.folder,
                file: item.name
            }).then(function () {
                $scope.liveTransfers.boosting[key] = false;
                $scope.refreshLiveTransfers(true);
            }, function (err) {
                $scope.liveTransfers.boosting[key] = false;
                $scope.liveTransfers.error = extractHttpErrorMessage(err);
            });
        };

        function updateTabProgressFromState() {
            var folders = typeof $scope.folderList === 'function' ? $scope.folderList() : [];
            var totalGlobal = 0;
            var totalNeed = 0;
            var active = ($scope.liveTransfers.inFlight.length > 0 || $scope.liveTransfers.queued.length > 0);
            for (var i = 0; i < folders.length; i++) {
                var fid = folders[i].id;
                var m = $scope.model && $scope.model[fid];
                if (!m) {
                    continue;
                }
                totalGlobal += m.globalBytes || 0;
                totalNeed += m.needBytes || 0;
                if (m.state === 'syncing' || m.state === 'sync-preparing') {
                    active = true;
                }
            }
            var pct = 100;
            if (totalGlobal > 0 && totalNeed > 0) {
                pct = Math.max(0, Math.min(99, ((totalGlobal - totalNeed) / totalGlobal) * 100));
            } else if (active) {
                pct = 15;
            }
            var devName = typeof $scope.thisDeviceName === 'function' ? $scope.thisDeviceName() : '';
            SyncDSTabProgressService.update(pct, active, devName);
        }

        // Refresh on Syncthing transfer/state events (throttled cleanly)
        $scope.$on('DownloadProgress', function () {
            $scope.refreshLiveTransfers(false);
        });
        $scope.$on('StateChanged', function () {
            $scope.refreshLiveTransfers(false);
            updateTabProgressFromState();
        });

        var pollTimer = setInterval(function () {
            if (typeof document !== 'undefined' && document.hidden) {
                return;
            }
            if ($scope.authenticated && ($scope.workspaceView === 'overview' || $scope.workspaceView === 'folders' || $scope.workspaceView === 'topology')) {
                $scope.refreshLiveTransfers(false);
            } else {
                updateTabProgressFromState();
            }
        }, 4000);

        // Global Drag-and-Drop Folder Zone
        function hasFilesPayload(e) {
            return e && e.dataTransfer && e.dataTransfer.types && Array.prototype.indexOf.call(e.dataTransfer.types, 'Files') !== -1;
        }

        function onDragEnter(e) {
            if (!$scope.authenticated || ($scope.quickLock && $scope.quickLock.role === 'viewer') || !hasFilesPayload(e)) {
                return;
            }
            e.preventDefault();
            dragDepth++;
            $timeout(function () {
                $scope.dragDropActive = true;
            });
        }

        function onDragOver(e) {
            if (!$scope.authenticated || !hasFilesPayload(e)) {
                return;
            }
            e.preventDefault();
            e.dataTransfer.dropEffect = 'copy';
        }

        function onDragLeave(e) {
            if (!hasFilesPayload(e)) {
                return;
            }
            dragDepth = Math.max(0, dragDepth - 1);
            if (dragDepth === 0) {
                $timeout(function () {
                    $scope.dragDropActive = false;
                });
            }
        }

        function onDrop(e) {
            if (!$scope.authenticated || !hasFilesPayload(e)) {
                return;
            }
            e.preventDefault();
            dragDepth = 0;
            var folderHint = '';
            if (e.dataTransfer.items && e.dataTransfer.items.length > 0) {
                var item = e.dataTransfer.items[0];
                var entry = item.webkitGetAsEntry ? item.webkitGetAsEntry() : null;
                if (entry && entry.name) {
                    folderHint = entry.name;
                }
            }
            if (!folderHint && e.dataTransfer.files && e.dataTransfer.files.length > 0) {
                folderHint = e.dataTransfer.files[0].name || '';
            }
            $timeout(function () {
                $scope.dragDropActive = false;
                if (typeof $scope.openFolderDropWizard === 'function') {
                    $scope.openFolderDropWizard(folderHint);
                }
            });
        }

        if (typeof document !== 'undefined' && document.addEventListener) {
            document.addEventListener('dragenter', onDragEnter);
            document.addEventListener('dragover', onDragOver);
            document.addEventListener('dragleave', onDragLeave);
            document.addEventListener('drop', onDrop);
        }

        $scope.$on('$destroy', function () {
            clearInterval(pollTimer);
            if (typeof document !== 'undefined' && document.removeEventListener) {
                document.removeEventListener('dragenter', onDragEnter);
                document.removeEventListener('dragover', onDragOver);
                document.removeEventListener('dragleave', onDragLeave);
                document.removeEventListener('drop', onDrop);
            }
        });
    });
