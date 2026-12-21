import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const { createTimelineView } = await import('../assets/mission-timeline.js');

function createNode(tag = 'div') {
  const classes = new Set();
  const listenerRecords = [];
  const node = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    attributes: {},
    children: [],
    childNodes: [],
    parentNode: null,
    dataset: {},
    style: {},
    _text: '',
    get textContent() {
      if (this.children.length) return this.children.map(textOf).join('');
      return this._text;
    },
    set textContent(v) {
      this.children = [];
      this.childNodes = [];
      this._text = String(v ?? '');
    },
    hidden: false,
    disabled: false,
    open: false,
    scrollTop: 0,
    clientHeight: 400,
    scrollHeight: 0,
    get className() {
      return [...classes].join(' ');
    },
    set className(val) {
      classes.clear();
      for (const c of String(val ?? '').split(/\s+/).filter(Boolean)) classes.add(c);
    },
    classList: {
      add: (...c) => c.forEach((x) => classes.add(x)),
      remove: (...c) => c.forEach((x) => classes.delete(x)),
      contains: (c) => classes.has(c),
      toggle: (c, force) => {
        const on = force === undefined ? !classes.has(c) : Boolean(force);
        if (on) classes.add(c);
        else classes.delete(c);
        return on;
      },
    },
    setAttribute(k, v) {
      this.attributes[k] = String(v);
      if (k === 'class') this.className = String(v);
    },
    getAttribute(k) {
      return this.attributes[k] ?? null;
    },
    append(...nodes) {
      for (const n of nodes) {
        if (n === null || n === undefined || n === false) continue;
        const child = typeof n === 'string' ? { nodeType: 3, textContent: n, parentNode: this } : n;
        child.parentNode = this;
        this.children.push(child);
      }
      this.childNodes = this.children;
    },
    replaceChildren(...nodes) {
      for (const c of this.children) c.parentNode = null;
      this.children = [];
      this.append(...nodes);
    },
    remove() {
      if (!this.parentNode) return;
      const idx = this.parentNode.children.indexOf(this);
      if (idx >= 0) this.parentNode.children.splice(idx, 1);
      this.parentNode.childNodes = this.parentNode.children;
      this.parentNode = null;
    },
    listeners: {},
    listenerRecords,
    addEventListener(type, fn, opts) {
      this.listeners[type] = fn;
      listenerRecords.push({ type, fn, opts });
    },
    dispatchEvent(type) {
      for (const rec of listenerRecords) {
        if (rec.type === type) rec.fn({ type, currentTarget: this, target: this });
      }
    },
    querySelector(sel) {
      return findFirst(this, sel);
    },
    querySelectorAll(sel) {
      return findAll(this, sel);
    },
  };
  return node;
}

function matchesSelector(node, sel) {
  if (!node || node.nodeType !== 1) return false;
  if (sel.startsWith('#')) return node.attributes.id === sel.slice(1);
  if (sel.startsWith('.')) return sel.slice(1).split('.').every((c) => node.classList.contains(c));
  if (sel.includes('.')) {
    const [tag, ...cls] = sel.split('.');
    if (tag && node.tagName !== tag.toUpperCase()) return false;
    return cls.every((c) => node.classList.contains(c));
  }
  return node.tagName === sel.toUpperCase();
}

function findAll(root, sel, out = []) {
  for (const child of root?.children ?? []) {
    if (child.nodeType !== 1) continue;
    if (matchesSelector(child, sel)) out.push(child);
    findAll(child, sel, out);
  }
  return out;
}

function findFirst(root, sel) {
  return findAll(root, sel)[0] ?? null;
}

function textOf(node) {
  if (!node) return '';
  if (node.nodeType === 3) return node.textContent || '';
  if (node.children?.length) return node.children.map(textOf).join('');
  return node.textContent || '';
}

function el(tag, attrs = {}, ...children) {
  const node = createNode(tag);
  for (const [k, v] of Object.entries(attrs ?? {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') node.className = v;
    else if (k === 'dataset') Object.assign(node.dataset, v);
    else if (k === 'open') node.open = Boolean(v);
    else if (k === 'disabled') node.disabled = Boolean(v);
    else if (k.startsWith('on') && typeof v === 'function') node.addEventListener(k.slice(2).toLowerCase(), v);
    else node.setAttribute(k, v);
  }
  node.append(...children.flat());
  return node;
}

function installTestEnv(t, lang = 'en') {
  const prevDoc = globalThis.document;
  const prevES = globalThis.EventSource;
  const streams = [];

  class FakeEventSource {
    constructor(url) {
      this.url = url;
      this.closed = false;
      this.listeners = new Map();
      streams.push(this);
    }
    addEventListener(type, fn) {
      const list = this.listeners.get(type) || [];
      list.push(fn);
      this.listeners.set(type, list);
    }
    emit(type, payload = {}) {
      for (const fn of this.listeners.get(type) || []) fn(payload);
    }
    close() {
      this.closed = true;
    }
  }

  globalThis.document = {
    documentElement: { lang },
    createElement: (tag) => createNode(tag),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
  };
  globalThis.EventSource = FakeEventSource;

  t.after(() => {
    globalThis.document = prevDoc;
    globalThis.EventSource = prevES;
  });

  return { streams };
}

async function flushMicrotasks() {
  for (let i = 0; i < 6; i += 1) {
    await new Promise((r) => setImmediate(r));
  }
}

test('groupTools groups contiguous tool/thinking records and preserves details.open on incremental SSE append', async (t) => {
  const { streams } = installTestEnv(t, 'en');
  let pages = [
    {
      state: 'working',
      next_after: 4,
      records: [
        { seq: 1, kind: 'prompt', at: '2026-12-21T12:00:00Z', text: { text: 'Run tests' } },
        { seq: 2, kind: 'thinking', at: '2026-12-21T12:00:01Z', text: { text: 'Checking files' } },
        { seq: 3, kind: 'tool_start', tool: 'read_file', at: '2026-12-21T12:00:02Z' },
        { seq: 4, kind: 'tool_end', tool: 'read_file', at: '2026-12-21T12:00:03Z' },
      ],
    },
    {
      state: 'working',
      next_after: 6,
      records: [
        { seq: 5, kind: 'tool_start', tool: 'run_command', at: '2026-12-21T12:00:04Z' },
        { seq: 6, kind: 'tool_end', tool: 'run_command', at: '2026-12-21T12:00:05Z' },
      ],
    },
    {
      state: 'awaiting_prompt',
      next_after: 7,
      records: [
        { seq: 7, kind: 'assistant_message', at: '2026-12-21T12:00:06Z', text: { text: 'All tests passed.' } },
      ],
    },
  ];
  let callIdx = 0;
  t.mock.method(globalThis, 'fetch', async () => Response.json(pages[callIdx++] ?? { state: 'working', next_after: 7, records: [] }));

  const listEl = createNode('ul');
  const view = createTimelineView({
    el,
    showBanner: () => {},
    listEl,
    groupTools: true,
  });

  view.attach('mis-1', { live: true });
  await flushMicrotasks();

  // Prompt li + 1 collapsed <details class="timeline-tool-group">
  assert.equal(listEl.children.length, 2);
  assert.equal(listEl.children[0].tagName, 'LI');
  const details = listEl.children[1];
  assert.equal(details.tagName, 'DETAILS');
  assert.equal(details.classList.contains('timeline-tool-group'), true);
  assert.equal(details.open, false);

  const innerList = details.querySelector('.timeline-tool-group-list');
  assert.ok(innerList);
  assert.equal(innerList.children.length, 3);
  const summaryEl = details.querySelector('summary');
  const initialSummary = textOf(summaryEl);
  assert.match(initialSummary, /1 tool/);

  // User expands the tool group while agent is running
  details.open = true;

  // Incremental SSE tick appends more tool records into the SAME <details> without resetting open
  streams[0].emit('activity');
  await flushMicrotasks();

  assert.equal(listEl.children.length, 2, 'must reuse trailing .timeline-tool-group instead of creating a second one');
  assert.equal(listEl.children[1], details, 'DOM node identity of trailing <details> must be preserved');
  assert.equal(details.open, true, 'expanded details.open MUST be preserved across SSE append');
  assert.equal(innerList.children.length, 5);
  assert.match(textOf(summaryEl), /2 tools/);
  assert.match(textOf(summaryEl), /1 command/);

  // Assistant reply arrives -> appended as sibling <li> after <details>
  streams[0].emit('activity');
  await flushMicrotasks();

  assert.equal(listEl.children.length, 3);
  assert.equal(listEl.children[2].tagName, 'LI');
  assert.equal(listEl.children[2].classList.contains('is-assistant_message'), true);
  view.detach();
});

test('smart scroll spans >500-record initial pagination without false unread, locks scroll >24px, and resets via passive scroll or scrollToBottom', async (t) => {
  const { streams } = installTestEnv(t, 'en');
  const page1 = Array.from({ length: 500 }, (_, i) => ({
    seq: i + 1,
    kind: 'assistant_message',
    at: '2026-12-21T12:00:00Z',
    text: { text: `msg ${i + 1}` },
  }));
  const page2 = Array.from({ length: 50 }, (_, i) => ({
    seq: 501 + i,
    kind: 'assistant_message',
    at: '2026-12-21T12:01:00Z',
    text: { text: `msg ${501 + i}` },
  }));
  const page3 = [
    { seq: 551, kind: 'assistant_message', at: '2026-12-21T12:02:00Z', text: { text: 'live 1' } },
    { seq: 552, kind: 'assistant_message', at: '2026-12-21T12:02:01Z', text: { text: 'live 2' } },
  ];
  const page4 = [
    { seq: 553, kind: 'assistant_message', at: '2026-12-21T12:02:05Z', text: { text: 'live 3' } },
  ];

  t.mock.method(globalThis, 'fetch', async (url) => {
    const qs = new URLSearchParams(String(url).split('?')[1] || '');
    const after = Number(qs.get('after') || 0);
    if (after === 0) return Response.json({ state: 'working', next_after: 500, records: page1 });
    if (after === 500) return Response.json({ state: 'working', next_after: 550, records: page2 });
    if (after === 550) return Response.json({ state: 'working', next_after: 552, records: page3 });
    if (after === 552) return Response.json({ state: 'working', next_after: 553, records: page4 });
    return Response.json({ state: 'working', next_after: after, records: [] });
  });

  const listEl = createNode('ul');
  listEl.clientHeight = 400;
  // Simulate scrollHeight growing with rendered children
  Object.defineProperty(listEl, 'scrollHeight', {
    get() {
      return listEl.children.length * 10;
    },
  });

  const unreadEvents = [];
  const view = createTimelineView({
    el,
    showBanner: () => {},
    listEl,
    onUnreadChange: (count) => unreadEvents.push(count),
  });

  // Verify passive scroll listener attached
  const scrollRec = listEl.listenerRecords.find((r) => r.type === 'scroll');
  assert.ok(scrollRec, 'must attach scroll listener to listEl');
  assert.equal(scrollRec.opts?.passive, true, 'scroll listener must be passive');

  view.attach('mis-big', { live: true });
  await flushMicrotasks();

  // Initial 550-record pagination must scroll to bottom and report 0 unread
  assert.equal(listEl.children.length, 550);
  assert.equal(listEl.scrollTop, 5500);
  assert.equal(unreadEvents.every((c) => c === 0), true, `expected zero unread on initial pagination, got ${JSON.stringify(unreadEvents)}`);

  // User scrolls far above 24px threshold
  listEl.scrollTop = 100;
  streams[0].emit('activity');
  await flushMicrotasks();

  assert.equal(listEl.children.length, 552);
  assert.equal(listEl.scrollTop, 100, 'must preserve scrollTop when scrolled >24px above bottom');
  assert.equal(unreadEvents.at(-1), 2);

  // User scrolls back within 24px of bottom -> passive scroll listener clears unread to 0
  listEl.scrollTop = listEl.scrollHeight - listEl.clientHeight - 20;
  listEl.dispatchEvent('scroll');
  assert.equal(unreadEvents.at(-1), 0);

  // Scroll up again, receive 1 more record, then call scrollToBottom()
  listEl.scrollTop = 200;
  streams[0].emit('activity');
  await flushMicrotasks();
  assert.equal(unreadEvents.at(-1), 1);

  view.scrollToBottom();
  assert.equal(listEl.scrollTop, listEl.scrollHeight);
  assert.equal(unreadEvents.at(-1), 0);
  view.detach();
});

test('setGroupTools switches Chat <-> Stream on cached records without dropping SSE, and getRecords/onRecordsChange stay accurate', async (t) => {
  const { streams } = installTestEnv(t, 'en');
  let fetchCount = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    fetchCount += 1;
    return Response.json({
      state: 'working',
      next_after: 3,
      records: [
        { seq: 1, kind: 'prompt', at: '2026-12-21T12:00:00Z', text: { text: 'Check' } },
        { seq: 2, kind: 'tool_start', tool: 'bash', at: '2026-12-21T12:00:01Z' },
        { seq: 3, kind: 'tool_end', tool: 'bash', at: '2026-12-21T12:00:02Z' },
      ],
    });
  });

  const listEl = createNode('ul');
  const recordCallbacks = [];
  const view = createTimelineView({
    el,
    showBanner: () => {},
    listEl,
    groupTools: true,
    onRecordsChange: (recs) => recordCallbacks.push(recs),
  });

  view.attach('mis-stream', { live: true });
  await flushMicrotasks();

  assert.equal(streams.length, 1);
  assert.equal(streams[0].closed, false);
  assert.equal(fetchCount, 1);
  assert.equal(recordCallbacks.length, 1);
  assert.equal(recordCallbacks[0].length, 3);

  // Shallow copy check
  const snap = view.getRecords();
  assert.equal(snap.length, 3);
  snap.push({ seq: 999 });
  assert.equal(view.getRecords().length, 3);

  // Grouped Chat: 1 prompt li + 1 details.timeline-tool-group
  assert.equal(listEl.children.length, 2);
  assert.equal(listEl.children[1].tagName, 'DETAILS');

  // Switch to raw Stream without closing EventSource or refetching
  view.setGroupTools(false);
  assert.equal(streams.length, 1);
  assert.equal(streams[0].closed, false);
  assert.equal(fetchCount, 1);
  assert.equal(listEl.children.length, 3);
  assert.equal(listEl.children.every((c) => c.tagName === 'LI'), true);

  // Switch back to grouped Chat without closing EventSource or refetching
  view.setGroupTools(true);
  assert.equal(streams.length, 1);
  assert.equal(streams[0].closed, false);
  assert.equal(fetchCount, 1);
  assert.equal(listEl.children.length, 2);
  assert.equal(listEl.children[1].tagName, 'DETAILS');

  view.detach();
  assert.deepEqual(view.getRecords(), []);
});

test('omitting new options preserves backward-compatible flat rendering for Missions and timeline dialog', async (t) => {
  installTestEnv(t, 'en');
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    state: 'working',
    next_after: 2,
    records: [
      { seq: 1, kind: 'tool_start', tool: 'read_file', at: '2026-12-21T12:00:00Z' },
      { seq: 2, kind: 'tool_end', tool: 'read_file', at: '2026-12-21T12:00:01Z' },
    ],
  }));

  const listEl = createNode('ul');
  const view = createTimelineView({
    el,
    showBanner: () => {},
    listEl,
  });

  view.attach('mis-legacy', { live: false });
  await flushMicrotasks();

  assert.equal(listEl.children.length, 2);
  assert.equal(listEl.children.every((c) => c.tagName === 'LI'), true);
  assert.equal(listEl.querySelector('.timeline-tool-group'), null);
  view.detach();
});
