// Theme initialization — loaded in <head> to prevent flash of wrong theme
(function() {
    document.documentElement.setAttribute('data-theme',
        localStorage.getItem('vigil-theme') ||
        (matchMedia('(prefers-color-scheme:light)').matches ? 'light' : 'dark')
    );
})();

function toggleNav() {
    var l = document.getElementById('nav-links');
    if (l) l.classList.toggle('open');
}

function updateThemeIcons(t) {
    var s = document.getElementById('theme-icon-light');
    var m = document.getElementById('theme-icon-dark');
    if (s && m) {
        s.style.display = t === 'dark' ? '' : 'none';
        m.style.display = t === 'light' ? '' : 'none';
    }
}

function toggleTheme() {
    var h = document.documentElement;
    var c = h.getAttribute('data-theme') || 'dark';
    var n = c === 'dark' ? 'light' : 'dark';
    h.setAttribute('data-theme', n);
    localStorage.setItem('vigil-theme', n);
    updateThemeIcons(n);
    document.querySelectorAll('iframe[data-grafana-src]').forEach(function(f) {
        if (f.src) f.src = f.src.replace(/&theme=(dark|light)/, '&theme=' + n);
    });
}

updateThemeIcons(document.documentElement.getAttribute('data-theme') || 'dark');
