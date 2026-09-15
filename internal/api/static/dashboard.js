(function () {
  'use strict';
  const sections = Array.from(document.querySelectorAll('[data-dashboard-section]'));
  if (!sections.length) return;
  const timeoutMs = 15000;
  const maxConcurrent = 4;
  const queue = [];
  let active = 0;
  const states = sections.map(section => ({ section, name: section.dataset.dashboardSection,
    content: section.querySelector('[data-dashboard-content]'), retry: section.querySelector('[data-dashboard-retry]'),
    status: section.querySelector('[data-dashboard-status]'),
    controller: null, queued: false, running: false, loaded: false, resume: false }));

  function message(state, text, failed) {
    const paragraph = document.createElement('p');
    paragraph.className = failed ? 'dashboard-error' : 'dashboard-loading';
    paragraph.setAttribute('role', failed ? 'alert' : 'status');
    paragraph.textContent = text;
    state.content.replaceChildren(paragraph);
  }
  function enqueue(state) {
    if (state.queued || state.running || document.hidden) return;
    state.queued = true;
    queue.push(state);
    pump();
  }
  function pump() {
    if (document.hidden) return;
    while (active < maxConcurrent && queue.length) {
      const state = queue.shift();
      state.queued = false;
      run(state);
    }
  }
  async function run(state) {
    state.running = true;
    active++;
    state.retry.hidden = true;
    state.section.setAttribute('aria-busy', 'true');
    if (state.loaded) state.status.textContent = 'Refreshing current data…';
    else message(state, 'Loading current data…', false);
    const controller = new AbortController();
    state.controller = controller;
    const timeout = window.setTimeout(() => controller.abort(), timeoutMs);
    try {
      const response = await fetch('/dashboard/sections/' + encodeURIComponent(state.name), {
        credentials: 'same-origin', cache: 'no-store', signal: controller.signal,
        headers: { 'X-Requested-With': 'XMLHttpRequest' }
      });
      if (!response.ok || response.redirected || response.headers.get('X-Vigil-Dashboard-Section') !== state.name) {
        throw new Error('Section unavailable');
      }
      const html = await response.text();
      if (controller.signal.aborted || document.hidden) throw new Error('Section interrupted');
      const parsed = new DOMParser().parseFromString(html, 'text/html');
      const fragment = parsed.querySelector('[data-dashboard-fragment="' + state.name + '"]');
      if (!fragment) throw new Error('Section missing');
      state.content.replaceChildren(fragment);
      state.loaded = true;
      state.status.textContent = 'Updated ' + new Date().toISOString().slice(11, 19) + ' UTC';
    } catch (_) {
      state.loaded = false;
      state.status.textContent = '';
      message(state, document.hidden ? 'Updates paused while this page is hidden.' : 'Current data unavailable. Retry this section.', !document.hidden);
      state.retry.hidden = false;
    } finally {
      window.clearTimeout(timeout);
      state.controller = null;
      state.running = false;
      state.section.setAttribute('aria-busy', 'false');
      active--;
      if (state.resume && !document.hidden) { state.resume = false; enqueue(state); }
      pump();
    }
  }
  states.forEach(state => state.retry.addEventListener('click', () => enqueue(state)));
  function refresh() { if (!document.hidden) states.forEach(enqueue); }
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      queue.splice(0).forEach(state => { state.queued = false; });
      states.forEach(state => {
        if (state.controller) state.controller.abort();
        state.loaded = false;
        state.status.textContent = '';
        message(state, 'Updates paused while this page is hidden.', false);
        state.retry.hidden = false;
      });
    } else { states.forEach(state => { if (state.running) state.resume = true; else enqueue(state); }); }
  });
  // Leave a paint opportunity for the page shell before starting network work.
  window.requestAnimationFrame(() => window.requestAnimationFrame(refresh));
  window.setInterval(refresh, 60000);
}());
