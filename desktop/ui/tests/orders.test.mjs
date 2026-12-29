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
    this.append(...nodes.map((n) => n ?? String(n))); // as a browser does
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
          { type: 'button', 'data-orders-tab': 'improve', class: 'area-view-tab' },
          el('span', {}, 'Improvement Pipeline'),
          el('span', { id: 'orders-cnt-improve', hidden: true }),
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

function setupEnv({ lang = 'en', storageInitial = {}, apiFetch, debounceMs = 15, improve } = {}) {
  const { doc, el } = createFakeDocument(lang);
  const prevDocument = globalThis.document;
  globalThis.document = doc;
  const storage = createMemoryStorage(storageInitial);
  const banners = [];
  const ctrl = createOrdersController({
    el,
    apiFetch,
    improve,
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
    assert.equal(env.doc.getElementById('nav-orders-count').hidden, true, 'an old candidate is not something that waits');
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
    assert.deepEqual(callsB.map((c) => c.path).filter((p) => p.startsWith('/v1/orders')), ['/v1/orders', '/v1/orders/import']);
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
    assert.deepEqual(callsC.map((c) => c.path).filter((p) => p.startsWith('/v1/orders')), ['/v1/orders']);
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

test('orders golden tests: the form saves a test and gives it no result', async () => {
  let ord = makeOrder({ golden_tests: [] });
  const calls = [];
  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      calls.push({ path, opts });
      if (path === '/v1/orders') return { initialized: true, orders: [ord] };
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
    assert.equal(body.golden_tests[0].prod_status, undefined, 'nobody ran it');
    assert.equal(body.golden_tests[0].cand_status, undefined);
    assert.doesNotMatch(env.doc.root.textContent, /PASS|FAIL/);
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
  const picker = () => env.doc.getElementById('order-model-select');
  const tick = () => new Promise((r) => setTimeout(r, 5));
  try {
    await env.ctrl.load();
    await tick();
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

test('orders: an old candidate is shown with what hides in it, never tested and with no way to promote it', async () => {
  const hidden = 'rm\u202e -rf\u001b[8m x';
  const ord = makeOrder({ prompt: 'one\n\told\u202e' });
  ord.history[0].note = `note ${hidden}`;
  Object.assign(ord.pipeline, { rationale: `why ${hidden}`, candidate_prompt: `one\n\t${hidden}` });
  const env = setupEnv({ storageInitial: { [ORDERS_MIGRATED_KEY]: '1' }, apiFetch: async () => ({ initialized: true, orders: [ord] }) });
  try {
    await env.ctrl.load();
    const page = env.doc.root.textContent;
    assert.match(page, /note rm‹U\+202E› -rf x/);
    const old = env.doc.getElementById('order-old-candidate');
    assert.match(old.textContent, /never tested/);
    assert.match(old.textContent, /why rm‹U\+202E› -rf x/);
    assert.ok(old.textContent.includes('one\n\trm‹U+202E› -rf␛[8m x'), 'the candidate is shown with all that is in it');
    assert.equal(old.querySelectorAll('button').length, 0);
    assert.doesNotMatch(page, /[\u001b\u202e]/);
    assert.doesNotMatch(page, /%/, 'no score is shown as a measured one');
  } finally {
    env.cleanup();
  }
});

test('orders: a prompt nobody scored says so, and an old score is called old', async () => {
  const fresh = makeOrder({ score: 0, history: [], pipeline: { stage: 1, feedback_log: [] } });
  let ord = fresh;
  const env = setupEnv({ storageInitial: { [ORDERS_MIGRATED_KEY]: '1' }, apiFetch: async () => ({ initialized: true, orders: [ord] }) });
  try {
    await env.ctrl.load();
    assert.match(env.doc.getElementById('orders-detail-col').textContent, /not scored/);
    assert.equal(env.doc.getElementById('order-old-candidate'), null);
    ord = makeOrder({ pipeline: { stage: 1, feedback_log: [] } });
    await env.ctrl.load();
    assert.match(env.doc.getElementById('orders-detail-col').textContent, /old score: 91/);
  } finally {
    env.cleanup();
  }
});

test('orders: the text that a change replaced can be read in the history, and is not lost by a save', async () => {
  let ord = makeOrder();
  ord.history = [{ ver: 'v4', score: 0, note: 'Improvement, change 1', at: '' }, { ver: 'v3', score: 91, note: 'Initial', at: '', prompt: 'the old\n\trules\u202e\u0007' }];
  const puts = [];
  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (_path, opts = {}) => {
      if (opts.method !== 'PUT') return { initialized: true, orders: [ord] };
      puts.push(JSON.parse(opts.body));
      ord = { ...ord, ...puts.at(-1) };
      return { order: ord };
    },
  });
  try {
    await env.ctrl.load();
    const texts = () => env.doc.querySelectorAll('pre').map((n) => n.textContent).filter((x) => x.includes('the old'));
    assert.deepEqual(texts(), ['the old\n\trules‹U+202E›␇']);
    assert.match(env.doc.root.textContent, /Text of v3/);
    assert.doesNotMatch(env.doc.root.textContent, /Text of v4/);
    env.doc.querySelectorAll('button').find((b) => /new version/i.test(b.textContent)).click();
    await new Promise((r) => setTimeout(r, 5));
    assert.equal(puts[0].history.find((h) => h.ver === 'v3').prompt, 'the old\n\trules\u202e\u0007');
    assert.equal(texts().length, 1);
  } finally {
    env.cleanup();
  }
});

test('orders: when they cannot be read, the panel says so and nothing else', async () => {
  const env = setupEnv({ apiFetch: async () => { throw new Error('the hub is away'); } });
  try {
    await env.ctrl.load();
    const col = env.doc.getElementById('orders-detail-col');
    assert.match(col.textContent, /the hub is away|Could not reach/);
    assert.doesNotMatch(col.textContent, /null/);
  } finally {
    env.cleanup();
  }
});

test('orders: a version saved by hand does not take the score of the text before it', async () => {
  let ord = makeOrder();
  const puts = [];
  const env = setupEnv({
    storageInitial: { [ORDERS_MIGRATED_KEY]: '1' },
    apiFetch: async (path, opts = {}) => {
      if (opts.method === 'PUT') {
        puts.push(JSON.parse(opts.body));
        ord = { ...ord, ...puts.at(-1) };
        return { order: ord };
      }
      return { initialized: true, orders: [ord] };
    },
  });
  try {
    await env.ctrl.load();
    env.doc.querySelectorAll('button').find((b) => /new version/i.test(b.textContent)).click();
    await new Promise((r) => setTimeout(r, 5));
    assert.equal(puts.length, 1);
    assert.equal(puts[0].score, 0);
    assert.equal(puts[0].pass_rate, '');
    assert.equal(puts[0].history[0].score, 0);
    assert.equal(puts[0].history[1].score, 91, 'the version before keeps its own');
  } finally {
    env.cleanup();
  }
});

test('orders: the Improvement tab holds the runs, keeps their view, and leaves when an order is chosen', async () => {
  const ord = makeOrder();
  const calls = [];
  let view;
  const improve = {
    view: () => (view ??= document.createElement('div')),
    load: async () => calls.push('load'),
    draw: () => {},
    openDialog: (preset) => calls.push(['dialog', preset]),
  };
  const env = setupEnv({ improve, storageInitial: { [ORDERS_MIGRATED_KEY]: '1' }, apiFetch: async () => ({ initialized: true, orders: [ord] }) });
  try {
    await env.ctrl.load();
    assert.ok(calls.includes('load'), 'the runs are read with the orders');

    env.doc.getElementById('order-improve-btn').click();
    assert.deepEqual(calls.at(-1), ['dialog', { kind: 'prompt', orderId: ord.id }]);

    env.doc.querySelector('[data-orders-tab="improve"]').click();
    const col = env.doc.getElementById('orders-detail-col');
    assert.equal(col.children.length, 1);
    assert.equal(col.children[0], view);
    let replaced = 0;
    const put = col.replaceChildren.bind(col);
    col.replaceChildren = (...nodes) => {
      replaced++;
      put(...nodes);
    };
    env.ctrl.render();
    assert.equal(replaced, 0, 'the same view is not put in again, so the focus stays');

    const add = env.doc.getElementById('orders-new-btn');
    assert.equal(add.disabled, false);
    add.click();
    assert.equal(calls.at(-1)[0], 'dialog');

    env.ctrl.setWaitingRuns(2);
    assert.match(env.doc.getElementById('orders-cnt-improve').textContent, /2/);
    assert.equal(env.doc.getElementById('orders-cnt-improve').hidden, false);
    env.ctrl.setWaitingRuns(0);
    assert.equal(env.doc.getElementById('orders-cnt-improve').hidden, true);

    env.ctrl.selectOrder(ord.id);
    assert.ok(env.doc.getElementById('order-prompt-editor'), 'choosing an order shows it');
    env.ctrl.showRuns();
    assert.equal(col.children[0], view);
    await new Promise((r) => setTimeout(r, 0)); // what the page put off
  } finally {
    env.cleanup();
  }
});
