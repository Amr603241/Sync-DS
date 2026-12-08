angular.module('syncthing.syncds')
    .controller('SyncDSTopologyCtrl', function ($scope, $http, $translate, $timeout, SyncDSUtils) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;

        $scope.topology = {
            nodes: [],
            selected: null,
            upgrading: {},
            upgradeMsg: '',
            upgradeErr: ''
        };

        $scope.benchmarkState = {
            busy: false,
            deviceID: '',
            deviceName: '',
            result: null,
            error: ''
        };

        $scope.netProfileState = {
            loading: false,
            saving: false,
            autoEnabled: false,
            category: 'unknown',
            metered: false,
            activeProfile: 'unlimited',
            error: ''
        };

        $scope.refreshNetworkProfileState = function () {
            if (!$scope.authenticated) {
                return;
            }
            $scope.netProfileState.loading = true;
            $http.get('rest/system/bandwidth-profile').then(function (resp) {
                var d = resp.data || {};
                $scope.netProfileState.loading = false;
                $scope.netProfileState.autoEnabled = !!d.autoNetworkProfileEnabled;
                $scope.netProfileState.category = d.currentNetworkCategory || 'unknown';
                $scope.netProfileState.metered = !!d.currentNetworkMetered;
                $scope.netProfileState.activeProfile = d.profile || 'unlimited';
                $scope.netProfileState.error = '';
            }, function (err) {
                $scope.netProfileState.loading = false;
                $scope.netProfileState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.toggleAutoNetworkProfile = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            var target = !$scope.netProfileState.autoEnabled;
            $scope.netProfileState.saving = true;
            $http.post('rest/system/bandwidth-profile', {
                autoNetworkProfileEnabled: target
            }).then(function (resp) {
                var d = resp.data || {};
                $scope.netProfileState.saving = false;
                $scope.netProfileState.autoEnabled = !!d.autoNetworkProfileEnabled;
                $scope.netProfileState.category = d.currentNetworkCategory || 'unknown';
                $scope.netProfileState.metered = !!d.currentNetworkMetered;
                $scope.netProfileState.activeProfile = d.profile || 'unlimited';
                $scope.netProfileState.error = '';
            }, function (err) {
                $scope.netProfileState.saving = false;
                $scope.netProfileState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.computeTopologyLayout = function () {
            var fleet = ($scope.fleetSummaryState && $scope.fleetSummaryState.data) ? $scope.fleetSummaryState.data : null;
            var rawDevices = (fleet && fleet.devices) ? fleet.devices : [];
            var cx = 450;
            var cy = 240;
            var n = rawDevices.length;
            var nodes = [];
            var selectedID = $scope.topology.selected ? $scope.topology.selected.deviceID : null;
            var nextSelected = null;

            for (var i = 0; i < n; i++) {
                var d = rawDevices[i];
                var angle = (-Math.PI / 2) + (i * (2 * Math.PI / Math.max(1, n)));
                var rx = n <= 4 ? 260 : 295;
                var ry = n <= 4 ? 155 : 172;
                var x = Math.round(cx + rx * Math.cos(angle));
                var y = Math.round(cy + ry * Math.sin(angle));

                var connStats = ($scope.connections && $scope.connections[d.deviceID]) || {};
                var activeFlow = (connStats.inbps || 0) + (connStats.outbps || 0) > 1024;
                var sharedFolders = [];
                var allFolders = typeof $scope.folderList === 'function' ? $scope.folderList() : [];
                for (var fi = 0; fi < allFolders.length; fi++) {
                    var f = allFolders[fi];
                    if (!f.devices) { continue; }
                    for (var fdi = 0; fdi < f.devices.length; fdi++) {
                        if (f.devices[fdi].deviceID === d.deviceID) {
                            sharedFolders.push(f.label || f.id);
                            break;
                        }
                    }
                }

                var node = angular.extend({}, d, {
                    x: x,
                    y: y,
                    mx: Math.round((cx + x) / 2),
                    my: Math.round((cy + y) / 2),
                    inbps: connStats.inbps || 0,
                    outbps: connStats.outbps || 0,
                    activeFlow: activeFlow,
                    sharedFolders: sharedFolders,
                    shortID: d.deviceID ? d.deviceID.substring(0, 7) : ''
                });
                nodes.push(node);
                if (selectedID && d.deviceID === selectedID) {
                    nextSelected = node;
                }
            }

            $scope.topology.nodes = nodes;
            if (nextSelected) {
                $scope.topology.selected = nextSelected;
            } else if (nodes.length > 0 && !$scope.topology.selected) {
                $scope.topology.selected = nodes[0];
            } else if (nodes.length === 0) {
                $scope.topology.selected = null;
            }
        };

        $scope.selectTopologyNode = function (node) {
            $scope.topology.selected = node;
            $scope.topology.upgradeMsg = '';
            $scope.topology.upgradeErr = '';
        };

        $scope.upgradeDeviceDirectLink = function (deviceID) {
            if (!deviceID || ($scope.quickLock && $scope.quickLock.role === 'viewer')) {
                return;
            }
            $scope.topology.upgrading[deviceID] = true;
            $scope.topology.upgradeMsg = '';
            $scope.topology.upgradeErr = '';
            $http.post('rest/syncds/devices/upgrade-link', {
                deviceID: deviceID
            }).then(function () {
                $scope.topology.upgrading[deviceID] = false;
                $scope.topology.upgradeMsg = $translate.instant('Direct upgrade probe scheduled; re-evaluating link in a moment.');
                $timeout(function () {
                    if (typeof $scope.refreshFleetSummary === 'function') {
                        $scope.refreshFleetSummary();
                    }
                }, 1500);
            }, function (err) {
                $scope.topology.upgrading[deviceID] = false;
                $scope.topology.upgradeErr = extractHttpErrorMessage(err);
            });
        };

        $scope.onTopologyNodeKeydown = function ($event, node) {
            if ($event && ($event.key === 'Enter' || $event.key === ' ')) {
                $event.preventDefault();
                $scope.selectTopologyNode(node);
            }
        };

        $scope.openDeviceBenchmark = function (deviceID, deviceName) {
            if (!deviceID) {
                return;
            }
            $scope.benchmarkState.deviceID = deviceID;
            $scope.benchmarkState.deviceName = deviceName || deviceID.substring(0, 7);
            $scope.benchmarkState.result = null;
            $scope.benchmarkState.error = '';
            $('#benchmarkModal').modal('show');
            $scope.runDeviceBenchmark();
        };

        $scope.runDeviceBenchmark = function () {
            if (!$scope.benchmarkState.deviceID || $scope.benchmarkState.busy) {
                return;
            }
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                $scope.benchmarkState.error = $translate.instant('Admin privileges required to run speed benchmark.');
                return;
            }
            $scope.benchmarkState.busy = true;
            $scope.benchmarkState.error = '';
            $http.post('rest/syncds/devices/benchmark', {
                deviceID: $scope.benchmarkState.deviceID,
                durationS: 2
            }).then(function (resp) {
                $scope.benchmarkState.busy = false;
                $scope.benchmarkState.result = resp.data || null;
                if (typeof $scope.refreshFleetSummary === 'function') {
                    $scope.refreshFleetSummary();
                }
            }, function (err) {
                $scope.benchmarkState.busy = false;
                $scope.benchmarkState.error = extractHttpErrorMessage(err);
            });
        };

        $scope.$watch('fleetSummaryState.data', function () {
            $scope.computeTopologyLayout();
        });
        $scope.$watch('workspaceView', function (v) {
            if (v === 'topology') {
                if (typeof $scope.refreshFleetSummary === 'function') {
                    $scope.refreshFleetSummary();
                }
                if (typeof $scope.refreshLiveTransfers === 'function') {
                    $scope.refreshLiveTransfers(true);
                }
                $scope.refreshNetworkProfileState();
                $scope.computeTopologyLayout();
            }
        });
    });
