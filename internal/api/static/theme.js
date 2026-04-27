// Vigil palette/theme bootstrap.
// 4 themes: cobalt (default), console, halogene, vellum.
// Loaded in <head> with the data-theme already set inline to avoid FOUC.
(function () {
    var VALID = ['cobalt', 'console', 'halogene', 'vellum'];
    // Migrate legacy values: dark -> cobalt, light -> vellum.
    var stored = localStorage.getItem('vigil-theme');
    if (stored === 'dark') stored = 'cobalt';
    else if (stored === 'light') stored = 'vellum';
    if (VALID.indexOf(stored) === -1) {
        stored = matchMedia('(prefers-color-scheme:light)').matches ? 'vellum' : 'cobalt';
    }
    document.documentElement.setAttribute('data-theme', stored);
    if (stored !== localStorage.getItem('vigil-theme')) {
        localStorage.setItem('vigil-theme', stored);
    }
})();

function toggleNav() {
    var l = document.getElementById('nav-links');
    if (l) l.classList.toggle('open');
}

function toggleSidebar() {
    var s = document.getElementById('sidebar');
    if (s) s.classList.toggle('open');
}

// Topbar clock — ticks once per second. Defaults to local time;
// click toggles between local and UTC; choice persisted in localStorage.
function pad2(n) { return n < 10 ? '0' + n : '' + n; }

function getClockMode() {
    return localStorage.getItem('vigil-clock-tz') === 'utc' ? 'utc' : 'local';
}

function localTzShort() {
    try {
        var parts = new Intl.DateTimeFormat('en-US', { timeZoneName: 'short' }).formatToParts(new Date());
        for (var i = 0; i < parts.length; i++) {
            if (parts[i].type === 'timeZoneName') return parts[i].value;
        }
    } catch (e) {}
    return 'LOC';
}

function tickClock() {
    var el = document.getElementById('clock-val');
    var lbl = document.getElementById('clock-label');
    if (!el) return;
    var d = new Date();
    var mode = getClockMode();
    var h, m, s, label;
    if (mode === 'utc') {
        h = d.getUTCHours(); m = d.getUTCMinutes(); s = d.getUTCSeconds();
        label = 'UTC';
    } else {
        h = d.getHours(); m = d.getMinutes(); s = d.getSeconds();
        label = localTzShort();
    }
    el.textContent = pad2(h) + ':' + pad2(m) + ':' + pad2(s);
    if (lbl) lbl.textContent = label;
}

function toggleClockMode() {
    var cur = getClockMode();
    localStorage.setItem('vigil-clock-tz', cur === 'utc' ? 'local' : 'utc');
    tickClock();
}

document.addEventListener('DOMContentLoaded', function () {
    tickClock();
    setInterval(tickClock, 1000);
});

function updatePaletteLabel(t) {
    document.querySelectorAll('.palette-option').forEach(function (b) {
        b.classList.toggle('active', b.getAttribute('data-palette') === t);
    });
}

function setPalette(t) {
    var VALID = ['cobalt', 'console', 'halogene', 'vellum'];
    if (VALID.indexOf(t) === -1) return;
    document.documentElement.setAttribute('data-theme', t);
    localStorage.setItem('vigil-theme', t);
    updatePaletteLabel(t);
    closePaletteMenu();
    // Grafana iframes only support dark/light — vellum maps to light, others to dark.
    var grafanaTheme = (t === 'vellum') ? 'light' : 'dark';
    document.querySelectorAll('iframe[data-grafana-src]').forEach(function (f) {
        if (f.src) f.src = f.src.replace(/&theme=(dark|light)/, '&theme=' + grafanaTheme);
    });
}

function togglePaletteMenu() {
    var p = document.getElementById('palette-picker');
    if (!p) return;
    var open = p.classList.toggle('open');
    var btn = p.querySelector('.palette-toggle');
    if (btn) btn.setAttribute('aria-expanded', open ? 'true' : 'false');
}

function closePaletteMenu() {
    var p = document.getElementById('palette-picker');
    if (!p) return;
    p.classList.remove('open');
    var btn = p.querySelector('.palette-toggle');
    if (btn) btn.setAttribute('aria-expanded', 'false');
}

document.addEventListener('click', function (e) {
    var picker = document.getElementById('palette-picker');
    if (!picker) return;
    var opt = e.target.closest && e.target.closest('.palette-option');
    if (opt && picker.contains(opt)) {
        setPalette(opt.getAttribute('data-palette'));
        return;
    }
    if (!picker.contains(e.target)) closePaletteMenu();
});

document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape') closePaletteMenu();
});

// Initial label sync once DOM is parsed.
document.addEventListener('DOMContentLoaded', function () {
    updatePaletteLabel(document.documentElement.getAttribute('data-theme') || 'cobalt');
});
