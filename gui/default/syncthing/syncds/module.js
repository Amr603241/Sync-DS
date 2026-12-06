angular.module('syncthing.syncds', [])
    .factory('SyncDSUtils', function ($translate) {
        'use strict';

        return {
            extractHttpErrorMessage: function (err) {
                if (!err) {
                    return $translate.instant('Unknown error');
                }
                if (err.data && err.data.error) {
                    return err.data.error;
                }
                if (typeof err.data === 'string' && err.data.trim()) {
                    return err.data.trim();
                }
                return err.statusText || $translate.instant('Request failed');
            },

            triggerBlobDownload: function (blob, filename) {
                var url = (window.URL || window.webkitURL).createObjectURL(blob);
                var a = document.createElement('a');
                a.style.display = 'none';
                a.href = url;
                a.download = filename;
                document.body.appendChild(a);
                a.click();
                setTimeout(function () {
                    document.body.removeChild(a);
                    (window.URL || window.webkitURL).revokeObjectURL(url);
                }, 1000);
            },

            parseArrayBufferError: function (err, fallback) {
                if (err && err.data instanceof ArrayBuffer) {
                    try {
                        var text = new TextDecoder('utf-8').decode(new Uint8Array(err.data));
                        var parsed = JSON.parse(text);
                        if (parsed && parsed.error) {
                            return parsed.error;
                        }
                    } catch (e) { /* fall through */ }
                }
                return fallback;
            }
        };
    });
