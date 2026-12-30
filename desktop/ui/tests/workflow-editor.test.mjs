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

const { createWorkflowEditorController } = await import('../assets/app/workflow-editor.js');

function setupEditor(t, { projectBundle, presets }) {
  const byId = installDocument(t, 'en');
  byId('workflow-studio-dialog');
  byId('workflow-studio-body');

  const calls = [];
  const state = {
    project: 'agentink',
    projects: [{ slug: 'agentink', name: 'AgentInk' }],
    workflowPresets: [],
  };

  const ctrl = createWorkflowEditorController({
    state,
    el,
    showBanner: () => {},
    refreshAll: async () => {},
    apiFetch: async (url, opts = {}) => {
      const method = opts.method || 'GET';
      const body = opts.body ? JSON.parse(opts.body) : undefined;
      calls.push({ url, method, body });
      if (url === '/v1/workflow-presets') {
        return { presets };
      }
      if (url === '/v1/projects/agentink/workflow' && method === 'GET') {
        return projectBundle;
      }
      if (url === '/v1/projects/agentink/workflow' && method === 'PUT') {
        const hasYAML = Boolean(body.content_yaml && String(body.content_yaml).trim());
        return {
          project: 'agentink',
          definition: body.definition,
          source: 'file',
          content_yaml: hasYAML ? body.content_yaml : '',
          has_custom_content: hasYAML,
        };
      }
      throw new Error(`unexpected fetch ${method} ${url}`);
    },
  });

  return { ctrl, calls, byId };
}

test('applying a preset preserves existing project checks and valid transitions', async (t) => {
  const projectChecks = {
    gate_command: 'just gate',
    ignore: ['docs/'],
    owner_places: ['live Rex', 'paid'],
    exempt: ['INK-15'],
  };
  const projectTransitions = [
    { from: '*', to: 'developer', guards: ['require_accepted_plan'] },
    { from: '*', to: 'done', guards: ['require_current_checks'] },
  ];
  const projectBundle = {
    project: 'agentink',
    source: 'file',
    has_custom_content: false,
    content_yaml: '',
    definition: {
      id: 'spec-flow',
      label: 'Spec Flow',
      stages: [
        { id: 'backlog', label: 'Backlog', allowed_statuses: ['todo'], default_status: 'todo', role: 'backlog' },
        { id: 'developer', label: 'Developer', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'development' },
        { id: 'done', label: 'Done', allowed_statuses: ['done'], default_status: 'done', terminal: true, role: 'done' },
      ],
      transitions: projectTransitions,
      checks: projectChecks,
    },
  };
  const presets = [
    {
      id: 'spec-flow',
      label: 'Spec Flow (Optimized)',
      builtin: true,
      definition: {
        id: 'spec-flow',
        label: 'Spec Flow (Optimized)',
        stages: [
          { id: 'backlog', label: 'Backlog', allowed_statuses: ['todo'], default_status: 'todo', role: 'backlog' },
          { id: 'developer', label: 'Developer', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'development', model: 'opus', effort: 'high' },
          { id: 'done', label: 'Done', allowed_statuses: ['done'], default_status: 'done', terminal: true, role: 'done' },
        ],
      },
      content_yaml: 'version: 1\nid: spec-flow\n',
    },
  ];

  const { ctrl, calls, byId } = setupEditor(t, { projectBundle, presets });
  await ctrl.openWorkflowStudio({ projectSlug: 'agentink' });

  const body = byId('workflow-studio-body');
  const presetSel = all(body, (n) => n.attributes.id === 'wf-studio-preset')[0];
  assert.ok(presetSel, 'preset select rendered');
  presetSel.value = 'spec-flow';
  presetSel.listeners.change({ target: presetSel });

  const applyBtn = button(body, 'Apply Preset');
  assert.ok(applyBtn, 'Apply Preset button rendered');
  applyBtn.listeners.click();

  const saveBtn = button(body, 'Save to Project');
  assert.ok(saveBtn, 'Save to Project button rendered');
  await saveBtn.listeners.click();

  const put = calls.find((c) => c.method === 'PUT' && c.url === '/v1/projects/agentink/workflow');
  assert.ok(put, 'PUT workflow called');
  assert.deepEqual(put.body.definition.checks, projectChecks, 'checks must be preserved after preset apply');
  assert.deepEqual(put.body.definition.transitions, projectTransitions, 'transitions must be preserved after preset apply');
});

test('JSON-only save does not send synthesized content_yaml when has_custom_content is false', async (t) => {
  const projectBundle = {
    project: 'agentink',
    source: 'file',
    has_custom_content: false,
    content_yaml: 'version: 1\nid: spec-flow\noverview: synthesized default\n',
    definition: {
      id: 'spec-flow',
      label: 'Spec Flow',
      stages: [
        { id: 'backlog', label: 'Backlog', allowed_statuses: ['todo'], default_status: 'todo', role: 'backlog' },
        { id: 'done', label: 'Done', allowed_statuses: ['done'], default_status: 'done', terminal: true, role: 'done' },
      ],
    },
  };

  const { ctrl, calls, byId } = setupEditor(t, { projectBundle, presets: [] });
  await ctrl.openWorkflowStudio({ projectSlug: 'agentink' });

  const body = byId('workflow-studio-body');
  const saveBtn = button(body, 'Save to Project');
  await saveBtn.listeners.click();

  const put = calls.find((c) => c.method === 'PUT' && c.url === '/v1/projects/agentink/workflow');
  assert.ok(put, 'PUT workflow called');
  assert.equal(put.body.content_yaml, '', 'must not send synthesized content_yaml when has_custom_content is false');
});

test('round-trips session_instructions and model_matrix in YAML scaffold and custom content', async (t) => {
  const customYAML = [
    'version: 1',
    'id: spec-flow',
    'stages:',
    '  - id: developer',
    '    title: Developer',
    '    session_instructions: |',
    '      Before: open_note developer balanced "Developer"',
    '    model_matrix:',
    '      light:',
    '        model: sonnet',
    '        effort: high',
    '      high:',
    '        model: opus',
    '        effort: xhigh',
    '',
  ].join('\n');

  const projectBundle = {
    project: 'agentink',
    source: 'file',
    has_custom_content: true,
    content_yaml: customYAML,
    content: {
      version: 1,
      id: 'spec-flow',
      stages: [
        {
          id: 'developer',
          title: 'Developer',
          session_instructions: 'Before: open_note developer balanced "Developer"',
          model_matrix: {
            light: { model: 'sonnet', effort: 'high' },
            high: { model: 'opus', effort: 'xhigh' },
          },
        },
      ],
    },
    definition: {
      id: 'spec-flow',
      label: 'Spec Flow',
      stages: [
        { id: 'developer', label: 'Developer', allowed_statuses: ['doing'], default_status: 'doing', role: 'development' },
        { id: 'done', label: 'Done', allowed_statuses: ['done'], default_status: 'done', terminal: true, role: 'done' },
      ],
    },
  };

  const { ctrl, calls, byId } = setupEditor(t, { projectBundle, presets: [] });
  await ctrl.openWorkflowStudio({ projectSlug: 'agentink', tab: 'yaml' });

  const body = byId('workflow-studio-body');
  const genBtn = button(body, 'Generate YAML from Stages');
  assert.ok(genBtn, 'Generate YAML from Stages button rendered');
  genBtn.listeners.click();

  const saveBtn = button(body, 'Save to Project');
  await saveBtn.listeners.click();

  const put = calls.find((c) => c.method === 'PUT' && c.url === '/v1/projects/agentink/workflow');
  assert.ok(put, 'PUT workflow called');
  assert.match(put.body.content_yaml, /session_instructions:/, 'session_instructions preserved in generated YAML');
  assert.match(put.body.content_yaml, /open_note developer balanced/, 'session_instructions content preserved');
  assert.match(put.body.content_yaml, /model_matrix:/, 'model_matrix preserved in generated YAML');
  assert.match(put.body.content_yaml, /effort: xhigh/, 'model_matrix tier values preserved');
});
