angular.module('syncthing.syncds')
    .controller('SyncDSInsightsCtrl', function ($scope, $translate, SyncDSUtils, SyncDSSecurityService, SyncDSInsightsService, SyncDSTelemetryService, syncdsHost) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;

        $scope.ignorePresets = SyncDSTelemetryService.getIgnorePresets();
        $scope.ignorePresetUndoStack = [];
        $scope.ignorePresetMessage = '';
        $scope.mobileDrawerOpen = false;
        $scope.diagnosticsState = { loading: false, devices: [], error: '', filterDeviceID: '' };
        $scope.portDiagState = { loading: false, report: null, message: '', error: '' };
        $scope.storageHealthState = { loading: false, report: null, pruneResult: null, error: '' };
        $scope.activityState = { loading: false, items: [], category: 'all', error: '' };
        $scope.selectedFolderTemplate = '';
        $scope.upgradeCheckBusy = false;
        $scope.upgradeCheckError = '';
        $scope.quickLock = {
            locked: false,
            role: 'admin',
            pinConfigured: false,
            viewerPinConfigured: false,
            passwordAuthEnabled: false,
            autoLockMinutes: 0,
            retryAfterSeconds: 0,
            unlockPin: '',
            busy: false,
            error: '',
            showForgotPin: false,
            forgotUsername: '',
            forgotPassword: '',
            forgotNewPin: '',
            forgotBusy: false,
            forgotError: ''
        };
        $scope.quickLockForm = { currentPin: '', newPin: '', viewerPin: '', busy: false, message: '', error: '' };
        $scope.auditState = { loading: false, loaded: false, entries: [], chainValid: true, verifiedCount: 0, brokenAtLine: 0, brokenReason: '', filter: '', role: '', query: '', from: '', to: '', error: '' };
        $scope.e2eeWizard = { generatedKey: '', strength: 'none', appliedCount: 0 };
        $scope.conflictsState = { loading: false, items: [], truncated: false, folderFilter: '', busyKey: '', error: '', message: '' };
        $scope.analyticsState = { loading: false, days: 14, data: null, bars: [], error: '' };
        $scope.deviceRoutesMap = {};
        $scope.routesBusy = {};
        $scope.doctorState = { busy: false, report: null, error: '' };

        $scope.openDeviceDiagnostics = function (deviceID) {
            $scope.doctorState = { busy: false, report: null, error: '' };
            $scope.refreshDeviceDiagnostics(deviceID || '');
            syncdsHost.showModal('#deviceDiagnostics');
        };

        $scope.refreshDeviceDiagnostics = function (deviceID) {
            $scope.diagnosticsState.loading = true;
            $scope.diagnosticsState.error = '';
            $scope.diagnosticsState.filterDeviceID = deviceID || '';
            SyncDSInsightsService.getDeviceDiagnostics(deviceID).then(function (devices) {
                $scope.diagnosticsState.devices = devices;
            }, function (err) {
                $scope.diagnosticsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.diagnosticsState.loading = false;
            });

            SyncDSInsightsService.getDeviceRoutes(deviceID, false).then(function (routeDevices) {
                var map = {};
                for (var i = 0; i < routeDevices.length; i++) {
                    map[routeDevices[i].deviceID] = routeDevices[i];
                }
                $scope.deviceRoutesMap = map;
            });

            $scope.portDiagState.loading = true;
            SyncDSInsightsService.getPortDiagnostics().then(function (rep) {
                $scope.portDiagState.report = rep;
            }).finally(function () {
                $scope.portDiagState.loading = false;
            });
        };

        $scope.probeDeviceRoutes = function (deviceID) {
            if (!deviceID) { return; }
            $scope.routesBusy[deviceID] = true;
            SyncDSInsightsService.getDeviceRoutes(deviceID, true).then(function (routeDevices) {
                for (var i = 0; i < routeDevices.length; i++) {
                    $scope.deviceRoutesMap[routeDevices[i].deviceID] = routeDevices[i];
                }
            }, function (err) {
                $scope.diagnosticsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.routesBusy[deviceID] = false;
            });
        };

        $scope.pinDeviceRoute = function (deviceID, address) {
            if (!deviceID || ($scope.quickLock && $scope.quickLock.role === 'viewer')) { return; }
            $scope.routesBusy[deviceID] = true;
            SyncDSInsightsService.pinDeviceRoute(deviceID, address).then(function () {
                return SyncDSInsightsService.getDeviceRoutes(deviceID, false).then(function (routeDevices) {
                    for (var i = 0; i < routeDevices.length; i++) {
                        $scope.deviceRoutesMap[routeDevices[i].deviceID] = routeDevices[i];
                    }
                });
            }, function (err) {
                $scope.diagnosticsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.routesBusy[deviceID] = false;
            });
        };

        $scope.runConnectionDoctor = function (deviceID) {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') { return; }
            $scope.doctorState.busy = true;
            $scope.doctorState.error = '';
            SyncDSInsightsService.runConnectionDoctor(deviceID || '').then(function (rep) {
                $scope.doctorState.report = rep;
                $scope.refreshDeviceDiagnostics(deviceID || '');
            }, function (err) {
                $scope.doctorState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.doctorState.busy = false;
            });
        };

        $scope.resolveGUIPortConflict = function (targetPort) {
            $scope.portDiagState.loading = true;
            $scope.portDiagState.message = '';
            $scope.portDiagState.error = '';
            SyncDSInsightsService.resolveGUIPort(targetPort).then(function (res) {
                $scope.portDiagState.message = $translate.instant('GUI port updated to {%url%}. Restart Sync DS to bind the new port.', { url: res.url || res.address });
            }, function (err) {
                $scope.portDiagState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.portDiagState.loading = false;
            });
        };

        $scope.openActivityModal = function () {
            $scope.refreshActivityFeed();
            syncdsHost.showModal('#activityFeed');
        };

        $scope.refreshActivityFeed = function () {
            $scope.activityState.loading = true;
            $scope.activityState.error = '';
            SyncDSInsightsService.getActivityFeed(60).then(function (items) {
                $scope.activityState.items = items;
            }, function (err) {
                $scope.activityState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.activityState.loading = false;
            });
        };

        $scope.filteredActivityItems = function () {
            var items = ($scope.activityState && $scope.activityState.items) || [];
            var cat = ($scope.activityState && $scope.activityState.category) || 'all';
            if (cat === 'all') { return items; }
            return items.filter(function (it) { return it.category === cat; });
        };

        $scope.folderETA = function (folder) {
            return SyncDSTelemetryService.folderETA(folder, $scope.model, $scope.connectionsTotal);
        };

        $scope.deviceETA = function (deviceCfg) {
            return SyncDSTelemetryService.deviceETA(deviceCfg, $scope.completion, $scope.connections);
        };

        $scope.applyFolderTemplate = function (templateId) {
            $scope.selectedFolderTemplate = templateId;
            SyncDSTelemetryService.applyFolderTemplate($scope.currentFolder, templateId, $scope.setDefaultsForFolderType);
        };

        $scope.checkUpgradeNow = function () {
            $scope.upgradeCheckBusy = true;
            $scope.upgradeCheckError = '';
            return SyncDSInsightsService.checkUpgrade().then(function (data) {
                $scope.upgradeInfo = data;
            }, function (err) {
                $scope.upgradeCheckError = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.upgradeCheckBusy = false;
            });
        };

        $scope.openUpgradeFromSettings = function () { syncdsHost.hideModal('#settings'); syncdsHost.showModal('#upgrade'); };
        $scope.openUpgradeFromCenter = function () { syncdsHost.hideModal('#notificationCenter'); syncdsHost.showModal('#upgrade'); };
        $scope.openSettingsFromCenter = function (tab) { syncdsHost.hideModal('#notificationCenter'); $scope.showSettings(tab || '#settings-general'); };

        $scope.notificationCenterCount = function () {
            var count = 0;
            if ($scope.pendingDevices) { count += Object.keys($scope.pendingDevices).length; }
            if ($scope.pendingFolders) {
                for (var fid in $scope.pendingFolders) {
                    if ($scope.pendingFolders[fid] && $scope.pendingFolders[fid].offeredBy) {
                        count += Object.keys($scope.pendingFolders[fid].offeredBy).length;
                    }
                }
            }
            if ($scope.upgradeInfo && ($scope.upgradeInfo.newer || $scope.upgradeInfo.majorNewer)) { count += 1; }
            if ($scope.backupScheduleStatus && ($scope.backupScheduleStatus.lastError || $scope.backupScheduleStatus.overdue)) { count += 1; }
            if ($scope.errorList) { count += $scope.errorList().length; }
            return count;
        };

        $scope.refreshNotificationCenter = function () {
            if ($scope.refreshBackupScheduleStatus) {
                $scope.refreshBackupScheduleStatus();
            }
            $scope.checkUpgradeNow();
        };

        $scope.openNotificationCenter = function () {
            if ($scope.refreshBackupScheduleStatus) {
                $scope.refreshBackupScheduleStatus();
            }
            syncdsHost.showModal('#notificationCenter');
        };

        function applyLockStatus(data) {
            if (!data) { return; }
            $scope.quickLock.locked = !!data.locked;
            $scope.quickLock.role = data.role || 'admin';
            $scope.quickLock.pinConfigured = !!data.pinConfigured;
            $scope.quickLock.viewerPinConfigured = !!data.viewerPinConfigured;
            $scope.quickLock.passwordAuthEnabled = !!data.passwordAuthEnabled;
            $scope.quickLock.autoLockMinutes = data.autoLockMinutes || 0;
            $scope.quickLock.retryAfterSeconds = data.retryAfterSeconds || 0;
        }

        $scope.openAuditTrail = function () {
            syncdsHost.showModal('#auditTrailModal');
            $scope.refreshAuditTrail('');
        };

        $scope.refreshAuditTrail = function (filter) {
            $scope.auditState.loading = true;
            $scope.auditState.error = '';
            if (filter !== undefined) {
                $scope.auditState.filter = filter || '';
            }
            return SyncDSSecurityService.getAuditTrail(100, $scope.auditState.filter, {
                role: $scope.auditState.role,
                query: $scope.auditState.query,
                from: $scope.auditState.from,
                to: $scope.auditState.to
            }).then(function (res) {
                $scope.auditState.loaded = true;
                $scope.auditState.entries = res.entries || [];
                $scope.auditState.chainValid = res.chainValid !== false;
                $scope.auditState.verifiedCount = res.verifiedCount || 0;
                $scope.auditState.brokenAtLine = res.brokenAtLine || 0;
                $scope.auditState.brokenReason = res.brokenReason || '';
            }, function (err) {
                $scope.auditState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.auditState.loading = false;
            });
        };

        $scope.auditExportURL = function (format) {
            var q = ['format=' + encodeURIComponent(format || 'jsonl')];
            if ($scope.auditState.filter) { q.push('action=' + encodeURIComponent($scope.auditState.filter)); }
            if ($scope.auditState.role) { q.push('role=' + encodeURIComponent($scope.auditState.role)); }
            if ($scope.auditState.query) { q.push('q=' + encodeURIComponent($scope.auditState.query)); }
            if ($scope.auditState.from) { q.push('from=' + encodeURIComponent($scope.auditState.from)); }
            if ($scope.auditState.to) { q.push('to=' + encodeURIComponent($scope.auditState.to)); }
            return 'rest/syncds/audit/export?' + q.join('&');
        };

        $scope.applyStrongE2EEKey = function () {
            if (!$scope.currentSharing) { return; }
            var key = SyncDSSecurityService.generateStrongKey(24);
            $scope.e2eeWizard.generatedKey = key;
            $scope.e2eeWizard.strength = SyncDSSecurityService.evaluateKeyStrength(key).level;
            $scope.e2eeWizard.appliedCount = 0;

            var passwords = $scope.currentSharing.encryptionPasswords || {};
            var allDevices = ($scope.currentSharing.shared || []).concat($scope.currentSharing.unrelated || []);
            allDevices.forEach(function (dev) {
                if (dev && (dev.untrusted || ($scope.pendingIsRemoteEncrypted && $scope.pendingIsRemoteEncrypted($scope.currentFolder && $scope.currentFolder.id, dev.deviceID)) || $scope.currentSharing.selected[dev.deviceID])) {
                    $scope.currentSharing.selected[dev.deviceID] = true;
                    passwords[dev.deviceID] = key;
                    $scope.e2eeWizard.appliedCount++;
                }
            });
            $scope.currentSharing.encryptionPasswords = passwords;
        };

        $scope.refreshLockStatus = function () {
            return SyncDSSecurityService.getStatus().then(applyLockStatus, function () {});
        };

        $scope.lockGUI = function () {
            $scope.quickLock.error = '';
            $scope.quickLock.unlockPin = '';
            return SyncDSSecurityService.lock().then(function (data) {
                applyLockStatus(data);
                $scope.quickLock.locked = true;
            }, function (err) {
                $scope.quickLock.error = extractHttpErrorMessage(err);
            });
        };

        $scope.unlockGUI = function () {
            if (!$scope.quickLock.unlockPin || $scope.quickLock.busy) { return; }
            $scope.quickLock.busy = true;
            $scope.quickLock.error = '';
            SyncDSSecurityService.unlock($scope.quickLock.unlockPin).then(function (data) {
                applyLockStatus(data);
                $scope.quickLock.locked = false;
                $scope.quickLock.unlockPin = '';
                $scope.quickLock.retryAfterSeconds = 0;
                $scope.quickLock.showForgotPin = false;
                $scope.refresh();
            }, function (err) {
                $scope.quickLock.error = extractHttpErrorMessage(err);
                $scope.quickLock.unlockPin = '';
                $scope.refreshLockStatus();
            }).finally(function () {
                $scope.quickLock.busy = false;
            });
        };

        $scope.toggleForgotPin = function () {
            $scope.quickLock.showForgotPin = !$scope.quickLock.showForgotPin;
            $scope.quickLock.forgotError = '';
            $scope.quickLock.forgotPassword = '';
            if (!$scope.quickLock.forgotUsername && $scope.config && $scope.config.gui && $scope.config.gui.user) {
                $scope.quickLock.forgotUsername = $scope.config.gui.user;
            }
        };

        $scope.resetPinWithMasterPassword = function () {
            if ($scope.quickLock.forgotBusy || !$scope.quickLock.forgotUsername || !$scope.quickLock.forgotPassword) {
                return;
            }
            $scope.quickLock.forgotBusy = true;
            $scope.quickLock.forgotError = '';
            return SyncDSSecurityService.resetPinWithPassword({
                username: $scope.quickLock.forgotUsername,
                password: $scope.quickLock.forgotPassword,
                newPin: ($scope.quickLock.forgotNewPin || '').trim()
            }).then(function (data) {
                applyLockStatus(data);
                $scope.quickLock.locked = false;
                $scope.quickLock.showForgotPin = false;
                $scope.quickLock.forgotPassword = '';
                $scope.quickLock.forgotNewPin = '';
                $scope.quickLock.unlockPin = '';
                $scope.refresh();
            }, function (err) {
                $scope.quickLock.forgotError = extractHttpErrorMessage(err);
                $scope.quickLock.forgotPassword = '';
                $scope.refreshLockStatus();
            }).finally(function () {
                $scope.quickLock.forgotBusy = false;
            });
        };

        $scope.saveQuickLockPIN = function (clearPin) {
            $scope.quickLockForm.busy = true;
            $scope.quickLockForm.message = '';
            $scope.quickLockForm.error = '';
            var payload = {
                currentPin: $scope.quickLockForm.currentPin || '',
                newPin: clearPin ? '' : ($scope.quickLockForm.newPin || '__KEEP__')
            };
            if (clearPin) {
                payload.viewerPin = '';
            } else if ($scope.quickLockForm.viewerPin) {
                payload.viewerPin = $scope.quickLockForm.viewerPin;
            } else {
                payload.viewerPin = '__KEEP__';
            }
            if ($scope.tmpGUI && typeof $scope.tmpGUI.autoLockMinutes === 'number') {
                payload.autoLockMinutes = $scope.tmpGUI.autoLockMinutes;
            }
            SyncDSSecurityService.savePin(payload).then(function (data) {
                applyLockStatus(data);
                $scope.quickLockForm.currentPin = '';
                $scope.quickLockForm.newPin = '';
                $scope.quickLockForm.viewerPin = '';
                $scope.quickLockForm.message = clearPin
                    ? $translate.instant('Quick Lock PIN removed.')
                    : $translate.instant('Quick Lock PIN updated.');
            }, function (err) {
                $scope.quickLockForm.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.quickLockForm.busy = false;
            });
        };

        $scope.openConflictManager = function (folderID) {
            $scope.conflictsState.folderFilter = folderID || '';
            $scope.conflictsState.message = '';
            $scope.conflictsState.error = '';
            syncdsHost.showModal('#conflictManager');
            $scope.refreshConflicts();
        };

        $scope.refreshConflicts = function () {
            $scope.conflictsState.loading = true;
            $scope.conflictsState.error = '';
            return SyncDSInsightsService.getConflicts().then(function (data) {
                $scope.conflictsState.items = data.conflicts || [];
                $scope.conflictsState.truncated = !!data.truncated;
            }, function (err) {
                $scope.conflictsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.conflictsState.loading = false;
            });
        };

        $scope.filteredConflicts = function () {
            var items = $scope.conflictsState.items || [];
            var filter = $scope.conflictsState.folderFilter;
            if (!filter) { return items; }
            return items.filter(function (item) { return item.folderID === filter; });
        };

        $scope.resolveConflict = function (item, action) {
            $scope.conflictsState.busyKey = item.folderID + ':' + item.conflictPath;
            $scope.conflictsState.error = '';
            $scope.conflictsState.message = '';
            SyncDSInsightsService.resolveConflict(item.folderID, item.conflictPath, action).then(function () {
                $scope.conflictsState.message = action === 'keep_conflict'
                    ? $translate.instant('Conflict file promoted as the active file.')
                    : $translate.instant('Conflict file deleted.');
                $scope.refreshConflicts();
            }, function (err) {
                $scope.conflictsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.conflictsState.busyKey = '';
            });
        };

        $scope.openAnalyticsModal = function () {
            syncdsHost.showModal('#analyticsModal');
            $scope.refreshAnalytics($scope.analyticsState.days || 14);
        };

        $scope.refreshAnalytics = function (days) {
            var windowDays = days || $scope.analyticsState.days || 14;
            $scope.analyticsState.days = windowDays;
            $scope.analyticsState.loading = true;
            $scope.analyticsState.error = '';
            $scope.storageHealthState.loading = true;
            SyncDSInsightsService.getStorageHealth().then(function (rep) {
                $scope.storageHealthState.report = rep;
            }).finally(function () {
                $scope.storageHealthState.loading = false;
            });
            return SyncDSInsightsService.getAnalytics(windowDays).then(function (data) {
                $scope.analyticsState.data = data;
                $scope.analyticsState.bars = SyncDSInsightsService.buildAnalyticsBars(data.daily || []);
            }, function (err) {
                $scope.analyticsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.analyticsState.loading = false;
            });
        };

        $scope.pruneOldVersions = function (days, dryRun, folderId) {
            $scope.storageHealthState.loading = true;
            $scope.storageHealthState.error = '';
            SyncDSInsightsService.pruneOldVersions(days || 30, !!dryRun, folderId || '').then(function (res) {
                $scope.storageHealthState.pruneResult = res;
                if (!dryRun) {
                    return SyncDSInsightsService.getStorageHealth().then(function (rep) {
                        $scope.storageHealthState.report = rep;
                    });
                }
            }, function (err) {
                $scope.storageHealthState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.storageHealthState.loading = false;
            });
        };

        $scope.applyIgnorePreset = function (preset) {
            if (!preset || ($scope.ignores && $scope.ignores.disabled)) { return; }
            var currentText = ($scope.ignores && $scope.ignores.text) || '';
            var res = SyncDSTelemetryService.mergeIgnorePresets(currentText, [preset.id]);
            if (res.addedCount > 0) {
                $scope.ignorePresetUndoStack.push(currentText);
                $scope.ignores.text = res.text;
                $scope.ignorePresetMessage = $translate.instant('Added {%count%} ignore patterns.', { count: res.addedCount });
            } else {
                $scope.ignorePresetMessage = $translate.instant('Preset patterns are already present.');
            }
        };

        $scope.undoIgnorePreset = function () {
            if (!$scope.ignorePresetUndoStack || $scope.ignorePresetUndoStack.length === 0) { return; }
            $scope.ignores.text = $scope.ignorePresetUndoStack.pop();
            $scope.ignorePresetMessage = '';
        };

        $scope.initSettingsInsights = function () {
            $scope.quickLockForm = { currentPin: '', newPin: '', viewerPin: '', busy: false, message: '', error: '' };
            $scope.refreshLockStatus();
        };

        $scope.toggleMobileDrawer = function (state) {
            $scope.mobileDrawerOpen = typeof state === 'boolean' ? state : !$scope.mobileDrawerOpen;
        };
    });
