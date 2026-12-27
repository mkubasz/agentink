import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

import {
  createStewardTools,
  describeStewardTool,
  isStewardWriteTool,
} from '../assets/steward-tools.js';
import {
  createStewardVizStudio,
  resolveVizSpotlightTarget,
} from '../assets/steward/viz-modal.js';
import {
  createVillageController,
  defaultVillageLayout,
  getBlueprint,
} from '../assets/app/village.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ASSETS_DIR = path.resolve(__dirname, '../assets');

/* ---------------- Minimal strict-CSP DOM shim for controller unit tests ---------------- */

function createFakeDOM() {
  class FakeClassList {
    constructor(el) {
      this._el = el;
      this._set = new Set();
    }
    _syncFromString(str) {
      this._set = new Set(String(str || '').split(/\s+/).filter(Boolean));
    }
    add(...cls) {
      for (const c of cls) if (c) this._set.add(c);
    }
    remove(...cls) {
      for (const c of cls) this._set.delete(c);
    }
    toggle(c, force) {
      if (force === undefined) {
        if (this._set.has(c)) {
          this._set.delete(c);
          return false;
        }
        this._set.add(c);
        return true;
      }
      if (force) {
        this._set.add(c);
        return true;
      }
      this._set.delete(c);
      return false;
    }
    contains(c) {
      return this._set.has(c);
    }
    toString() {
      return [...this._set].join(' ');
    }
  }

  class FakeNode {
    constructor(nodeType) {
      this.nodeType = nodeType;
      this.parentNode = null;
      this.childNodes = [];
    }
  }

  class FakeText extends FakeNode {
    constructor(data) {
      super(3);
      this.data = String(data ?? '');
    }
    get textContent() {
      return this.data;
    }
    set textContent(v) {
      this.data = String(v ?? '');
    }
  }

  class FakeElement extends FakeNode {
    constructor(tagName) {
      super(1);
      this.tagName = String(tagName).toUpperCase();
      this.attributes = new Map();
      this.style = {};
      this.classList = new FakeClassList(this);
      this.listeners = new Map();
      this.hidden = false;
      this.disabled = false;
      this.open = false;
      this.value = '';
      this.dataset = new Proxy({}, {
        get: (_, prop) => {
          const attr = 'data-' + String(prop).replace(/[A-Z]/g, (m) => '-' + m.toLowerCase());
          return this.attributes.get(attr);
        },
        set: (_, prop, val) => {
          const attr = 'data-' + String(prop).replace(/[A-Z]/g, (m) => '-' + m.toLowerCase());
          this.attributes.set(attr, String(val));
          return true;
        },
        deleteProperty: (_, prop) => {
          const attr = 'data-' + String(prop).replace(/[A-Z]/g, (m) => '-' + m.toLowerCase());
          this.attributes.delete(attr);
          return true;
        },
      });
    }
    get id() {
      return this.attributes.get('id') || '';
    }
    set id(v) {
      this.attributes.set('id', String(v));
    }
    get className() {
      return this.classList.toString();
    }
    set className(v) {
      this.classList._syncFromString(v);
      this.attributes.set('class', this.classList.toString());
    }
    get textContent() {
      return this.childNodes.map((c) => c.textContent).join('');
    }
    set textContent(v) {
      this.childNodes = [];
      if (v !== '' && v !== null && v !== undefined) {
        const t = new FakeText(v);
        t.parentNode = this;
        this.childNodes.push(t);
      }
    }
    setAttribute(k, v) {
      const key = String(k);
      const val = String(v);
      if (key === 'class') this.classList._syncFromString(val);
      this.attributes.set(key, val);
    }
    getAttribute(k) {
      return this.attributes.has(k) ? this.attributes.get(k) : null;
    }
    removeAttribute(k) {
      this.attributes.delete(k);
    }
    hasAttribute(k) {
      return this.attributes.has(k);
    }
    append(...nodes) {
      for (const n of nodes) {
        if (n === null || n === undefined || n === false) continue;
        const child = typeof n === 'string' || typeof n === 'number' ? new FakeText(n) : n;
        child.parentNode = this;
        this.childNodes.push(child);
      }
    }
    appendChild(n) {
      this.append(n);
      return n;
    }
    replaceChildren(...nodes) {
      for (const c of this.childNodes) c.parentNode = null;
      this.childNodes = [];
      this.append(...nodes);
    }
    contains(other) {
      if (other === this) return true;
      for (const c of this.childNodes) {
        if (c === other || (c instanceof FakeElement && c.contains(other))) return true;
      }
      return false;
    }
    addEventListener(type, fn) {
      const key = String(type).toLowerCase();
      if (!this.listeners.has(key)) this.listeners.set(key, []);
      this.listeners.get(key).push(fn);
    }
    dispatchEvent(ev) {
      const event = {
        type: ev.type,
        target: ev.target || this,
        currentTarget: this,
        defaultPrevented: false,
        stopPropagation() {},
        preventDefault() {
          this.defaultPrevented = true;
        },
        ...ev,
      };
      for (const fn of this.listeners.get(String(ev.type).toLowerCase()) || []) {
        fn(event);
      }
      return !event.defaultPrevented;
    }
    click() {
      this.dispatchEvent({ type: 'click', target: this });
    }
    showModal() {
      this.open = true;
    }
    close() {
      this.open = false;
    }
    scrollIntoView() {}
    getClientRects() {
      return [{ width: 100, height: 40 }];
    }
    _matchesSingle(sel) {
      const s = sel.trim();
      if (!s) return false;
      // Split tag, #id, .classes, [attr="val"] / [attr]
      let rest = s;
      const attrs = [];
      rest = rest.replace(/\[([^\]=]+)(?:=(?:"([^"]*)"|'([^']*)'|([^\]]*)))?\]/g, (_, name, v1, v2, v3) => {
        attrs.push([name.trim(), v1 ?? v2 ?? v3 ?? null]);
        return '';
      });
      const idMatch = rest.match(/#([A-Za-z0-9_-]+)/);
      if (idMatch) {
        if (this.id !== idMatch[1]) return false;
        rest = rest.replace(idMatch[0], '');
      }
      const classes = [];
      rest = rest.replace(/\.([A-Za-z0-9_-]+)/g, (_, cls) => {
        classes.push(cls);
        return '';
      });
      const tag = rest.trim();
      if (tag && tag !== '*' && this.tagName !== tag.toUpperCase()) return false;
      for (const cls of classes) {
        if (!this.classList.contains(cls)) return false;
      }
      for (const [k, v] of attrs) {
        if (!this.attributes.has(k)) return false;
        if (v !== null && this.attributes.get(k) !== v) return false;
      }
      return true;
    }
    matches(selector) {
      return String(selector)
        .split(',')
        .some((part) => this._matchesSingle(part));
    }
    querySelectorAll(selector) {
      const out = [];
      const walk = (node) => {
        for (const c of node.childNodes) {
          if (c instanceof FakeElement) {
            if (c.matches(selector)) out.push(c);
            walk(c);
          }
        }
      };
      walk(this);
      return out;
    }
    querySelector(selector) {
      return this.querySelectorAll(selector)[0] || null;
    }
  }

  const root = new FakeElement('html');
  root.lang = 'en';
  const body = new FakeElement('body');
  root.append(body);

  const doc = {
    documentElement: root,
    body,
    activeElement: null,
    createElement: (tag) => new FakeElement(tag),
    createElementNS: (_ns, tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeText(text),
    getElementById: (id) => root.querySelector(`#${id}`),
    querySelector: (sel) => root.querySelector(sel),
    querySelectorAll: (sel) => root.querySelectorAll(sel),
  };

  return { doc, FakeElement, FakeNode, FakeText };
}

function makeElBuilder(doc) {
  return (tag, attrs = {}, ...children) => {
    const node = doc.createElement(tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === 'class') node.className = v;
      else if (k === 'dataset') Object.assign(node.dataset, v);
      else if (k === 'style') Object.assign(node.style, v);
      else if (k.startsWith('on') && typeof v === 'function') node.addEventListener(k.slice(2).toLowerCase(), v);
      else if (k === 'checked' || k === 'disabled' || k === 'selected' || k === 'required' || k === 'readOnly') node[k] = Boolean(v);
      else node.setAttribute(k, String(v));
    }
    for (const c of children) {
      if (c === null || c === undefined || c === false) continue;
      node.append(typeof c === 'string' ? doc.createTextNode(c) : c);
    }
    return node;
  };
}

function withFakeGlobals(fn) {
  const { doc, FakeNode } = createFakeDOM();
  const prevDoc = globalThis.document;
  const prevNode = globalThis.Node;
  const prevWin = globalThis.window;
  const prevCSS = globalThis.CSS;
  globalThis.document = doc;
  globalThis.Node = FakeNode;
  globalThis.window = {
    matchMedia: () => ({ matches: false }),
    confirm: () => true,
  };
  globalThis.CSS = {
    escape: (s) => String(s).replace(/([^a-zA-Z0-9_-])/g, '\\$1'),
  };
  const restore = () => {
    if (prevDoc === undefined) delete globalThis.document;
    else globalThis.document = prevDoc;
    if (prevNode === undefined) delete globalThis.Node;
    else globalThis.Node = prevNode;
    if (prevWin === undefined) delete globalThis.window;
    else globalThis.window = prevWin;
    if (prevCSS === undefined) delete globalThis.CSS;
    else globalThis.CSS = prevCSS;
  };
  try {
    const out = fn(doc);
    if (out && typeof out.then === 'function') {
      return out.finally(restore);
    }
    restore();
    return out;
  } catch (err) {
    restore();
    throw err;
  }
}

/* ==================== 1. Steward spotlight_in_panel & navigate_to_view ==================== */

test('steward-tools: spotlight_in_panel is registered as non-mutating and navigate_to_view includes all 9 views', () => {
  assert.equal(isStewardWriteTool('spotlight_in_panel'), false);
  assert.equal(isStewardWriteTool('navigate_to_view'), false);

  const tools = createStewardTools({ apiFetch: async () => ({}) });
  const byName = new Map(tools.map((t) => [t.name, t]));

  const spot = byName.get('spotlight_in_panel');
  assert.ok(spot, 'spotlight_in_panel tool must be defined');
  const types = spot.parameters?.properties?.target_type?.enum || [];
  for (const required of ['building', 'spec', 'mission', 'question', 'decision', 'plan', 'order', 'view']) {
    assert.ok(types.includes(required), `target_type enum must include ${required}`);
  }
  assert.ok(spot.parameters?.properties?.id, 'id parameter must exist');
  assert.ok(spot.parameters?.properties?.project, 'project parameter must exist');
  assert.ok(spot.parameters?.properties?.label, 'label parameter must exist');

  const nav = byName.get('navigate_to_view');
  assert.ok(nav, 'navigate_to_view tool must be defined');
  const navViews = nav.parameters?.properties?.view?.enum || [];
  for (const v of ['world', 'village', 'kanban', 'missions', 'inbox', 'plans', 'orders', 'scout', 'knowledge']) {
    assert.ok(navViews.includes(v), `navigate_to_view enum must include ${v}`);
  }

  assert.match(describeStewardTool('spotlight_in_panel', { target_type: 'spec', id: 'INK-12', project: 'agentink' }), /INK-12/);
});

test('steward-tools: spotlight_in_panel validates arguments, invokes async host.spotlight, and reports not-found cleanly', async () => {
  const calls = [];
  const tools = createStewardTools({
    apiFetch: async () => ({}),
    spotlight: async (target) => {
      calls.push(target);
      if (target.id === 'MISSING-99') {
        return { success: false, error: 'Spotlight target not found: spec MISSING-99' };
      }
      return {
        success: true,
        data: {
          view: target.targetType === 'view' ? target.view : 'kanban',
          target_type: target.target_type,
          id: target.id,
          selector: `.spec-card[data-spec-id="${target.id}"]`,
        },
      };
    },
  });
  const spot = tools.find((t) => t.name === 'spotlight_in_panel');

  // Invalid target_type
  const badType = await spot.execute({ target_type: 'unknown', id: 'X' });
  assert.equal(badType.success, false);
  assert.match(badType.error, /target_type/i);
  assert.equal(calls.length, 0);

  // Missing entity id
  const missingId = await spot.execute({ target_type: 'spec', id: '   ' });
  assert.equal(missingId.success, false);
  assert.match(missingId.error, /id/i);
  assert.equal(calls.length, 0);

  // Invalid view target
  const badView = await spot.execute({ target_type: 'view', view: 'nope' });
  assert.equal(badView.success, false);
  assert.equal(calls.length, 0);

  // Successful entity spotlight
  const ok = await spot.execute({ target_type: 'spec', id: 'INK-12', project: 'agentink', label: 'INK-12' });
  assert.equal(ok.success, true);
  assert.equal(ok.target_type, 'spec');
  assert.equal(ok.id, 'INK-12');
  assert.equal(ok.view, 'kanban');
  assert.equal(ok.selector, '.spec-card[data-spec-id="INK-12"]');
  assert.equal(ok.data.id, 'INK-12');
  assert.equal(calls[0].targetType, 'spec');
  assert.equal(calls[0].target_type, 'spec');
  assert.equal(calls[0].project, 'agentink');
  assert.equal(calls[0].label, 'INK-12');

  // View spotlight accepts either id or view
  const okView = await spot.execute({ target_type: 'view', id: 'orders' });
  assert.equal(okView.success, true);
  assert.equal(okView.view, 'orders');
  assert.equal(calls[1].view, 'orders');

  // Structured not-found — never silently claims success
  const notFound = await spot.execute({ target_type: 'spec', id: 'MISSING-99' });
  assert.equal(notFound.success, false);
  assert.match(notFound.error, /not found/i);
});

/* ==================== 2. Viz Studio resolveVizSpotlightTarget & UI ==================== */

test('viz-modal: resolveVizSpotlightTarget maps api.KnowledgeNode variants accurately', () => {
  // Decision from question (explicit or omitted source_kind)
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'Q-1', kind: 'decision', source_kind: 'question', project: 'agentink' }, 'graph', 'village'),
    { targetType: 'decision', target_type: 'decision', id: 'Q-1', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'Q-2', kind: 'decision', project: 'agentink' }, 'graph', 'village'),
    { targetType: 'decision', target_type: 'decision', id: 'Q-2', project: 'agentink' },
  );

  // Decision from spec_doc -> spec
  assert.deepEqual(
    resolveVizSpotlightTarget(
      { id: 'D-spec', raw: { id: 'D-spec', kind: 'decision', source_kind: 'spec_doc', spec_id: 'INK-12', project: 'agentink' } },
      'graph',
      'village',
    ),
    { targetType: 'spec', target_type: 'spec', id: 'INK-12', project: 'agentink' },
  );

  // Decision from mission_log -> mission
  assert.deepEqual(
    resolveVizSpotlightTarget(
      { id: 'D-m', raw: { id: 'D-m', kind: 'decision', source_kind: 'mission_log', mission_id: '01M999', project: 'agentink' } },
      'graph',
      'village',
    ),
    { targetType: 'mission', target_type: 'mission', id: '01M999', project: 'agentink' },
  );

  // Cluster & spec nodes -> spec
  assert.deepEqual(
    resolveVizSpotlightTarget(
      { id: 'cl-1', raw: { id: 'cl-1', kind: 'cluster', spec_id: 'INK-12', project: 'agentink' } },
      'graph',
      'village',
    ),
    { targetType: 'spec', target_type: 'spec', id: 'INK-12', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget(
      { id: 'INK-9', raw: { id: 'INK-9', kind: 'spec', project: 'agentink' } },
      'graph',
      'village',
    ),
    { targetType: 'spec', target_type: 'spec', id: 'INK-9', project: 'agentink' },
  );

  // Mission node -> mission
  assert.deepEqual(
    resolveVizSpotlightTarget(
      { id: 'M-5', raw: { id: 'M-5', kind: 'mission', mission_id: '01M5', project: 'agentink' } },
      'graph',
      'village',
    ),
    { targetType: 'mission', target_type: 'mission', id: '01M5', project: 'agentink' },
  );
});

test('viz-modal: resolveVizSpotlightTarget maps fallback topology IDs and view fallbacks', () => {
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'q:Q-42', kind: 'critical', raw: { question_id: 'Q-42', project: 'agentink' } }, 'graph', 'kanban'),
    { targetType: 'decision', target_type: 'decision', id: 'Q-42', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 's:agentink:INK-12', kind: 'spec', raw: { id: 'INK-12', project: 'agentink' } }, 'graph', 'kanban'),
    { targetType: 'spec', target_type: 'spec', id: 'INK-12', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'm:01MXYZ', kind: 'mission', raw: { mission_id: '01MXYZ', project: 'agentink' } }, 'graph', 'kanban'),
    { targetType: 'mission', target_type: 'mission', id: '01MXYZ', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'p:agentink:dogfooding-hub', raw: { id: 'dogfooding-hub', project: 'agentink' } }, 'impact', 'plans'),
    { targetType: 'plan', target_type: 'plan', id: 'dogfooding-hub', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'b:b-forge', raw: { project: 'agentink' } }, 'graph', 'village'),
    { targetType: 'building', target_type: 'building', id: 'b-forge', project: 'agentink' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 'custom-node', raw: { building_id: 'b-posthouse', project: 'agentink' } }, 'graph', 'village'),
    { targetType: 'building', target_type: 'building', id: 'b-posthouse', project: 'agentink' },
  );

  // Canvas mode & unselected fallback -> active view
  assert.deepEqual(
    resolveVizSpotlightTarget({ id: 's:agentink:INK-12', raw: { id: 'INK-12', project: 'agentink' } }, 'canvas', 'orders'),
    { targetType: 'view', target_type: 'view', id: 'orders', view: 'orders' },
  );
  assert.deepEqual(
    resolveVizSpotlightTarget(null, 'graph', ''),
    { targetType: 'view', target_type: 'view', id: 'village', view: 'village' },
  );
});

test('viz-modal: Highlight in Panel targets selected precedent/impact/graph entity and closes modal', () => {
  withFakeGlobals((doc) => {
    const dlg = doc.createElement('dialog');
    dlg.id = 'steward-viz-dialog';
    const body = doc.createElement('div');
    body.id = 'viz-studio-body';
    const spotBtn = doc.createElement('button');
    spotBtn.id = 'viz-spotlight-btn';
    dlg.append(body, spotBtn);
    doc.body.append(dlg);

    const spotlightCalls = [];
    const studio = createStewardVizStudio({
      host: {
        apiFetch: async () => ({ nodes: [], edges: [] }),
        renderMarkdown: () => [],
        spotlight: async (target) => {
          spotlightCalls.push(target);
          return { success: true };
        },
        getEstateSnapshot: () => ({
          activeView: 'kanban',
          projectFilter: 'agentink',
          projects: [{ slug: 'agentink' }],
          pendingQuestions: [{ question_id: 'Q-77', title: 'Approve Q77?', project: 'agentink', status: 'asked' }],
          inbox: [],
          specs: [{ id: 'INK-12', title: 'Orders & Plans', project: 'agentink', column: 'Developer', status: 'doing' }],
          missions: [{ mission_id: 'M-11', profile: 'agy', prompt: 'Build T6', project: 'agentink', status: 'running' }],
          plans: [{ id: 'dogfooding-hub', title: 'Dogfooding Hub', project: 'agentink', done_count: 1, total_count: 3 }],
        }),
      },
      appendRenderedMarkdown: () => {},
    });
    studio.bindEvents();

    // 1. Precedents mode: clicking a row selects that decision -> spotlight targets it
    studio.open({ mode: 'precedents' });
    assert.equal(dlg.open, true);
    const precRow = body.querySelector('.viz-table-row');
    assert.ok(precRow, 'precedents row should render');
    precRow.click();
    assert.equal(precRow.classList.contains('is-selected'), true);
    spotBtn.click();
    assert.equal(dlg.open, false);
    assert.equal(spotlightCalls.length, 1);
    assert.equal(spotlightCalls[0].targetType, 'decision');
    assert.equal(spotlightCalls[0].id, 'Q-77');

    // 2. Impact mode: clicking a spec card selects it -> spotlight targets spec
    studio.open({ mode: 'impact' });
    const specCard = body.querySelector('.viz-impact-card[data-viz-entity-id="s:agentink:INK-12"]');
    assert.ok(specCard, 'impact spec card should carry data-viz-entity-id');
    specCard.click();
    spotBtn.click();
    assert.equal(spotlightCalls.length, 2);
    assert.equal(spotlightCalls[1].targetType, 'spec');
    assert.equal(spotlightCalls[1].id, 'INK-12');
    assert.equal(spotlightCalls[1].project, 'agentink');

    // 3. Canvas mode: falls back cleanly to active view
    studio.open({ mode: 'canvas' });
    spotBtn.click();
    assert.equal(spotlightCalls.length, 3);
    assert.equal(spotlightCalls[2].targetType, 'view');
    assert.equal(spotlightCalls[2].id, 'kanban');
  });
});

/* ==================== 3. Village DOM hooks & focusBuilding ==================== */

test('app/village: renders data-building-id/kind and focusBuilding selects exact ID or kind', () => {
  withFakeGlobals((doc) => {
    const stage = doc.createElement('div');
    stage.id = 'village-stage';
    const mobileHost = doc.createElement('div');
    mobileHost.id = 'village-mobile-buildings';
    const inspector = doc.createElement('div');
    inspector.id = 'building-inspector';
    doc.body.append(stage, mobileHost, inspector);

    const layout = defaultVillageLayout();
    const state = {
      selectedBuildingId: 'b-forge',
      movingBuildingId: null,
      buildMode: false,
      buildTool: 'place',
      selectedBlueprint: 'library',
    };
    const proj = { slug: 'agentink', name: 'AgentInk', type: 'go' };

    const ctrl = createVillageController({
      state,
      el: makeElBuilder(doc),
      svgEl: (tag, attrs = {}, ...children) => {
        const n = doc.createElementNS('http://www.w3.org/2000/svg', tag);
        for (const [k, v] of Object.entries(attrs)) {
          if (v !== undefined && v !== null && v !== false) n.setAttribute(k, String(v));
        }
        for (const c of children) if (c) n.append(c);
        return n;
      },
      showBanner: () => {},
      getActiveVillageProject: () => proj,
      getVillageLayout: () => layout,
      saveVillageLayout: () => {},
      projectTaskTotals: () => ({ done: 1, total: 2, remaining: 1, pct: 50, blocked: 0, critical: 0 }),
      getBuildingMetrics: (_p, bld) => ({
        kind: getBlueprint(bld.type).kind,
        count: 0,
        total: 0,
        pct: 0,
        badgeText: '0',
        blocked: false,
        working: false,
        queued: false,
        specs: [],
        questions: [],
        missions: [],
        activeMissions: [],
      }),
      isWaitingMission: () => false,
      missionActivityLabel: () => '',
      renderInlineMarkdown: (s) => [s],
      renderMissionRow: () => doc.createElement('div'),
      openMissionDialog: () => {},
      openQuestionDialog: () => {},
      openSpecDialog: () => {},
      selectProjectFilter: () => {},
      refreshAll: async () => {},
      switchView: () => {},
    });

    ctrl.renderVillageView();

    const forgeBtn = stage.querySelector('.iso-building[data-building-id="b-forge"]');
    assert.ok(forgeBtn, 'desktop building must carry data-building-id');
    assert.equal(forgeBtn.dataset.buildingKind, 'stage');
    assert.equal(forgeBtn.dataset.buildingType, 'forge');

    const postChip = mobileHost.querySelector('.village-mobile-chip[data-building-id="b-posthouse"]');
    assert.ok(postChip, 'mobile building chip must carry data-building-id');
    assert.equal(postChip.dataset.buildingKind, 'inbox');

    // Focus by exact building id
    const focusedPost = ctrl.focusBuilding('b-posthouse');
    assert.ok(focusedPost, 'focusBuilding must return matching DOM element');
    assert.equal(focusedPost.dataset.buildingId, 'b-posthouse');
    assert.equal(state.selectedBuildingId, 'b-posthouse');
    assert.match(inspector.textContent, /Post House/);

    // Focus by building kind / type via selectBuilding alias
    const focusedGarrison = ctrl.selectBuilding('garrison');
    assert.ok(focusedGarrison, 'selectBuilding must match by building kind/type');
    assert.equal(focusedGarrison.dataset.buildingId, 'b-garrison');
    assert.equal(state.selectedBuildingId, 'b-garrison');
    assert.match(inspector.textContent, /Garrison/);

    // Unknown building returns null and does not overwrite selection
    const missing = ctrl.focusBuilding('does-not-exist');
    assert.equal(missing, null);
    assert.equal(state.selectedBuildingId, 'b-garrison');
  });
});

/* ==================== 4. Inbox DOM hooks & revealItem / selectQuestion ==================== */

test('app/inbox: renders data-question-id across tabs/groupings and revealItem/selectQuestion focuses row & pane', async () => {
  // Narrow resolver hook strictly for untouched sibling transitive modules (question-dialog.js, mission-timeline.js)
  const hook = registerHooks({
    resolve(specifier, context, nextResolve) {
      if (specifier.startsWith('/assets/')) {
        const abs = path.join(ASSETS_DIR, specifier.slice('/assets/'.length));
        return { shortCircuit: true, url: pathToFileURL(abs).href };
      }
      return nextResolve(specifier, context);
    },
  });

  try {
    const { createInboxView } = await import('../assets/app/inbox.js');

    await withFakeGlobals(async (doc) => {
      const split = doc.createElement('div');
      split.id = 'inbox-split';
      const sections = doc.createElement('div');
      sections.id = 'inbox-sections';
      const pane = doc.createElement('div');
      pane.id = 'inbox-detail-pane';
      pane.hidden = true;
      split.append(sections, pane);
      doc.body.append(split);

      const questions = [
        { question_id: 'Q-101', title: 'First open question', kind: 'decision', project: 'agentink', spec_id: 'INK-12', status: 'asked', critical: false },
        { question_id: 'Q-202', title: 'Answered decision', kind: 'decision', project: 'agentink', spec_id: 'INK-11', status: 'confirmed', critical: false, words: 'A — Ship it' },
      ];
      const state = {
        view: 'inbox',
        project: '',
        inboxStatus: 'all',
        groupBy: 'spec',
        inbox: questions,
        worldPendingInbox: [questions[0]],
        hubStatus: { agent_launch_enabled: false },
        roundDrafts: {},
      };

      const inbox = createInboxView({
        state,
        el: makeElBuilder(doc),
        apiFetch: async (url) => {
          const id = decodeURIComponent(url.split('/').pop());
          return questions.find((q) => q.question_id === id) || questions[0];
        },
        showBanner: () => {},
        refreshAll: async () => {},
        groupItems: (rows, keyFn) => {
          const out = {};
          for (const r of rows) {
            const k = keyFn(r);
            (out[k] ||= []).push(r);
          }
          return out;
        },
        renderInlineMarkdown: (s) => [s],
        waitingMissions: () => [{ mission_id: 'M-wait-1', profile: 'agy', project: 'agentink', status: 'running', activity_state: 'awaiting_prompt' }],
        missionActivityLabel: () => 'waiting for you',
        openQuestionDialog: async () => {},
        focusMission: async () => {},
        sendMissionInput: async () => true,
        openMissionTimeline: () => {},
        getMissionsController: () => null,
        switchView: () => {},
      });

      // Check across pending / answered / all AND grouped vs flat
      for (const [status, groupBy, subset] of [
        ['pending', 'spec', [questions[0]]],
        ['answered', 'all', [questions[1]]],
        ['all', 'spec', questions],
        ['all', 'all', questions],
      ]) {
        state.inboxStatus = status;
        state.groupBy = groupBy;
        state.inbox = subset;
        inbox.renderInbox();
        for (const q of subset) {
          const row = sections.querySelector(`.inbox-item[data-question-id="${q.question_id}"]`);
          assert.ok(row, `Expected data-question-id="${q.question_id}" under status=${status}, groupBy=${groupBy}`);
        }
      }

      // selectQuestion / focusQuestion / revealItem reveals row and opens inline split pane
      const revealed = inbox.selectQuestion('Q-202');
      assert.ok(revealed, 'selectQuestion must return matching inbox item');
      assert.equal(revealed.dataset.questionId, 'Q-202');
      assert.equal(split.classList.contains('has-detail'), true);
      assert.equal(pane.hidden, false);

      // Waiting mission reveal fallback
      const revealedMission = inbox.revealItem({ questionId: 'M-wait-1', missionId: 'M-wait-1' });
      assert.ok(revealedMission, 'revealItem should find waiting mission by missionId');
      assert.equal(revealedMission.dataset.missionId, 'M-wait-1');

      // Missing question returns null
      assert.equal(inbox.revealItem({ questionId: 'Q-does-not-exist' }), null);
    });
  } finally {
    hook.deregister();
  }
});

/* ==================== 5. Static Hygiene: Relative ESM Imports & Strict CSP ==================== */

test('hygiene: owned T6 JS files use relative ESM imports and zero forbidden CSP sinks', () => {
  const ownedFiles = [
    'steward-tools.js',
    'steward/viz-modal.js',
    'app/village.js',
    'app/inbox.js',
  ];
  const forbiddenSinks = ['innerHTML', 'outerHTML', 'insertAdjacentHTML', 'document.write', '.cssText'];
  const rootAssetImportRE = /\bfrom\s+['"]\/assets\//;
  const setAttrStyleRE = /setAttribute\(\s*['"]style['"]/;
  const stringStylePropRE = /\bstyle\s*:\s*['"`]/;

  for (const rel of ownedFiles) {
    const src = fs.readFileSync(path.join(ASSETS_DIR, rel), 'utf8');
    assert.equal(rootAssetImportRE.test(src), false, `${rel} must not use root-relative /assets/ imports`);
    for (const sink of forbiddenSinks) {
      assert.equal(src.includes(sink), false, `${rel} must not contain forbidden CSP sink ${sink}`);
    }
    assert.equal(setAttrStyleRE.test(src), false, `${rel} must not call setAttribute('style', ...)`);
    assert.equal(stringStylePropRE.test(src), false, `${rel} must not pass string style properties`);
  }
});
