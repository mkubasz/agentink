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

const { createZenController, ZEN_DECISION_IDS } = await import('../assets/app/zen-controller.js');
const { ZEN_DISMISSED_TABS_KEY, ZEN_TAB_ORDER_KEY } = await import('../assets/app/zen-state.js');
const { buildEstateContextSnapshot } = await import('../assets/steward-tools.js');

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

function matchesSingleSelector(node, sel) {
  if (!node || node.nodeType !== 1) return false;
  let rest = sel.trim();
  if (!rest) return false;

  // Handle :checked / :popover-open pseudo-classes
  let requireChecked = false;
  let requirePopoverOpen = false;
  if (rest.includes(':checked')) {
    requireChecked = true;
    rest = rest.replaceAll(':checked', '');
  }
  if (rest.includes(':popover-open')) {
    requirePopoverOpen = true;
    rest = rest.replaceAll(':popover-open', '');
  }
  if (requireChecked && !node.checked) return false;
  if (requirePopoverOpen && !node._popoverOpen) return false;

  // Extract attribute selectors [k="v"] or [k]
  const attrChecks = [];
  rest = rest.replace(/\[([^\]=]+)(?:=["']?([^"'\]]*)["']?)?\]/g, (_, k, v) => {
    attrChecks.push([k.trim(), v]);
    return '';
  });

  // Extract #id and .class tokens and optional tag prefix
  const tagMatch = /^[a-zA-Z][a-zA-Z0-9-]*/.exec(rest);
  if (tagMatch) {
    if (node.tagName !== tagMatch[0].toUpperCase()) return false;
    rest = rest.slice(tagMatch[0].length);
  }

  for (const idMatch of rest.matchAll(/#([a-zA-Z0-9_-]+)/g)) {
    if (node.id !== idMatch[1]) return false;
  }
  for (const clsMatch of rest.matchAll(/\.([a-zA-Z0-9_-]+)/g)) {
    if (!node.classList.contains(clsMatch[1])) return false;
  }

  for (const [k, wantVal] of attrChecks) {
    const camel = k.startsWith('data-') ? k.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase()) : '';
    const has =
      k === 'open'
        ? Boolean(node.open || node.hasAttribute('open'))
        : node.hasAttribute(k) || Boolean(camel && Object.prototype.hasOwnProperty.call(node.dataset, camel));
    if (!has) return false;
    if (wantVal !== undefined) {
      const actual =
        k === 'value'
          ? String(node.value ?? '')
          : node.hasAttribute(k)
            ? String(node.getAttribute(k) ?? '')
            : String(node.dataset[camel] ?? '');
      if (actual !== wantVal) return false;
    }
  }
  return true;
}

function matchesSelector(node, selector) {
  const parts = String(selector || '')
    .trim()
    .split(/\s+/)
    .filter(Boolean);
  if (!parts.length) return false;
  if (!matchesSingleSelector(node, parts[parts.length - 1])) return false;
  let cur = node.parentNode;
  for (let i = parts.length - 2; i >= 0; i -= 1) {
    let found = false;
    while (cur && cur.nodeType === 1) {
      if (matchesSingleSelector(cur, parts[i])) {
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

function matchesSelectorList(node, selector) {
  return String(selector || '')
    .split(',')
    .some((part) => matchesSelector(node, part));
}

function findAll(root, selector, out = []) {
  for (const child of root?.children ?? []) {
    if (child.nodeType !== 1) continue;
    if (matchesSelectorList(child, selector)) out.push(child);
    findAll(child, selector, out);
  }
  return out;
}

function textOf(node) {
  if (!node) return '';
  if (node.nodeType === 3) return node.textContent || '';
  if (node.children?.length) return node.children.map(textOf).join('');
  return node._text || '';
}

function createFakeDom(lang = 'en') {
  const docListeners = [];
  const winListeners = [];
  let activeElement = null;

  function makeNode(tag = 'div') {
    const classes = new Set();
    const attrs = new Map();
    const listeners = [];
    const node = {
      nodeType: 1,
      get ownerDocument() {
        return doc;
      },
      tagName: String(tag).toUpperCase(),
      children: [],
      childNodes: [],
      parentNode: null,
      dataset: {},
      style: {},
      _text: '',
      _value: '',
      _checked: false,
      _popoverOpen: false,
      hidden: false,
      disabled: false,
      open: false,
      isContentEditable: false,
      scrollTop: 0,
      clientHeight: 400,
      scrollHeight: 0,
      offsetHeight: 200,
      selectionStart: 0,
      selectionEnd: 0,
      selectionCalls: [],
      get id() {
        return attrs.get('id') || '';
      },
      set id(v) {
        if (v) attrs.set('id', String(v));
        else attrs.delete('id');
      },
      get name() {
        return attrs.get('name') || '';
      },
      set name(v) {
        attrs.set('name', String(v));
      },
      get type() {
        return attrs.get('type') || '';
      },
      set type(v) {
        attrs.set('type', String(v));
      },
      get value() {
        return this._value;
      },
      set value(v) {
        this._value = String(v ?? '');
        attrs.set('value', this._value);
      },
      get checked() {
        return this._checked;
      },
      set checked(v) {
        this._checked = Boolean(v);
        if (this._checked && this.type === 'radio' && this.name) {
          const form = this.closest('form');
          if (form) {
            for (const sib of form.querySelectorAll(`input[name="${this.name}"]`)) {
              if (sib !== this) sib._checked = false;
            }
          }
        }
      },
      get className() {
        return [...classes].join(' ');
      },
      set className(val) {
        classes.clear();
        for (const c of String(val ?? '').split(/\s+/).filter(Boolean)) classes.add(c);
      },
      classList: {
        add: (...c) => c.forEach((x) => x && classes.add(x)),
        remove: (...c) => c.forEach((x) => classes.delete(x)),
        contains: (c) => classes.has(c),
        toggle: (c, force) => {
          const on = force === undefined ? !classes.has(c) : Boolean(force);
          if (on) classes.add(c);
          else classes.delete(c);
          return on;
        },
      },
      get textContent() {
        if (this.children.length) return this.children.map(textOf).join('');
        return this._text;
      },
      set textContent(v) {
        for (const c of this.children) c.parentNode = null;
        this.children = [];
        this.childNodes = [];
        this._text = String(v ?? '');
      },
      setAttribute(k, v) {
        const key = String(k);
        const val = String(v);
        if (key === 'class') {
          this.className = val;
          return;
        }
        if (key === 'value') {
          this._value = val;
        }
        if (key === 'open') {
          this.open = true;
        }
        attrs.set(key, val);
        if (key.startsWith('data-')) {
          const camel = key.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
          this.dataset[camel] = val;
        }
      },
      getAttribute(k) {
        if (k === 'class') return this.className;
        return attrs.has(k) ? attrs.get(k) : null;
      },
      hasAttribute(k) {
        if (k === 'open') return Boolean(this.open || attrs.has('open'));
        return attrs.has(k);
      },
      removeAttribute(k) {
        if (k === 'open') this.open = false;
        attrs.delete(k);
      },
      appendChild(child) {
        if (!child) return child;
        child.parentNode = this;
        this.children.push(child);
        this.childNodes = this.children;
        return child;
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
        this._text = '';
        this.append(...nodes);
      },
      remove() {
        if (!this.parentNode) return;
        const idx = this.parentNode.children.indexOf(this);
        if (idx >= 0) this.parentNode.children.splice(idx, 1);
        this.parentNode.childNodes = this.parentNode.children;
        this.parentNode = null;
      },
      addEventListener(type, fn, opts) {
        const capture = typeof opts === 'boolean' ? opts : Boolean(opts?.capture);
        listeners.push({ type, fn, capture });
      },
      removeEventListener(type, fn) {
        const idx = listeners.findIndex((l) => l.type === type && l.fn === fn);
        if (idx >= 0) listeners.splice(idx, 1);
      },
      dispatchEvent(evOrType) {
        const ev = typeof evOrType === 'string' ? { type: evOrType } : { ...evOrType };
        ev.target = ev.target || this;
        ev.currentTarget = this;
        ev.defaultPrevented = Boolean(ev.defaultPrevented);
        ev.preventDefault = () => {
          ev.defaultPrevented = true;
        };
        let stoppedImmediate = false;
        ev.stopPropagation = () => {};
        ev.stopImmediatePropagation = () => {
          stoppedImmediate = true;
        };
        const ordered = [
          ...listeners.filter((l) => l.type === ev.type && l.capture),
          ...listeners.filter((l) => l.type === ev.type && !l.capture),
        ];
        for (const rec of ordered) {
          if (stoppedImmediate) break;
          rec.fn(ev);
        }
        return !ev.defaultPrevented;
      },
      click() {
        if (this.disabled) return;
        this.dispatchEvent({ type: 'click', target: this });
      },
      focus() {
        activeElement = this;
      },
      setSelectionRange(start, end) {
        this.selectionStart = start;
        this.selectionEnd = end;
        this.selectionCalls.push([start, end]);
      },
      getBoundingClientRect() {
        return { left: 100, right: 300, top: 200, bottom: 240, width: 200, height: 40 };
      },
      contains(other) {
        let cur = other;
        while (cur) {
          if (cur === this) return true;
          cur = cur.parentNode;
        }
        return false;
      },
      matches(sel) {
        return matchesSelectorList(this, sel);
      },
      closest(sel) {
        let cur = this;
        while (cur && cur.nodeType === 1) {
          if (matchesSelectorList(cur, sel)) return cur;
          cur = cur.parentNode;
        }
        return null;
      },
      querySelector(sel) {
        return findAll(this, sel)[0] ?? null;
      },
      querySelectorAll(sel) {
        return findAll(this, sel);
      },
      cloneNode() {
        return makeNode(this.tagName.toLowerCase());
      },
      attachShadow() {
        if (!this.shadowRoot) {
          this.shadowRoot = makeNode('shadow-root');
        }
        return this.shadowRoot;
      },
    };
    return node;
  }

  const body = makeNode('body');
  const workspace = makeNode('div');
  workspace.id = 'app-workspace';
  const viewZen = makeNode('section');
  viewZen.id = 'view-zen';
  const stewardSheet = makeNode('dialog');
  stewardSheet.id = 'steward-sheet';
  stewardSheet.closeCalled = false;
  stewardSheet.close = () => {
    stewardSheet.closeCalled = true;
    stewardSheet.open = false;
  };
  workspace.append(viewZen, stewardSheet);
  body.append(workspace);

  const documentElement = makeNode('html');
  documentElement.lang = lang;

  const doc = {
    documentElement,
    body,
    get activeElement() {
      return activeElement || body;
    },
    set activeElement(node) {
      activeElement = node;
    },
    createElement: (tag) => makeNode(tag),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text ?? ''), parentNode: null }),
    getElementById: (id) => findAll(body, `#${id}`)[0] ?? null,
    querySelector: (sel) => findAll(body, sel)[0] ?? null,
    querySelectorAll: (sel) => findAll(body, sel),
    addEventListener(type, fn) {
      docListeners.push({ type, fn });
    },
    removeEventListener(type, fn) {
      const idx = docListeners.findIndex((l) => l.type === type && l.fn === fn);
      if (idx >= 0) docListeners.splice(idx, 1);
    },
    dispatchEvent(ev) {
      const e = {
        defaultPrevented: false,
        preventDefault() {
          this.defaultPrevented = true;
        },
        ...ev,
      };
      for (const l of docListeners) {
        if (l.type === e.type) l.fn(e);
      }
      return e;
    },
  };

  const win = {
    innerWidth: 1440,
    innerHeight: 900,
    addEventListener(type, fn) {
      winListeners.push({ type, fn });
    },
    removeEventListener(type, fn) {
      const idx = winListeners.findIndex((l) => l.type === type && l.fn === fn);
      if (idx >= 0) winListeners.splice(idx, 1);
    },
  };

  return { doc, win, viewZen, workspace, stewardSheet, makeNode };
}

function installTestEnv(t, { lang = 'en', fetchHandler } = {}) {
  const prevDoc = globalThis.document;
  const prevWin = globalThis.window;
  const prevFetch = globalThis.fetch;
  const prevES = globalThis.EventSource;
  const prevMO = globalThis.MutationObserver;

  const dom = createFakeDom(lang);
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
    close() {
      this.closed = true;
    }
  }

  class FakeMutationObserver {
    observe() {}
    disconnect() {}
  }

  globalThis.document = dom.doc;
  globalThis.window = dom.win;
  globalThis.EventSource = FakeEventSource;
  globalThis.MutationObserver = FakeMutationObserver;
  globalThis.fetch = async (url, init = {}) => {
    if (fetchHandler) return fetchHandler(String(url), init);
    return { ok: true, status: 200, json: async () => ({ records: [], next_after: 0, files: [] }) };
  };

  t.after(() => {
    globalThis.document = prevDoc;
    globalThis.window = prevWin;
    globalThis.fetch = prevFetch;
    globalThis.EventSource = prevES;
    globalThis.MutationObserver = prevMO;
  });

  return { ...dom, streams };
}

function flush(ms = 10) {
  return new Promise((r) => setTimeout(r, ms));
}

function pressKey(doc, key, mods = {}) {
  return doc.dispatchEvent({
    type: 'keydown',
    key,
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    target: mods.target || doc.activeElement,
    ...mods,
  });
}

test('zen-controller: renders all 5 states plus honest stale-running, spec-done, ended, and spec-blocked cues', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen } = installTestEnv(t);

  const missions = [
    { mission_id: 'm-dec', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'awaiting_permission', activity_tool: 'run_command', updated_at: '2026-12-21T11:59:00Z' },
    { mission_id: 'm-wait', profile: 'codex', project: 'alpha', status: 'running', activity_state: 'awaiting_prompt', activity_since: '2026-12-21T11:55:00Z', updated_at: '2026-12-21T11:55:00Z' },
    { mission_id: 'm-work', profile: 'agy', project: 'alpha', spec_id: 'INK-23', status: 'running', activity_state: 'working', shell_count: 1, shells: [{ command: 'go test ./...', pid: 101, started_at: '2026-12-21T11:59:30Z' }], updated_at: '2026-12-21T11:59:30Z' },
    { mission_id: 'm-fin', profile: 'claude', project: 'alpha', status: 'finished', finished_at: '2026-12-21T11:30:00Z', updated_at: '2026-12-21T11:30:00Z' },
    { mission_id: 'm-stop', profile: 'agy', project: 'alpha', status: 'stopped', exit_code: 1, finished_at: '2026-12-21T11:40:00Z', updated_at: '2026-12-21T11:40:00Z' },
    // Honest state overrides:
    { mission_id: 'm-stale', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'working', shell_count: 0, subagent_count: 0, activity_since: '2026-12-21T11:50:00Z', updated_at: '2026-12-21T11:50:00Z' },
    { mission_id: 'm-spec-done', profile: 'codex', project: 'alpha', spec_id: 'SPEC-DONE', status: 'running', activity_state: 'working', shell_count: 0, subagent_count: 0, activity_since: '2026-12-21T11:56:00Z', updated_at: '2026-12-21T11:56:00Z' },
    { mission_id: 'm-ended', profile: 'agy', project: 'alpha', status: 'running', activity_state: 'ended', updated_at: '2026-12-21T11:58:00Z' },
    { mission_id: 'm-blocked', profile: 'claude', project: 'alpha', spec_id: 'SPEC-BLK', status: 'running', activity_state: 'working', shell_count: 0, subagent_count: 0, updated_at: '2026-12-21T11:59:10Z' },
  ];
  const specs = [
    { id: 'INK-23', project: 'alpha', step: 'Developer', status: 'doing' },
    { id: 'SPEC-DONE', project: 'alpha', step: 'Done', status: 'done' },
    { id: 'SPEC-BLK', project: 'alpha', step: 'Architect', status: 'blocked' },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getSpecs: () => specs,
    getProjects: () => [{ slug: 'alpha', name: 'Alpha' }],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async () => ({}),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush();

  const tabClassOf = (id) => viewZen.querySelector(`.zen-tab[data-drag-tab-id="${id}"]`)?.className || '';
  assert.match(tabClassOf('m-dec'), /state-decision/);
  assert.match(tabClassOf('m-wait'), /state-waiting/);
  assert.match(tabClassOf('m-work'), /state-working/);
  assert.match(tabClassOf('m-fin'), /state-finished/);
  assert.match(tabClassOf('m-stop'), /state-stopped/);
  assert.match(tabClassOf('m-stale'), /state-waiting.*is-idle-stale/);
  assert.match(tabClassOf('m-spec-done'), /state-finished.*is-spec-done-open/);
  assert.match(tabClassOf('m-ended'), /state-finished/);
  assert.match(tabClassOf('m-blocked'), /state-waiting/);

  // Selecting honest-override tabs displays their reason chips in the header.
  ctrl.selectMission('m-ended');
  assert.match(textOf(doc.getElementById('zen-agent-header')), /session ended/i);
  ctrl.selectMission('m-spec-done');
  assert.match(textOf(doc.getElementById('zen-agent-header')), /spec marked done/i);
  ctrl.selectMission('m-blocked');
  assert.match(textOf(doc.getElementById('zen-agent-header')), /blocked/i);
  ctrl.selectMission('m-stale');
  assert.match(textOf(doc.getElementById('zen-agent-header')), /idle/i);

  ctrl.setVisible(false);
});

test('zen-controller: 2h terminal lookback auto-pins recent finished tabs, excludes old ones, and × dismisses permanently', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { viewZen } = installTestEnv(t);

  const missions = [
    { mission_id: 'm-live', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'working', updated_at: '2026-12-21T11:59:00Z' },
    { mission_id: 'm-recent', profile: 'agy', project: 'alpha', status: 'finished', finished_at: '2026-12-21T11:20:00Z', updated_at: '2026-12-21T11:20:00Z' },
    { mission_id: 'm-old', profile: 'codex', project: 'alpha', status: 'finished', finished_at: '2026-12-21T07:00:00Z', updated_at: '2026-12-21T07:00:00Z' },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async () => ({}),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush();

  const tabIds = () => viewZen.querySelectorAll('.zen-tab').map((n) => n.dataset.dragTabId);
  assert.deepEqual(tabIds(), ['m-live', 'm-recent']);

  // Click × on m-recent
  const recentTab = viewZen.querySelector('.zen-tab[data-drag-tab-id="m-recent"]');
  const closeBtn = recentTab.querySelector('.zen-tab-close');
  assert.ok(closeBtn);
  closeBtn.click();

  assert.deepEqual(tabIds(), ['m-live']);
  assert.ok(JSON.parse(storage.getItem(ZEN_DISMISSED_TABS_KEY)).includes('m-recent'));

  // Subsequent render keeps m-recent dismissed
  ctrl.render();
  assert.deepEqual(tabIds(), ['m-live']);
  ctrl.setVisible(false);
});

test('zen-controller: drag-reorder and Neovim chords (gt, gT, 2gt, g<, gc, gs, gd, gx, <, >) work and ignore textarea focus', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const banners = [];
  const { doc, viewZen } = installTestEnv(t);

  const missions = [
    { mission_id: 'm1', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'working', updated_at: '2026-12-21T11:59:00Z' },
    { mission_id: 'm2', profile: 'agy', project: 'alpha', status: 'running', activity_state: 'working', updated_at: '2026-12-21T11:58:00Z' },
    { mission_id: 'm3', profile: 'codex', project: 'alpha', status: 'finished', finished_at: '2026-12-21T11:50:00Z', updated_at: '2026-12-21T11:50:00Z' },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    showBanner: (msg) => banners.push(msg),
    getMissions: () => missions,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async () => ({}),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush();

  const tabIds = () => viewZen.querySelectorAll('.zen-tab').map((n) => n.dataset.dragTabId);
  const activeId = () => ctrl.getActiveMissionSnapshot()?.mission_id;
  assert.deepEqual(tabIds(), ['m1', 'm2', 'm3']);
  assert.equal(activeId(), 'm1');

  // Drag m1 after m3
  const tab1 = viewZen.querySelector('.zen-tab[data-drag-tab-id="m1"]');
  const tab3 = viewZen.querySelector('.zen-tab[data-drag-tab-id="m3"]');
  tab1.dispatchEvent({ type: 'dragstart', dataTransfer: { effectAllowed: '', setData() {} } });
  tab3.dispatchEvent({ type: 'drop', clientX: 290, dataTransfer: { getData: () => 'm1' } });
  assert.deepEqual(tabIds(), ['m2', 'm3', 'm1']);
  assert.deepEqual(JSON.parse(storage.getItem(ZEN_TAB_ORDER_KEY)), ['m2', 'm3', 'm1']);

  // Select first tab m2 then exercise Neovim chords
  ctrl.selectMission('m2');
  assert.equal(activeId(), 'm2');

  // gt -> next tab (m3)
  pressKey(doc, 'g');
  assert.equal(doc.getElementById('zen-chord-pill').textContent, 'g…');
  pressKey(doc, 't');
  assert.equal(activeId(), 'm3');

  // gT -> prev tab (m2)
  pressKey(doc, 'g');
  pressKey(doc, 'T');
  assert.equal(activeId(), 'm2');

  // 2gt -> 2nd tab (m3)
  pressKey(doc, '2');
  pressKey(doc, 'g');
  pressKey(doc, 't');
  assert.equal(activeId(), 'm3');

  // g< -> last visited (m2)
  pressKey(doc, 'g');
  pressKey(doc, '<');
  assert.equal(activeId(), 'm2');

  // > moves m2 right -> [m3, m2, m1]; < moves m2 back left -> [m2, m3, m1]
  pressKey(doc, '>');
  assert.deepEqual(tabIds(), ['m3', 'm2', 'm1']);
  pressKey(doc, '<');
  assert.deepEqual(tabIds(), ['m2', 'm3', 'm1']);

  // gs -> Stream, gd -> Diff, gc -> Chat
  pressKey(doc, 'g');
  pressKey(doc, 's');
  assert.ok(doc.getElementById('zen-timeline-list').classList.contains('is-stream-mode'));
  pressKey(doc, 'g');
  pressKey(doc, 'd');
  assert.equal(doc.getElementById('zen-diff-pane').hidden, false);
  assert.equal(doc.getElementById('zen-stage-strip').hidden, true);
  pressKey(doc, 'g');
  pressKey(doc, 'c');
  assert.equal(doc.getElementById('zen-diff-pane').hidden, true);
  assert.equal(doc.getElementById('zen-stage-strip').hidden, false);

  // Chords MUST be ignored when focus is inside #zen-chat-input (TEXTAREA)
  const chatInput = doc.getElementById('zen-chat-input');
  chatInput.focus();
  pressKey(doc, 'g', { target: chatInput });
  pressKey(doc, 't', { target: chatInput });
  assert.equal(activeId(), 'm2');
  doc.activeElement = doc.body;

  // gx on active running tab m2 refuses dismissal with banner
  pressKey(doc, 'g');
  pressKey(doc, 'x');
  assert.ok(tabIds().includes('m2'));
  assert.ok(banners.length > 0);

  // gx on finished tab m3 dismisses it
  ctrl.selectMission('m3');
  pressKey(doc, 'g');
  pressKey(doc, 'x');
  assert.ok(!tabIds().includes('m3'));

  ctrl.setVisible(false);
});

test('zen-controller: Chat/Stream/Diff sub-views, #zen-stage-strip telemetry, and terminal captured commands from activity', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen } = installTestEnv(t, {
    fetchHandler: async (url) => {
      if (url.includes('/v1/missions/m-fin/activity')) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            records: [
              {
                seq: 1,
                kind: 'tool_start',
                tool: 'run_command',
                at: '2026-12-21T11:45:00Z',
                input: { text: JSON.stringify({ CommandLine: 'go test ./internal/web/...' }) },
              },
              {
                seq: 2,
                kind: 'tool_end',
                tool: 'run_command',
                at: '2026-12-21T11:45:05Z',
                input: { text: JSON.stringify({ CommandLine: 'go test ./internal/web/...' }) },
              },
            ],
            next_after: 2,
          }),
        };
      }
      if (url.includes('/v1/missions/m-fin/changes')) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            files: [
              { path: 'internal/web/assets/app.js', status: 'M', additions: 40, deletions: 5, critical: true },
              { path: 'internal/web/web_test.go', status: 'M', additions: 25, deletions: 0, critical: false },
            ],
            additions: 65,
            deletions: 5,
          }),
        };
      }
      if (url.includes('/v1/files')) {
        return { ok: false, status: 404, json: async () => ({ error: 'stubbed in unit test' }) };
      }
      return { ok: true, status: 200, json: async () => ({ records: [], next_after: 0 }) };
    },
  });

  const missions = [
    {
      mission_id: 'm-fin',
      profile: 'claude',
      project: 'agentink',
      spec_id: 'INK-23',
      status: 'finished',
      shells: [],
      finished_shells: [],
      finished_at: '2026-12-21T11:46:00Z',
      updated_at: '2026-12-21T11:46:00Z',
    },
  ];
  const specs = [{ id: 'INK-23', project: 'agentink', step: 'Developer', status: 'doing' }];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getSpecs: () => specs,
    getProjects: () => [{ slug: 'agentink', name: 'AgentInk' }],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async () => ({}),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush(30);

  // In Chat: stage strip visible, shows INK-23 stage, captured command from activity, and compact changes summary
  const stageStrip = doc.getElementById('zen-stage-strip');
  assert.equal(stageStrip.hidden, false);
  const stripText = textOf(stageStrip);
  assert.match(stripText, /INK-23/);
  assert.match(stripText, /Developer/);
  assert.match(stripText, /go test \.\/internal\/web\/\.\.\./);
  assert.match(stripText, /\+65/);
  assert.match(stripText, /-5/);

  // Switch to Stream: stage strip stays visible
  viewZen.querySelector('[data-zen-subview="stream"]').click();
  assert.equal(stageStrip.hidden, false);
  assert.ok(doc.getElementById('zen-timeline-list').classList.contains('is-stream-mode'));

  // Click compact diff pill -> switches to Diff, hides stage strip, populates terminal commands list
  doc.getElementById('zen-stage-changes-btn').click();
  await flush(20);
  assert.equal(stageStrip.hidden, true);
  assert.equal(doc.getElementById('zen-diff-pane').hidden, false);
  assert.match(textOf(doc.getElementById('zen-diff-cmds-details')), /go test \.\/internal\/web\/\.\.\./);

  ctrl.setVisible(false);
});

test('zen-controller: Orders/{{var}} command picker inserts & selects placeholder, submits input, and enforces external read-only', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const sent = [];
  const focused = [];
  let launch = true;
  const { doc, viewZen } = installTestEnv(t);

  const missions = [
    { mission_id: 'm-run', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'awaiting_prompt', updated_at: '2026-12-21T11:59:00Z' },
    { mission_id: 'm-ext', profile: 'claude', project: 'alpha', status: 'running', runtime_kind: 'external', activity_state: 'working', updated_at: '2026-12-21T11:58:00Z' },
    { mission_id: 'm-wait', profile: 'claude', project: 'alpha', status: 'queued', waits_for: { reason: 'slots' }, updated_at: '2026-12-21T11:57:00Z' },
    { mission_id: 'm-lost', profile: 'claude', project: 'alpha', status: 'stopped', end_unconfirmed: true, runtime_kind: 'rex', handle: { block_id: 'b1' }, updated_at: '2026-12-21T11:56:00Z' },
  ];
  const orders = [
    {
      id: 'ord-review',
      name: 'Spec Review',
      role: 'Reviewer',
      tags: ['review'],
      prompt: 'Review {{spec_id}} and check {{gate}}.',
    },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getOrders: () => orders,
    getHubStatus: () => ({ agent_launch_enabled: launch }),
    sendMissionInput: async (missionId, payload) => {
      sent.push({ missionId, payload });
      return true;
    },
    stopMission: async () => {},
    focusMission: async (id) => focused.push(id),
    apiFetch: async () => ({}),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush();

  // Open command picker via button, pick the Order item -> inserts text without auto-sending and selects {{spec_id}}
  doc.getElementById('zen-cmd-picker-btn').click();
  const popover = doc.getElementById('zen-cmd-popover');
  assert.equal(popover.hidden, false);

  const orderBtn = popover.querySelectorAll('.zen-cmd-item').find((b) => textOf(b).includes('Spec Review'));
  assert.ok(orderBtn);
  orderBtn.click();

  const chatInput = doc.getElementById('zen-chat-input');
  assert.equal(chatInput.value, 'Review {{spec_id}} and check {{gate}}.');
  assert.equal(sent.length, 0, 'selecting Order must insert without auto-sending');
  const expectedStart = chatInput.value.indexOf('{{spec_id}}');
  assert.deepEqual(chatInput.selectionCalls.at(-1), [expectedStart, expectedStart + '{{spec_id}}'.length]);

  // Submit form -> calls sendMissionInput
  doc.getElementById('zen-composer-form').dispatchEvent({ type: 'submit' });
  await flush();
  assert.deepEqual(sent, [{ missionId: 'm-run', payload: 'Review {{spec_id}} and check {{gate}}.' }]);
  assert.equal(chatInput.value, '');

  const findButton = (label) => viewZen.querySelectorAll('button').find((n) => textOf(n) === label);
  const findStop = () => findButton('Stop');

  // Switch to external mission -> read-only composer with explicit reason
  ctrl.selectMission('m-ext');
  assert.equal(chatInput.disabled, true);
  assert.equal(doc.getElementById('zen-chat-send').disabled, true);
  assert.equal(doc.getElementById('zen-readonly-banner').hidden, false);
  assert.match(doc.getElementById('zen-readonly-reason').textContent, /external/i);
  assert.ok(!findButton('Focus'), 'its window is not one of Rex');

  ctrl.selectMission('m-wait');
  assert.match(doc.getElementById('zen-readonly-reason').textContent, /^Waits for a place/);

  launch = false;
  missions[2] = { ...missions[2], waits_for: { reason: 'launching_off' } };
  ctrl.selectMission('m-run');
  assert.ok(!findStop(), 'the hub would refuse');
  ctrl.selectMission('m-wait');
  assert.match(doc.getElementById('zen-readonly-reason').textContent, /launching agents is off/);
  assert.ok(findStop(), 'one that waits can be stopped with launching off');
  launch = true;

  const findReopen = () => doc.getElementById('zen-readonly-banner').children.find((n) => n.tagName === 'BUTTON');
  ctrl.selectMission('m-lost');
  assert.match(doc.getElementById('zen-readonly-reason').textContent, /agent may still run.*close its window first/i);
  assert.equal(findReopen().hidden, true);
  assert.ok(!findStop(), 'it has ended');
  findButton('Focus').click();
  assert.deepEqual(focused, ['m-lost'], 'its window is the one to close');
  ctrl.selectMission('m-run');
  launch = false;
  ctrl.selectMission('m-lost');
  assert.match(doc.getElementById('zen-readonly-reason').textContent, /agent may still run.*launching agents is on again/);

  ctrl.setVisible(false);
});

test('zen-controller: permission wait_keys (1–4 / escape) sends key payloads and protects digits 1–4', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const sent = [];
  const { doc, viewZen } = installTestEnv(t);

  const missions = [
    {
      mission_id: 'm-perm',
      profile: 'agy',
      project: 'alpha',
      status: 'running',
      activity_state: 'awaiting_permission',
      activity_tool: 'run_command',
      activity_detail: 'go test ./...',
      wait_keys: [
        { key: '1', label: '1 · Yes, run', tone: 'primary' },
        { key: '2', label: '2 · Always allow', tone: 'quiet' },
        { key: '3', label: '3 · Deny', tone: 'danger' },
        { key: '4', label: '4 · Edit', tone: 'quiet' },
        { key: 'escape', label: 'Esc', tone: 'quiet' },
      ],
      updated_at: '2026-12-21T11:59:00Z',
    },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    sendMissionInput: async (missionId, payload) => {
      sent.push({ missionId, payload });
      return true;
    },
    apiFetch: async () => ({}),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush();

  assert.equal(ctrl.isInPermissionContext(1), true);
  assert.equal(ctrl.isInPermissionContext(4), true);
  assert.equal(ctrl.isInPermissionContext(5), false);

  // Pressing '1' while awaiting_permission must NOT arm the Neovim count chord pill
  pressKey(doc, '1');
  assert.equal(doc.getElementById('zen-chord-pill').hidden, true);
  assert.equal(doc.getElementById('zen-chord-pill').textContent, '');

  const banner = doc.getElementById('zen-perm-banner');
  assert.ok(banner);
  const buttons = banner.querySelectorAll('.zen-perm-actions button');
  assert.equal(buttons.length, 5);
  buttons[0].click();
  await flush();
  assert.deepEqual(sent[0], { missionId: 'm-perm', payload: { key: '1' } });

  buttons[4].click();
  await flush();
  assert.deepEqual(sent[1], { missionId: 'm-perm', payload: { key: 'escape' } });

  ctrl.setVisible(false);
});

test('zen-controller: inline decision GET + fetchSeq stale guard, critical stamp validation, roundBanner, and unattached Inbox pill', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen } = installTestEnv(t);

  let resolveSlow;
  let resolveFast;
  const slowPromise = new Promise((r) => { resolveSlow = r; });
  const fastPromise = new Promise((r) => { resolveFast = r; });
  const postedAnswers = [];
  const answeredCallbacks = [];
  const openedDialogs = [];

  const missions = [
    { mission_id: 'm-slow', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'awaiting_prompt', updated_at: '2026-12-21T11:59:00Z' },
    { mission_id: 'm-fast', profile: 'agy', project: 'alpha', status: 'running', activity_state: 'awaiting_prompt', updated_at: '2026-12-21T11:58:00Z' },
  ];
  const pendingInbox = [
    { question_id: 'q-slow', mission_id: 'm-slow', project: 'alpha', title: 'Slow Question', critical: false },
    { question_id: 'q-fast', mission_id: 'm-fast', project: 'alpha', round_id: 'r-1', title: 'Critical Deploy?', critical: true },
    { question_id: 'q-fast-2', mission_id: 'm-fast', project: 'alpha', round_id: 'r-1', title: 'Second in round', critical: false },
    { question_id: 'q-orphan', project: 'beta', title: 'Unattached question', critical: false },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getPendingInbox: () => pendingInbox,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    openQuestionDialog: (qid) => openedDialogs.push(qid),
    onQuestionsAnswered: (items) => answeredCallbacks.push(items),
    apiFetch: async (url, init) => {
      if (url === '/v1/questions/q-slow') return slowPromise;
      if (url === '/v1/questions/q-fast') return fastPromise;
      if (url === '/v1/questions/q-fast/answer' && init?.method === 'POST') {
        postedAnswers.push(JSON.parse(init.body));
        return { ok: true };
      }
      return {};
    },
  });

  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);

  // Immediately switch to m-fast before q-slow resolves
  ctrl.selectMission('m-fast');

  // Resolve q-fast first (using real agentink-service api.Question envelope { question: { body, options } }),
  // then resolve stale q-slow afterwards
  resolveFast({
    question_id: 'q-fast',
    rev: 2,
    project: 'alpha',
    round_id: 'r-1',
    title: 'Critical Deploy?',
    critical: true,
    question: {
      body: 'Approve production rollout?',
      options: [
        { key: 'A', label: 'Roll out now' },
        { key: 'B', label: 'Hold' },
      ],
    },
  });
  await flush();
  assert.match(textOf(doc.getElementById('zen-decision-slot')), /Critical Deploy\?/);
  assert.match(textOf(doc.getElementById('zen-decision-slot')), /Approve production rollout\?/);
  assert.match(textOf(doc.getElementById('zen-decision-slot')), /Roll out now/);

  resolveSlow({
    question_id: 'q-slow',
    rev: 1,
    project: 'alpha',
    title: 'STALE SLOW QUESTION',
    critical: false,
    question: { body: 'Should never overwrite q-fast' },
  });
  await flush();
  const slotText = textOf(doc.getElementById('zen-decision-slot'));
  assert.match(slotText, /Critical Deploy\?/);
  assert.doesNotMatch(slotText, /STALE SLOW QUESTION/);

  // Round banner & Full round button
  const roundBanner = viewZen.querySelector('.zen-round-banner');
  assert.ok(roundBanner);
  assert.match(textOf(roundBanner), /Question 1 of 2 in round/);
  doc.getElementById('zen-full-round-btn').click();
  assert.deepEqual(openedDialogs, ['q-fast']);

  // Unattached Inbox pill
  const inboxPill = doc.getElementById('zen-inbox-pill');
  assert.equal(inboxPill.hidden, false);
  assert.match(textOf(inboxPill), /Inbox \(1\)/);
  inboxPill.click();
  assert.deepEqual(openedDialogs, ['q-fast', 'q-orphan']);

  // Critical stamp validation: selecting option A WITHOUT stamp fails validation
  const form = doc.getElementById(ZEN_DECISION_IDS.form);
  const optA = form.querySelector('input[name="choice"][value="A"]');
  assert.ok(optA);
  optA.checked = true;
  form.dispatchEvent({ type: 'submit' });
  await flush();
  assert.equal(postedAnswers.length, 0);
  const errBox = doc.getElementById(ZEN_DECISION_IDS.formError);
  assert.equal(errBox.hidden, false);
  assert.match(errBox.textContent, /Approve or Reject/i);

  // Selecting Approve stamp + submitting succeeds and calls onQuestionsAnswered
  const approveStamp = form.querySelector('input[name="stamp"][value="true"]');
  assert.ok(approveStamp);
  approveStamp.checked = true;
  form.dispatchEvent({ type: 'submit' });
  await flush();
  assert.equal(postedAnswers.length, 1);
  assert.equal(postedAnswers[0].question_rev, 2);
  assert.equal(postedAnswers[0].fields.stamp.value, true);
  assert.equal(answeredCallbacks.length, 1);

  ctrl.setVisible(false);
});

test('zen-controller: Diff mounts beside open Steward without closing it, exposes active snapshot, and inserts CodeMirror review', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen, workspace, stewardSheet } = installTestEnv(t, {
    fetchHandler: async (url) => {
      if (url.includes('/v1/missions/m-diff/changes')) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            files: [{ path: 'internal/web/assets/app.js', status: 'M', additions: 12, deletions: 2 }],
            additions: 12,
            deletions: 2,
          }),
        };
      }
      if (url.includes('/v1/files')) {
        return { ok: false, status: 404, json: async () => ({ error: 'stubbed in unit test' }) };
      }
      return { ok: true, status: 200, json: async () => ({ records: [], next_after: 0 }) };
    },
  });

  // Simulate open docked Steward beside Zen Mode
  workspace.classList.add('is-steward-open');
  stewardSheet.open = true;

  const missions = [
    {
      mission_id: 'm-diff',
      profile: 'claude',
      project: 'agentink',
      status: 'running',
      activity_state: 'working',
      activity_tool: 'run_command',
      shells: [{ command: 'just web-test', pid: 42, started_at: '2026-12-21T11:59:00Z' }],
      updated_at: '2026-12-21T11:59:00Z',
    },
  ];
  const pendingInbox = [
    { question_id: 'q-1', mission_id: 'm-diff', project: 'agentink', title: 'Confirm diff?', critical: false },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getPendingInbox: () => pendingInbox,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async () => ({
      question_id: 'q-1',
      rev: 1,
      title: 'Confirm diff?',
      raw: { body: 'Look good?' },
    }),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush(20);

  // Switch to Diff -> Steward MUST remain open and untouched
  viewZen.querySelector('[data-zen-subview="diff"]').click();
  await flush(20);
  assert.equal(doc.getElementById('zen-diff-pane').hidden, false);
  assert.ok(doc.getElementById('zen-diff-changes-host').querySelector('.mc-file[data-path="internal/web/assets/app.js"]'));
  assert.equal(stewardSheet.open, true);
  assert.equal(stewardSheet.closeCalled, false);
  assert.equal(workspace.classList.contains('is-steward-open'), true);

  // Steward snapshot & buildEstateContextSnapshot integration
  const snap = ctrl.getActiveMissionSnapshot();
  assert.equal(snap.mission_id, 'm-diff');
  assert.equal(snap.project, 'agentink');
  assert.equal(snap.profile, 'claude');
  assert.equal(snap.state, 'decision');
  assert.equal(snap.latest_command, 'just web-test');
  assert.equal(snap.pending_decisions.length, 1);

  const estateText = buildEstateContextSnapshot({
    getEstateSnapshot: () => ({
      activeView: 'village',
      projectFilter: 'agentink',
      projects: [{ slug: 'agentink' }],
      openQuestions: 1,
      specsCount: 3,
      activeMissions: 1,
      expeditionsCount: 0,
      zenMode: true,
      activeZenMission: snap,
    }),
  });
  assert.match(estateText, /Current UI view: zen/);
  assert.match(estateText, /Zen Mode: active \| Focused mission: m-diff/);
  assert.match(estateText, /Latest command: just web-test/);

  // CodeMirror review insertion routes into #zen-chat-input
  assert.equal(ctrl.insertIntoChat('Line 42: tighten error check'), true);
  assert.equal(doc.getElementById('zen-chat-input').value, 'Line 42: tighten error check');

  ctrl.setVisible(false);
});

test('zen-controller: the open Diff of a waiting mission is read again when it starts', async (t) => {
  let reads = 0;
  let readOther = 0;
  const { viewZen } = installTestEnv(t, {
    fetchHandler: async (url) => {
      if (url.includes('/v1/missions/m-wait/changes')) reads += 1;
      if (url.includes('/v1/missions/m-other/changes')) readOther += 1;
      return { ok: true, status: 200, json: async () => ({ files: [], records: [], next_after: 0 }) };
    },
  });
  const missions = [{ mission_id: 'm-wait', profile: 'claude', project: 'agentink', status: 'queued', updated_at: '2026-12-21T11:59:00Z' }];
  const ctrl = createZenController({
    rootEl: viewZen, storage: createMemoryStorage(), now: () => Date.parse('2026-12-21T12:00:00Z'),
    getMissions: () => missions, getPendingInbox: () => [], getHubStatus: () => ({ agent_launch_enabled: true }),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  viewZen.querySelector('[data-zen-subview="diff"]').click();
  await flush(20);
  const waiting = reads;
  ctrl.render();
  await flush(20);
  assert.equal(reads, waiting, 'nothing has changed');

  missions[0] = { ...missions[0], status: 'launching', started_at: '2026-12-21T12:00:01Z' };
  ctrl.render();
  await flush(20);
  assert.ok(reads > waiting, 'it has a list from now on');

  const started = reads;
  missions[0] = { ...missions[0], status: 'running' };
  ctrl.render();
  await flush(20);
  assert.equal(reads, started, 'a list that is there is not thrown away');

  missions.push({ ...missions[0], mission_id: 'm-other' });
  ctrl.render();
  ctrl.selectMission('m-other');
  viewZen.querySelector('[data-zen-subview="diff"]').click();
  await flush(20);
  const others = [reads, readOther];
  assert.ok(readOther > 0);
  ctrl.selectMission('m-wait');
  await flush(20);
  assert.ok(reads > others[0], 'each mission has a list of its own');
  ctrl.selectMission('m-other');
  await flush(20);
  assert.ok(readOther > others[1]);
});

test('zen-controller: handleEscape yields to open modal <dialog open> and leaves Diff & inline decision state untouched', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen, makeNode } = installTestEnv(t, {
    fetchHandler: async (url) => {
      if (url.includes('/v1/missions/m-esc/changes')) {
        return { ok: true, status: 200, json: async () => ({ files: [], additions: 0, deletions: 0 }) };
      }
      return { ok: true, status: 200, json: async () => ({ records: [], next_after: 0 }) };
    },
  });

  const modal = makeNode('dialog');
  modal.id = 'question-dialog';
  modal.open = true;
  doc.body.append(modal);

  const missions = [
    { mission_id: 'm-esc', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'awaiting_prompt', updated_at: '2026-12-21T11:59:00Z' },
  ];
  const pendingInbox = [
    { question_id: 'q-esc', mission_id: 'm-esc', project: 'alpha', title: 'Keep expanded?', critical: false },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getPendingInbox: () => pendingInbox,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async () => ({
      question_id: 'q-esc',
      rev: 1,
      title: 'Keep expanded?',
      raw: { body: 'Stay open while modal is open.', options: [{ key: 'A', label: 'Yes' }] },
    }),
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush(20);

  // While modal <dialog open> is open, handleEscape() returns false and does not collapse inline decision
  assert.ok(doc.getElementById(ZEN_DECISION_IDS.form));
  assert.equal(ctrl.handleEscape(), false);
  assert.ok(doc.getElementById(ZEN_DECISION_IDS.form));

  // Switch to Diff; with modal <dialog open>, handleEscape() still returns false and leaves Diff open
  viewZen.querySelector('[data-zen-subview="diff"]').click();
  await flush(10);
  assert.equal(doc.getElementById('zen-diff-pane').hidden, false);
  assert.equal(ctrl.handleEscape(), false);
  assert.equal(doc.getElementById('zen-diff-pane').hidden, false);

  // Once modal closes, handleEscape() closes Diff back to Chat
  modal.open = false;
  assert.equal(ctrl.handleEscape(), true);
  assert.equal(doc.getElementById('zen-diff-pane').hidden, true);
});

test('zen-controller: invalidateDecisions does not tear down active #zen-q-answer-form while typing', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen } = installTestEnv(t);
  let questionFetches = 0;

  const missions = [
    { mission_id: 'm-type', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'awaiting_prompt', updated_at: '2026-12-21T11:59:00Z' },
  ];
  const pendingInbox = [
    { question_id: 'q-type', mission_id: 'm-type', project: 'alpha', title: 'Choose architecture', critical: false },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getPendingInbox: () => pendingInbox,
    getHubStatus: () => ({ agent_launch_enabled: true }),
    apiFetch: async (url) => {
      if (url === '/v1/questions/q-type') {
        questionFetches += 1;
        return {
          question_id: 'q-type',
          rev: 1,
          title: 'Choose architecture',
          question: { body: 'Pick A or B.', options: [{ key: 'A', label: 'Option A' }, { key: 'B', label: 'Option B' }] },
        };
      }
      return {};
    },
  });
  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush(20);

  const formBefore = doc.getElementById(ZEN_DECISION_IDS.form);
  assert.ok(formBefore);
  const optA = formBefore.querySelector('input[name="choice"][value="A"]');
  const noteInput = doc.getElementById(ZEN_DECISION_IDS.noteInput);
  assert.ok(optA && noteInput);

  // User starts choosing and typing a note
  optA.checked = true;
  noteInput.focus();
  noteInput.value = 'Draft rationale in progress';
  noteInput.dispatchEvent({ type: 'input' });
  assert.equal(questionFetches, 1);

  // An unrelated QuestionAsked SSE triggers invalidateDecisions() followed by render()
  ctrl.invalidateDecisions();
  ctrl.render();
  await flush(20);

  // Form instance, checked option, and typed note MUST remain intact with zero teardown or refetch
  assert.equal(doc.getElementById(ZEN_DECISION_IDS.form), formBefore);
  assert.equal(doc.getElementById(ZEN_DECISION_IDS.noteInput).value, 'Draft rationale in progress');
  assert.equal(formBefore.querySelector('input[name="choice"][value="A"]').checked, true);
  assert.equal(questionFetches, 1);
});

test('zen-controller: selectMission({ ensureVisible: true }) widens project scope and activity updates live header + Steward', async (t) => {
  const nowMs = Date.parse('2026-12-21T12:00:00Z');
  const storage = createMemoryStorage();
  const { doc, viewZen } = installTestEnv(t, {
    fetchHandler: async (url) => {
      if (url.includes('/v1/missions/m-beta/activity')) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            records: [
              {
                seq: 1,
                kind: 'tool_start',
                tool: 'Bash',
                at: '2026-12-21T11:59:45Z',
                input: { text: JSON.stringify({ command: 'just web-test' }) },
              },
            ],
            next_after: 1,
            has_more: false,
          }),
        };
      }
      return { ok: true, status: 200, json: async () => ({ records: [], next_after: 0, has_more: false }) };
    },
  });
  const activeChanges = [];

  const missions = [
    { mission_id: 'm-alpha', profile: 'claude', project: 'alpha', status: 'running', activity_state: 'working', updated_at: '2026-12-21T11:59:30Z' },
    { mission_id: 'm-beta', profile: 'agy', project: 'beta', status: 'running', activity_state: 'working', updated_at: '2026-12-21T11:59:00Z' },
  ];

  const ctrl = createZenController({
    rootEl: viewZen,
    storage,
    now: () => nowMs,
    getMissions: () => missions,
    getProjects: () => [{ slug: 'alpha', name: 'Alpha' }, { slug: 'beta', name: 'Beta' }],
    getProjectFilter: () => 'alpha',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    onActiveMissionChange: () => activeChanges.push(ctrl.getActiveMissionSnapshot()),
    apiFetch: async () => ({}),
  });

  ctrl.bindEvents();
  t.after(() => ctrl.setVisible(false));
  ctrl.setVisible(true);
  await flush(20);

  // Scope down to project 'alpha' only
  const alphaScopeBtn = [...viewZen.querySelectorAll('#zen-scope-group button')].find((b) => textOf(b).includes('Alpha'));
  assert.ok(alphaScopeBtn);
  alphaScopeBtn.click();
  assert.equal(viewZen.querySelectorAll('#zen-tabbar .zen-tab').length, 1);

  // Launching m-beta calls selectMission('m-beta', { ensureVisible: true }) -> must widen scope and focus m-beta
  ctrl.selectMission('m-beta', { ensureVisible: true });
  await flush(40);

  assert.equal(viewZen.querySelectorAll('#zen-tabbar .zen-tab').length, 2);
  assert.equal(ctrl.getActiveMissionSnapshot()?.mission_id, 'm-beta');
  assert.equal(ctrl.getActiveMissionSnapshot()?.latest_command, 'just web-test');
  assert.match(textOf(doc.getElementById('zen-agent-header')), /just web-test/);
  assert.ok(activeChanges.some((s) => s?.mission_id === 'm-beta' && s?.latest_command === 'just web-test'));
});
