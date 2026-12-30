import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

import { button, el, installDocument } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const waitingMod = await import('../assets/app/mission-waiting.js');
const { createMissionsController } = await import('../assets/missions.js');
const { createMissionDialogController } = await import('../assets/app/mission-dialog.js');

test('parseNotBeforeInput converts HH:MM to UTC with next-day rollover when time has passed', () => {
  assert.equal(typeof waitingMod.parseNotBeforeInput, 'function', 'parseNotBeforeInput must be exported');

  // Local reference clock: 22:30 local time.
  const now = new Date(2026, 11, 30, 22, 30, 0, 0);

  // 02:00 has already passed today -> rolls over to tomorrow 02:00 local, stored as UTC ISO.
  const rolled = waitingMod.parseNotBeforeInput('02:00', now);
  assert.equal(rolled.ok, true);
  assert.equal(rolled.rolledOver, true);
  const expectedTomorrow = new Date(2026, 11, 31, 2, 0, 0, 0);
  assert.equal(rolled.iso, expectedTomorrow.toISOString());

  // 23:45 is still ahead today -> same day, no rollover.
  const sameDay = waitingMod.parseNotBeforeInput('23:45', now);
  assert.equal(sameDay.ok, true);
  assert.equal(sameDay.rolledOver, false);
  const expectedToday = new Date(2026, 11, 30, 23, 45, 0, 0);
  assert.equal(sameDay.iso, expectedToday.toISOString());

  // Invalid format returns ok: false.
  const bad = waitingMod.parseNotBeforeInput('25:99', now);
  assert.equal(bad.ok, false);
});

test('waitView formats all six INK-73 wait reasons without folder-share or worktree bypasses', () => {
  const parent = { mission_id: 'M1', project: 'demo', status: 'running', prompt: 'Upstream task A' };
  const base = { mission_id: 'M2', project: 'demo', status: 'queued', prompt: 'Dependent task C' };

  const dep = waitingMod.waitView({ ...base, waits_for: { reason: 'dependency', mission_id: 'M1' } }, [parent], 'en');
  assert.match(dep.text, /Upstream task A/);
  assert.equal(dep.holder, 'M1');
  assert.equal(dep.share, false);
  assert.equal(dep.worktree, false);

  const depBlocked = waitingMod.waitView({ ...base, waits_for: { reason: 'dependency_blocked', mission_id: 'M1' } }, [parent], 'en');
  assert.match(depBlocked.text, /Upstream task A/);
  assert.equal(depBlocked.holder, 'M1');
  assert.equal(depBlocked.share, false);

  const sched = waitingMod.waitView({ ...base, not_before: '2026-12-31T02:00:00.000Z', waits_for: { reason: 'not_before' } }, [parent], 'en');
  assert.equal(sched.reschedule, true);
  assert.equal(sched.share, false);
  assert.match(sched.short, /scheduled/i);

  const prepRun = waitingMod.waitView({ ...base, waits_for: { reason: 'pre_clarifying' } }, [parent], 'en');
  assert.match(prepRun.short, /pre-clarifying/i);

  const prepQs = waitingMod.waitView({ ...base, waits_for: { reason: 'prep_questions' } }, [parent], 'en');
  assert.match(prepQs.short, /prep/i);

  const prepFail = waitingMod.waitView({ ...base, prep_error: 'bad json', waits_for: { reason: 'prep_failed' } }, [parent], 'en');
  assert.equal(prepFail.retryPrep, true);
  assert.match(prepFail.text, /bad json/);
});

test('Missions detail renders Finish on running local mission, Retry prep on prep_failed, and Clear schedule on scheduled', async (t) => {
  const $ = installDocument(t, 'en');
  t.mock.method(globalThis, 'fetch', async () => Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [], records: [] }));

  const finished = [];
  const requeued = [];
  const missions = [
    { mission_id: 'M-RUN', project: 'demo', profile: 'agy', status: 'running', prompt: 'Active local' },
    { mission_id: 'M-PREP-FAIL', project: 'demo', profile: 'agy', status: 'queued', prompt: 'Prep failed', pre_clarify: true, prep_state: 'failed', prep_error: 'empty stdout', waits_for: { reason: 'prep_failed' } },
    { mission_id: 'M-SCHED', project: 'demo', profile: 'agy', status: 'queued', prompt: 'Scheduled', not_before: '2026-12-31T02:00:00.000Z', waits_for: { reason: 'not_before' } },
  ];

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => missions,
    getExpeditions: () => [],
    getProjects: () => [{ slug: 'demo', name: 'Demo' }],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    isActiveMission: (m) => ['queued', 'launching', 'running'].includes(m.status),
    isWaitingMission: () => false,
    stopMission: () => {},
    finishMission: (id) => finished.push(id),
    requeueMission: (id, body) => requeued.push([id, body]),
    releaseMission: () => {},
    reopenMission: () => {},
    openTimelineModal: () => {},
  });

  ctrl.selectRun('M-RUN');
  const head = $('missions-detail-head');
  const finBtn = button(head, 'Finish');
  assert.ok(finBtn, 'Finish button must render for running local mission');
  finBtn.listeners.click();
  assert.deepEqual(finished, ['M-RUN']);

  ctrl.selectRun('M-PREP-FAIL');
  const retryBtn = button(head, 'Retry prep');
  assert.ok(retryBtn, 'Retry prep button must render for prep_failed mission');
  retryBtn.listeners.click();

  ctrl.selectRun('M-SCHED');
  const clearBtn = button(head, 'Clear schedule');
  assert.ok(clearBtn, 'Clear schedule button must render for scheduled mission');
  clearBtn.listeners.click();

  assert.deepEqual(requeued, [
    ['M-PREP-FAIL', { retry_prep: true }],
    ['M-SCHED', { clear_not_before: true }],
  ]);
  await new Promise(setImmediate);
});

test('#mission-dialog submits spec_id, depends_on, not_before (UTC), pre_clarify, and auto_exit', async (t) => {
  const $ = installDocument(t, 'en');
  const posted = [];
  const state = {
    view: 'kanban',
    project: 'demo',
    projects: [{ slug: 'demo', name: 'Demo', path: '/demo' }],
    missions: [{ mission_id: 'M-UP', project: 'demo', status: 'running', prompt: 'Upstream A' }],
    workflowPresets: [],
    garrisonFormat: 'agy',
    hubStatus: { agent_launch_enabled: true },
  };
  const ctrl = createMissionDialogController({
    state,
    el,
    DEFAULT_WORKFLOW: { id: 'spec-flow' },
    apiFetch: async (url, opts) => {
      if (url.endsWith('/preview')) return {};
      posted.push([url, JSON.parse(opts.body)]);
      return { mission_id: 'M-NEW', project: 'demo', profile: 'pi', status: 'queued', waits_for: { reason: 'dependency', mission_id: 'M-UP' } };
    },
    showBanner: () => {},
    shellQuote: (s) => s,
    normalizeTags: () => [],
    workflowForProject: () => ({ id: 'spec-flow' }),
    getActiveVillageProject: () => state.projects[0],
    isActiveMission: () => true,
    isWaitingMission: () => false,
    missionsForProject: () => state.missions,
    missionActivityLabel: () => '',
    openMissionTimeline: () => {},
    getMissionsController: () => ({ selectRun: () => {} }),
    getMissionDialogAttachments: () => null,
    selectProjectFilter: () => {},
    switchView: () => {},
    refreshAll: async () => {},
  });

  ctrl.openMissionDialog(state.projects[0], { specId: 'INK-73', workflow: 'spec-flow', preClarify: true });
  $('m-project').value = 'demo';
  $('m-profile').value = 'pi';
  $('m-model').value = 'gemini-4-neon';
  $('m-effort').value = 'high';
  $('m-prompt').value = 'Run dependent task';
  $('m-depends-on').value = 'M-UP';
  $('m-not-before').value = '2026-12-31T02:00:00Z';
  $('m-auto-exit').checked = true;

  await ctrl.submitMissionLaunch();

  assert.equal(posted.length, 1);
  const [, body] = posted[0];
  assert.equal(body.spec_id, 'INK-73');
  assert.deepEqual(body.depends_on, ['M-UP']);
  assert.equal(body.not_before, '2026-12-31T02:00:00.000Z');
  assert.equal(body.pre_clarify, true);
  assert.equal(body.auto_exit, true);
});

test('switching #m-project refreshes #m-depends-on options and clears stale selection', async (t) => {
  const $ = installDocument(t, 'en');
  const state = {
    view: 'missions',
    project: 'proj-a',
    projects: [
      { slug: 'proj-a', name: 'Proj A', path: '/a' },
      { slug: 'proj-b', name: 'Proj B', path: '/b' },
    ],
    missions: [
      { mission_id: 'MA-1', project: 'proj-a', status: 'running', prompt: 'Work A' },
      { mission_id: 'MB-1', project: 'proj-b', status: 'running', prompt: 'Work B' },
    ],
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
    missionsForProject: () => state.missions,
    missionActivityLabel: () => '',
    openMissionTimeline: () => {},
    getMissionsController: () => ({ selectRun: () => {} }),
    getMissionDialogAttachments: () => null,
    selectProjectFilter: () => {},
    switchView: () => {},
    refreshAll: async () => {},
  });

  const depSel = $('m-depends-on');
  depSel.tagName = 'SELECT';
  ctrl.syncMissionDependencyOptions('proj-a');
  depSel.value = 'MA-1';
  ctrl.syncMissionDependencyOptions('proj-b');
  assert.equal(depSel.value, '', 'stale parent from proj-a must be cleared');
  const optValues = (depSel.children ?? []).map((o) => o.attributes?.value ?? o.value ?? '');
  assert.deepEqual(optValues, ['', 'MB-1']);
});

test('Missions detail supports rescheduling not_before and hides prepared pill while prep_questions are open', async (t) => {
  const $ = installDocument(t, 'en');
  t.mock.method(globalThis, 'fetch', async () => Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [], records: [] }));

  const requeued = [];
  const missions = [
    {
      mission_id: 'M-OPEN-Q',
      project: 'demo',
      profile: 'agy',
      status: 'queued',
      prompt: 'Waiting on answers',
      pre_clarify: true,
      prep_state: 'ready',
      waits_for: { reason: 'prep_questions' },
    },
    {
      mission_id: 'M-READY',
      project: 'demo',
      profile: 'agy',
      status: 'queued',
      prompt: 'Prepared & scheduled',
      pre_clarify: true,
      prep_state: 'ready',
      not_before: '2026-12-31T02:00:00.000Z',
      waits_for: { reason: 'not_before' },
    },
  ];

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => missions,
    getExpeditions: () => [],
    getProjects: () => [{ slug: 'demo', name: 'Demo' }],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    isActiveMission: () => true,
    isWaitingMission: () => false,
    stopMission: () => {},
    finishMission: () => {},
    requeueMission: (id, body) => requeued.push([id, body]),
    releaseMission: () => {},
    reopenMission: () => {},
    openTimelineModal: () => {},
  });

  const collectText = (node) => {
    if (!node) return '';
    if (typeof node === 'string') return node;
    return [node.textContent || '', ...(node.children || []).map(collectText)].join(' ');
  };
  const findInput = (node, key) => {
    if (!node || typeof node === 'string') return null;
    if (node.dataset?.headKey === key) return node;
    for (const c of node.children || []) {
      const hit = findInput(c, key);
      if (hit) return hit;
    }
    return null;
  };

  ctrl.selectRun('M-OPEN-Q');
  const head = $('missions-detail-head');
  assert.doesNotMatch(collectText(head), /\bprepared\b/i, 'prepared pill must NOT render while prep_questions are unanswered');

  ctrl.selectRun('M-READY');
  assert.match(collectText(head), /\bprepared\b/i, 'prepared pill must render once prep_questions are answered');
  const schedInput = findInput(head, 'wait-schedule-input');
  assert.ok(schedInput, 'reschedule input must render for queued local mission');
  schedInput.value = '2026-12-31T04:30:00Z';
  const setBtn = button(head, 'Set schedule');
  assert.ok(setBtn, 'Set schedule button must render for queued local mission');
  setBtn.listeners.click();

  assert.deepEqual(requeued, [['M-READY', { not_before: '2026-12-31T04:30:00.000Z' }]]);
  await new Promise(setImmediate);
});
