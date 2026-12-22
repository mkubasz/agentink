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

const { StewardPermissions, runStewardTurn } = await import('../assets/steward-agent.js');
const { createStewardController } = await import('../assets/steward.js');
const { createStewardProfileDialog } = await import('../assets/steward/profile-dialog.js');
const { STEWARD_I18N } = await import('../assets/steward/i18n.js');

function createNode(tag = 'div', ns = '') {
  const classes = new Set();
  const listenersByType = new Map();
  const node = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    namespaceURI: ns || 'http://www.w3.org/1999/xhtml',
    attributes: {},
    children: [],
    childNodes: [],
    dataset: {},
    style: { setProperty() {} },
    options: [],
    value: '',
    textContent: '',
    hidden: false,
    disabled: false,
    open: false,
    checked: false,
    _popoverOpen: false,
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
      if (k === 'id') this.id = String(v);
      if (k === 'class') this.className = String(v);
      if (k === 'value') this.value = String(v);
      if (k === 'selected') this.selected = true;
    },
    getAttribute(k) {
      return this.attributes[k] ?? null;
    },
    removeAttribute(k) {
      delete this.attributes[k];
    },
    append(...nodes) {
      for (const n of nodes) {
        if (n === null || n === undefined || n === false) continue;
        const child = typeof n === 'string' ? { nodeType: 3, textContent: n } : n;
        this.children.push(child);
        if (this.tagName === 'SELECT' && child.tagName === 'OPTION') {
          this.options.push(child);
          if (child.selected || this.options.length === 1) this.value = child.value;
        }
      }
      this.childNodes = this.children;
    },
    appendChild(n) {
      this.append(n);
      return n;
    },
    replaceChildren(...nodes) {
      this.children = [];
      if (this.tagName === 'SELECT') this.options = [];
      this.append(...nodes);
    },
    listeners: {},
    addEventListener(type, fn) {
      this.listeners[type] = fn;
      const list = listenersByType.get(type) ?? [];
      list.push(fn);
      listenersByType.set(type, list);
    },
    dispatchEvent(evt) {
      for (const fn of listenersByType.get(evt.type) ?? []) fn(evt);
    },
    matches(sel) {
      if (sel === ':popover-open') return this._popoverOpen;
      return false;
    },
    showPopover() { this._popoverOpen = true; this.open = true; },
    hidePopover() { this._popoverOpen = false; this.open = false; },
    show() { this.open = true; },
    showModal() { this.open = true; },
    close() { this.open = false; this._popoverOpen = false; },
    querySelector(sel) { return findFirst(this, sel); },
    querySelectorAll(sel) { return findAll(this, sel); },
    contains: () => false,
    focus() {},
  };
  return node;
}

function findAll(root, sel, out = []) {
  for (const child of root?.children ?? []) {
    if (child.nodeType !== 1) continue;
    const match =
      (sel.startsWith('#') && (child.id === sel.slice(1) || child.attributes.id === sel.slice(1))) ||
      (sel.startsWith('.') && sel.slice(1).split('.').every((c) => child.classList.contains(c))) ||
      (child.tagName === sel.toUpperCase());
    if (match) out.push(child);
    findAll(child, sel, out);
  }
  return out;
}

function findFirst(root, sel) {
  return findAll(root, sel)[0] ?? null;
}

function sseResponse(chunks) {
  const payload = chunks.map((c) => `data: ${JSON.stringify(c)}\n\n`).join('');
  const encoder = new TextEncoder();
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(encoder.encode(payload));
      controller.close();
    },
  });
  return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

function installStewardDOM(t) {
  const ids = [
    'steward-sheet', 'steward-fab', 'steward-topbar-btn', 'app-workspace',
    'steward-quick-bar', 'steward-composer-model', 'steward-composer-hint',
    'steward-messages', 'steward-input', 'steward-send-btn', 'steward-stop-btn',
    'steward-clear-btn', 'steward-close-btn', 'steward-context-tray',
    'steward-decision-prompts', 'settings-body-steward', 'settings-body-providers', 'settings-body-hub',
  ];
  const byId = new Map(ids.map((id) => {
    const tag = id === 'steward-composer-model' ? 'select' : id.includes('dialog') || id === 'steward-sheet' ? 'dialog' : 'div';
    const n = createNode(tag);
    n.setAttribute('id', id);
    return [id, n];
  }));

  const winListeners = new Map();
  const prevDoc = globalThis.document;
  const prevWin = globalThis.window;
  const prevHTML = globalThis.HTMLElement;
  const prevNode = globalThis.Node;

  globalThis.Node = Object;
  globalThis.HTMLElement = class {};
  globalThis.document = {
    documentElement: { lang: 'en', style: { setProperty() {} } },
    body: createNode('body'),
    createElement: (tag) => createNode(tag),
    createElementNS: (ns, tag) => createNode(tag, ns),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => {
      if (byId.has(id)) return byId.get(id);
      for (const root of byId.values()) {
        const found = findFirst(root, `#${id}`);
        if (found) return found;
      }
      return null;
    },
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
  };
  globalThis.window = {
    innerWidth: 1440,
    localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    addEventListener(type, fn) {
      const list = winListeners.get(type) ?? [];
      list.push(fn);
      winListeners.set(type, list);
    },
    dispatchEvent(evt) {
      for (const fn of winListeners.get(evt.type) ?? []) fn(evt);
    },
  };

  t.after(() => {
    globalThis.document = prevDoc;
    globalThis.window = prevWin;
    globalThis.HTMLElement = prevHTML;
    globalThis.Node = prevNode;
  });

  return {
    $: (id) => globalThis.document.getElementById(id),
    dispatchWindow: (type) => globalThis.window.dispatchEvent({ type }),
  };
}

test('INK-20 T10: runStewardTurn sends session_id and delta_messages on warm ReAct iterations without duplicating prior history', async (t) => {
  const requests = [];
  let callNum = 0;
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    requests.push({ url, body: JSON.parse(opts.body) });
    callNum += 1;
    if (callNum === 1) {
      return sseResponse([
        { type: 'tool_use_end', tool_call: { id: 'c1', name: 'list_projects', arguments: {} } },
        { type: 'done', session_mode: 'warm' },
      ]);
    }
    return sseResponse([
      { type: 'text_delta', text: 'Found 1 project.' },
      { type: 'done', session_mode: 'warm' },
    ]);
  });

  const permissions = new StewardPermissions('autonomous');
  let bootstrapped = false;
  const res = await runStewardTurn({
    sessionId: 'tab-session-abc12345',
    bootstrapped,
    onBootstrapped: (v) => { bootstrapped = v; },
    task: 'List projects',
    history: [{ role: 'user', content: 'prev q' }, { role: 'assistant', content: 'prev a' }],
    systemPrompt: 'sys',
    contextSnapshot: 'ctx',
    tools: [{ name: 'list_projects', description: 'List', parameters: {} }],
    providerId: 'claude-cli',
    model: 'haiku',
    effort: 'low',
    temperature: 0.2,
    permissions,
    isWriteTool: () => false,
    describeTool: () => 'List projects',
    executeTool: async () => ({ success: true, data: ['agentink'] }),
    onEvent: () => {},
  });

  assert.equal(res.stopped, 'done');
  assert.equal(bootstrapped, true);
  assert.equal(requests.length, 2);

  // Iteration 0 (cold start): sends session_id + full messages, no delta_messages.
  assert.equal(requests[0].body.session_id, 'tab-session-abc12345');
  assert.equal(requests[0].body.delta_messages, undefined, 'cold start must not send delta_messages');

  // Iteration 1 (warm ReAct step): sends same session_id + ONLY new tool result in delta_messages, alongside full fallback messages.
  assert.equal(requests[1].body.session_id, 'tab-session-abc12345');
  assert.ok(Array.isArray(requests[1].body.delta_messages), 'warm ReAct iteration must send delta_messages');
  assert.equal(requests[1].body.delta_messages.length, 1);
  assert.equal(requests[1].body.delta_messages[0].role, 'tool');
  assert.equal(requests[1].body.delta_messages[0].tool_call_id, 'c1');

  // Follow-up turn (already bootstrapped): sends ONLY the new user message in delta_messages.
  callNum = 1; // next call returns text immediately
  await runStewardTurn({
    sessionId: 'tab-session-abc12345',
    bootstrapped: true,
    onBootstrapped: (v) => { bootstrapped = v; },
    task: 'And how many missions?',
    history: [{ role: 'user', content: 'List projects' }, { role: 'assistant', content: 'Found 1 project.' }],
    systemPrompt: 'sys',
    contextSnapshot: 'ctx',
    tools: [],
    providerId: 'claude-cli',
    model: 'haiku',
    effort: 'low',
    temperature: 0.2,
    permissions,
    isWriteTool: () => false,
    describeTool: () => '',
    executeTool: async () => ({ success: true }),
    onEvent: () => {},
  });

  assert.equal(requests.length, 3);
  assert.equal(requests[2].body.session_id, 'tab-session-abc12345');
  assert.deepEqual(requests[2].body.delta_messages, [{ role: 'user', content: 'And how many missions?' }]);
});

test('INK-20 T10: drawer hide keeps session warm, while stopRun, clearChat, quick selectors, and pagehide close old_id with JSON Content-Type and rotate session_id', async (t) => {
  const { $, dispatchWindow } = installStewardDOM(t);
  const fetchCalls = [];
  t.mock.method(globalThis, 'fetch', async (url, opts = {}) => {
    fetchCalls.push({ url, method: opts.method, headers: opts.headers, keepalive: opts.keepalive, body: opts.body });
    if (String(url).includes('/close')) {
      return Response.json({ closed: true });
    }
    return sseResponse([{ type: 'text_delta', text: 'OK' }, { type: 'done', session_mode: 'warm' }]);
  });

  const ctrl = createStewardController({
    apiFetch: async (url) => {
      if (url === '/v1/steward/config') {
        return {
          enabled: true,
          name: 'Estate Steward',
          language: 'en',
          active_provider: 'claude-cli',
          permission_mode: 'ask',
          providers: [
            { id: 'claude-cli', label: 'Claude', kind: 'cli', enabled: true, available: true, model: 'haiku', models: ['haiku', 'sonnet'], effort: 'low' },
            { id: 'agy-cli', label: 'Agy', kind: 'cli', enabled: true, available: true, model: 'gemini-4-carbon-low', models: ['gemini-4-carbon-low'], effort: 'low' },
          ],
        };
      }
      return {};
    },
    renderMarkdown: (s) => s,
    getEstateSnapshot: () => ({ activeView: 'village', projectFilter: '' }),
  });

  ctrl.bindEvents();
  await ctrl.loadConfig();

  const sid1 = ctrl.getSessionId();
  assert.match(sid1, /^[A-Za-z0-9_-]{8,128}$/, 'must generate valid per-tab session_id');

  // Hiding the Steward drawer (X / Esc / Cmd+.) MUST keep session_id warm and NOT call /close.
  ctrl.openSheet();
  ctrl.closeSheet();
  assert.equal(ctrl.getSessionId(), sid1, 'closeSheet must keep session_id unchanged');
  assert.equal(fetchCalls.filter((c) => c.url.includes('/close')).length, 0, 'closeSheet must NOT close warm session');

  // stopRun() MUST close sid1 and rotate immediately to sid2.
  ctrl.stopRun();
  const sid2 = ctrl.getSessionId();
  assert.notEqual(sid2, sid1, 'stopRun must rotate session_id');
  const close1 = fetchCalls.find((c) => c.url === `/v1/steward/sessions/${sid1}/close`);
  assert.ok(close1, 'stopRun must POST /v1/steward/sessions/{old_id}/close');
  assert.equal(close1.headers['Content-Type'], 'application/json');

  // clearChat() MUST close sid2 and rotate immediately to sid3.
  ctrl.clearChat();
  const sid3 = ctrl.getSessionId();
  assert.notEqual(sid3, sid2, 'clearChat must rotate session_id');
  assert.ok(fetchCalls.some((c) => c.url === `/v1/steward/sessions/${sid2}/close`), 'clearChat must close old_id');

  // Changing #steward-composer-model, #steward-quick-provider, #steward-quick-model, #steward-quick-effort MUST close and rotate.
  const composerModel = $('steward-composer-model');
  composerModel.value = 'sonnet';
  composerModel.onchange({ target: composerModel });
  const sid4 = ctrl.getSessionId();
  assert.notEqual(sid4, sid3, '#steward-composer-model change must rotate session_id');
  assert.ok(fetchCalls.some((c) => c.url === `/v1/steward/sessions/${sid3}/close`));

  const quickProv = $('steward-quick-provider');
  quickProv.value = 'agy-cli';
  quickProv.listeners.change({ target: quickProv });
  const sid5 = ctrl.getSessionId();
  assert.notEqual(sid5, sid4, '#steward-quick-provider change must rotate session_id');
  assert.ok(fetchCalls.some((c) => c.url === `/v1/steward/sessions/${sid4}/close`));

  const quickEffort = $('steward-quick-effort');
  quickEffort.value = 'high';
  quickEffort.listeners.change({ target: quickEffort });
  const sid6 = ctrl.getSessionId();
  assert.notEqual(sid6, sid5, '#steward-quick-effort change must rotate session_id');
  assert.ok(fetchCalls.some((c) => c.url === `/v1/steward/sessions/${sid5}/close`));

  // pagehide MUST send POST /v1/steward/sessions/{id}/close with keepalive:true & Content-Type: application/json.
  dispatchWindow('pagehide');
  const unloadClose = fetchCalls.find((c) => c.url === `/v1/steward/sessions/${sid6}/close`);
  assert.ok(unloadClose, 'pagehide must call /v1/steward/sessions/{id}/close');
  assert.equal(unloadClose.keepalive, true);
  assert.equal(unloadClose.headers['Content-Type'], 'application/json');
  assert.equal(unloadClose.body, '{}');
});

test('INK-20 T10: profile-dialog Test skips saveProvider when unchanged, saves when edited, and DELETE includes JSON Content-Type', async (t) => {
  const { $ } = installStewardDOM(t);
  const apiCalls = [];
  const state = {
    config: {
      active_provider: 'claude-cli',
      providers: [
        {
          id: 'claude-cli',
          label: 'Claude CLI',
          kind: 'cli',
          builtin: true,
          enabled: true,
          available: true,
          binary: 'claude',
          config_dir: '~/.claude',
          model: 'haiku',
          effort: 'low',
          settings_file: '',
          extra_args: [],
        },
        {
          id: 'custom-api',
          label: 'Custom API',
          kind: 'openai',
          builtin: false,
          enabled: true,
          available: true,
          base_url: 'http://127.0.0.1:1234/v1',
          model: 'qwen',
          effort: '',
          account_id: '',
        },
      ],
    },
    activeProfileTab: 'providers',
    selectedProviderId: 'claude-cli',
    selectedModel: 'haiku',
    selectedEffort: 'low',
    testResultByProvider: new Map(),
  };

  const dlg = createStewardProfileDialog({
    state,
    host: {
      apiFetch: async (url, opts = {}) => {
        apiCalls.push({ url, method: opts.method || 'GET', headers: opts.headers });
        if (url === '/v1/steward/test') return { ok: true, latency_ms: 42, message: 'OK' };
        return {};
      },
    },
    permissions: new StewardPermissions('ask'),
    tr: () => STEWARD_I18N.en,
    activeProviderObj: () => state.config.providers[0],
    applyLanguage: () => {},
    syncLocalizedChrome: () => {},
    renderSheetHeaderControls: () => {},
    renderSheetMessages: () => {},
    loadConfig: async () => {},
  });

  dlg.mountSettings({
    steward: $('settings-body-steward'),
    providers: $('settings-body-providers'),
    hub: $('settings-body-hub'),
  });
  const body = $('settings-body-providers');
  const buttons = findAll(body, 'button');
  const claudeTestBtn = buttons.find((b) => b.textContent === 'Test');
  assert.ok(claudeTestBtn, 'must render Test button');

  // Unchanged provider: Test MUST NOT call PUT /v1/steward/providers/claude-cli!
  await claudeTestBtn.listeners.click();
  assert.equal(apiCalls.filter((c) => c.method === 'PUT').length, 0, 'unchanged Test must skip saveProvider PUT');
  assert.equal(apiCalls.filter((c) => c.url === '/v1/steward/test').length, 1);

  // Edited provider: Test MUST call PUT before POST /v1/steward/test.
  apiCalls.length = 0;
  const inputs = findAll(body, 'input');
  const modelInput = inputs.find((i) => i.value === 'haiku');
  assert.ok(modelInput);
  modelInput.value = 'sonnet';
  const testBtn2 = findAll(body, 'button').find((b) => b.textContent === 'Test');
  await testBtn2.listeners.click();
  assert.equal(apiCalls[0].method, 'PUT');
  assert.equal(apiCalls[0].url, '/v1/steward/providers/claude-cli');
  assert.equal(apiCalls[1].url, '/v1/steward/test');

  // Custom provider DELETE sends Content-Type: application/json.
  apiCalls.length = 0;
  const deleteBtn = findAll(body, 'button').find((b) => b.textContent === 'Delete');
  assert.ok(deleteBtn, 'custom provider must have Delete button');
  await deleteBtn.listeners.click();
  const delCall = apiCalls.find((c) => c.method === 'DELETE');
  assert.ok(delCall);
  assert.equal(delCall.headers?.['Content-Type'], 'application/json');
});
