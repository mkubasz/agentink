/* INK-19: what the panel says about missions on a registered machine (ADR 0022).
   Every example is a file of fixtures/hosts/, in the hub's shape: the files at
   the top level are GET /v1/hosts entries, which a Go test decodes into the
   hub's own type; the folders hold missions, previews, branches and changes. */
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ASSETS_DIR = path.resolve(HERE, '../assets');
const FIXTURES = path.join(HERE, 'fixtures', 'hosts');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const hosts = await import('../assets/hosts.js');
const { createMissionDialogController } = await import('../assets/app/mission-dialog.js');
const { fileRequest, fileNote, readFailedNote } = await import('../assets/mission-changes.js');

const fixture = (name) => JSON.parse(fs.readFileSync(path.join(FIXTURES, name), 'utf8'));
const OPTS = { timeZone: 'UTC' };

/* Just enough DOM: attributes, children, listeners and an id lookup. */
function createNode(tag = 'div') {
  const classes = new Set();
  return {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    attributes: {},
    children: [],
    dataset: {},
    style: {},
    value: '',
    textContent: '',
    hidden: false,
    disabled: false,
    open: false,
    listeners: {},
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
    get options() {
      return this.children.filter((c) => c.tagName === 'OPTION');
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
      for (const n of nodes.flat()) {
        if (n === null || n === undefined || n === false) continue;
        this.children.push(typeof n === 'string' ? { nodeType: 3, textContent: n } : n);
      }
    },
    replaceChildren(...nodes) {
      this.children = [];
      this.append(...nodes);
    },
    addEventListener(type, fn) {
      this.listeners[type] = fn;
    },
    dispatchEvent() {},
    querySelector: () => null,
    querySelectorAll: () => [],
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
    else if (k.startsWith('on') && typeof v === 'function') node.listeners[k.slice(2).toLowerCase()] = v;
    else if (v !== undefined && v !== null && v !== false) node.attributes[k] = v;
  }
  if (attrs?.value !== undefined) node.value = attrs.value;
  node.append(...children);
  return node;
}

function textOf(node) {
  if (node === null || node === undefined) return '';
  if (typeof node === 'string') return node;
  if (node.nodeType === 3) return node.textContent;
  const own = node.children?.length ? node.children.map(textOf).join(' ') : node.textContent || '';
  return own.replace(/\s+/g, ' ').trim();
}

function findAll(node, pred, out = []) {
  if (!node || typeof node !== 'object') return out;
  if (pred(node)) out.push(node);
  for (const c of node.children ?? []) findAll(c, pred, out);
  return out;
}

const notesText = (view) => (view?.notes ?? []).map((n) => n.text).join('\n');

/* ---- the mission dialog ---- */

const DIALOG_IDS = [
  'mission-dialog', 'm-prompt', 'm-project', 'm-profile', 'm-workflow', 'm-model', 'm-effort', 'm-tags', 'm-cwd',
  'm-cwd-field', 'm-cwd-override', 'm-cwd-override-wrap', 'm-form-error', 'm-copy-status', 'm-launch-btn', 'm-output',
  'm-host', 'm-host-field', 'm-host-preview',
];

function dialogHarness(t, { preview = {}, launch = async () => ({ mission_id: 'mis-new', project: 'agentink', status: 'launching' }) } = {}) {
  const byId = new Map(DIALOG_IDS.map((id) => [id, createNode(id === 'm-host' || id === 'm-project' ? 'select' : 'div')]));
  byId.get('m-project').value = 'agentink';
  // The dialog's debounced preview would fire after the test; each test fetches it itself.
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const prev = globalThis.document;
  globalThis.document = {
    documentElement: { lang: 'pl' },
    createElement: createNode,
    createTextNode: (s) => ({ nodeType: 3, textContent: String(s) }),
    getElementById: (id) => byId.get(id) ?? null,
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
  };
  t.after(() => {
    globalThis.document = prev;
  });
  const calls = [];
  const state = {
    view: 'village',
    project: '',
    projects: [{ slug: 'agentink', name: 'AgentInk', path: '/repo' }],
    missions: [],
    hosts: [fixture('connected.json'), { ...fixture('revoked.json'), name: 'vps-old' }, { ...fixture('unknown.json'), name: 'vps-2' }],
    workflowPresets: [],
    garrisonFormat: 'agy',
    hubStatus: { agent_launch_enabled: true },
  };
  const ctrl = createMissionDialogController({
    state,
    el,
    DEFAULT_WORKFLOW: { id: 'spec-flow' },
    apiFetch: async (url, opts) => {
      const body = JSON.parse(opts.body);
      if (url.endsWith('/preview')) {
        calls.push(['preview', url, body]);
        return preview;
      }
      calls.push(['launch', url, body]);
      return launch(url, body);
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
    getMissionDialogAttachments: () => null,
    selectProjectFilter: () => {},
    switchView: () => {},
    refreshAll: async () => {},
  });
  return { $: (id) => byId.get(id), calls, state, ctrl };
}

test('host choice: the dialog offers every registered machine and sends the chosen one', async (t) => {
  const { $, calls, ctrl } = dialogHarness(t);

  ctrl.openMissionDialog({ slug: 'agentink', name: 'AgentInk', path: '/repo' });
  const select = $('m-host');
  const options = select.options.map((o) => [o.value, textOf(o)]);
  // This Mac first, then each machine with its reach; a revoked one is not offered.
  assert.deepEqual(options.map(([v]) => v), ['', 'vps-1', 'vps-2']);
  assert.match(options[0][1], /Ten Mac/);
  assert.match(options[1][1], /vps-1.*połączona/);
  assert.match(options[2][1], /vps-2.*nieznana/);
  assert.equal($('m-host-field').hidden, false);

  select.value = 'vps-1';
  select.listeners.change?.();
  $('m-cwd').value = '/somewhere/on/the/mac';
  $('m-prompt').value = 'Zrób INK-30';
  await ctrl.fetchMissionServerPreview();
  await ctrl.submitMissionLaunch();

  const [, previewUrl, previewBody] = calls.find(([k]) => k === 'preview');
  assert.equal(previewUrl, '/v1/projects/agentink/missions/preview');
  assert.equal(previewBody.host, 'vps-1');
  const [, , body] = calls.find(([k]) => k === 'launch');
  assert.equal(body.host, 'vps-1');
  // A machine has its own folder for the project: a Mac path never goes with it.
  assert.equal(body.cwd, undefined);
  assert.equal($('m-cwd-field').hidden, true);
});

test('missing commits: the dialog says how many of the Mac commits the start point lacks', async (t) => {
  const { $, ctrl } = dialogHarness(t, { preview: fixture('preview/missing-commits.json') });

  ctrl.openMissionDialog({ slug: 'agentink', name: 'AgentInk', path: '/repo' });
  $('m-host').value = 'vps-1';
  $('m-prompt').value = 'Zrób INK-30';
  await ctrl.fetchMissionServerPreview();

  const box = $('m-host-preview');
  assert.equal(box.hidden, false);
  assert.match(textOf(box), /brakuje 3 commitów z Maca/);
  assert.match(textOf(box), /origin\/main/);

  // The Mac itself has no such note.
  $('m-host').value = '';
  await ctrl.fetchMissionServerPreview();
  assert.equal($('m-host-preview').hidden, true);
});

test('launch refused: an offline machine, a full limit and a busy spec are errors in the dialog', async (t) => {
  const { $, ctrl } = dialogHarness(t, {
    preview: fixture('preview/refused.json'),
    launch: async () => {
      throw Object.assign(new Error('agents: the machine is not connected'), { status: 409 });
    },
  });

  ctrl.openMissionDialog({ slug: 'agentink', name: 'AgentInk', path: '/repo' });
  $('m-host').value = 'vps-2';
  $('m-prompt').value = 'Zrób INK-30';
  await ctrl.fetchMissionServerPreview();
  const said = textOf($('m-host-preview'));
  assert.match(said, /vps-2 nie jest połączona/);
  assert.match(said, /pełny limit/);
  assert.match(said, /spec ma już trwającą misję na maszynie/);

  await ctrl.submitMissionLaunch();
  assert.equal($('m-form-error').hidden, false);
  assert.match($('m-form-error').textContent, /vps-2 nie jest połączona/);
  // A machine clones a registered project; a global mission has none to clone.
  assert.match(hosts.hostErrorText('dispatchmission: project not found: ', 'vps-1'), /misja na maszynie potrzebuje projektu/);
});

/* ---- a mission on a machine ---- */

test('host name: a mission on a machine names it and its folder there, never a Mac path', () => {
  const view = hosts.missionHostView(fixture('missions/running.json'), fixture('connected.json'), OPTS);

  assert.equal(view.host, 'vps-1');
  assert.equal(view.badge, 'vps-1');
  const said = notesText(view);
  assert.match(said, /Na maszynie vps-1/);
  assert.match(said, /\/home\/vps\/agentink\/\.agentink\/worktrees\/INK-30/);
  assert.match(said, /pominięto: skill: obsidian-notes/);
  // A mission of this Mac has no host block at all.
  assert.equal(hosts.missionHostView({ mission_id: 'm', status: 'running', cwd: '/repo' }, null, OPTS), null);
});

test('nieznana: a running mission on a silent machine stays running and says when it was last heard', () => {
  const mission = fixture('missions/running.json');
  const view = hosts.missionHostView(mission, fixture('unknown.json'), OPTS);

  assert.equal(mission.status, 'running');
  assert.equal(view.badge, 'vps-1 · nieznana');
  const note = view.notes.find((n) => n.kind === 'reach');
  assert.ok(note, 'a note about the machine');
  assert.match(note.text, /nieznana, ostatni kontakt 20\.12, 08:00/);
  // The note is not a failure, and a connected machine has none.
  assert.doesNotMatch(notesText(view), /failed|nieudana/i);
  assert.equal(hosts.missionHostView(mission, fixture('connected.json'), OPTS).notes.find((n) => n.kind === 'reach'), undefined);
});

test('zatrzymanie czeka: a Stop sent while the machine is away is shown as waiting', () => {
  const view = hosts.missionHostView(fixture('missions/stop-waiting.json'), fixture('unknown.json'), OPTS);

  assert.equal(view.stopWaiting, true);
  const note = view.notes.find((n) => n.kind === 'note');
  assert.match(note.text, /Zatrzymanie czeka na vps-1/);
  assert.match(note.text, /gdy maszyna wróci/);
});

test('niepewne: an unknown launch outcome asks the owner to check on the machine instead of starting another agent', () => {
  const view = hosts.missionHostView(fixture('missions/uncertain.json'), fixture('connected.json'), OPTS);

  assert.equal(view.uncertain, true);
  const note = view.notes.find((n) => n.kind === 'note');
  assert.match(note.text, /Niepewne/);
  assert.match(note.text, /nie wiadomo, czy agent ruszył/);
  assert.match(note.text, /sprawdź na vps-1/);
  // A cut daemon, a Rex timeout and an unknown program all end here: no cause is claimed.
  assert.doesNotMatch(note.text, /demon/);
  // A machine may refuse the Stop (a pane it cannot confirm), so the note promises no end.
  assert.match(note.text, /Stop zamyka jej panel na vps-1, a gdy nie może, mówi dlaczego/);
  assert.doesNotMatch(note.text, /Stop kończy misję/);
  assert.equal(note.level, 'warn');
});

test('launching: the dialog note says what the machine does while the mission starts', () => {
  const waiting = hosts.missionHostView(fixture('missions/launching-waiting.json'), fixture('connected.json'), OPTS);
  assert.match(waiting.notes.find((n) => n.kind === 'note').text, /Czeka na vps-1/);
  const cloning = hosts.missionHostView(fixture('missions/launching-cloning.json'), fixture('connected.json'), OPTS);
  assert.match(cloning.notes.find((n) => n.kind === 'note').text, /vps-1 pobiera repozytorium/);
});

test('agent not heard yet: after 30 s of silence names the trust step and the clone, not the worktree', () => {
  const mission = fixture('missions/silent.json');
  const since = Date.parse(mission.updated_at);
  const silentNote = (m, now) => hosts.missionHostView(m, fixture('connected.json'), { ...OPTS, now })?.notes.find((n) => n.kind === 'silent');

  // The first hook entry comes seconds after running: no note before 30 s.
  assert.equal(silentNote(mission, since + 29_000), undefined);
  const note = silentNote(mission, since + 30_000);
  assert.ok(note, 'a note that the agent has not spoken');
  assert.match(note.text, /Agent jeszcze się nie odezwał/);
  assert.match(note.text, /uruchom raz `claude`/);
  assert.match(note.text, /zaufaj folderowi/);
  // Trust goes on the clone, so it carries to the next spec's worktree.
  assert.match(note.text, /w \/home\/vps\/agentink na vps-1/);
  assert.doesNotMatch(note.text, /worktrees/);
  // The place line keeps the mission's own folder.
  const place = hosts.missionHostView(mission, fixture('connected.json'), { ...OPTS, now: since + 30_000 }).notes.find((n) => n.kind === 'place');
  assert.match(place.text, /\/home\/vps\/agentink\/\.agentink\/worktrees\/INK-33/);
  // A mission without a spec runs in the clone itself.
  const plain = silentNote({ ...mission, remote_dir: '/srv/clones/agentink' }, since + 60_000);
  assert.match(plain.text, /w \/srv\/clones\/agentink na vps-1/);
  // Once a hook entry came, and for a session opened by hand, there is none.
  const spoke = hosts.missionHostView(fixture('missions/running.json'), fixture('connected.json'), { ...OPTS, now: since + 600_000 });
  assert.equal(spoke.notes.find((n) => n.kind === 'silent'), undefined);
  assert.equal(silentNote({ ...mission, origin: 'terminal' }, since + 600_000), undefined);
});

/* ---- the branch ---- */

test('branch pushed: the panel names the branch on GitHub and the result', () => {
  const view = hosts.branchView(fixture('branch/pushed.json'), 'mis-host-1');

  assert.equal(view.name, 'agentink/INK-30');
  assert.match(view.summary, /agentink\/INK-30/);
  assert.match(view.summary, /wypchnięta na GitHub/);
  assert.match(view.summary, /2 commity/);
  assert.deepEqual(view.actions, []);
});

test('branch none: a mission without commits says so', () => {
  const view = hosts.branchView(fixture('branch/none.json'), 'mis-host-1');

  assert.match(view.summary, /brak commitów/);
  assert.deepEqual(view.actions, []);
});

test('branch waiting: the commits are on the machine only until the Mac fetches them', () => {
  const view = hosts.branchView(fixture('branch/waiting.json'), 'mis-host-1');

  assert.match(view.summary, /czeka na Maca/);
  assert.match(view.summary, /tylko na maszynie/);
  assert.match(view.error, /Operation timed out/);
  assert.deepEqual(view.actions.map((a) => a.kind), ['drop']);

  // Once the hub holds the commit (copied), they are on the Mac as well, whatever it waits for.
  const copied = hosts.branchView(fixture('branch/waiting-copied.json'), 'mis-host-1');
  assert.doesNotMatch(copied.summary, /tylko na maszynie/);
  assert.match(copied.summary, /czeka na wypchnięcie/);
  assert.match(copied.summary, /już na Macu/);
  assert.match(copied.error, /^GitHub: /);
  assert.deepEqual(copied.actions.map((a) => a.kind), ['drop']);
});

test('branch failed: try again sends an empty release, drop names the commit shown', () => {
  const view = hosts.branchView(fixture('branch/failed.json'), 'mis-host-1');

  assert.match(view.summary, /push nieudany/);
  assert.match(view.error, /Permission to owner\/agentink\.git denied/);
  const retry = view.actions.find((a) => a.kind === 'retry');
  assert.equal(retry.label, 'Spróbuj ponownie');
  assert.deepEqual([retry.method, retry.path, retry.body], ['POST', '/v1/missions/mis-host-1/push/release', { findings: [] }]);
  const drop = view.actions.find((a) => a.kind === 'drop');
  assert.equal(drop.label, 'Porzuć');
  assert.equal(drop.confirm, 'Na pewno porzucić?');
  assert.deepEqual([drop.path, drop.body], ['/v1/missions/mis-host-1/push/drop', { commit: '5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f' }]);
});

test('held push: each finding says why without a secret value, and "wypchnij mimo to" releases exactly those shown', () => {
  const branch = fixture('branch/held.json');
  const view = hosts.branchView(branch, 'mis-host-1');

  assert.match(view.summary, /wstrzymana/);
  const byKind = Object.fromEntries(view.findings.map((f) => [f.kind, f.text]));
  assert.match(byKind.secret, /a\.go:12/);
  assert.match(byKind.secret, /aws-access-key/);
  assert.match(byKind.ci_file, /\.github\/workflows\/x\.yml/);
  assert.match(byKind.ci_file, /uruchomi się na GitHubie/);
  assert.match(byKind.terminal_commit, /1a2b3c4/);
  assert.match(byKind.remote_changed, /9f8e7d6/);
  assert.match(byKind.not_launched_here, /nie uruchomił/);

  const release = view.actions.find((a) => a.kind === 'release');
  assert.equal(release.label, 'Wypchnij mimo to');
  assert.deepEqual(release.body, { findings: ['f-secret', 'f-terminal', 'f-ci', 'f-remote', 'f-here'] });
  assert.equal(release.path, '/v1/missions/mis-host-1/push/release');
  assert.ok(view.actions.some((a) => a.kind === 'drop'));

  // A spec file cannot be released, as the hub says (final): the button is not offered for it.
  const spec = hosts.branchView(fixture('branch/held-spec-file.json'), 'mis-host-1');
  assert.match(spec.findings[0].text, /docs\/specs\/INK-30-x\.md/);
  assert.equal(spec.findings[0].releasable, false);
  assert.equal(spec.actions.find((a) => a.kind === 'release'), undefined);
  assert.equal(spec.actions.find((a) => a.kind === 'retry'), undefined);

  // Commits the hub did not check (DQ8): checked again, or pushed after a warning that says so.
  const unchecked = hosts.branchView(fixture('branch/held-unchecked.json'), 'mis-host-1');
  assert.match(unchecked.findings[0].text, /commity nie zostały sprawdzone/);
  assert.match(unchecked.findings[0].text, /powód wyżej/);
  assert.equal(unchecked.findings[0].releasable, true);
  assert.match(unchecked.error, /more than the 500/);
  const again = unchecked.actions.find((a) => a.kind === 'retry');
  assert.deepEqual([again.label, again.path, again.body], ['Spróbuj ponownie', '/v1/missions/mis-host-1/push/release', { findings: [] }]);
  const anyway = unchecked.actions.find((a) => a.kind === 'release');
  assert.deepEqual([anyway.label, anyway.body], ['Wypchnij mimo to', { findings: ['f-unchecked'] }]);
  assert.match(anyway.confirm, /commity nie zostały sprawdzone/i);
  assert.match(unchecked.findings[0].text, /Wypchnij mimo to/);
  assert.ok(unchecked.actions.some((a) => a.kind === 'drop'));
  // The commit cap says what lowers the count: a retry alone holds it again.
  assert.match(unchecked.error, /push some of them from the Mac yourself/);

  // Beside a spec file there is no such button, and the text names none.
  const both = fixture('branch/held-unchecked.json');
  both.held.push({ finding: 'f-spec', kind: 'spec_file', file: 'docs/specs/INK-30-x.md', final: true });
  const mixed = hosts.branchView(both, 'mis-host-1');
  assert.doesNotMatch(mixed.findings[0].text, /Wypchnij/);
  assert.match(mixed.findings[0].text, /commity nie zostały sprawdzone/);
  assert.equal(mixed.actions.find((a) => a.kind === 'release'), undefined);
  assert.ok(mixed.actions.some((a) => a.kind === 'retry'));

  // The reason stands above the findings, and the push asks once more.
  const pressed = [];
  const block = hosts.renderMissionHost(el, { ...fixture('missions/running.json'), branch: fixture('branch/held-unchecked.json') }, fixture('connected.json'), {
    ...OPTS,
    onBranchAction: (a) => pressed.push(a.kind),
  });
  const shown = textOf(block);
  assert.ok(shown.indexOf('more than the 500') < shown.indexOf('commity nie zostały sprawdzone'), shown);
  const push = findAll(block, (n) => n.tagName === 'BUTTON' && n.dataset.action === 'release')[0];
  push.listeners.click();
  assert.deepEqual(pressed, []);
  assert.match(push.textContent, /commity nie zostały sprawdzone/i);
  push.listeners.click();
  assert.deepEqual(pressed, ['release']);

  // The rendered block calls back with the action the owner clicked.
  const clicked = [];
  const node = hosts.renderMissionHost(el, { ...fixture('missions/running.json'), branch }, fixture('connected.json'), {
    ...OPTS,
    onBranchAction: (a) => clicked.push(a.kind),
  });
  const buttons = findAll(node, (n) => n.tagName === 'BUTTON');
  buttons.find((b) => textOf(b) === 'Wypchnij mimo to').listeners.click();
  assert.deepEqual(clicked, ['release']);
  assert.doesNotMatch(textOf(node), /AKIA/);
});

test('branch dropped: the owner gave it up and the commits stay on the Mac until the sweep', () => {
  const view = hosts.branchView(fixture('branch/dropped.json'), 'mis-host-1');

  assert.match(view.summary, /porzucona/);
  assert.deepEqual(view.actions, []);
});

/* ---- changes ---- */

test('maszyna rozłączona: a file of a machine that is away says so, and the list says how old it is', () => {
  const data = fixture('changes/host.json');

  const said = hosts.changesHostNotes(data, OPTS).join('\n');
  assert.match(said, /stan z vps-1 z 20\.12, 08:05/);
  assert.match(said, /2 pliki specy/);
  // A machine's file is read through the mission, never from a Mac path.
  const url = fileRequest('mis-host-1', data, data.files[0]);
  assert.equal(url, '/v1/missions/mis-host-1/file?path=internal%2Fa.go');
  assert.match(readFailedNote(409, data, 'pl'), /Maszyna vps-1 jest rozłączona/);
  assert.match(readFailedNote(504, data, 'pl'), /nie odpowiedziała w 15 s/);
  assert.match(readFailedNote(403, data, 'pl'), /poza katalogiem/);
  // A mission of this Mac keeps its own route.
  assert.match(fileRequest('mis-mac', { root: '/repo' }, { path: 'a.go', base: 'abc' }), /^\/v1\/files\/content\?path=%2Frepo%2Fa\.go/);
});

test('plik za duży: a file over the limit is named as such without being read', () => {
  const data = fixture('changes/host.json');
  const big = data.files.find((f) => f.too_large);

  assert.match(fileNote(big, data, 'pl'), /Plik za duży/);
  assert.equal(fileNote(data.files[0], data, 'pl'), '');
  assert.match(readFailedNote(413, data, 'pl'), /Plik za duży/);
});

/* ---- the machines ---- */

test('hosts list: an activity gap says how many entries are missing and between which times', () => {
  const view = hosts.hostListView(fixture('attention.json'), OPTS);

  const gap = view.attention.find((a) => a.kind === 'activity_gap');
  assert.ok(gap, 'the gap is listed');
  assert.match(gap.text, /luka w aktywności: 30 wpisów/);
  assert.match(gap.text, /20\.12, 07:50–20\.12, 07:55/);
  assert.doesNotMatch(gap.text, /T07:50/);
  // The hub's reason repeats the same numbers in English: the panel leaves it out.
  assert.doesNotMatch(gap.text, /the spool/);
  assert.deepEqual(gap.dismiss, { method: 'DELETE', path: '/v1/hosts/vps-1/attention/01MA8A0000000000000000000D' });
});

test('hosts list: an incompatible daemon is shown as incompatible, with what to do', () => {
  const view = hosts.hostListView(fixture('incompatible.json'), OPTS);

  assert.equal(view.incompatible, true);
  assert.equal(view.reachText, 'niezgodna');
  assert.match(view.detail.join('\n'), /protokół 2/);
  assert.match(view.detail.join('\n'), /zaktualizuj ink/);
  for (const [file, text] of [['connected.json', 'połączona'], ['reconnecting.json', 'łączy się ponownie'], ['unknown.json', 'nieznana'], ['never-joined.json', 'jeszcze nie dołączyła'], ['revoked.json', 'cofnięta']]) {
    assert.equal(hosts.hostListView(fixture(file), OPTS).reachText, text, file);
  }
  const warned = hosts.hostListView(fixture('warnings.json'), OPTS).warnings.map((w) => w.text).join('\n');
  assert.match(warned, /loginctl enable-linger/);
  assert.match(warned, /OOM/);
  assert.match(warned, /zapisać na GitHubie/);
});

test('hosts list: refused items show their reason and are dismissed with DELETE', async () => {
  const host = fixture('attention.json');
  const view = hosts.hostListView(host, OPTS);

  const refused = view.attention.find((a) => a.kind === 'refused_item');
  assert.match(refused.text, /question/);
  assert.match(refused.text, /the question has no options/);
  assert.deepEqual(refused.dismiss, { method: 'DELETE', path: '/v1/hosts/vps-1/attention/01MA8A0000000000000000000A' });
  assert.match(view.attention.find((a) => a.kind === 'rejected_text').text, /INK-30-x\.md/);
  assert.match(view.attention.find((a) => a.kind === 'field_kept').text, /INK-30/);

  const dismissed = [];
  const node = hosts.renderHostsPanel(el, [host, fixture('incompatible.json')], { ...OPTS, onDismiss: (a) => dismissed.push(a.dismiss.path) });
  assert.match(textOf(node), /niezgodna/);
  const btn = findAll(node, (n) => n.tagName === 'BUTTON' && n.dataset.attention === '01MA8A0000000000000000000A')[0];
  btn.listeners.click();
  assert.deepEqual(dismissed, ['/v1/hosts/vps-1/attention/01MA8A0000000000000000000A']);
});

test('gałąź: the banners after a retry or a release promise a check, not a push', () => {
  const app = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const done = app.slice(app.indexOf('const BRANCH_DONE'), app.indexOf('};', app.indexOf('const BRANCH_DONE')));
  assert.match(done, /release: '[^']*sprawdz/i);
  assert.match(done, /retry: '[^']*sprawdz/i);
  assert.doesNotMatch(done, /Ponawiam push|Wypycham gałąź/);
});

test('gałąź: MissionBranchChanged reaches the panel and refreshes the missions', async () => {
  const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');
  assert.ok(DEFAULT_HUB_EVENTS.includes('MissionBranchChanged'), 'realtime.js must subscribe to MissionBranchChanged');
  const worker = fs.readFileSync(path.join(ASSETS_DIR, 'core/sse-worker.js'), 'utf8');
  assert.ok(worker.includes("'MissionBranchChanged'"), 'sse-worker.js must subscribe to MissionBranchChanged');
  const app = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  assert.match(app, /addEventListener\('MissionBranchChanged', refreshMissions\)/);
});
