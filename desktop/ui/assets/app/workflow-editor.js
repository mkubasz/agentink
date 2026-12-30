/* Workflow & Spec-Flow Studio modal: visual stage/level builder, raw
   .agentink/workflow.json editor, .agentink/spec-flow.yaml content editor,
   non-destructive skill sync, and external agent transformation prompt builder. */

import { setChildren } from '/assets/core/dom.js';

const ROLE_OPTIONS = ['backlog', 'analysis', 'research', 'architecture', 'development', 'qa', 'done', 'custom'];
const LEVEL_OPTIONS = ['', 'light', 'medium', 'high'];
const EFFORT_OPTIONS = ['', 'none', 'low', 'medium', 'high', 'xhigh', 'max'];
const CRITIC_OPTIONS = ['', 'none', 'balanced', 'hard'];

function tx(en, pl) {
  return document.documentElement.lang === 'pl' ? pl : en;
}

function deepClone(obj) {
  return JSON.parse(JSON.stringify(obj));
}

function defaultEditableWorkflow() {
  return {
    id: 'spec-flow',
    label: 'Spec Flow',
    description: 'Declarative project workflow.',
    default_level: 'medium',
    content_file: '.agentink/spec-flow.yaml',
    stages: [
      { id: 'backlog', label: 'Backlog', allowed_statuses: ['todo'], default_status: 'todo', role: 'backlog' },
      { id: 'analyst', label: 'Analyst', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'analysis', actor: 'analyst', default_level: 'medium', model: 'sonnet', effort: 'medium', critic: 'none' },
      { id: 'researcher', label: 'Researcher', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'research', actor: 'researcher', default_level: 'medium', model: 'sonnet', effort: 'medium', critic: 'none' },
      { id: 'architect', label: 'Architect', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'architecture', actor: 'architect', default_level: 'high', model: 'opus', effort: 'high', critic: 'hard' },
      { id: 'developer', label: 'Developer', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'development', actor: 'developer', default_level: 'high', model: 'opus', effort: 'high', critic: 'balanced' },
      { id: 'qa', label: 'QA', allowed_statuses: ['doing', 'blocked'], default_status: 'doing', role: 'qa', actor: 'qa', default_level: 'medium', model: 'opus', effort: 'medium', critic: 'none' },
      { id: 'done', label: 'Done', allowed_statuses: ['done'], default_status: 'done', terminal: true, role: 'done' },
    ],
  };
}

const MODEL_MATRIX_LEVELS = ['light', 'medium', 'high'];

function formatYAMLScalarValue(val) {
  const s = String(val ?? '').trim();
  if (!s) return '""';
  const lower = s.toLowerCase();
  if (['true', 'false', 'null', 'yes', 'no', '~'].includes(lower) || /[:#[\]{}"'|>!&*?%\n\r\t]/.test(s) || /^[-@`]/.test(s)) {
    return JSON.stringify(s);
  }
  return s;
}

function appendYAMLBlock(lines, indent, key, val) {
  const cleaned = String(val ?? '').replace(/\r\n/g, '\n').replace(/\n+$/, '');
  if (!cleaned) return;
  if (cleaned.includes('\n') || cleaned.length > 100) {
    lines.push(`${indent}${key}: |`);
    for (const part of cleaned.split('\n')) {
      lines.push(part === '' ? '' : `${indent}  ${part}`);
    }
    return;
  }
  lines.push(`${indent}${key}: ${formatYAMLScalarValue(cleaned)}`);
}

function appendYAMLModelMatrix(lines, indent, matrix) {
  if (!matrix || typeof matrix !== 'object') return;
  const levels = MODEL_MATRIX_LEVELS.filter((lv) => {
    const t = matrix[lv];
    return t && (String(t.model || '').trim() || String(t.effort || '').trim());
  });
  if (levels.length === 0) return;
  lines.push(`${indent}model_matrix:`);
  for (const lv of levels) {
    const tier = matrix[lv];
    lines.push(`${indent}  ${lv}:`);
    if (String(tier.model || '').trim()) {
      lines.push(`${indent}    model: ${formatYAMLScalarValue(tier.model)}`);
    }
    if (String(tier.effort || '').trim()) {
      lines.push(`${indent}    effort: ${formatYAMLScalarValue(tier.effort)}`);
    }
  }
}

function buildYAMLScaffold(wf, content = null) {
  const stageContentById = new Map();
  for (const sc of content?.stages || []) {
    if (sc?.id) stageContentById.set(sc.id, sc);
  }

  const lines = [
    `version: ${content?.version > 0 ? content.version : 1}`,
    `id: ${wf.id || 'custom-flow'}`,
    `name: ${JSON.stringify(content?.name || wf.label || wf.id || 'Custom Flow')}`,
  ];
  const desc = content?.description || wf.description;
  if (desc) {
    appendYAMLBlock(lines, '', 'description', desc);
  }
  const overview = content?.overview || `Declarative workflow for ${wf.label || wf.id || 'this project'}.\nRoute owner decisions through \`agentink-cli ask --round-id <id>\`.`;
  appendYAMLBlock(lines, '', 'overview', overview);

  const rules = Array.isArray(content?.rules) && content.rules.length > 0
    ? content.rules
    : [
        'Ask clarifying/decision questions via agentink-cli ask --round-id <id> (recommended first).',
        'Record observed command outputs before moving cards to terminal stages.',
      ];
  lines.push('rules:');
  for (const r of rules) {
    if (String(r || '').trim()) lines.push(`  - ${formatYAMLScalarValue(r)}`);
  }

  if (Array.isArray(content?.practices) && content.practices.length > 0) {
    lines.push('practices:');
    for (const p of content.practices) {
      if (String(p || '').trim()) lines.push(`  - ${formatYAMLScalarValue(p)}`);
    }
  }

  lines.push('stages:');
  for (const st of wf.stages || []) {
    const sc = stageContentById.get(st.id) || {};
    lines.push(`  - id: ${st.id}`);
    lines.push(`    title: ${JSON.stringify(sc.title || st.label || st.id)}`);
    if (sc.description || st.description) {
      appendYAMLBlock(lines, '    ', 'description', sc.description || st.description);
    }
    const hint = sc.prompt || st.prompt_hint || `Execute stage ${st.label || st.id} with cited evidence (path:line).`;
    appendYAMLBlock(lines, '    ', 'prompt', hint);
    if (sc.session_instructions) {
      appendYAMLBlock(lines, '    ', 'session_instructions', sc.session_instructions);
    }
    if (sc.clarify_guidance) {
      appendYAMLBlock(lines, '    ', 'clarify_guidance', sc.clarify_guidance);
    }
    if (sc.critic_guidance) {
      appendYAMLBlock(lines, '    ', 'critic_guidance', sc.critic_guidance);
    }
    if (Array.isArray(sc.deliverables) && sc.deliverables.length > 0) {
      lines.push('    deliverables:');
      for (const d of sc.deliverables) {
        if (String(d || '').trim()) lines.push(`      - ${formatYAMLScalarValue(d)}`);
      }
    }
    if (sc.model_matrix) {
      appendYAMLModelMatrix(lines, '    ', sc.model_matrix);
    }
  }
  return `${lines.join('\n')}\n`;
}

function mergePresetWithProjectRules(currentWorkflow, presetDefinition) {
  const next = deepClone(presetDefinition);
  if (currentWorkflow?.checks && !next.checks) {
    next.checks = deepClone(currentWorkflow.checks);
  }

  const prevTransitions = Array.isArray(currentWorkflow?.transitions) ? currentWorkflow.transitions : [];
  if (prevTransitions.length > 0) {
    const validStageIds = new Set((next.stages || []).map((st) => st.id));
    const keptPrev = prevTransitions.filter(
      (tr) => tr && (tr.from === '*' || validStageIds.has(tr.from)) && validStageIds.has(tr.to),
    );
    if (keptPrev.length > 0) {
      const merged = [];
      const seen = new Set();
      for (const tr of keptPrev) {
        const key = `${tr.from}->${tr.to}`;
        if (!seen.has(key)) {
          seen.add(key);
          merged.push(deepClone(tr));
        }
      }
      for (const tr of next.transitions || []) {
        const key = `${tr.from}->${tr.to}`;
        if (!seen.has(key)) {
          seen.add(key);
          merged.push(deepClone(tr));
        }
      }
      next.transitions = merged;
    }
  }

  return next;
}

export function createWorkflowEditorController(ctx) {
  const {
    state,
    el,
    apiFetch,
    showBanner,
    refreshAll,
    openMissionDialog,
  } = ctx;

  const editor = {
    projectSlug: '',
    tab: 'stages', // 'stages' | 'json' | 'yaml' | 'transform'
    presets: [],
    selectedPresetId: '',
    workflow: defaultEditableWorkflow(),
    rawJSON: '',
    content: null,
    contentYAML: '',
    hasCustomContent: false,
    contentYAMLDirty: false,
    jsonError: '',
    statusMsg: '',
    statusKind: 'info',
    transformAgent: 'claude',
    transformNotes: '',
    transformPrompt: '',
    busy: false,
  };

  let backdropFallbackWired = false;

  function getDialog() {
    const dlg = document.getElementById('workflow-studio-dialog');
    const supportsClosedBy = typeof HTMLDialogElement !== 'undefined' && 'closedBy' in HTMLDialogElement.prototype;
    if (dlg && !backdropFallbackWired && !supportsClosedBy) {
      backdropFallbackWired = true;
      dlg.addEventListener('click', (event) => {
        if (event.target !== dlg) return;
        const rect = dlg.getBoundingClientRect();
        const inside =
          rect.top <= event.clientY &&
          event.clientY <= rect.top + rect.height &&
          rect.left <= event.clientX &&
          event.clientX <= rect.left + rect.width;
        if (!inside) dlg.close();
      });
    }
    return dlg;
  }

  function syncRawFromWorkflow() {
    editor.rawJSON = `${JSON.stringify(editor.workflow, null, 2)}\n`;
    editor.jsonError = '';
  }

  function parseRawIntoWorkflow() {
    try {
      const parsed = JSON.parse(editor.rawJSON);
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        editor.jsonError = 'Workflow JSON must be an object with "id" and "stages".';
        return false;
      }
      if (!Array.isArray(parsed.stages) || parsed.stages.length === 0) {
        editor.jsonError = 'Workflow JSON requires a non-empty "stages" array.';
        return false;
      }
      editor.workflow = parsed;
      editor.jsonError = '';
      return true;
    } catch (err) {
      editor.jsonError = `Invalid JSON: ${err.message}`;
      return false;
    }
  }

  async function loadPresets() {
    try {
      const res = await apiFetch('/v1/workflow-presets');
      editor.presets = Array.isArray(res?.presets) ? res.presets : [];
      state.workflowPresets = editor.presets;
    } catch {
      editor.presets = state.workflowPresets || [];
    }
  }

  async function loadProjectBundle(slug) {
    editor.projectSlug = slug || '';
    if (slug) {
      try {
        const res = await apiFetch(`/v1/projects/${encodeURIComponent(slug)}/workflow`);
        if (res?.definition?.stages?.length) {
          editor.workflow = deepClone(res.definition);
          syncRawFromWorkflow();
        }
        editor.hasCustomContent = Boolean(res?.has_custom_content);
        editor.contentYAMLDirty = false;
        editor.content = editor.hasCustomContent && res?.content ? deepClone(res.content) : null;
        editor.contentYAML = editor.hasCustomContent ? (res?.content_yaml || '') : '';
        editor.statusMsg = res?.error
          ? `Loaded with warning: ${res.error}`
          : res?.source === 'file'
            ? `Loaded project workflow from .agentink/workflow.json${res.has_custom_content ? ' + .agentink/spec-flow.yaml' : ''}.`
            : 'Using default Spec Flow (not yet customized on disk).';
        editor.statusKind = res?.error ? 'error' : 'info';
        return;
      } catch (err) {
        editor.statusMsg = `Could not load project workflow: ${err.message}`;
        editor.statusKind = 'error';
      }
    }
    const preset = editor.presets[0];
    if (preset) {
      editor.workflow = deepClone(preset.definition);
      editor.content = preset.content ? deepClone(preset.content) : null;
      editor.contentYAML = preset.content_yaml || buildYAMLScaffold(editor.workflow, editor.content);
      editor.hasCustomContent = false;
      editor.contentYAMLDirty = false;
      syncRawFromWorkflow();
    }
  }

  async function openWorkflowStudio(opts = {}) {
    const dlg = getDialog();
    if (!dlg) return;
    editor.tab = opts.tab || 'stages';
    editor.statusMsg = '';
    editor.statusKind = 'info';
    editor.transformPrompt = '';
    editor.projectSlug = opts.projectSlug ?? state.project ?? state.projects?.[0]?.slug ?? '';

    render();
    if (!dlg.open) dlg.showModal();

    await loadPresets();
    if (opts.presetId) {
      const found = editor.presets.find((p) => p.id === opts.presetId);
      if (found) {
        editor.selectedPresetId = found.id;
        editor.workflow = deepClone(found.definition);
        editor.content = found.content ? deepClone(found.content) : null;
        editor.contentYAML = found.content_yaml || buildYAMLScaffold(editor.workflow, editor.content);
        editor.hasCustomContent = false;
        editor.contentYAMLDirty = Boolean(found.content_yaml);
        syncRawFromWorkflow();
        editor.statusMsg = `Loaded preset "${found.label}".`;
      } else {
        await loadProjectBundle(editor.projectSlug);
      }
    } else {
      await loadProjectBundle(editor.projectSlug);
    }
    render();
  }

  async function applySelectedPreset(presetId) {
    const found = editor.presets.find((p) => p.id === presetId);
    if (!found) return;
    editor.selectedPresetId = found.id;
    editor.workflow = mergePresetWithProjectRules(editor.workflow, found.definition);
    if (found.content) {
      editor.content = deepClone(found.content);
    }
    if (editor.hasCustomContent || editor.contentYAMLDirty) {
      editor.contentYAML = found.content_yaml || buildYAMLScaffold(editor.workflow, editor.content);
    }
    syncRawFromWorkflow();
    editor.statusMsg = `Applied preset "${found.label}" to draft (click Save to Project or Save Preset to persist).`;
    editor.statusKind = 'info';
    render();
  }

  async function saveToProject() {
    if (!editor.projectSlug) {
      editor.statusMsg = 'Select a registered project first, or save as a Global Preset.';
      editor.statusKind = 'error';
      render();
      return;
    }
    if (editor.tab === 'json' && !parseRawIntoWorkflow()) {
      render();
      return;
    }
    const contentYAMLToSend = editor.hasCustomContent || editor.contentYAMLDirty ? editor.contentYAML : '';
    editor.busy = true;
    render();
    try {
      const saved = await apiFetch(`/v1/projects/${encodeURIComponent(editor.projectSlug)}/workflow`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          definition: editor.workflow,
          content_yaml: contentYAMLToSend,
        }),
      });
      if (saved?.definition) {
        editor.workflow = deepClone(saved.definition);
        syncRawFromWorkflow();
      }
      editor.hasCustomContent = Boolean(saved?.has_custom_content);
      editor.contentYAMLDirty = false;
      editor.content = editor.hasCustomContent && saved?.content ? deepClone(saved.content) : null;
      editor.contentYAML = editor.hasCustomContent ? (saved?.content_yaml || '') : '';
      editor.statusMsg = editor.hasCustomContent
        ? `Saved .agentink/workflow.json & .agentink/spec-flow.yaml for ${editor.projectSlug}. Quest Board refreshed.`
        : `Saved .agentink/workflow.json for ${editor.projectSlug}. Quest Board refreshed.`;
      editor.statusKind = 'info';
      showBanner(`Saved custom workflow "${editor.workflow.label || editor.workflow.id}" for ${editor.projectSlug}.`);
      await refreshAll();
    } catch (err) {
      editor.statusMsg = `Save failed: ${err.message}`;
      editor.statusKind = 'error';
    } finally {
      editor.busy = false;
      render();
    }
  }

  async function saveAsGlobalPreset() {
    if (editor.tab === 'json' && !parseRawIntoWorkflow()) {
      render();
      return;
    }
    const id = String(editor.workflow.id || '').trim().toLowerCase();
    if (!id) {
      editor.statusMsg = 'Workflow id is required before saving as a preset.';
      editor.statusKind = 'error';
      render();
      return;
    }
    editor.busy = true;
    render();
    try {
      const saved = await apiFetch(`/v1/workflow-presets/${encodeURIComponent(id)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          definition: editor.workflow,
          content_yaml: editor.contentYAML,
        }),
      });
      await loadPresets();
      editor.selectedPresetId = saved.id;
      editor.statusMsg = `Saved global preset "${saved.label || saved.id}" in <data>/workflows/${saved.id}/ (available in Profiles & Garrison).`;
      editor.statusKind = 'info';
      showBanner(`Saved global workflow preset "${saved.id}".`);
    } catch (err) {
      editor.statusMsg = `Preset save failed: ${err.message}`;
      editor.statusKind = 'error';
    } finally {
      editor.busy = false;
      render();
    }
  }

  async function syncProjectSkills() {
    if (!editor.projectSlug) {
      editor.statusMsg = 'Select a registered project to sync agent skills.';
      editor.statusKind = 'error';
      render();
      return;
    }
    editor.busy = true;
    render();
    try {
      const res = await apiFetch(`/v1/projects/${encodeURIComponent(editor.projectSlug)}/workflow/sync-skills`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      });
      editor.statusMsg = `Synced ${res.files_synced} skill file(s) from ${res.source} into [${(res.targets || []).join(', ')}] (non-destructive).`;
      editor.statusKind = 'info';
      showBanner(`Synced custom workflow skills (${res.source}) for ${editor.projectSlug}.`);
    } catch (err) {
      editor.statusMsg = `Skill sync failed: ${err.message}`;
      editor.statusKind = 'error';
    } finally {
      editor.busy = false;
      render();
    }
  }

  async function syncVillageToWorkflow() {
    if (!editor.projectSlug) {
      editor.statusMsg = 'Select a registered project to sync its Village.';
      editor.statusKind = 'error';
      render();
      return;
    }
    editor.busy = true;
    render();
    try {
      await apiFetch(`/v1/projects/${encodeURIComponent(editor.projectSlug)}/village/generate`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sync_workflow: true }),
      });
      editor.statusMsg = `Reshaped ${editor.projectSlug} Village buildings to match workflow "${editor.workflow.id}".`;
      editor.statusKind = 'info';
      showBanner(`Synced ${editor.projectSlug} Village to workflow "${editor.workflow.label || editor.workflow.id}".`);
      await refreshAll();
    } catch (err) {
      editor.statusMsg = `Village sync failed: ${err.message}`;
      editor.statusKind = 'error';
    } finally {
      editor.busy = false;
      render();
    }
  }

  async function generateTransformPrompt() {
    if (editor.tab === 'json') parseRawIntoWorkflow();
    editor.busy = true;
    render();
    try {
      const res = await apiFetch('/v1/workflows/transform-prompt', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          target_agent: editor.transformAgent,
          project: editor.projectSlug,
          existing_spec: editor.transformNotes,
          workflow: editor.workflow,
          content_yaml: editor.contentYAML,
        }),
      });
      editor.transformPrompt = res?.prompt || '';
      editor.statusMsg = `Generated transformation prompt for ${res?.target_agent || editor.transformAgent}.`;
      editor.statusKind = 'info';
    } catch (err) {
      editor.statusMsg = `Prompt generation failed: ${err.message}`;
      editor.statusKind = 'error';
    } finally {
      editor.busy = false;
      render();
    }
  }

  function renderTopBar() {
    const projectSel = el(
      'select',
      {
        id: 'wf-studio-project',
        class: 'select-compact',
        'aria-label': 'Target project',
        onChange: async (e) => {
          await loadProjectBundle(e.target.value);
          render();
        },
      },
      el('option', { value: '', selected: !editor.projectSlug }, 'Global preset only (no project)'),
      ...(state.projects || []).map((p) =>
        el('option', { value: p.slug, selected: p.slug === editor.projectSlug }, `${p.name} (${p.slug})`),
      ),
    );

    const presetSel = el(
      'select',
      {
        id: 'wf-studio-preset',
        class: 'select-compact',
        'aria-label': 'Workflow preset template',
        onChange: (e) => {
          editor.selectedPresetId = e.target.value;
        },
      },
      el('option', { value: '' }, 'Load preset template…'),
      ...editor.presets.map((p) =>
        el(
          'option',
          { value: p.id, selected: p.id === editor.selectedPresetId },
          `${p.label || p.id} (${p.definition?.stages?.length || 0} stages${p.builtin ? '' : ' · custom'})`,
        ),
      ),
    );

    const loadPresetBtn = el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        onClick: () => {
          const val = presetSel.value;
          if (val) void applySelectedPreset(val);
        },
      },
      'Apply Preset',
    );

    const tabs = [
      { id: 'stages', label: tx('Stages & Levels', 'Etapy i poziomy') },
      { id: 'json', label: tx('Workflow JSON', 'JSON Workflow') },
      { id: 'yaml', label: tx('Content YAML', 'Treść YAML') },
      { id: 'transform', label: tx('Agent Transform', 'Transformacja agenta') },
    ];

    const tabBar = el(
      'div',
      { class: 'segmented wf-studio-tabs', role: 'tablist', 'aria-label': 'Workflow Studio tabs' },
      ...tabs.map((t) =>
        el(
          'button',
          {
            type: 'button',
            role: 'tab',
            class: `seg-btn${editor.tab === t.id ? ' is-active' : ''}`,
            'aria-selected': String(editor.tab === t.id),
            onClick: () => {
              if (editor.tab === 'json' && t.id !== 'json') {
                parseRawIntoWorkflow();
              } else if (t.id === 'json') {
                syncRawFromWorkflow();
              }
              editor.tab = t.id;
              render();
            },
          },
          t.label,
        ),
      ),
    );

    return el(
      'div',
      { class: 'wf-studio-toolbar' },
      el('div', { class: 'wf-studio-toolbar-row' }, projectSel, presetSel, loadPresetBtn),
      tabBar,
    );
  }

  function renderStagesTab() {
    const wf = editor.workflow;
    const stages = Array.isArray(wf.stages) ? wf.stages : [];

    const metaGrid = el(
      'div',
      { class: 'mission-grid' },
      el(
        'div',
        { class: 'mission-field' },
        el('label', { for: 'wf-id-input', class: 'field-label' }, 'Workflow ID'),
        el('input', {
          id: 'wf-id-input',
          type: 'text',
          class: 'text-input',
          value: wf.id || '',
          placeholder: 'e.g. spec-flow-lean',
          onInput: (e) => {
            wf.id = e.target.value.trim().toLowerCase();
            syncRawFromWorkflow();
          },
        }),
      ),
      el(
        'div',
        { class: 'mission-field' },
        el('label', { for: 'wf-label-input', class: 'field-label' }, 'Display Label'),
        el('input', {
          id: 'wf-label-input',
          type: 'text',
          class: 'text-input',
          value: wf.label || '',
          placeholder: 'e.g. Spec Flow Lean',
          onInput: (e) => {
            wf.label = e.target.value;
            syncRawFromWorkflow();
          },
        }),
      ),
      el(
        'div',
        { class: 'mission-field' },
        el('label', { for: 'wf-level-select', class: 'field-label' }, 'Default Ceremony Level'),
        el(
          'select',
          {
            id: 'wf-level-select',
            class: 'select-compact',
            onChange: (e) => {
              wf.default_level = e.target.value || undefined;
              syncRawFromWorkflow();
            },
          },
          ...LEVEL_OPTIONS.map((lv) =>
            el('option', { value: lv, selected: (wf.default_level || '') === lv }, lv || '— inherit —'),
          ),
        ),
      ),
      el(
        'div',
        { class: 'mission-field' },
        el('label', { for: 'wf-desc-input', class: 'field-label' }, 'Description'),
        el('input', {
          id: 'wf-desc-input',
          type: 'text',
          class: 'text-input',
          value: wf.description || '',
          placeholder: 'What this workflow optimizes for…',
          onInput: (e) => {
            wf.description = e.target.value;
            syncRawFromWorkflow();
          },
        }),
      ),
    );

    const stageRows = stages.map((st, idx) =>
      el(
        'div',
        { class: 'wf-stage-row' },
        el(
          'div',
          { class: 'wf-stage-row-head' },
          el('strong', { class: 'mono-meta' }, `#${idx + 1}`),
          el('input', {
            type: 'text',
            class: 'text-input wf-stage-id',
            value: st.id || '',
            placeholder: 'stage-id',
            'aria-label': `Stage ${idx + 1} ID`,
            onInput: (e) => {
              st.id = e.target.value.trim().toLowerCase();
              syncRawFromWorkflow();
            },
          }),
          el('input', {
            type: 'text',
            class: 'text-input wf-stage-label',
            value: st.label || '',
            placeholder: 'Stage Label',
            'aria-label': `Stage ${idx + 1} label`,
            onInput: (e) => {
              st.label = e.target.value;
              syncRawFromWorkflow();
            },
          }),
          el(
            'select',
            {
              class: 'select-compact',
              'aria-label': `Stage ${idx + 1} role`,
              onChange: (e) => {
                st.role = e.target.value;
                if (st.role === 'done') {
                  st.terminal = true;
                  st.allowed_statuses = ['done'];
                  st.default_status = 'done';
                } else if (st.role === 'backlog' && !st.terminal) {
                  st.allowed_statuses = ['todo'];
                  st.default_status = 'todo';
                }
                syncRawFromWorkflow();
                render();
              },
            },
            ...ROLE_OPTIONS.map((r) => el('option', { value: r, selected: (st.role || 'custom') === r }, r)),
          ),
          el(
            'label',
            { class: 'checkbox-inline' },
            el('input', {
              type: 'checkbox',
              checked: Boolean(st.terminal),
              onChange: (e) => {
                st.terminal = e.target.checked;
                if (st.terminal) {
                  st.allowed_statuses = ['done'];
                  st.default_status = 'done';
                } else if (st.role === 'backlog') {
                  st.allowed_statuses = ['todo'];
                  st.default_status = 'todo';
                } else {
                  st.allowed_statuses = ['doing', 'blocked'];
                  st.default_status = 'doing';
                }
                syncRawFromWorkflow();
                render();
              },
            }),
            el('span', {}, tx('Terminal', 'Końcowy')),
          ),
          el(
            'div',
            { class: 'wf-stage-move-btns' },
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: idx === 0,
                title: 'Move stage up',
                onClick: () => {
                  [stages[idx - 1], stages[idx]] = [stages[idx], stages[idx - 1]];
                  syncRawFromWorkflow();
                  render();
                },
              },
              '↑',
            ),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: idx === stages.length - 1,
                title: 'Move stage down',
                onClick: () => {
                  [stages[idx + 1], stages[idx]] = [stages[idx], stages[idx + 1]];
                  syncRawFromWorkflow();
                  render();
                },
              },
              '↓',
            ),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: stages.length <= 1,
                title: 'Remove stage',
                onClick: () => {
                  stages.splice(idx, 1);
                  syncRawFromWorkflow();
                  render();
                },
              },
              '✕',
            ),
          ),
        ),
        el(
          'div',
          { class: 'wf-stage-row-meta' },
          el(
            'select',
            {
              class: 'select-compact',
              'aria-label': `Stage ${idx + 1} level`,
              onChange: (e) => {
                st.default_level = e.target.value || undefined;
                syncRawFromWorkflow();
              },
            },
            ...LEVEL_OPTIONS.map((lv) =>
              el('option', { value: lv, selected: (st.default_level || '') === lv }, lv ? `level: ${lv}` : 'level: auto'),
            ),
          ),
          el('input', {
            type: 'text',
            class: 'text-input wf-stage-model',
            value: st.model || '',
            placeholder: 'model (e.g. sonnet, opus, carbon-medium)',
            'aria-label': `Stage ${idx + 1} recommended model`,
            onInput: (e) => {
              st.model = e.target.value.trim() || undefined;
              syncRawFromWorkflow();
            },
          }),
          el(
            'select',
            {
              class: 'select-compact',
              'aria-label': `Stage ${idx + 1} effort`,
              onChange: (e) => {
                st.effort = e.target.value || undefined;
                syncRawFromWorkflow();
              },
            },
            ...EFFORT_OPTIONS.map((ef) =>
              el('option', { value: ef, selected: (st.effort || '') === ef }, ef ? `effort: ${ef}` : 'effort: auto'),
            ),
          ),
          el(
            'select',
            {
              class: 'select-compact',
              'aria-label': `Stage ${idx + 1} critic`,
              onChange: (e) => {
                st.critic = e.target.value || undefined;
                syncRawFromWorkflow();
              },
            },
            ...CRITIC_OPTIONS.map((cr) =>
              el('option', { value: cr, selected: (st.critic || '') === cr }, cr ? `critic: ${cr}` : 'critic: auto'),
            ),
          ),
        ),
        el('input', {
          type: 'text',
          class: 'text-input wf-stage-hint',
          value: st.prompt_hint || '',
          placeholder: 'Stage instruction / prompt hint (injected into skills & mission brief)…',
          'aria-label': `Stage ${idx + 1} prompt hint`,
          onInput: (e) => {
            st.prompt_hint = e.target.value.trim() || undefined;
            syncRawFromWorkflow();
          },
        }),
      ),
    );

    const addStageBtn = el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        onClick: () => {
          const n = stages.length + 1;
          stages.push({
            id: `stage-${n}`,
            label: `Stage ${n}`,
            allowed_statuses: ['doing', 'blocked'],
            default_status: 'doing',
            role: 'custom',
            default_level: 'medium',
            effort: 'medium',
          });
          syncRawFromWorkflow();
          render();
        },
      },
      '+ Add Stage',
    );

    const stagePreviewNodes = [];
    stages.forEach((st, idx) => {
      if (idx > 0) {
        stagePreviewNodes.push(el('span', { class: 'mono-meta', 'aria-hidden': 'true' }, '→'));
      }
      stagePreviewNodes.push(
        el(
          'span',
          { class: st.terminal ? 'pill pill-ok' : st.role === 'backlog' ? 'pill pill-muted' : 'pill pill-rec' },
          st.label || st.id || `#${idx + 1}`,
        ),
      );
    });

    const stagePreviewStrip = stages.length
      ? el(
          'div',
          {
            'aria-label': tx('Board columns preview', 'Podgląd kolumn tablicy'),
            style: {
              display: 'flex',
              flexWrap: 'wrap',
              alignItems: 'center',
              gap: '6px',
              padding: '8px 10px',
              border: '1px dashed var(--border)',
              borderRadius: 'var(--radius-sm)',
              background: 'var(--bg)',
            },
          },
          el('span', { class: 'mono-meta' }, tx('Columns:', 'Kolumny:')),
          ...stagePreviewNodes,
        )
      : null;

    return el(
      'div',
      { class: 'wf-studio-pane' },
      metaGrid,
      stagePreviewStrip,
      el('div', { class: 'wf-stages-header' }, el('h2', { class: 'section-heading' }, `${tx('Stages', 'Etapy')} (${stages.length})`), addStageBtn),
      el('div', { class: 'wf-stages-list' }, ...stageRows),
    );
  }

  function renderJSONTab() {
    const hasErr = Boolean(editor.jsonError);
    const errId = 'wf-json-error';
    const area = el('textarea', {
      id: 'wf-json-editor',
      class: 'text-area wf-code-editor',
      rows: '18',
      spellcheck: 'false',
      'aria-label': 'Workflow JSON definition',
      'aria-invalid': hasErr ? 'true' : 'false',
      ...(hasErr ? { 'aria-describedby': errId } : {}),
      onInput: (e) => {
        editor.rawJSON = e.target.value;
      },
      onBlur: () => {
        parseRawIntoWorkflow();
        render();
      },
    });
    area.value = editor.rawJSON || `${JSON.stringify(editor.workflow, null, 2)}\n`;

    return el(
      'div',
      { class: 'wf-studio-pane' },
      el(
        'div',
        { class: 'wf-stages-header' },
        el('span', { class: 'mono-meta' }, '.agentink/workflow.json — validated by contracts/workflow.schema.json'),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              if (parseRawIntoWorkflow()) {
                syncRawFromWorkflow();
              }
              render();
            },
          },
          'Validate & Format',
        ),
      ),
      area,
      hasErr ? el('p', { id: errId, class: 'form-error', role: 'alert' }, editor.jsonError) : null,
    );
  }

  function renderYAMLTab() {
    const area = el('textarea', {
      id: 'wf-yaml-editor',
      class: 'text-area wf-code-editor',
      rows: '18',
      spellcheck: 'false',
      'aria-label': 'Spec-Flow YAML content',
      'aria-invalid': 'false',
      onInput: (e) => {
        editor.contentYAML = e.target.value;
        editor.contentYAMLDirty = true;
      },
    });
    area.value = editor.contentYAML || buildYAMLScaffold(editor.workflow, editor.content);

    return el(
      'div',
      { class: 'wf-studio-pane' },
      el(
        'div',
        { class: 'wf-stages-header' },
        el('span', { class: 'mono-meta' }, '.agentink/spec-flow.yaml — editable descriptions, rules, practices, and multi-line actor prompts'),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              editor.contentYAML = buildYAMLScaffold(editor.workflow, editor.content);
              editor.contentYAMLDirty = true;
              editor.statusMsg = 'Rebuilt YAML scaffold from current stages.';
              editor.statusKind = 'info';
              render();
            },
          },
          'Generate YAML from Stages',
        ),
      ),
      area,
    );
  }

  function renderTransformTab() {
    const agentSel = el(
      'select',
      {
        id: 'wf-transform-agent',
        class: 'select-compact',
        onChange: (e) => {
          editor.transformAgent = e.target.value;
        },
      },
      el('option', { value: 'claude', selected: editor.transformAgent === 'claude' }, 'Claude Code'),
      el('option', { value: 'agy', selected: editor.transformAgent === 'agy' }, 'Antigravity CLI (agy)'),
      el('option', { value: 'codex', selected: editor.transformAgent === 'codex' }, 'Codex CLI'),
    );

    const notesArea = el('textarea', {
      id: 'wf-transform-notes',
      class: 'text-area',
      rows: '4',
      placeholder: 'Optional: paste your current spec rules, stage names, or link to existing workflow docs so the agent converts them to AgentInk format…',
      onInput: (e) => {
        editor.transformNotes = e.target.value;
      },
    });
    notesArea.value = editor.transformNotes;

    const promptArea = el('textarea', {
      id: 'wf-transform-output',
      class: 'text-area wf-code-editor',
      rows: '12',
      readonly: true,
      placeholder: 'Click "Generate Transform Prompt" to create a ready-to-paste instruction for your coding agent.',
    });
    promptArea.value = editor.transformPrompt;

    return el(
      'div',
      { class: 'wf-studio-pane' },
      el(
        'p',
        { class: 'mono-meta' },
        'Generate a structured prompt you can hand to Claude Code, Antigravity CLI, or Codex so it transforms your existing specs/workflow into AgentInk (.agentink/workflow.json + .agentink/spec-flow.yaml).',
      ),
      el(
        'div',
        { class: 'wf-studio-toolbar-row' },
        el('label', { for: 'wf-transform-agent', class: 'field-label' }, 'Target Agent'),
        agentSel,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            disabled: editor.busy,
            onClick: () => void generateTransformPrompt(),
          },
          'Generate Transform Prompt',
        ),
      ),
      notesArea,
      promptArea,
      editor.transformPrompt
        ? el(
            'div',
            { class: 'wf-studio-toolbar-row' },
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: async () => {
                  try {
                    await navigator.clipboard.writeText(editor.transformPrompt);
                    showBanner('Copied workflow transform prompt to clipboard.');
                  } catch {
                    showBanner('Select and copy the prompt text from the box above.');
                  }
                },
              },
              'Copy Prompt',
            ),
            openMissionDialog
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-primary btn-xs',
                    onClick: () => {
                      const proj = (state.projects || []).find((p) => p.slug === editor.projectSlug) || null;
                      getDialog()?.close();
                      openMissionDialog(proj);
                      const mPrompt = document.getElementById('m-prompt');
                      if (mPrompt) {
                        mPrompt.value = editor.transformPrompt;
                        mPrompt.dispatchEvent(new Event('input'));
                      }
                    },
                  },
                  'Open in Garrison Dispatch',
                )
              : null,
          )
        : null,
    );
  }

  function render() {
    const body = document.getElementById('workflow-studio-body');
    if (!body) return;

    let pane;
    if (editor.tab === 'json') pane = renderJSONTab();
    else if (editor.tab === 'yaml') pane = renderYAMLTab();
    else if (editor.tab === 'transform') pane = renderTransformTab();
    else pane = renderStagesTab();

    const statusBar = editor.statusMsg
      ? el('p', { class: editor.statusKind === 'error' ? 'form-error' : 'mono-meta', role: 'status' }, editor.statusMsg)
      : null;

    const footer = el(
      'div',
      { class: 'sheet-footer wf-studio-footer' },
      el(
        'div',
        { class: 'wf-studio-footer-left' },
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            disabled: editor.busy || !editor.projectSlug,
            title: 'Non-destructively render and sync agent skills from this project workflow',
            onClick: () => void syncProjectSkills(),
          },
          'Sync Skills',
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            disabled: editor.busy || !editor.projectSlug,
            title: 'Generate a Village layout whose buildings match these workflow stages',
            onClick: () => void syncVillageToWorkflow(),
          },
          'Sync Village',
        ),
      ),
      el(
        'div',
        { class: 'wf-studio-footer-right' },
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            disabled: editor.busy,
            onClick: () => void saveAsGlobalPreset(),
          },
          'Save as Global Preset',
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            disabled: editor.busy || !editor.projectSlug,
            onClick: () => void saveToProject(),
          },
          'Save to Project',
        ),
      ),
    );

    setChildren(body, renderTopBar(), pane, statusBar, footer);
  }

  return {
    openWorkflowStudio,
    loadPresets,
  };
}
