/* A mission can work in a directory of its own (ADR 0033): the launch dialog offers it,
   ticked when somebody already works in the folder. The answers have the shapes of
   internal/platform/api/types.go. */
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

const { keptView, worktreeBox, worksInFolder } = await import('../assets/app/mission-worktree.js');
const { createMissionDialogController } = await import('../assets/app/mission-dialog.js');

const LIVE = { mission_id: 'M1', project: 'shop', cwd: '/shop', status: 'running' };
const FREE = { refused: '', uncommitted: 0 };

/* ---- who works in the folder ---- */

test('any live mission or session of the project works in its folder', () => {
  for (const [mission, want] of [
    [LIVE, true],
    [{ ...LIVE, status: 'queued' }, true],
    [{ ...LIVE, status: 'finished' }, false],
    [{ ...LIVE, status: 'stopped', end_unconfirmed: true }, true],
    [{ ...LIVE, project: 'other', cwd: '/other' }, false],
    [{ ...LIVE, host: 'mini' }, false],
    [{ ...LIVE, worktree: { dir: '/shop/.agentink/worktrees/M1', branch: 'agentink/M1' } }, false],
  ]) assert.equal(worksInFolder([mission], 'shop', ''), want, JSON.stringify(mission));
  assert.equal(worksInFolder([{ ...LIVE, project: '' }], '', '/shop'), true, 'without a project the folder is compared');
  assert.equal(worksInFolder([{ ...LIVE, project: '' }], '', ''), false);
  assert.equal(worksInFolder(undefined, 'shop', ''), false);
});

/* ---- the box ---- */

test('the box is ticked in advance only when somebody works in the folder', () => {
  assert.deepEqual([true, false].map((busy) => worktreeBox({ busy, preview: FREE }, 'en').checked), [true, false]);
});

test('what the owner chose stays, whoever works there', () => {
  assert.equal(worktreeBox({ busy: true, choice: false, preview: FREE }, 'en').checked, false);
  assert.equal(worktreeBox({ busy: false, choice: true, preview: FREE }, 'en').checked, true);
});

test('a mission that cannot have a directory gets no tick, and the reason', () => {
  for (const [refused, lang, words] of [
    ['spec', 'en', /leads a spec/], ['spec', 'pl', /prowadzi spec/],
    ['no_repository', 'en', /nothing.*committed/i], ['no_repository', 'pl', /commita/],
    ['moon', 'en', /cannot/],
  ]) {
    const box = worktreeBox({ busy: true, choice: true, preview: { refused } }, lang);
    assert.deepEqual([box.checked, box.disabled], [false, true]);
    assert.match(box.note, words);
  }
});

test('the note counts the files that the directory will not have', () => {
  const note = (uncommitted, lang) => worktreeBox({ busy: true, preview: { uncommitted } }, lang).note;
  assert.match(note(1, 'en'), /1 uncommitted file /);
  assert.match(note(3, 'en'), /3 uncommitted files /);
  for (const [n, words] of [[1, /1 niezacommitowanego pliku/], [2, /2 niezacommitowanych plików/], [22, /22 niezacommitowanych plików/]]) assert.match(note(n, 'pl'), words);
  assert.doesNotMatch(note(0, 'en'), /uncommitted/);
});

test('without the tick in a busy folder the note says that the mission will wait', () => {
  assert.match(worktreeBox({ busy: true, choice: false, preview: { uncommitted: 3 } }, 'en').note, /will wait/);
  assert.equal(worktreeBox({ busy: false, preview: FREE }, 'en').note, '');
});

/* ---- the dialog ---- */

function node(tag = 'div') {
  return {
    nodeType: 1, tagName: tag.toUpperCase(), attributes: {}, children: [], dataset: {}, listeners: {}, style: {}, options: [],
    value: '', textContent: '', hidden: false, disabled: false, checked: false, open: false,
    classList: { add() {}, remove() {}, contains: () => false, toggle() {} },
    setAttribute(k, v) { this.attributes[k] = String(v); },
    getAttribute(k) { return this.attributes[k] ?? null; },
    append(...nodes) { this.children.push(...nodes); },
    replaceChildren(...nodes) { this.children = nodes; },
    addEventListener(type, fn) { this.listeners[type] = fn; },
    querySelectorAll: () => [],
    focus() {},
    showModal() { this.open = true; },
    close() { this.open = false; },
  };
}

function el(tag, attrs, ...children) {
  const n = node(tag);
  if (attrs?.value !== undefined) n.value = attrs.value;
  n.append(...children);
  return n;
}

function dialog(t, { missions = [LIVE], worktree = { uncommitted: 2 }, refuse } = {}) {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const byId = new Map();
  const $ = (id) => byId.get(id) ?? byId.set(id, node()).get(id);
  const before = globalThis.document;
  globalThis.document = {
    documentElement: { lang: 'en' }, createElement: node, getElementById: $,
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    querySelector: () => null, querySelectorAll: () => [], addEventListener() {},
  };
  t.after(() => { globalThis.document = before; });

  const asked = { preview: [], launch: [] };
  const projects = [{ slug: 'shop', name: 'Shop', path: '/shop' }, { slug: 'other', name: 'Other', path: '/other' }];
  const state = { projects, missions, hosts: [], workflowPresets: [], garrisonFormat: 'agy', hubStatus: { agent_launch_enabled: true } };
  const ctrl = createMissionDialogController({
    state, el,
    DEFAULT_WORKFLOW: { id: 'spec-flow' },
    apiFetch: async (url, options) => {
      const body = JSON.parse(options.body);
      if (url.endsWith('/preview')) {
        asked.preview.push(body);
        return { command_preview: 'claude', worktree: body.worktree ? worktree : { refused: worktree.refused } };
      }
      asked.launch.push(body);
      if (refuse) throw Object.assign(new Error(refuse), { status: 422 });
      return { mission_id: 'M2', project: 'shop', profile: 'claude', status: 'queued' };
    },
    showBanner() {}, shellQuote: (s) => s, normalizeTags: () => [],
    workflowForProject: () => ({ id: 'spec-flow' }), getActiveVillageProject: () => projects[0],
    isActiveMission: () => true, isWaitingMission: () => false, missionsForProject: () => [], missionActivityLabel: () => '',
    openMissionTimeline() {}, getMissionsController: () => ({ selectRun() {} }), getMissionDialogAttachments: () => null,
    selectProjectFilter() {}, switchView() {}, refreshAll: async () => {},
  });
  const open = (project = projects[0]) => {
    ctrl.openMissionDialog(project);
    $('m-project').value = project.slug;
    ctrl.updateMissionPreview(true);
  };
  const tick = (on) => {
    $('m-worktree').checked = on;
    $('m-worktree').listeners.change();
  };
  return { $, asked, state, ctrl, open, tick };
}

test('beside a live mission the dialog launches in a directory of its own', async (t) => {
  const { $, asked, ctrl, open } = dialog(t);
  open();
  assert.deepEqual([$('m-worktree-row').hidden, $('m-worktree').checked], [false, true]);
  $('m-prompt').value = 'Fix the price';
  await ctrl.fetchMissionServerPreview();
  assert.equal(asked.preview.at(-1).worktree, true);
  assert.match($('m-worktree-note').textContent, /2 uncommitted files/);
  await ctrl.submitMissionLaunch();
  assert.equal(asked.launch[0].worktree, true);
});

test('in a free folder it does not, until the owner ticks the box', async (t) => {
  const { $, asked, ctrl, open, tick } = dialog(t, { missions: [] });
  open();
  assert.equal($('m-worktree').checked, false);
  $('m-prompt').value = 'Fix the price';
  await ctrl.submitMissionLaunch();
  assert.equal(asked.launch[0].worktree, undefined);

  open();
  tick(true);
  ctrl.updateMissionPreview(true);
  assert.equal($('m-worktree').checked, true, 'typing on does not lose the tick');
  $('m-prompt').value = 'Fix the price';
  await ctrl.submitMissionLaunch();
  assert.equal(asked.launch[1].worktree, true);
});

test('the choice is for one project and one opening of the dialog', (t) => {
  const { $, ctrl, open, tick } = dialog(t);
  open();
  tick(false);
  assert.equal($('m-worktree').checked, false);
  $('m-project').value = 'other';
  ctrl.updateMissionPreview(true);
  tick(false);
  $('m-project').value = 'shop';
  ctrl.updateMissionPreview(true);
  assert.equal($('m-worktree').checked, true, 'the folder is busy again');
  tick(false);
  open();
  assert.equal($('m-worktree').checked, true);
});

test('a mission that leads a spec is launched without it, and says why', async (t) => {
  const { $, asked, ctrl, open } = dialog(t, { worktree: { refused: 'spec' } });
  open();
  $('m-prompt').value = '/spec INK-7';
  await ctrl.fetchMissionServerPreview();
  assert.deepEqual([$('m-worktree').checked, $('m-worktree').disabled], [false, true]);
  assert.match($('m-worktree-note').textContent, /leads a spec/);
  await ctrl.submitMissionLaunch();
  assert.equal(asked.launch[0].worktree, undefined);

  $('m-project').value = 'other'; // what the hub said of one project is not said of another
  ctrl.updateMissionPreview(true);
  assert.equal($('m-worktree').disabled, false);
});

test('there is nothing to offer without a folder or on another machine', (t) => {
  const { $, state, ctrl, open } = dialog(t);
  state.hosts = [{ name: 'mini', state: 'connected' }];
  open();
  $('m-host').value = 'mini';
  ctrl.updateMissionPreview(true);
  assert.deepEqual([$('m-worktree-row').hidden, $('m-worktree').checked], [true, false]);
  $('m-host').value = '';
  $('m-project').value = '';
  ctrl.updateMissionPreview(true);
  assert.equal($('m-worktree-row').hidden, true);
  $('m-cwd').value = '/shop';
  ctrl.updateMissionPreview(true);
  assert.equal($('m-worktree-row').hidden, false);
});

test('a refusal at the launch is said, and the dialog stays', async (t) => {
  const { $, ctrl, open } = dialog(t, { refuse: 'nothing in the folder is committed yet' });
  open();
  $('m-prompt').value = 'Fix the price';
  await ctrl.submitMissionLaunch();
  assert.match($('m-form-error').textContent, /committed yet/);
  assert.equal($('m-prompt').value, 'Fix the price');
});

test('keptView explains dependent mission holding a parent worktree', () => {
  const dep = { mission_id: 'M-DEP', project: 'shop', status: 'queued', prompt: 'Follow-up task C' };
  const en = keptView({ reasons: [{ reason: 'dependent', mission_id: 'M-DEP' }] }, [dep], 'en');
  assert.match(en.reasons[0].text, /Follow-up task C/);
  assert.match(en.reasons[0].text, /depends/i);
  assert.equal(en.reasons[0].holder, 'M-DEP');

  const pl = keptView({ reasons: [{ reason: 'dependent', mission_id: 'M-DEP' }] }, [dep], 'pl');
  assert.match(pl.reasons[0].text, /Follow-up task C/);
  assert.match(pl.reasons[0].text, /zależy/i);
});
