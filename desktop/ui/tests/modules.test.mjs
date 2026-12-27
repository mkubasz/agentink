import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  createModulesDialog,
  createModulesModel,
  dependencyError,
  moduleFormError,
  moduleFromForm,
  moduleRows,
  noticeText,
  shippedRows,
  shippedText,
  withModule,
  withoutModule,
} from '../assets/modules.js';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

const eventlog = { path: 'internal/eventlog', name: 'Event log', importance: 'high', priority: 'low', note: 'append only' };
const assets = { path: 'web/assets', name: 'web/assets', importance: 'low', priority: 'high', dependencies: [{ project: 'ocr', path: 'api' }] };

/** A hub that keeps one map, like PUT /v1/projects/{slug}/modules does. */
function fakeHub(modules = [], revision = modules.length ? 1 : 0) {
  const hub = {
    map: { project: 'shop', revision, production_ref: 'origin/main', modules, missing_paths: [] },
    calls: [],
    shipped: (ref) => ({ production_ref: ref, commits: [] }),
    async fetch(path, options = {}) {
      hub.calls.push({ path, method: options.method ?? 'GET', body: options.body ? JSON.parse(options.body) : null });
      if (path.endsWith('/shipped')) return hub.shipped(hub.map.production_ref);
      if (options.method !== 'PUT') return structuredClone(hub.map);
      const req = JSON.parse(options.body);
      if (req.revision !== hub.map.revision) throw Object.assign(new Error('stale'), { status: 409 });
      if (hub.refuse) throw Object.assign(new Error(hub.refuse), { status: 400 });
      hub.map = { ...hub.map, ...req, revision: hub.map.revision + 1 };
      return structuredClone(hub.map);
    },
  };
  return hub;
}

async function openModel(hub) {
  const model = createModulesModel({ apiFetch: hub.fetch, project: 'shop' });
  await model.load();
  return model;
}

test('a saved entry goes to the hub with the revision it started from, and is there after a reload', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);

  model.startAdd();
  const ok = await model.save(moduleFromForm({ path: ' web/assets ', name: '', critical: false, active: true, note: ' panel ' }));
  assert.equal(ok, true);
  assert.equal(model.state.draft, null, 'the form closes after a save');
  assert.equal(model.state.notice.kind, 'saved');

  const put = hub.calls.at(-1);
  assert.equal(put.path, '/v1/projects/shop/modules');
  assert.deepEqual(put.body, {
    revision: 1,
    production_ref: 'origin/main',
    modules: [eventlog, { path: 'web/assets', name: '', importance: 'low', priority: 'high', note: 'panel', dependencies: [] }],
  });

  const again = await openModel(hub);
  assert.deepEqual(again.state.data.modules.map((m) => m.path), ['internal/eventlog', 'web/assets']);
});

test('an edit replaces its own entry, also when the path changes, and keeps the dependencies', async () => {
  const hub = fakeHub([eventlog, assets]);
  const model = await openModel(hub);

  model.startEdit('web/assets');
  assert.deepEqual(model.state.draft.entry, assets);
  await model.save(moduleFromForm({ path: 'web', name: 'Panel', critical: true, active: false, note: '' }, model.state.draft.entry));

  assert.deepEqual(hub.map.modules, [eventlog, {
    path: 'web', name: 'Panel', importance: 'high', priority: 'low', note: '', dependencies: [{ project: 'ocr', path: 'api' }],
  }]);

  await model.remove('internal/eventlog');
  assert.deepEqual(hub.map.modules.map((m) => m.path), ['web']);
});

test('a map changed in another window is shown, and the typed entry waits for a second save', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);
  model.startAdd();

  hub.map = { ...hub.map, revision: 2, modules: [eventlog, assets] };
  const entry = moduleFromForm({ path: 'docs', critical: true });

  assert.equal(await model.save(entry), false);
  assert.equal(model.state.notice.kind, 'stale');
  assert.match(noticeText(model.state.notice, 'en'), /changed in another window/);
  assert.match(noticeText(model.state.notice, 'pl'), /zmieniła się w innym oknie/);
  assert.deepEqual(model.state.data.modules.map((m) => m.path), ['internal/eventlog', 'web/assets'], 'the list shows the new map');
  assert.ok(model.state.draft, 'the form stays open');

  assert.equal(await model.save(entry), true);
  assert.deepEqual(hub.map.modules.map((m) => m.path), ['internal/eventlog', 'web/assets', 'docs']);
});

test('a change from another window does not reload the map under an open form', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);

  hub.map = { ...hub.map, revision: 2, modules: [assets] };
  await model.remoteChange();
  assert.deepEqual(model.state.data.modules.map((m) => m.path), ['web/assets']);

  model.startAdd();
  hub.map = { ...hub.map, revision: 3, modules: [] };
  await model.remoteChange();
  assert.equal(model.state.data.revision, 2, 'the save that follows is refused as stale instead of passing unseen');

  await model.cancelDraft();
  assert.equal(model.state.data.revision, 3, 'a form closed without a save shows the new map');

  const reads = hub.calls.length;
  model.startAdd();
  await model.cancelDraft();
  assert.equal(hub.calls.length, reads, 'nothing changed, nothing to read');
});

test('a typed production branch stays until the hub has it', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);

  model.typeProductionRef('origin/release');
  assert.equal(model.state.ref, 'origin/release');
  model.typeProductionRef(' origin/main ');
  assert.equal(model.state.ref, null, 'the saved branch is nothing to lose');

  model.typeProductionRef('origin/re lease');
  hub.refuse = 'projects: bad production branch';
  assert.equal(await model.saveProductionRef('origin/re lease'), false);
  assert.equal(model.state.ref, 'origin/re lease', 'a refused branch can be corrected');
  assert.equal(model.refUnsaved(), true);

  model.showUnsavedRef();
  assert.equal(model.state.view, 'shipped');
  assert.match(noticeText(model.state.notice, 'en'), /branch is not saved/);
  assert.match(noticeText(model.state.notice, 'pl'), /nie jest zapisana/);

  hub.refuse = '';
  assert.equal(await model.saveProductionRef('origin/release'), true);
  assert.equal(model.state.ref, null);
  assert.equal(model.refUnsaved(), false);
  assert.equal(model.state.data.production_ref, 'origin/release');

  model.typeProductionRef('origin/next');
  hub.map = { ...hub.map, revision: hub.map.revision + 1, production_ref: 'origin/next' };
  await model.remoteChange();
  assert.equal(model.refUnsaved(), false, 'another window saved the same branch');
});

test('a refused map and a failed read say why', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);

  hub.refuse = 'projects: module path must be inside the project';
  model.startAdd();
  assert.equal(await model.save(moduleFromForm({ path: 'x' })), false);
  assert.ok(model.state.draft);
  assert.match(noticeText(model.state.notice, 'en'), /module path must be inside the project/);
  assert.match(noticeText(model.state.notice, 'pl'), /Ścieżka modułu musi być/);

  // Unknown hub detail falls back to Polish context prefix + raw server detail.
  hub.refuse = 'unexpected-backend-code-42';
  assert.equal(await model.save(moduleFromForm({ path: 'x' })), false);
  assert.match(noticeText(model.state.notice, 'pl'), /Hub tego nie przyjął: unexpected-backend-code-42/);

  const dead = createModulesModel({ apiFetch: async () => { throw new Error('connection refused'); }, project: 'shop' });
  await dead.load();
  assert.equal(dead.state.data, null);
  assert.match(noticeText(dead.state.notice, 'en'), /connection refused/);
});

test('the production branch is saved with the map it belongs to', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);

  assert.equal(await model.saveProductionRef(' origin/release '), true);
  assert.equal(hub.map.production_ref, 'origin/release');
  assert.deepEqual(hub.map.modules, [eventlog]);
});

test('rows carry the marks and flag a path that is not in the project', () => {
  const data = { modules: [assets, eventlog, { path: 'docs', name: 'docs', importance: 'low', priority: 'low' }], missing_paths: ['docs'] };

  const en = moduleRows(data, 'en');
  assert.deepEqual(en.map((r) => r.title), ['web/assets', 'Event log', 'docs']);
  assert.deepEqual(en.map((r) => r.marks.map((m) => m.text)), [['In progress now'], ['Critical module'], ['Not in the project folder']]);
  assert.equal(en[1].critical, true);
  assert.equal(en[2].marks[0].kind, 'missing');

  const pl = moduleRows(data, 'pl');
  assert.deepEqual(pl.map((r) => r.marks.map((m) => m.text)), [['W robocie teraz'], ['Kluczowy moduł'], ['Nie ma tego w folderze projektu']]);
});

test('the form refuses an empty, foreign or repeated path before it is sent', () => {
  const list = [eventlog, assets];
  const err = (path, original = '', lang = 'en') => moduleFormError(list, original, moduleFromForm({ path }), lang);

  assert.match(err(''), /Enter a path/);
  assert.match(err('', '', 'pl'), /Podaj ścieżkę/);
  assert.match(err('/etc/passwd'), /relative/);
  assert.match(err('../other'), /relative/);
  assert.match(err('internal/eventlog/'), /already on the list/);
  assert.equal(err('internal/eventlog', 'internal/eventlog'), '', 'editing an entry keeps its own path');
  assert.equal(err('internal/event..log'), '');
});

test('withModule and withoutModule leave the given list alone', () => {
  const list = [eventlog];
  assert.equal(withModule(list, '', assets).length, 2);
  assert.equal(withoutModule(list, eventlog.path).length, 0);
  assert.deepEqual(list, [eventlog]);
});

test('the form sends the paths in other projects and drops an untouched row', () => {
  const rows = [
    { project: 'ocr', path: ' ./api/contracts/ ', note: ' shape of the answer ' },
    { project: 'ocr', path: '', note: '' },
    { project: 'shop', path: 'docs', note: '' },
  ];
  const entry = moduleFromForm({ path: 'worker', dependencies: rows }, assets);
  assert.deepEqual(entry.dependencies, [
    { project: 'ocr', path: 'api/contracts', note: 'shape of the answer' },
    { project: 'shop', path: 'docs' },
  ]);

  assert.deepEqual(moduleFromForm({ path: 'worker', dependencies: [] }, assets).dependencies, [], 'the last one can be removed');
});

test('a path in another project is checked before it is sent, and the bad row is named', () => {
  const check = (path, note = 'x', lang = 'en') => dependencyError([{ project: 'ocr', path: 'api', note: '' }, { project: 'ocr', path, note }], lang);

  assert.equal(check('docs'), null);
  assert.equal(check('', ''), null, 'an untouched row is not sent');
  assert.equal(check('').index, 1);
  assert.match(check('').message, /Enter a path in the other project/);
  assert.match(check('', 'x', 'pl').message, /Podaj ścieżkę w drugim projekcie/);
  assert.match(check('/etc').message, /relative/);
  assert.match(check('../x').message, /relative/);
});

test('rows list what a module depends on and flag a path that is not there now', () => {
  const data = {
    modules: [{ ...assets, dependencies: [{ project: 'ocr', path: 'api', note: 'shape' }, { project: 'ocr', path: 'old' }] }],
    missing_dependencies: [{ project: 'ocr', path: 'old' }],
  };
  assert.deepEqual(moduleRows(data, 'en')[0].dependencies, [
    { text: 'Depends on ocr · api', note: 'shape', missing: '' },
    { text: 'Depends on ocr · old', note: '', missing: 'Not in that project now' },
  ]);
  assert.deepEqual(moduleRows(data, 'pl')[0].dependencies.map((d) => [d.text, d.missing]), [
    ['Zależy od ocr · api', ''],
    ['Zależy od ocr · old', 'Nie ma tego teraz w tamtym projekcie'],
  ]);
});

const shipped = {
  production_ref: 'origin/main',
  ref_commit: '476e036aa',
  ref_commit_at: '2026-12-07T12:00:00Z',
  ref_moved_at: '2026-12-08T12:00:00Z',
  commits: [{ hash: '476e036aabbccddeeff00112233445566778899a', at: '2026-12-06T12:00:00Z', title: 'fix(log): keep order', modules: ['Event log', 'contracts'] }],
};

test('what shipped says from when the branch is, and names the commits with their modules', () => {
  const en = shippedText(shipped, 'en');
  assert.match(en.state, /origin\/main on this machine/);
  assert.match(en.state, /last commit 7 Dec 2026/);
  assert.match(en.state, /moved here 8 Dec 2026/);
  assert.equal(en.note, '');
  assert.match(shippedText(shipped, 'pl').state, /ostatni commit 7 gru 2026.*przesunięta tutaj 8 gru 2026/);
  assert.doesNotMatch(shippedText({ ...shipped, ref_moved_at: undefined }, 'en').state, /moved here/);

  assert.deepEqual(shippedRows(shipped, 'en'), [{ hash: '476e036', title: 'fix(log): keep order', when: '6 Dec 2026', modules: ['Event log', 'contracts'] }]);
});

test('what shipped says why the list is empty or cut', () => {
  const note = (over, lang = 'en') => shippedText({ production_ref: 'origin/prod', commits: [], ...over }, lang).note;

  assert.match(note({ problem: 'no_critical' }), /No module is marked as critical/);
  assert.match(note({ problem: 'not_git' }), /not in a git repository/);
  assert.match(note({ problem: 'no_ref' }), /no origin\/prod on this machine/);
  assert.match(note({ problem: 'no_ref' }, 'pl'), /nie ma origin\/prod/);
  assert.match(note({ problem: 'slow' }), /in time/);
  assert.match(note({}), /No commit on origin\/prod/);
  assert.match(note({ ...shipped, truncated: true }), /latest 200/);
  assert.equal(shippedText({ production_ref: 'origin/prod', commits: [], problem: 'no_ref' }, 'en').state, '', 'no date without the branch');
});

test('what shipped is read when the tab opens and again when the branch or the map changes', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);
  const reads = () => hub.calls.filter((c) => c.path === '/v1/projects/shop/modules/shipped').length;
  assert.equal(reads(), 0, 'the map alone costs no git');

  await model.show('shipped');
  assert.equal(model.state.view, 'shipped');
  assert.equal(reads(), 1);

  await model.saveProductionRef(' release ');
  assert.equal(reads(), 2);
  assert.equal(model.state.shipped.data.production_ref, 'release');

  await model.remoteChange();
  assert.equal(reads(), 3);

  hub.refuse = 'projects: production ref must be a branch or a tag';
  await model.saveProductionRef('--bad');
  assert.equal(reads(), 3, 'a refused branch reads nothing');

  await model.show('map');
  assert.equal(reads(), 3);
});

test('a slow answer for the old branch does not cover the new one', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);
  const waiting = [];
  hub.shipped = (ref) => new Promise((done) => waiting.push(() => done({ production_ref: ref, commits: [] })));

  const first = model.show('shipped');
  const second = model.saveProductionRef('release');
  while (waiting.length < 2) await new Promise((r) => setImmediate(r));
  waiting[1]();
  await second;
  waiting[0]();
  await first;
  assert.equal(model.state.shipped.data.production_ref, 'release');
});

test('a failed read of what shipped is said on that tab, and the map stays', async () => {
  const hub = fakeHub([eventlog]);
  const model = await openModel(hub);
  hub.shipped = () => { throw new Error('hub is down'); };
  await model.show('shipped');
  assert.equal(model.state.shipped.error, 'hub is down');
  assert.equal(model.state.shipped.loading, false);
  assert.equal(model.state.notice, null);
  assert.equal(model.state.data.modules.length, 1);
});

/* Minimal DOM shim for createModulesDialog close-guard tests. */
function makeDomNode(tag = 'div') {
  const classes = new Set();
  const listenersByType = new Map();
  const node = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    get ownerDocument() {
      return globalThis.document;
    },
    id: '',
    name: '',
    value: '',
    _text: '',
    get textContent() {
      if (this.children.length) {
        return this.children.map((c) => (c.nodeType === 3 ? c.textContent : c.textContent)).join('');
      }
      return this._text;
    },
    set textContent(v) {
      this._text = String(v ?? '');
      this.children = [];
      this.childNodes = [];
    },
    hidden: false,
    disabled: false,
    open: false,
    checked: false,
    dataset: {},
    attributes: {},
    children: [],
    childNodes: [],
    parentNode: null,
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
      if (k === 'name') this.name = String(v);
      if (k === 'class') this.className = String(v);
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
        if (child.nodeType === 1) child.parentNode = this;
        this.children.push(child);
      }
      this.childNodes = this.children;
    },
    appendChild(n) {
      this.append(n);
      return n;
    },
    replaceChildren(...nodes) {
      this.children = [];
      this.append(...nodes);
    },
    remove() {
      if (!this.parentNode) return;
      this.parentNode.children = this.parentNode.children.filter((c) => c !== this);
      this.parentNode.childNodes = this.parentNode.children;
    },
    get lastElementChild() {
      const elems = this.children.filter((c) => c.nodeType === 1);
      return elems.at(-1) ?? null;
    },
    get elements() {
      const map = {};
      const walk = (n) => {
        for (const c of n.children ?? []) {
          if (c.nodeType !== 1) continue;
          if (c.name) map[c.name] = c;
          walk(c);
        }
      };
      walk(this);
      return map;
    },
    addEventListener(type, fn) {
      const list = listenersByType.get(type) ?? [];
      list.push(fn);
      listenersByType.set(type, list);
    },
    dispatchEvent(evt) {
      let defaultPrevented = false;
      const e = {
        ...evt,
        target: evt.target ?? this,
        currentTarget: this,
        get defaultPrevented() { return defaultPrevented; },
        preventDefault() { defaultPrevented = true; },
      };
      for (const fn of listenersByType.get(evt.type) ?? []) fn(e);
      return !defaultPrevented;
    },
    querySelector(sel) {
      return findDom(this, sel)[0] ?? null;
    },
    querySelectorAll(sel) {
      return findDom(this, sel);
    },
    contains(target) {
      if (!target) return false;
      if (target === this) return true;
      return this.children.some((c) => c.nodeType === 1 && c.contains(target));
    },
    focus() {},
    blur() {},
    scrollIntoView() {},
    showModal() {
      this.open = true;
    },
    close() {
      const wasOpen = this.open;
      this.open = false;
      if (wasOpen) this.dispatchEvent({ type: 'close' });
    },
  };
  return node;
}

function findDom(root, sel, out = []) {
  for (const c of root?.children ?? []) {
    if (c.nodeType !== 1) continue;
    let match = false;
    if (sel.startsWith('#')) match = c.id === sel.slice(1);
    else if (sel.startsWith('.')) match = sel.slice(1).split('.').every((cls) => c.classList.contains(cls));
    else if (sel.startsWith('[name="')) match = c.name === sel.slice(7, -2);
    else match = c.tagName === sel.toUpperCase();
    if (match) out.push(c);
    findDom(c, sel, out);
  }
  return out;
}

function installModulesDOM(t, lang = 'pl') {
  const dialog = makeDomNode('dialog');
  dialog.id = 'modules-dialog';
  const titleEl = makeDomNode('h2');
  titleEl.id = 'modules-dialog-title';
  const introEl = makeDomNode('p');
  introEl.id = 'modules-dialog-intro';
  const closeBtn = makeDomNode('button');
  closeBtn.id = 'modules-dialog-close';
  const body = makeDomNode('div');
  body.id = 'modules-dialog-body';
  dialog.append(titleEl, introEl, closeBtn, body);

  const prevDoc = globalThis.document;
  const prevNode = globalThis.Node;
  globalThis.Node = Object;
  globalThis.document = {
    documentElement: { lang },
    activeElement: null,
    createElement: (tag) => makeDomNode(tag),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => (id === 'modules-dialog' ? dialog : findDom(dialog, `#${id}`)[0] ?? null),
  };
  t.after(() => {
    globalThis.document = prevDoc;
    globalThis.Node = prevNode;
  });
  return { dialog, closeBtn, body };
}

test('INK-20 T11: Modules DOM close guard blocks first close on unsaved form/ref, disarms on edit, and resets closeArmed on close/reopen', async (t) => {
  const { dialog, closeBtn, body } = installModulesDOM(t, 'pl');
  const hub = fakeHub([eventlog]);
  const dlg = createModulesDialog({ apiFetch: hub.fetch, projects: () => [{ slug: 'shop', name: 'Shop' }] });

  await dlg.open({ slug: 'shop', name: 'Shop' });
  assert.equal(dialog.open, true);

  // Open the "Add path" form and type an unsaved path.
  const addBtn = findDom(body, 'button').find((b) => b.textContent === 'Dodaj ścieżkę');
  assert.ok(addBtn);
  addBtn.dispatchEvent({ type: 'click' });

  const pathInput = document.getElementById('module-path');
  assert.ok(pathInput);
  pathInput.value = 'internal/orders';

  // 1st close via Esc (cancel) must preventDefault and warn instead of closing.
  const notCancelled = dialog.dispatchEvent({ type: 'cancel', target: dialog });
  assert.equal(notCancelled, false, 'first Esc cancel with unsaved draft must be prevented');
  assert.equal(dialog.open, true);
  assert.equal(document.getElementById('module-form-notice').hidden, false);
  assert.match(document.getElementById('module-form-notice').textContent, /nie jest zapisany/);

  // Typing again disarms closeArmed so the next close warns once more.
  findDom(body, '.modules-form')[0].dispatchEvent({ type: 'input' });
  assert.equal(document.getElementById('module-form-notice').hidden, true);
  closeBtn.dispatchEvent({ type: 'click' });
  assert.equal(dialog.open, true, 'after re-typing, first Close click must warn again');

  // 2nd Close click closes the dialog.
  closeBtn.dispatchEvent({ type: 'click' });
  assert.equal(dialog.open, false, 'second Close click must close the dialog');

  // Reopen the dialog and edit ONLY the production branch (unsaved ref, no draft form opened).
  // If closeArmed was NOT reset on close/open, the very first Close click would skip the guard!
  await dlg.open({ slug: 'shop', name: 'Shop' });
  assert.equal(dialog.open, true);

  const refInput = document.getElementById('modules-ref');
  assert.ok(refInput);
  refInput.value = 'origin/release';
  refInput.dispatchEvent({ type: 'input' });

  // Wait: refTyped sets closeArmed = false, so ALSO test reopening right after an armed close via ref -> close -> reopen -> unsaved ref without triggering refTyped before?
  // First verify unsaved ref blocks first close, then second closes:
  closeBtn.dispatchEvent({ type: 'click' });
  assert.equal(dialog.open, true, 'unsaved production branch must block first close');
  closeBtn.dispatchEvent({ type: 'click' });
  assert.equal(dialog.open, false, 'second close drops unsaved production branch');

  // Also test the exact closeArmed leak: arm close on ref, close dialog programmatically (or via 2nd click),
  // reopen, startAdd + set path without dispatching form input, and click Close -> MUST still block!
  await dlg.open({ slug: 'shop', name: 'Shop' });
  const refInput2 = document.getElementById('modules-ref');
  refInput2.value = 'origin/staging';
  refInput2.dispatchEvent({ type: 'input' });
  closeBtn.dispatchEvent({ type: 'click' }); // arms closeArmed = true
  assert.equal(dialog.open, true);
  dialog.close(); // closes while closeArmed === true!
  assert.equal(dialog.open, false);

  // Reopen and edit production ref via model or edit form without firing formTouched:
  await dlg.open({ slug: 'shop', name: 'Shop' });
  const addBtn2 = findDom(body, 'button').find((b) => b.textContent === 'Dodaj ścieżkę');
  addBtn2.dispatchEvent({ type: 'click' });
  document.getElementById('module-path').value = 'internal/billing';
  // Note: renderForm resets closeArmed on draft, so ALSO verify reopening with closeArmed after dialog.close():
  const refInput3 = document.getElementById('modules-ref');
  refInput3.value = 'origin/prod-2';
  // Verify closeArmed was already reset on close/open (no residual armed state before any input):
  closeBtn.dispatchEvent({ type: 'click' });
  assert.equal(dialog.open, true, 'closeArmed must have been reset on close/open so first close still guards');
  closeBtn.dispatchEvent({ type: 'click' });
  assert.equal(dialog.open, false);
});

test('INK-20 T11: formatHubError translates known Go hub refusals to Polish and preserves fallback details', async () => {
  const { formatHubError } = await import('../assets/core/hub-errors.js');

  assert.match(formatHubError(new Error('httpapi: mission dispatch is refused when --http-allow-any is enabled'), 'pl'), /--http-allow-any/);
  assert.doesNotMatch(formatHubError(new Error('httpapi: mission dispatch is refused when --http-allow-any is enabled'), 'pl'), /mission dispatch is refused/);
  assert.match(formatHubError(new Error('httpapi: Content-Type must be application/json'), 'pl'), /Wymagany jest nagłówek Content-Type/);
  assert.match(formatHubError(new Error('httpapi: cross-origin request rejected'), 'pl'), /międzydomenowe/);
  assert.match(formatHubError(new Error('projects: module path is in the map twice'), 'pl'), /dwukrotnie/);
  assert.match(formatHubError(new Error('projects: production ref must be a branch or a tag, such as origin/main'), 'pl'), /Gałąź produkcyjna/);
  assert.match(formatHubError(new Error('village: invalid layout: tile (1,2) is water'), 'pl'), /Nieprawidłowy układ wioski/);
  assert.match(formatHubError(new Error('village: project not found'), 'pl'), /Nie znaleziono projektu/);

  // English mode preserves original server text.
  assert.equal(formatHubError(new Error('village: project not found'), 'en'), 'village: project not found');

  // Unknown technical error falls back cleanly to raw detail.
  assert.equal(formatHubError(new Error('ECONNRESET 127.0.0.1'), 'pl'), 'ECONNRESET 127.0.0.1');

  // Verify app.js wires formatHubError for village save/reset/generate and hub sync errors.
  const appSrc = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  assert.match(appSrc, /from '\/assets\/core\/hub-errors\.js'/);
  assert.match(appSrc, /Nie udało się zapisać układu wioski/);
  assert.match(appSrc, /Nie udało się zresetować układu wioski/);
  assert.match(appSrc, /Błąd synchronizacji z hubem/);
  assert.match(appSrc, /Nie udało się wygenerować układu wioski/);
});
