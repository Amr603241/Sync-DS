angular.module('syncthing.syncds')
    .factory('SyncDSTabProgressService', function ($window) {
        'use strict';

        var lastDrawAt = 0;
        var lastPct = -1;
        var lastActive = false;
        var originalIconHref = null;
        var baseTitle = 'Sync DS';

        function ensureOriginalIcon() {
            if (originalIconHref !== null || typeof document === 'undefined') {
                return;
            }
            var link = document.querySelector('link[rel*="icon"]');
            originalIconHref = link ? link.getAttribute('href') : 'assets/img/sync-ds-logo-mark.svg';
        }

        function setFaviconDataURL(dataUrl) {
            if (typeof document === 'undefined') {
                return;
            }
            var link = document.querySelector('link[rel*="icon"]');
            if (!link) {
                link = document.createElement('link');
                link.rel = 'icon';
                document.head.appendChild(link);
            }
            link.setAttribute('href', dataUrl);
        }

        function renderRingDataURL(pct) {
            if (typeof document === 'undefined') {
                return null;
            }
            var canvas = document.createElement('canvas');
            canvas.width = 32;
            canvas.height = 32;
            var ctx = canvas.getContext && canvas.getContext('2d');
            if (!ctx) {
                return null;
            }

            // Clean rounded surface badge
            ctx.clearRect(0, 0, 32, 32);
            ctx.beginPath();
            ctx.arc(16, 16, 14.5, 0, Math.PI * 2);
            ctx.fillStyle = '#0f172a';
            ctx.fill();

            // Track ring
            ctx.beginPath();
            ctx.arc(16, 16, 11, 0, Math.PI * 2);
            ctx.strokeStyle = 'rgba(148, 163, 184, 0.35)';
            ctx.lineWidth = 4;
            ctx.stroke();

            // Progress arc
            var clamped = Math.max(4, Math.min(99, pct));
            var start = -Math.PI / 2;
            var end = start + (Math.PI * 2 * clamped) / 100;
            ctx.beginPath();
            ctx.arc(16, 16, 11, start, end);
            ctx.strokeStyle = '#06b6d4';
            ctx.lineWidth = 4;
            ctx.lineCap = 'round';
            ctx.stroke();

            // Center label
            ctx.fillStyle = '#f8fafc';
            ctx.font = 'bold 10px sans-serif';
            ctx.textAlign = 'center';
            ctx.textBaseline = 'middle';
            ctx.fillText(String(Math.round(clamped)), 16, 16.5);

            return canvas.toDataURL('image/png');
        }

        return {
            update: function (percent, isSyncing, deviceTitleSuffix) {
                if (typeof document === 'undefined') {
                    return;
                }
                ensureOriginalIcon();

                var active = !!isSyncing && percent < 100;
                var rounded = Math.max(0, Math.min(100, Math.round(percent || 0)));
                var now = Date.now();

                // Throttle canvas redraws to >= 1000ms while preserving instant idle transitions
                if (active === lastActive && active && (now - lastDrawAt < 1000 || rounded === lastPct)) {
                    return;
                }
                if (!active && !lastActive) {
                    return;
                }

                lastDrawAt = now;
                lastPct = rounded;
                lastActive = active;

                var suffix = deviceTitleSuffix ? (' — ' + deviceTitleSuffix) : '';
                if (!active) {
                    document.title = baseTitle + suffix;
                    if (originalIconHref) {
                        setFaviconDataURL(originalIconHref);
                    }
                    return;
                }

                document.title = '[' + rounded + '%] ' + baseTitle + suffix;
                var url = renderRingDataURL(rounded);
                if (url) {
                    setFaviconDataURL(url);
                }
            }
        };
    });
