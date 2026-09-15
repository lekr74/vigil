// Dashboard activity. Poll only while visible, with one bounded request at a time.
(function () {
    const counter = document.getElementById('live-checks-per-min');
    const counterMeta = document.getElementById('live-checks-meta');
    const logs = document.getElementById('live-logs');
    const logsMeta = document.getElementById('live-logs-meta');
    const state = document.getElementById('dashboard-live-state');
    if (!counter && !logs) return;

    let active = null;
    let timer = null;
    let lastValue = null;
    let initialized = false;
    let seen = new Set();

    function setState(label, live) {
        if (!state) return;
        state.textContent = label;
        state.className = live ? 'live-badge' : 'pill pill-neutral';
    }

    function unavailable() {
        if (counter) counter.textContent = '—';
        if (counterMeta) counterMeta.textContent = 'Current activity unavailable';
        if (logsMeta) logsMeta.textContent = 'Feed unavailable · retrying';
        setState('Unavailable', false);
    }

    function renderLog(entry) {
        const row = document.createElement('div');
        const action = (entry.action || '').toLowerCase();
        const level = /fail|error/.test(action) ? 'error' : /delete|remove|dismiss/.test(action) ? 'warn' : 'info';
        row.className = 'log log-' + level;
        const time = document.createElement('span');
        time.className = 'log-time';
        const date = new Date(entry.created_at);
        time.textContent = Number.isNaN(date.getTime()) ? '--:--:--' : date.toLocaleTimeString([], {hour12: false});
        const severity = document.createElement('span');
        severity.className = 'log-lvl log-lvl-' + level;
        severity.textContent = level.toUpperCase();
        const text = document.createElement('span');
        text.className = 'log-txt';
        text.textContent = (entry.username || 'system') + ' · ' + (entry.action || '?') + (entry.target ? ' · ' + entry.target : '');
        row.appendChild(time); row.appendChild(severity); row.appendChild(text);
        return row;
    }

    async function poll() {
        if (document.hidden || active) return;
        clearTimeout(timer);
        const controller = new AbortController();
        active = controller;
        const timeout = setTimeout(() => controller.abort(), 15000);
        try {
            const response = await fetch('/api/v1/dashboard/live', {
                credentials: 'same-origin', cache: 'no-store', signal: controller.signal
            });
            if (!response.ok || response.redirected) throw new Error('Activity unavailable');
            const data = await response.json();
            if (controller.signal.aborted || document.hidden) return;
            const countOK = data.checks_available === true && Number.isFinite(data.checks_per_min) && data.checks_per_min >= 0;
            const logsOK = data.logs_available === true && Array.isArray(data.logs);
            const value = data.checks_per_min;
            if (counter) {
                counter.textContent = countOK ? value : '—';
                if (countOK && lastValue !== null && value !== lastValue) {
                    counter.classList.remove('bumped');
                    void counter.offsetWidth;
                    counter.classList.add('bumped');
                }
            }
            lastValue = countOK ? value : null;
            if (counterMeta) counterMeta.textContent = countOK ? value + ' with results in the last 60 s' : 'Current activity unavailable';
            if (logsOK && logs) {
                const entries = data.logs.slice(0, 100);
                if (!initialized) {
                    logs.textContent = '';
                    entries.slice(0, 12).reverse().forEach(entry => logs.appendChild(renderLog(entry)));
                    initialized = true;
                } else {
                    entries.filter(entry => !seen.has(entry.id)).reverse().forEach(entry => logs.appendChild(renderLog(entry)));
                }
                seen = new Set(entries.map(entry => entry.id));
                while (logs.children.length > 60) logs.removeChild(logs.firstChild);
                logs.scrollTop = logs.scrollHeight;
            }
            if (logsMeta) logsMeta.textContent = logsOK ? (data.logs.length ? 'Updated ' + new Date().toLocaleTimeString() : 'No recent activity') : 'Feed unavailable · retrying';
            setState(countOK && logsOK ? 'LIVE' : 'Partially unavailable', countOK && logsOK);
        } catch (_) {
            if (!document.hidden) unavailable();
        } finally {
            clearTimeout(timeout);
            active = null;
            if (!document.hidden) timer = setTimeout(poll, 5000);
        }
    }

    document.addEventListener('visibilitychange', () => {
        clearTimeout(timer);
        if (document.hidden) {
            if (active) active.abort();
            setState('Paused', false);
        } else {
            poll();
        }
    });
    poll();
})();
