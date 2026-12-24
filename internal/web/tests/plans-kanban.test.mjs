import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  DEFAULT_WORKFLOW,
  findWorkflowStage,
  visibleSpecTags,
  workflowStagesForSpecs,
} from '../assets/app/workflow-metrics.js';
import { h } from '../assets/core/dom.js';
import {
  apiHealthToCssClass,
  buildCreatePlanPayload,
  buildPatchPlanPayload,
  createKanbanPlansViews,
  cssHealthToApiValue,
  effectivePlanHealth,
  isValidPlanSlug,
  normalizeApiPlanHealth,
  slugifyPlanTitle,
} from '../assets/app/kanban-plans.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ASSETS_DIR = path.resolve(__dirname, '../assets');

/* ---------------- Minimal zero-dependency DOM shim for node --test ---------------- */

function toKebab(camel) {
  return camel.replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`);
}

function toCamel(kebab) {
  return kebab.replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
}

function createFakeDOM(lang = 'en') {
  class FakeTextNode {
    constructor(text, ownerDocument) {
      this.nodeType = 3;
      this.data = String(text);
      this.ownerDocument = ownerDocument;
      this.parentNode = null;
    }
    get textContent() {
      return this.data;
    }
    set textContent(v) {
      this.data = String(v);
    }
  }

  class FakeElement {
    constructor(tagName, ownerDocument) {
      this.nodeType = 1;
      this.tagName = String(tagName).toUpperCase();
      this.ownerDocument = ownerDocument;
      this.parentNode = null;
      this.childNodes = [];
      this._attrs = new Map();
      this._listeners = new Map();
      this._classes = new Set();
      this._value = '';
      this.hidden = false;
      this.disabled = false;
      this.checked = false;
      this.selected = false;
      this.open = false;
      this.focused = false;
      this.style = {
        setProperty(k, v) {
          this[k] = String(v);
        },
      };
      this.classList = {
        add: (...cls) => {
          for (const c of cls) if (c) this._classes.add(c);
          this._attrs.set('class', [...this._classes].join(' '));
        },
        remove: (...cls) => {
          for (const c of cls) this._classes.delete(c);
          this._attrs.set('class', [...this._classes].join(' '));
        },
        toggle: (c, force) => {
          const on = force === undefined ? !this._classes.has(c) : Boolean(force);
          if (on) this._classes.add(c);
          else this._classes.delete(c);
          this._attrs.set('class', [...this._classes].join(' '));
          return on;
        },
        contains: (c) => this._classes.has(c),
      };
      this.dataset = new Proxy(
        {},
        {
          get: (_t, prop) => {
            if (typeof prop !== 'string') return undefined;
            return this._attrs.get(`data-${toKebab(prop)}`);
          },
          set: (_t, prop, val) => {
            if (typeof prop === 'string') {
              this._attrs.set(`data-${toKebab(prop)}`, String(val));
            }
            return true;
          },
          ownKeys: () =>
            [...this._attrs.keys()]
              .filter((k) => k.startsWith('data-'))
              .map((k) => toCamel(k.slice(5))),
          getOwnPropertyDescriptor: () => ({ enumerable: true, configurable: true }),
        },
      );
    }

    get id() {
      return this._attrs.get('id') || '';
    }
    set id(v) {
      this._attrs.set('id', String(v));
    }

    get className() {
      return [...this._classes].join(' ');
    }
    set className(v) {
      this._classes = new Set(String(v || '').split(/\s+/).filter(Boolean));
      this._attrs.set('class', [...this._classes].join(' '));
    }

    get children() {
      return this.childNodes.filter((n) => n.nodeType === 1);
    }

    get options() {
      if (this.tagName !== 'SELECT') return [];
      return this.children.filter((c) => c.tagName === 'OPTION');
    }

    get value() {
      if (this.tagName === 'SELECT') {
        const opts = this.options;
        if (this._value !== '' && opts.some((o) => o.value === this._value)) {
          return this._value;
        }
        const sel = opts.find((o) => o.selected);
        if (sel) return sel.value;
        return opts[0]?.value ?? this._value;
      }
      return this._value;
    }
    set value(v) {
      const str = String(v ?? '');
      this._value = str;
      if (this.tagName === 'SELECT') {
        for (const o of this.options) {
          o.selected = o.value === str;
        }
      }
    }

    get textContent() {
      return this.childNodes.map((c) => c.textContent).join('');
    }
    set textContent(v) {
      this.childNodes = [];
      const str = String(v ?? '');
      if (str) {
        this.appendChild(new FakeTextNode(str, this.ownerDocument));
      }
    }

    setAttribute(k, v) {
      const key = String(k);
      const val = String(v);
      this._attrs.set(key, val);
      if (key === 'class') this.className = val;
      if (key === 'value') this.value = val;
      if (key === 'hidden') this.hidden = true;
      if (key === 'disabled') this.disabled = true;
      if (key === 'selected') this.selected = true;
    }

    getAttribute(k) {
      return this._attrs.has(k) ? this._attrs.get(k) : null;
    }

    hasAttribute(k) {
      return this._attrs.has(k);
    }

    removeAttribute(k) {
      this._attrs.delete(k);
      if (k === 'hidden') this.hidden = false;
      if (k === 'disabled') this.disabled = false;
    }

    appendChild(child) {
      if (!child) return child;
      child.parentNode = this;
      this.childNodes.push(child);
      if (this.tagName === 'SELECT' && child.tagName === 'OPTION' && child.selected) {
        this._value = child.value;
      }
      return child;
    }

    append(...nodes) {
      for (const n of nodes) {
        if (n === null || n === undefined) continue;
        if (typeof n === 'string' || typeof n === 'number') {
          this.appendChild(new FakeTextNode(String(n), this.ownerDocument));
        } else {
          this.appendChild(n);
        }
      }
    }

    replaceChildren(...nodes) {
      this.childNodes = [];
      if (this.tagName === 'SELECT') this._value = '';
      this.append(...nodes);
    }

    contains(node) {
      if (node === this) return true;
      for (const c of this.childNodes) {
        if (c === node || (c.nodeType === 1 && c.contains(node))) return true;
      }
      return false;
    }

    focus() {
      this.focused = true;
      this.ownerDocument.activeElement = this;
    }

    showModal() {
      this.open = true;
      this.hidden = false;
    }

    close() {
      this.open = false;
    }

    addEventListener(type, fn) {
      const key = String(type).toLowerCase();
      if (!this._listeners.has(key)) this._listeners.set(key, []);
      this._listeners.get(key).push(fn);
    }

    dispatchEvent(event) {
      const ev = typeof event === 'string' ? { type: event } : { ...event };
      ev.type = String(ev.type || '').toLowerCase();
      ev.target = ev.target || this;
      ev.currentTarget = this;
      ev.defaultPrevented = false;
      ev.preventDefault = () => {
        ev.defaultPrevented = true;
      };
      const fns = this._listeners.get(ev.type) || [];
      for (const fn of fns) {
        fn(ev);
      }
      return !ev.defaultPrevented;
    }

    click() {
      this.dispatchEvent({ type: 'click' });
    }

    querySelector(sel) {
      return this.querySelectorAll(sel)[0] || null;
    }

    querySelectorAll(sel) {
      const parts = String(sel)
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const out = [];
      const seen = new Set();
      const visit = (node) => {
        for (const child of node.children) {
          for (const part of parts) {
            if (!seen.has(child) && matchesSelectorChain(child, part)) {
              seen.add(child);
              out.push(child);
              break;
            }
          }
          visit(child);
        }
      };
      visit(this);
      return out;
    }
  }

  function matchesSimple(el, simple) {
    let rest = simple.trim();
    if (!rest) return false;
    // Tag prefix
    const tagMatch = rest.match(/^[a-zA-Z][a-zA-Z0-9-]*/);
    if (tagMatch) {
      if (el.tagName !== tagMatch[0].toUpperCase()) return false;
      rest = rest.slice(tagMatch[0].length);
    }
    while (rest.length > 0) {
      if (rest[0] === '#') {
        const m = rest.match(/^#([a-zA-Z0-9_-]+)/);
        if (!m || el.id !== m[1]) return false;
        rest = rest.slice(m[0].length);
      } else if (rest[0] === '.') {
        const m = rest.match(/^\.([a-zA-Z0-9_-]+)/);
        if (!m || !el.classList.contains(m[1])) return false;
        rest = rest.slice(m[0].length);
      } else if (rest[0] === '[') {
        const m = rest.match(/^\[([a-zA-Z0-9_-]+)(?:=["']?([^"'\]]*)["']?)?\]/);
        if (!m) return false;
        const [, attr, expected] = m;
        if (expected === undefined) {
          if (attr === 'open') {
            if (!el.open && !el.hasAttribute('open')) return false;
          } else if (!el.hasAttribute(attr)) {
            return false;
          }
        } else if (el.getAttribute(attr) !== expected) {
          return false;
        }
        rest = rest.slice(m[0].length);
      } else {
        return false;
      }
    }
    return true;
  }

  function matchesSelectorChain(el, selector) {
    const tokens = selector.trim().split(/\s+/);
    if (!matchesSimple(el, tokens[tokens.length - 1])) return false;
    let cur = el.parentNode;
    for (let i = tokens.length - 2; i >= 0; i -= 1) {
      let matched = false;
      while (cur && cur.nodeType === 1) {
        if (matchesSimple(cur, tokens[i])) {
          matched = true;
          cur = cur.parentNode;
          break;
        }
        cur = cur.parentNode;
      }
      if (!matched) return false;
    }
    return true;
  }

  const doc = {
    documentElement: null,
    body: null,
    activeElement: null,
    _listeners: new Map(),
    createElement(tag) {
      return new FakeElement(tag, doc);
    },
    createTextNode(txt) {
      return new FakeTextNode(txt, doc);
    },
    getElementById(id) {
      return doc.body.querySelector(`#${id}`);
    },
    querySelector(sel) {
      return doc.body.querySelector(sel);
    },
    querySelectorAll(sel) {
      return doc.body.querySelectorAll(sel);
    },
    addEventListener(type, fn) {
      const key = String(type).toLowerCase();
      if (!doc._listeners.has(key)) doc._listeners.set(key, []);
      doc._listeners.get(key).push(fn);
    },
  };
  doc.documentElement = new FakeElement('html', doc);
  doc.documentElement.lang = lang;
  doc.body = new FakeElement('body', doc);
  doc.documentElement.appendChild(doc.body);
  return doc;
}

function installPanelSkeleton(doc) {
  const mk = (tag, id, cls = '') => {
    const node = doc.createElement(tag);
    if (id) node.id = id;
    if (cls) node.className = cls;
    return node;
  };

  // Global project filter
  const projFilter = mk('select', 'project-filter');
  projFilter.append(mk('option', '', ''), mk('option', '', ''));
  projFilter.children[0].value = '';
  projFilter.children[1].value = 'agentink';
  doc.body.appendChild(projFilter);

  // View: Kanban
  const viewKanban = mk('section', 'view-kanban', 'view-panel');
  const layoutBoardBtn = mk('button', '', 'seg-btn is-active');
  layoutBoardBtn.dataset.kanbanLayout = 'board';
  const layoutListBtn = mk('button', '', 'seg-btn');
  layoutListBtn.dataset.kanbanLayout = 'list';
  const banner = mk('div', '', 'quest-board-banner');
  const sub = mk('p', 'quest-workflow-sub');
  const emptyHint = mk('div', 'kanban-empty-hint');
  const dock = mk('div', 'kanban-collapsed-dock', 'kanban-collapsed-dock');
  dock.hidden = true;
  const workspace = mk('div', '', 'quest-board-workspace');
  const gridWrap = mk('div', '', 'quest-board-grid-wrap');
  const board = mk('div', 'kanban-board', 'kanban-board');
  const peek = mk('aside', 'kanban-peek', 'kanban-peek');
  peek.hidden = true;
  gridWrap.appendChild(board);
  workspace.append(gridWrap, peek);
  viewKanban.append(layoutBoardBtn, layoutListBtn, banner, sub, emptyHint, dock, workspace);
  doc.body.appendChild(viewKanban);

  // View: Plans
  const viewPlans = mk('section', 'view-plans', 'view-panel');
  const plansNewBtn = mk('button', 'plans-new-btn', 'btn btn-primary btn-sm');
  const plansStrip = mk('div', 'plans-strip', 'plans-strip');
  const plansList = mk('div', 'plans-list', 'plans-list');
  const detailRoot = mk('div', 'plan-detail-root', 'plan-detail-root');
  viewPlans.append(plansNewBtn, plansStrip, plansList, detailRoot);
  doc.body.appendChild(viewPlans);

  // Dialog: #plan-create-dialog
  const dialog = mk('dialog', 'plan-create-dialog', 'sheet-dialog plan-create-dialog');
  const form = mk('form', 'plan-create-form', 'answer-form plan-create-form');
  const emptyNotice = mk('div', 'plan-create-empty-notice', 'form-error plan-create-notice');
  emptyNotice.hidden = true;
  const projectSel = mk('select', 'plan-create-project', 'select-compact');
  const titleInput = mk('input', 'plan-create-title', 'text-input');
  const idInput = mk('input', 'plan-create-id', 'text-input plan-slug-input');
  const healthSel = mk('select', 'plan-create-health', 'select-compact');
  for (const val of ['', 'on_track', 'at_risk', 'off_track']) {
    const opt = mk('option');
    opt.value = val;
    opt.textContent = val || 'Auto (computed)';
    healthSel.appendChild(opt);
  }
  const summaryInput = mk('textarea', 'plan-create-summary', 'text-area');
  const errorBox = mk('div', 'plan-create-error', 'form-error');
  errorBox.hidden = true;
  const submitBtn = mk('button', 'plan-create-submit-btn', 'btn btn-primary');
  submitBtn.type = 'submit';
  const cancelBtn = mk('button', 'plan-create-cancel-btn', 'btn btn-quiet');
  cancelBtn.type = 'button';
  form.append(emptyNotice, projectSel, titleInput, idInput, healthSel, summaryInput, errorBox, cancelBtn, submitBtn);
  dialog.appendChild(form);
  doc.body.appendChild(dialog);

  return {
    dock,
    board,
    peek,
    plansNewBtn,
    plansStrip,
    detailRoot,
    dialog,
    form,
    emptyNotice,
    projectSel,
    titleInput,
    idInput,
    healthSel,
    summaryInput,
    errorBox,
    submitBtn,
  };
}

function groupItems(items, keyFn) {
  const out = {};
  for (const item of items) {
    const k = keyFn(item);
    if (!out[k]) out[k] = [];
    out[k].push(item);
  }
  return out;
}

function withFakeDOM(lang, fn) {
  const prevDoc = globalThis.document;
  const prevStorageDesc = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const store = new Map();
  globalThis.document = createFakeDOM(lang);
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    writable: true,
    value: {
      getItem: (k) => (store.has(k) ? store.get(k) : null),
      setItem: (k, v) => store.set(k, String(v)),
      removeItem: (k) => store.delete(k),
    },
  });
  const cleanup = () => {
    globalThis.document = prevDoc;
    if (prevStorageDesc) {
      Object.defineProperty(globalThis, 'localStorage', prevStorageDesc);
    } else {
      delete globalThis.localStorage;
    }
  };
  try {
    const result = fn(globalThis.document);
    if (result && typeof result.then === 'function') {
      return result.finally(cleanup);
    }
    cleanup();
    return result;
  } catch (err) {
    cleanup();
    throw err;
  }
}

/* ---------------- 1. Pure Helpers ---------------- */

test('kanban-plans pure helpers: slugifyPlanTitle and isValidPlanSlug', () => {
  assert.equal(slugifyPlanTitle('Q2 Release Roadmap'), 'q2-release-roadmap');
  assert.equal(slugifyPlanTitle('  Plan wdrożenia łodzi 2026! '), 'plan-wdrozenia-lodzi-2026');
  assert.equal(slugifyPlanTitle('---Hello___World---'), 'hello-world');
  assert.equal(slugifyPlanTitle(''), '');

  const longTitle = `${'alpha-'.repeat(15)}omega`;
  const longSlug = slugifyPlanTitle(longTitle);
  assert.ok(longSlug.length <= 64, `expected <= 64 chars, got ${longSlug.length}`);
  assert.ok(!longSlug.endsWith('-'), 'slug must not end with hyphen after truncation');
  assert.equal(isValidPlanSlug(longSlug), true);

  assert.equal(isValidPlanSlug('q2-release-roadmap'), true);
  assert.equal(isValidPlanSlug('a'), true);
  assert.equal(isValidPlanSlug('../escape'), false);
  assert.equal(isValidPlanSlug('UpperCase'), false);
  assert.equal(isValidPlanSlug('with spaces'), false);
  assert.equal(isValidPlanSlug('-leading-hyphen'), false);
  assert.equal(isValidPlanSlug(''), false);
});

test('kanban-plans pure helpers: health mapping and effectivePlanHealth (D4 / Q4=A)', () => {
  assert.equal(apiHealthToCssClass('on_track'), 'on-track');
  assert.equal(apiHealthToCssClass('at_risk'), 'at-risk');
  assert.equal(apiHealthToCssClass('off_track'), 'off-track');
  assert.equal(apiHealthToCssClass(''), '');
  assert.equal(apiHealthToCssClass('invalid'), '');

  assert.equal(cssHealthToApiValue('on-track'), 'on_track');
  assert.equal(cssHealthToApiValue('at-risk'), 'at_risk');
  assert.equal(cssHealthToApiValue('off-track'), 'off_track');
  assert.equal(cssHealthToApiValue(''), '');

  assert.equal(normalizeApiPlanHealth('  AT_RISK '), 'at_risk');
  assert.equal(normalizeApiPlanHealth('off-track'), 'off_track');
  assert.equal(normalizeApiPlanHealth('bogus'), '');

  // Explicit health overrides auto-computed counts
  const explicit = effectivePlanHealth('on_track', { blockedCount: 3, openQuestionsCount: 2, criticalQuestionsCount: 1 });
  assert.equal(explicit.apiHealth, 'on_track');
  assert.equal(explicit.cssClass, 'on-track');
  assert.equal(explicit.isAuto, false);

  // Unset health falls back to auto-computed counts
  const autoOff = effectivePlanHealth('', { blockedCount: 0, openQuestionsCount: 1, criticalQuestionsCount: 1 });
  assert.equal(autoOff.apiHealth, '');
  assert.equal(autoOff.effectiveApiHealth, 'off_track');
  assert.equal(autoOff.cssClass, 'off-track');
  assert.equal(autoOff.isAuto, true);

  const autoRisk = effectivePlanHealth('', { blockedCount: 1, openQuestionsCount: 0, criticalQuestionsCount: 0 });
  assert.equal(autoRisk.effectiveApiHealth, 'at_risk');
  assert.equal(autoRisk.cssClass, 'at-risk');
  assert.equal(autoRisk.isAuto, true);

  const autoOk = effectivePlanHealth(undefined, { blockedCount: 0, openQuestionsCount: 0, criticalQuestionsCount: 0 });
  assert.equal(autoOk.effectiveApiHealth, 'on_track');
  assert.equal(autoOk.cssClass, 'on-track');
  assert.equal(autoOk.isAuto, true);
});

test('kanban-plans pure helpers: buildCreatePlanPayload and buildPatchPlanPayload match API wire types', () => {
  assert.deepEqual(
    buildCreatePlanPayload({
      id: ' q2-roadmap ',
      title: ' Q2 Roadmap ',
      health: 'on_track',
      summary: ' Goals for Q2 ',
    }),
    {
      id: 'q2-roadmap',
      title: 'Q2 Roadmap',
      health: 'on_track',
      summary: 'Goals for Q2',
    },
  );

  assert.deepEqual(
    buildPatchPlanPayload({ plan_hash: 'abc123' }, 'at_risk'),
    { plan_hash: 'abc123', health: 'at_risk' },
  );

  // Clearing back to Auto sends explicit empty string health
  assert.deepEqual(
    buildPatchPlanPayload({ plan_hash: 'abc123' }, ''),
    { plan_hash: 'abc123', health: '' },
  );
});

/* ---------------- 2. Quest Board Horizontal Dock & revealSpecCard ---------------- */

test('kanban-plans controller: collapsed dock renders without inline style on unhide-all, supports click/drop, and revealSpecCard expands collapsed column & switches from List to Board', async () => {
  await withFakeDOM('en', async (doc) => {
    const els = installPanelSkeleton(doc);
    const apiCalls = [];
    const state = {
      view: 'kanban',
      project: 'agentink',
      projects: [{ slug: 'agentink', name: 'AgentInk' }],
      plans: [],
      specs: [
        {
          project: 'agentink',
          id: 'INK-12',
          title: 'Panel parity',
          column: 'Developer',
          step: 'developer',
          status: 'doing',
          spec_hash: 'h12',
          tasks_done: 1,
          tasks_total: 3,
          open_questions: 0,
        },
      ],
      worldSpecs: [],
      worldPendingInbox: [],
      missions: [],
      includeArchived: false,
    };
    state.worldSpecs = [...state.specs];

    const ctrl = createKanbanPlansViews({
      state,
      el: h,
      DEFAULT_WORKFLOW,
      apiFetch: async (url, opts) => {
        apiCalls.push({ url, opts });
        return { ok: true };
      },
      showBanner: () => {},
      clearBannerIfKind: () => {},
      refreshAll: async () => {},
      workflowForProject: () => DEFAULT_WORKFLOW,
      findWorkflowStage,
      workflowStagesForSpecs,
      groupItems,
      visibleSpecTags,
      renderInlineMarkdown: (t) => [String(t ?? '')],
      openSpecDialog: () => {},
      openQuestionDialog: () => {},
    });

    ctrl.bindBoardControls();
    ctrl.renderKanban();

    // Empty stages auto-collapse into #kanban-collapsed-dock
    assert.equal(els.dock.hidden, false);
    const unhideAll = doc.getElementById('kanban-dock-unhide-all');
    assert.ok(unhideAll, '#kanban-dock-unhide-all must exist');
    assert.equal(unhideAll.style.marginTop, undefined, 'must not set inline style.marginTop on #kanban-dock-unhide-all');

    // Click on collapsed pill expands that column into #kanban-board
    const backlogPill = els.dock.querySelectorAll('.dock-col-pill').find((p) => p.dataset.stageId === 'Backlog');
    assert.ok(backlogPill, 'expected collapsed Backlog pill in dock');
    backlogPill.click();
    assert.ok(els.board.querySelector('.kanban-col[data-stage-id="Backlog"]'), 'clicking collapsed pill must expand column');

    // Drag & drop onto a collapsed pill (e.g. QA) moves spec via POST with Content-Type: application/json
    const qaPill = els.dock.querySelectorAll('.dock-col-pill').find((p) => p.dataset.stageId === 'QA');
    assert.ok(qaPill, 'expected collapsed QA pill in dock');
    qaPill.dispatchEvent({ type: 'dragover', dataTransfer: { dropEffect: '' } });
    assert.equal(qaPill.classList.contains('is-drop-target'), true);
    qaPill.dispatchEvent({
      type: 'drop',
      dataTransfer: {
        getData: () => JSON.stringify({ project: 'agentink', id: 'INK-12', spec_hash: 'h12', column: 'Developer' }),
      },
    });
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(qaPill.classList.contains('is-drop-target'), false);
    assert.equal(apiCalls.length, 1);
    assert.equal(apiCalls[0].url, '/v1/projects/agentink/specs/INK-12/move');
    assert.equal(apiCalls[0].opts.headers['Content-Type'], 'application/json');
    assert.equal(apiCalls[0].opts.timeoutMs, 30_000, 'the hub may look at the checkout for longer than the default allows');

    // Collapse the Developer column containing INK-12, and switch to List layout
    const collapseDevBtn = els.board.querySelector('.kanban-col[data-stage-id="Developer"] .col-collapse-btn');
    assert.ok(collapseDevBtn, 'expected collapse button on Developer column');
    collapseDevBtn.click();
    assert.equal(els.board.querySelector('.spec-card[data-spec-id="INK-12"]'), null, 'card should be hidden when column is collapsed');

    const listBtn = doc.querySelector('[data-kanban-layout="list"]');
    listBtn.click();
    assert.equal(els.board.classList.contains('is-list-layout'), true);

    // revealSpecCard(project, specId) must switch back to Board, expand Developer column, and return .spec-card
    const revealed = ctrl.revealSpecCard('agentink', 'INK-12');
    assert.ok(revealed, 'revealSpecCard should return matching card element');
    assert.equal(revealed.dataset.specId, 'INK-12');
    assert.equal(revealed.classList.contains('spec-card'), true);
    assert.equal(els.board.classList.contains('is-list-layout'), false);

    // Also works with single-argument revealSpecCard(specId) and returns null for unknown ID
    assert.equal(ctrl.revealSpecCard('INK-12')?.dataset.specId, 'INK-12');
    assert.equal(ctrl.revealSpecCard('agentink', 'NO-SUCH-SPEC'), null);

    // Show all button expands remaining collapsed columns and hides the dock
    doc.getElementById('kanban-dock-unhide-all')?.click();
    assert.equal(els.dock.hidden, true, '#kanban-dock-unhide-all must expand all collapsed columns and hide dock');
  });
});

test('kanban: a card the hub does not let through says which rows are missing', async () => {
  await withFakeDOM('en', async (doc) => {
    installPanelSkeleton(doc);
    const banners = [];
    const spec = { project: 'shop', id: 'INK-7', title: 'A shop', column: 'Developer', step: 'developer', status: 'doing', spec_hash: 'h' };
    const ctrl = createKanbanPlansViews({
      state: { projects: [], plans: [], specs: [spec], worldSpecs: [spec], worldPendingInbox: [], missions: [], includeArchived: false },
      el: h,
      DEFAULT_WORKFLOW,
      apiFetch: async () => {
        // CheckRefusal in internal/platform/api/types.go
        const body = {
          error: 'INK-7 -> QA needs 2 more results', guard: 'require_current_checks',
          missing: [{ row: 'gate', state: 'stale', last: 'confirmed', changed_files: ['app.txt'] }, { row: 'G1', state: 'not run' }],
          fix: ['ink check run INK-7 --all'],
        };
        throw Object.assign(new Error(body.error), { status: 409, body });
      },
      showBanner: (...said) => banners.push(said),
      clearBannerIfKind: () => {},
      refreshAll: async () => {},
      workflowForProject: () => DEFAULT_WORKFLOW,
      findWorkflowStage,
      workflowStagesForSpecs,
      groupItems,
      visibleSpecTags,
      renderInlineMarkdown: (t) => [String(t ?? '')],
      openSpecDialog: () => {},
      openQuestionDialog: () => {},
    });
    ctrl.bindBoardControls();
    ctrl.renderKanban();
    const qa = doc.getElementById('kanban-collapsed-dock').querySelectorAll('.dock-col-pill').find((p) => p.dataset.stageId === 'QA');
    qa.dispatchEvent({ type: 'drop', dataTransfer: { getData: () => JSON.stringify(spec) } });
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(banners.length, 1);
    assert.equal(banners[0][1], 'error');
    assert.match(banners[0][0], /needs 2 more results.*gate: stale, last: confirmed, changed since: app\.txt; G1: not run/);
  });
});

/* ---------------- 3. Base Plans Health Persistence (PATCH + 409 Conflict) ---------------- */

test('kanban-plans controller: #plan-health-select persists via PATCH with plan_hash CAS and handles 409 Conflict cleanly', async () => {
  await withFakeDOM('en', async (doc) => {
    installPanelSkeleton(doc);
    const banners = [];
    let refreshCount = 0;
    const apiCalls = [];
    let nextPatchError = null;

    const state = {
      view: 'plans',
      project: 'agentink',
      projects: [{ slug: 'agentink', name: 'AgentInk' }],
      plans: [
        {
          project: 'agentink',
          id: 'dogfooding-hub',
          title: 'Dogfooding Hub Plan',
          path: 'docs/plans/dogfooding-hub.md',
          health: '',
          plan_hash: 'hash-v1',
          total_count: 1,
          done_count: 0,
          items: [{ ord: 1, spec_id: 'INK-12', title: 'Parity', status: 'doing' }],
        },
      ],
      specs: [],
      worldSpecs: [],
      worldPendingInbox: [],
      missions: [],
    };

    const ctrl = createKanbanPlansViews({
      state,
      el: h,
      DEFAULT_WORKFLOW,
      apiFetch: async (url, opts) => {
        apiCalls.push({ url, opts });
        if (nextPatchError) {
          const err = nextPatchError;
          nextPatchError = null;
          throw err;
        }
        const parsed = JSON.parse(opts.body);
        return {
          plan: {
            ...state.plans[0],
            health: parsed.health,
            plan_hash: 'hash-v2',
          },
        };
      },
      showBanner: (msg, kind = 'info') => banners.push({ msg, kind }),
      clearBannerIfKind: () => {},
      refreshAll: async () => {
        refreshCount += 1;
      },
      workflowForProject: () => DEFAULT_WORKFLOW,
      findWorkflowStage,
      workflowStagesForSpecs,
      groupItems,
      visibleSpecTags,
      renderInlineMarkdown: (t) => [String(t ?? '')],
      openSpecDialog: () => {},
      openQuestionDialog: () => {},
    });

    ctrl.renderPlans();

    const sel = doc.getElementById('plan-health-select');
    assert.ok(sel, '#plan-health-select must exist');
    assert.deepEqual(
      sel.options.map((o) => o.value),
      ['', 'on_track', 'at_risk', 'off_track'],
      'must offer 4 canonical snake_case options including Auto ("")',
    );
    assert.equal(sel.value, '', 'untouched plan must select Auto ("")');

    // Change to at_risk -> PATCH with plan_hash: hash-v1
    sel.value = 'at_risk';
    sel.dispatchEvent({ type: 'change' });
    await new Promise((r) => setTimeout(r, 0));

    assert.equal(apiCalls.length, 1);
    assert.equal(apiCalls[0].url, '/v1/projects/agentink/plans/dogfooding-hub');
    assert.equal(apiCalls[0].opts.method, 'PATCH');
    assert.equal(apiCalls[0].opts.headers['Content-Type'], 'application/json');
    assert.deepEqual(JSON.parse(apiCalls[0].opts.body), { plan_hash: 'hash-v1', health: 'at_risk' });
    assert.equal(state.plans[0].health, 'at_risk');
    assert.equal(state.plans[0].plan_hash, 'hash-v2');

    // Reset back to Auto ("") -> PATCH with plan_hash: hash-v2 and health: ""
    const sel2 = doc.getElementById('plan-health-select');
    assert.equal(sel2.value, 'at_risk');
    sel2.value = '';
    sel2.dispatchEvent({ type: 'change' });
    await new Promise((r) => setTimeout(r, 0));

    assert.equal(apiCalls.length, 2);
    assert.deepEqual(JSON.parse(apiCalls[1].opts.body), { plan_hash: 'hash-v2', health: '' });
    assert.equal(state.plans[0].health, '');

    // 409 Conflict -> shows non-destructive conflict message + refreshes plans
    const conflictErr = new Error('plan file changed on disk; refresh and retry');
    conflictErr.status = 409;
    nextPatchError = conflictErr;
    const sel3 = doc.getElementById('plan-health-select');
    sel3.value = 'off_track';
    sel3.dispatchEvent({ type: 'change' });
    await new Promise((r) => setTimeout(r, 0));

    assert.equal(refreshCount, 1, '409 Conflict must trigger refreshAll()');
    assert.ok(
      banners.some((b) => b.kind === 'error' && /changed|conflict|odśwież/i.test(b.msg)),
      `expected conflict error banner, got ${JSON.stringify(banners)}`,
    );
    assert.equal(state.plans[0].health, '', '409 Conflict must not clobber local persisted health');
  });
});

/* ---------------- 4. Base Plans + New Plan Dialog & selectPlan ---------------- */

test('kanban-plans controller: #plans-new-btn opens #plan-create-dialog, auto-derives slug, handles empty projects / 409 errors, creates via POST, switches project filter, and selects new plan', async () => {
  await withFakeDOM('en', async (doc) => {
    const els = installPanelSkeleton(doc);
    const apiCalls = [];
    const filterSwitches = [];
    let nextPostError = null;

    const state = {
      view: 'plans',
      project: 'alpha',
      projects: [],
      plans: [
        {
          project: 'alpha',
          id: 'existing',
          title: 'Existing Plan',
          path: 'docs/plans/existing.md',
          health: '',
          plan_hash: 'h0',
          total_count: 0,
          done_count: 0,
          items: [],
        },
      ],
      specs: [],
      worldSpecs: [],
      worldPendingInbox: [],
      missions: [],
    };

    const ctrl = createKanbanPlansViews({
      state,
      el: h,
      DEFAULT_WORKFLOW,
      selectProjectFilter: (slug) => {
        filterSwitches.push(slug);
        state.project = slug;
      },
      apiFetch: async (url, opts) => {
        apiCalls.push({ url, opts });
        if (nextPostError) {
          const err = nextPostError;
          nextPostError = null;
          throw err;
        }
        const body = JSON.parse(opts.body);
        const created = {
          project: 'beta',
          id: body.id,
          title: body.title,
          path: `docs/plans/${body.id}.md`,
          health: body.health || '',
          plan_hash: 'new-hash',
          total_count: 0,
          done_count: 0,
          items: [],
        };
        state.plans = [...state.plans, created];
        return { plan: created };
      },
      showBanner: () => {},
      clearBannerIfKind: () => {},
      refreshAll: async () => {
        ctrl.renderPlans();
      },
      workflowForProject: () => DEFAULT_WORKFLOW,
      findWorkflowStage,
      workflowStagesForSpecs,
      groupItems,
      visibleSpecTags,
      renderInlineMarkdown: (t) => [String(t ?? '')],
      openSpecDialog: () => {},
      openQuestionDialog: () => {},
    });

    ctrl.bindBoardControls();

    // Case 1: 0 registered projects -> submit disabled & notice visible
    els.plansNewBtn.click();
    assert.equal(els.dialog.open, true);
    assert.equal(els.submitBtn.disabled, true);
    assert.equal(els.emptyNotice.hidden, false);
    assert.match(els.emptyNotice.textContent, /register a project/i);
    els.dialog.close();

    // Case 2: Registered projects -> populates select, defaults to state.project ('alpha'), auto-slugifies
    state.projects = [
      { slug: 'alpha', name: 'Alpha' },
      { slug: 'beta', name: 'Beta' },
    ];
    els.plansNewBtn.click();
    assert.equal(els.dialog.open, true);
    assert.equal(els.submitBtn.disabled, false);
    assert.equal(els.emptyNotice.hidden, true);
    assert.equal(els.projectSel.value, 'alpha');

    els.titleInput.value = 'Q2 Release Roadmap';
    els.titleInput.dispatchEvent({ type: 'input' });
    assert.equal(els.idInput.value, 'q2-release-roadmap');

    // Manual slug edit locks auto-derivation
    els.idInput.value = 'custom-q2';
    els.idInput.dispatchEvent({ type: 'input' });
    els.titleInput.value = 'Q2 Release Roadmap v2';
    els.titleInput.dispatchEvent({ type: 'input' });
    assert.equal(els.idInput.value, 'custom-q2');

    // 409 error displays inline in #plan-create-error and keeps dialog open
    const dupErr = new Error('plan already exists');
    dupErr.status = 409;
    nextPostError = dupErr;
    els.projectSel.value = 'beta';
    els.healthSel.value = 'on_track';
    els.summaryInput.value = 'Initial roadmap goals.';
    els.form.dispatchEvent({ type: 'submit' });
    await new Promise((r) => setTimeout(r, 0));

    assert.equal(els.dialog.open, true, 'dialog should stay open on 409 error');
    assert.equal(els.errorBox.hidden, false);
    assert.match(els.errorBox.textContent, /exists/i);

    // 403 error displays inline in #plan-create-error and keeps dialog open
    const forbErr = new Error('forbidden');
    forbErr.status = 403;
    nextPostError = forbErr;
    els.form.dispatchEvent({ type: 'submit' });
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(els.dialog.open, true);
    assert.equal(els.errorBox.hidden, false);
    assert.match(els.errorBox.textContent, /403/);

    // 400 error displays server error inline in #plan-create-error
    const badErr = new Error('invalid title');
    badErr.status = 400;
    nextPostError = badErr;
    els.form.dispatchEvent({ type: 'submit' });
    await new Promise((r) => setTimeout(r, 0));
    assert.equal(els.dialog.open, true);
    assert.equal(els.errorBox.hidden, false);
    assert.match(els.errorBox.textContent, /invalid title/i);

    // Retry succeeds with 201 -> closes dialog, switches project filter to beta, selects created plan
    els.idInput.value = 'q2-beta-roadmap';
    els.form.dispatchEvent({ type: 'submit' });
    await new Promise((r) => setTimeout(r, 0));

    assert.equal(els.dialog.open, false);
    assert.equal(apiCalls.length, 4);
    assert.equal(apiCalls[3].url, '/v1/projects/beta/plans');
    assert.equal(apiCalls[3].opts.method, 'POST');
    assert.equal(apiCalls[3].opts.headers['Content-Type'], 'application/json');
    assert.deepEqual(JSON.parse(apiCalls[3].opts.body), {
      id: 'q2-beta-roadmap',
      title: 'Q2 Release Roadmap v2',
      health: 'on_track',
      summary: 'Initial roadmap goals.',
    });
    assert.deepEqual(filterSwitches, ['beta']);

    const selectedCard = els.plansStrip.querySelector('.plan-summary-card[data-select-plan="beta::q2-beta-roadmap"]');
    assert.ok(selectedCard, 'created plan summary card must have data-select-plan="project::id"');
    assert.equal(selectedCard.classList.contains('is-selected'), true);

    // selectPlan(project, planId) switches selection cleanly and returns null on missing plan
    const alphaCard = ctrl.selectPlan('alpha', 'existing');
    assert.equal(alphaCard?.dataset.selectPlan, 'alpha::existing');
    assert.equal(ctrl.selectPlan('alpha', 'does-not-exist'), null);
  });
});

/* ---------------- 5. Static CSS & Strict CSP Invariants ---------------- */

test('static invariants: horizontal collapsed dock CSS & strict CSP/relative ESM in kanban-plans.js', async () => {
  const boardCss = await readFile(path.join(ASSETS_DIR, 'styles/03-board-plans.css'), 'utf8');
  const dockMatch = boardCss.match(/\.kanban-collapsed-dock\s*\{([^}]*)\}/);
  assert.ok(dockMatch, '03-board-plans.css must define .kanban-collapsed-dock');
  assert.match(dockMatch[1], /flex-direction\s*:\s*row/, '.kanban-collapsed-dock must be horizontal (flex-direction: row)');
  assert.match(dockMatch[1], /flex-wrap\s*:\s*wrap/, '.kanban-collapsed-dock must wrap pills (flex-wrap: wrap)');
  assert.doesNotMatch(dockMatch[1], /flex-direction\s*:\s*column/, '.kanban-collapsed-dock must not stack vertically');

  const js = await readFile(path.join(ASSETS_DIR, 'app/kanban-plans.js'), 'utf8');
  for (const forbidden of ['innerHTML', 'outerHTML', 'insertAdjacentHTML', 'document.write', '.cssText']) {
    assert.equal(js.includes(forbidden), false, `kanban-plans.js must not contain ${forbidden}`);
  }
  assert.doesNotMatch(js, /setAttribute\(\s*['"]style['"]/, 'kanban-plans.js must not call setAttribute("style", ...)');
  assert.doesNotMatch(js, /from\s+['"]\/assets\//, 'kanban-plans.js must use relative ESM imports, not /assets/...');
});
