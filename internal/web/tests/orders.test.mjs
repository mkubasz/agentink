import test from 'node:test';
import assert from 'node:assert/strict';

import {
  ORDERS_MIGRATED_KEY,
  ORDERS_STORAGE_KEY,
  createOrdersController,
  estimateTokens,
  extractTemplateVars,
} from '../assets/app/orders.js';

function createMemoryStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem(k) {
      return map.has(k) ? map.get(k) : null;
    },
    setItem(k, v) {
      map.set(String(k), String(v));
    },
    removeItem(k) {
      map.delete(String(k));
    },
    dump() {
      return Object.fromEntries(map.entries());
    },
  };
}

class FakeClassList {
  constructor(el) {
    this._el = el;
    this._set = new Set();
  }
  _syncFromString(str) {
    this._set = new Set(String(str || '').split(/\s+/).filter(Boolean));
  }
  add(...names) {
    for (const n of names) if (n) this._set.add(n);
    this._el._className = [...this._set].join(' ');
  }
  remove(...names) {
    for (const n of names) this._set.delete(n);
    this._el._className = [...this._set].join(' ');
  }
  toggle(name, force) {
    const want = force === undefined ? !this._set.has(name) : Boolean(force);
    if (want) this._set.add(name);
    else this._set.delete(name);
    this._el._className = [...this._set].join(' ');
    return want;
  }
  contains(name) {
    return this._set.has(name);
  }
}

class FakeElement {
  constructor(tag, doc) {
    this.tagName = String(tag).toUpperCase();
    this.ownerDocument = doc;
    this.children = [];
    this.parentNode = null;
    this.attributes = new Map();
    this.dataset = {};
    this._listeners = new Map();
    this._className = '';
    this.classList = new FakeClassList(this);
    this.value = '';
    this.hidden = false;
    this.disabled = false;
    this.title = '';
    this.type = '';
    this._text = '';
    this.focused = false;
  }

  get id() {
    return this.attributes.get('id') || '';
  }
  set id(v) {
    if (v) this.attributes.set('id', String(v));
    else this.attributes.delete('id');
  }

  get className() {
    return this._className;
  }
  set className(v) {
    this._className = String(v || '');
    this.classList._syncFromString(this._className);
  }

  get textContent() {
    if (this.children.length === 0) return this._text;
    return this.children.map((c) => (typeof c === 'string' ? c : c.textContent)).join('');
  }
  set textContent(v) {
    this.children = [];
    this._text = String(v ?? '');
  }

  setAttribute(k, v) {
    const key = String(k);
    const val = String(v);
    if (key === 'class') {
      this.className = val;
      return;
    }
    this.attributes.set(key, val);
    if (key.startsWith('data-')) {
      const camel = key.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      this.dataset[camel] = val;
    }
  }

  getAttribute(k) {
    if (k === 'class') return this.className;
    return this.attributes.has(k) ? this.attributes.get(k) : null;
  }

  removeAttribute(k) {
    this.attributes.delete(k);
  }

  append(...nodes) {
    for (const node of nodes) {
      if (node == null || node === false) continue;
      if (typeof node === 'string' || typeof node === 'number') {
        this.children.push(String(node));
      } else {
        node.parentNode = this;
        this.children.push(node);
      }
    }
  }

  replaceChildren(...nodes) {
    this.children = [];
    this._text = '';
    this.append(...nodes);
  }

  addEventListener(type, fn) {
    if (!this._listeners.has(type)) this._listeners.set(type, []);
    this._listeners.get(type).push(fn);
  }

  dispatchEvent(ev) {
    const event = {
      type: ev.type,
      target: ev.target || this,
      currentTarget: this,
      defaultPrevented: false,
      propagationStopped: false,
      preventDefault() {
        this.defaultPrevented = true;
      },
      stopPropagation() {
        this.propagationStopped = true;
      },
      ...ev,
    };
    let cur = this;
    while (cur) {
      event.currentTarget = cur;
      const list = cur._listeners.get(event.type) || [];
      for (const fn of [...list]) {
        fn(event);
      }
      if (event.propagationStopped) break;
      cur = cur.parentNode;
    }
    return !event.defaultPrevented;
  }

  click() {
    if (this.disabled) return;
    this.dispatchEvent({ type: 'click', target: this });
  }

  focus() {
    this.focused = true;
    this.ownerDocument.activeElement = this;
  }

  closest(selector) {
    let cur = this;
    while (cur) {
      if (matchesSimple(cur, selector)) return cur;
      cur = cur.parentNode;
    }
    return null;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] || null;
  }

  querySelectorAll(selector) {
    const out = [];
    const walk = (node) => {
      for (const child of node.children) {
        if (typeof child === 'string') continue;
        if (matchesSelector(child, selector)) out.push(child);
        walk(child);
      }
    };
    walk(this);
    return out;
  }
}

function matchesSimple(el, part) {
  let rest = part.trim();
  if (!rest) return false;
  const tagMatch = rest.match(/^[a-zA-Z0-9_-]+/);
  if (tagMatch) {
    if (el.tagName !== tagMatch[0].toUpperCase()) return false;
    rest = rest.slice(tagMatch[0].length);
  }
  const tokens = rest.match(/#[a-zA-Z0-9_-]+|\.[a-zA-Z0-9_-]+|\[[^\]]+\]/g) || [];
  for (const tok of tokens) {
    if (tok.startsWith('#')) {
      if (el.id !== tok.slice(1)) return false;
    } else if (tok.startsWith('.')) {
      if (!el.classList.contains(tok.slice(1))) return false;
    } else if (tok.startsWith('[')) {
      const inner = tok.slice(1, -1);
      const eq = inner.indexOf('=');
      if (eq < 0) {
        if (el.getAttribute(inner) === null) return false;
      } else {
        const attr = inner.slice(0, eq).trim();
        const want = inner.slice(eq + 1).trim().replace(/^['"]|['"]$/g, '');
        if (el.getAttribute(attr) !== want) return false;
      }
    }
  }
  return true;
}

function matchesSelector(el, selector) {
  const parts = selector.trim().split(/\s+/);
  if (!matchesSimple(el, parts[parts.length - 1])) return false;
  let cur = el.parentNode;
  for (let i = parts.length - 2; i >= 0; i--) {
    let found = false;
    while (cur) {
      if (matchesSimple(cur, parts[i])) {
        found = true;
        cur = cur.parentNode;
        break;
      }
      cur = cur.parentNode;
    }
    if (!found) return false;
  }
  return true;
}

function createFakeDocument(lang = 'en') {
  const doc = {
    documentElement: { lang },
    activeElement: null,
    root: null,
    createElement(tag) {
      return new FakeElement(tag, doc);
    },
    getElementById(id) {
      return doc.root.querySelector(`#${id}`);
    },
    querySelector(sel) {
      return doc.root.querySelector(sel);
    },
    querySelectorAll(sel) {
      return doc.root.querySelectorAll(sel);
    },
  };

  function el(tag, attrs = {}, ...children) {
    const node = doc.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v == null || v === false) continue;
      if (k === 'class') node.className = v;
      else if (k === 'disabled') node.disabled = Boolean(v);
      else if (k === 'hidden') node.hidden = Boolean(v);
      else if (k === 'value') node.value = String(v);
      else if (k === 'title') node.title = String(v);
      else if (k === 'type') node.type = String(v);
      else if (k.startsWith('on') && typeof v === 'function') {
        node.addEventListener(k.slice(2).toLowerCase(), v);
      } else {
        node.setAttribute(k, v === true ? '' : String(v));
      }
    }
    for (const ch of children.flat()) {
      if (ch == null || ch === false) continue;
      node.append(ch);
    }
    return node;
  }

  doc.root = el(
    'div',
    {},
    el('span', { id: 'nav-orders-count', hidden: true }, '0'),
    el(
      'section',
      { id: 'view-orders' },
      el(
        'nav',
        { id: 'orders-area-views' },
        el(
          'button',
          { type: 'button', 'data-orders-tab': 'library', class: 'area-view-tab is-active' },
          el('span', {}, 'Library'),
          el('span', { id: 'orders-cnt-lib' }),
        ),
        el(
          'button',
          { type: 'button', 'data-orders-tab': 'pipeline', class: 'area-view-tab' },
          el('span', {}, 'Improvement Pipeline'),
          el('span', { id: 'orders-cnt-cand', hidden: true }),
        ),
        el(
          'button',
          { type: 'button', 'data-orders-tab': 'golden', class: 'area-view-tab' },
          el('span', {}, 'Golden Tests'),
          el('span', { id: 'orders-cnt-golden' }),
        ),
      ),
      el('button', { type: 'button', id: 'orders-new-btn' }, '+ New Order'),
      el(
        'div',
        { id: 'orders-workspace', class: 'orders-workspace' },
        el(
          'aside',
          { id: 'orders-list-col', class: 'orders-list-col' },
          el(
            'div',
            { class: 'runs-panel-head' },
            el('span', { class: 'runs-panel-title' }, 'Collection'),
            el('span', { id: 'orders-list-meta' }),
            el('button', { type: 'button', id: 'orders-panel-toggle', 'aria-expanded': 'true' }, '‹'),
          ),
          el(
            'div',
            { class: 'runs-panel-body' },
            el('input', { type: 'search', id: 'orders-search' }),
            el('div', { id: 'orders-list', class: 'orders-list', role: 'list' }),
          ),
        ),
        el('div', { id: 'orders-detail-col', class: 'orders-detail-col' }),
      ),
    ),
  );

  return { doc, el };
}

function makeOrder(overrides = {}) {
  return {
    id: 'ord-spec-architect',
    name: 'Spec Architect Brief',
    role: 'Architect',
    tags: ['spec-flow', 'adr'],
    version: 'v3',
    score: 91,
    pass_rate: '1/2',
    model: 'claude-sonnet-4',
    prompt: 'You are the Spec Architect for {{project}}.',
    rubric: [
      { name: 'Cites exact file:line paths', weight: 50 },
      { name: 'Lists verification gates', weight: 50 },
    ],
    history: [{ ver: 'v3', score: 91, note: 'Initial', at: '2026-12-18T10:00:00Z' }],
    pipeline: {
      stage: 4,
      candidate_ver: 'v4-rc1',
      candidate_score: 96,
      candidate_pass_rate: '2/2',
      rationale: 'Added explicit trade-off table guardrail.',
      candidate_prompt: 'You are the Spec Architect for {{project}}.\nAlways include a 2-column trade-off table.',
      last_run_mode: 'ai',
      last_run_provider: 'claude-cli',
      last_run_model: 'haiku',
      last_run_at: '2026-12-18T11:00:00Z',
      fallback_reason: '',
      feedback_log: [],
    },
    golden_tests: [
      {
        id: 'gt-1',
        input: 'Draft ADR for sync',
        expected: 'Includes trade-off table',
        prod_status: 'PASS',
        cand_status: 'PASS',
      },
      {
        id: 'gt-2',
        input: 'Ambiguous ask',
        expected: 'Asks clarifying question',
        prod_status: 'FAIL',
        cand_status: 'PASS',
      },
    ],
    created_at: '2026-12-18T10:00:00Z',
    updated_at: '2026-12-18T11:00:00Z',
    ...overrides,
  };
}

function setupEnv({ lang = 'en', storageInitial = {}, apiFetch, debounceMs = 15 } = {}) {
  const { doc, el } = createFakeDocument(lang);
  const prevDocument = globalThis.document;
  globalThis.document = doc;
  const storage = createMemoryStorage(storageInitial);
  const banners = [];
  const ctrl = createOrdersController({
    el,
    apiFetch,
    storage,
    debounceMs,
    showBanner: (msg, kind = 'info') => banners.push({ msg, kind }),
    copyText: () => {},
    getMissions: () => [],
    getPendingInbox: () => [],
  });
  ctrl.bindEvents();
  const cleanup = () => {
    globalThis.document = prevDocument;
  };
  return { doc, el, storage, banners, ctrl, cleanup };
}

test('orders helpers: extractTemplateVars and estimateTokens', () => {
  assert.deepEqual(extractTemplateVars('Use {{project}} and {{ spec_id }} with {{project}}'), ['project', 'spec_id']);
  assert.equal(estimateTokens(''), 0);
  assert.equal(estimateTokens('12345678'), 2);
});

test('orders UI: desktop default-open ignores legacy collapsed localStorage and never persists collapsed', async () => {
  const ord = makeOrder();
  const env = setupEnv({
    storageInitial: {
      'agentink-orders-collapsed:v1': '1',
      [ORDERS_MIGRATED_KEY]: '1',
    },
    apiFetch: async (path) => {
      assert.equal(path, '/v1/orders');
      return { initialized: true, orders: [ord] };
    },
  });
  try {
    await env.ctrl.load();
    const ws = env.doc.getElementById('orders-workspace');
    const toggle = env.doc.getElementById('orders-panel-toggle');
    const head = env.doc.querySelector('#orders-list-col .runs-panel-head');

    assert.equal(ws.classList.contains('is-runs-collapsed'), false);
    assert.equal(toggle.getAttribute('aria-expanded'), 'true');

    toggle.click();
    assert.equal(ws.classList.contains('is-runs-collapsed'), true);
    assert.equal(toggle.getAttribute('aria-expanded'), 'false');
    // Must not write collapsed preference back to localStorage.
    assert.equal(env.storage.getItem('agentink-orders-collapsed:v1'), '1');

    // Clicking panel header while collapsed expands sidebar.
    head.click();
    assert.equal(ws.classList.contains('is-runs-collapsed'), false);
  } finally {
    env.cleanup();
  }
});

test('orders migration Case A: imports legacy localStorage, sets marker ONLY after 2xx, and warns on skipped entries', async () => {
  const calls = [];
  let failImport = true;
  const legacyOrders = [
    {
      id: 'ord-spec-architect',
      name: 'Edited Architect',
      role: 'Architect',
      passRate: '2/2',
      prompt: 'Custom {{project}}',
      rubric: ['Cites files'],
      goldenTests: [{ id: 'gt-1', input: 'i', expected: 'e', prodStatus: 'PASS', candStatus: 'PASS' }],
    },
    { id: '', name: '' },
  ];

  const env = setupEnv({
    storageInitial: { [ORDERS_STORAGE_KEY]: JSON.stringify(legacyOrders) },
    apiFetch: async (path, opts = {}) => {
      calls.push({ path, opts });
      if (path === '/v1/orders') return { initialized: false, orders: [] };
      if (path === '/v1/orders/import') {
        assert.equal(opts.method, 'POST');
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const body = JSON.parse(opts.body);
        assert.equal(body.seed_defaults, false);
        assert.deepEqual(body.orders, legacyOrders);
        if (failImport) {
          const err = new Error('temporary backend error');
          err.status = 500;
          throw err;
        }
        return {
          imported: 1,
          skipped: [{ index: 1, id: '', reason: 'missing name' }],
          seeded: false,
          initialized: true,
          orders: [makeOrder({ name: 'Edited Architect' })],
        };
      }
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    // First load fails on import -> marker MUST NOT be set; retry banner shown.
    await env.ctrl.load();
    assert.equal(env.storage.getItem(ORDERS_MIGRATED_KEY), null);
    assert.ok(env.doc.getElementById('orders-error-banner'));
    assert.ok(env.doc.getElementById('orders-retry-btn'));

    // Retry succeeds -> marker set to '1' and skipped warning shown.
    failImport = false;
    await env.ctrl.load();
    assert.equal(env.storage.getItem(ORDERS_MIGRATED_KEY), '1');
    assert.equal(env.doc.getElementById('orders-error-banner'), null);
    assert.ok(env.doc.getElementById('orders-migration-banner'));
    assert.match(env.doc.getElementById('orders-migration-banner').textContent, /1/);
    assert.equal(env.doc.getElementById('nav-orders-count').textContent, '1');
    assert.equal(env.doc.getElementById('nav-orders-count').hidden, false);
  } finally {
    env.cleanup();
  }
});

test('orders migration Case B & C: seeds defaults when fresh, never resurrects deleted orders when initialized', async () => {
  const callsB = [];
  const envB = setupEnv({
    apiFetch: async (path, opts = {}) => {
      callsB.push({ path, opts });
      if (path === '/v1/orders') return { initialized: false, orders: [] };
      if (path === '/v1/orders/import') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const body = JSON.parse(opts.body);
        assert.deepEqual(body, { orders: [], seed_defaults: true });
        return { imported: 0, skipped: [], seeded: true, initialized: true, orders: [makeOrder()] };
      }
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await envB.ctrl.load();
    assert.equal(envB.storage.getItem(ORDERS_MIGRATED_KEY), '1');
    assert.equal(callsB.length, 2);
  } finally {
    envB.cleanup();
  }

  // Case C: initialized === true and orders === [] -> no import, no resurrection.
  const callsC = [];
  const envC = setupEnv({
    apiFetch: async (path, opts = {}) => {
      callsC.push({ path, opts });
      if (path === '/v1/orders') return { initialized: true, orders: [] };
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await envC.ctrl.load();
    assert.equal(callsC.length, 1);
    assert.equal(envC.storage.getItem(ORDERS_MIGRATED_KEY), '1');
    assert.equal(envC.doc.getElementById('nav-orders-count').hidden, true);
  } finally {
    envC.cleanup();
  }
});

test('orders load(): dedupes concurrent boot + SSE calls behind single loadPromise', async () => {
  let getCount = 0;
  let importCount = 0;
  const env = setupEnv({
    apiFetch: async (path) => {
      await new Promise((r) => setTimeout(r, 15));
      if (path === '/v1/orders') {
        getCount++;
        return { initialized: false, orders: [] };
      }
      if (path === '/v1/orders/import') {
        importCount++;
        return { imported: 0, skipped: [], seeded: true, initialized: true, orders: [makeOrder()] };
      }
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await Promise.all([env.ctrl.load(), env.ctrl.load(), env.ctrl.load()]);
    assert.equal(getCount, 1);
    assert.equal(importCount, 1);
    assert.equal(env.ctrl.isLoaded(), true);
  } finally {
    env.cleanup();
  }
});

test('orders load(): unreachable backend shows non-destructive retry banner and preserves memory state', async () => {
  let fail = false;
  const ord = makeOrder();
  const env = setupEnv({
    storageInitial: {
      [ORDERS_STORAGE_KEY]: JSON.stringify([{ id: 'local-only', name: 'Local Only' }]),
    },
    apiFetch: async (path) => {
      if (fail) throw new Error('ECONNREFUSED');
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path === '/v1/orders/import') return { imported: 0, skipped: [], seeded: false, initialized: true, orders: [ord] };
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    // Fail initially: must NOT fall back to localStorage or mark migrated.
    fail = true;
    await env.ctrl.load();
    assert.equal(env.storage.getItem(ORDERS_MIGRATED_KEY), null);
    assert.equal(env.doc.querySelectorAll('button.order-list-item').length, 0);
    assert.ok(env.doc.getElementById('orders-error-banner'));
    const retryBtn = env.doc.getElementById('orders-retry-btn');
    assert.ok(retryBtn);

    // Retry succeeds.
    fail = false;
    retryBtn.click();
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(env.doc.getElementById('orders-error-banner'), null);
    assert.equal(env.doc.querySelectorAll('button.order-list-item').length, 1);

    // Subsequent disconnect preserves in-memory order below error banner.
    fail = true;
    await env.ctrl.load();
    assert.ok(env.doc.getElementById('orders-error-banner'));
    assert.equal(env.doc.querySelectorAll('button.order-list-item').length, 1);
  } finally {
    env.cleanup();
  }
});

test('orders debounced save: serializes PUTs, never overwrites newer keystrokes, and flushes on blur', async () => {
  const ord = makeOrder();
  const putPayloads = [];
  let inFlightCount = 0;
  let maxConcurrentPuts = 0;
  let resolveFirstPut;

  const env = setupEnv({
    debounceMs: 20,
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path === `/v1/orders/${ord.id}` && opts.method === 'PUT') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const body = JSON.parse(opts.body);
        putPayloads.push(body);
        inFlightCount++;
        maxConcurrentPuts = Math.max(maxConcurrentPuts, inFlightCount);
        if (putPayloads.length === 1) {
          await new Promise((r) => {
            resolveFirstPut = r;
          });
        }
        inFlightCount--;
        return { order: makeOrder({ prompt: body.prompt }) };
      }
      throw new Error(`unexpected ${opts.method || 'GET'} ${path}`);
    },
  });
  try {
    await env.ctrl.load();
    const editor = env.doc.getElementById('order-prompt-editor');
    assert.ok(editor);

    // Rapid edits coalesce before first PUT.
    editor.value = 'Draft 1';
    editor.dispatchEvent({ type: 'input' });
    editor.value = 'Draft 2';
    editor.dispatchEvent({ type: 'input' });
    assert.equal(env.ctrl.isDirty(), true);

    // Wait for debounce to fire first PUT.
    await new Promise((r) => setTimeout(r, 35));
    assert.equal(putPayloads.length, 1);
    assert.deepEqual(putPayloads[0], { prompt: 'Draft 2' });

    // Edit AGAIN while first PUT is still in flight.
    editor.value = 'Draft 3 newer';
    editor.dispatchEvent({ type: 'input' });
    editor.value = 'Draft 4 newest';
    editor.dispatchEvent({ type: 'input' });

    // Release first PUT -> must NOT clobber 'Draft 4 newest', and must queue ONE trailing PUT.
    resolveFirstPut();
    await new Promise((r) => setTimeout(r, 50));

    assert.equal(maxConcurrentPuts, 1);
    assert.equal(putPayloads.length, 2);
    assert.deepEqual(putPayloads[1], { prompt: 'Draft 4 newest' });
    assert.equal(editor.value, 'Draft 4 newest');
    assert.equal(env.ctrl.isDirty(), false);

    // Blur flushes immediately without waiting for debounce.
    editor.value = 'Draft 5 blur';
    editor.dispatchEvent({ type: 'input' });
    editor.dispatchEvent({ type: 'blur' });
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(putPayloads.length, 3);
    assert.deepEqual(putPayloads[2], { prompt: 'Draft 5 blur' });
  } finally {
    env.cleanup();
  }
});

test('orders pipeline: Run Improvement Cycle flushes prompt, uses 120s timeout, labels AI vs heuristic, handles 409/429', async () => {
  let ord = makeOrder({
    pipeline: {
      stage: 1,
      candidate_ver: 'v4-rc1',
      candidate_score: 91,
      candidate_pass_rate: '1/2',
      rationale: '',
      candidate_prompt: 'You are the Spec Architect for {{project}}.',
      last_run_mode: '',
      last_run_provider: '',
      last_run_model: '',
      last_run_at: '',
      fallback_reason: '',
      feedback_log: [],
    },
  });
  const calls = [];
  let nextRunOutcome = 'heuristic';

  const env = setupEnv({
    debounceMs: 200,
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      calls.push({ path, opts });
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path === `/v1/orders/${ord.id}` && opts.method === 'PUT') {
        const body = JSON.parse(opts.body);
        ord = { ...ord, ...body };
        return { order: ord };
      }
      if (path === `/v1/orders/${ord.id}/run` && opts.method === 'POST') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        assert.equal(opts.timeoutMs, 120_000);
        assert.deepEqual(JSON.parse(opts.body), { mode: 'auto' });
        if (nextRunOutcome === '409') {
          const e = new Error('orders: improvement run already in progress');
          e.status = 409;
          throw e;
        }
        if (nextRunOutcome === '429') {
          const e = new Error('orders: too many concurrent improvement runs');
          e.status = 429;
          throw e;
        }
        if (nextRunOutcome === 'heuristic') {
          ord = makeOrder({
            prompt: ord.prompt,
            pipeline: {
              ...ord.pipeline,
              stage: 4,
              candidate_ver: 'v4-rc1',
              candidate_score: 95,
              candidate_pass_rate: '2/2',
              candidate_prompt: `${ord.prompt}\n- Rubric guardrail`,
              rationale: 'Offline heuristic refined guardrails.',
              last_run_mode: 'heuristic',
              last_run_provider: '',
              last_run_model: '',
              fallback_reason: 'no AI provider configured\u202e',
            },
          });
          return {
            order: ord,
            run: { mode: 'heuristic', fallback_used: true, fallback_reason: 'no AI provider configured\u202e', duration_ms: 8 },
          };
        }
        ord = makeOrder({
          prompt: ord.prompt,
          pipeline: {
            ...ord.pipeline,
            stage: 4,
            candidate_ver: 'v4-rc2',
            candidate_score: 98,
            candidate_pass_rate: '2/2',
            candidate_prompt: `${ord.prompt}\n- AI refined guardrail`,
            rationale: 'AI evaluator tightened constraints.',
            last_run_mode: 'ai',
            last_run_provider: 'claude-cli',
            last_run_model: 'haiku',
            fallback_reason: '',
          },
        });
        return {
          order: ord,
          run: { mode: 'ai', provider_id: 'claude-cli', model: 'haiku', fallback_used: false, duration_ms: 420 },
        };
      }
      if (path === `/v1/orders/${ord.id}/decision` && opts.method === 'POST') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const body = JSON.parse(opts.body);
        if (body.action === 'promote') {
          ord = makeOrder({
            version: 'v4',
            score: ord.pipeline.candidate_score,
            prompt: ord.pipeline.candidate_prompt,
            pipeline: { ...ord.pipeline, stage: 1, candidate_ver: 'v5-rc1', candidate_prompt: ord.pipeline.candidate_prompt },
          });
        } else {
          ord = makeOrder({
            pipeline: {
              ...ord.pipeline,
              stage: 2,
              feedback_log: [{ text: body.feedback, at: '2026-12-18T12:00:00Z' }],
            },
          });
        }
        return { order: ord };
      }
      throw new Error(`unexpected ${opts.method || 'GET'} ${path}`);
    },
  });
  try {
    await env.ctrl.load();

    // Dirty edit before switching to pipeline and running -> must flush PUT before POST /run.
    const editor = env.doc.getElementById('order-prompt-editor');
    editor.value = 'Edited before run {{project}}';
    editor.dispatchEvent({ type: 'input' });

    env.doc.querySelector('[data-orders-tab="pipeline"]').click();
    await new Promise((r) => setTimeout(r, 15));

    const runBtn = env.doc.getElementById('order-run-cycle-btn');
    assert.ok(runBtn);
    runBtn.click();
    await new Promise((r) => setTimeout(r, 20));

    const putIdx = calls.findIndex((c) => c.opts?.method === 'PUT');
    const runIdx = calls.findIndex((c) => c.path.endsWith('/run'));
    assert.ok(putIdx >= 0 && runIdx > putIdx, 'dirty prompt PUT must flush before POST /run');

    // Offline heuristic badge + fallback reason rendered clearly.
    const modeChip = env.doc.querySelector('[data-run-mode="heuristic"]');
    assert.ok(modeChip);
    for (const text of [env.doc.getElementById('orders-detail-col').textContent, env.banners.at(-1).msg]) assert.match(text, /no AI provider configured‹U\+202E›/);

    // Re-run in AI mode.
    nextRunOutcome = 'ai';
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 20));
    const aiChip = env.doc.querySelector('[data-run-mode="ai"]');
    assert.ok(aiChip);
    assert.match(aiChip.textContent, /claude-cli\/haiku/);

    // Handle 409 Conflict cleanly.
    nextRunOutcome = '409';
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 20));
    assert.ok(env.doc.getElementById('order-run-error'));
    assert.equal(env.doc.getElementById('order-run-cycle-btn').disabled, false);

    // Handle 429 Too Many Requests cleanly.
    nextRunOutcome = '429';
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 20));
    assert.ok(env.doc.getElementById('order-run-error'));

    // Reject with feedback calls POST /decision.
    env.doc.getElementById('order-reject-toggle-btn').click();
    const fbInput = env.doc.getElementById('order-reject-feedback');
    fbInput.value = 'Keep under 10 lines';
    env.doc.getElementById('order-reject-confirm-btn').click();
    await new Promise((r) => setTimeout(r, 20));
    assert.ok(calls.some((c) => c.path.endsWith('/decision') && JSON.parse(c.opts.body).action === 'reject'));

    // Run again to reach stage 4, then Promote to Production.
    nextRunOutcome = 'ai';
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(env.doc.getElementById('nav-orders-count').textContent, '1');

    env.doc.getElementById('order-promote-btn').click();
    await new Promise((r) => setTimeout(r, 20));
    assert.ok(calls.some((c) => c.path.endsWith('/decision') && JSON.parse(c.opts.body).action === 'promote'));
    assert.equal(env.doc.getElementById('nav-orders-count').hidden, true);
  } finally {
    env.cleanup();
  }
});

test('orders CRUD: create, edit metadata/rubric, two-click delete Order & last Golden Test, and Spotlight selectOrder', async () => {
  let storeOrders = [
    makeOrder({
      id: 'ord-one',
      name: 'First Order',
      golden_tests: [
        { id: 'gt-only', input: 'Test input', expected: 'Test expected', prod_status: 'PASS', cand_status: 'PASS' },
      ],
    }),
  ];
  const calls = [];

  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      calls.push({ path, opts });
      if (path === '/v1/orders' && !opts.method) return { initialized: true, orders: storeOrders };
      if (path === '/v1/orders' && opts.method === 'POST') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const body = JSON.parse(opts.body);
        const created = makeOrder({
          id: 'ord-created',
          name: body.name,
          role: body.role || 'Custom',
          model: body.model || 'claude-sonnet-4',
          tags: body.tags || [],
          prompt: body.prompt,
          rubric: body.rubric || [],
          golden_tests: [],
        });
        storeOrders = [created, ...storeOrders];
        return { order: created };
      }
      if (path.startsWith('/v1/orders/') && opts.method === 'PUT') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const id = path.slice('/v1/orders/'.length);
        const patch = JSON.parse(opts.body);
        storeOrders = storeOrders.map((o) => (o.id === id ? { ...o, ...patch } : o));
        return { order: storeOrders.find((o) => o.id === id) };
      }
      if (path.startsWith('/v1/orders/') && opts.method === 'DELETE') {
        assert.equal(opts.headers?.['Content-Type'], 'application/json');
        const id = path.slice('/v1/orders/'.length);
        storeOrders = storeOrders.filter((o) => o.id !== id);
        return { deleted: id };
      }
      throw new Error(`unexpected ${opts.method || 'GET'} ${path}`);
    },
  });
  try {
    await env.ctrl.load();

    // Spotlight data-order-id + selectOrder clears search and expands sidebar.
    env.ctrl.setCollapsed(true);
    const search = env.doc.getElementById('orders-search');
    search.value = 'nomatch';
    search.dispatchEvent({ type: 'input' });
    assert.equal(env.ctrl.selectOrder('nonexistent'), false);
    assert.equal(env.ctrl.selectOrder('ord-one'), true);
    assert.equal(search.value, '');
    assert.equal(env.doc.getElementById('orders-workspace').classList.contains('is-runs-collapsed'), false);
    assert.ok(env.doc.querySelector('button.order-list-item[data-order-id="ord-one"]'));

    // Edit metadata & rubric via inline form.
    env.doc.getElementById('order-edit-meta-btn').click();
    env.doc.getElementById('order-meta-name').value = 'Renamed Architect';
    env.doc.getElementById('order-meta-role').value = 'Lead Architect';
    env.doc.getElementById('order-meta-model').value = 'claude-opus-4-6';
    env.doc.getElementById('order-meta-tags').value = 'adr, architecture, adr';
    env.doc.getElementById('order-rubric-add-btn').click();
    const rubricInputs = env.doc.querySelectorAll('.order-rubric-name-input');
    const weightInputs = env.doc.querySelectorAll('.order-rubric-weight-input');
    rubricInputs[rubricInputs.length - 1].value = 'Checks rollback cost';
    weightInputs[weightInputs.length - 1].value = '25';
    env.doc.getElementById('order-meta-form').dispatchEvent({ type: 'submit' });
    await new Promise((r) => setTimeout(r, 15));

    const metaPut = calls.find((c) => c.opts?.method === 'PUT' && c.path === '/v1/orders/ord-one');
    assert.ok(metaPut);
    const metaBody = JSON.parse(metaPut.opts.body);
    assert.equal(metaBody.name, 'Renamed Architect');
    assert.deepEqual(metaBody.tags, ['adr', 'architecture']);
    assert.equal(metaBody.rubric.length, 3);
    assert.deepEqual(metaBody.rubric[2], { name: 'Checks rollback cost', weight: 25 });

    // Golden Tests: two-click delete of the LAST test sends golden_tests: [].
    env.doc.querySelector('[data-orders-tab="golden"]').click();
    env.doc.querySelector('[data-delete-test-id="gt-only"]').click();
    // First click must NOT issue PUT yet.
    assert.equal(calls.filter((c) => c.opts?.method === 'PUT' && 'golden_tests' in JSON.parse(c.opts.body)).length, 0);
    env.doc.querySelector('[data-confirm-delete-test-id="gt-only"]').click();
    await new Promise((r) => setTimeout(r, 15));
    const gtPut = calls.find((c) => c.opts?.method === 'PUT' && 'golden_tests' in JSON.parse(c.opts.body));
    assert.ok(gtPut);
    assert.deepEqual(JSON.parse(gtPut.opts.body).golden_tests, []);

    // + New Order creates via POST /v1/orders and selects created order.
    env.doc.querySelector('[data-orders-tab="library"]').click();
    env.doc.getElementById('orders-new-btn').click();
    await new Promise((r) => setTimeout(r, 15));
    assert.ok(calls.some((c) => c.path === '/v1/orders' && c.opts?.method === 'POST'));
    assert.ok(env.doc.querySelector('button.order-list-item.is-selected[data-order-id="ord-created"]'));

    // Safe two-click Delete Order sends DELETE with Content-Type: application/json.
    env.doc.getElementById('order-delete-btn').click();
    assert.equal(calls.filter((c) => c.opts?.method === 'DELETE').length, 0);
    env.doc.getElementById('order-delete-confirm-btn').click();
    await new Promise((r) => setTimeout(r, 15));
    const delCall = calls.find((c) => c.opts?.method === 'DELETE' && c.path === '/v1/orders/ord-created');
    assert.ok(delCall);
    assert.equal(delCall.opts.headers?.['Content-Type'], 'application/json');
    assert.equal(env.doc.querySelector('button.order-list-item[data-order-id="ord-created"]'), null);
  } finally {
    env.cleanup();
  }
});

test('orders migration: initialized backend + unmigrated localStorage imports with seed_defaults:false, and Case D corrupt JSON warns safely', async () => {
  const calls1 = [];
  const localCustom = { id: 'ord-local', name: 'Local Custom', prompt: 'Hi' };
  const env1 = setupEnv({
    storageInitial: { [ORDERS_STORAGE_KEY]: JSON.stringify([localCustom]) },
    apiFetch: async (path, opts = {}) => {
      calls1.push({ path, opts });
      if (path === '/v1/orders') return { initialized: true, orders: [makeOrder()] };
      if (path === '/v1/orders/import') {
        assert.deepEqual(JSON.parse(opts.body), { orders: [localCustom], seed_defaults: false });
        return {
          imported: 1,
          skipped: [],
          seeded: false,
          initialized: true,
          orders: [makeOrder(), makeOrder({ id: 'ord-local', name: 'Local Custom' })],
        };
      }
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await env1.ctrl.load();
    assert.equal(env1.storage.getItem(ORDERS_MIGRATED_KEY), '1');
    assert.equal(calls1.filter((c) => c.path === '/v1/orders/import').length, 1);
  } finally {
    env1.cleanup();
  }

  // Case D: corrupt JSON warns non-destructively and seeds fresh uninitialized backend.
  const calls2 = [];
  const env2 = setupEnv({
    storageInitial: { [ORDERS_STORAGE_KEY]: '{not valid json' },
    apiFetch: async (path, opts = {}) => {
      calls2.push({ path, opts });
      if (path === '/v1/orders') return { initialized: false, orders: [] };
      if (path === '/v1/orders/import') {
        assert.deepEqual(JSON.parse(opts.body), { orders: [], seed_defaults: true });
        return { imported: 0, skipped: [], seeded: true, initialized: true, orders: [makeOrder()] };
      }
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await env2.ctrl.load();
    assert.equal(env2.storage.getItem(ORDERS_MIGRATED_KEY), '1');
    assert.ok(env2.doc.getElementById('orders-migration-banner'));
    assert.equal(env2.doc.querySelectorAll('button.order-list-item').length, 1);
  } finally {
    env2.cleanup();
  }
});

test('orders SSE refresh: background load() while isDirty() preserves unsaved prompt text and editor instance', async () => {
  const ord = makeOrder({ prompt: 'Server v1' });
  let serverPrompt = 'Server v1';
  const env = setupEnv({
    debounceMs: 500,
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      if (path === '/v1/orders') return { initialized: true, orders: [makeOrder({ prompt: serverPrompt })] };
      if (opts.method === 'PUT') return { order: makeOrder({ prompt: JSON.parse(opts.body).prompt }) };
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await env.ctrl.load();
    const editor = env.doc.getElementById('order-prompt-editor');
    editor.value = 'Local unsaved typing';
    editor.dispatchEvent({ type: 'input' });
    assert.equal(env.ctrl.isDirty(), true);

    // Background SSE OrdersUpdated fires load() with older server prompt.
    serverPrompt = 'Server v2 from other tab';
    await env.ctrl.load();

    // Must keep the exact textarea element and unsaved user text intact.
    assert.equal(env.doc.getElementById('order-prompt-editor'), editor);
    assert.equal(editor.value, 'Local unsaved typing');

    await env.ctrl.flushPendingSave();
    assert.equal(env.ctrl.isDirty(), false);
  } finally {
    env.cleanup();
  }
});

test('orders pipeline 504 timeout and + Golden Test form persistence', async () => {
  let ord = makeOrder({ golden_tests: [] });
  const calls = [];
  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      calls.push({ path, opts });
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path.endsWith('/run')) {
        const e = new Error('orders: improvement run timed out');
        e.status = 504;
        throw e;
      }
      if (opts.method === 'PUT') {
        const body = JSON.parse(opts.body);
        ord = { ...ord, ...body };
        return { order: ord };
      }
      throw new Error(`unexpected ${path}`);
    },
  });
  try {
    await env.ctrl.load();

    // 504 timeout on Run Improvement Cycle exits busy state cleanly.
    env.doc.querySelector('[data-orders-tab="pipeline"]').click();
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 15));
    assert.ok(env.doc.getElementById('order-run-error'));
    assert.match(env.doc.getElementById('order-run-error').textContent, /timed out/i);
    assert.equal(env.doc.getElementById('order-run-cycle-btn').disabled, false);

    // + Golden Test form persists via PUT /v1/orders/{id}.
    env.doc.querySelector('[data-orders-tab="golden"]').click();
    env.doc.getElementById('order-add-test-toggle-btn').click();
    env.doc.getElementById('order-test-input').value = 'Missing rollback section';
    env.doc.getElementById('order-test-expected').value = 'Flags missing rollback cost';
    env.doc.getElementById('order-add-test-form').dispatchEvent({ type: 'submit' });
    await new Promise((r) => setTimeout(r, 15));

    const putCall = calls.find((c) => c.opts?.method === 'PUT');
    assert.ok(putCall);
    assert.equal(putCall.opts.headers?.['Content-Type'], 'application/json');
    const body = JSON.parse(putCall.opts.body);
    assert.equal(body.golden_tests.length, 1);
    assert.equal(body.golden_tests[0].input, 'Missing rollback section');
    assert.equal(body.golden_tests[0].expected, 'Flags missing rollback cost');
  } finally {
    env.cleanup();
  }
});

test('orders concurrency: typing in #order-prompt-editor while /run or reject is in flight is never clobbered', async () => {
  const initialPrompt = 'Initial production prompt {{project}}';
  const ord = makeOrder({ prompt: initialPrompt });
  let resolveRun;
  let resolveReject;
  const putPrompts = [];

  const env = setupEnv({
    debounceMs: 500,
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path === `/v1/orders/${ord.id}/run` && opts.method === 'POST') {
        await new Promise((r) => {
          resolveRun = r;
        });
        return {
          order: makeOrder({
            prompt: initialPrompt,
            pipeline: {
              ...ord.pipeline,
              stage: 4,
              candidate_ver: 'v4-rc2',
              candidate_score: 97,
              candidate_pass_rate: '2/2',
              last_run_mode: 'ai',
            },
          }),
          run: { mode: 'ai', provider_id: 'claude-cli', model: 'haiku', fallback_used: false, duration_ms: 120 },
        };
      }
      if (path === `/v1/orders/${ord.id}/decision` && opts.method === 'POST') {
        await new Promise((r) => {
          resolveReject = r;
        });
        return {
          order: makeOrder({
            prompt: initialPrompt,
            pipeline: {
              ...ord.pipeline,
              stage: 2,
              feedback_log: [{ text: 'Too verbose', at: '2026-12-18T12:30:00Z' }],
            },
          }),
        };
      }
      if (path === `/v1/orders/${ord.id}` && opts.method === 'PUT') {
        const body = JSON.parse(opts.body);
        putPrompts.push(body.prompt);
        return { order: makeOrder({ prompt: body.prompt }) };
      }
      throw new Error(`unexpected ${opts.method || 'GET'} ${path}`);
    },
  });
  try {
    await env.ctrl.load();

    // Start POST /v1/orders/{id}/run from Pipeline tab.
    env.doc.querySelector('[data-orders-tab="pipeline"]').click();
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(typeof resolveRun, 'function', '/run request must be in flight');

    // Switch back to Library tab and type into #order-prompt-editor while /run is in flight.
    env.doc.querySelector('[data-orders-tab="library"]').click();
    const editor = env.doc.getElementById('order-prompt-editor');
    assert.ok(editor);
    editor.value = 'Typed while /run is in flight';
    editor.dispatchEvent({ type: 'input' });
    assert.equal(env.ctrl.isDirty(), true);

    // Resolve /run with the stale pre-edit prompt -> editor and in-memory prompt MUST be preserved.
    resolveRun();
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(env.doc.getElementById('order-prompt-editor'), editor);
    assert.equal(editor.value, 'Typed while /run is in flight');
    assert.equal(env.ctrl.isDirty(), true);

    // Re-rendering Library tab must also show the typed prompt (not the stale /run prompt).
    env.ctrl.render();
    assert.equal(env.doc.getElementById('order-prompt-editor').value, 'Typed while /run is in flight');

    // Flush before starting reject so we can test concurrent typing during reject independently.
    await env.ctrl.flushPendingSave();
    assert.deepEqual(putPrompts, ['Typed while /run is in flight']);

    // Start reject decision while on Pipeline tab.
    env.doc.querySelector('[data-orders-tab="pipeline"]').click();
    env.doc.getElementById('order-reject-toggle-btn').click();
    env.doc.getElementById('order-reject-feedback').value = 'Too verbose';
    env.doc.getElementById('order-reject-confirm-btn').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(typeof resolveReject, 'function', '/decision reject request must be in flight');

    // Switch to Library tab and type while reject is in flight.
    env.doc.querySelector('[data-orders-tab="library"]').click();
    const editor2 = env.doc.getElementById('order-prompt-editor');
    editor2.value = 'Typed while reject is in flight';
    editor2.dispatchEvent({ type: 'input' });

    // Resolve reject with stale pre-edit prompt -> typed prompt MUST be preserved.
    resolveReject();
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(env.doc.getElementById('order-prompt-editor'), editor2);
    assert.equal(editor2.value, 'Typed while reject is in flight');
    env.ctrl.render();
    assert.equal(env.doc.getElementById('order-prompt-editor').value, 'Typed while reject is in flight');

    await env.ctrl.flushPendingSave();
    assert.deepEqual(putPrompts, ['Typed while /run is in flight', 'Typed while reject is in flight']);
  } finally {
    env.cleanup();
  }
});


test('orders AI settings: owner picks agent + model, run sends them, choice persists', async () => {
  let ord = makeOrder();
  const runBodies = [];
  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path === '/v1/steward/config') {
        return {
          active_provider: 'agy-cli',
          providers: [
            { id: 'claude-cli', label: 'Claude Code CLI', model: 'sonnet', models: ['opus', 'sonnet', 'haiku'], enabled: true, available: true },
            { id: 'agy-cli', label: 'Antigravity CLI', model: 'gemini-4-neon-high', enabled: true, available: true },
            { id: 'off', label: 'Disabled', model: 'x', enabled: false, available: true },
          ],
        };
      }
      if (path === `/v1/orders/${ord.id}/run` && opts.method === 'POST') {
        runBodies.push(JSON.parse(opts.body));
        return { order: ord, run: { mode: 'ai', provider_id: 'claude-cli', model: 'opus', duration_ms: 5 } };
      }
      throw new Error(`unexpected ${opts.method || 'GET'} ${path}`);
    },
  });
  env.doc.root.append(env.el('div', { id: 'orders-ai-settings', hidden: true }));
  try {
    await env.ctrl.load();
    await new Promise((r) => setTimeout(r, 5));

    const host = env.doc.getElementById('orders-ai-settings');
    assert.equal(host.hidden, false);
    let providerSel = env.doc.getElementById('orders-ai-provider');
    const optionValues = providerSel.children.map((o) => o.value);
    assert.deepEqual(optionValues, ['', 'claude-cli', 'agy-cli'], 'only enabled providers, server default first');
    assert.equal(env.doc.getElementById('orders-ai-model').disabled, true, 'model needs an explicit agent');

    providerSel.value = 'claude-cli';
    providerSel.dispatchEvent({ type: 'change' });
    const modelSel = env.doc.getElementById('orders-ai-model');
    assert.equal(modelSel.disabled, false);
    assert.deepEqual(modelSel.children.map((o) => o.value), ['', 'sonnet', 'opus', 'haiku']);
    modelSel.value = 'opus';
    modelSel.dispatchEvent({ type: 'change' });

    assert.deepEqual(JSON.parse(env.storage.getItem('agentink-orders-ai:v1')), { provider_id: 'claude-cli', model: 'opus' });

    env.doc.querySelector('[data-orders-tab="pipeline"]').click();
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.deepEqual(runBodies, [{ mode: 'auto', provider_id: 'claude-cli', model: 'opus' }]);

    // Back to the server default: no overrides are sent.
    providerSel = env.doc.getElementById('orders-ai-provider');
    providerSel.value = '';
    providerSel.dispatchEvent({ type: 'change' });
    env.doc.getElementById('order-run-cycle-btn').click();
    await new Promise((r) => setTimeout(r, 10));
    assert.deepEqual(runBodies[1], { mode: 'auto' });
  } finally {
    env.cleanup();
  }
});

test('orders model chip: click to change the model, keep an open list during refresh, revert on error', async () => {
  let ord = makeOrder({ model: 'claude-sonnet-4' });
  const puts = [];
  let fail = false;
  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
      if (path === '/v1/steward/config') {
        return { providers: [{ id: 'claude-cli', label: 'Claude Code CLI', model: 'sonnet', models: ['opus', 'sonnet'], enabled: true, available: true }] };
      }
      if (path === `/v1/orders/${ord.id}` && opts.method === 'PUT') {
        if (fail) throw new Error('hub said no');
        const patch = JSON.parse(opts.body);
        puts.push(patch);
        ord = { ...ord, ...patch };
        return { order: ord };
      }
      throw new Error(`unexpected ${opts.method || 'GET'} ${path}`);
    },
  });
  env.doc.root.append(env.el('div', { id: 'orders-ai-settings', hidden: true }));
  const picker = () => env.doc.getElementById('order-model-select');
  const tick = () => new Promise((r) => setTimeout(r, 5));
  try {
    await env.ctrl.load();
    await tick();
    env.doc.querySelector('[data-orders-tab="pipeline"]').click();

    assert.equal(picker().value, 'claude-sonnet-4', 'a model no provider lists is still shown');
    assert.deepEqual(picker().querySelectorAll('option').map((o) => o.value), ['', 'claude-sonnet-4', 'sonnet', 'opus', '__other__']);

    // A background refresh does not replace the select while its list is open.
    const open = picker();
    open.dispatchEvent({ type: 'pointerdown' });
    await env.ctrl.load();
    assert.equal(picker(), open);

    open.value = 'opus';
    open.dispatchEvent({ type: 'change' });
    await tick();
    assert.deepEqual(puts, [{ model: 'opus' }], 'only the model is sent');
    assert.equal(picker().value, 'opus');

    fail = true;
    picker().value = 'sonnet';
    picker().dispatchEvent({ type: 'change' });
    await tick();
    assert.equal(picker().value, 'opus', 'a refused change goes back to the saved model');
    assert.equal(env.banners.at(-1).kind, 'error');

    // Free text stays reachable through the details form.
    picker().value = '__other__';
    picker().dispatchEvent({ type: 'change' });
    assert.equal(env.doc.getElementById('order-meta-model').value, 'opus');
    await tick();
  } finally {
    env.cleanup();
  }
});

test('orders pipeline: what a model wrote shows what hides in it, and the owner approves the text as it is', async () => {
  const hidden = 'rm\u202e -rf\u001b[8m x';
  const ord = makeOrder({ prompt: 'one\n\told\u202e' });
  ord.history[0].note = `note ${hidden}`;
  Object.assign(ord.pipeline, { rationale: `why ${hidden}`, candidate_prompt: `one\n\t${hidden}` });
  const env = setupEnv({ storageInitial: { [ORDERS_MIGRATED_KEY]: '1' }, apiFetch: async () => ({ initialized: true, orders: [ord] }) });
  try {
    await env.ctrl.load();
    const seen = [env.doc.root.textContent];
    env.doc.querySelector('[data-orders-tab="pipeline"]').click();
    await new Promise((r) => setTimeout(r, 15));
    seen.push(env.doc.root.textContent);
    const page = seen.join('\n');
    assert.match(page, /note rm‹U\+202E› -rf x/);
    assert.match(page, /why rm‹U\+202E› -rf x/);
    const added = env.doc.querySelectorAll('.diff-line.is-added').map((n) => n.textContent);
    assert.deepEqual(added, ['+ \trm‹U+202E› -rf␛[8m x'], 'a candidate is shown with all that is in it');
    const gone = env.doc.querySelectorAll('.diff-line.is-removed').map((n) => n.textContent);
    assert.deepEqual(gone, ['- \told‹U+202E›']);
    for (const text of seen) assert.doesNotMatch(text, /[\u001b\u202e]/);
  } finally {
    env.cleanup();
  }
});
