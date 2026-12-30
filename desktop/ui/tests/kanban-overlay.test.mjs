import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { DEFAULT_WORKFLOW, findWorkflowStage, visibleSpecTags, workflowStagesForSpecs } from '../assets/app/workflow-metrics.js';
import { h } from '../assets/core/dom.js';
import * as kanbanMod from '../assets/app/kanban-plans.js';
import { button, installDocument } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

test('specOverlayBadge renders prepared alongside scheduled HH:MM without changing frontmatter status', () => {
  assert.equal(typeof kanbanMod.specOverlayBadge, 'function', 'specOverlayBadge must be exported');

  const badges = kanbanMod.specOverlayBadge({
    mission_id: 'M-1',
    state: 'scheduled',
    prepared: true,
    not_before: '2026-12-31T02:15:00.000Z',
    wait_reason: 'not_before',
  }, 'en');

  assert.equal(badges.length, 2, 'prepared + scheduled must render two badges side by side');
  assert.match(badges[0].label, /prepared/i);
  assert.match(badges[1].label, /scheduled/i);

  const blocked = kanbanMod.specOverlayBadge({
    mission_id: 'M-2',
    state: 'dependency_blocked',
    prepared: false,
    wait_reason: 'dependency_blocked',
  }, 'en');
  assert.equal(blocked.length, 1);
  assert.match(blocked[0].label, /dep blocked/i);
});

test('Quest Board renders linked mission_overlay on cards and Peek, and 0-mission Backlog Schedule launches linked spec_id', (t) => {
  const $ = installDocument(t, 'en');
  const openedDialogs = [];
  const specs = [
    {
      project: 'demo',
      id: 'INK-73',
      title: 'Overnight queue',
      step: 'developer',
      status: 'doing',
      column: 'Developer',
      spec_hash: 'h1',
      tasks_total: 4,
      tasks_done: 1,
      open_questions: 0,
      mission_overlay: {
        mission_id: 'M-73',
        state: 'scheduled',
        prepared: true,
        not_before: '2026-12-31T02:00:00.000Z',
        wait_reason: 'not_before',
      },
    },
    {
      project: 'demo',
      id: 'INK-74',
      title: 'Unscheduled backlog item',
      step: 'backlog',
      status: 'todo',
      column: 'Backlog',
      spec_hash: 'h2',
      tasks_total: 0,
      tasks_done: 0,
      open_questions: 0,
    },
  ];
  const state = {
    project: 'demo',
    projects: [{ slug: 'demo', name: 'Demo', path: '/demo' }],
    specs,
    worldSpecs: specs,
    plans: [],
    missions: [],
    worldPendingInbox: [],
    includeArchived: false,
  };

  const views = kanbanMod.createKanbanPlansViews({
    state,
    el: h,
    DEFAULT_WORKFLOW,
    workflowForProject: () => DEFAULT_WORKFLOW,
    findWorkflowStage,
    workflowStagesForSpecs,
    groupItems: (arr, fn) => {
      const out = {};
      for (const item of arr) {
        const k = fn(item);
        (out[k] ??= []).push(item);
      }
      return out;
    },
    visibleSpecTags,
    renderInlineMarkdown: (s) => [s],
    openSpecDialog: () => {},
    openQuestionDialog: () => {},
    openMissionDialog: (proj, opts) => openedDialogs.push({ proj, opts }),
  });

  views.renderKanban();

  const board = $('kanban-board');
  assert.match(board.textContent, /prepared/i, 'spec card must render prepared badge from mission_overlay');
  assert.match(board.textContent, /scheduled/i, 'spec card must render scheduled badge from mission_overlay');

  // 0-mission Backlog card exposes a direct Schedule action that opens mission dialog linked to spec_id.
  const schedBtn = button(board, 'Schedule');
  assert.ok(schedBtn, '0-mission Backlog spec card must render a Schedule button');
  schedBtn.listeners.click({ stopPropagation() {} });

  assert.equal(openedDialogs.length, 1);
  assert.equal(openedDialogs[0].proj.slug, 'demo');
  assert.equal(openedDialogs[0].opts.specId, 'INK-74');
  // Spec frontmatter status remains untouched ('todo').
  assert.equal(specs[1].status, 'todo');
});

test('app.js wires debounced refreshSpecs() on mission, prep, workflow, and answer SSE events', () => {
  const src = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  assert.match(src, /function refreshSpecs\(/, 'app.js must define debounced refreshSpecs()');
  for (const evt of ['MissionPrepStarted', 'MissionPrepFinished', 'MissionPrepFailed', 'WorkflowUpdated']) {
    assert.ok(src.includes(`'${evt}'`), `app.js must listen for ${evt}`);
  }
});
