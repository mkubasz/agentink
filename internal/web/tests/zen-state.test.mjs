import test from 'node:test';
import assert from 'node:assert/strict';

import {
  ZEN_MODE_STORAGE_KEY,
  ZEN_SCOPE_STORAGE_KEY,
  ZEN_PINNED_TABS_KEY,
  ZEN_DISMISSED_TABS_KEY,
  ZEN_TAB_ORDER_KEY,
  ZEN_RECENT_TERMINAL_WINDOW_MS,
  ZEN_PINNED_TABS_LIMIT,
  ZEN_SILENCE_THRESHOLD_MS,
  ZEN_STALE_RUNNING_THRESHOLD_MS,
  ZEN_SLASH_ACTIONS,
  classifyZenTabState,
  describeZenTabState,
  formatSilenceDuration,
  extractCapturedCommands,
  matchQuestionsToMissions,
  syncPinnedFinishedTabs,
  dismissPinnedTab,
  dismissAllFinishedTabs,
  selectVisibleZenTabs,
  reorderZenTabs,
  moveZenTabByDelta,
  createNeovimChordState,
  stepNeovimChord,
  groupTimelineRecords,
  buildCommandPickerItems,
  loadZenPreference,
  saveZenPreference,
} from '../assets/app/zen-state.js';

function createMemoryStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => {
      map.set(k, String(v));
    },
    removeItem: (k) => {
      map.delete(k);
    },
    dump: () => Object.fromEntries(map.entries()),
  };
}

function createThrowingStorage() {
  return {
    getItem() {
      throw new Error('SecurityError');
    },
    setItem() {
      throw new Error('QuotaExceededError');
    },
  };
}

const BASE_NOW = Date.parse('2026-12-21T12:00:00Z');
const minsAgo = (m) => new Date(BASE_NOW - m * 60_000).toISOString();

test('exports expected storage keys, thresholds, and 5 curated slash actions', () => {
  assert.equal(ZEN_MODE_STORAGE_KEY, 'agentink-zen-mode:v1');
  assert.equal(ZEN_SCOPE_STORAGE_KEY, 'agentink-zen-scope:v1');
  assert.equal(ZEN_PINNED_TABS_KEY, 'agentink-zen-pinned-tabs:v1');
  assert.equal(ZEN_DISMISSED_TABS_KEY, 'agentink-zen-dismissed-tabs:v1');
  assert.equal(ZEN_TAB_ORDER_KEY, 'agentink-zen-tab-order:v1');
  assert.equal(ZEN_RECENT_TERMINAL_WINDOW_MS, 2 * 60 * 60 * 1000);
  assert.equal(ZEN_PINNED_TABS_LIMIT, 20);
  assert.equal(ZEN_SILENCE_THRESHOLD_MS, 2 * 60 * 1000);
  assert.equal(ZEN_STALE_RUNNING_THRESHOLD_MS, 3 * 60 * 1000);

  assert.equal(ZEN_SLASH_ACTIONS.length, 5);
  assert.deepEqual(
    ZEN_SLASH_ACTIONS.map((a) => a.cmd),
    ['/status', '/diff', '/test', '/pause', '/summarize'],
  );
  for (const act of ZEN_SLASH_ACTIONS) {
    assert.ok(act.id && act.labelKey && act.descKey);
    assert.ok(act.template?.en && act.template?.pl);
  }
});

test('classifyZenTabState and describeZenTabState handle all 5 honest states and stale/ended/spec heuristics', () => {
  // 1. Terminal finished & running-with-ended session
  assert.deepEqual(
    describeZenTabState({ status: 'finished' }, [], null, BASE_NOW),
    { state: 'finished', reasonKey: '', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false },
  );
  assert.deepEqual(
    describeZenTabState({ status: 'running', activity_state: 'ended' }, [], null, BASE_NOW),
    { state: 'finished', reasonKey: 'zenReasonSessionEnded', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false },
  );

  // 2. Stopped / failed (even if activity_state happens to be ended)
  assert.equal(classifyZenTabState({ status: 'stopped', activity_state: 'ended' }, [], null, BASE_NOW), 'stopped');
  assert.equal(classifyZenTabState({ status: 'failed' }, [], null, BASE_NOW), 'stopped');

  // 3. Decision: awaiting_permission OR matched questions
  assert.equal(classifyZenTabState({ status: 'running', activity_state: 'awaiting_permission' }, [], null, BASE_NOW), 'decision');
  assert.equal(
    classifyZenTabState({ status: 'running', activity_state: 'working', updated_at: minsAgo(0.5) }, [{ question_id: 'q1' }], null, BASE_NOW),
    'decision',
  );

  // 4. Linked spec done while pane stayed open (no active shells/subagents)
  const specDonePrompt = describeZenTabState(
    { status: 'running', activity_state: 'awaiting_prompt', shell_count: 0, subagent_count: 0, updated_at: minsAgo(0.2) },
    [],
    { id: 'INK-23', status: 'done' },
    BASE_NOW,
  );
  assert.deepEqual(specDonePrompt, {
    state: 'finished',
    reasonKey: 'zenReasonSpecDone',
    isIdleStale: false,
    specDoneWhileOpen: true,
    specBlocked: false,
  });

  const specDoneSilent = describeZenTabState(
    { status: 'running', activity_state: 'working', shell_count: 0, subagent_count: 0, activity_since: minsAgo(2.5) },
    [],
    { id: 'INK-23', status: 'done' },
    BASE_NOW,
  );
  assert.equal(specDoneSilent.state, 'finished');
  assert.equal(specDoneSilent.specDoneWhileOpen, true);
  assert.equal(specDoneSilent.reasonKey, 'zenReasonSpecDone');

  // Linked spec done BUT shell is actively running -> remains working
  assert.equal(
    classifyZenTabState(
      { status: 'running', activity_state: 'working', shell_count: 1, subagent_count: 0, activity_since: minsAgo(5) },
      [],
      { id: 'INK-23', status: 'done' },
      BASE_NOW,
    ),
    'working',
  );

  // 5. Linked spec blocked with 0 active work -> waiting (specBlocked)
  assert.deepEqual(
    describeZenTabState(
      { status: 'running', activity_state: 'working', shell_count: 0, subagent_count: 0, updated_at: minsAgo(0.2) },
      [],
      { id: 'INK-23', status: 'blocked' },
      BASE_NOW,
    ),
    {
      state: 'waiting',
      reasonKey: 'zenReasonSpecBlocked',
      isIdleStale: false,
      specDoneWhileOpen: false,
      specBlocked: true,
    },
  );

  // 6. Awaiting prompt -> waiting
  assert.equal(classifyZenTabState({ status: 'running', activity_state: 'awaiting_prompt' }, [], null, BASE_NOW), 'waiting');

  // 7. Silent running mission (>= 3m) with 0 shells & 0 subagents -> waiting (idle stale, never lies as working)
  assert.deepEqual(
    describeZenTabState(
      { status: 'running', activity_state: 'working', shell_count: 0, subagent_count: 0, activity_since: minsAgo(3) },
      [],
      null,
      BASE_NOW,
    ),
    {
      state: 'waiting',
      reasonKey: 'zenReasonIdleStale',
      isIdleStale: true,
      specDoneWhileOpen: false,
      specBlocked: false,
    },
  );

  // Falls back to last_item_at / updated_at when activity_since missing
  assert.equal(
    describeZenTabState(
      { status: 'running', shell_count: 0, subagent_count: 0, last_item_at: minsAgo(4) },
      [],
      null,
      BASE_NOW,
    ).isIdleStale,
    true,
  );

  // Active shell or subagent keeps silent running mission in working
  assert.equal(
    classifyZenTabState(
      { status: 'running', shell_count: 1, subagent_count: 0, activity_since: minsAgo(15) },
      [],
      null,
      BASE_NOW,
    ),
    'working',
  );
  assert.equal(
    classifyZenTabState(
      { status: 'running', shell_count: 0, subagent_count: 1, activity_since: minsAgo(15) },
      [],
      null,
      BASE_NOW,
    ),
    'working',
  );

  // 8. Actively working (recent activity, queued, launching)
  assert.equal(
    classifyZenTabState({ status: 'running', activity_state: 'working', activity_since: minsAgo(1) }, [], null, BASE_NOW),
    'working',
  );
  assert.equal(classifyZenTabState({ status: 'queued', updated_at: minsAgo(5) }, [], null, BASE_NOW), 'working');
  assert.equal(classifyZenTabState({ status: 'launching', updated_at: minsAgo(5) }, [], null, BASE_NOW), 'working');
});

test('formatSilenceDuration formats thresholded EN and PL strings', () => {
  assert.equal(formatSilenceDuration('', BASE_NOW, 'en'), '');
  assert.equal(formatSilenceDuration('not-a-date', BASE_NOW, 'en'), '');
  assert.equal(formatSilenceDuration(minsAgo(1.9), BASE_NOW, 'en'), '');
  assert.equal(formatSilenceDuration(minsAgo(2), BASE_NOW, 'en'), 'quiet 2m');
  assert.equal(formatSilenceDuration(minsAgo(4), BASE_NOW, 'pl'), 'cisza 4m');
  assert.equal(formatSilenceDuration(minsAgo(72), BASE_NOW, 'en'), 'quiet 1h 12m');
  assert.equal(formatSilenceDuration(minsAgo(72), BASE_NOW, 'pl'), 'cisza 1g 12m');
  assert.equal(formatSilenceDuration(minsAgo(120), BASE_NOW, 'en'), 'quiet 2h');
  assert.equal(formatSilenceDuration(minsAgo(120), BASE_NOW, 'pl'), 'cisza 2g');
});

test('a captured command shows what an escape in the tool input hid', () => {
  const run = (text) => extractCapturedCommands({ status: 'running' }, [{ seq: 1, kind: 'tool_start', tool: 'Bash', input: { text } }]);
  const names = (res) => [...res.active, ...res.finished].map((c) => c.command);
  const packed = '"command":"echo \\u001b[8mhi\\u001b[0m\\u202e gpj"';
  assert.deepEqual(names(run(`{${packed}}`)), ['echo hi‹U+202E› gpj']);
  assert.deepEqual(names(run(`{${packed},"description":"cut o`)), ['echo hi‹U+202E› gpj']);
});

test('extractCapturedCommands merges live telemetry and activity shell tools, retaining commands on terminal missions', () => {
  const liveMission = {
    status: 'running',
    shells: [
      { id: 'sh-1', command: 'go test ./internal/web/...', pid: 4242, source: 'ps', started_at: '2026-12-21T11:58:00Z' },
    ],
    finished_shells: [
      { id: 'sh-0', command: 'just lint', pid: 4100, source: 'ps', started_at: '2026-12-21T11:55:00Z', finished_at: '2026-12-21T11:55:20Z' },
    ],
  };
  const records = [
    // Duplicate of live shell at same start timestamp should dedupe
    {
      seq: 1,
      kind: 'tool_start',
      tool: 'run_command',
      at: '2026-12-21T11:58:00Z',
      input: { text: JSON.stringify({ CommandLine: 'go test ./internal/web/...' }) },
    },
    // Paired bash command (start + end)
    {
      seq: 2,
      kind: 'tool_start',
      tool: 'bash',
      at: '2026-12-21T11:56:00Z',
      input: { text: JSON.stringify({ command: 'node --test internal/web/tests/zen-state.test.mjs' }) },
    },
    {
      seq: 3,
      kind: 'tool_end',
      tool: 'bash',
      at: '2026-12-21T11:56:02Z',
      input: { text: JSON.stringify({ command: 'node --test internal/web/tests/zen-state.test.mjs' }) },
    },
    // Failed shell command using toolSummary
    {
      seq: 4,
      kind: 'tool_failed',
      tool: 'shell',
      at: '2026-12-21T11:57:00Z',
      input: { text: JSON.stringify({ toolSummary: 'eslint check' }) },
    },
    // Non-shell tool should be ignored
    {
      seq: 5,
      kind: 'tool_end',
      tool: 'read_file',
      at: '2026-12-21T11:57:30Z',
      input: { text: JSON.stringify({ Path: 'README.md' }) },
    },
  ];

  const liveRes = extractCapturedCommands(liveMission, records);
  assert.equal(liveRes.active.length, 1);
  assert.equal(liveRes.active[0].command, 'go test ./internal/web/...');
  assert.equal(liveRes.active[0].pid, 4242);
  assert.equal(liveRes.active[0].status, 'running');
  assert.equal(liveRes.latest, 'go test ./internal/web/...');

  // Finished list has failed + bash + finished_shells, newest first
  assert.equal(liveRes.finished.length, 3);
  assert.equal(liveRes.finished[0].command, 'eslint check');
  assert.equal(liveRes.finished[0].status, 'failed');
  assert.equal(liveRes.finished[1].command, 'node --test internal/web/tests/zen-state.test.mjs');
  assert.equal(liveRes.finished[1].status, 'done');
  assert.equal(liveRes.finished[2].command, 'just lint');

  // Terminal mission (backend stripped shells & finished_shells) retains commands from activity
  const terminalMission = { status: 'finished', shells: [], finished_shells: [] };
  const termRes = extractCapturedCommands(terminalMission, [
    {
      seq: 1,
      kind: 'tool_start',
      tool: 'run_command',
      at: '2026-12-21T11:40:00Z',
      input: { text: '{"CommandLine":"go test ./internal/web/... -count=1", "truncated' },
    },
  ]);
  assert.equal(termRes.active.length, 0);
  assert.equal(termRes.finished.length, 1);
  assert.equal(termRes.finished[0].command, 'go test ./internal/web/... -count=1');
  assert.equal(termRes.finished[0].status, 'done');
  assert.equal(termRes.latest, 'go test ./internal/web/... -count=1');
});

test('matchQuestionsToMissions prioritizes exact mission_id, then spec_id+project newest active, else unattached', () => {
  const missions = [
    { mission_id: 'm-old', project: 'agentink', spec_id: 'INK-23', status: 'finished', updated_at: minsAgo(10) },
    { mission_id: 'm-act-1', project: 'agentink', spec_id: 'INK-23', status: 'running', updated_at: minsAgo(5) },
    { mission_id: 'm-act-2', project: 'agentink', spec_id: 'INK-23', status: 'running', updated_at: minsAgo(1) },
    { mission_id: 'm-other', project: 'other', spec_id: 'INK-23', status: 'running', updated_at: minsAgo(0.5) },
  ];
  const inbox = [
    { question_id: 'q-exact', mission_id: 'm-old', spec_id: 'INK-23', project: 'agentink' },
    { question_id: 'q-spec', mission_id: '', spec_id: 'INK-23', project: 'agentink' },
    { question_id: 'q-missing-mid', mission_id: 'm-gone', spec_id: 'INK-23', project: 'agentink' },
    { question_id: 'q-orphan', mission_id: '', spec_id: 'INK-99', project: 'agentink' },
  ];

  const { byMissionId, unattached } = matchQuestionsToMissions(missions, inbox);
  assert.deepEqual(byMissionId.get('m-old')?.map((q) => q.question_id), ['q-exact']);
  assert.deepEqual(byMissionId.get('m-act-2')?.map((q) => q.question_id), ['q-spec']);
  assert.equal(byMissionId.has('m-act-1'), false);
  assert.deepEqual(unattached.map((q) => q.question_id), ['q-missing-mid', 'q-orphan']);
});

test('syncPinnedFinishedTabs, dismissPinnedTab, and dismissAllFinishedTabs enforce 2h window, FIFO 20, prune, and storage safety', () => {
  const storage = createMemoryStorage({
    [ZEN_PINNED_TABS_KEY]: JSON.stringify(['m-stale-gone', 'm-kept-old']),
    [ZEN_DISMISSED_TABS_KEY]: JSON.stringify(['m-dismissed', 'm-dismissed-gone']),
  });

  const missions = [
    { mission_id: 'm-running', status: 'running', updated_at: minsAgo(1) },
    { mission_id: 'm-just-finished', status: 'finished', finished_at: minsAgo(10) },
    { mission_id: 'm-transitioned', status: 'stopped', finished_at: minsAgo(300) }, // >2h but in prevActiveIds
    { mission_id: 'm-too-old', status: 'finished', finished_at: minsAgo(180) },
    { mission_id: 'm-kept-old', status: 'finished', finished_at: minsAgo(300) }, // already pinned before
    { mission_id: 'm-dismissed', status: 'finished', finished_at: minsAgo(5) },
  ];

  const res = syncPinnedFinishedTabs({
    missions,
    storage,
    nowMs: BASE_NOW,
    prevActiveIds: new Set(['m-transitioned']),
  });

  assert.deepEqual([...res.nextActiveIds], ['m-running']);
  assert.equal(res.pinnedIds.includes('m-just-finished'), true);
  assert.equal(res.pinnedIds.includes('m-transitioned'), true);
  assert.equal(res.pinnedIds.includes('m-kept-old'), true);
  assert.equal(res.pinnedIds.includes('m-too-old'), false);
  assert.equal(res.pinnedIds.includes('m-dismissed'), false);
  assert.equal(res.pinnedIds.includes('m-stale-gone'), false);
  assert.deepEqual(res.dismissedIds, ['m-dismissed']);

  // Dismiss single tab
  const afterOne = dismissPinnedTab('m-just-finished', storage);
  assert.equal(afterOne.pinnedIds.includes('m-just-finished'), false);
  assert.equal(afterOne.dismissedIds.includes('m-just-finished'), true);

  // Dismiss all finished tabs
  const afterAll = dismissAllFinishedTabs(missions, storage);
  assert.deepEqual(afterAll.pinnedIds, []);
  assert.equal(afterAll.dismissedIds.includes('m-kept-old'), true);
  assert.equal(afterAll.dismissedIds.includes('m-transitioned'), true);

  // FIFO cap of 20
  const capStorage = createMemoryStorage();
  const many = Array.from({ length: 25 }, (_, i) => ({
    mission_id: `m-${i + 1}`,
    status: 'finished',
    finished_at: minsAgo(i + 1),
  }));
  const capRes = syncPinnedFinishedTabs({ missions: many, storage: capStorage, nowMs: BASE_NOW });
  assert.equal(capRes.pinnedIds.length, ZEN_PINNED_TABS_LIMIT);
  assert.equal(capRes.pinnedIds[0], 'm-1');
  assert.equal(capRes.pinnedIds[19], 'm-20');

  // Corrupt JSON and throwing storage do not throw
  const corrupt = createMemoryStorage({ [ZEN_PINNED_TABS_KEY]: '{broken', [ZEN_DISMISSED_TABS_KEY]: 'nope' });
  assert.doesNotThrow(() => syncPinnedFinishedTabs({ missions: many.slice(0, 2), storage: corrupt, nowMs: BASE_NOW }));
  assert.doesNotThrow(() => syncPinnedFinishedTabs({ missions: many.slice(0, 2), storage: createThrowingStorage(), nowMs: BASE_NOW }));

  // Transient fetch failure (allowPrune: false with empty missions) preserves persisted pinnedIds & dismissedIds
  const guardedStorage = createMemoryStorage({
    [ZEN_PINNED_TABS_KEY]: JSON.stringify(['m-saved-1', 'm-saved-2']),
    [ZEN_DISMISSED_TABS_KEY]: JSON.stringify(['m-dismissed-1']),
  });
  const guarded = syncPinnedFinishedTabs({
    missions: [],
    storage: guardedStorage,
    nowMs: BASE_NOW,
    prevActiveIds: new Set(['m-live-1']),
    allowPrune: false,
  });
  assert.deepEqual(guarded.pinnedIds, ['m-saved-1', 'm-saved-2']);
  assert.deepEqual(guarded.dismissedIds, ['m-dismissed-1']);
  assert.deepEqual([...guarded.nextActiveIds], ['m-live-1']);
  assert.deepEqual(JSON.parse(guardedStorage.getItem(ZEN_PINNED_TABS_KEY)), ['m-saved-1', 'm-saved-2']);
  assert.deepEqual(JSON.parse(guardedStorage.getItem(ZEN_DISMISSED_TABS_KEY)), ['m-dismissed-1']);
});

test('selectVisibleZenTabs filters, sorts by urgency/recency or customOrder, links specs, and computes capabilities', () => {
  const missions = [
    { mission_id: 'm-work', project: 'agentink', status: 'running', activity_state: 'working', updated_at: minsAgo(1), runtime_kind: 'rex' },
    { mission_id: 'm-wait', project: 'agentink', status: 'running', activity_state: 'awaiting_prompt', activity_since: minsAgo(5), updated_at: minsAgo(5), runtime_kind: 'rex' },
    { mission_id: 'm-dec', project: 'agentink', spec_id: 'INK-23', status: 'running', activity_state: 'working', updated_at: minsAgo(2), runtime_kind: 'external' },
    { mission_id: 'm-fin', project: 'other', status: 'finished', updated_at: minsAgo(3), runtime_kind: 'rex' },
    { mission_id: 'm-hidden-fin', project: 'agentink', status: 'finished', updated_at: minsAgo(4), runtime_kind: 'rex' },
    { mission_id: 'm-stop', project: 'agentink', status: 'stopped', updated_at: minsAgo(2), runtime_kind: 'rex' },
  ];
  const pendingInbox = [
    { question_id: 'q1', mission_id: 'm-dec', project: 'agentink' },
    { question_id: 'q-unattached', mission_id: '', spec_id: 'INK-99', project: 'agentink' },
  ];
  const specs = [{ id: 'INK-23', status: 'doing', project: 'agentink' }];

  const defaultRes = selectVisibleZenTabs({
    missions,
    pendingInbox,
    pinnedIds: ['m-fin', 'm-stop'],
    specs,
    nowMs: BASE_NOW,
    scope: 'all',
  });

  assert.deepEqual(
    defaultRes.tabs.map((t) => t.id),
    ['m-dec', 'm-wait', 'm-work', 'm-fin', 'm-stop'],
  );
  assert.equal(defaultRes.finishedPinnedCount, 2);
  assert.deepEqual(defaultRes.unattachedQuestions.map((q) => q.question_id), ['q-unattached']);

  const decTab = defaultRes.tabs[0];
  assert.equal(decTab.state, 'decision');
  assert.equal(decTab.linkedSpec?.id, 'INK-23');
  assert.equal(decTab.canSend, false, 'external mission must not be sendable');

  const waitTab = defaultRes.tabs[1];
  assert.equal(waitTab.silenceLabel, 'quiet 5m');
  assert.equal(waitTab.canSend, true);

  const finTab = defaultRes.tabs[3];
  assert.equal(finTab.isTerminal, true);
  assert.equal(finTab.canReopen, true);
  const [unsure] = selectVisibleZenTabs({ missions: [{ ...missions.find((m) => m.mission_id === 'm-fin'), end_unconfirmed: true, handle: { block_id: 'b1' } }], pinnedIds: ['m-fin'], nowMs: BASE_NOW, scope: 'all' }).tabs;
  assert.equal(unsure.canReopen, false, 'its agent may still run');
  const [bare] = selectVisibleZenTabs({ missions: [{ ...missions.find((m) => m.mission_id === 'm-fin'), worktree: { dir: '/w', branch: 'b', removed: true } }], pinnedIds: ['m-fin'], nowMs: BASE_NOW, scope: 'all' }).tabs;
  assert.equal(bare.canReopen, false, 'its directory was removed');
  const [never] = selectVisibleZenTabs({ missions: [{ ...missions.find((m) => m.mission_id === 'm-fin'), started_at: undefined, worktree: { dir: '/w', branch: 'b' } }], pinnedIds: ['m-fin'], nowMs: BASE_NOW, scope: 'all' }).tabs;
  assert.equal(never.canReopen, false, 'its directory was never made');
  assert.equal(finTab.canSend, false);

  // Project scope filter
  const scopedRes = selectVisibleZenTabs({
    missions,
    pendingInbox,
    pinnedIds: ['m-fin', 'm-stop'],
    specs,
    nowMs: BASE_NOW,
    scope: 'project',
    projectFilter: 'agentink',
  });
  assert.equal(scopedRes.tabs.some((t) => t.id === 'm-fin'), false);
  assert.equal(scopedRes.finishedPinnedCount, 1);

  // Custom order places saved IDs first in exact order, unordered after by urgency/recency
  const orderedRes = selectVisibleZenTabs({
    missions,
    pendingInbox,
    pinnedIds: ['m-fin', 'm-stop'],
    specs,
    nowMs: BASE_NOW,
    customOrder: ['m-work', 'm-fin'],
  });
  assert.deepEqual(
    orderedRes.tabs.map((t) => t.id),
    ['m-work', 'm-fin', 'm-dec', 'm-wait', 'm-stop'],
  );
});

test('reorderZenTabs and moveZenTabByDelta reorder immutably', () => {
  const ids = ['a', 'b', 'c', 'd'];
  assert.deepEqual(reorderZenTabs(ids, 'd', 'b', 'before'), ['a', 'd', 'b', 'c']);
  assert.deepEqual(reorderZenTabs(ids, 'a', 'c', 'after'), ['b', 'c', 'a', 'd']);
  assert.deepEqual(reorderZenTabs(ids, 'x', 'b', 'before'), ['a', 'b', 'c', 'd']);
  assert.deepEqual(ids, ['a', 'b', 'c', 'd'], 'input must not be mutated');

  assert.deepEqual(moveZenTabByDelta(ids, 'b', -1), ['b', 'a', 'c', 'd']);
  assert.deepEqual(moveZenTabByDelta(ids, 'b', 1), ['a', 'c', 'b', 'd']);
  assert.deepEqual(moveZenTabByDelta(ids, 'a', -1), ['a', 'b', 'c', 'd']);
  assert.deepEqual(moveZenTabByDelta(ids, 'd', 1), ['a', 'b', 'c', 'd']);
});

test('Neovim chord state machine handles gt, gT, Ngt, g0, g$, g<, gc, gs, gd, gx, <, >, and 1000ms timeout', () => {
  const runSeq = (keys, gapMs = 50) => {
    let st = createNeovimChordState();
    let now = 10_000;
    let last;
    for (const k of keys) {
      now += gapMs;
      last = stepNeovimChord(st, k, now);
      st = last.nextState;
    }
    return last;
  };

  assert.deepEqual(runSeq(['g', 't']).action, { type: 'next_tab' });
  assert.deepEqual(runSeq(['g', 'T']).action, { type: 'prev_tab' });
  assert.deepEqual(runSeq(['3', 'g', 't']).action, { type: 'goto_tab', index: 3 });
  assert.deepEqual(runSeq(['9', 'g', 't']).action, { type: 'goto_tab', index: 9 });
  assert.deepEqual(runSeq(['g', '0']).action, { type: 'first_tab' });
  assert.deepEqual(runSeq(['g', '$']).action, { type: 'last_tab' });
  assert.deepEqual(runSeq(['g', '<']).action, { type: 'last_visited_tab' });
  assert.deepEqual(runSeq(['g', 'c']).action, { type: 'subview', view: 'chat' });
  assert.deepEqual(runSeq(['g', 's']).action, { type: 'subview', view: 'stream' });
  assert.deepEqual(runSeq(['g', 'd']).action, { type: 'subview', view: 'diff' });
  assert.deepEqual(runSeq(['g', 'x']).action, { type: 'dismiss_tab' });
  assert.deepEqual(runSeq(['<']).action, { type: 'move_tab', delta: -1 });
  assert.deepEqual(runSeq(['>']).action, { type: 'move_tab', delta: 1 });

  // Pending label while awaiting completion
  const s1 = stepNeovimChord(createNeovimChordState(), '2', 1000);
  assert.equal(s1.action, null);
  assert.equal(s1.pendingLabel, '2…');
  const s2 = stepNeovimChord(s1.nextState, 'g', 1200);
  assert.equal(s2.action, null);
  assert.equal(s2.pendingLabel, '2g…');

  // 1000ms timeout expires pending chord
  const expired = stepNeovimChord(s2.nextState, 't', 2500);
  assert.equal(expired.action, null);
  assert.equal(expired.pendingLabel, '');
});

test('groupTimelineRecords groups contiguous tool/thinking records and computes accurate counts', () => {
  const records = [
    { seq: 1, kind: 'prompt', text: { text: 'Fix bug' } },
    { seq: 2, kind: 'thinking', text: { text: 'Planning...' } },
    { seq: 3, kind: 'tool_start', tool: 'read_file' },
    { seq: 4, kind: 'tool_end', tool: 'read_file' },
    { seq: 5, kind: 'tool_start', tool: 'run_command' },
    { seq: 6, kind: 'tool_end', tool: 'run_command' },
    { seq: 7, kind: 'tool_failed', tool: 'edit_file' },
    { seq: 8, kind: 'assistant_message', text: { text: 'Done!' } },
  ];

  const grouped = groupTimelineRecords(records);
  assert.equal(grouped.length, 3);
  assert.equal(grouped[0].kind, 'record');
  assert.equal(grouped[0].record.seq, 1);

  assert.equal(grouped[1].kind, 'tool_group');
  assert.equal(grouped[1].records.length, 6);
  assert.equal(grouped[1].toolCount, 3);
  assert.equal(grouped[1].commandCount, 1);
  assert.equal(grouped[1].fileCount, 2);

  assert.equal(grouped[2].kind, 'record');
  assert.equal(grouped[2].record.seq, 8);
});

test('buildCommandPickerItems combines slash actions and orders, filters, and computes firstVarRange', () => {
  const orders = [
    {
      id: 'ord-review',
      name: 'Code Review',
      role: 'reviewer',
      tags: ['csp', 'audit'],
      prompt: 'Review changes in {{scope}} for {{risk}}.',
    },
    {
      id: 'ord-plain',
      name: 'Quick Check',
      role: 'qa',
      tags: ['smoke'],
      prompt: 'Run smoke verification.',
    },
  ];

  const all = buildCommandPickerItems({ orders, query: '/', lang: 'pl' });
  assert.equal(all.slash.length, 5);
  assert.equal(all.orders.length, 2);
  assert.match(all.slash[0].insertText, /status/i);

  const reviewItem = all.orders.find((o) => o.id === 'ord-review');
  assert.ok(reviewItem);
  assert.deepEqual(reviewItem.firstVarRange, [18, 27]);
  assert.equal(reviewItem.insertText.slice(...reviewItem.firstVarRange), '{{scope}}');

  const plainItem = all.orders.find((o) => o.id === 'ord-plain');
  assert.equal(plainItem.firstVarRange, null);

  const filtered = buildCommandPickerItems({ orders, query: 'csp', lang: 'en' });
  assert.equal(filtered.slash.length, 0);
  assert.deepEqual(filtered.orders.map((o) => o.id), ['ord-review']);

  const slashFiltered = buildCommandPickerItems({ orders, query: '/stat', lang: 'en' });
  assert.deepEqual(slashFiltered.slash.map((s) => s.label), ['/status']);
});

test('loadZenPreference and saveZenPreference handle scalars, JSON, corrupt data, and throwing storage', () => {
  const storage = createMemoryStorage();
  assert.equal(loadZenPreference(ZEN_MODE_STORAGE_KEY, '0', storage), '0');
  assert.equal(saveZenPreference(ZEN_MODE_STORAGE_KEY, '1', storage), true);
  assert.equal(loadZenPreference(ZEN_MODE_STORAGE_KEY, '0', storage), '1');

  assert.equal(saveZenPreference(ZEN_TAB_ORDER_KEY, ['m1', 'm2'], storage), true);
  assert.deepEqual(loadZenPreference(ZEN_TAB_ORDER_KEY, [], storage), ['m1', 'm2']);

  storage.setItem(ZEN_TAB_ORDER_KEY, '{not-json');
  assert.deepEqual(loadZenPreference(ZEN_TAB_ORDER_KEY, [], storage), []);

  const broken = createThrowingStorage();
  assert.equal(saveZenPreference(ZEN_MODE_STORAGE_KEY, '1', broken), false);
  assert.equal(loadZenPreference(ZEN_MODE_STORAGE_KEY, '0', broken), '0');
});
