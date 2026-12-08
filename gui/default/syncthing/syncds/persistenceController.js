angular.module('syncthing.syncds')
    .controller('SyncDSPersistenceCtrl', function ($scope, $http, $timeout, $translate, SyncDSUtils, SyncDSPersistenceService, SyncDSBackupService, SyncDSSecurityService, syncdsHost) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;

        $scope.daemonStatus = {};
        $scope.tmpPersistence = {};
        $scope.origPersistence = {};
        $scope.serviceActionBusy = false;
        $scope.serviceActionMessage = '';
        $scope.serviceActionError = '';
        $scope.bandwidthProfileState = { profile: 'unlimited' };
        $scope.bwScheduleDraft = { name: 'Work Hours', startHHMM: '08:00', endHHMM: '17:00', maxSendKbps: 2048, maxRecvKbps: 5120 };
        $scope.bwScheduleState = { busy: false, message: '', error: '' };
        $scope.backupScheduleStatus = null;
        $scope.alertEventOptions = [
            { id: 'device_disconnected', label: 'Device Disconnected' },
            { id: 'file_conflict', label: 'File Conflict Detected' },
            { id: 'backup_completed', label: 'Backup Completed' },
            { id: 'backup_overdue', label: 'Auto-Backup Overdue' },
            { id: 'disk_low', label: 'Low Disk Space' }
        ];
        $scope.alertsEventMap = {
            device_disconnected: true,
            file_conflict: true,
            backup_completed: true,
            backup_overdue: true,
            disk_low: true
        };
        $scope.alertsForm = {
            enabled: false,
            cooldownMinutes: 15,
            events: ['device_disconnected', 'file_conflict', 'backup_completed', 'backup_overdue', 'disk_low'],
            telegram: { enabled: false, botToken: '', chatId: '', format: 'markdown' },
            webhook: { enabled: false, url: '', hmacSecret: '' },
            email: { enabled: false, smtpHost: '', smtpPort: 587, username: '', password: '', from: '', to: '', format: 'html' }
        };
        $scope.alertsState = { busy: false, message: '', error: '' };

        $scope.refreshDaemonStatus = function () {
            return SyncDSPersistenceService.getDaemonStatus().then(function (data) {
                $scope.daemonStatus = data;
            });
        };

        $scope.initSettingsPersistence = function () {
            $scope.serviceActionBusy = false;
            $scope.serviceActionMessage = '';
            $scope.serviceActionError = '';
            $scope.backupState = { busy: false, message: '', error: '', confirmSnap: '' };
            $scope.backupExport = { passphrase: '', includeHttps: true };
            $scope.backupRestore = { fileName: '', dataBase64: '', passphrase: '', preview: null, confirmArmed: false };
            $scope.backupSnapshots = {
                dir: '',
                enabled: !!($scope.tmpOptions && $scope.tmpOptions.autoBackupEnabled),
                retention: ($scope.tmpOptions && $scope.tmpOptions.backupRetentionCount) || 10,
                snapshots: []
            };
            $scope.refreshBackupSnapshots();
            $scope.refreshBackupScheduleStatus();

            $scope.origPersistence = {
                autoStartEnabled: !!($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.enabled),
                autoStartSupported: !!($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.supported),
                autoStartCommand: ($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.command) || '',
                trayAutoStartEnabled: !!($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.trayEnabled),
                trayCommand: ($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.trayCommand) || '',
                serviceSupported: !!($scope.daemonStatus.service && $scope.daemonStatus.service.supported),
                serviceHomeMode: ''
            };
            $scope.tmpPersistence = angular.copy($scope.origPersistence);

            $scope.refreshDaemonStatus().then(function () {
                $scope.origPersistence.autoStartEnabled = !!($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.enabled);
                $scope.origPersistence.autoStartSupported = !!($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.supported);
                $scope.origPersistence.autoStartCommand = ($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.command) || '';
                $scope.origPersistence.trayAutoStartEnabled = !!($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.trayEnabled);
                $scope.origPersistence.trayCommand = ($scope.daemonStatus.autoStart && $scope.daemonStatus.autoStart.trayCommand) || '';
                $scope.origPersistence.serviceSupported = !!($scope.daemonStatus.service && $scope.daemonStatus.service.supported);
                $scope.tmpPersistence = angular.copy($scope.origPersistence);
                $scope.tmpPersistence.serviceHomeMode = '';
            });
            $scope.refreshBandwidthProfile();
            $scope.refreshAlertsConfig();
        };

        $scope.refreshAlertsConfig = function () {
            $scope.alertsState.error = '';
            return SyncDSPersistenceService.getAlertsConfig().then(function (data) {
                if (data) {
                    $scope.alertsForm = angular.extend({}, $scope.alertsForm, data);
                    $scope.alertsForm.telegram = angular.extend({ enabled: false, botToken: '', chatId: '', format: 'markdown' }, data.telegram);
                    $scope.alertsForm.webhook = angular.extend({ enabled: false, url: '', hmacSecret: '' }, data.webhook);
                    $scope.alertsForm.email = angular.extend({ enabled: false, smtpHost: '', smtpPort: 587, username: '', password: '', from: '', to: '', format: 'html' }, data.email);
                    var evList = Array.isArray(data.events) && data.events.length > 0 ? data.events : $scope.alertEventOptions.map(function (o) { return o.id; });
                    $scope.alertsEventMap = {};
                    evList.forEach(function (k) { $scope.alertsEventMap[k] = true; });
                }
            }, function () {});
        };

        $scope.saveAlertsConfig = function () {
            $scope.alertsState.busy = true;
            $scope.alertsState.message = '';
            $scope.alertsState.error = '';
            var selectedEvents = [];
            angular.forEach($scope.alertsEventMap, function (checked, id) {
                if (checked) { selectedEvents.push(id); }
            });
            $scope.alertsForm.events = selectedEvents;
            SyncDSPersistenceService.saveAlertsConfig($scope.alertsForm).then(function (saved) {
                if (saved) {
                    $scope.alertsForm = saved;
                }
                $scope.alertsState.message = $translate.instant('Remote alert channels saved.');
            }, function (err) {
                $scope.alertsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.alertsState.busy = false;
            });
        };

        $scope.testAlertsConfig = function () {
            $scope.alertsState.busy = true;
            $scope.alertsState.message = '';
            $scope.alertsState.error = '';
            SyncDSPersistenceService.testAlertsConfig().then(function (rep) {
                var sent = (rep && rep.sentChannels) || [];
                var errs = (rep && rep.errors) || {};
                var errKeys = Object.keys(errs);
                if (errKeys.length > 0) {
                    $scope.alertsState.error = errKeys.map(function (k) { return k + ': ' + errs[k]; }).join('; ');
                } else if (sent.length > 0) {
                    $scope.alertsState.message = $translate.instant('Test alert sent via {%channels%}.', { channels: sent.join(', ') });
                } else {
                    $scope.alertsState.error = $translate.instant('Enable and save at least one alert channel before testing.');
                }
            }, function (err) {
                $scope.alertsState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.alertsState.busy = false;
            });
        };

        $scope.manageWindowsService = function (action) {
            $scope.serviceActionBusy = true;
            $scope.serviceActionMessage = '';
            $scope.serviceActionError = '';
            var needsElevation = !($scope.daemonStatus && $scope.daemonStatus.canManageService);
            var serviceHomeMode = ($scope.tmpPersistence && $scope.tmpPersistence.serviceHomeMode) || '';

            function pollHandoffHealth(attemptsLeft) {
                if (attemptsLeft <= 0) {
                    $scope.refreshDaemonStatus();
                    return;
                }
                $timeout(function () {
                    $http.get(urlbase + '/noauth/health').then(function () {
                        $scope.refreshDaemonStatus();
                        $scope.serviceActionMessage = $translate.instant('SyncDS Windows service is now running.');
                    }, function () {
                        pollHandoffHealth(attemptsLeft - 1);
                    });
                }, 600);
            }

            SyncDSPersistenceService.manageWindowsService(action, needsElevation, serviceHomeMode).then(function (data) {
                $scope.daemonStatus = data;
                if (data && data.handoffRestarting) {
                    $scope.serviceActionMessage = $translate.instant('Handing off control to SyncDS Windows Service...');
                    pollHandoffHealth(25);
                } else if (data && data.elevationRequested) {
                    $scope.serviceActionMessage = $translate.instant('Windows service updated successfully via UAC elevation.');
                    $timeout($scope.refreshDaemonStatus, 800);
                } else {
                    $scope.serviceActionMessage = $translate.instant('Windows service state updated.');
                }
            }, function (errResp) {
                var d = errResp && errResp.data;
                var msg = '';
                if (d && d.elevationCancelled) {
                    msg = $translate.instant('Windows UAC prompt was cancelled. Please approve administrator elevation to manage the background service.');
                } else if (d && (d.output || d.error)) {
                    msg = d.output ? (d.error + ' — ' + d.output) : d.error;
                } else if (typeof d === 'string' && d.trim()) {
                    msg = d.trim();
                } else {
                    msg = $translate.instant('Failed to manage Windows service.');
                }
                $scope.serviceActionError = msg;
                $scope.refreshDaemonStatus();
            }).finally(function () {
                $scope.serviceActionBusy = false;
            });
        };

        $scope.setQuickTheme = function (theme) {
            if (!theme || ($scope.config && $scope.config.gui && $scope.config.gui.theme === theme)) { return; }
            SyncDSPersistenceService.setTheme(theme).then(function () {
                document.location.reload(true);
            }, $scope.emitHTTPError);
        };

        $scope.refreshBandwidthProfile = function () {
            return SyncDSPersistenceService.getBandwidthProfile().then(function (data) {
                $scope.bandwidthProfileState = data;
                $scope.tmpBandwidthSchedules = angular.copy((data && data.schedules) || []);
            });
        };

        $scope.addBandwidthScheduleRule = function () {
            if (!Array.isArray($scope.tmpBandwidthSchedules)) {
                $scope.tmpBandwidthSchedules = [];
            }
            var d = $scope.bwScheduleDraft || {};
            $scope.tmpBandwidthSchedules.push({
                id: 'rule-' + Date.now(),
                name: d.name || 'Work Hours',
                enabled: true,
                days: [0, 1, 2, 3, 4],
                startHHMM: d.startHHMM || '08:00',
                endHHMM: d.endHHMM || '17:00',
                maxSendKbps: parseInt(d.maxSendKbps, 10) || 0,
                maxRecvKbps: parseInt(d.maxRecvKbps, 10) || 0,
                profile: 'custom'
            });
        };

        $scope.removeBandwidthScheduleRule = function (idx) {
            if (Array.isArray($scope.tmpBandwidthSchedules)) {
                $scope.tmpBandwidthSchedules.splice(idx, 1);
            }
        };

        $scope.saveBandwidthSchedules = function () {
            $scope.bwScheduleState.busy = true;
            $scope.bwScheduleState.message = '';
            $scope.bwScheduleState.error = '';
            SyncDSPersistenceService.saveBandwidthSchedule($scope.tmpBandwidthSchedules || []).then(function (data) {
                $scope.bandwidthProfileState = data;
                $scope.tmpBandwidthSchedules = angular.copy((data && data.schedules) || []);
                $scope.bwScheduleState.message = $translate.instant('Bandwidth schedule rules saved.');
            }, function (err) {
                $scope.bwScheduleState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.bwScheduleState.busy = false;
            });
        };

        $scope.snoozeBandwidthSchedule = function (minutes) {
            $scope.bwScheduleState.busy = true;
            $scope.bwScheduleState.error = '';
            SyncDSPersistenceService.saveBandwidthSchedule(null, minutes).then(function (data) {
                $scope.bandwidthProfileState = data;
                $scope.bwScheduleState.message = minutes > 0
                    ? $translate.instant('Scheduled throttling snoozed for 1 hour.')
                    : $translate.instant('Bandwidth schedule snooze cleared.');
            }, function (err) {
                $scope.bwScheduleState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.bwScheduleState.busy = false;
            });
        };

        $scope.setBandwidthProfile = function (profile) {
            if (!profile) { return; }
            SyncDSPersistenceService.setBandwidthProfile(profile).then(function (data) {
                $scope.bandwidthProfileState = data;
                syncdsHost.refreshConfig();
            }, $scope.emitHTTPError);
        };

        $scope.refreshBackupSnapshots = function () {
            return SyncDSBackupService.listSnapshots().then(function (data) {
                $scope.backupSnapshots = data;
            }, function (err) {
                if ($scope.backupState) {
                    $scope.backupState.error = extractHttpErrorMessage(err);
                }
            });
        };

        $scope.createManualSnapshot = function () {
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            SyncDSBackupService.createSnapshot().then(function () {
                $scope.backupState.message = $translate.instant('Local recovery snapshot created.');
                return $scope.refreshBackupSnapshots();
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.backupState.busy = false;
            });
        };

        $scope.restoreSnapshot = function (name) {
            if (!name) { return; }
            $scope.backupState.busy = true;
            $scope.backupState.confirmSnap = '';
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            SyncDSBackupService.restoreSnapshot(name).then(function () {
                $scope.backupState.message = $translate.instant('Snapshot restored successfully. Sync DS is restarting…');
                syncdsHost.hideModal('#settings');
                syncdsHost.setRestarting(true);
                syncdsHost.showModal('#restarting');
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
                $scope.backupState.busy = false;
            });
        };

        $scope.deleteSnapshot = function (name) {
            if (!name) { return; }
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            SyncDSBackupService.deleteSnapshot(name).then(function () {
                return $scope.refreshBackupSnapshots();
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.backupState.busy = false;
            });
        };

        $scope.exportBackupBundle = function () {
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            var payload = {
                passphrase: ($scope.backupExport && $scope.backupExport.passphrase) || '',
                includeHttps: !($scope.backupExport && $scope.backupExport.includeHttps === false)
            };
            SyncDSBackupService.exportBundle(payload).then(function () {
                $scope.backupState.message = $translate.instant('Backup bundle exported successfully.');
            }, function (err) {
                $scope.backupState.error = SyncDSUtils.parseArrayBufferError(err, extractHttpErrorMessage(err));
            }).finally(function () {
                $scope.backupState.busy = false;
            });
        };

        $scope.triggerBackupFileSelect = function () {
            var input = document.getElementById('backupRestoreFileInput');
            if (input) { input.value = ''; input.click(); }
        };

        $scope.onBackupFileSelected = function (inputEl) {
            if (!inputEl || !inputEl.files || !inputEl.files.length) { return; }
            var file = inputEl.files[0];
            var reader = new FileReader();
            reader.onload = function (ev) {
                $scope.$apply(function () {
                    var result = (ev && ev.target && ev.target.result) || '';
                    var commaIdx = result.indexOf(',');
                    $scope.backupRestore.fileName = file.name;
                    $scope.backupRestore.dataBase64 = commaIdx >= 0 ? result.slice(commaIdx + 1) : result;
                    $scope.backupRestore.preview = null;
                    $scope.backupRestore.confirmArmed = false;
                    $scope.backupState.error = '';
                    $scope.backupState.message = '';
                });
            };
            reader.readAsDataURL(file);
        };

        $scope.inspectBackupBundle = function () {
            if (!$scope.backupRestore.dataBase64) { return; }
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            $scope.backupRestore.preview = null;
            SyncDSBackupService.inspectBundle($scope.backupRestore.dataBase64, $scope.backupRestore.passphrase).then(function (data) {
                $scope.backupRestore.preview = data;
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.backupState.busy = false;
            });
        };

        $scope.restoreBackupBundle = function () {
            if (!$scope.backupRestore.dataBase64) { return; }
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            $scope.backupRestore.confirmArmed = false;
            SyncDSBackupService.restoreBundle($scope.backupRestore.dataBase64, $scope.backupRestore.passphrase).then(function () {
                $scope.backupState.message = $translate.instant('Backup restored successfully. Sync DS is restarting…');
                syncdsHost.hideModal('#settings');
                syncdsHost.setRestarting(true);
                syncdsHost.showModal('#restarting');
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
                $scope.backupState.busy = false;
            });
        };

        $scope.refreshBackupScheduleStatus = function () {
            return SyncDSBackupService.getScheduleStatus().then(function (data) {
                $scope.backupScheduleStatus = data;
            });
        };

        $scope.showScheduledPassphrase = false;

        $scope.useDefaultBackupDir = function () {
            if ($scope.tmpOptions && $scope.backupScheduleStatus && $scope.backupScheduleStatus.defaultTargetDir) {
                $scope.tmpOptions.scheduledBackupDir = $scope.backupScheduleStatus.defaultTargetDir;
            }
        };

        $scope.generateScheduledBackupPassphrase = function () {
            if ($scope.tmpOptions) {
                $scope.tmpOptions.scheduledBackupPassphrase = SyncDSSecurityService.generateStrongKey(20);
                $scope.showScheduledPassphrase = true;
            }
        };

        $scope.enableSmartAutoBackup = function () {
            if ($scope.quickLock && $scope.quickLock.role === 'viewer') {
                return;
            }
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            var opts = $scope.tmpOptions || {};
            SyncDSBackupService.enableSmartSchedule({
                interval: opts.scheduledBackupInterval || 'daily',
                targetDir: opts.scheduledBackupDir || '',
                retention: opts.scheduledBackupRetention || 7,
                passphrase: opts.scheduledBackupPassphrase || '',
                runNow: true
            }).then(function (data) {
                $scope.backupScheduleStatus = data || $scope.backupScheduleStatus;
                if ($scope.tmpOptions && data) {
                    $scope.tmpOptions.scheduledBackupEnabled = true;
                    $scope.tmpOptions.scheduledBackupInterval = data.interval || 'daily';
                    $scope.tmpOptions.scheduledBackupDir = data.targetDir || $scope.tmpOptions.scheduledBackupDir;
                    $scope.tmpOptions.scheduledBackupRetention = data.retention || 7;
                }
                $scope.backupState.message = $translate.instant('Automatic backup enabled and first snapshot saved.');
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.backupState.busy = false;
            });
        };

        $scope.runScheduledBackupNow = function () {
            $scope.backupState.busy = true;
            $scope.backupState.message = '';
            $scope.backupState.error = '';
            SyncDSBackupService.runScheduleNow().then(function (data) {
                $scope.backupScheduleStatus = data || $scope.backupScheduleStatus;
                $scope.backupState.message = $translate.instant('Scheduled backup completed successfully.');
            }, function (err) {
                $scope.backupState.error = extractHttpErrorMessage(err);
                $scope.refreshBackupScheduleStatus();
            }).finally(function () {
                $scope.backupState.busy = false;
            });
        };
    });
