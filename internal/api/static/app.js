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

async function apiCall(method, url, body = null) {
    const opts = {
        method,
        headers: { 'Content-Type': 'application/json' },
    };
    if (body) opts.body = JSON.stringify(body);
    const resp = await fetch(url, opts);
    const data = resp.status === 204 ? null : await resp.json();
    if (!resp.ok) {
        const msg = data?.error || `Request failed (${resp.status})`;
        throw new Error(msg);
    }
    return data;
}

// ============================================================
// Confirm dialog (replaces browser confirm())
// ============================================================

let _confirmResolve = null;

function confirmAction(message, callback) {
    const dlg = document.getElementById('confirm-dialog');
    if (!dlg) {
        // fallback if dialog doesn't exist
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
    // Deactivate siblings
    btn.closest('.tabs').querySelectorAll('.tab-btn').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    // Show target panel, hide others
    const panels = btn.closest('.tabs').parentElement.querySelectorAll('.tab-panel');
    panels.forEach(p => p.classList.remove('active'));
    const target = document.getElementById('tab-' + tabId);
    if (target) target.classList.add('active');
});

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
    // Reset all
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
        if (cb.checked) {
            expectations.push({ service_id: parseInt(cb.dataset.serviceId), expected: true });
        }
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
    };
    try {
        const data = await apiCall('POST', '/api/v1/sentinels', body);
        closeDialog('add-sentinel-dialog');
        if (data.token) {
            const pushOk = data.ip && !data.push_result; // IP provided and push succeeded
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

const _pluginDefaults = {};
const _pluginPlaceholders = {
    http: 'https://example.com/health',
    tcp:  'host:port',
    tls:  'host:443',
    ping: 'hostname or IP',
    dns:  'example.com',
};
const _pluginConditionHints = {
    http: 'Status == 200 && ResponseTime < 500',
    tcp:  'Connected == true && ResponseTime < 100',
    tls:  'CertificateExpirationHours > 168',
    ping: 'PacketLoss == 0 && Latency < 50',
    dns:  'DNSRCode == "NOERROR"',
};

// Fetch default configs from API on first use
async function ensurePluginDefaults() {
    if (Object.keys(_pluginDefaults).length > 0) return;
    try {
        const plugins = await apiCall('GET', '/api/v1/active-checks/plugins');
        for (const p of plugins) {
            _pluginDefaults[p.type] = JSON.stringify(p.default_config, null, 2);
        }
    } catch (e) {
        // Fallback defaults
        _pluginDefaults.http = '{\n  "method": "GET"\n}';
        _pluginDefaults.tcp = '{}';
        _pluginDefaults.ping = '{\n  "count": 3\n}';
        _pluginDefaults.dns = '{\n  "record_type": "A",\n  "resolver": "8.8.8.8:53"\n}';
        _pluginDefaults.tls = '{\n  "warning_days": 30,\n  "critical_days": 7\n}';
    }
}

async function onPluginTypeChange(select) {
    const form = select.closest('form');
    const pluginType = select.value;
    await ensurePluginDefaults();

    // Update target placeholder
    const targetInput = form.querySelector('[name="target"]');
    if (targetInput) targetInput.placeholder = _pluginPlaceholders[pluginType] || '';

    // Update config with default
    const configArea = form.querySelector('[name="config"]');
    if (configArea) configArea.value = _pluginDefaults[pluginType] || '{}';

    // Update conditions placeholder
    const condArea = form.querySelector('[name="conditions"]');
    if (condArea) condArea.placeholder = _pluginConditionHints[pluginType] || '';
}

// Initialize form when dialog opens
const _origOpenDialog = openDialog;
openDialog = function(id) {
    _origOpenDialog(id);
    if (id === 'add-ac-dialog') {
        const dlg = document.getElementById(id);
        const select = dlg.querySelector('[name="plugin_type"]');
        if (select) onPluginTypeChange(select);
    }
};

function openAddCheckDialog() {
    const dlg = document.getElementById('add-ac-dialog');
    dlg.showModal();
    const select = dlg.querySelector('[name="plugin_type"]');
    if (select) onPluginTypeChange(select);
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
        setTimeout(() => location.href = '/active-checks', 500);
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

async function createNotificationChannel(form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        type: form.type.value,
        url: form.url.value.trim(),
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
    form.url.value = '';
    form.enabled.checked = enabled;
    dlg.showModal();
}

async function updateNotificationChannel(id, form) {
    const btn = form.querySelector('[type="submit"]');
    setLoading(btn, true);
    const body = {
        name: form.name.value.trim(),
        type: form.type.value,
        enabled: form.enabled.checked,
    };
    const url = form.url.value.trim();
    if (url) {
        body.url = url;
    } else {
        body.url = '***';
    }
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
