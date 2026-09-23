// ============================================================
// Toast notifications
// ============================================================

function ensureToastContainer() {
    let c = document.getElementById('toast-container');
    if (!c) {
        c = document.createElement('div');
        c.id = 'toast-container';
        document.body.appendChild(c);
    }
    return c;
}

function showToast(message, type = 'success') {
    const container = ensureToastContainer();
    const toast = document.createElement('div');
    toast.className = `toast ${type}`;
    toast.textContent = message;
    container.appendChild(toast);
    setTimeout(() => {
        toast.style.opacity = '0';
        toast.style.transform = 'translateY(-0.5rem)';
        toast.style.transition = 'all 0.3s ease';
        setTimeout(() => toast.remove(), 300);
    }, 3500);
}

// ============================================================
// API helpers
// ============================================================

const _csrfToken = document.querySelector('meta[name="csrf-token"]')?.content || '';

async function apiCall(method, url, body = null) {
    const opts = {
        method,
        headers: {
            'Content-Type': 'application/json',
            'X-CSRF-Token': _csrfToken,
        },
    };
    if (body) opts.body = JSON.stringify(body);
    const resp = await fetch(url, opts);
    const text = await resp.text();
    const data = text ? JSON.parse(text) : null;
    if (!resp.ok) {
        const msg = data?.error || `Request failed (${resp.status})`;
        throw new Error(msg);
    }
    return data;
}

// ============================================================
// Confirm dialog (replaces browser confirm())
// ============================================================

function confirmAction(message, callback) {
    const dlg = document.getElementById('confirm-dialog');
    if (!dlg) {
        if (confirm(message)) callback();
        return;
    }
    document.getElementById('confirm-message').textContent = message;
    const okBtn = document.getElementById('confirm-ok');
    const newBtn = okBtn.cloneNode(true);
    okBtn.parentNode.replaceChild(newBtn, okBtn);
    newBtn.id = 'confirm-ok';
    newBtn.addEventListener('click', () => {
        dlg.close();
        callback();
    });
    dlg.showModal();
}

// ============================================================
// Dialog helpers
// ============================================================

function openDialog(id) {
    document.getElementById(id).showModal();
}

function closeDialog(id) {
    document.getElementById(id).close();
}

function openEditDialog(dialogId, data) {
    const dlg = document.getElementById(dialogId);
    const form = dlg.querySelector('form');
    for (const [key, value] of Object.entries(data)) {
        const input = form.elements[key];
        if (!input) continue;
        if (input.type === 'checkbox') {
            input.checked = !!value;
        } else if (input.tagName === 'SELECT') {
            input.value = value ?? '';
        } else {
            input.value = value ?? '';
        }
    }
    dlg.showModal();
}

function handleEdit(btn, dialogId) {
    const data = JSON.parse(btn.dataset.edit);
    openEditDialog(dialogId, data);
}

// Close dialog on backdrop click
document.addEventListener('click', (e) => {
    if (e.target.tagName === 'DIALOG') {
        e.target.close();
    }
});

// ============================================================
// Tabs
// ============================================================

document.addEventListener('click', (e) => {
    const btn = e.target.closest('.tab-btn');
    if (!btn) return;
    const tabId = btn.dataset.tab;
    btn.closest('.tabs').querySelectorAll('.tab-btn').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    const panels = btn.closest('.tabs').parentElement.querySelectorAll('.tab-panel');
    panels.forEach(p => p.classList.remove('active'));
    const target = document.getElementById('tab-' + tabId);
    if (target) target.classList.add('active');
    history.replaceState(null, '', '#' + tabId);
});

// Restore active tab from URL hash on page load
(function restoreTab() {
    const hash = location.hash.replace('#', '');
    if (!hash) return;
    const btn = document.querySelector(`.tab-btn[data-tab="${hash}"]`);
    if (btn) btn.click();
})();

// ============================================================
// Filter toggle
// ============================================================

function toggleFilter() {
    const panel = document.getElementById('filter-panel');
    if (!panel) return;
    if (panel.hidden) {
        panel.hidden = false;
        panel.querySelector('input, select')?.focus();
    } else {
        panel.hidden = true;
    }
}

// ============================================================
// Sortable table columns
// ============================================================

document.addEventListener('click', (e) => {
    const th = e.target.closest('.sortable');
    if (!th) return;
    const table = th.closest('table');
    const tbody = table.querySelector('tbody');
    const idx = Array.from(th.parentNode.children).indexOf(th);
    const isAsc = th.classList.contains('asc');
    th.parentNode.querySelectorAll('.sortable').forEach(s => s.classList.remove('asc', 'desc'));
    th.classList.add(isAsc ? 'desc' : 'asc');
    const rows = Array.from(tbody.querySelectorAll('tr'));
    const dir = isAsc ? -1 : 1;
    rows.sort((a, b) => {
        const aText = (a.children[idx]?.textContent || '').trim().toLowerCase();
        const bText = (b.children[idx]?.textContent || '').trim().toLowerCase();
        return aText.localeCompare(bText, undefined, { numeric: true }) * dir;
    });
    rows.forEach(r => tbody.appendChild(r));
});

// ============================================================
// Loading state for buttons
// ============================================================

function setLoading(btn, loading) {
    if (loading) {
        btn.classList.add('loading');
        btn.dataset.originalText = btn.textContent;
        btn.disabled = true;
    } else {
        btn.classList.remove('loading');
        if (btn.dataset.originalText) btn.textContent = btn.dataset.originalText;
        btn.disabled = false;
    }
}

// ============================================================
// Hosts
// ============================================================

async function createHost(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        hostname: form.hostname.value.trim(),
        display_name: form.display_name.value.trim(),
        description: form.description.value.trim(),
        tags: form.tags.value.trim() || '',
    };
    const gid = form.group_id.value;
    if (gid) body.group_id = parseInt(gid);
    if (body.tags && !body.tags.startsWith('[')) {
        const arr = body.tags.split(',').map(t => t.trim()).filter(Boolean);
        body.tags = JSON.stringify(arr);
    }
    try {
        await apiCall('POST', '/api/v1/hosts', body);
        showToast('Host created');
        setTimeout(() => location.href = '/hosts', 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function updateHost(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        hostname: form.hostname.value.trim(),
        display_name: form.display_name.value.trim(),
        description: form.description.value.trim(),
        tags: form.tags.value.trim() || '',
    };
    const gid = form.group_id.value;
    if (gid) body.group_id = parseInt(gid);
    if (body.tags && !body.tags.startsWith('[')) {
        const arr = body.tags.split(',').map(t => t.trim()).filter(Boolean);
        body.tags = JSON.stringify(arr);
    }
    try {
        await apiCall('PUT', `/api/v1/hosts/${id}`, body);
        showToast('Host updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteHost(id) {
    try {
        await apiCall('DELETE', `/api/v1/hosts/${id}`);
        showToast('Host deleted');
        setTimeout(() => location.href = '/hosts', 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Aliases
// ============================================================

async function addAlias(hostId, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        alias: form.alias.value.trim(),
        source: form.source.value.trim(),
    };
    try {
        await apiCall('POST', `/api/v1/hosts/${hostId}/aliases`, body);
        showToast('Alias added');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteAlias(hostId, aliasId) {
    try {
        await apiCall('DELETE', `/api/v1/hosts/${hostId}/aliases/${aliasId}`);
        showToast('Alias deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Expectations
// ============================================================

async function saveExpectations(hostId) {
    const checkboxes = document.querySelectorAll('.exp-checkbox');
    const expectations = [];
    checkboxes.forEach(cb => {
        expectations.push({ service_id: parseInt(cb.dataset.serviceId), expected: cb.checked });
    });
    try {
        await apiCall('PUT', `/api/v1/hosts/${hostId}/expectations`, expectations);
        showToast('Expectations saved');
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Groups
// ============================================================

async function createGroup(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        display_name: form.display_name.value.trim(),
        description: form.description.value.trim(),
        icon: form.icon.value.trim(),
        sort_order: parseInt(form.sort_order.value) || 0,
    };
    try {
        await apiCall('POST', '/api/v1/groups', body);
        showToast('Group created');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function updateGroup(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        display_name: form.display_name.value.trim(),
        description: form.description.value.trim(),
        icon: form.icon.value.trim(),
        sort_order: parseInt(form.sort_order.value) || 0,
    };
    try {
        await apiCall('PUT', `/api/v1/groups/${id}`, body);
        showToast('Group updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteGroup(id) {
    try {
        await apiCall('DELETE', `/api/v1/groups/${id}`);
        showToast('Group deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Services
// ============================================================

async function createService(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        type: form.type.value.trim(),
        category: form.category.value,
        display_name: form.display_name.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        config: form.config.value.trim() || '',
        enabled: true,
        mandatory: form.mandatory.checked,
    };
    const gid = form.group_id.value;
    if (gid) body.group_id = parseInt(gid);
    try {
        await apiCall('POST', '/api/v1/services', body);
        showToast('Service created');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function updateService(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        type: form.type.value.trim(),
        category: form.category.value,
        display_name: form.display_name.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        config: form.config.value.trim() || '',
        enabled: form.enabled.checked,
        mandatory: form.mandatory.checked,
    };
    const gid = form.group_id.value;
    if (gid) body.group_id = parseInt(gid);
    try {
        await apiCall('PUT', `/api/v1/services/${id}`, body);
        showToast('Service updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteService(id) {
    try {
        await apiCall('DELETE', `/api/v1/services/${id}`);
        showToast('Service deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function triggerCheck(serviceId, btn) {
    btn.classList.add('spin');
    btn.disabled = true;
    try {
        await apiCall('POST', `/api/v1/checks/trigger?service_id=${serviceId}`);
        showToast('Scan triggered');
    } catch (e) {
        showToast(e.message, 'error');
    } finally {
        btn.classList.remove('spin');
        btn.disabled = false;
    }
}

// ============================================================
// Sentinels
// ============================================================

async function createSentinel(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        display_name: form.display_name.value.trim(),
        location: form.location.value.trim(),
        ip: form.ip.value.trim(),
        ssh_user: form.ssh_user.value.trim() || 'root',
        arch: form.arch.value || 'amd64',
    };
    try {
        const data = await apiCall('POST', '/api/v1/sentinels', body);
        closeDialog('add-sentinel-dialog');
        if (data.token) {
            const pushOk = data.ip && !data.push_result;
            document.getElementById('sentinel-push-ok').style.display = pushOk ? 'block' : 'none';
            document.getElementById('sentinel-push-fail').style.display = pushOk ? 'none' : 'block';
            document.getElementById('sentinel-token-value').textContent = data.token;
            document.getElementById('sentinel-token-dialog').showModal();
        } else {
            showToast('Sentinel created');
            setTimeout(() => location.reload(), 500);
        }
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function updateSentinel(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        display_name: form.display_name.value.trim(),
        location: form.location.value.trim(),
        ip: form.ip.value.trim(),
        ssh_user: form.ssh_user.value.trim(),
        arch: form.arch.value,
        enabled: form.enabled.checked,
    };
    try {
        await apiCall('PUT', `/api/v1/sentinels/${id}`, body);
        showToast('Sentinel updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteSentinel(id) {
    try {
        await apiCall('DELETE', `/api/v1/sentinels/${id}`);
        showToast('Sentinel deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// Sentinel Exclusions
let _currentExclSentinelId = null;

async function openExclusionsDialog(sentinelId, sentinelName) {
    _currentExclSentinelId = sentinelId;
    document.getElementById('excl-sentinel-name').textContent = sentinelName;

    const exclusions = await apiCall('GET', `/api/v1/sentinels/${sentinelId}/exclusions`);
    const excludedSet = new Set(exclusions);

    const container = document.getElementById('excl-checks-list');
    const dataEl = document.getElementById('sentinel-checks-data');
    const allChecks = dataEl ? JSON.parse(dataEl.textContent) : [];
    if (allChecks.length === 0) {
        container.innerHTML = '<p class="text-muted">No active checks configured</p>';
    } else {
        container.innerHTML = allChecks.map(c =>
            `<label style="display:flex;align-items:center;gap:var(--sp-sm);padding:var(--sp-xs) 0">
                <input type="checkbox" class="excl-cb" data-check-id="${c.id}" ${excludedSet.has(c.id) ? 'checked' : ''}>
                <strong>${c.host}</strong> &mdash; <span class="badge badge-neutral">${c.type}</span> <code>${c.target}</code>
            </label>`
        ).join('');
    }

    document.getElementById('exclusions-dialog').showModal();
}

async function saveExclusions() {
    const btn = document.getElementById('excl-save-btn');
    setLoading(btn, true);
    try {
        const current = await apiCall('GET', `/api/v1/sentinels/${_currentExclSentinelId}/exclusions`);
        const currentSet = new Set(current);

        const desired = new Set();
        document.querySelectorAll('.excl-cb:checked').forEach(cb => {
            desired.add(parseInt(cb.dataset.checkId));
        });

        const toAdd = [...desired].filter(id => !currentSet.has(id));
        const toRemove = [...currentSet].filter(id => !desired.has(id));

        for (const checkId of toAdd) {
            await apiCall('POST', `/api/v1/sentinels/${_currentExclSentinelId}/exclusions`, { check_id: checkId });
        }
        for (const checkId of toRemove) {
            await apiCall('DELETE', `/api/v1/sentinels/${_currentExclSentinelId}/exclusions/${checkId}`);
        }

        showToast('Exclusions saved');
        closeDialog('exclusions-dialog');
    } catch (e) {
        showToast(e.message, 'error');
    } finally {
        setLoading(btn, false);
    }
}

async function deploySentinel(id, name) {
    if (!confirm(`Deploy sentinel "${name}"? This will trigger a GitLab CI pipeline.`)) return;
    try {
        const data = await apiCall('POST', `/api/v1/sentinels/${id}/deploy`);
        showDeployResult(data);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function deployAllSentinels() {
    if (!confirm('Deploy ALL enabled sentinels? This will trigger a GitLab CI pipeline.')) return;
    try {
        const data = await apiCall('POST', '/api/v1/sentinels/deploy');
        showDeployResult(data);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

function showDeployResult(data) {
    document.getElementById('deploy-pipeline-id').textContent = '#' + data.pipeline_id;
    document.getElementById('deploy-sentinel-count').textContent = data.sentinels;
    document.getElementById('deploy-pipeline-url').href = data.pipeline_url;
    document.getElementById('deploy-result-dialog').showModal();
}

async function saveGitLabConfig(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    try {
        await apiCall('PUT', '/api/v1/settings/gitlab_trigger_token', {
            value: form.trigger_token.value.trim()
        });
        showToast('GitLab trigger token saved');
        closeDialog('gitlab-config-dialog');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    } finally {
        setLoading(btn, false);
    }
}

// ============================================================
// Discovered hosts
// ============================================================

async function adoptHost(id) {
    try {
        await apiCall('POST', `/api/v1/discovered/${id}/adopt`);
        showToast('Host adopted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function dismissHost(id) {
    try {
        await apiCall('POST', `/api/v1/discovered/${id}/dismiss`);
        showToast('Host dismissed');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Active Checks
// ============================================================

let _pluginRegistryPromise = null;
let _pluginRegistry = new Map();

function pluginBaseType(type) {
    return (type || '').replace(/[46]$/, '');
}

function titleCase(value) {
    return value
        .split(/[-_\s]+/)
        .filter(Boolean)
        .map((part) => part.charAt(0).toUpperCase() + part.slice(1).toLowerCase())
        .join(' ');
}

function pluginDisplayName(type) {
    const base = pluginBaseType(type);
    const suffix = type?.endsWith('4') ? ' (IPv4)' : type?.endsWith('6') ? ' (IPv6)' : '';
    switch (base) {
        case 'http':
            return `HTTP${suffix}`;
        case 'tcp':
            return 'TCP';
        case 'tls':
            return 'TLS';
        case 'ping':
            return `Ping${suffix}`;
        case 'dns':
            return 'DNS';
        case 'exchange':
            return `Exchange${suffix}`;
        case 'autodiscover':
            return `Exchange Autodiscover${suffix}`;
        case 'socks5':
            return 'SOCKS5 Proxy';
        default:
            return titleCase(base) + suffix;
    }
}

function inferPluginMetaFromDefaults(defaultConfig) {
    const has = (key) => Object.prototype.hasOwnProperty.call(defaultConfig, key);
    if (has('method') || has('body') || has('headers') || has('follow_redirects')) {
        return {
            placeholder: 'https://example.com/health',
            conditionHint: 'Status == 200 && ResponseTime < 500',
        };
    }
    if (has('username') && has('password') && has('test_url')) {
        return {
            placeholder: '154.41.95.130:30052',
            conditionHint: 'Connected == true && ResponseTime < 5000',
        };
    }
    if (has('banner_check') || has('send_data')) {
        return {
            placeholder: 'host:port',
            conditionHint: 'Connected == true && ResponseTime < 100',
        };
    }
    if (has('warning_days') || has('critical_days') || has('check_chain')) {
        return {
            placeholder: 'host:443',
            conditionHint: 'CertificateExpirationHours > 168',
        };
    }
    if (has('record_type') || has('resolver') || has('expected_value')) {
        return {
            placeholder: 'example.com',
            conditionHint: 'DNSRCode == "NOERROR"',
        };
    }
    if (has('count') || has('interval_ms')) {
        return {
            placeholder: 'hostname or IP',
            conditionHint: 'PacketLoss == 0 && Latency < 50',
        };
    }
    if (has('email') && has('auth_method')) {
        return {placeholder: 'mail.example.com', conditionHint: 'AutodiscoverValid == true'};
    }
    if (has('username') && has('password')) {
        return {
            placeholder: 'mail.example.com',
            conditionHint: 'Status == 200 && ResponseTime < 1000',
        };
    }
    return {
        placeholder: '',
        conditionHint: '',
    };
}

function normalizePluginRecord(plugin) {
    const defaultConfig = plugin.default_config || {};
    const inferred = inferPluginMetaFromDefaults(defaultConfig);
    return {
        type: plugin.type,
        displayName: plugin.display_name || pluginDisplayName(plugin.type),
        placeholder: plugin.placeholder || inferred.placeholder || '',
        conditionHint: plugin.condition_hint || inferred.conditionHint || '',
        defaultConfig: JSON.stringify(defaultConfig, null, 2),
    };
}

async function ensurePluginRegistry() {
    if (_pluginRegistryPromise) return _pluginRegistryPromise;
    _pluginRegistryPromise = apiCall('GET', '/api/v1/active-checks/plugins')
        .then((plugins) => {
            const registry = new Map();
            for (const plugin of plugins) {
                registry.set(plugin.type, normalizePluginRecord(plugin));
            }
            _pluginRegistry = registry;
            return registry;
        })
        .catch((err) => {
            _pluginRegistry = new Map();
            _pluginRegistryPromise = null;
            return _pluginRegistry;
        });
    return _pluginRegistryPromise;
}

async function populatePluginSelect(select) {
    const registry = await ensurePluginRegistry();
    const selectedValue = select.dataset.selected || select.value || '';
    const entries = Array.from(registry.values());
    select.innerHTML = '';

    if (!entries.length) {
        const opt = document.createElement('option');
        opt.value = selectedValue;
        opt.textContent = selectedValue || 'No plugins available';
        opt.selected = true;
        select.appendChild(opt);
        return;
    }

    if (!select.required) {
        const opt = document.createElement('option');
        opt.value = '';
        opt.textContent = 'All plugins';
        select.appendChild(opt);
    }

    for (const plugin of entries) {
        const opt = document.createElement('option');
        opt.value = plugin.type;
        opt.textContent = plugin.displayName;
        select.appendChild(opt);
    }

    if (selectedValue && registry.has(selectedValue)) {
        select.value = selectedValue;
    } else if (select.required && registry.has('http')) {
        select.value = 'http';
    } else if (select.required && entries.length > 0) {
        select.value = entries[0].type;
    } else {
        select.value = selectedValue;
    }
}

async function refreshPluginSelects(root = document) {
    const selects = root.querySelectorAll('[data-plugin-select]');
    if (!selects.length) return;
    await ensurePluginRegistry();
    for (const select of selects) {
        await populatePluginSelect(select);
    }
}

async function initializePluginSelects(root = document) {
    const selects = Array.from(root.querySelectorAll('[data-plugin-select]'));
    if (!selects.length) return;
    await refreshPluginSelects(root);
    for (const select of selects) {
        await applyPluginMetaToForm(select);
    }
}

async function applyPluginMetaToForm(select) {
    const form = select.closest('form');
    if (!form) return;
    await ensurePluginRegistry();
    const meta = _pluginRegistry.get(select.value);
    const targetInput = form.querySelector('[name="target"]');
    if (targetInput && meta) targetInput.placeholder = meta.placeholder || '';
    const configArea = form.querySelector('[name="config"]');
    if (configArea && meta) configArea.value = meta.defaultConfig || '{}';
    const condArea = form.querySelector('[name="conditions"]');
    if (condArea && meta) condArea.placeholder = meta.conditionHint || '';
    configureAutodiscoverFields(form, select.value);
    if (pluginBaseType(select.value) === 'autodiscover' && meta) {
        const timeout = form.querySelector('[name="timeout"]');
        if (timeout) timeout.value = JSON.parse(meta.defaultConfig).timeout_seconds || 30;
    }
}

// Keep the API JSON contract while presenting credentials as normal masked fields.
function autodiscoverFieldSpec() {
    return [
        {name: 'username', label: 'Identifiant Exchange', type: 'text', required: true},
        {name: 'password', label: 'Mot de passe', type: 'password', required: true},
        {name: 'email', label: 'Adresse SMTP pour Autodiscover', type: 'email', required: true},
        {name: 'auth_method', label: 'Authentification', type: 'select'},
        {name: 'timeout_seconds', label: 'Délai de la requête (secondes)', type: 'number', min: 1, max: 120},
        {name: 'insecure_skip_verify', label: 'Ignorer la vérification du certificat TLS', type: 'checkbox'},
    ];
}

function configureAutodiscoverFields(form, pluginType) {
    const area = form.querySelector('[name="config"]');
    if (!area) return;
    const rawGroup = area.closest('.form-group');
    const old = form.querySelector('[data-autodiscover-fields]');
    if (old) old.remove();
    if (rawGroup) rawGroup.hidden = false;
    if (pluginBaseType(pluginType) !== 'autodiscover') return;
    let config;
    try { config = JSON.parse(area.value || '{}'); } catch { return; }
    if (!config || typeof config !== 'object' || Array.isArray(config)) return;
    const panel = document.createElement('fieldset');
    panel.dataset.autodiscoverFields = '';
    const description = document.createElement('p');
    description.textContent = 'Vérifie la réponse XML Autodiscover pour cette adresse SMTP via HTTPS, sans suivre les redirections. Le certificat TLS est vérifié par défaut. Authentification Basic ; NTLM n’est pas encore disponible.';
    panel.appendChild(description);
    for (const field of autodiscoverFieldSpec()) {
        const label = document.createElement('label');
        label.textContent = field.label;
        const input = document.createElement(field.type === 'select' ? 'select' : 'input');
        input.name = 'autodiscover_' + field.name;
        if (field.type === 'select') {
            const option = document.createElement('option');
            option.value = 'basic'; option.textContent = 'Basic (HTTPS)'; input.appendChild(option);
            // Preserve unsupported existing values for explicit correction, never silently change auth.
            if (config.auth_method && config.auth_method !== 'basic') {
                const unsupported = document.createElement('option');
                unsupported.value = config.auth_method; unsupported.textContent = 'Méthode non prise en charge';
                input.appendChild(unsupported);
            }
        } else { input.type = field.type; }
        input.required = !!field.required;
        if (field.min) input.min = field.min;
        if (field.max) input.max = field.max;
        if (field.type === 'password') input.autocomplete = 'new-password';
        if (field.type === 'checkbox') input.checked = config[field.name] === true;
        else input.value = config[field.name] ?? (field.name === 'timeout_seconds' ? 30 : field.name === 'auth_method' ? 'basic' : '');
        input.addEventListener('input', () => {
            config[field.name] = field.type === 'checkbox' ? input.checked : field.type === 'number' ? Number(input.value) : input.value;
            area.value = JSON.stringify(config);
            if (field.name === 'timeout_seconds') {
                const timeout = form.querySelector('[name="timeout"]');
                if (timeout) timeout.value = input.value;
            }
        });
        label.appendChild(input); panel.appendChild(label);
    }
    if (rawGroup) { rawGroup.hidden = true; rawGroup.after(panel); }
    else { area.after(panel); }
}

async function onPluginTypeChange(select) {
    await applyPluginMetaToForm(select);
}

async function openAddCheckDialog() {
    const dlg = document.getElementById('add-ac-dialog');
    if (!dlg) return;
    await initializePluginSelects(dlg);
    const select = dlg.querySelector('[name="plugin_type"]');
    if (select) await applyPluginMetaToForm(select);
    dlg.showModal();
}

void initializePluginSelects();
for (const form of document.querySelectorAll('form[data-plugin-type]')) {
    configureAutodiscoverFields(form, form.dataset.pluginType);
}


async function createActiveCheckFromHost(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        host_id: parseInt(form.host_id.value),
        plugin_type: form.plugin_type.value,
        target: form.target.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        timeout: parseInt(form.timeout.value) || 10,
        conditions: form.conditions.value.trim(),
        enabled: form.enabled.checked,
    };
    const config = form.config.value.trim();
    if (config) {
        try { body.config = JSON.parse(config); }
        catch(e) { showToast('Invalid JSON config', 'error'); setLoading(btn, false); return; }
    } else {
        body.config = {};
    }
    try {
        await apiCall('POST', '/api/v1/active-checks', body);
        showToast('Active check created');
        closeDialog('add-ac-dialog');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function createActiveCheck(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        host_id: parseInt(form.host_id.value),
        plugin_type: form.plugin_type.value,
        target: form.target.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        timeout: parseInt(form.timeout.value) || 10,
        conditions: form.conditions.value.trim(),
        enabled: form.enabled.checked,
    };
    const config = form.config.value.trim();
    if (config) {
        try { body.config = JSON.parse(config); }
        catch(e) { showToast('Invalid JSON config', 'error'); setLoading(btn, false); return; }
    } else {
        body.config = {};
    }
    try {
        await apiCall('POST', '/api/v1/active-checks', body);
        showToast('Active check created');
        setTimeout(() => location.href = '/active-checks', 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function updateActiveCheck(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        host_id: Number(form.dataset.hostId),
        plugin_type: form.dataset.pluginType,
        notify_down_threshold: Number(form.dataset.notifyDownThreshold) || 3,
        notify_up_threshold: Number(form.dataset.notifyUpThreshold) || (pluginBaseType(form.dataset.pluginType) === 'autodiscover' ? 2 : 1),
        target: form.target.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        timeout: parseInt(form.timeout.value) || 10,
        conditions: form.conditions.value.trim(),
        enabled: form.enabled.checked,
    };
    const config = form.config.value.trim();
    if (config) {
        try { body.config = JSON.parse(config); }
        catch(e) { showToast('Invalid JSON config', 'error'); setLoading(btn, false); return; }
    } else {
        body.config = {};
    }
    try {
        await apiCall('PUT', `/api/v1/active-checks/${id}`, body);
        showToast('Active check updated');
        closeDialog('edit-ac-dialog');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteActiveCheck(id) {
    try {
        await apiCall('DELETE', `/api/v1/active-checks/${id}`);
        showToast('Active check deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// API Tokens
// ============================================================

async function createAPIToken(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = { name: form.name.value.trim() };
    const expiresAt = form.expires_at.value;
    if (expiresAt) body.expires_at = expiresAt + 'T23:59:59Z';
    try {
        const data = await apiCall('POST', '/api/v1/tokens', body);
        closeDialog('add-token-dialog');
        const dlg = document.getElementById('api-token-dialog');
        if (dlg) {
            document.getElementById('api-token-value').textContent = data.token;
            dlg.showModal();
        } else {
            showToast('Token created');
            location.reload();
        }
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteAPIToken(id) {
    try {
        await apiCall('DELETE', `/api/v1/tokens/${id}`);
        showToast('Token revoked');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Notification Channels
// ============================================================

const _channelConfigs = {
    telegram: {
        label: 'Telegram',
        fields: [
            { name: 'token', label: 'Bot Token', placeholder: '123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11', required: true, help: 'Create a bot via @BotFather on Telegram to get this token.' },
            { name: 'chat_id', label: 'Chat ID', placeholder: '-1001234567890', required: true, help: 'ID of the chat, group, or channel. Send a message to your bot then check https://api.telegram.org/bot<TOKEN>/getUpdates' },
        ],
        buildURL: (f) => `telegram://${f.token}@telegram?chats=${f.chat_id}`,
    },
    discord: {
        label: 'Discord',
        fields: [
            { name: 'webhook_url', label: 'Webhook URL', placeholder: 'https://discord.com/api/webhooks/...', required: true, help: 'Server Settings > Integrations > Webhooks > Copy Webhook URL' },
        ],
        buildURL: (f) => {
            const match = f.webhook_url.match(/webhooks\/(\d+)\/(.+?)(?:\?|$)/);
            if (!match) return f.webhook_url;
            return `discord://${match[2]}@${match[1]}`;
        },
    },
    slack: {
        label: 'Slack',
        fields: [
            { name: 'webhook_url', label: 'Webhook URL', placeholder: 'https://hooks.slack.com/services/T.../B.../xxx', required: true, help: 'Create an Incoming Webhook in your Slack workspace settings.' },
        ],
        buildURL: (f) => {
            const match = f.webhook_url.match(/services\/(.+)/);
            if (!match) return f.webhook_url;
            return `slack://hook:${match[1]}@webhook`;
        },
    },
    email: {
        label: 'Email (SMTP)',
        fields: [
            { name: 'host', label: 'SMTP Server', placeholder: 'smtp.gmail.com', required: true },
            { name: 'port', label: 'Port', placeholder: '587', required: true, type: 'number' },
            { name: 'username', label: 'Username', placeholder: 'user@example.com', required: true },
            { name: 'password', label: 'Password', placeholder: '', required: true, type: 'password' },
            { name: 'from', label: 'From address', placeholder: 'vigil@example.com', required: true },
            { name: 'to', label: 'To address(es)', placeholder: 'ops@example.com', required: true, help: 'Separate multiple addresses with commas.' },
        ],
        buildURL: (f) => `smtp://${encodeURIComponent(f.username)}:${encodeURIComponent(f.password)}@${f.host}:${f.port}/?from=${encodeURIComponent(f.from)}&to=${encodeURIComponent(f.to)}`,
    },
    teams: {
        label: 'Microsoft Teams',
        fields: [
            { name: 'webhook_url', label: 'Webhook URL', placeholder: 'https://xxx.webhook.office.com/webhookb2/...', required: true, help: 'Create an "Incoming Webhook" connector in your Teams channel.' },
        ],
        buildURL: (f) => {
            const match = f.webhook_url.match(/https?:\/\/([^/]+)\/webhookb2\/([^@]+)@([^/]+)\/IncomingWebhook\/([^/]+)\/(.+?)(?:\?|$)/);
            if (!match) return f.webhook_url;
            return `teams://${match[2]}@${match[3]}/${match[4]}/${match[5]}?host=${match[1]}`;
        },
    },
    generic: {
        label: 'Generic Webhook',
        fields: [
            { name: 'url', label: 'URL', placeholder: 'https://example.com/webhook', required: true, help: 'Full webhook URL. A POST with the message will be sent.' },
        ],
        buildURL: (f) => {
            const u = f.url.replace(/^https?:\/\//, '');
            return `generic+https://${u}`;
        },
    },
};

function onChannelTypeChange(form, prefix) {
    const type = form.type.value;
    const config = _channelConfigs[type];
    const container = document.getElementById(`${prefix}-channel-fields`);
    if (!container || !config) return;
    let html = '';
    for (const field of config.fields) {
        const inputType = field.type || 'text';
        const req = (prefix === 'add' && field.required) ? 'required' : '';
        html += `<label>${field.label}`;
        if (field.help) html += ` <small>${field.help}</small>`;
        html += `<input type="${inputType}" name="cf_${field.name}" placeholder="${field.placeholder || ''}" ${req}>`;
        html += `</label>`;
    }
    container.innerHTML = html;
}

function buildShoutrrrURL(form, type) {
    const config = _channelConfigs[type];
    if (!config) return '';
    const values = {};
    let allEmpty = true;
    for (const field of config.fields) {
        const input = form.elements[`cf_${field.name}`];
        const val = input ? input.value.trim() : '';
        values[field.name] = val;
        if (val) allEmpty = false;
    }
    if (allEmpty) return '';
    return config.buildURL(values);
}

function openAddChannelDialog() {
    const dlg = document.getElementById('add-channel-dialog');
    const form = dlg.querySelector('form');
    form.reset();
    dlg.showModal();
    onChannelTypeChange(form, 'add');
}

async function createNotificationChannel(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const type = form.type.value;
    const url = buildShoutrrrURL(form, type);
    if (!url) {
        showToast('Please fill in the required fields', 'error');
        setLoading(btn, false);
        return;
    }
    const body = {
        name: form.name.value.trim(),
        type: type,
        url: url,
        enabled: form.enabled.checked,
    };
    try {
        await apiCall('POST', '/api/v1/channels', body);
        showToast('Channel created');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

function openEditChannelDialog(id, name, type, enabled) {
    const dlg = document.getElementById('edit-channel-dialog');
    const form = dlg.querySelector('form');
    form.dataset.channelId = id;
    form.name.value = name;
    form.type.value = type;
    form.enabled.checked = enabled;
    dlg.showModal();
    onChannelTypeChange(form, 'edit');
}

async function updateNotificationChannel(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const type = form.type.value;
    const url = buildShoutrrrURL(form, type);
    const body = {
        name: form.name.value.trim(),
        type: type,
        enabled: form.enabled.checked,
    };
    body.url = url || '***';
    try {
        await apiCall('PUT', `/api/v1/channels/${id}`, body);
        showToast('Channel updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
        setLoading(btn, false);
    }
}

async function deleteNotificationChannel(id) {
    try {
        await apiCall('DELETE', `/api/v1/channels/${id}`);
        showToast('Channel deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function testNotificationChannel(id, btn) {
    btn.classList.add('spin');
    btn.disabled = true;
    try {
        await apiCall('POST', `/api/v1/channels/${id}/test`);
        showToast('Test notification sent');
    } catch (e) {
        showToast(e.message, 'error');
    } finally {
        btn.classList.remove('spin');
        btn.disabled = false;
    }
}

// ============================================================
// Host Channels
// ============================================================

async function saveHostChannels(hostId, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const channelIDs = Array.from(form.querySelectorAll('input[name="channel_ids"]:checked')).map(cb => parseInt(cb.value));
    try {
        await apiCall('PUT', `/api/v1/hosts/${hostId}/channels`, { channel_ids: channelIDs });
        showToast('Channels saved');
    } catch (e) {
        showToast(e.message, 'error');
    } finally {
        setLoading(btn, false);
    }
}

// ============================================================
// Host Tags
// ============================================================

function addTagRow() {
    const editor = document.getElementById('tags-editor');
    if (!editor) return;
    const row = document.createElement('div');
    row.className = 'tag-row';
    row.style.cssText = 'display:flex;gap:var(--sp-sm);margin-bottom:var(--sp-sm);align-items:center';
    row.innerHTML = `
        <input type="text" name="tag_key" placeholder="key" style="flex:1" list="tag-keys-list">
        <span>:</span>
        <input type="text" name="tag_value" placeholder="value" style="flex:1">
        <button type="button" class="btn btn-danger btn-sm" data-action="remove-tag-row">&times;</button>
    `;
    editor.appendChild(row);
}

async function saveHostTags(hostId) {
    const dialog = document.getElementById('edit-tags-dialog');
    const keys = dialog.querySelectorAll('input[name="tag_key"]');
    const values = dialog.querySelectorAll('input[name="tag_value"]');
    const tags = [];
    for (let i = 0; i < keys.length; i++) {
        const k = keys[i].value.trim();
        const v = values[i].value.trim();
        if (k) tags.push({ key: k, value: v });
    }
    try {
        await apiCall('PUT', `/api/v1/hosts/${hostId}/tags`, tags);
        showToast('Tags saved');
        closeDialog('edit-tags-dialog');
        location.reload();
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function triggerActiveCheck(id, btn) {
    btn.classList.add('spin');
    btn.disabled = true;
    try {
        await apiCall('POST', `/api/v1/active-checks/${id}/trigger`);
        showToast('Check triggered');
        setTimeout(() => location.reload(), 1500);
    } catch (e) {
        showToast(e.message, 'error');
        btn.classList.remove('spin');
        btn.disabled = false;
    }
}

// ============================================================
// Status Page visibility toggles
// ============================================================

async function togglePublicGroup(id, isPublic) {
    try {
        const groupResp = await fetch(`/api/v1/groups`);
        const groups = await groupResp.json();
        const group = groups.find(g => g.id === id);
        if (!group) throw new Error('Group not found');
        group.public = isPublic;
        await apiCall('PUT', `/api/v1/groups/${id}`, group);
        showToast(isPublic ? 'Group set to public' : 'Group set to private');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function togglePublicService(id, isPublic) {
    try {
        const servicesResp = await fetch(`/api/v1/services`);
        const services = await servicesResp.json();
        const service = services.find(s => s.id === id);
        if (!service) throw new Error('Service not found');
        service.public = isPublic;
        await apiCall('PUT', `/api/v1/services/${id}`, service);
        showToast(isPublic ? 'Service set to public' : 'Service set to private');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// Close hamburger menu when clicking a link
document.addEventListener('click', (e) => {
    if (e.target.closest('.nav-links a')) {
        const links = document.getElementById('nav-links');
        if (links) links.classList.remove('open');
    }
});

// ============================================================
// Expandable uptime rows (Grafana panels)
// ============================================================

document.addEventListener('click', (e) => {
    const row = e.target.closest('.expandable-row');
    if (!row) return;
    if (e.target.closest('a')) return;
    const hostId = row.dataset.hostId;
    const detailRow = document.getElementById('grafana-row-' + hostId);
    if (!detailRow) return;
    const isExpanded = row.classList.toggle('expanded');
    detailRow.style.display = isExpanded ? '' : 'none';
    if (isExpanded) {
        const iframe = detailRow.querySelector('iframe[data-grafana-src]');
        if (iframe && !iframe.src) {
            const palette = document.documentElement.getAttribute('data-theme') || 'cobalt';
            const grafanaTheme = palette === 'vellum' ? 'light' : 'dark';
            iframe.src = iframe.dataset.grafanaSrc + '&theme=' + grafanaTheme;
        }
    }
});

// ============================================================
// Event Delegation — data-action handlers
// ============================================================

document.addEventListener('click', (e) => {
    const el = e.target.closest('[data-action]');
    if (!el) return;
    if (el.tagName === 'INPUT' && el.type === 'checkbox') return;
    if (el.tagName === 'SELECT') return;

    const action = el.dataset.action;

    switch (action) {
        case 'toggle-nav': toggleNav(); break;
        case 'toggle-sidebar': toggleSidebar(); break;
        case 'toggle-palette': togglePaletteMenu(); break;
        case 'toggle-clock-mode': toggleClockMode(); break;
        case 'toggle-filter': toggleFilter(); break;

        case 'open-dialog': openDialog(el.dataset.dialog); break;
        case 'close-dialog': closeDialog(el.dataset.dialog); break;
        case 'close-dialog-reload': closeDialog(el.dataset.dialog); location.reload(); break;
        case 'handle-edit': handleEdit(el, el.dataset.dialog); break;
        case 'open-add-check-dialog': openAddCheckDialog(); break;
        case 'open-add-channel-dialog': openAddChannelDialog(); break;
        case 'open-edit-channel-dialog':
            openEditChannelDialog(parseInt(el.dataset.id), el.dataset.name, el.dataset.type, el.dataset.enabled === 'true');
            break;

        case 'confirm-delete-host': confirmAction('Delete host ' + el.dataset.name + '? This cannot be undone.', () => deleteHost(el.dataset.id)); break;
        case 'confirm-delete-alias': confirmAction('Delete alias ' + el.dataset.name + '?', () => deleteAlias(el.dataset.hostId, el.dataset.id)); break;
        case 'confirm-delete-group': confirmAction('Delete group ' + el.dataset.name + '?', () => deleteGroup(el.dataset.id)); break;
        case 'trigger-check': triggerCheck(el.dataset.id, el); break;
        case 'confirm-delete-service': confirmAction('Delete service ' + el.dataset.name + '?', () => deleteService(el.dataset.id)); break;
        case 'trigger-active-check': triggerActiveCheck(el.dataset.id, el); break;
        case 'confirm-delete-active-check': confirmAction('Delete this active check?', () => deleteActiveCheck(el.dataset.id)); break;

        case 'deploy-sentinel': deploySentinel(el.dataset.id, el.dataset.name); break;
        case 'deploy-all-sentinels': deployAllSentinels(); break;
        case 'open-exclusions-dialog': openExclusionsDialog(el.dataset.id, el.dataset.name); break;
        case 'save-exclusions': saveExclusions(); break;
        case 'confirm-delete-sentinel': confirmAction('Delete sentinel ' + el.dataset.name + '?', () => deleteSentinel(el.dataset.id)); break;
        case 'copy-sentinel-token':
            navigator.clipboard.writeText(document.getElementById('sentinel-token-value').textContent);
            showToast('Token copied!');
            break;

        case 'test-notification-channel': testNotificationChannel(el.dataset.id, el); break;
        case 'confirm-delete-channel': confirmAction('Delete channel "' + el.dataset.name + '"?', () => deleteNotificationChannel(el.dataset.id)); break;
        case 'confirm-delete-api-token': confirmAction('Revoke token "' + el.dataset.name + '"?', () => deleteAPIToken(el.dataset.id)); break;
        case 'copy-api-token':
            navigator.clipboard.writeText(document.getElementById('api-token-value').textContent);
            showToast('Token copied!');
            break;

        case 'confirm-adopt-host': confirmAction('Adopt host ' + el.dataset.name + '?', () => adoptHost(el.dataset.id)); break;
        case 'confirm-dismiss-host': confirmAction('Dismiss ' + el.dataset.name + '?', () => dismissHost(el.dataset.id)); break;
        case 'add-tag-row': addTagRow(); break;
        case 'remove-tag-row': el.closest('.tag-row').remove(); break;

        case 'toggle-check-details': {
            const checkId = el.dataset.check;
            const details = document.querySelectorAll(`tr.check-detail-row[data-parent="${checkId}"]`);
            const expanded = el.classList.toggle('expanded');
            details.forEach(r => r.hidden = !expanded);
            break;
        }

        case 'navigate': location.href = el.dataset.href; break;
    }
});

document.addEventListener('submit', (e) => {
    const form = e.target.closest('[data-action]');
    if (!form) return;
    e.preventDefault();
    const action = form.dataset.action;

    switch (action) {
        case 'create-host': createHost(form); break;
        case 'update-host': updateHost(form.elements.id.value, form); break;
        case 'update-host-detail': updateHost(form.dataset.hostId, form); break;
        case 'add-alias': addAlias(form.dataset.hostId, form); break;
        case 'save-expectations': saveExpectations(form.dataset.hostId); break;
        case 'save-host-channels': saveHostChannels(form.dataset.hostId, form); break;
        case 'save-host-tags': saveHostTags(form.dataset.hostId); break;
        case 'create-group': createGroup(form); break;
        case 'update-group': updateGroup(form.elements.id.value, form); break;
        case 'update-group-detail': updateGroup(form.dataset.groupId, form); break;
        case 'create-service': createService(form); break;
        case 'update-service': updateService(form.elements.id.value, form); break;
        case 'create-active-check': createActiveCheck(form); break;
        case 'create-active-check-from-host': createActiveCheckFromHost(form); break;
        case 'update-active-check': updateActiveCheck(form.dataset.checkId, form); break;
        case 'create-sentinel': createSentinel(form); break;
        case 'update-sentinel': updateSentinel(form.elements.id.value, form); break;
        case 'create-notification-channel': createNotificationChannel(form); break;
        case 'update-notification-channel': updateNotificationChannel(form.dataset.channelId, form); break;
        case 'create-api-token': createAPIToken(form); break;
        case 'save-gitlab-config': saveGitLabConfig(form); break;
    }
});

document.addEventListener('change', (e) => {
    const el = e.target.closest('[data-action]');
    if (!el) return;
    const action = el.dataset.action;

    switch (action) {
        case 'plugin-type-change': onPluginTypeChange(el); break;
        case 'channel-type-change': onChannelTypeChange(el.closest('form'), el.dataset.prefix); break;
        case 'toggle-public-group': togglePublicGroup(parseInt(el.dataset.id), el.checked); break;
        case 'toggle-public-service': togglePublicService(parseInt(el.dataset.id), el.checked); break;
    }
});

// ============================================================
// Auto-refresh — smooth partial update (no full page reload)
// ============================================================

(function() {
    const el = document.querySelector('[data-auto-refresh]');
    if (!el) return;
    const interval = parseInt(el.dataset.autoRefresh) || 15000;

    async function smoothRefresh() {
        // Skip if a dialog is open or user is selecting text
        if (document.querySelector('dialog[open]')) return;
        if (window.getSelection && window.getSelection().toString()) return;

        try {
            const resp = await fetch(location.href);
            if (!resp.ok) return;
            const html = await resp.text();
            const parser = new DOMParser();
            const doc = parser.parseFromString(html, 'text/html');
            const newMain = doc.querySelector('main.container');
            const curMain = document.querySelector('main.container');
            if (!newMain || !curMain) return;

            // Preserve UI state before replacing
            const scrollY = window.scrollY;
            const filterOpen = !document.getElementById('filter-panel')?.hidden;
            const expandedChecks = new Set();
            document.querySelectorAll('.check-group-row.expanded').forEach(r => {
                expandedChecks.add(r.dataset.check);
            });

            // Replace content
            curMain.innerHTML = newMain.innerHTML;
            await initializePluginSelects(curMain);

            // Restore filter panel visibility
            const fp = document.getElementById('filter-panel');
            if (fp && filterOpen) fp.hidden = false;

            // Restore expanded check groups
            expandedChecks.forEach(id => {
                const row = curMain.querySelector(`.check-group-row[data-check="${id}"]`);
                if (row) {
                    row.classList.add('expanded');
                    curMain.querySelectorAll(`.check-detail-row[data-parent="${id}"]`).forEach(r => r.hidden = false);
                }
            });

            // Restore scroll
            window.scrollTo(0, scrollY);
        } catch (e) {
            // Network error — skip this cycle
        }
    }

    setInterval(smoothRefresh, interval);
})();

// =============================================================
