/* A mission that waits in the queue says for what, and the owner can start it anyway
   (ADR 0033). The answers have the shapes of internal/platform/api/types.go. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

import { button, el, installDocument, node } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const { canFocus, canStop, changesKey, heldText, waitView, watchWaits } = await import('../assets/app/mission-waiting.js');
const { createMissionsController } = await import('../assets/missions.js');
const { createMissionDialogController } = await import('../assets/app/mission-dialog.js');
const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');

const HOLDER = { mission_id: 'M1', project: 'shop', profile: 'claude', status: 'running', prompt: 'Build the\nbasket' };
const waiting = (waits_for, over = {}) => ({ mission_id: 'M2', project: 'shop', profile: 'claude', status: 'queued', prompt: 'Fix the price', waits_for, ...over });
const FOLDER = { reason: 'folder', mission_id: 'M1' };
const LOST = { mission_id: 'M2', project: 'shop', profile: 'claude', status: 'stopped', prompt: 'Fix the price', activity_state: 'ended', runtime_kind: 'rex', handle: { block_id: 'b1' }, end_unconfirmed: true };

/* ---- the words ---- */

test('a waiting mission names the one that works in its folder', () => {
  const view = waitView(waiting(FOLDER), [HOLDER], 'en');
  assert.match(view.text, /“Build the basket”/);
  assert.match(view.text, /same folder/);
  assert.deepEqual([view.holder, view.share, view.short], ['M1', true, 'waits for its folder']);
  assert.match(waitView(waiting(FOLDER), [HOLDER], 'pl').text, /„Build the basket”/);
});

test('one that waits behind another waiting mission says so', () => {
  const behind = waitView(waiting(FOLDER), [{ ...HOLDER, status: 'queued' }], 'en').text;
  assert.match(behind, /“Build the basket”/);
  assert.match(behind, /also waits/);
  assert.notEqual(behind, waitView(waiting(FOLDER), [HOLDER], 'en').text);
});

test('a holder that the list does not have is still a reason, without a link', () => {
  const view = waitView(waiting(FOLDER), [], 'en');
  assert.match(view.text, /another mission/i);
  assert.deepEqual([view.holder, view.share], ['', true]);
});

test('a mission that waits for a place cannot be started by sharing its folder', () => {
  const view = waitView(waiting({ reason: 'slots' }), [HOLDER], 'en');
  assert.match(view.text, /as many missions/);
  assert.deepEqual([view.holder, view.share], ['', false]);
});

test('after a restart a mission waits for Rex, and with launching off for the owner', () => {
  for (const [reason, en, pl] of [['runtime', /Rex/, /Rex/], ['launching_off', /launching agents is off/i, /uruchamianie agentów jest wyłączone/i]]) {
    const view = waitView(waiting({ reason }), [HOLDER], 'en');
    assert.match(view.text, en);
    assert.ok(view.short, `${reason} has a short word for the list`);
    assert.deepEqual([view.holder, view.share], ['', false], 'sharing a folder does not help');
    assert.match(waitView(waiting({ reason }), [HOLDER], 'pl').text, pl);
  }
});

test('with launching off only a mission that waits here can be stopped', () => {
  const queued = waiting({ reason: 'launching_off' });
  for (const [mission, launchOn, want] of [
    [queued, false, true],
    [{ ...queued, host: 'mini' }, false, false],
    [HOLDER, false, false],
    [HOLDER, true, true],
    [{ ...queued, status: 'launching' }, true, true],
    [LOST, true, false],
  ]) assert.equal(canStop(mission, launchOn), want, `${mission.status} on ${mission.host ?? 'this machine'}, launching ${launchOn}`);
});

test('the window of an ended mission can be shown while its agent may still run', () => {
  for (const [mission, launchOn, want] of [
    [{ ...HOLDER, runtime_kind: 'rex' }, true, true],
    [{ ...HOLDER, runtime_kind: 'rex' }, false, false],
    [{ ...HOLDER, runtime_kind: 'rex', host: 'mini' }, true, false],
    [{ ...HOLDER, runtime_kind: 'external' }, true, false],
    [waiting(FOLDER), true, false],
    [LOST, true, true],
    [{ ...LOST, handle: undefined }, true, false],
    [{ ...LOST, handle: {} }, true, false],
    [{ ...LOST, end_unconfirmed: false }, true, false],
  ]) assert.equal(canFocus(mission, launchOn), want, JSON.stringify([mission, launchOn]));
});

test('a reason that this page does not know is a mission in the queue', () => {
  const view = waitView(waiting({ reason: 'moon' }), [HOLDER], 'en');
  assert.match(view.text, /queue/);
  assert.equal(view.share, false);
});

test('a mission whose folder may still have an agent names the ended one', () => {
  const view = waitView(waiting({ reason: 'folder_unsure', mission_id: 'M1' }), [{ ...HOLDER, status: 'stopped', end_unconfirmed: true }], 'en');
  assert.match(view.text, /“Build the basket” has ended.*may still run/);
  assert.deepEqual([view.holder, view.share, view.short, view.release], ['M1', true, 'waits for its folder', false]);
});

test('an ended mission whose agent may still run says to close its window first', () => {
  for (const [lang, words] of [['en', /may still run.*[Cc]lose its window first/], ['pl', /może jeszcze działać.*[Nn]ajpierw zamknij jego okno/]]) {
    const view = waitView(LOST, [LOST], lang);
    assert.match(view.text, words);
    assert.deepEqual([view.holder, view.share, view.release], ['', false, true]);
    const off = waitView(LOST, [LOST], lang, false);
    assert.doesNotMatch(off.text, words, 'the hub frees no folder while launching is off');
    assert.match(off.text, lang === 'en' ? /when launching agents is on again/ : /gdy uruchamianie agentów znów będzie włączone/);
    assert.equal(off.release, false);
  }
  assert.equal(waitView({ ...LOST, end_unconfirmed: false }, [LOST], 'en'), null);
});

test('a reopen refused by an ended mission does not say that it works', () => {
  assert.match(heldText('M2', [LOST], 'en'), /the agent of “Fix the price” may still run/);
  assert.doesNotMatch(heldText('M2', [LOST], 'en'), /works/);
});

test('only a queued mission waits', () => {
  for (const status of ['launching', 'running', 'finished']) assert.equal(waitView(waiting(FOLDER, { status }), [HOLDER], 'en'), null);
  assert.equal(waitView(waiting(undefined), [HOLDER], 'en'), null);
  assert.equal(waitView(null, [HOLDER], 'en'), null);
});

test('what another mission was asked is shown clean, on one line and not at length', () => {
  const holder = { ...HOLDER, prompt: `a\u202Eb\u001b[2J\n${'x'.repeat(300)}` };
  const { text } = waitView(waiting(FOLDER), [holder], 'en');
  assert.match(text, /“a‹U\+202E›b x+…”/);
  assert.ok(text.length < 200, text);
  assert.match(heldText('M1', [{ ...HOLDER, prompt: '', spec_id: 'INK-9' }], 'en'), /“INK-9”/);
});

test('the page asks again only while a mission waits and somebody looks', (t) => {
  installDocument(t, 'en');
  t.mock.timers.enable({ apis: ['setInterval'] });
  let missions = [waiting({ reason: 'slots' }), HOLDER];
  let asked = 0;
  watchWaits(() => missions, () => { asked += 1; }, 1000);
  t.mock.timers.tick(999);
  assert.equal(asked, 0);
  t.mock.timers.tick(1001);
  assert.equal(asked, 2);
  document.hidden = true;
  t.mock.timers.tick(1000);
  assert.equal(asked, 2, 'nobody looks');
  document.hidden = false;
  missions = [HOLDER];
  t.mock.timers.tick(1000);
  assert.equal(asked, 2, 'nobody waits');
});

/* ---- the card ---- */

function openCard(t, missions, { lang = 'en', launch = true } = {}) {
  const $ = installDocument(t, lang);
  t.mock.method(globalThis, 'fetch', async () => Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [], records: [] }));
  const calls = [];
  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => missions,
    getExpeditions: () => [],
    getProjects: () => [{ slug: 'shop', name: 'Shop' }],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => (launch === null ? null : { agent_launch_enabled: launch }),
    isActiveMission: (m) => ['queued', 'launching', 'running'].includes(m.status),
    isWaitingMission: () => false,
    stopMission: () => {},
    requeueMission: (id, body) => calls.push([id, body]),
    releaseMission: (id) => calls.push([id, 'release']),
    reopenMission: () => {},
    openTimelineModal: () => {},
  });
  ctrl.selectRun('M2');
  return { $, ctrl, calls, head: $('missions-detail-head'), feed: $('missions-feed') };
}

test('the card says what the mission waits for, and starts it anyway when asked', async (t) => {
  const { head, feed, calls, ctrl } = openCard(t, [waiting(FOLDER), HOLDER]);
  assert.match(head.textContent, /“Build the basket”/);
  assert.match(feed.textContent, /waits for its folder/);
  button(head, 'Run anyway').listeners.click();
  assert.deepEqual(calls, [['M2', { share_folder: true }]]);

  button(head, 'Show that mission').listeners.click();
  ctrl.render();
  assert.equal(button(head, 'Run anyway'), undefined, 'the card is of the other mission now');
  assert.match(head.textContent, /Build the basket/);
  await new Promise(setImmediate);
});

test('the card gives a waiting mission a directory of its own, where the hub can', async (t) => {
  const can = waiting({ ...FOLDER, can_worktree: true });
  const { head, calls } = openCard(t, [can, HOLDER]);
  button(head, 'In its own directory').listeners.click();
  assert.deepEqual(calls, [['M2', { worktree: true }]]);
  assert.ok(button(openCard(t, [can, HOLDER], { lang: 'pl' }).head, 'W osobnym katalogu'));
  assert.equal(button(openCard(t, [waiting(FOLDER), HOLDER]).head, 'In its own directory'), undefined, 'it leads a spec');
  assert.equal(button(openCard(t, [can, HOLDER], { launch: false }).head, 'In its own directory'), undefined);
  await new Promise(setImmediate);
});

test('the card offers nothing that the hub would refuse', async (t) => {
  assert.equal(button(openCard(t, [waiting(FOLDER), HOLDER], { launch: false }).head, 'Run anyway'), undefined);
  const { head } = openCard(t, [waiting({ reason: 'slots' }), HOLDER]);
  assert.match(head.textContent, /as many missions/);
  assert.equal(button(head, 'Run anyway'), undefined);
  assert.equal(button(head, 'Show that mission'), undefined);
  await new Promise(setImmediate);
});

test('the card stops a waiting mission also with launching off', async (t) => {
  const { head } = openCard(t, [waiting({ reason: 'launching_off' }), HOLDER], { launch: false });
  assert.match(head.textContent, /launching agents is off/i);
  assert.ok(button(head, 'Stop'));
  assert.equal(button(openCard(t, [{ ...HOLDER, mission_id: 'M2' }], { launch: false }).head, 'Stop'), undefined);
  await new Promise(setImmediate);
});

test('the card frees the folder of an ended mission, and only then reopens it', async (t) => {
  const { head, feed, calls } = openCard(t, [LOST]);
  assert.match(head.textContent, /close its window first/i);
  assert.match(feed.textContent, /agent may still run/);
  assert.equal(button(head, 'Reopen'), undefined);
  assert.ok(button(head, 'Focus in Rex'), 'its window can be found');
  button(head, 'Free the folder').listeners.click();
  assert.deepEqual(calls, [['M2', 'release']]);
  await new Promise(setImmediate);

  const off = openCard(t, [LOST], { launch: false }).head;
  assert.deepEqual([button(off, 'Free the folder'), button(off, 'Focus in Rex')], [undefined, undefined], 'the hub would refuse');
  assert.doesNotMatch(off.textContent, /close its window first/i);
  assert.equal(button(openCard(t, [LOST], { launch: null }).head, 'Free the folder'), undefined, 'nor before the page knows whether it would');
  const confirmed = openCard(t, [{ ...LOST, end_unconfirmed: false }]).head;
  assert.equal(button(confirmed, 'Free the folder'), undefined);
  assert.ok(button(confirmed, 'Reopen'));
  await new Promise(setImmediate);
});

test('the open list of changes is read again when the mission starts, also after a stop in the queue', async (t) => {
  const missions = [waiting(FOLDER), HOLDER];
  const { ctrl } = openCard(t, missions);
  globalThis.EventSource = class { addEventListener() {} close() {} };
  t.after(() => delete globalThis.EventSource);
  const tab = Object.assign(node('button'), { dataset: { missionTab: 'changes' } });
  document.querySelectorAll = (what) => (what === '[data-mission-tab]' ? [tab] : []);
  let read = 0;
  t.mock.method(globalThis, 'fetch', async (url) => {
    if (String(url).endsWith('/changes')) read += 1;
    return Response.json({ mission_id: 'M2', root: '/shop', files: [], notes: ['not_started'], revision: 0, open: null, finished: [] });
  });
  const reads = async (over) => {
    missions[0] = { ...missions[0], ...over };
    ctrl.render();
    ctrl.render();
    await new Promise(setImmediate);
    const n = read;
    read = 0;
    return n;
  };

  ctrl.bindEvents();
  ctrl.setVisible(true);
  tab.listeners.click();
  await reads({});
  assert.equal(await reads({}), 0, 'nothing has changed');
  assert.equal(await reads({ status: 'stopped', waits_for: undefined }), 1);
  assert.equal(await reads({ status: 'running', started_at: '2026-12-22T10:00:00Z' }), 1);
  assert.equal(await reads({ status: 'finished' }), 0, 'its list is there, and is read again when asked');
  missions[1] = { ...HOLDER, started_at: '2026-12-22T09:00:00Z' };
  ctrl.selectRun(HOLDER.mission_id);
  assert.ok(await reads({}) > 0);
  ctrl.selectRun('M2');
  assert.equal(await reads({}), 1, 'each mission has a list of its own');
  ctrl.setVisible(false);
});

/* ---- asking the hub ---- */

function control(t, answer, { lang = 'en', missions = [waiting(FOLDER), HOLDER], launch = true, active = false } = {}) {
  installDocument(t, lang);
  const asked = [];
  const banners = [];
  let refreshed = 0;
  const ctrl = createMissionDialogController({
    state: { missions, projects: [], hubStatus: { agent_launch_enabled: launch } },
    el,
    apiFetch: async (url, options) => {
      asked.push([url, JSON.parse(options.body ?? '{}')]);
      return answer(asked.length);
    },
    showBanner: (...args) => banners.push(args),
    isActiveMission: () => active,
    isWaitingMission: () => false,
    missionsForProject: () => [],
    missionActivityLabel: () => '',
    refreshAll: async () => { refreshed += 1; },
  });
  return { ctrl, asked, banners, refreshed: () => refreshed };
}

const refusal = (status, body) => Object.assign(new Error(body.error), { status, body });

test('"Run anyway" is asked once, however often it is pressed', async (t) => {
  const first = Promise.withResolvers();
  const { ctrl, asked, banners, refreshed } = control(t, () => first.promise);
  const asking = Promise.all([ctrl.requeueMission('M2', { share_folder: true }), ctrl.requeueMission('M2', { share_folder: true })]);
  first.resolve(waiting(undefined));
  await asking;
  assert.deepEqual(asked, [['/v1/missions/M2/requeue', { share_folder: true }]]);
  assert.deepEqual([refreshed(), banners.length], [1, 0]);
  await ctrl.requeueMission('M2', { share_folder: true });
  assert.equal(asked.length, 2, 'and again once it was answered');
});

test('a mission that has started meanwhile is said and read again', async (t) => {
  const { ctrl, banners, refreshed } = control(t, () => { throw refusal(409, { error: 'mission is not waiting' }); });
  await ctrl.requeueMission('M2', { share_folder: true });
  assert.match(banners[0][0], /mission is not waiting/);
  assert.deepEqual([banners[0][1], refreshed()], ['error', 1]);
});

test('a reopen into a held folder names its mission and offers to reopen anyway', async (t) => {
  const { ctrl, asked, banners } = control(t, (n) => {
    if (n === 1) throw refusal(409, { error: 'mission M1 works in this folder', mission_id: 'M1' });
    return { mission_id: 'M3', status: 'running', agent_session_id: 's' };
  });
  await ctrl.reopenMission('M3');
  const [text, kind, action] = banners[0];
  assert.match(text, /“Build the basket”/);
  assert.deepEqual([kind, action.label], ['error', 'Reopen anyway']);
  await action.onClick();
  assert.deepEqual(asked, [['/v1/missions/M3/reopen', {}], ['/v1/missions/M3/reopen', { share_folder: true }]]);
  assert.match(banners[1][0], /Resumed mission M3/);
});

test('any other refusal of a reopen offers nothing', async (t) => {
  const { ctrl, banners } = control(t, () => { throw refusal(409, { error: 'mission is already active' }); });
  await ctrl.reopenMission('M3');
  assert.match(banners[0][0], /already active/);
  assert.equal(banners[0][2], undefined);
});

test('a stop that Rex did not confirm is not said to have worked', async (t) => {
  const { ctrl, banners } = control(t, (n) => (n === 1 ? LOST : { ...LOST, end_unconfirmed: false }), { missions: [LOST] });
  await ctrl.stopMission('M2');
  assert.match(banners[0][0], /may still run/);
  assert.equal(banners[0][1], 'error', 'it stays until it is read');
  await ctrl.stopMission('M2');
  assert.match(banners[1][0], /^Stopped mission M2/);
});

test('"Free the folder" is asked once, and a refusal is said', async (t) => {
  const first = Promise.withResolvers();
  const { ctrl, asked, banners, refreshed } = control(t, (n) => (n === 1 ? first.promise : Promise.reject(refusal(409, { error: 'the end is known' }))), { missions: [LOST] });
  const asking = Promise.all([ctrl.releaseMission('M2'), ctrl.releaseMission('M2')]);
  first.resolve({ ...LOST, end_unconfirmed: false });
  await asking;
  assert.deepEqual(asked, [['/v1/missions/M2/release', {}]]);
  assert.deepEqual([refreshed(), banners.length], [1, 0]);
  await ctrl.releaseMission('M2');
  assert.match(banners[0][0], /the end is known/);
  assert.deepEqual([banners[0][1], refreshed()], ['error', 2]);
});

test('the launch dialog frees the folder of an ended mission instead of reopening it', (t) => {
  const { ctrl, asked } = control(t, () => ({}), { missions: [{ ...LOST, project: '' }] });
  ctrl.renderMissionHistoryInDialog();
  const list = document.getElementById('m-missions-list');
  assert.match(list.textContent, /may still run/);
  assert.equal(button(list, 'Reopen'), undefined);
  assert.equal(button(list, 'Focus in Rex').disabled, false);
  button(list, 'Free the folder').listeners.click();
  assert.deepEqual(asked, [['/v1/missions/M2/release', {}]]);

  control(t, () => ({}), { missions: [{ ...LOST, project: '' }], launch: false }).ctrl.renderMissionHistoryInDialog();
  assert.doesNotMatch(document.getElementById('m-missions-list').textContent, /close its window first/i, 'the hub would refuse');
});

test('the launch dialog shows the window only of a mission that Rex started', (t) => {
  for (const [kind, disabled] of [['rex', false], ['external', true]]) {
    const { ctrl } = control(t, () => ({}), { missions: [{ ...HOLDER, project: '', runtime_kind: kind }], active: true });
    ctrl.renderMissionHistoryInDialog();
    assert.equal(Boolean(button(document.getElementById('m-missions-list'), 'Focus in Rex').disabled), disabled, kind);
  }
});

test('the launch dialog lists a waiting mission with its reason', (t) => {
  const { ctrl } = control(t, () => ({}), { missions: [waiting(FOLDER, { project: '' }), HOLDER] });
  ctrl.renderMissionHistoryInDialog();
  assert.match(document.getElementById('m-missions-list').textContent, /“Build the basket”/);
});

test('the launch dialog stops a waiting mission also with launching off', (t) => {
  for (const [mission, disabled] of [[waiting({ reason: 'launching_off' }), false], [HOLDER, true]]) {
    const { ctrl } = control(t, () => ({}), { missions: [{ ...mission, project: '' }], launch: false, active: true });
    ctrl.renderMissionHistoryInDialog();
    assert.equal(Boolean(button(document.getElementById('m-missions-list'), 'Stop').disabled), disabled, mission.status);
  }
});

/* app.js runs only as a whole page, so its list is read as text. */
test('the panel hears that a waiting mission was changed, and that a folder is free', () => {
  const app = readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const listened = /for \(const evt of \[([^\]]*'MissionQueued'[^\]]*)\]\)/.exec(app)?.[1] ?? '';
  for (const type of ['MissionRequeued', 'MissionEndConfirmed']) {
    assert.ok(DEFAULT_HUB_EVENTS.includes(type), type);
    assert.ok(listened.includes(`'${type}'`), `app.js listens to ${type}`);
  }
});

test('the changes are read again once the mission has a list: also after its own directory was made', () => {
  const keys = (extra) => ['queued', 'launching', 'running', 'finished'].map((status) => changesKey({
    mission_id: 'M1', status, started_at: status === 'queued' ? undefined : '2026-12-22T10:00:00Z', ...extra,
  }));
  const changed = (all) => all.slice(1).map((key, i) => key !== all[i]);
  assert.deepEqual(changed(keys({})), [true, false, false]);
  assert.deepEqual(changed(keys({ worktree: { dir: '/w', branch: 'b' } })), [true, true, false]);

  const stopped = { mission_id: 'M1', status: 'stopped', started_at: '2026-12-22T10:00:00Z', worktree: { dir: '/w', branch: 'b' } };
  assert.notEqual(changesKey({ ...stopped, end_unconfirmed: true }), changesKey(stopped), 'stopped while git made its directory');
  const pane = { ...stopped, handle: { block_id: 'b1' } };
  assert.equal(changesKey({ ...pane, end_unconfirmed: true }), changesKey(pane), 'its agent had started');
  assert.notEqual(changesKey({ mission_id: 'M1', started_at: 'x' }), changesKey({ mission_id: 'M2', started_at: 'x' }));
});
