angular.module('syncthing.syncds')
    .controller('VersionTimelineCtrl', function ($scope, $http, $translate, SyncDSUtils) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;

        $scope.timelineState = {
            folderID: '',
            folderLabel: '',
            versioningType: '',
            query: '',
            ext: '',
            loading: false,
            restoringKey: '',
            comparingKey: '',
            entries: [],
            compareResult: null,
            message: '',
            error: ''
        };

        $scope.openVersionTimeline = function (folder) {
            if (!folder || !folder.id) {
                return;
            }
            $scope.timelineState = {
                folderID: folder.id,
                folderLabel: folder.label || folder.id,
                versioningType: (folder.versioning && folder.versioning.type) || '',
                query: '',
                ext: '',
                loading: false,
                restoringKey: '',
                comparingKey: '',
                entries: [],
                compareResult: null,
                message: '',
                error: ''
            };
            $('#versionTimelineModal').modal('show');
            $scope.refreshVersionTimeline();
        };

        $scope.refreshVersionTimeline = function () {
            if (!$scope.timelineState.folderID) {
                return;
            }
            $scope.timelineState.loading = true;
            $scope.timelineState.error = '';
            var params = { folder: $scope.timelineState.folderID };
            if ($scope.timelineState.query) {
                params.q = $scope.timelineState.query;
            }
            if ($scope.timelineState.ext) {
                params.ext = $scope.timelineState.ext;
            }
            $http.get(urlbase + '/syncds/versions/timeline', { params: params }).then(function (resp) {
                var d = resp.data || {};
                $scope.timelineState.entries = d.entries || [];
                $scope.timelineState.versioningType = d.versioningType || $scope.timelineState.versioningType;
            }, function (err) {
                $scope.timelineState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.timelineState.loading = false;
            });
        };

        $scope.compareTimelineEntry = function (entry) {
            if (!entry || !$scope.timelineState.folderID) {
                return;
            }
            var key = entry.filePath + '|' + entry.versionTime;
            $scope.timelineState.comparingKey = key;
            $scope.timelineState.error = '';
            $http.get(urlbase + '/syncds/versions/compare', {
                params: {
                    folder: $scope.timelineState.folderID,
                    file: entry.filePath,
                    versionTime: entry.versionTime
                }
            }).then(function (resp) {
                $scope.timelineState.compareResult = resp.data || null;
            }, function (err) {
                $scope.timelineState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.timelineState.comparingKey = '';
            });
        };

        $scope.restoreTimelineEntry = function (entry) {
            if (!entry || !$scope.timelineState.folderID || ($scope.quickLock && $scope.quickLock.role === 'viewer')) {
                return;
            }
            var key = entry.filePath + '|' + entry.versionTime;
            $scope.timelineState.restoringKey = key;
            $scope.timelineState.message = '';
            $scope.timelineState.error = '';
            var payload = {};
            payload[entry.filePath] = entry.versionTime;
            $http.post(urlbase + '/folder/versions?folder=' + encodeURIComponent($scope.timelineState.folderID), payload).then(function () {
                $scope.timelineState.message = $translate.instant('Restored {{file}} successfully.', { file: entry.fileName });
                $scope.refreshVersionTimeline();
            }, function (err) {
                $scope.timelineState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.timelineState.restoringKey = '';
            });
        };
    });
