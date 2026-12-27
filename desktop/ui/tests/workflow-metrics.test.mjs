import test from 'node:test';
import assert from 'node:assert/strict';

import {
  DEFAULT_WORKFLOW,
  computeBuildingMetrics,
  computeProjectTaskTotals,
  findWorkflowStage,
  hashToView,
  isActiveMission,
  normalizeTags,
  normalizeWorkflowDef,
  shellQuote,
  viewToHash,
  visibleSpecTags,
} from '../assets/app/workflow-metrics.js';

test('app/workflow-metrics: shellQuote and tag normalization', () => {
  assert.equal(shellQuote("it's fine"), "'it'\\''s fine'");
  assert.deepEqual(normalizeTags('web, #api  db'), ['#web', '#api', '#db']);
  assert.deepEqual(
    visibleSpecTags(['spec/INK-1', 'step/qa', 'status/doing', 'branch/main', 'frontend', 'urgent']),
    ['frontend', 'urgent'],
  );
});

test('app/workflow-metrics: normalizeWorkflowDef and stage lookup', () => {
  const custom = normalizeWorkflowDef({
    definition: {
      id: 'triage-flow',
      label: 'Triage Flow',
      stages: [
        { id: 'triage', label: 'Triage', allowed_statuses: ['todo', 'doing'], role: 'analysis' },
        { id: 'shipped', label: 'Shipped', allowed_statuses: ['done'], terminal: true, role: 'done' },
      ],
    },
  });

  assert.equal(custom.id, 'triage-flow');
  assert.equal(findWorkflowStage(custom, 'TRIAGE')?.id, 'triage');
  assert.equal(findWorkflowStage(custom, 'Shipped')?.terminal, true);
  assert.equal(normalizeWorkflowDef(null).id, DEFAULT_WORKFLOW.id);
});

test('app/workflow-metrics: computeProjectTaskTotals ignores archived specs', () => {
  const specs = [
    { project: 'p1', id: 'S-1', tasks_done: 3, tasks_total: 4, status: 'doing', archived: false },
    { project: 'p1', id: 'S-2', tasks_done: 1, tasks_total: 6, status: 'blocked', archived: false },
    { project: 'p1', id: 'S-3', tasks_done: 5, tasks_total: 5, status: 'done', archived: true },
  ];
  const inbox = [
    { project: 'p1', question_id: 'q1', critical: true },
    { project: 'p1', question_id: 'q2', critical: false },
  ];

  const totals = computeProjectTaskTotals('p1', specs, inbox);
  assert.equal(totals.done, 4);
  assert.equal(totals.total, 10);
  assert.equal(totals.remaining, 6);
  assert.equal(totals.pct, 40);
  assert.equal(totals.blocked, 1);
  assert.equal(totals.archivedCount, 1);
  assert.equal(totals.openQCount, 2);
  assert.equal(totals.critical, 1);
});

test('app/workflow-metrics: computeBuildingMetrics matches stage specs and active missions', () => {
  const metrics = computeBuildingMetrics({
    project: { slug: 'p1' },
    bld: { id: 'b-forge', type: 'forge' },
    bp: { kind: 'stage', stages: ['Developer'], stageRoles: ['development'] },
    workflow: DEFAULT_WORKFLOW,
    worldSpecs: [
      { project: 'p1', id: 'INK-10', column: 'Developer', status: 'doing', tasks_done: 2, tasks_total: 4 },
      { project: 'p1', id: 'INK-11', column: 'QA', status: 'doing', tasks_done: 1, tasks_total: 1 },
    ],
    worldPendingInbox: [],
    projMissions: [
      { mission_id: 'm1', project: 'p1', spec_id: 'INK-10', status: 'running' },
      { mission_id: 'm2', project: 'p1', spec_id: 'INK-11', status: 'finished' },
    ],
  });

  assert.equal(metrics.count, 1);
  assert.equal(metrics.badgeText, '2/4');
  assert.equal(metrics.working, true);
  assert.equal(metrics.activeMissions.length, 1);
  assert.equal(isActiveMission({ status: 'running' }), true);
  assert.equal(isActiveMission({ status: 'finished' }), false);
});

test('app/workflow-metrics: hashToView and viewToHash round-trip', () => {
  assert.equal(hashToView('#board'), 'kanban');
  assert.equal(hashToView('#orders'), 'orders');
  assert.equal(hashToView('#knowledge'), 'knowledge');
  assert.equal(hashToView('#zen'), 'zen');
  assert.equal(hashToView('#unknown'), null);
  assert.equal(viewToHash('kanban'), '#board');
  assert.equal(viewToHash('orders'), '#orders');
  assert.equal(viewToHash('missions'), '#missions');
  assert.equal(viewToHash('zen'), '#zen');
});
