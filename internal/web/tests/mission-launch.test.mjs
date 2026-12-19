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
    addEventListener(type, fn) {
      this.listeners[type] = fn;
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
      this.open = false;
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
    showBanner: () => {},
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
  return { $, calls, state, ctrl, attachments };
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
