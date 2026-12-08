angular.module('syncthing.syncds')
    .controller('SyncDSFleetCtrl', function ($scope, $timeout, $translate, $window, SyncDSUtils, SyncDSInviteService, SyncDSBackupService, SyncDSInsightsService, SyncDSCommandPaletteService, syncdsHost) {
        'use strict';

        var extractHttpErrorMessage = SyncDSUtils.extractHttpErrorMessage;

        $scope.localInvite = {};
        $scope.inviteCopied = false;
        $scope.invitePaste = { token: '' };
        $scope.inviteBundle = { selected: {}, incomingFolders: [], accepted: {} };
        $scope.deployKitState = { serviceHomeMode: 'shared', busy: false, message: '', error: '' };
        $scope.fleetSummaryState = { loading: false, data: null, error: '' };
        $scope.commandPalette = { query: '', all: [], filtered: [], selectedIndex: 0 };
        $scope.folderActionToast = {};

        var validViews = ['overview', 'topology', 'folders', 'devices', 'security', 'lab', 'settings'];
        var savedView = 'overview';
        var savedCollapsed = false;
        var savedFolderViewMode = 'grid';
        try {
            savedView = $window.localStorage.getItem('syncdsWorkspaceView') || 'overview';
            savedCollapsed = $window.localStorage.getItem('syncdsSidebarCollapsed') === '1';
            savedFolderViewMode = $window.localStorage.getItem('syncdsFolderViewMode') || 'grid';
        } catch (e) { /* ignore storage restrictions */ }
        if (validViews.indexOf(savedView) === -1) {
            savedView = 'overview';
        }
        if (savedFolderViewMode !== 'table') {
            savedFolderViewMode = 'grid';
        }
        $scope.workspaceView = savedView;
        $scope.sidebarCollapsed = savedCollapsed;
        $scope.folderViewMode = savedFolderViewMode;
        $scope.devicesShowTopology = true;

        $scope.setFolderViewMode = function (mode) {
            $scope.folderViewMode = mode === 'table' ? 'table' : 'grid';
            try {
                $window.localStorage.setItem('syncdsFolderViewMode', $scope.folderViewMode);
            } catch (e) { /* ignore */ }
        };

        $scope.setWorkspaceView = function (view) {
            if (validViews.indexOf(view) === -1) {
                view = 'overview';
            }
            $scope.workspaceView = view;
            $scope.mobileDrawerOpen = false;
            try {
                $window.localStorage.setItem('syncdsWorkspaceView', view);
            } catch (e) { /* ignore */ }
            if (view === 'overview' || view === 'devices' || view === 'topology') {
                $scope.refreshFleetSummary();
                $timeout(function () {
                    $window.dispatchEvent(new Event('resize'));
                }, 60);
            } else if (view === 'lab') {
                if (typeof $scope.refreshLabPorts === 'function') {
                    $scope.refreshLabPorts();
                }
                if (typeof $scope.loadFleetDigest === 'function' && $scope.networkLab) {
                    $scope.loadFleetDigest($scope.networkLab.digestPeriod || 'daily');
                }
            } else if (view === 'settings') {
                if (typeof $scope.initSettingsWorkingCopy === 'function') {
                    $scope.initSettingsWorkingCopy();
                }
            } else if (view === 'security') {
                if (typeof $scope.refreshConflicts === 'function') {
                    $scope.refreshConflicts();
                }
                if (typeof $scope.refreshAuditTrail === 'function' && $scope.auditState && !$scope.auditState.loaded) {
                    $scope.refreshAuditTrail('');
                }
            }
            if ($window.scrollTo) {
                $window.scrollTo(0, 0);
            }
        };

        $scope.toggleSidebar = function () {
            $scope.sidebarCollapsed = !$scope.sidebarCollapsed;
            try {
                $window.localStorage.setItem('syncdsSidebarCollapsed', $scope.sidebarCollapsed ? '1' : '0');
            } catch (e) { /* ignore */ }
        };

        function copyTextFallback(text) {
            if (navigator.clipboard && navigator.clipboard.writeText) {
                return navigator.clipboard.writeText(text);
            }
            var ta = document.createElement('textarea');
            ta.value = text;
            ta.setAttribute('readonly', '');
            ta.style.position = 'fixed';
            ta.style.opacity = '0';
            document.body.appendChild(ta);
            ta.select();
            try { document.execCommand('copy'); } catch (e) { /* ignore */ }
            document.body.removeChild(ta);
            return Promise.resolve();
        }

        $scope.openOrCopyFolderPath = function (folder, $event) {
            if ($event && $event.stopPropagation) { $event.stopPropagation(); }
            if (!folder || !folder.id) { return; }
            var setToast = function (label) {
                $scope.folderActionToast[folder.id] = label;
                $timeout(function () {
                    if ($scope.folderActionToast[folder.id] === label) {
                        delete $scope.folderActionToast[folder.id];
                    }
                }, 2200);
            };
            SyncDSInsightsService.openLocalFolder(folder.id).then(function () {
                setToast($translate.instant('Folder opened'));
            }, function (err) {
                if (err && err.data && err.data.error === 'vault_pin_required') {
                    var pin = $window.prompt($translate.instant('Enter Admin PIN to unlock this sensitive vault folder:'));
                    if (!pin) {
                        setToast($translate.instant('Vault PIN required'));
                        return;
                    }
                    SyncDSInsightsService.verifyVaultPIN(folder.id, pin).then(function (vResp) {
                        if (vResp && vResp.vaultToken) {
                            return SyncDSInsightsService.openLocalFolder(folder.id, vResp.vaultToken).then(function () {
                                setToast($translate.instant('Folder opened'));
                            });
                        }
                    }, function () {
                        setToast($translate.instant('Incorrect Admin PIN'));
                    });
                    return;
                }
                if (folder.path) {
                    Promise.resolve(copyTextFallback(folder.path)).then(function () {
                        $scope.$applyAsync(function () {
                            setToast($translate.instant('Path copied'));
                        });
                    });
                }
            });
        };

        var savedDensity = 'standard';
        try {
            savedDensity = $window.localStorage.getItem('syncdsLayoutDensity') || 'standard';
        } catch (e) { /* ignore storage restrictions */ }
        if (['compact', 'standard', 'operations'].indexOf(savedDensity) === -1) {
            savedDensity = 'standard';
        }
        $scope.layoutDensity = savedDensity;

        function applyDensityBodyClass(mode) {
            if (!document || !document.body) { return; }
            document.body.classList.toggle('st-density-compact', mode === 'compact');
        }
        applyDensityBodyClass($scope.layoutDensity);

        $scope.refreshFleetSummary = function () {
            $scope.fleetSummaryState.loading = true;
            $scope.fleetSummaryState.error = '';
            return SyncDSInsightsService.getFleetSummary().then(function (data) {
                $scope.fleetSummaryState.data = data;
            }, function (err) {
                $scope.fleetSummaryState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.fleetSummaryState.loading = false;
            });
        };

        $scope.setLayoutDensity = function (mode) {
            if (['compact', 'standard', 'operations'].indexOf(mode) === -1) {
                mode = 'standard';
            }
            $scope.layoutDensity = mode;
            applyDensityBodyClass(mode);
            try {
                $window.localStorage.setItem('syncdsLayoutDensity', mode);
            } catch (e) { /* ignore */ }
            if (mode === 'operations') {
                $scope.refreshFleetSummary();
            }
        };

        if ($scope.layoutDensity === 'operations') {
            $timeout(function () {
                if ($scope.authenticated) {
                    $scope.refreshFleetSummary();
                }
            }, 600);
        }

        $scope.updateCommandPaletteResults = function () {
            $scope.commandPalette.filtered = SyncDSCommandPaletteService.filterItems(
                $scope.commandPalette.all || [],
                $scope.commandPalette.query,
                $scope.commandPalette.scopeFilter || 'all'
            );
            $scope.commandPalette.selectedIndex = 0;
        };

        $scope.setCommandPaletteScope = function (scopeKey) {
            $scope.commandPalette.scopeFilter = scopeKey || 'all';
            $scope.updateCommandPaletteResults();
        };

        $scope.selectedPaletteItem = function () {
            var list = ($scope.commandPalette && $scope.commandPalette.filtered) || [];
            return list[$scope.commandPalette.selectedIndex] || null;
        };

        $scope.openCommandPalette = function () {
            $scope.commandPalette.query = '';
            $scope.commandPalette.scopeFilter = 'all';
            $scope.commandPalette.all = SyncDSCommandPaletteService.buildItems($scope);
            $scope.updateCommandPaletteResults();
            syncdsHost.showModal('#commandPalette');
            $timeout(function () {
                var input = document.getElementById('commandPaletteInput');
                if (input && input.focus) { input.focus(); }
            }, 120);
        };

        $scope.runPaletteItem = function (item) {
            if (!item || typeof item.run !== 'function') { return; }
            syncdsHost.hideModal('#commandPalette');
            $timeout(function () {
                item.run();
            }, 90);
        };

        $scope.onCommandPaletteKeyDown = function ($event) {
            var list = $scope.commandPalette.filtered || [];
            if ($event.key === 'ArrowDown') {
                $event.preventDefault();
                if (list.length > 0) {
                    $scope.commandPalette.selectedIndex = ($scope.commandPalette.selectedIndex + 1) % list.length;
                }
            } else if ($event.key === 'ArrowUp') {
                $event.preventDefault();
                if (list.length > 0) {
                    $scope.commandPalette.selectedIndex = ($scope.commandPalette.selectedIndex - 1 + list.length) % list.length;
                }
            } else if ($event.key === 'Enter') {
                $event.preventDefault();
                var chosen = list[$scope.commandPalette.selectedIndex];
                if (chosen) {
                    $scope.runPaletteItem(chosen);
                }
            } else if ($event.key === 'Escape') {
                $event.preventDefault();
                syncdsHost.hideModal('#commandPalette');
            } else if ($event.altKey && ['1', '2', '3', '4', '5'].indexOf($event.key) !== -1) {
                $event.preventDefault();
                var map = { '1': 'all', '2': 'folders', '3': 'devices', '4': 'conflicts', '5': 'actions' };
                $scope.setCommandPaletteScope(map[$event.key]);
            }
        };

        var onGlobalKeyDown = function (ev) {
            if ((ev.ctrlKey || ev.metaKey) && !ev.altKey && (ev.key === 'k' || ev.key === 'K')) {
                if (!$scope.authenticated || ($scope.quickLock && $scope.quickLock.locked)) {
                    return;
                }
                ev.preventDefault();
                $scope.$applyAsync(function () {
                    $scope.openCommandPalette();
                });
            }
        };
        document.addEventListener('keydown', onGlobalKeyDown);
        $scope.$on('$destroy', function () {
            document.removeEventListener('keydown', onGlobalKeyDown);
        });

        $scope.initSettingsFleet = function () {
            $scope.rosterState = {
                busy: false,
                fileName: '',
                dataRaw: '',
                mode: 'merge',
                preview: null,
                message: '',
                error: ''
            };
        };

        $scope.downloadConnectionProfile = function () {
            SyncDSInviteService.downloadProfile($scope.myID).catch($scope.emitHTTPError);
        };

        $scope.downloadMultiPCDeployKit = function () {
            $scope.deployKitState.busy = true;
            $scope.deployKitState.message = '';
            $scope.deployKitState.error = '';
            var folderIds = [];
            if ($scope.inviteBundle && $scope.inviteBundle.selected) {
                Object.keys($scope.inviteBundle.selected).forEach(function (fid) {
                    if ($scope.inviteBundle.selected[fid]) {
                        folderIds.push(fid);
                    }
                });
            }
            SyncDSInviteService.downloadDeployKit(folderIds, $scope.deployKitState.serviceHomeMode).then(function () {
                $scope.deployKitState.message = $translate.instant('Downloaded SyncDS-Deploy.ps1. Run as Administrator on any new Windows PC.');
            }, function (err) {
                $scope.deployKitState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.deployKitState.busy = false;
            });
        };

        $scope.triggerProfileImport = function () {
            var input = document.getElementById('profileFileInput');
            if (input) { input.value = ''; input.click(); }
        };

        $scope.onProfileFileSelected = function (inputEl) {
            if (!inputEl || !inputEl.files || !inputEl.files.length) { return; }
            var reader = new FileReader();
            reader.onload = function (ev) {
                $scope.$apply(function () {
                    $scope.profileImportMessage = '';
                    $scope.profileImportError = '';
                    try {
                        var parsed = JSON.parse((ev && ev.target && ev.target.result) || '{}');
                        if (!parsed || !parsed.deviceID || typeof parsed.deviceID !== 'string') {
                            $scope.profileImportError = $translate.instant('Selected file is not a valid Sync DS connection profile.');
                            return;
                        }
                        $scope.currentDevice.deviceID = parsed.deviceID;
                        if (parsed.name) { $scope.currentDevice.name = parsed.name; }
                        if (Array.isArray(parsed.addresses) && parsed.addresses.length > 0) {
                            $scope.currentDevice._addressesStr = parsed.addresses.join(', ');
                        }
                        if ($scope.deviceEditor && $scope.deviceEditor.deviceID) {
                            $scope.deviceEditor.deviceID.$setViewValue(parsed.deviceID);
                            $scope.deviceEditor.deviceID.$render();
                            $scope.deviceEditor.deviceID.$setDirty();
                        }
                        $scope.profileImportMessage = $translate.instant('Connection profile loaded. Review settings and click Save.');
                    } catch (e) {
                        $scope.profileImportError = $translate.instant('Could not parse connection profile JSON.');
                    }
                });
            };
            reader.readAsText(inputEl.files[0], 'utf-8');
        };

        $scope.deviceLinkKind = function (deviceCfg) {
            return SyncDSInviteService.deviceLinkKind(deviceCfg, $scope.connections);
        };

        $scope.copyInviteToken = function (event) {
            if (!$scope.localInvite || !$scope.localInvite.inviteToken) { return; }
            $scope.copyToClipboard(event, $scope.localInvite.inviteToken);
            $scope.inviteCopied = true;
            $timeout(function () { $scope.inviteCopied = false; }, 2200);
        };

        $scope.quickShareInvite = function (event) {
            if (!$scope.localInvite || !$scope.localInvite.inviteToken) { return; }
            if (navigator.share) {
                navigator.share({
                    title: 'Sync DS - ' + ($scope.localInvite.name || $scope.thisDeviceName()),
                    text: $scope.localInvite.inviteToken
                }).catch(function () {
                    $scope.copyInviteToken(event);
                });
                return;
            }
            $scope.copyInviteToken(event);
        };

        $scope.onInviteTokenInputChange = function () {
            if ($scope.invitePaste && $scope.invitePaste.token && $scope.invitePaste.token.trim().indexOf('STINV1-') === 0) {
                $scope.applyInviteToken(false);
            }
        };

        $scope.applyInviteToken = function (autoSave) {
            var token = ($scope.invitePaste && $scope.invitePaste.token) || '';
            if (!token.trim()) { return; }
            $scope.profileImportMessage = '';
            $scope.profileImportError = '';
            SyncDSInviteService.parseInviteToken(token).then(function (parsed) {
                if (!parsed || !parsed.id) {
                    $scope.profileImportError = $translate.instant('Invalid invite token.');
                    return;
                }
                if (parsed.id === $scope.myID) {
                    $scope.profileImportError = $translate.instant('This invite token belongs to the current device.');
                    return;
                }
                $scope.currentDevice.deviceID = parsed.id;
                if (parsed.n && !$scope.currentDevice.name) { $scope.currentDevice.name = parsed.n; }
                if (Array.isArray(parsed.a) && parsed.a.length > 0) {
                    $scope.currentDevice._addressesStr = parsed.a.join(', ');
                }
                if ($scope.deviceEditor && $scope.deviceEditor.deviceID) {
                    $scope.deviceEditor.deviceID.$setViewValue(parsed.id);
                    $scope.deviceEditor.deviceID.$render();
                    $scope.deviceEditor.deviceID.$setDirty();
                }
                $scope.inviteBundle.incomingFolders = Array.isArray(parsed.f) ? parsed.f : [];
                $scope.inviteBundle.accepted = {};
                $scope.profileImportMessage = $translate.instant('Invite token applied. Device details are ready.');
                if (autoSave && $scope.inviteBundle.incomingFolders.length === 0) {
                    $timeout(function () { $scope.saveDevice(); }, 220);
                }
            }, function (err) {
                $scope.profileImportError = extractHttpErrorMessage(err);
            });
        };

        $scope.exportDeviceRoster = function () {
            $scope.rosterState.busy = true;
            $scope.rosterState.message = '';
            $scope.rosterState.error = '';
            SyncDSBackupService.exportDeviceRoster().then(function () {
                $scope.rosterState.message = $translate.instant('Paired devices roster exported successfully.');
            }, function (err) {
                $scope.rosterState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.rosterState.busy = false;
            });
        };

        $scope.triggerRosterFileSelect = function () {
            var input = document.getElementById('rosterImportFileInput');
            if (input) { input.value = ''; input.click(); }
        };

        $scope.onRosterFileSelected = function (inputEl) {
            if (!inputEl || !inputEl.files || !inputEl.files.length) { return; }
            var file = inputEl.files[0];
            var reader = new FileReader();
            reader.onload = function (ev) {
                $scope.$apply(function () {
                    $scope.rosterState.fileName = file.name;
                    $scope.rosterState.dataRaw = (ev && ev.target && ev.target.result) || '';
                    $scope.rosterState.preview = null;
                    $scope.rosterState.message = '';
                    $scope.rosterState.error = '';
                });
            };
            reader.readAsText(file, 'utf-8');
        };

        $scope.inspectDeviceRoster = function () {
            if (!$scope.rosterState.dataRaw) { return; }
            $scope.rosterState.busy = true;
            $scope.rosterState.message = '';
            $scope.rosterState.error = '';
            SyncDSBackupService.importDeviceRoster($scope.rosterState.dataRaw, $scope.rosterState.mode, true).then(function (data) {
                $scope.rosterState.preview = data;
            }, function (err) {
                $scope.rosterState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.rosterState.busy = false;
            });
        };

        $scope.importDeviceRoster = function () {
            if (!$scope.rosterState.dataRaw) { return; }
            $scope.rosterState.busy = true;
            $scope.rosterState.message = '';
            $scope.rosterState.error = '';
            SyncDSBackupService.importDeviceRoster($scope.rosterState.dataRaw, $scope.rosterState.mode, false).then(function (r) {
                $scope.rosterState.message = $translate.instant('Device roster imported: {%added%} added, {%updated%} updated.', {
                    added: r.added || 0,
                    updated: r.updated || 0
                });
                $scope.rosterState.preview = null;
                syncdsHost.refreshConfig();
                if ($scope.refreshBackupSnapshots) {
                    $scope.refreshBackupSnapshots();
                }
            }, function (err) {
                $scope.rosterState.error = extractHttpErrorMessage(err);
            }).finally(function () {
                $scope.rosterState.busy = false;
            });
        };
    });
