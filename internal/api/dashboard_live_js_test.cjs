const assert = require('node:assert/strict');
const {test} = require('node:test');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const source = fs.readFileSync(path.join(__dirname, 'static/dashboard-live.js'), 'utf8');

function element() {
    return {textContent: '', children: [], classList: {add() {}, remove() {}},
        appendChild(child) { this.children.push(child); },
        removeChild() { this.children.shift(); }, get firstChild() { return this.children[0]; }};
}
function harness(fetch) {
    const elements = Object.fromEntries(['live-checks-per-min', 'live-checks-meta', 'live-logs', 'live-logs-meta', 'dashboard-live-state'].map(id => [id, element()]));
    const callbacks = new Map();
    let visibility, nextID = 0;
    const document = {hidden: false, getElementById: id => elements[id], createElement: element,
        addEventListener(name, fn) { visibility = fn; }};
    vm.runInNewContext(source, {document, fetch, AbortController, Date, Set,
        setTimeout(fn, ms) { const id = ++nextID; callbacks.set(id, {fn, ms}); return id; },
        clearTimeout(id) { callbacks.delete(id); }});
    return {elements, document, visibility: () => visibility(), callbacks,
        async tick(ms) { const entry = [...callbacks.entries()].find(([, value]) => value.ms === ms); assert.ok(entry, 'timer exists'); callbacks.delete(entry[0]); await entry[1].fn(); }};
}
const flush = () => new Promise(resolve => setImmediate(resolve));
const response = data => ({ok: true, redirected: false, json: async () => data});

test('live response updates both counter and events without scope error', async () => {
    const h = harness(async () => response({checks_available: true, checks_per_min: 12, logs_available: true, logs: [{id: 1, action: '<script>test</script>', created_at: '2026-09-15T09:00:00Z'}]}));
    await flush();
    assert.equal(h.elements['live-checks-per-min'].textContent, 12);
    assert.match(h.elements['live-checks-meta'].textContent, /12 with results/);
    assert.equal(h.elements['live-logs'].children.length, 1);
    assert.equal(h.elements['dashboard-live-state'].textContent, 'LIVE');
    assert.match(h.elements['live-logs'].children[0].children[2].textContent, /<script>/);
});

test('independent store errors never appear as zero or healthy activity', async () => {
    const h = harness(async () => response({checks_available: false, checks_per_min: 0, logs_available: true, logs: []}));
    await flush();
    assert.equal(h.elements['live-checks-per-min'].textContent, '—');
    assert.equal(h.elements['dashboard-live-state'].textContent, 'Partially unavailable');
    assert.equal(h.elements['live-logs-meta'].textContent, 'No recent activity');
});

test('failed refresh clears old live counter; next poll restores it', async () => {
    let fails = false;
    const h = harness(async () => { if (fails) throw new Error('offline'); return response({checks_available: true, checks_per_min: 9, logs_available: true, logs: []}); });
    await flush(); fails = true; await h.tick(5000);
    assert.equal(h.elements['live-checks-per-min'].textContent, '—');
    assert.equal(h.elements['dashboard-live-state'].textContent, 'Unavailable');
    fails = false; await h.tick(5000);
    assert.equal(h.elements['live-checks-per-min'].textContent, 9);
});

test('hidden page aborts outstanding request and resumes without overlap', async () => {
    let calls = 0, activeSignal;
    const h = harness((url, options) => { calls++; activeSignal = options.signal;
        return new Promise((resolve, reject) => options.signal.addEventListener('abort', () => reject(new Error('aborted')))); });
    h.visibility(); assert.equal(calls, 1);
    h.document.hidden = true; h.visibility(); await flush();
    assert.equal(activeSignal.aborted, true);
    assert.equal(h.callbacks.size, 0);
    assert.equal(h.elements['dashboard-live-state'].textContent, 'Paused');
    h.document.hidden = false; h.visibility(); assert.equal(calls, 2);
    await h.tick(15000); await flush();
    assert.equal(activeSignal.aborted, true);
    assert.equal(h.elements['dashboard-live-state'].textContent, 'Unavailable');
});

test('authentication redirect cannot look like live data', async () => {
    const h = harness(async () => ({ok: true, redirected: true, json: async () => ({})}));
    await flush();
    assert.equal(h.elements['dashboard-live-state'].textContent, 'Unavailable');
});
