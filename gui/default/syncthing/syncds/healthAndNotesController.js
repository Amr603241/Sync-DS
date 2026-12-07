angular.module('syncthing.syncds')
    .controller('SyncDSHealthNotesCtrl', function ($scope, $http, $translate, SyncDSUtils) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;

        $scope.healthState = {
            loading: false,
            fixing: false,
            expanded: false,
            report: null,
            actionsTaken: [],
            message: '',
            error: ''
        };

        $scope.peerNotesState = {
            loading: false,
            sending: false,
            notes: [],
            draft: {
                deviceID: '',
                type: 'note',
                folderId: '',
                message: ''
            },
            message: '',
            error: ''
        };

        $scope.refreshHealthScore = function () {
            $scope.healthState.loading = true;
            $scope.healthState.error = '';
            return $http.get(urlbase + '/syncds/health/score').then(function (resp) {
                $scope.healthState.report = resp.data || null;
            }, function (err) {
                $scope.healthState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.healthState.loading = false;
            });
        };

        $scope.toggleHealthDigest = function () {
            $scope.healthState.expanded = !$scope.healthState.expanded;
            if ($scope.healthState.expanded && !$scope.healthState.report) {
                $scope.refreshHealthScore();
            }
        };

        $scope.fixAllHealthIssues = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            $scope.healthState.fixing = true;
            $scope.healthState.error = '';
            $scope.healthState.message = '';
            $http.post(urlbase + '/syncds/health/fix-all', {}).then(function (resp) {
                var d = resp.data || {};
                $scope.healthState.report = d.health || $scope.healthState.report;
                $scope.healthState.actionsTaken = d.actionsTaken || [];
                $scope.healthState.message = $translate.instant('Automatic health repairs completed.');
            }, function (err) {
                $scope.healthState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.healthState.fixing = false;
            });
        };

        $scope.refreshPeerNotes = function () {
            $scope.peerNotesState.loading = true;
            return $http.get(urlbase + '/syncds/notes').then(function (resp) {
                $scope.peerNotesState.notes = (resp.data && resp.data.notes) || [];
            }).finally(function () {
                $scope.peerNotesState.loading = false;
            });
        };

        $scope.openPeerNotesModal = function (deviceID) {
            $scope.peerNotesState.message = '';
            $scope.peerNotesState.error = '';
            if (deviceID) {
                $scope.peerNotesState.draft.deviceID = deviceID;
            } else if (!$scope.peerNotesState.draft.deviceID && typeof $scope.otherDevices === 'function') {
                var devs = $scope.otherDevices();
                if (devs && devs.length > 0) {
                    $scope.peerNotesState.draft.deviceID = devs[0].deviceID;
                }
            }
            $('#peerNotesModal').modal('show');
            $scope.refreshPeerNotes();
        };

        $scope.sendPeerNote = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            var draft = $scope.peerNotesState.draft;
            if (!draft.deviceID) {
                $scope.peerNotesState.error = $translate.instant('Please select a target peer device.');
                return;
            }
            $scope.peerNotesState.sending = true;
            $scope.peerNotesState.message = '';
            $scope.peerNotesState.error = '';
            $http.post(urlbase + '/syncds/notes/send', {
                deviceID: draft.deviceID,
                type: draft.type || 'note',
                folderId: draft.type === 'urgent_sync' ? (draft.folderId || '') : '',
                message: draft.message || ''
            }).then(function () {
                $scope.peerNotesState.draft.message = '';
                $scope.peerNotesState.message = $translate.instant('Message delivered to peer.');
                $scope.refreshPeerNotes();
            }, function (err) {
                $scope.peerNotesState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.peerNotesState.sending = false;
            });
        };

        $scope.overrideFolderSchedule = function (folderID) {
            if (!folderID || ($scope.quickLock && $scope.quickLock.role === 'viewer')) {
                return;
            }
            $http.post(urlbase + '/syncds/folders/override-schedule', {
                folder: folderID,
                durationM: 60
            }).then(function () {
                if (typeof $scope.refresh === 'function') {
                    $scope.refresh();
                }
            });
        };

        $scope.$on('ConfigLoaded', function () {
            $scope.refreshHealthScore();
            $scope.refreshPeerNotes();
        });
    });
