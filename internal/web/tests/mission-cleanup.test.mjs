/* The directory of an ended mission stays until the owner removes it, and the hub refuses
   when work would be lost (ADR 0033). The answers have the shapes of
   internal/platform/api/types.go. */
import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

import { all, button, el, installDocument, node } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const { directoriesLeft, keptView, showDirectoriesLeft } = await import('../assets/app/mission-worktree.js');
const { createMissionsController } = await import('../assets/missions.js');
const { createMissionDialogController } = await import('../assets/app/mission-dialog.js');
const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');

const DIR = { dir: '/shop/.agentink/worktrees/M2', branch: 'agentink/M2' };
const ENDED = { mission_id: 'M2', project: 'shop', profile: 'claude', status: 'finished', prompt: 'Fix the price', cwd: DIR.dir, worktree: DIR, started_at: '2026-12-22T10:00:00Z' };
const OTHER = { mission_id: 'M1', project: 'shop', profile: 'claude', status: 'running', prompt: 'Build the\nbasket' };
const REMOVED = { ...ENDED, worktree: { ...DIR, removed: true } };

const settled = () => new Promise(setImmediate);

/* ---- which directories are left ---- */

test('an ended mission leaves its directory until it is removed', () => {
  for (const [mission, want] of [
    [ENDED, 1],
    [{ ...ENDED, status: 'stopped', end_unconfirmed: true }, 1],
    [{ ...ENDED, status: 'running' }, 0],
    [{ ...ENDED, status: 'queued' }, 0],
    [{ ...ENDED, status: 'stopped', started_at: undefined }, 0],
    [REMOVED, 0],
    [{ ...ENDED, worktree: undefined }, 0],
    [{ ...ENDED, project: 'other' }, 0],
  ]) assert.equal(directoriesLeft([mission], 'shop').length, want, JSON.stringify(mission));
  assert.equal(directoriesLeft(undefined, 'shop').length, 0);
});

test('the project page counts them, and shows nothing when there are none', () => {
  const chip = node('button');
  const missions = (n) => Array.from({ length: n }, (_, i) => ({ ...ENDED, mission_id: `M${i}` }));
  for (const [n, lang, words] of [
    [1, 'en', '1 mission directory left'], [3, 'en', '3 mission directories left'],
    [1, 'pl', '1 katalog po misjach'], [2, 'pl', '2 katalogi po misjach'], [5, 'pl', '5 katalogów po misjach'],
    [12, 'pl', '12 katalogów po misjach'], [22, 'pl', '22 katalogi po misjach'], [112, 'pl', '112 katalogów po misjach'],
  ]) {
    showDirectoriesLeft(chip, missions(n), 'shop', lang);
    assert.deepEqual([chip.hidden, chip.textContent], [false, words]);
  }
  showDirectoriesLeft(chip, missions(3), 'other', 'en');
  assert.equal(chip.hidden, true);
  showDirectoriesLeft(null, missions(3), 'shop', 'en');
});

/* ---- why one stays ---- */

test('each reason is said in words, with the mission that is in the way', () => {
  const reasons = [
    { reason: 'live', mission_id: 'M1' }, { reason: 'end_unconfirmed', mission_id: 'gone' },
    { reason: 'uncommitted', count: 1 }, { reason: 'untracked', count: 2 }, { reason: 'unmerged', count: 5 },
    { reason: 'git', detail: 'fatal:\u001b[31m is locked\nno' }, { reason: 'moon' },
  ];
  const en = keptView({ reasons }, [OTHER], 'en');
  assert.deepEqual(en.reasons.map((r) => r.holder), ['M1', '', '', '', '', '', ''], 'only one that the page has can be shown');
  for (const [i, words] of [/“Build the basket” works/, /another mission may still run/, /^1 changed file /, /^2 new files /, /^5 commits /, /fatal: is locked no$/, /cannot/].entries()) assert.match(en.reasons[i].text, words);

  const pl = keptView({ reasons }, [OTHER], 'pl').reasons.map((r) => r.text);
  for (const [i, words] of [/„Build the basket”/, /inna misja/, /^1 zmieniony plik /, /^2 nowe pliki,/, /^5 commitów,/, /is locked/, /nie można/].entries()) assert.match(pl[i], words);
});

test('files that git ignores are listed as they are, and can be confirmed', () => {
  const view = keptView({ ignored: ['.env', 'a\u202eb\n/'] }, [], 'en');
  assert.deepEqual([view.confirm, view.reasons], [true, []]);
  assert.equal(view.ignored[0], '.env');
  assert.match(view.ignored[1], /a‹U\+202E›b.*\//);
  assert.doesNotMatch(view.ignored[1], /\n/);
  assert.equal(keptView({ reasons: [{ reason: 'uncommitted', count: 1 }], ignored: ['.env'] }, [], 'en').confirm, false, 'work comes first');
});

/* ---- the card ---- */

function openCard(t, missions, answers = [], { lang = 'en', launch = true } = {}) {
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
    getHubStatus: () => ({ agent_launch_enabled: launch }),
    isActiveMission: (m) => ['queued', 'launching', 'running'].includes(m.status),
    isWaitingMission: () => false,
    stopMission: () => {},
    reopenMission: () => {},
    removeWorktree: async (id, ignored) => {
      calls.push([id, ignored]);
      return answers.shift();
    },
    openTimelineModal: () => {},
  });
  ctrl.selectRun('M2');
  return { ctrl, calls, missions, head: $('missions-detail-head') };
}

test('the card removes the directory of an ended mission, once however often it is pressed', async (t) => {
  const answer = Promise.withResolvers();
  const { head, calls, ctrl, missions } = openCard(t, [ENDED, OTHER], [answer.promise]);
  button(head, 'Remove its directory').listeners.click();
  assert.equal(button(head, 'Removing…').disabled, true);
  button(head, 'Removing…').listeners.click();
  assert.deepEqual(calls, [['M2', false]]);
  missions[0] = REMOVED;
  answer.resolve(null);
  await settled();
  ctrl.render();
  assert.equal(button(head, 'Remove its directory'), undefined);
  assert.equal(button(head, 'Reopen'), undefined, 'its agent has no folder to go on in');
  assert.match(head.textContent, /worktrees\/M2 \(does not exist\)/);
});

test('files that could not be deleted are named with their folder', (t) => {
  const { head } = openCard(t, [{ ...ENDED, worktree: { ...DIR, removed: true, leftovers: true } }]);
  assert.match(head.textContent, /worktrees\/M2 \(removed, but some files could not be deleted\)/);
});

test('why a mission failed is shown as plain text', (t) => {
  const reason = 'git\u202e says\u001b[31m no';
  const failed = { ...ENDED, status: 'failed', reason };
  assert.match(openCard(t, [failed]).head.textContent, /git‹U\+202E› says no/);

  const { ctrl } = control(t, () => ({}), [{ ...failed, project: '' }]);
  ctrl.renderMissionHistoryInDialog();
  assert.match(document.getElementById('m-missions-list').textContent, /git‹U\+202E› says no/);
});

test('a mission that was stopped in the queue never got its directory', (t) => {
  const { head } = openCard(t, [{ ...ENDED, status: 'stopped', started_at: undefined }]);
  assert.equal(button(head, 'Remove its directory'), undefined);
  assert.equal(button(head, 'Reopen'), undefined);
  assert.ok(button(openCard(t, [{ ...ENDED, status: 'stopped' }]).head, 'Reopen'));
});

test('it does so with launching off, never for a live mission or one whose agent may still run', async (t) => {
  assert.ok(button(openCard(t, [ENDED], [], { launch: false }).head, 'Remove its directory'));
  assert.ok(button(openCard(t, [ENDED], [], { lang: 'pl' }).head, 'Usuń katalog misji'));
  for (const over of [{ status: 'running' }, { status: 'stopped', end_unconfirmed: true }, { worktree: undefined }]) {
    assert.equal(button(openCard(t, [{ ...ENDED, ...over }]).head, 'Remove its directory'), undefined, JSON.stringify(over));
  }
  await settled();
});

test('the card says why the directory stays, and shows the mission that is in the way', async (t) => {
  const { head, ctrl, missions } = openCard(t, [ENDED, OTHER], [{ error: 'kept', reasons: [{ reason: 'live', mission_id: 'M1' }, { reason: 'untracked', count: 2 }] }]);
  button(head, 'Remove its directory').listeners.click();
  await settled();
  assert.match(head.textContent, /“Build the basket” works.*2 new files/);
  assert.equal(all(head, (n) => n.tagName === 'BUTTON' && n.textContent === 'Show that mission').length, 1, 'files have no mission to show');
  assert.equal(button(head, 'Remove with these files'), undefined);
  assert.ok(button(head, 'Remove its directory'), 'and it can be tried again');

  button(head, 'Show that mission').listeners.click();
  assert.doesNotMatch(head.textContent, /2 new files/, 'the card is of the other mission now');
  ctrl.selectRun('M2');
  assert.match(head.textContent, /2 new files/);

  missions[0] = { ...ENDED, status: 'running' };
  ctrl.render();
  missions[0] = ENDED;
  ctrl.render();
  assert.doesNotMatch(head.textContent, /2 new files/, 'it was said of an earlier end');
  await settled();
});

test('ignored files are confirmed in place, and a list that changed is shown again', async (t) => {
  const { head, calls } = openCard(t, [ENDED], [{ error: 'ignored', ignored: ['.env'] }, { error: 'ignored', ignored: ['.env', 'dist/'] }, null]);
  button(head, 'Remove its directory').listeners.click();
  await settled();
  assert.match(head.textContent, /\.env/);
  button(head, 'Remove with these files').listeners.click();
  assert.equal(button(head, 'Remove with these files').disabled, true);
  await settled();
  assert.match(head.textContent, /dist\//);
  button(head, 'Remove with these files').listeners.click();
  await settled();
  assert.deepEqual(calls, [['M2', false], ['M2', true], ['M2', true]]);
  assert.doesNotMatch(head.textContent, /dist\//);
});

/* ---- asking the hub ---- */

function control(t, answer, missions = [ENDED]) {
  installDocument(t, 'en');
  const asked = [];
  const banners = [];
  let refreshed = 0;
  const ctrl = createMissionDialogController({
    state: { missions, projects: [], hubStatus: { agent_launch_enabled: true } },
    el,
    apiFetch: async (url, options) => {
      asked.push([options.method, url]);
      assert.ok(options.timeoutMs > 60_000, 'a big directory takes a while');
      return answer();
    },
    showBanner: (...args) => banners.push(args),
    isActiveMission: () => false,
    isWaitingMission: () => false,
    missionsForProject: () => [],
    missionActivityLabel: () => '',
    refreshAll: async () => { refreshed += 1; },
  });
  return { ctrl, asked, banners, refreshed: () => refreshed };
}

const refusal = (status, body) => Object.assign(new Error(body.error), { status, body });

test('the hub is asked to remove it, and the list is read again', async (t) => {
  const { ctrl, asked, banners, refreshed } = control(t, () => REMOVED);
  assert.equal(await ctrl.removeWorktree('M2', false), null);
  await ctrl.removeWorktree('M2', true);
  assert.deepEqual(asked, [['DELETE', '/v1/missions/M2/worktree'], ['DELETE', '/v1/missions/M2/worktree?ignored=ok']]);
  assert.match(banners[0][0], /removed/);
  assert.equal(refreshed(), 2);
});

test('the owner hears where files are left', async (t) => {
  const { ctrl, banners } = control(t, () => ({ ...REMOVED, worktree: { ...DIR, removed: true, leftovers: true } }));
  await ctrl.removeWorktree('M2', false);
  assert.match(banners[0][0], /could not be deleted.*\/shop\/\.agentink\/worktrees\/M2/);

  const odd = control(t, () => ({ ...REMOVED, worktree: { ...DIR, dir: '/sh\u202eop/M2', removed: true, leftovers: true } }));
  await odd.ctrl.removeWorktree('M2', false);
  assert.match(odd.banners[0][0], /sh‹U\+202E›op/);
});

test('what keeps it is given back, any other failure is said', async (t) => {
  const kept = { error: 'kept', reasons: [{ reason: 'uncommitted', count: 1 }] };
  const first = control(t, () => { throw refusal(409, kept); });
  assert.deepEqual(await first.ctrl.removeWorktree('M2', false), kept);
  assert.equal(first.banners.length, 0);

  const second = control(t, () => { throw refusal(500, { error: 'git is not there' }); });
  assert.equal(await second.ctrl.removeWorktree('M2', false), null);
  assert.deepEqual([second.banners[0][1], second.refreshed()], ['error', 1]);
  assert.match(second.banners[0][0], /git is not there/);
});

test('the launch dialog does not reopen a mission without its directory', (t) => {
  const reopens = (mission) => {
    const { ctrl } = control(t, () => ({}), [{ ...mission, project: '' }]);
    ctrl.renderMissionHistoryInDialog();
    return Boolean(button(document.getElementById('m-missions-list'), 'Reopen'));
  };
  assert.deepEqual([reopens(ENDED), reopens(REMOVED)], [true, false]);
});

test('the panel hears that a directory was removed', () => {
  assert.ok(DEFAULT_HUB_EVENTS.includes('MissionWorktreeRemoved'));
});
