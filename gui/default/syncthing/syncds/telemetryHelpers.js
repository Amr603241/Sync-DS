angular.module('syncthing.syncds')
    .factory('SyncDSTelemetryService', function () {
        'use strict';

        var smoothedRates = { folderInBps: 0, devices: {} };

        var ignorePresets = [
            {
                id: 'os-junk',
                titleKey: 'OS System Junk',
                summary: 'Thumbs.db, .DS_Store, desktop.ini',
                patterns: [
                    '(?d)Thumbs.db',
                    '(?d)desktop.ini',
                    '(?d).DS_Store',
                    '(?d)._*',
                    '$RECYCLE.BIN',
                    'System Volume Information'
                ]
            },
            {
                id: 'dev-deps',
                titleKey: 'Developer Builds & Repos',
                summary: 'node_modules, .git, bin, obj, dist',
                patterns: [
                    '(?d)node_modules',
                    '.git',
                    'dist',
                    'build',
                    'target',
                    '(?d)__pycache__',
                    '*.pyc',
                    'bin',
                    'obj',
                    '.venv'
                ]
            },
            {
                id: 'office-db',
                titleKey: 'Office Locks & Temp DBs',
                summary: '~$*, *.tmp, *.lock, *.sqlite-wal',
                patterns: [
                    '~$*',
                    '*.tmp',
                    '*.lock',
                    '*.sqlite-wal',
                    '*.sqlite-shm',
                    '*.crdownload',
                    '*.part'
                ]
            },
            {
                id: 'cache-bak',
                titleKey: 'Cache & Backup Files',
                summary: '*.bak, *.swp, .cache',
                patterns: [
                    '*.bak',
                    '*.swp',
                    '.cache'
                ]
            }
        ];

        function formatETASeconds(seconds) {
            if (!isFinite(seconds) || seconds <= 0 || seconds > 86400 * 30) {
                return '';
            }
            var s = Math.round(seconds);
            if (s < 60) {
                return '< 1m';
            }
            var h = Math.floor(s / 3600);
            var m = Math.floor((s % 3600) / 60);
            if (h > 0) {
                return h + 'h ' + m + 'm';
            }
            var remS = s % 60;
            return m + 'm ' + remS + 's';
        }

        return {
            formatETASeconds: formatETASeconds,

            folderETA: function (folder, modelMap, connectionsTotal) {
                if (!folder || !modelMap || !modelMap[folder.id]) {
                    return '';
                }
                var needBytes = modelMap[folder.id].needBytes || 0;
                if (needBytes <= 0) {
                    return '';
                }
                var bps = (connectionsTotal && connectionsTotal.inbps) || 0;
                if (bps > 0) {
                    smoothedRates.folderInBps = smoothedRates.folderInBps > 0
                        ? (0.35 * bps + 0.65 * smoothedRates.folderInBps)
                        : bps;
                }
                if (smoothedRates.folderInBps < 1024) {
                    return '';
                }
                return formatETASeconds(needBytes / smoothedRates.folderInBps);
            },

            deviceETA: function (deviceCfg, completionMap, connectionsMap) {
                if (!deviceCfg || !completionMap || !completionMap[deviceCfg.deviceID]) {
                    return '';
                }
                var needBytes = completionMap[deviceCfg.deviceID]._needBytes || 0;
                if (needBytes <= 0) {
                    return '';
                }
                var conn = connectionsMap && connectionsMap[deviceCfg.deviceID];
                if (!conn || !conn.connected) {
                    return '';
                }
                var bps = (conn.inbps || 0) + (conn.outbps || 0);
                var prev = smoothedRates.devices[deviceCfg.deviceID] || 0;
                if (bps > 0) {
                    prev = prev > 0 ? (0.35 * bps + 0.65 * prev) : bps;
                    smoothedRates.devices[deviceCfg.deviceID] = prev;
                }
                if (prev < 1024) {
                    return '';
                }
                return formatETASeconds(needBytes / prev);
            },

            applyFolderTemplate: function (currentFolder, templateId, setDefaultsForFolderType) {
                if (!currentFolder) {
                    return;
                }
                currentFolder._e2eeRecommended = false;
                currentFolder.autoTunePuller = true;
                switch (templateId) {
                    case 'encrypted-vault':
                        currentFolder.type = 'sendreceive';
                        setDefaultsForFolderType();
                        currentFolder._e2eeRecommended = true;
                        if (currentFolder._guiVersioning) {
                            currentFolder._guiVersioning.selector = 'simple';
                            currentFolder._guiVersioning.simpleKeep = currentFolder._guiVersioning.simpleKeep || 5;
                        }
                        break;
                    case 'backup-send':
                        currentFolder.type = 'sendonly';
                        setDefaultsForFolderType();
                        if (currentFolder._guiVersioning) {
                            currentFolder._guiVersioning.selector = 'simple';
                            currentFolder._guiVersioning.simpleKeep = currentFolder._guiVersioning.simpleKeep || 5;
                        }
                        break;
                    case 'media-photos':
                        currentFolder.type = 'sendreceive';
                        setDefaultsForFolderType();
                        currentFolder.fsWatcherDelayS = 10;
                        if (currentFolder._guiVersioning) {
                            currentFolder._guiVersioning.selector = 'trashcan';
                            currentFolder._guiVersioning.trashcanClean = currentFolder._guiVersioning.trashcanClean || 30;
                        }
                        break;
                    case 'mirror-receive':
                        currentFolder.type = 'receiveonly';
                        setDefaultsForFolderType();
                        if (currentFolder._guiVersioning) {
                            currentFolder._guiVersioning.selector = 'none';
                        }
                        break;
                    case 'sync-both':
                    default:
                        currentFolder.type = 'sendreceive';
                        setDefaultsForFolderType();
                        if (currentFolder._guiVersioning) {
                            currentFolder._guiVersioning.selector = 'simple';
                            currentFolder._guiVersioning.simpleKeep = currentFolder._guiVersioning.simpleKeep || 5;
                        }
                        break;
                }
            },

            getIgnorePresets: function () {
                return ignorePresets;
            },

            mergeIgnorePresets: function (existingText, presetIds) {
                var ids = Array.isArray(presetIds) ? presetIds : [presetIds];
                var current = (existingText || '').replace(/\r\n/g, '\n');
                var lines = current ? current.split('\n') : [];
                var existingSet = {};
                var i;
                for (i = 0; i < lines.length; i++) {
                    var trimmed = lines[i].trim();
                    if (trimmed) {
                        existingSet[trimmed] = true;
                    }
                }

                var appended = [];
                var addedCount = 0;
                for (i = 0; i < ignorePresets.length; i++) {
                    var preset = ignorePresets[i];
                    if (ids.indexOf(preset.id) === -1) {
                        continue;
                    }
                    var missing = [];
                    for (var j = 0; j < preset.patterns.length; j++) {
                        var pat = preset.patterns[j];
                        if (!existingSet[pat]) {
                            existingSet[pat] = true;
                            missing.push(pat);
                            addedCount++;
                        }
                    }
                    if (missing.length > 0) {
                        appended.push('// Preset: ' + preset.titleKey);
                        for (var k = 0; k < missing.length; k++) {
                            appended.push(missing[k]);
                        }
                    }
                }

                if (addedCount === 0) {
                    return { text: existingText || '', addedCount: 0 };
                }

                while (lines.length > 0 && lines[lines.length - 1].trim() === '') {
                    lines.pop();
                }
                var merged = lines.concat(appended).join('\n');
                return { text: merged, addedCount: addedCount };
            }
        };
    });
