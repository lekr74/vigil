const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(path.join(__dirname, 'static/app.js'), 'utf8');
function harness(config) {
    let panel;
    class Element {
        constructor(tag) { this.tag = tag; this.children = []; this.dataset = {}; this.events = {}; this.value = ''; }
        appendChild(child) { this.children.push(child); }
        addEventListener(name, fn) { this.events[name] = fn; }
        remove() { panel = null; }
    }
    const group = {hidden: false, after(el) { panel = el; }};
    const area = {value: JSON.stringify(config), closest() { return group; }};
    const timeout = {value: '30'};
    const form = {querySelector(sel) { return sel === '[name="config"]' ? area : sel === '[name="timeout"]' ? timeout : panel; }};
    const ctx = {document: {createElement: tag => new Element(tag)}};
    vm.createContext(ctx);
    vm.runInContext(source.slice(source.indexOf('function pluginBaseType'), source.indexOf('async function ensurePluginRegistry')), ctx);
    vm.runInContext(source.slice(source.indexOf('function autodiscoverFieldSpec'), source.indexOf('async function onPluginTypeChange')), ctx);
    return {ctx, form, area, group, timeout, panel: () => panel,
        fields: () => Object.fromEntries(panel.children.filter(el => el.tag === 'label').map(el => [el.children[0].name, el.children[0]]))};
}

test('Autodiscover gets readable metadata and its own condition hint', () => {
    const h = harness({});
    assert.equal(h.ctx.pluginDisplayName('autodiscover4'), 'Exchange Autodiscover (IPv4)');
    const meta = h.ctx.inferPluginMetaFromDefaults({email: '', username: '', password: '', auth_method: 'basic'});
    assert.equal(meta.conditionHint, 'AutodiscoverValid == true');
});

test('Autodiscover masks credentials, preserves config and serializes edited fields', () => {
    const h = harness({username: 'user', password: 'keep-me', email: 'box@example.test', timeout_seconds: 30, auth_method: 'basic', insecure_skip_verify: false, extra: 'preserved'});
    h.ctx.configureAutodiscoverFields(h.form, 'autodiscover4');
    const fields = h.fields();
    assert.equal(Object.keys(fields).length, 6);
    assert.equal(fields.autodiscover_password.type, 'password');
    assert.equal(fields.autodiscover_password.value, 'keep-me');
    assert.equal(h.group.hidden, true);
    assert.equal(fields.autodiscover_insecure_skip_verify.checked, false);
    fields.autodiscover_email.value = 'other@example.test'; fields.autodiscover_email.events.input();
    fields.autodiscover_timeout_seconds.value = '60'; fields.autodiscover_timeout_seconds.events.input();
    const body = JSON.parse(h.area.value);
    assert.equal(body.password, 'keep-me'); assert.equal(body.extra, 'preserved');
    assert.equal(body.email, 'other@example.test'); assert.equal(body.timeout_seconds, 60);
    assert.equal(h.timeout.value, '60');
    h.ctx.configureAutodiscoverFields(h.form, 'exchange4');
    assert.equal(h.panel(), null); assert.equal(h.group.hidden, false);
});

test('existing unsupported authentication is not silently downgraded', () => {
    const h = harness({auth_method: 'ntlm'});
    h.ctx.configureAutodiscoverFields(h.form, 'autodiscover');
    const field = h.fields().autodiscover_auth_method;
    assert.equal(field.value, 'ntlm');
    assert.equal(field.children.length, 2);
    assert.equal(JSON.parse(h.area.value).auth_method, 'ntlm');
});

test('other plugins keep their existing JSON editor', () => {
    const h = harness({username: 'user'});
    h.ctx.configureAutodiscoverFields(h.form, 'exchange4');
    assert.equal(h.group.hidden, false); assert.equal(h.panel(), undefined);
});

test('edit payload retains host, plugin and configured thresholds', async () => {
    const h = harness({}); let sent;
    Object.assign(h.ctx, {setLoading() {}, showToast() {}, closeDialog() {}, setTimeout() {}, apiCall: async (method, url, body) => {sent = body;}});
    vm.runInContext(source.slice(source.indexOf('async function updateActiveCheck('), source.indexOf('async function deleteActiveCheck(')), h.ctx);
    const field = value => ({value});
    const form = {querySelector() {return {};}, dataset: {hostId: '5', pluginType: 'autodiscover4', notifyDownThreshold: '5', notifyUpThreshold: '4'}, target: field('mail.test'), check_interval: field('300'), timeout: field('60'), conditions: field('AutodiscoverValid == true'), enabled: {checked: true}, config: field('{"username":"test"}')};
    await h.ctx.updateActiveCheck(20, form);
    assert.equal(sent.host_id, 5); assert.equal(sent.plugin_type, 'autodiscover4');
    assert.equal(sent.notify_down_threshold, 5); assert.equal(sent.notify_up_threshold, 4);
});
