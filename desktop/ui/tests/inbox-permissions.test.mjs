import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { all, button, el, installDocument } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const { permissionQuickActions } = await import('../assets/mission-timeline.js');
const { createInboxView } = await import('../assets/app/inbox.js');

const AGY_KEYS = [
  { key: '1', label: '1 · Yes, run', tone: 'primary', answers: true },
  { key: '2', label: '2 · Always (session)', tone: 'quiet', answers: true },
  { key: '3', label: '3 · Always (persist)', tone: 'quiet', answers: true },
  { key: '4', label: '4 · No, cancel', tone: 'danger', answers: true },
  { key: 'escape', label: 'Esc', tone: 'quiet', answers: true },
];

test('permissionQuickActions extracts queuedCount and lastKeySent from pending_permissions', () => {
  const spec = permissionQuickActions(AGY_KEYS, 'run_command', 'flow.sh && move_card Researcher', [
    { tool: 'run_command', tool_call_id: 'c2', last_key_sent: '1' },
    { tool: 'run_command', tool_call_id: 'c1' },
  ]);

  assert.equal(spec.queuedCount, 1);
  assert.equal(spec.lastKeySent, '1');
  assert.equal(spec.buttons.length, 5);
  assert.deepEqual(spec.buttons[0].payload, { key: '1' });
});

test('inbox waiting permission card shows queued pill, retry hint, and sends key payload on click', async (t) => {
  const byId = installDocument(t, 'pl');
  const sent = [];

  const mission = {
    mission_id: '01MAM6E73JDZVJKK8SM35K7FZC',
    project: 'unbrainrot-app',
    spec_id: 'UB-52',
    profile: 'agy',
    runtime_kind: 'rex',
    status: 'running',
    activity_state: 'awaiting_permission',
    activity_tool: 'run_command',
    activity_detail: '. .claude/skills/spec-flow/scripts/flow.sh && move_card Researcher',
    wait_keys: AGY_KEYS,
    pending_permissions: [
      {
        tool: 'run_command',
        detail: '. .claude/skills/spec-flow/scripts/flow.sh && move_card Researcher',
        tool_call_id: 'c2',
        last_key_sent: '1',
      },
      {
        tool: 'run_command',
        detail: 'ink spec move UB-52 researcher',
        tool_call_id: 'c1',
      },
    ],
  };

  const state = {
    view: 'inbox',
    project: '',
    inboxStatus: 'pending',
    groupBy: 'spec',
    hubStatus: { agent_launch_enabled: true },
    inbox: [],
    worldPendingInbox: [],
  };

  const view = createInboxView({
    state,
    el,
    apiFetch: async () => [],
    showBanner: () => {},
    refreshAll: async () => {},
    groupItems: () => ({}),
    renderInlineMarkdown: (s) => [s],
    waitingMissions: () => [mission],
    missionActivityLabel: () => 'needs permission: run_command',
    openQuestionDialog: () => {},
    focusMission: async () => {},
    sendMissionInput: async (id, payload) => {
      sent.push({ id, payload });
      return true;
    },
    openMissionTimeline: () => {},
    getMissionsController: () => null,
    switchView: () => {},
  });

  view.renderInbox();

  const root = byId('inbox-sections');
  const text = root.textContent;
  assert.match(text, /\+1 w kolejce/);
  assert.match(text, /Wysłano „1” · nadal czeka\?/);
  assert.match(text, /flow\.sh && move_card Researcher/);

  const yesBtn = button(root, '1 · Yes, run');
  assert.ok(yesBtn, 'expected 1 · Yes, run button in Inbox permission card');
  yesBtn.listeners.click?.();
  await new Promise((r) => setImmediate(r));

  assert.deepEqual(sent, [{ id: mission.mission_id, payload: { key: '1' } }]);

  const ctrlButtons = all(root, (n) => n.tagName === 'BUTTON' && n.textContent.includes('Always'));
  assert.equal(ctrlButtons.length, 2);
});

test('inbox waiting permission card hides quick replies and shows external-session hint for external runtime', (t) => {
  const byId = installDocument(t, 'en');
  const mission = {
    mission_id: '01MAM6E73JDZVJKK8SM35K7EXT',
    project: 'agentink',
    spec_id: 'INK-70',
    profile: 'claude',
    runtime_kind: 'external',
    status: 'running',
    activity_state: 'awaiting_permission',
    activity_tool: 'run_command',
    activity_detail: 'go test ./...',
    wait_keys: AGY_KEYS,
    pending_permissions: [{ tool: 'run_command', detail: 'go test ./...', tool_call_id: 'c-ext' }],
  };

  const state = {
    view: 'inbox',
    project: '',
    inboxStatus: 'pending',
    groupBy: 'spec',
    hubStatus: { agent_launch_enabled: true },
    inbox: [],
    worldPendingInbox: [],
  };

  const view = createInboxView({
    state,
    el,
    apiFetch: async () => [],
    showBanner: () => {},
    refreshAll: async () => {},
    groupItems: () => ({}),
    renderInlineMarkdown: (s) => [s],
    waitingMissions: () => [mission],
    missionActivityLabel: () => 'needs permission: run_command',
    openQuestionDialog: () => {},
    focusMission: async () => {},
    sendMissionInput: async () => true,
    openMissionTimeline: () => {},
    getMissionsController: () => null,
    switchView: () => {},
  });

  view.renderInbox();

  const root = byId('inbox-sections');
  assert.equal(button(root, '1 · Yes, run'), undefined, 'external runtime must not show quick-reply buttons');
  assert.match(root.textContent, /external terminal where this session is running/i);
  assert.doesNotMatch(root.textContent, /--enable-agent-launch/);

  assert.equal(all(root, (n) => n.tagName === 'TEXTAREA').length, 0, 'external runtime must not render inline reply form');
});
