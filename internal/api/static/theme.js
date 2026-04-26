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

function updatePaletteLabel(t) {
    var c = document.getElementById('palette-current');
    if (c) c.textContent = t;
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
