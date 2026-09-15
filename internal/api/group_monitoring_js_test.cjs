const assert = require('node:assert/strict');
const {test} = require('node:test');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const source = fs.readFileSync(path.join(__dirname, 'static/group-monitoring.js'), 'utf8');

function fragment() {
    const status = {textContent: ''};
    const summary = {textContent: '20 / 20 responding'};
    const databaseSummary = {textContent: '4 / 4 databases healthy'};
    const badges = [{className: 'pill pill-up', textContent: 'OK'}, {className: 'pill pill-up', textContent: 'Active · Mounted'}];
    const details = [{textContent: 'Copy 0 · Replay 0'}, {textContent: 'Active: ex1.example.test'}];
    return {
        status, summary, databaseSummary, badges, details, replacement: null,
        querySelector(selector) { return selector === '[data-group-refresh-status]' ? status : summary; },
        querySelectorAll(selector) {
            if (selector.includes('summary')) return [summary, databaseSummary];
            if (selector.includes('detail')) return details;
            return badges;
        },
        replaceWith(next) { this.replacement = next; }
    };
}

function harness(fetchImpl, next = fragment()) {
    const current = fragment();
    let tick;
    const doc = {
        hidden: false,
        querySelector() { return current.replacement || current; },
        addEventListener() {}
    };
    vm.runInNewContext(source, {
        document: doc, window: {location: {pathname: '/groups/2'}},
        fetch: fetchImpl, AbortController, Date,
        DOMParser: class { parseFromString() { return {querySelector: () => next}; } },
        setInterval(fn, ms) { assert.equal(ms, 30000); tick = fn; },
        setTimeout() { return 1; }, clearTimeout() {}
    });
    return {current, next, doc, tick};
}

test('failed refresh removes old successful badges and summary', async () => {
    const h = harness(async () => { throw new Error('offline'); });
    await h.tick();
    assert.equal(h.current.replacement, null);
    assert.equal(h.current.badges[0].textContent, 'Unavailable');
    assert.equal(h.current.badges[0].className, 'pill pill-neutral');
    assert.equal(h.current.summary.textContent, 'Current state unavailable');
    assert.equal(h.current.databaseSummary.textContent, 'Current state unavailable');
    assert.equal(h.current.badges[1].textContent, 'Unavailable');
    assert.equal(h.current.badges[1].className, 'pill pill-neutral');
    h.current.details.forEach(detail => assert.equal(detail.textContent, 'Current state unavailable'));
    assert.match(h.current.status.textContent, /Refresh failed/);
});

test('success replaces only monitoring content and can restore fresh results', async () => {
    let failed = true;
    const h = harness(async (url, options) => {
        assert.equal(url, '/groups/2');
        assert.equal(options.credentials, 'same-origin');
        if (failed) throw new Error('offline');
        return {ok: true, redirected: false, text: async () => '<section>new data</section>'};
    });
    await h.tick(); failed = false; await h.tick();
    assert.equal(h.current.replacement, h.next);
    assert.equal(h.next.badges[0].textContent, 'OK');
    assert.equal(h.next.badges[1].textContent, 'Active · Mounted');
    assert.equal(h.next.databaseSummary.textContent, '4 / 4 databases healthy');
    assert.match(h.next.status.textContent, /View refreshed/);
});

test('login redirect or incomplete page cannot preserve a green state', async () => {
    for (const redirected of [true, false]) {
        const h = harness(async () => ({ok: true, redirected, text: async () => 'login'}), null);
        await h.tick();
        assert.equal(h.current.badges[0].textContent, 'Unavailable');
    }
});

test('hidden pages do not poll and concurrent ticks share one request', async () => {
    let calls = 0, release;
    const h = harness(() => { calls++; return new Promise(resolve => { release = resolve; }); });
    h.doc.hidden = true; await h.tick(); assert.equal(calls, 0);
    h.doc.hidden = false; const active = h.tick(); await h.tick(); assert.equal(calls, 1);
    release({ok: true, redirected: false, text: async () => 'fresh'}); await active;
});
