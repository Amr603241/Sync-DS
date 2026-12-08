angular.module('syncthing.core')
    .controller('SyncDSNetworkLabController', ['$scope', '$http', function ($scope, $http) {
        'use strict';

        $scope.networkLab = {
            tab: 'storage',
            folder: '',
            sizeMB: 16,
            storageBusy: false,
            storageResult: null,
            storageError: '',
            portsBusy: false,
            portsState: null,
            digestPeriod: 'daily',
            digestBusy: false,
            digestSendBusy: false,
            digest: null,
            digestSendResult: null,
            digestError: ''
        };

        $scope.refreshLabPorts = function () {
            $scope.networkLab.portsBusy = true;
            $http.get(urlbase + '/syncds/ports/diagnose').then(function (resp) {
                $scope.networkLab.portsBusy = false;
                $scope.networkLab.portsState = resp.data || null;
            }, function () {
                $scope.networkLab.portsBusy = false;
            });
        };

        $scope.loadFleetDigest = function (period) {
            var targetPeriod = period || $scope.networkLab.digestPeriod || 'daily';
            $scope.networkLab.digestPeriod = targetPeriod;
            $scope.networkLab.digestBusy = true;
            $scope.networkLab.digestError = '';
            $http.get(urlbase + '/syncds/reports/digest?period=' + encodeURIComponent(targetPeriod)).then(function (resp) {
                $scope.networkLab.digestBusy = false;
                $scope.networkLab.digest = resp.data || null;
            }, function (err) {
                $scope.networkLab.digestBusy = false;
                $scope.networkLab.digestError = (err && err.data) ? String(err.data) : 'Failed to load digest';
            });
        };

        $scope.sendFleetDigest = function () {
            if ($scope.networkLab.digestSendBusy) {
                return;
            }
            $scope.networkLab.digestSendBusy = true;
            $scope.networkLab.digestSendResult = null;
            $scope.networkLab.digestError = '';
            $http.post(urlbase + '/syncds/reports/digest/send', {
                period: $scope.networkLab.digestPeriod || 'daily'
            }).then(function (resp) {
                $scope.networkLab.digestSendBusy = false;
                $scope.networkLab.digestSendResult = resp.data || {};
                if (resp.data && resp.data.digest) {
                    $scope.networkLab.digest = resp.data.digest;
                }
            }, function (err) {
                $scope.networkLab.digestSendBusy = false;
                $scope.networkLab.digestError = (err && err.data) ? String(err.data) : 'Failed to send digest';
            });
        };

        $scope.runLabStorageBench = function () {
            if ($scope.networkLab.storageBusy) {
                return;
            }
            $scope.networkLab.storageBusy = true;
            $scope.networkLab.storageError = '';
            $http.post(urlbase + '/syncds/lab/storage-bench', {
                folder: $scope.networkLab.folder || '',
                sizeMB: Number($scope.networkLab.sizeMB || 16)
            }).then(function (resp) {
                $scope.networkLab.storageBusy = false;
                $scope.networkLab.storageResult = resp.data || null;
            }, function (err) {
                $scope.networkLab.storageBusy = false;
                $scope.networkLab.storageError = (err && err.data) ? String(err.data) : 'Storage benchmark failed';
            });
        };

        $scope.openNetworkLab = function () {
            if (!$scope.networkLab.folder && $scope.config && $scope.config.folders && $scope.config.folders.length > 0) {
                $scope.networkLab.folder = $scope.config.folders[0].id;
            }
            $scope.refreshLabPorts();
            $scope.loadFleetDigest($scope.networkLab.digestPeriod);
            $('#networkLabModal').modal('show');
        };
    }]);
