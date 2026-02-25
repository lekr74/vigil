async function adoptHost(id) {
    if (!confirm('Adopt this host?')) return;
    try {
        const resp = await fetch(`/api/v1/discovered/${id}/adopt`, { method: 'POST' });
        if (resp.ok) {
            location.reload();
        } else {
            const data = await resp.json();
            alert(data.error || 'Failed to adopt host');
        }
    } catch (e) {
        alert('Network error');
    }
}

async function dismissHost(id) {
    if (!confirm('Dismiss this host?')) return;
    try {
        const resp = await fetch(`/api/v1/discovered/${id}/dismiss`, { method: 'POST' });
        if (resp.ok) {
            location.reload();
        } else {
            const data = await resp.json();
            alert(data.error || 'Failed to dismiss host');
        }
    } catch (e) {
        alert('Network error');
    }
}
