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
    setTimeout(() => toast.remove(), 4000);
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
        } else {
            input.value = value ?? '';
        }
    }
    dlg.showModal();
}

// ============================================================
// Hosts
// ============================================================

async function createHost(form) {
    const body = {
        hostname: form.hostname.value.trim(),
        display_name: form.display_name.value.trim(),
        description: form.description.value.trim(),
        tags: form.tags.value.trim() || '',
    };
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
    }
}

async function updateHost(id, form) {
    const body = {
        hostname: form.hostname.value.trim(),
        display_name: form.display_name.value.trim(),
        description: form.description.value.trim(),
        tags: form.tags.value.trim() || '',
    };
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
    }
}

async function deleteHost(id) {
    if (!confirm('Are you sure you want to delete this host? This action cannot be undone.')) return;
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
    }
}

async function deleteAlias(hostId, aliasId) {
    if (!confirm('Delete this alias?')) return;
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
    }
}

async function updateGroup(id, form) {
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
    }
}

async function deleteGroup(id) {
    if (!confirm('Delete this group?')) return;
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
    const body = {
        name: form.name.value.trim(),
        type: form.type.value.trim(),
        category: form.category.value,
        display_name: form.display_name.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        config: form.config.value.trim() || '',
        enabled: true,
    };
    const gid = form.group_id.value;
    if (gid) body.group_id = parseInt(gid);
    try {
        await apiCall('POST', '/api/v1/services', body);
        showToast('Service created');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function updateService(id, form) {
    const body = {
        name: form.name.value.trim(),
        type: form.type.value.trim(),
        category: form.category.value,
        display_name: form.display_name.value.trim(),
        check_interval: parseInt(form.check_interval.value) || 300,
        config: form.config.value.trim() || '',
        enabled: form.enabled.checked,
    };
    const gid = form.group_id.value;
    if (gid) body.group_id = parseInt(gid);
    try {
        await apiCall('PUT', `/api/v1/services/${id}`, body);
        showToast('Service updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function deleteService(id) {
    if (!confirm('Delete this service definition?')) return;
    try {
        await apiCall('DELETE', `/api/v1/services/${id}`);
        showToast('Service deleted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

// ============================================================
// Sentinels
// ============================================================

async function createSentinel(form) {
    const body = {
        name: form.name.value.trim(),
        display_name: form.display_name.value.trim(),
        location: form.location.value.trim(),
    };
    try {
        const data = await apiCall('POST', '/api/v1/sentinels', body);
        const dlg = document.getElementById('token-dialog');
        if (dlg) {
            document.getElementById('token-value').textContent = data.auth_token;
            dlg.showModal();
        } else {
            alert('Auth token (save it now!):\n\n' + data.auth_token);
            location.reload();
        }
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function updateSentinel(id, form) {
    const body = {
        name: form.name.value.trim(),
        display_name: form.display_name.value.trim(),
        location: form.location.value.trim(),
        enabled: form.enabled.checked,
    };
    try {
        await apiCall('PUT', `/api/v1/sentinels/${id}`, body);
        showToast('Sentinel updated');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function deleteSentinel(id) {
    if (!confirm('Delete this sentinel?')) return;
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
    if (!confirm('Adopt this host?')) return;
    try {
        await apiCall('POST', `/api/v1/discovered/${id}/adopt`);
        showToast('Host adopted');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}

async function dismissHost(id) {
    if (!confirm('Dismiss this host?')) return;
    try {
        await apiCall('POST', `/api/v1/discovered/${id}/dismiss`);
        showToast('Host dismissed');
        setTimeout(() => location.reload(), 500);
    } catch (e) {
        showToast(e.message, 'error');
    }
}
