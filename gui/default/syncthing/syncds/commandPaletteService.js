angular.module('syncthing.syncds')
    .factory('SyncDSCommandPaletteService', function ($translate) {
        'use strict';

        return {
            buildItems: function (scope) {
                var items = [];

                var addAction = function (title, subtitle, icon, badge, keywords, fn) {
                    if (typeof fn !== 'function') { return; }
                    items.push({
                        kind: 'actions',
                        category: $translate.instant('Quick Actions'),
                        title: $translate.instant(title),
                        subtitle: subtitle ? $translate.instant(subtitle) : '',
                        icon: icon,
                        badge: badge || '',
                        keywords: (title + ' ' + (subtitle || '') + ' ' + (keywords || '')).toLowerCase(),
                        preview: { type: 'action', detail: subtitle ? $translate.instant(subtitle) : '' },
                        run: fn
                    });
                };

                addAction('Rescan All', 'Trigger an immediate scan across all folders', 'fas fa-sync-alt', 'Action', 'rescan scan refresh folders', function () {
                    scope.rescanAllFolders();
                });
                addAction('Add Folder', 'Share a new directory with devices', 'fas fa-folder-plus', 'Action', 'add folder new create', function () {
                    scope.addFolder();
                });
                addAction('Add Remote Device', 'Pair another computer or invite token', 'fas fa-laptop-medical', 'Action', 'add device pair invite', function () {
                    scope.addDevice();
                });
                addAction('Connection Health', 'Inspect LAN, WAN, Relay, and local ports', 'fas fa-stethoscope', 'Tool', 'diagnostics ports health lan wan relay', function () {
                    scope.openDeviceDiagnostics();
                });
                addAction('Conflict Manager', 'Review and resolve .sync-conflict files', 'fas fa-clone', 'Tool', 'conflicts merge duplicates', function () {
                    scope.openConflictManager();
                });
                addAction('Sync Analytics', 'View transfer charts and disk guard pruner', 'fas fa-chart-bar', 'Tool', 'analytics charts disk guard storage prune', function () {
                    scope.openAnalyticsModal();
                });
                addAction('Activity Feed', 'Browse recent file and cluster events', 'fas fa-stream', 'Tool', 'activity events history', function () {
                    scope.openActivityModal();
                });
                addAction('Security Audit Trail', 'Verify SHA-256 tamper-evident audit log', 'fas fa-shield-alt', 'Security', 'audit log security rbac export', function () {
                    if (typeof scope.openAuditTrail === 'function') {
                        scope.openAuditTrail();
                    }
                });
                addAction('Settings', 'Open Sync DS configuration & alerts', 'fas fa-cog', 'Settings', 'settings preferences alerts backup service', function () {
                    scope.showSettings();
                });
                addAction('Backup & Recovery', 'Export encrypted config or restore snapshots', 'fas fa-archive', 'Settings', 'backup snapshot restore export', function () {
                    scope.showSettings('#settings-backup');
                });
                if (scope.quickLock && scope.quickLock.pinConfigured) {
                    addAction('Lock Screen', 'Immediately lock the Web GUI with PIN', 'fas fa-lock', 'Security', 'lock pin privacy', function () {
                        scope.lockGUI();
                    });
                }

                var folders = (typeof scope.folderList === 'function' ? scope.folderList() : []) || [];
                folders.forEach(function (f) {
                    var label = f.label || f.id;
                    items.push({
                        kind: 'folders',
                        category: $translate.instant('Folders'),
                        title: label,
                        subtitle: (f.path || '') + (f.id !== label ? ' (' + f.id + ')' : ''),
                        icon: 'fas fa-folder',
                        badge: f.paused ? $translate.instant('Paused') : $translate.instant('Folder'),
                        keywords: ('folder ' + label + ' ' + f.id + ' ' + (f.path || '')).toLowerCase(),
                        preview: { type: 'folder', id: f.id, path: f.path || '', folderType: f.type || 'sendreceive', paused: !!f.paused, devicesCount: (f.devices && f.devices.length) || 0 },
                        run: function () {
                            scope.editFolderExisting(f);
                        }
                    });
                });

                var devices = (typeof scope.otherDevices === 'function' ? scope.otherDevices() : []) || [];
                devices.forEach(function (d) {
                    var name = d.name || d.deviceID;
                    items.push({
                        kind: 'devices',
                        category: $translate.instant('Remote Devices'),
                        title: name,
                        subtitle: d.deviceID,
                        icon: 'fas fa-laptop',
                        badge: scope.deviceLinkKind ? scope.deviceLinkKind(d) : '',
                        keywords: ('device ' + name + ' ' + d.deviceID).toLowerCase(),
                        preview: { type: 'device', id: d.deviceID, paused: !!d.paused, link: scope.deviceLinkKind ? scope.deviceLinkKind(d) : '' },
                        run: function () {
                            scope.openDeviceDiagnostics(d.deviceID);
                        }
                    });
                });

                var conflicts = (scope.conflictsState && scope.conflictsState.items) || [];
                conflicts.slice(0, 12).forEach(function (c) {
                    items.push({
                        kind: 'conflicts',
                        category: $translate.instant('Conflicts'),
                        title: c.conflictRelPath || c.originalRelPath || 'Conflict',
                        subtitle: c.folderLabel || c.folderID || '',
                        icon: 'fas fa-exclamation-triangle text-warning',
                        badge: $translate.instant('Conflict'),
                        keywords: ('conflict ' + (c.conflictRelPath || '') + ' ' + (c.folderLabel || '')).toLowerCase(),
                        preview: { type: 'conflict', detail: c.conflictRelPath || '', folder: c.folderLabel || c.folderID || '' },
                        run: function () {
                            scope.openConflictManager();
                        }
                    });
                });

                var acts = (scope.activityState && scope.activityState.items) || [];
                acts.slice(0, 10).forEach(function (a) {
                    items.push({
                        kind: 'activity',
                        category: $translate.instant('Recent Activity'),
                        title: a.summary || a.type || 'Event',
                        subtitle: a.detail || a.time || '',
                        icon: 'fas fa-history',
                        badge: a.category || '',
                        keywords: ('activity ' + (a.summary || '') + ' ' + (a.detail || '')).toLowerCase(),
                        preview: { type: 'activity', detail: a.detail || '' },
                        run: function () {
                            scope.openActivityModal();
                        }
                    });
                });

                return items;
            },

            filterItems: function (items, query, scopeFilter) {
                var raw = (query || '').trim().toLowerCase();
                var activeKind = (scopeFilter && scopeFilter !== 'all') ? scopeFilter : '';
                var prefixMap = {
                    'folders:': 'folders', 'folder:': 'folders',
                    'devices:': 'devices', 'device:': 'devices',
                    'conflicts:': 'conflicts', 'conflict:': 'conflicts',
                    'actions:': 'actions', 'action:': 'actions'
                };
                var tokens = [];
                raw.split(/\s+/).filter(Boolean).forEach(function (tok) {
                    var matchedPrefix = false;
                    for (var p in prefixMap) {
                        if (tok.indexOf(p) === 0) {
                            activeKind = prefixMap[p];
                            var rest = tok.slice(p.length);
                            if (rest) { tokens.push(rest); }
                            matchedPrefix = true;
                            break;
                        }
                    }
                    if (!matchedPrefix) {
                        tokens.push(tok);
                    }
                });

                var scoped = activeKind ? items.filter(function (it) { return it.kind === activeKind; }) : items;
                if (tokens.length === 0) {
                    return scoped.slice(0, 14);
                }
                return scoped.filter(function (it) {
                    var hay = (it.title + ' ' + it.subtitle + ' ' + it.category + ' ' + it.keywords).toLowerCase();
                    return tokens.every(function (tok) {
                        return hay.indexOf(tok) !== -1;
                    });
                }).slice(0, 18);
            }
        };
    });
