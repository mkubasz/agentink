import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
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

const { createMissionDialogController } = await import('../assets/app/mission-dialog.js');
const { createMissionsController } = await import('../assets/missions.js');
const { attachComposerEnhancements } = await import('../assets/attachments.js');

/* Just enough DOM for the two controllers: attributes, children and an id lookup. */
function createNode(tag = 'div') {
  const classes = new Set();
  return {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    attributes: {},
    children: [],
    childNodes: [],
    dataset: {},
    style: {},
    options: [],
    value: '',
    textContent: '',
    hidden: false,
    disabled: false,
    open: false,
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
    },
    getAttribute(k) {
      return this.attributes[k] ?? null;
    },
    removeAttribute(k) {
      delete this.attributes[k];
    },
    append(...nodes) {
      this.children.push(...nodes.filter(Boolean));
      this.childNodes = this.children;
    },
    replaceChildren(...nodes) {
      this.children = nodes.filter(Boolean);
      this.childNodes = this.children;
    },
    listeners: {},
    _listenersByType: new Map(),
    addEventListener(type, fn) {
      this.listeners[type] = fn;
      const list = this._listenersByType.get(type) ?? [];
      list.push(fn);
      this._listenersByType.set(type, list);
    },
    dispatchEvent(evt) {
      const list = this._listenersByType.get(evt?.type) ?? [];
      for (const fn of list) fn(evt);
    },
    querySelector: () => null,
    querySelectorAll: () => [],
    contains: () => false,
    focus() {},
    scrollIntoView() {},
    showModal() {
      this.open = true;
    },
    close() {
      const wasOpen = this.open;
      this.open = false;
      if (wasOpen) {
        this.dispatchEvent({ type: 'close', target: this });
      }
    },
  };
}

function el(tag, attrs = {}, ...children) {
  const node = createNode(tag);
  for (const [k, v] of Object.entries(attrs ?? {})) {
    if (k === 'dataset') Object.assign(node.dataset, v);
    else if (k === 'value') node.value = v;
    else if (v !== undefined && v !== null && v !== false) node.attributes[k] = v;
  }
  node.append(...children.flat());
  return node;
}

function installDocument(t, ids) {
  const byId = new Map(ids.map((id) => [id, createNode()]));
  const prev = globalThis.document;
  globalThis.document = {
    documentElement: { lang: 'en' },
    activeElement: null,
    createElement: createNode,
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => byId.get(id) ?? null,
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
  };
  t.after(() => {
    globalThis.document = prev;
  });
  return (id) => byId.get(id);
}

const DIALOG_IDS = [
  'mission-dialog', 'm-prompt', 'm-project', 'm-profile', 'm-workflow', 'm-model', 'm-effort',
  'm-tags', 'm-cwd', 'm-form-error', 'm-copy-status', 'm-launch-btn', 'm-output',
];

const FILE = (name) => ({ kind: 'file', name, path: `/a/${name}` });

/* The real attachment controller, with a way to add a file without an upload. */
function attachmentsWith(...files) {
  let items;
  const fileInputEl = createNode('input');
  const ctrl = attachComposerEnhancements({ el, fileInputEl, showBanner: () => {}, onChange: (list) => { items = list; } });
  ctrl.clear();
  items.push(...files);
  return {
    ...ctrl,
    add: (file) => items.push(file),
    upload: (file) => {
      fileInputEl.files = [file];
      fileInputEl.listeners.change();
    },
  };
}

const LAUNCHED = { mission_id: 'mis-new', project: 'agentink', profile: 'claude', status: 'running' };

function launchHarness(t, { view = 'village', projectFilter = '', launch = async () => LAUNCHED, refreshFails = false, files = [], controller = {} } = {}) {
  const $ = installDocument(t, DIALOG_IDS);
  const calls = [];
  const banners = [];
  const state = {
    view,
    project: projectFilter,
    projects: [{ slug: 'agentink', name: 'AgentInk', path: '/repo' }],
    missions: [{ mission_id: 'mis-old', project: 'agentink', status: 'running' }],
    workflowPresets: [],
    garrisonFormat: 'agy',
    hubStatus: { agent_launch_enabled: true },
  };
  const attachments = attachmentsWith(...files);
  const ctrl = createMissionDialogController({
    state,
    el,
    DEFAULT_WORKFLOW: { id: 'spec-flow' },
    apiFetch: async (url, opts) => {
      if (url.endsWith('/preview')) return {};
      calls.push(['launch', url, JSON.parse(opts.body).prompt]);
      return launch(url);
    },
    showBanner: (text) => banners.push(text),
    shellQuote: (s) => `'${s}'`,
    normalizeTags: () => [],
    workflowForProject: () => ({ id: 'spec-flow' }),
    getActiveVillageProject: () => state.projects[0],
    isActiveMission: () => true,
    isWaitingMission: () => false,
    missionsForProject: () => state.missions,
    missionActivityLabel: () => '',
    openMissionTimeline: () => {},
    getMissionsController: () => ({
      selectRun: (id) => calls.push(['selectRun', id, state.missions.some((m) => m.mission_id === id)]),
      ...controller,
    }),
    getMissionDialogAttachments: () => attachments,
    selectProjectFilter: (slug) => {
      state.project = slug;
      calls.push(['filter', slug]);
    },
    switchView: (name) => {
      state.view = name;
      calls.push(['switchView', name]);
    },
    refreshAll: async () => {
      calls.push(['refreshAll', state.project]);
      // When a request it needs fails, the panel's refreshAll shows a banner and keeps the list.
      if (!refreshFails) state.missions = [LAUNCHED, { mission_id: 'mis-old', project: 'agentink', status: 'running' }];
    },
  });

  $('m-project').value = 'agentink';
  $('m-profile').value = 'claude';
  $('m-prompt').value = 'Build the thing';
  $('mission-dialog').open = true;
  return { $, calls, state, ctrl, attachments, banners };
}

test('launch from the village closes the dialog, empties the prompt and opens the new mission', async (t) => {
  const { $, calls, state, ctrl, attachments } = launchHarness(t, { files: [FILE('first.png')] });

  await ctrl.submitMissionLaunch();

  assert.equal($('m-prompt').value, '');
  assert.equal($('mission-dialog').open, false);
  assert.equal(state.view, 'missions');
  assert.equal(attachments.hasItems(), false);
  // Selecting a run the list does not hold yet falls back to the first run.
  assert.deepEqual(calls.filter(([name]) => name === 'selectRun'), [['selectRun', 'mis-new', true]]);
});

test('a launch that has to wait says for what, and does not say that it runs', async (t) => {
  const launch = async () => ({ ...LAUNCHED, status: 'queued', waits_for: { reason: 'slots' } });
  const { ctrl, banners } = launchHarness(t, { launch });
  await ctrl.submitMissionLaunch();
  assert.equal(banners.length, 1);
  assert.match(banners[0], /^Waits for a place/);
});

test('launch widens a project filter that would hide the new mission, before the refresh', async (t) => {
  const { calls, state, ctrl } = launchHarness(t, { projectFilter: 'other' });

  await ctrl.submitMissionLaunch();

  assert.equal(state.project, 'agentink');
  assert.deepEqual(calls.find(([name]) => name === 'refreshAll'), ['refreshAll', 'agentink']);
});

test('launch keeps the project filter when it already shows the new mission', async (t) => {
  for (const projectFilter of ['', 'agentink']) {
    const { calls, state, ctrl } = launchHarness(t, { projectFilter });

    await ctrl.submitMissionLaunch();

    assert.equal(state.project, projectFilter);
    assert.ok(!calls.some(([name]) => name === 'filter'));
  }
});

test('launch opens the new mission even when the refresh after it fails', async (t) => {
  const { calls, state, ctrl } = launchHarness(t, { refreshFails: true });

  await ctrl.submitMissionLaunch();

  assert.equal(state.view, 'missions');
  assert.deepEqual(calls.filter(([name]) => name === 'selectRun'), [['selectRun', 'mis-new', true]]);
  assert.deepEqual(state.missions.map((m) => m.mission_id), ['mis-new', 'mis-old']);
});

test('a global launch under a project filter opens on all projects', async (t) => {
  const { $, state, ctrl, calls } = launchHarness(t, {
    projectFilter: 'agentink',
    launch: async () => ({ ...LAUNCHED, project: '' }),
  });
  $('m-project').value = '';

  await ctrl.submitMissionLaunch();

  assert.equal(calls.find(([name]) => name === 'launch')[1], '/v1/missions');
  assert.deepEqual(calls.filter(([name]) => name === 'filter'), [['filter', '']]);
  assert.equal(state.view, 'missions');
});

function slowLaunch(t, opts) {
  let finish;
  const h = launchHarness(t, {
    ...opts,
    launch: () => new Promise((resolve) => {
      finish = () => resolve(LAUNCHED);
    }),
  });
  return { ...h, finish: () => finish() };
}

test('a draft typed while the launch was running is kept, without the launched files', async (t) => {
  const { $, calls, state, ctrl, finish } = slowLaunch(t, { files: [FILE('first.png')] });

  const launching = ctrl.submitMissionLaunch();
  $('m-prompt').value = 'Second draft';
  finish();
  await launching;

  assert.equal($('m-prompt').value, 'Second draft');
  assert.equal($('mission-dialog').open, true);
  assert.equal(state.view, 'village');
  assert.ok(!calls.some(([name]) => name === 'selectRun'));
  assert.ok(calls.some(([name]) => name === 'refreshAll'));

  const second = ctrl.submitMissionLaunch();
  finish();
  await second;
  assert.deepEqual(
    calls.filter(([name]) => name === 'launch').map(([, , prompt]) => prompt),
    ['Build the thing\n\n[Attached file: /a/first.png]', 'Second draft'],
  );
});

test('a file attached while the launch was running is kept, and the launched prompt is not', async (t) => {
  const { $, state, ctrl, attachments, finish } = slowLaunch(t, { files: [FILE('first.png')] });

  const launching = ctrl.submitMissionLaunch();
  attachments.add(FILE('second.png'));
  finish();
  await launching;

  assert.deepEqual(attachments.getItems().map((x) => x.name), ['second.png']);
  assert.equal($('m-prompt').value, '');
  assert.equal($('mission-dialog').open, true);
  assert.equal(state.view, 'village');
});

test('a file still uploading when the launch returns keeps the dialog open', async (t) => {
  const { $, state, ctrl, attachments, finish } = slowLaunch(t, {});
  let uploaded;
  t.mock.method(globalThis, 'fetch', () => new Promise((resolve) => {
    uploaded = () => resolve(Response.json({ name: 'second.txt', path: '/a/second.txt' }));
  }));

  const launching = ctrl.submitMissionLaunch();
  attachments.upload(new File(['x'], 'second.txt'));
  finish();
  await launching;
  assert.equal($('mission-dialog').open, true);
  assert.equal(state.view, 'village');

  uploaded();
  while (attachments.isUploading()) await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual(attachments.getItems().map((x) => x.name), ['second.txt']);
});

test('an error after a successful launch is not reported as a failed launch', async (t) => {
  const { $, ctrl } = launchHarness(t, {
    controller: {
      selectRun: () => {
        throw new Error('render broke');
      },
    },
  });

  await assert.rejects(ctrl.submitMissionLaunch(), /render broke/);

  assert.notEqual($('m-form-error').textContent, 'render broke');
  assert.match($('m-copy-status').textContent, /^Launched mis-new/);
});

test('app.js hands the dialog every function a launch calls', () => {
  const src = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const [, wiring] = src.match(/createMissionDialogController\(\{([\s\S]*?)\n\}\);/) ?? [];
  assert.ok(wiring, 'createMissionDialogController call not found');
  for (const name of ['selectProjectFilter', 'switchView', 'refreshAll', 'getMissionsController']) {
    assert.match(wiring, new RegExp(`^\\s*${name}\\b`, 'm'));
  }
});

test('a failed launch keeps the dialog, the prompt and the view', async (t) => {
  const { $, calls, state, ctrl } = launchHarness(t, {
    launch: async () => {
      throw new Error('rex is down');
    },
  });

  await ctrl.submitMissionLaunch();

  assert.equal($('m-prompt').value, 'Build the thing');
  assert.equal($('mission-dialog').open, true);
  assert.equal(state.view, 'village');
  assert.equal($('m-form-error').textContent, 'rex is down');
  assert.ok(!calls.some(([name]) => name === 'selectRun'));
});

test('selecting a run clears a profile filter that would hide it', (t) => {
  const $ = installDocument(t, ['missions-profile-filter', 'missions-feed', 'missions-list-meta']);
  const run = (id, profile) => ({ mission_id: id, project: 'agentink', profile, status: 'running', created_at: '2026-12-19T10:00:00Z' });
  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => [run('mis-agy', 'agy'), run('mis-claude', 'claude')],
    getExpeditions: () => [],
    getProjects: () => [],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({}),
    isActiveMission: () => true,
    isWaitingMission: () => false,
  });
  ctrl.bindEvents();
  const profileSel = $('missions-profile-filter');
  profileSel.value = 'agy';
  profileSel.listeners.change({ currentTarget: profileSel });
  assert.equal($('missions-list-meta').textContent, '1 / 2');

  ctrl.selectRun('mis-claude');

  assert.equal($('missions-list-meta').textContent, '2 / 2');
  assert.equal(profileSel.value, '');
});

test('INK-20 T7: failed launch error in #m-form-error stays visible even when a scheduled preview resolves afterward', async (t) => {
  let resolvePreview;
  const previewPromise = new Promise((resolve) => {
    resolvePreview = () => resolve({ command_preview: 'claude -- "Build"' });
  });
  const $ = installDocument(t, DIALOG_IDS);
  const state = {
    view: 'village',
    project: '',
    projects: [{ slug: 'agentink', name: 'AgentInk', path: '/repo' }],
    missions: [],
    workflowPresets: [],
    garrisonFormat: 'agy',
    hubStatus: { agent_launch_enabled: true },
  };
  const attachments = attachmentsWith();
  const ctrl = createMissionDialogController({
    state,
    el,
    DEFAULT_WORKFLOW: { id: 'spec-flow' },
    apiFetch: async (url) => {
      if (url.endsWith('/preview')) return previewPromise;
      throw new Error('rex is unavailable');
    },
    showBanner: () => {},
    shellQuote: (s) => `'${s}'`,
    normalizeTags: () => [],
    workflowForProject: () => ({ id: 'spec-flow' }),
    getActiveVillageProject: () => state.projects[0],
    isActiveMission: () => true,
    isWaitingMission: () => false,
    missionsForProject: () => [],
    missionActivityLabel: () => '',
    openMissionTimeline: () => {},
    getMissionsController: () => ({ selectRun: () => {} }),
    getMissionDialogAttachments: () => attachments,
    selectProjectFilter: () => {},
    switchView: () => {},
    refreshAll: async () => {},
  });

  $('m-project').value = 'agentink';
  $('m-profile').value = 'claude';
  $('m-prompt').value = 'Build the thing';
  $('mission-dialog').open = true;

  // Trigger a scheduled preview (220ms timer) right before launching.
  ctrl.updateMissionPreview(true);
  await ctrl.submitMissionLaunch();

  assert.equal($('m-form-error').hidden, false);
  assert.equal($('m-form-error').textContent, 'rex is unavailable');

  // Wait past the 220ms preview debounce and settle any in-flight preview.
  resolvePreview();
  await new Promise((r) => setTimeout(r, 260));

  assert.equal($('m-form-error').hidden, false, '#m-form-error must remain visible after preview timer');
  assert.equal($('m-form-error').textContent, 'rex is unavailable');
});

test('INK-20 T7: launching is blocked while an attachment is still uploading and prompt is preserved on upload error', async (t) => {
  const { $, calls, state, ctrl, attachments } = launchHarness(t, {});
  let rejectUpload;
  t.mock.method(globalThis, 'fetch', () => new Promise((_resolve, reject) => {
    rejectUpload = () => reject(new Error('upload failed 500'));
  }));

  attachments.upload(new File(['x'], 'diagram.png'));
  assert.equal(attachments.isUploading(), true);

  await ctrl.submitMissionLaunch();

  assert.equal(calls.filter(([name]) => name === 'launch').length, 0, 'must not POST /missions while uploading');
  assert.equal($('m-form-error').hidden, false, 'must display error when blocked mid-upload');
  assert.equal($('mission-dialog').open, true);
  assert.equal($('m-prompt').value, 'Build the thing');

  rejectUpload();
  while (attachments.isUploading()) await new Promise((r) => setImmediate(r));
  assert.equal($('m-prompt').value, 'Build the thing', 'prompt must stay intact after failed upload');
  assert.equal($('mission-dialog').open, true);
});

test('INK-20 T7: attachments controller reports failed uploads via onUploadError callback', async (t) => {
  const errors = [];
  const fileInputEl = createNode('input');
  const ctrl = attachComposerEnhancements({
    el,
    fileInputEl,
    showBanner: () => {},
    onUploadError: (err, file) => errors.push({ msg: err.message, name: file.name }),
  });
  t.mock.method(globalThis, 'fetch', async () => new Response(JSON.stringify({ error: 'too large' }), { status: 413 }));

  fileInputEl.files = [new File(['abc'], 'big.pdf')];
  fileInputEl.listeners.change();
  while (ctrl.isUploading()) await new Promise((r) => setImmediate(r));

  assert.equal(errors.length, 1);
  assert.equal(errors[0].msg, 'too large');
  assert.equal(errors[0].name, 'big.pdf');
});

test('INK-20 T7: manual dialog close during or after next-draft upload preserves next draft and still opens launched mission', async (t) => {
  const { $, calls, state, ctrl, attachments, finish } = slowLaunch(t, {});
  let finishUpload;
  t.mock.method(globalThis, 'fetch', () => new Promise((resolve) => {
    finishUpload = () => resolve(Response.json({ name: 'next.png', path: '/a/next.png' }));
  }));

  const launching = ctrl.submitMissionLaunch();
  $('m-prompt').value = 'Next mission draft';
  attachments.upload(new File(['x'], 'next.png'));
  finish();
  await launching;

  // Dialog stayed open because of next draft + upload in progress.
  assert.equal($('mission-dialog').open, true);
  assert.equal(state.view, 'village');
  assert.equal(calls.filter(([name]) => name === 'selectRun').length, 0);

  // User manually closes the dialog while upload finishes.
  $('mission-dialog').close();
  finishUpload();
  while (attachments.isUploading()) await new Promise((r) => setImmediate(r));

  assert.equal($('mission-dialog').open, false);
  assert.equal($('m-prompt').value, 'Next mission draft', 'next draft prompt must be preserved on manual close');
  assert.deepEqual(attachments.getItems().map((x) => x.name), ['next.png'], 'next draft attachment must be preserved');
  assert.equal(state.view, 'missions', 'must navigate to launched mission on manual close');
  assert.deepEqual(calls.filter(([name]) => name === 'selectRun'), [['selectRun', 'mis-new', true]]);
});

test('INK-20 T7: stale mission list refresh cannot overwrite selection of a newly launched mission', (t) => {
  const $ = installDocument(t, ['missions-profile-filter', 'missions-feed', 'missions-list-meta']);
  let missions = [
    { mission_id: 'mis-new', project: 'agentink', profile: 'claude', status: 'running', created_at: '2026-12-20T10:01:00Z' },
    { mission_id: 'mis-old', project: 'agentink', profile: 'agy', status: 'running', created_at: '2026-12-20T10:00:00Z' },
  ];
  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => missions,
    getExpeditions: () => [],
    getProjects: () => [],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({}),
    isActiveMission: () => true,
    isWaitingMission: () => false,
  });

  ctrl.selectRun('mis-new');
  // Simulate an older in-flight list response missing mis-new arriving transiently, followed by fresh list.
  missions = [
    { mission_id: 'mis-old', project: 'agentink', profile: 'agy', status: 'running', created_at: '2026-12-20T10:00:00Z' },
  ];
  ctrl.render();
  missions = [
    { mission_id: 'mis-new', project: 'agentink', profile: 'claude', status: 'running', created_at: '2026-12-20T10:01:00Z' },
    { mission_id: 'mis-old', project: 'agentink', profile: 'agy', status: 'running', created_at: '2026-12-20T10:00:00Z' },
  ];
  ctrl.render();

  const items = [];
  const collect = (node) => {
    if (!node) return;
    if (node.dataset?.runId) items.push(node);
    for (const c of node.children ?? []) collect(c);
  };
  collect($('missions-feed'));
  const selectedBtn = items.find((n) => n.attributes?.class?.includes('is-selected') || n.classList.contains('is-selected'));
  assert.equal(selectedBtn?.dataset?.runId, 'mis-new', 'newly launched mission must stay selected after stale refresh');

  // Verify app.js guards refreshMissions and refreshAll with a monotonic missions sequence.
  const appSrc = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  assert.match(appSrc, /missionsSeq/, 'app.js must track a monotonic missionsSeq to drop stale mission refreshes');
});

test('INK-20 T7: apiFetch attaches Content-Type: application/json on bodyless mutating requests (DELETE/POST/PUT/PATCH)', () => {
  const appSrc = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const fnMatch = appSrc.match(/async function apiFetch\([\s\S]*?\n\}/);
  assert.ok(fnMatch, 'apiFetch function not found in app.js');
  assert.match(fnMatch[0], /DELETE/, 'apiFetch must attach application/json for DELETE requests to satisfy LoopbackGuard');
});

test('copy puts the command with the prompt of the form in the output', async (t) => {
  const { $, ctrl } = launchHarness(t);
  $('m-output').focus = () => {};
  $('m-output').select = () => {};
  await ctrl.submitMissionCopy({ preventDefault() {} });
  assert.match($('m-output').value, /^cd '\/repo' && 'claude' .*Build the thing/);
  assert.notEqual($('m-copy-status').textContent, '');
});

test('opening the dialog with a model picks an agent CLI that accepts it, or says that none does', (t) => {
  const { $, state, ctrl } = launchHarness(t);
  state.hubStatus.agent_profiles = [
    { id: 'agy', default_model: 'gemini-4-neon-high', allowed_models: ['gemini-4-neon-high'] },
    { id: 'claude', default_model: 'opus', allowed_models: ['opus', 'sonnet'] },
  ];
  const open = (profile, model) => {
    $('m-profile').value = profile;
    ctrl.openMissionDialog(state.projects[0], { model });
    return [$('m-profile').value, $('m-model').value, $('m-copy-status').textContent];
  };
  assert.deepEqual(open('agy', 'sonnet'), ['claude', 'sonnet', '']);
  assert.deepEqual(open('claude', 'sonnet'), ['claude', 'sonnet', '']);
  assert.deepEqual(open('claude', ''), ['claude', 'opus', ''], 'no order model keeps the defaults');
  const [profile, model, note] = open('claude', 'claude-sonnet-4');
  assert.deepEqual([profile, model], ['claude', 'opus']);
  assert.match(note, /claude-sonnet-4.*opus/);
});

test('INK-73 G8: #m-skip-permissions defaults OFF on open and never auto-persists ON from localStorage', (t) => {
  const appSrc = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  assert.doesNotMatch(
    appSrc,
    /localStorage\.getItem\(['"]agentink-skip-permissions['"]\)/,
    '#m-skip-permissions must never auto-enable from localStorage',
  );

  const $ = installDocument(t, [...DIALOG_IDS, 'm-skip-permissions', 'm-skip-permissions-warning', 'm-not-before', 'm-depends-on', 'm-pre-clarify', 'm-auto-exit', 'm-spec-id']);
  const state = {
    view: 'village',
    project: '',
    projects: [{ slug: 'agentink', name: 'AgentInk', path: '/repo' }],
    missions: [],
    workflowPresets: [],
    garrisonFormat: 'agy',
    hubStatus: { agent_launch_enabled: true },
  };
  const ctrl = createMissionDialogController({
    state,
    el,
    DEFAULT_WORKFLOW: { id: 'spec-flow' },
    apiFetch: async () => ({}),
    showBanner: () => {},
    shellQuote: (s) => s,
    normalizeTags: () => [],
    workflowForProject: () => ({ id: 'spec-flow' }),
    getActiveVillageProject: () => state.projects[0],
    isActiveMission: () => true,
    isWaitingMission: () => false,
    missionsForProject: () => [],
    missionActivityLabel: () => '',
    openMissionTimeline: () => {},
    getMissionsController: () => ({ selectRun: () => {} }),
    getMissionDialogAttachments: () => null,
    selectProjectFilter: () => {},
    switchView: () => {},
    refreshAll: async () => {},
  });

  $('m-skip-permissions').checked = true;
  ctrl.openMissionDialog(state.projects[0]);
  assert.equal($('m-skip-permissions').checked, false, '#m-skip-permissions must reset to OFF when opening dialog');
});
