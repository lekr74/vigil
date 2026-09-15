// Group monitoring refreshes independently of open edit dialogs.
// A failed refresh must not leave a previous successful probe looking current.
// ============================================================
(function () {
    if (!document.querySelector('[data-group-monitoring]')) return;
    let refreshing = false;
    async function refreshGroupMonitoring() {
        if (document.hidden || refreshing) return;
        const current = document.querySelector('[data-group-monitoring]');
        if (!current) return;
        refreshing = true;
        const controller = new AbortController();
        const timeout = setTimeout(() => controller.abort(), 10000);
        try {
            const response = await fetch(window.location.pathname, {
                credentials: 'same-origin', cache: 'no-store', signal: controller.signal
            });
            if (!response.ok || response.redirected) throw new Error('Refresh unavailable');
            const page = new DOMParser().parseFromString(await response.text(), 'text/html');
            const updated = page.querySelector('[data-group-monitoring]');
            if (!updated) throw new Error('Monitoring data unavailable');
            current.replaceWith(updated);
            const status = updated.querySelector('[data-group-refresh-status]');
            if (status) status.textContent = 'View refreshed ' + new Date().toISOString().slice(11, 19) + ' UTC · every 30 seconds';
        } catch (_) {
            const status = current.querySelector('[data-group-refresh-status]');
            if (status) status.textContent = 'Refresh failed — current state unavailable. Retrying…';
            current.querySelectorAll('[data-live-peer-summary], [data-live-monitoring-summary]').forEach((summary) => {
                summary.textContent = 'Current state unavailable';
            });
            current.querySelectorAll('[data-live-peer-status], [data-live-monitoring-status]').forEach((badge) => {
                badge.className = 'pill pill-neutral';
                badge.textContent = 'Unavailable';
                badge.title = 'The page could not refresh. The current state cannot be confirmed.';
            });
            current.querySelectorAll('[data-live-monitoring-detail]').forEach((detail) => {
                detail.textContent = 'Current state unavailable';
            });
        } finally {
            clearTimeout(timeout);
            refreshing = false;
        }
    }
    setInterval(refreshGroupMonitoring, 30000);
    document.addEventListener('visibilitychange', () => {
        if (!document.hidden) refreshGroupMonitoring();
    });
})();

