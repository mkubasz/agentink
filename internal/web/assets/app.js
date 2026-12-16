import { attachComposerEnhancements } from '/assets/attachments.js';
import { createCodeReviewModal } from '/assets/code-review.js';
import { renderInlineMarkdown as renderInlineMarkdownShared, renderMarkdown as renderMarkdownShared } from '/assets/markdown.js';
import { createScoutController } from '/assets/scout.js';
import { bindImeSafeEnterSubmit, createMissionTimeline, isOwnerQuestionTool, permissionQuickActions } from '/assets/mission-timeline.js';
import { createMissionsController } from '/assets/missions.js';
import { createStewardController } from '/assets/steward.js';

const SVG_NS = 'http://www.w3.org/2000/svg';
const THEME_STORAGE_KEY = 'agentink-color-scheme';
const VILLAGE_LAYOUT_PREFIX = 'agentink-village-layout-v1:';
const GARRISON_FORMAT_KEY = 'agentink-garrison-format';
const QUESTION_EXPANDED_KEY = 'agentink-question-expanded';
const QUESTION_NOTE_PREFIX = 'agentink-question-note:';
const ROUND_DRAFTS_KEY = 'agentink-round-drafts:v1';
const GRID_SIZE = 8;
const MAX_BUILDINGS_PER_VILLAGE = 24;

/* Workflow-agnostic stage definition (defaults to 7-stage spec-flow over /v1/specs). */
const DEFAULT_WORKFLOW = {
  id: 'spec-flow',
  label: 'Spec Flow',
  stages: [
    { id: 'Backlog', label: 'Backlog', allowedStatuses: ['todo'], defaultStatus: 'todo' },
    { id: 'Analyst', label: 'Analyst', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Researcher', label: 'Researcher', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Architect', label: 'Architect', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Developer', label: 'Developer', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'QA', label: 'QA', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Done', label: 'Done', allowedStatuses: ['done'], defaultStatus: 'done' },
  ],
  otherStage: {
    id: 'Other',
    label: 'Other',
    allowedStatuses: ['todo', 'doing', 'blocked', 'done'],
    defaultStatus: 'doing',
    synthetic: true,
  },
};

/* 9 modular pixel-art building blueprints embedded under /assets/sprites/. */
const BUILDING_CATALOG = [
  {
    type: 'posthouse',
    name: 'Post House',
    role: 'Inbox & Letters',
    sprite: '/assets/sprites/posthouse.png',
    kind: 'inbox',
    stages: [],
    desc: 'Collects waiting agent questions and critical owner decisions.',
    smoke: false,
  },
  {
    type: 'guildboard',
    name: 'Guild Board',
    role: 'Backlog',
    sprite: '/assets/sprites/guildboard.png',
    kind: 'stage',
    stages: ['Backlog'],
    stageRoles: ['backlog'],
    desc: 'Queued specs waiting to enter active workflow stages.',
    smoke: false,
  },
  {
    type: 'watchtower',
    name: 'Watchtower',
    role: 'Analyst & Research',
    sprite: '/assets/sprites/watchtower.png',
    kind: 'stage',
    stages: ['Analyst', 'Researcher'],
    stageRoles: ['analysis', 'research'],
    desc: 'Problem framing, Clarify rounds, and codebase reconnaissance.',
    smoke: false,
  },
  {
    type: 'windmill',
    name: 'Architect Study',
    role: 'Architect',
    sprite: '/assets/sprites/windmill.png',
    kind: 'stage',
    stages: ['Architect'],
    stageRoles: ['architecture'],
    desc: 'Decision briefs, ADRs, implementation plans, and gates.',
    smoke: false,
  },
  {
    type: 'forge',
    name: 'Blacksmith Forge',
    role: 'Developer',
    sprite: '/assets/sprites/forge.png',
    kind: 'stage',
    stages: ['Developer'],
    stageRoles: ['development'],
    desc: 'Active implementation, task proofs, reviews, and commits.',
    smoke: true,
  },
  {
    type: 'gate',
    name: 'Stone Gate',
    role: 'QA Verification',
    sprite: '/assets/sprites/gate.png',
    kind: 'stage',
    stages: ['QA'],
    stageRoles: ['qa'],
    desc: 'Live verification gates, browser checks, and release readiness.',
    smoke: false,
  },
  {
    type: 'oak',
    name: 'Oak Archive',
    role: 'Done & Archive',
    sprite: '/assets/sprites/oak.png',
    kind: 'archive',
    stages: ['Done'],
    stageRoles: ['done'],
    desc: 'Completed and archived specs, accepted ADRs, and milestones.',
    smoke: false,
  },
  {
    type: 'garrison',
    name: 'Garrison',
    role: 'Mission Dispatch',
    sprite: '/assets/sprites/garrison.png',
    kind: 'garrison',
    stages: [],
    desc: 'Dispatch a standalone agent mission with custom prompt, model, effort, workflow, and tags.',
    smoke: false,
  },
  {
    type: 'library',
    name: 'Herbarium Study',
    role: 'Custom Area / Tag',
    sprite: '/assets/sprites/library.png',
    kind: 'area',
    stages: [],
    desc: 'Custom building bound to any area or #tag in this project.',
    smoke: true,
  },
];

/* Q6: 6 non-overlapping clearings on /assets/img/world-map.jpg (4 primary + 2 open hillside slots). */
const WORLD_SLOTS = [
  { x: 50, y: 21, name: 'North Meadow' },
  { x: 23, y: 51, name: 'West Forest Glade' },
  { x: 76, y: 44, name: 'East Coastal Peninsula' },
  { x: 47, y: 77, name: 'South River Valley' },
  { x: 19, y: 23, name: 'Northwest Valley' },
  { x: 74, y: 74, name: 'Southeast Bluff' },
];

function defaultVillageLayout() {
  return {
    buildings: [
      { id: 'b-watchtower', type: 'watchtower', label: 'Watchtower', gx: 0, gy: 2, filterArea: '' },
      { id: 'b-oak', type: 'oak', label: 'Oak Archive', gx: 2, gy: 0, filterArea: '' },
      { id: 'b-posthouse', type: 'posthouse', label: 'Post House', gx: 0, gy: 5, filterArea: '' },
      { id: 'b-forge', type: 'forge', label: 'Blacksmith Forge', gx: 3, gy: 3, filterArea: '' },
      { id: 'b-windmill', type: 'windmill', label: 'Architect Study', gx: 5, gy: 0, filterArea: '' },
      { id: 'b-library', type: 'library', label: 'Herbarium Study', gx: 2, gy: 7, filterArea: '' },
      { id: 'b-garrison', type: 'garrison', label: 'Garrison', gx: 5, gy: 5, filterArea: '' },
      { id: 'b-guildboard', type: 'guildboard', label: 'Guild Board', gx: 7, gy: 2, filterArea: '' },
      { id: 'b-gate', type: 'gate', label: 'Stone Gate', gx: 6, gy: 7, filterArea: '' },
    ],
    roads: ['1,5', '2,5', '3,5', '4,5', '3,4', '4,4', '5,4', '5,6'],
  };
}

const state = {
  workflow: DEFAULT_WORKFLOW,
  workflowsByProject: new Map(),
  hubStatus: null,
  missions: [],
  missionPreview: null,
  missionIdempKey: '',
  view: 'world',
  hasRoutedInitial: false,
  project: '',
  activeVillageProject: '',
  selectedBuildingId: 'b-forge',
  buildMode: false,
  buildTool: 'place',
  selectedBlueprint: 'library',
  movingBuildingId: null,
  garrisonFormat: loadGarrisonFormat(),
  questionExpanded: loadQuestionExpanded(),
  questionNotesOpen: true,
  inboxStatus: 'pending',
  groupBy: 'spec',
  kanbanPlan: '',
  kanbanArea: '',
  includeArchived: false,
  projects: [],
  /* Unfiltered workspace datasets (Critic blocks #2) driving World Map, Village & nav counters. */
  worldSpecs: [],
  worldPendingInbox: [],
  /* Tab-filtered datasets driving Inbox & Quest Board only. */
  inbox: [],
  specs: [],
  allAreas: new Set(),
  plans: [],
  activeQuestion: null,
  activeSpec: null,
  roundQueue: [],
  roundIndex: 0,
  roundSummaryMode: false,
  roundDrafts: loadAllRoundDrafts(),
  questionCloseArmed: false,
  bannerKind: '',
  layouts: new Map(),
};

/* Strict-CSP-safe DOM builder: accepts ONLY CSSOM plain objects for style. */
const el = (tag, attrs = {}, ...children) => {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') node.className = v;
    else if (k === 'dataset') Object.assign(node.dataset, v);
    else if (k === 'style') {
      if (typeof v !== 'object' || Array.isArray(v)) {
        throw new TypeError('el() style attribute requires a CSSOM object under strict CSP');
      }
      Object.assign(node.style, v);
    } else if (k.startsWith('on') && typeof v === 'function') {
      node.addEventListener(k.slice(2).toLowerCase(), v);
    } else if (k === 'checked' || k === 'disabled' || k === 'selected' || k === 'required' || k === 'readOnly') {
      node[k] = Boolean(v);
    } else {
      node.setAttribute(k, String(v));
    }
  }
  for (const child of children) {
    if (child === null || child === undefined || child === false) continue;
    node.append(typeof child === 'string' ? document.createTextNode(child) : child);
  }
  return node;
};

function svgEl(tag, attrs = {}, ...children) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v !== undefined && v !== null && v !== false) {
      node.setAttribute(k, String(v));
    }
  }
  for (const child of children) {
    if (child) node.append(child);
  }
  return node;
}

function getBlueprint(type) {
  return BUILDING_CATALOG.find((b) => b.type === type) || BUILDING_CATALOG[0];
}

function clampGridCoord(n) {
  const num = Number.parseInt(String(n), 10);
  if (Number.isNaN(num)) return 0;
  return Math.max(0, Math.min(GRID_SIZE - 1, num));
}

function sanitizeVillageLayout(raw) {
  const fallback = defaultVillageLayout();
  if (!raw || typeof raw !== 'object' || !Array.isArray(raw.buildings)) {
    return fallback;
  }

  const seenTiles = new Set();
  const seenIds = new Set();
  const cleanBuildings = [];

  for (const item of raw.buildings) {
    if (cleanBuildings.length >= MAX_BUILDINGS_PER_VILLAGE) break;
    if (!item || typeof item !== 'object') continue;
    const bp = BUILDING_CATALOG.find((c) => c.type === item.type);
    if (!bp) continue;
    const gx = clampGridCoord(item.gx);
    const gy = clampGridCoord(item.gy);
    const tileKey = `${gx},${gy}`;
    if (seenTiles.has(tileKey)) continue;
    seenTiles.add(tileKey);

    let id = typeof item.id === 'string' && item.id.trim() ? item.id.trim() : `b-${bp.type}-${gx}-${gy}`;
    if (seenIds.has(id)) id = `${id}-${cleanBuildings.length}`;
    seenIds.add(id);

    const label = typeof item.label === 'string' && item.label.trim() ? item.label.trim().slice(0, 48) : bp.name;
    const filterArea = typeof item.filterArea === 'string' ? item.filterArea.trim().slice(0, 64) : '';
    const stageRole = typeof item.stageRole === 'string' ? item.stageRole.trim().slice(0, 32) : '';
    const boundStages = Array.isArray(item.boundStages)
      ? item.boundStages
          .filter((s) => typeof s === 'string' && s.trim())
          .map((s) => s.trim().slice(0, 64))
          .slice(0, 12)
      : [];
    cleanBuildings.push({ id, type: bp.type, label, gx, gy, filterArea, stageRole, boundStages });
  }

  const cleanRoads = [];
  if (Array.isArray(raw.roads)) {
    const roadSeen = new Set();
    for (const r of raw.roads) {
      if (typeof r !== 'string') continue;
      const parts = r.split(',');
      if (parts.length !== 2) continue;
      const gx = clampGridCoord(parts[0]);
      const gy = clampGridCoord(parts[1]);
      const key = `${gx},${gy}`;
      if (!roadSeen.has(key)) {
        roadSeen.add(key);
        cleanRoads.push(key);
      }
    }
  }

  return { buildings: cleanBuildings, roads: cleanRoads };
}

function getVillageLayout(slug) {
  if (!slug) return defaultVillageLayout();
  if (state.layouts.has(slug)) return state.layouts.get(slug);

  try {
    const raw = localStorage.getItem(`${VILLAGE_LAYOUT_PREFIX}${slug}`);
    if (raw) {
      const parsed = sanitizeVillageLayout(JSON.parse(raw));
      state.layouts.set(slug, parsed);
      return parsed;
    }
  } catch {
    // Ignore storage read errors and fall back to defaults.
  }

  const fresh = defaultVillageLayout();
  state.layouts.set(slug, fresh);
  return fresh;
}

function persistVillageLayoutToHub(slug, layout) {
  void apiFetch(`/v1/projects/${encodeURIComponent(slug)}/village`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(layout),
  }).catch((err) => {
    showBanner(`Could not save village layout to hub: ${err.message}`, 'error');
  });
}

function saveVillageLayout(slug, layout) {
  if (!slug) return;
  const clean = sanitizeVillageLayout(layout);
  state.layouts.set(slug, clean);
  try {
    localStorage.setItem(`${VILLAGE_LAYOUT_PREFIX}${slug}`, JSON.stringify(clean));
  } catch {
    // Layout remains active in memory when storage is unavailable.
  }
  persistVillageLayoutToHub(slug, clean);
}

function resetVillageLayout(slug) {
  if (!slug) return;
  const fresh = defaultVillageLayout();
  state.layouts.set(slug, fresh);
  try {
    localStorage.removeItem(`${VILLAGE_LAYOUT_PREFIX}${slug}`);
  } catch {
    // Ignore storage errors.
  }
  void apiFetch(`/v1/projects/${encodeURIComponent(slug)}/village`, {
    method: 'DELETE',
  }).catch((err) => {
    showBanner(`Could not reset village layout on hub: ${err.message}`, 'error');
  });
}

function loadGarrisonFormat() {
  try {
    const saved = localStorage.getItem(GARRISON_FORMAT_KEY);
    if (saved === 'agy' || saved === 'brief') return saved;
  } catch {
    // Default to agy CLI format.
  }
  return 'agy';
}

function loadQuestionExpanded() {
  try {
    return localStorage.getItem(QUESTION_EXPANDED_KEY) === 'true';
  } catch {
    return false;
  }
}

function saveQuestionExpanded(expanded) {
  state.questionExpanded = Boolean(expanded);
  try {
    localStorage.setItem(QUESTION_EXPANDED_KEY, state.questionExpanded ? 'true' : 'false');
  } catch {
    // Keep preference in memory when storage is unavailable.
  }
}

function loadQuestionScratch(qid) {
  if (!qid) return '';
  try {
    return localStorage.getItem(`${QUESTION_NOTE_PREFIX}${qid}`) ?? '';
  } catch {
    return '';
  }
}

function saveQuestionScratch(qid, text) {
  if (!qid) return;
  try {
    if (text) {
      localStorage.setItem(`${QUESTION_NOTE_PREFIX}${qid}`, text);
    } else {
      localStorage.removeItem(`${QUESTION_NOTE_PREFIX}${qid}`);
    }
  } catch {
    // Keep note in textarea when storage is unavailable.
  }
}

function syncQuestionDialogView() {
  const dialog = document.getElementById('question-dialog');
  const expandBtn = document.getElementById('q-expand-btn');
  const workspace = document.getElementById('q-workspace');
  const notesBtn = document.getElementById('q-notes-toggle-btn');
  const formHidden = Boolean(document.getElementById('q-answer-form')?.hidden);
  const singlePane = formHidden && !state.questionNotesOpen;

  if (dialog) dialog.classList.toggle('is-expanded', state.questionExpanded);
  if (expandBtn) expandBtn.setAttribute('aria-pressed', state.questionExpanded ? 'true' : 'false');
  if (workspace) {
    workspace.classList.toggle('is-notes-hidden', !state.questionNotesOpen);
    workspace.classList.toggle('is-single-pane', singlePane);
  }
  if (notesBtn) notesBtn.setAttribute('aria-pressed', state.questionNotesOpen ? 'true' : 'false');
}

function renderQuestionAgentNotes(q, raw) {
  const root = document.getElementById('q-agent-notes');
  if (!root) return;

  const rows = [];
  if (q.spec_id) {
    rows.push(
      el(
        'div',
        { class: 'agent-note-row' },
        el('span', { class: 'agent-note-key' }, 'Spec:'),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              const qDialog = document.getElementById('question-dialog');
              if (qDialog?.open) qDialog.close();
              void openSpecDialog(q.project, q.spec_id);
            },
          },
          `Otwórz ${q.spec_id}`,
        ),
      ),
    );
  }
  if (raw.spec?.path) {
    const loc = raw.spec.anchor ? `${raw.spec.path}#${raw.spec.anchor}` : raw.spec.path;
    rows.push(
      el(
        'div',
        { class: 'agent-note-row' },
        el('span', { class: 'agent-note-key' }, 'Źródło:'),
        el('code', { class: 'md-code' }, loc),
      ),
    );
  }
  if (q.plan_id || q.area) {
    rows.push(
      el(
        'div',
        { class: 'agent-note-row' },
        el('span', { class: 'agent-note-key' }, 'Zakres:'),
        q.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${q.plan_id}`) : null,
        q.area ? el('span', { class: 'pill' }, q.area) : null,
      ),
    );
  }
  if (raw.agent?.orchestrator) {
    const rexInfo = raw.agent.rex
      ? [raw.agent.rex.session, raw.agent.rex.block].filter(Boolean).join(' / ')
      : '';
    rows.push(
      el(
        'div',
        { class: 'agent-note-row' },
        el('span', { class: 'agent-note-key' }, 'Agent:'),
        el('span', {}, rexInfo ? `${raw.agent.orchestrator} (${rexInfo})` : raw.agent.orchestrator),
      ),
    );
  }
  rows.push(
    el(
      'div',
      { class: 'agent-note-row' },
      el('span', { class: 'agent-note-key' }, 'ID pytania:'),
      el('code', { class: 'md-code' }, q.question_id),
    ),
  );
  rows.push(
    el(
      'div',
      { class: 'agent-note-row' },
      el('span', { class: 'agent-note-key' }, 'Odbiór agenta:'),
      el('code', { class: 'md-code' }, `ink answer ${q.question_id} --json`),
    ),
  );
  if (q.words) {
    rows.push(
      el(
        'div',
        { class: 'agent-note-row' },
        el('span', { class: 'agent-note-key' }, 'Zapisana odpowiedź:'),
        el('span', {}, q.words),
      ),
    );
  }

  root.replaceChildren(...rows);
}

function saveGarrisonFormat(fmt) {
  state.garrisonFormat = fmt === 'brief' ? 'brief' : 'agy';
  try {
    localStorage.setItem(GARRISON_FORMAT_KEY, state.garrisonFormat);
  } catch {
    // Ignore storage errors.
  }
}

/* POSIX single-quote escaping: safe for apostrophes, newlines, $, backticks, spaces. */
function shellQuote(value) {
  return `'${String(value ?? '').replaceAll("'", "'\\''")}'`;
}

function normalizeTags(raw) {
  return String(raw ?? '')
    .split(/[\s,]+/)
    .map((t) => t.trim())
    .filter(Boolean)
    .map((t) => (t.startsWith('#') ? t : `#${t}`));
}

function normalizeWorkflowDef(pw) {
  const def = pw?.definition;
  if (!def || !Array.isArray(def.stages) || def.stages.length === 0) {
    return { ...DEFAULT_WORKFLOW, error: pw?.error || '' };
  }
  return {
    id: def.id || 'spec-flow',
    label: def.label || def.id || 'Workflow',
    stages: def.stages.map((st) => ({
      id: st.id,
      label: st.label || st.id,
      allowedStatuses: Array.isArray(st.allowed_statuses) && st.allowed_statuses.length ? st.allowed_statuses : ['doing'],
      defaultStatus: st.default_status || (st.allowed_statuses?.[0] ?? 'doing'),
      terminal: Boolean(st.terminal),
      role: st.role || '',
    })),
    transitions: Array.isArray(def.transitions) ? def.transitions : [],
    otherStage: DEFAULT_WORKFLOW.otherStage,
    error: pw?.error || '',
  };
}

function workflowForProject(slug) {
  if (slug && state.workflowsByProject.has(slug)) {
    return state.workflowsByProject.get(slug);
  }
  return DEFAULT_WORKFLOW;
}

function findWorkflowStage(workflow, colOrStep) {
  const target = String(colOrStep ?? '').trim().toLowerCase();
  if (!target) return null;
  return (
    workflow.stages.find((s) => s.id.toLowerCase() === target || s.label.toLowerCase() === target) || null
  );
}

function isSpecTerminal(sp) {
  const wf = workflowForProject(sp.project);
  const st = findWorkflowStage(wf, sp.column) || findWorkflowStage(wf, sp.step);
  if (st) return Boolean(st.terminal);
  return sp.status === 'done' || sp.column === 'Done';
}

function workflowStagesForSpecs(workflow, specs) {
  const hasUnknown = (specs ?? []).some((sp) => !findWorkflowStage(workflow, sp.column || 'Backlog'));
  return hasUnknown ? [...workflow.stages, workflow.otherStage] : [...workflow.stages];
}

function stageAllowedStatuses(workflow, stageId) {
  const stage = findWorkflowStage(workflow, stageId);
  return stage ? stage.allowedStatuses : workflow.otherStage.allowedStatuses;
}

async function apiFetch(path, options = {}) {
  const signal = options.signal ?? AbortSignal.timeout(10_000);
  const res = await fetch(path, { ...options, signal });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    let body = null;
    try {
      body = await res.json();
      if (body?.error) msg = body.error;
    } catch {
      // Keep status text.
    }
    const err = new Error(msg);
    err.status = res.status;
    err.body = body;
    throw err;
  }
  return res.json();
}

let bannerTimer = null;
function showBanner(msg, kind = 'info') {
  const b = document.getElementById('status-banner');
  if (bannerTimer) {
    clearTimeout(bannerTimer);
    bannerTimer = null;
  }
  if (!msg) {
    state.bannerKind = '';
    b.hidden = true;
    b.replaceChildren();
    return;
  }
  state.bannerKind = kind;
  b.replaceChildren(
    el('span', {}, msg),
    el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => showBanner('') }, 'Dismiss'),
  );
  b.hidden = false;
  if (kind === 'info') {
    bannerTimer = setTimeout(() => showBanner(''), 5500);
  }
}

function clearBannerIfKind(kind) {
  if (state.bannerKind === kind) {
    showBanner('');
  }
}

function selectProjectFilter(slug) {
  state.project = slug;
  if (slug) {
    state.activeVillageProject = slug;
  }
  state.kanbanPlan = '';
  state.kanbanArea = '';
  state.movingBuildingId = null;
}

let codeReviewModal = null;
let missionDialogAttachments = null;
let stewardController = null;

function openFileInCodeMirror(opts) {
  if (!codeReviewModal) return;
  void codeReviewModal.openFile({
    ...opts,
    project: opts?.project || state.project || state.activeSpec?.project || '',
  });
}

function openCodeInCodeMirror(opts) {
  if (!codeReviewModal) return;
  void codeReviewModal.openCode(opts);
}

function renderInlineMarkdown(text, depth = 0) {
  return renderInlineMarkdownShared(el, text, { onOpenFile: openFileInCodeMirror, onOpenCode: openCodeInCodeMirror }, depth);
}

function renderMarkdown(text) {
  return renderMarkdownShared(el, text, { onOpenFile: openFileInCodeMirror, onOpenCode: openCodeInCodeMirror });
}

function visibleSpecTags(tags) {
  return (tags ?? []).filter(
    (t) =>
      t &&
      !t.startsWith('spec/') &&
      !t.startsWith('step/') &&
      !t.startsWith('status/') &&
      !t.startsWith('branch/'),
  );
}

function groupItems(items, keyFn) {
  if (typeof Object.groupBy === 'function') {
    return Object.groupBy(items, keyFn);
  }
  const acc = Object.create(null);
  for (const item of items) {
    const k = String(keyFn(item));
    (acc[k] ??= []).push(item);
  }
  return acc;
}

function getActiveVillageProject() {
  if (!state.projects.length) return null;
  if (state.activeVillageProject) {
    const match = state.projects.find((p) => p.slug === state.activeVillageProject);
    if (match) return match;
  }
  if (state.project) {
    const match = state.projects.find((p) => p.slug === state.project);
    if (match) return match;
  }
  return state.projects[0];
}

/* World Map & Village HUD metrics: always computed from UNFILTERED workspace state, active (!archived) specs only. */
function projectTaskTotals(slug) {
  const activeSpecs = state.worldSpecs.filter((s) => s.project === slug && !s.archived);
  const archivedCount = state.worldSpecs.filter((s) => s.project === slug && s.archived).length;
  let done = 0;
  let total = 0;
  let blocked = 0;

  for (const sp of activeSpecs) {
    done += Number(sp.tasks_done ?? 0);
    total += Number(sp.tasks_total ?? 0);
    if (sp.status === 'blocked') blocked += 1;
  }

  const remaining = Math.max(0, total - done);
  const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
  const openQs = state.worldPendingInbox.filter((q) => q.project === slug);
  const critical = openQs.filter((q) => q.critical).length;

  return {
    done,
    total,
    remaining,
    pct,
    activeCount: activeSpecs.length,
    archivedCount,
    blocked,
    openQCount: openQs.length,
    critical,
  };
}

function matchStageBuildingSpecs(projectSlug, bp, bld, activeProjSpecs) {
  const bound = (bld.boundStages ?? []).map((s) => s.toLowerCase());
  if (bound.length > 0) {
    return activeProjSpecs.filter(
      (s) => bound.includes((s.column || '').toLowerCase()) || bound.includes((s.step || '').toLowerCase()),
    );
  }

  const wf = workflowForProject(projectSlug);
  if (wf.id && wf.id !== 'spec-flow') {
    const roles = new Set((bp.stageRoles ?? []).map((r) => r.toLowerCase()));
    if (bld.stageRole) roles.add(bld.stageRole.toLowerCase());
    if (roles.size > 0) {
      const stageIds = new Set(
        wf.stages.filter((st) => st.role && roles.has(st.role.toLowerCase())).map((st) => st.id.toLowerCase()),
      );
      const stageLabels = new Set(
        wf.stages.filter((st) => st.role && roles.has(st.role.toLowerCase())).map((st) => st.label.toLowerCase()),
      );
      return activeProjSpecs.filter(
        (s) => stageIds.has((s.step || '').toLowerCase()) || stageLabels.has((s.column || '').toLowerCase()),
      );
    }
  }

  return activeProjSpecs.filter((s) => bp.stages.includes(s.column));
}

function buildingStageKeys(projectSlug, bp, bld) {
  const keys = new Set();
  if (bld.boundStages?.length > 0) {
    for (const st of bld.boundStages) keys.add(st.toLowerCase());
    return keys;
  }
  for (const st of bp.stages ?? []) keys.add(st.toLowerCase());
  const wf = workflowForProject(projectSlug);
  const roles = new Set((bp.stageRoles ?? []).map((r) => r.toLowerCase()));
  if (bld.stageRole) roles.add(bld.stageRole.toLowerCase());
  if (roles.size > 0) {
    for (const st of wf.stages) {
      if (st.role && roles.has(st.role.toLowerCase())) {
        keys.add(st.id.toLowerCase());
        keys.add(st.label.toLowerCase());
      }
    }
  }
  return keys;
}

function isActiveMission(m) {
  return m && (m.status === 'queued' || m.status === 'launching' || m.status === 'running');
}

function missionsForProject(slug) {
  return (state.missions ?? []).filter((m) => m.project === slug);
}

/* INK-8 R11: the hub says when a waiting mission enters the Inbox (inbox_at:
   at once for a permission, 60 s after an idle prompt); the panel only
   compares it with the clock. */
function isWaitingMission(m, now = Date.now()) {
  return Boolean(m?.inbox_at) && Date.parse(m.inbox_at) <= now;
}

function waitingMissions() {
  const now = Date.now();
  return (state.missions ?? []).filter((m) => (!state.project || m.project === state.project) && isWaitingMission(m, now));
}

function missionActivityLabel(ms) {
  switch (ms.activity_state) {
    case 'working':
      return 'working';
    case 'awaiting_permission':
      if (isOwnerQuestionTool(ms.activity_tool)) {
        return `waiting for answer (${ms.activity_tool})`;
      }
      return ms.activity_tool ? `needs permission: ${ms.activity_tool}` : 'needs permission';
    case 'awaiting_prompt':
      return 'waiting for you';
    case 'ended':
      return 'session ended';
    default:
      return '';
  }
}

/* One timer, on the nearest inbox_at still ahead; it re-renders what shows
   waiting missions and arms itself again. */
let inboxTimer = null;

function scheduleInboxTimer() {
  if (inboxTimer) clearTimeout(inboxTimer);
  inboxTimer = null;
  const now = Date.now();
  const next = (state.missions ?? [])
    .map((m) => (m.inbox_at ? Date.parse(m.inbox_at) : NaN))
    .filter((t) => Number.isFinite(t) && t > now)
    .sort((a, b) => a - b)[0];
  if (next === undefined) return;
  inboxTimer = setTimeout(() => {
    inboxTimer = null;
    renderWaitingViews();
  }, Math.min(next - now + 50, 2 ** 31 - 1));
}

function renderNavOpenCount() {
  const navBadge = document.getElementById('nav-open-count');
  if (!navBadge) return;
  const openCount = Number(state.hubStatus?.open_questions ?? state.worldPendingInbox.length);
  navBadge.textContent = String(openCount + waitingMissions().length);
  navBadge.classList.toggle('has-critical', state.worldPendingInbox.some((q) => q.critical));
}

function renderWaitingViews() {
  renderNavOpenCount();
  renderVillageView();
  renderInbox();
  missionsController.render();
  renderMissionHistoryInDialog();
  scheduleInboxTimer();
}

/* MissionStateChanged patches the missions alone; the rest of the panel
   stays as it is (Must not 6). */
let missionsRefreshTimer = null;

function refreshMissions() {
  if (missionsRefreshTimer) return;
  missionsRefreshTimer = setTimeout(async () => {
    missionsRefreshTimer = null;
    try {
      state.missions = (await apiFetch('/v1/missions?limit=200')) ?? [];
      renderWaitingViews();
    } catch {
      /* the next event or full sync tries again */
    }
  }, 200);
}

function getBuildingMetrics(project, bld) {
  const bp = getBlueprint(bld.type);
  const allProjSpecs = state.worldSpecs.filter((s) => s.project === project.slug);
  const activeProjSpecs = allProjSpecs.filter((s) => !s.archived);
  const openQs = state.worldPendingInbox.filter((q) => q.project === project.slug);
  const projMissions = missionsForProject(project.slug);
  const activeProjMissions = projMissions.filter(isActiveMission);

  if (bp.kind === 'garrison') {
    return {
      kind: 'garrison',
      count: activeProjMissions.length,
      done: 0,
      total: 0,
      remaining: 0,
      pct: 0,
      working: activeProjMissions.length > 0,
      blocked: false,
      queued: false,
      specs: [],
      questions: [],
      missions: projMissions,
      activeMissions: activeProjMissions,
      badgeText: activeProjMissions.length > 0 ? `${activeProjMissions.length} live` : 'Ready',
    };
  }

  if (bp.kind === 'inbox') {
    const critical = openQs.some((q) => q.critical);
    return {
      kind: 'inbox',
      count: openQs.length,
      done: 0,
      total: openQs.length,
      remaining: openQs.length,
      pct: openQs.length === 0 ? 100 : 25,
      working: openQs.length > 0,
      blocked: critical,
      queued: false,
      specs: [],
      questions: openQs,
      missions: [],
      activeMissions: [],
      badgeText: openQs.length > 0 ? `${openQs.length} Q` : 'clear',
    };
  }

  let matchedSpecs = [];
  if (bp.kind === 'archive') {
    matchedSpecs = allProjSpecs.filter((s) => isSpecTerminal(s) || Boolean(s.archived));
  } else if (bp.kind === 'area') {
    const needle = (bld.filterArea || '').trim().replace(/^#/, '').toLowerCase();
    matchedSpecs = needle
      ? activeProjSpecs.filter(
          (s) =>
            (s.area || '').toLowerCase() === needle ||
            visibleSpecTags(s.tags).some((t) => t.toLowerCase() === needle),
        )
      : activeProjSpecs.filter((s) => !isSpecTerminal(s));
  } else {
    matchedSpecs = matchStageBuildingSpecs(project.slug, bp, bld, activeProjSpecs);
  }

  let done = 0;
  let total = 0;
  for (const sp of matchedSpecs) {
    done += Number(sp.tasks_done ?? 0);
    total += Number(sp.tasks_total ?? 0);
  }

  const remaining = Math.max(0, total - done);
  const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
  const specIds = new Set(matchedSpecs.map((s) => s.id));
  const stageKeys = buildingStageKeys(project.slug, bp, bld);
  const stageActiveMissions = activeProjMissions.filter(
    (m) => (m.spec_id && specIds.has(m.spec_id)) || (m.stage && stageKeys.has(m.stage.toLowerCase())),
  );
  const hasCriticalQ = openQs.some((q) => q.critical && q.spec_id && specIds.has(q.spec_id));
  const blocked = matchedSpecs.some((s) => s.status === 'blocked') || hasCriticalQ;
  const working = matchedSpecs.some((s) => s.status === 'doing') || stageActiveMissions.length > 0;
  const queued = matchedSpecs.length > 0 && matchedSpecs.every((s) => s.status === 'todo');

  let badgeText = 'idle';
  if (total > 0) badgeText = `${done}/${total}`;
  else if (matchedSpecs.length > 0) badgeText = `${matchedSpecs.length} spec${matchedSpecs.length === 1 ? '' : 's'}`;

  return {
    kind: 'specs',
    count: matchedSpecs.length,
    done,
    total,
    remaining,
    pct,
    working,
    blocked,
    queued,
    specs: matchedSpecs,
    questions: [],
    missions: stageActiveMissions,
    activeMissions: stageActiveMissions,
    badgeText,
  };
}

function hashToView(hash) {
  const clean = String(hash ?? '').replace(/^#/, '').trim().toLowerCase();
  switch (clean) {
    case 'world':
      return 'world';
    case 'village':
      return 'village';
    case 'board':
    case 'kanban':
      return 'kanban';
    case 'missions':
      return 'missions';
    case 'inbox':
      return 'inbox';
    case 'plans':
      return 'plans';
    case 'scout':
      return 'scout';
    default:
      return null;
  }
}

function viewToHash(view) {
  return view === 'kanban' ? '#board' : `#${view}`;
}

function updateDocumentTitle() {
  const proj = getActiveVillageProject();
  switch (state.view) {
    case 'world':
      document.title = 'World Map — AgentInk';
      break;
    case 'village':
      document.title = proj ? `${proj.name} Village — AgentInk` : 'Village — AgentInk';
      break;
    case 'kanban':
      document.title = 'Quest Board — AgentInk';
      break;
    case 'missions':
      document.title = 'Missions — AgentInk';
      break;
    case 'inbox':
      document.title = 'Inbox — AgentInk';
      break;
    case 'plans':
      document.title = 'Base Plans — AgentInk';
      break;
    case 'scout':
      document.title = 'Scout Expedition Map — AgentInk';
      break;
    default:
      document.title = 'AgentInk — Forest Village & Quest Hub';
  }
}

function switchView(name, updateHash = true) {
  state.view = name;
  for (const btn of document.querySelectorAll('.nav-tab')) {
    const active = btn.dataset.view === name;
    btn.classList.toggle('is-active', active);
    if (active) btn.setAttribute('aria-current', 'page');
    else btn.removeAttribute('aria-current');
  }
  for (const sec of document.querySelectorAll('.view-panel')) {
    sec.hidden = sec.id !== `view-${name}`;
  }
  if (updateHash) {
    try {
      history.replaceState(null, '', viewToHash(name));
    } catch {
      // Ignore history errors in restricted contexts.
    }
  }
  updateDocumentTitle();
  missionsController.setVisible(name === 'missions');
  renderAllViews();
}

function enterProjectVillage(slug) {
  state.activeVillageProject = slug;
  const layout = getVillageLayout(slug);
  if (!layout.buildings.some((b) => b.id === state.selectedBuildingId)) {
    state.selectedBuildingId = layout.buildings[0]?.id || null;
  }
  state.movingBuildingId = null;
  switchView('village');
}

async function refreshAll() {
  try {
    const inboxParams = new URLSearchParams({ status: state.inboxStatus });
    if (state.project) inboxParams.set('project', state.project);

    const specParams = new URLSearchParams();
    if (state.project) specParams.set('project', state.project);
    if (state.kanbanPlan) specParams.set('plan_id', state.kanbanPlan);
    if (state.kanbanArea) specParams.set('area', state.kanbanArea);
    if (state.includeArchived) specParams.set('include_archived', 'true');

    const planParams = new URLSearchParams();
    if (state.project) planParams.set('project', state.project);

    const [status, projects, workflowsResp, villagesResp, missions, worldSpecs, worldPendingInbox, inbox, specs, plans] = await Promise.all([
      apiFetch('/v1/status'),
      apiFetch('/v1/projects'),
      apiFetch('/v1/workflows').catch(() => ({ workflows: [] })),
      apiFetch('/v1/villages').catch(() => ({ villages: [] })),
      apiFetch('/v1/missions?limit=200').catch(() => []),
      apiFetch('/v1/specs?include_archived=true'),
      apiFetch('/v1/inbox?status=pending'),
      apiFetch(`/v1/inbox?${inboxParams}`),
      apiFetch(`/v1/specs?${specParams}`),
      apiFetch(`/v1/plans?${planParams}`),
      scoutController.refreshData(),
    ]);

    state.hubStatus = status ?? null;
    state.projects = projects ?? [];
    state.workflowsByProject.clear();
    for (const pw of workflowsResp?.workflows ?? []) {
      if (pw?.project) {
        state.workflowsByProject.set(pw.project, normalizeWorkflowDef(pw));
      }
    }
    for (const pv of villagesResp?.villages ?? []) {
      if (!pv?.project || !pv.layout) continue;
      if (pv.source === 'file') {
        const clean = sanitizeVillageLayout(pv.layout);
        state.layouts.set(pv.project, clean);
        try {
          localStorage.setItem(`${VILLAGE_LAYOUT_PREFIX}${pv.project}`, JSON.stringify(clean));
        } catch {
          // Ignore storage write errors.
        }
      }
    }
    state.workflow = state.project ? workflowForProject(state.project) : DEFAULT_WORKFLOW;
    state.missions = missions ?? [];
    state.worldSpecs = worldSpecs ?? [];
    state.worldPendingInbox = worldPendingInbox ?? [];
    state.inbox = inbox ?? [];
    state.specs = specs ?? [];
    state.plans = plans ?? [];

    state.allAreas.clear();
    for (const s of state.worldSpecs) {
      if (!state.project || s.project === state.project) {
        if (s.area) state.allAreas.add(s.area);
      }
    }

    if (
      state.projects.length > 0 &&
      (!state.activeVillageProject || !state.projects.some((p) => p.slug === state.activeVillageProject))
    ) {
      state.activeVillageProject = state.projects[0].slug;
    }

    renderNavOpenCount();
    scheduleInboxTimer();

    if (!state.hasRoutedInitial) {
      state.hasRoutedInitial = true;
      const hashed = hashToView(window.location.hash);
      if (hashed) {
        switchView(hashed, false);
      } else if (state.projects.length === 1) {
        /* Q5 = A: Smart landing — 1 project opens straight into Project Village; 0 or >=2 opens World Map. */
        state.activeVillageProject = state.projects[0].slug;
        switchView('village', false);
      } else {
        switchView('world', false);
      }
    } else {
      renderAllViews();
    }

    clearBannerIfKind('sync-error');
  } catch (err) {
    if (!state.hasRoutedInitial) {
      state.hasRoutedInitial = true;
      switchView(hashToView(window.location.hash) || 'world', false);
    }
    showBanner(`Hub sync error: ${err.message}`, 'sync-error');
  }
}

function renderAllViews() {
  renderHeaderState();
  renderFilterOptions();
  renderWorldMap();
  renderVillageView();
  renderKanban();
  missionsController.render();
  renderInbox();
  renderPlans();
  scoutController.render();
  if (document.getElementById('mission-dialog')?.open) {
    syncMissionProfilesAndBanner();
    renderMissionHistoryInDialog();
  }
}

function renderHeaderState() {
  const proj = getActiveVillageProject();
  const tag = document.getElementById('nav-project-tag');
  if (proj) {
    tag.textContent = proj.name;
    tag.hidden = false;
  } else {
    tag.textContent = '';
    tag.hidden = true;
  }
}

function renderFilterOptions() {
  const projSel = document.getElementById('project-filter');
  const prevProj = state.project;
  projSel.replaceChildren(
    el('option', { value: '' }, 'All projects'),
    ...state.projects.map((p) =>
      el('option', { value: p.slug, selected: p.slug === prevProj }, `${p.name} (${p.slug})`),
    ),
  );

  const planSel = document.getElementById('kanban-plan-filter');
  planSel.replaceChildren(
    el('option', { value: '' }, 'All plans'),
    ...state.plans.map((pl) =>
      el('option', { value: pl.id, selected: pl.id === state.kanbanPlan }, pl.title || pl.id),
    ),
  );

  const areas = [...state.allAreas].toSorted();
  const areaSel = document.getElementById('kanban-area-filter');
  areaSel.replaceChildren(
    el('option', { value: '' }, 'All areas'),
    ...areas.map((a) => el('option', { value: a, selected: a === state.kanbanArea }, a)),
  );
}

/* ---------- VIEW 1: WORLD MAP (Q5, Q6) ---------- */
function renderWorldMap() {
  const emptyBox = document.getElementById('world-empty');
  const mapFrame = document.getElementById('world-map-frame');
  const directorySec = document.getElementById('world-directory');
  const statsRoot = document.getElementById('world-stats');
  const nodesRoot = document.getElementById('world-nodes');
  const dirList = document.getElementById('world-directory-list');
  const dirCount = document.getElementById('world-directory-count');

  let totalRemaining = 0;
  let totalOpenQ = 0;
  let totalCrit = 0;
  const projectSummaries = state.projects.map((p) => {
    const totals = projectTaskTotals(p.slug);
    totalRemaining += totals.remaining;
    totalOpenQ += totals.openQCount;
    totalCrit += totals.critical;
    return { project: p, totals };
  });

  statsRoot.replaceChildren(
    el('div', { class: 'stat-badge' }, el('strong', {}, String(state.projects.length)), el('span', {}, 'project villages')),
    el('div', { class: 'stat-badge' }, el('strong', {}, String(totalRemaining)), el('span', {}, 'tasks remaining')),
    el(
      'div',
      { class: `stat-badge${totalCrit > 0 ? ' is-alert' : ''}` },
      el('strong', {}, String(totalOpenQ)),
      el('span', {}, totalCrit > 0 ? `waiting (${totalCrit} critical)` : 'waiting questions'),
    ),
  );

  if (state.projects.length === 0) {
    emptyBox.hidden = false;
    mapFrame.hidden = false;
    directorySec.hidden = true;
    const firstSlot = WORLD_SLOTS[0];
    nodesRoot.replaceChildren(
      el(
        'button',
        {
          type: 'button',
          class: 'world-add-pin',
          id: 'world-map-add-city-pin',
          style: { left: `${firstSlot.x}%`, top: `${firstSlot.y}%` },
          'aria-label': `Add a new city at ${firstSlot.name}`,
          onClick: () => openAddCityDialog(),
        },
        el('span', { class: 'world-add-plus', 'aria-hidden': 'true' }, '+'),
        el(
          'span',
          { class: 'world-add-label' },
          el('span', { class: 'world-add-title' }, 'Add City'),
          el('span', { class: 'world-add-sub' }, firstSlot.name),
        ),
      ),
    );
    dirList.replaceChildren();
    return;
  }

  emptyBox.hidden = true;
  mapFrame.hidden = false;
  directorySec.hidden = false;

  /* Q6 = A: Up to 6 verified clearings on world-map.jpg + All Settlements directory strip below. */
  const pinned = projectSummaries.slice(0, WORLD_SLOTS.length);
  const pins = pinned.map(({ project: p, totals: t }, idx) => {
    const slot = WORLD_SLOTS[idx];
    const layout = getVillageLayout(p.slug);
    const isAlert = t.critical > 0 || t.blocked > 0;
    const fillClass = isAlert ? 'settlers-bar-fill is-blocked' : 'settlers-bar-fill';
    const leadType = layout.buildings.find((b) => b.type === 'forge')?.type || layout.buildings[0]?.type || 'posthouse';
    const leadSprite = getBlueprint(leadType).sprite;
    const taskMeta = t.total > 0 ? `${t.done}/${t.total} · ${t.remaining} left` : '0/0 · No tasks yet';

    return el(
      'button',
      {
        type: 'button',
        class: `world-settlement${isAlert ? ' is-alert' : ''}`,
        style: { left: `${slot.x}%`, top: `${slot.y}%` },
        'aria-label': `Enter ${p.name} Village (${taskMeta})`,
        onClick: () => enterProjectVillage(p.slug),
      },
      el(
        'div',
        { class: 'world-settlement-top' },
        el('img', { class: 'world-mini-sprite', src: leadSprite, alt: '' }),
        el(
          'div',
          {},
          el('div', { class: 'world-settlement-name' }, p.name),
          el('div', { class: 'world-settlement-sub' }, p.type || p.slug),
        ),
      ),
      el(
        'div',
        { class: 'settlers-bar', 'aria-hidden': 'true' },
        el('div', { class: fillClass, style: { width: `${t.pct}%` } }),
      ),
      el(
        'div',
        { class: 'world-settlement-meta' },
        el('span', { class: 'mono-meta' }, taskMeta),
        t.openQCount > 0
          ? el('span', { class: `pill${t.critical > 0 ? ' pill-critical' : ''}` }, `${t.openQCount} Q`)
          : el('span', { class: 'pill pill-rec' }, `${t.activeCount} active`),
      ),
      isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
    );
  });

  const nextSlot = WORLD_SLOTS[pinned.length];
  const addPin = el(
    'button',
    {
      type: 'button',
      class: nextSlot ? 'world-add-pin' : 'world-add-pin is-corner',
      id: 'world-map-add-city-pin',
      style: nextSlot ? { left: `${nextSlot.x}%`, top: `${nextSlot.y}%` } : {},
      'aria-label': nextSlot ? `Add a new city at ${nextSlot.name}` : 'Add a new city',
      onClick: () => openAddCityDialog(),
    },
    el('span', { class: 'world-add-plus', 'aria-hidden': 'true' }, '+'),
    el(
      'span',
      { class: 'world-add-label' },
      el('span', { class: 'world-add-title' }, 'Add City'),
      el('span', { class: 'world-add-sub' }, nextSlot ? nextSlot.name : 'Generate ink CLI'),
    ),
  );
  nodesRoot.replaceChildren(...pins, addPin);

  dirCount.textContent =
    state.projects.length > WORLD_SLOTS.length
      ? `${WORLD_SLOTS.length} pinned on map · all ${state.projects.length} listed below`
      : `${state.projects.length} settlement${state.projects.length === 1 ? '' : 's'}`;

  const dirCards = projectSummaries.map(({ project: p, totals: t }) => {
    const isAlert = t.critical > 0 || t.blocked > 0;
    const fillClass = isAlert ? 'settlers-bar-fill is-blocked' : 'settlers-bar-fill';
    const taskMeta = t.total > 0 ? `${t.done}/${t.total} · ${t.remaining} left` : '0/0 · No tasks yet';

    return el(
      'button',
      {
        type: 'button',
        class: `world-dir-card${isAlert ? ' is-alert' : ''}`,
        onClick: () => enterProjectVillage(p.slug),
      },
      el(
        'div',
        { class: 'world-dir-top' },
        el('span', { class: 'world-dir-name' }, p.name),
        t.openQCount > 0
          ? el('span', { class: `pill${t.critical > 0 ? ' pill-critical' : ''}` }, `${t.openQCount} Q`)
          : el('span', { class: 'pill' }, p.slug),
      ),
      el(
        'div',
        { class: 'settlers-bar', 'aria-hidden': 'true' },
        el('div', { class: fillClass, style: { width: `${t.pct}%` } }),
      ),
      el(
        'div',
        { class: 'world-settlement-meta' },
        el('span', { class: 'mono-meta' }, taskMeta),
        t.blocked > 0 ? el('span', { class: 'pill pill-blocked' }, `${t.blocked} blocked`) : null,
      ),
      isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
    );
  });
  dirList.replaceChildren(...dirCards);
}

/* ---------- WORLD MAP: ADD CITY CLI GENERATOR DIALOG ---------- */
function slugifyCityName(raw) {
  return String(raw ?? '')
    .trim()
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

function cliToken(value) {
  const str = String(value ?? '');
  if (/^[A-Za-z0-9._/@:-]+$/.test(str)) return str;
  if (str.startsWith('~/')) {
    const rest = str.slice(2);
    if (/^[A-Za-z0-9._/@:-]+$/.test(rest)) return str;
    return `~/${shellQuote(rest)}`;
  }
  return shellQuote(str);
}

function buildAddCityCommand() {
  const name = document.getElementById('ac-name')?.value.trim() ?? '';
  const pathVal = document.getElementById('ac-path')?.value.trim() || '.';
  const rawSlug = document.getElementById('ac-slug')?.value.trim() ?? '';
  const typeVal = document.getElementById('ac-type')?.value.trim() ?? '';
  const orchVal = document.getElementById('ac-orchestrator')?.value.trim() ?? '';
  const specsDirVal = document.getElementById('ac-specs-dir')?.value.trim() ?? '';

  const derivedSlug = rawSlug || slugifyCityName(name);
  const parts = ['ink', 'project', 'add', cliToken(pathVal)];

  if (name) {
    parts.push('--name', cliToken(name));
  }
  if (derivedSlug) {
    parts.push('--slug', cliToken(derivedSlug));
  }
  if (typeVal) {
    parts.push('--type', cliToken(typeVal));
  }
  if (orchVal) {
    parts.push('--orchestrator', cliToken(orchVal));
  }
  if (specsDirVal) {
    parts.push('--specs-dir', cliToken(specsDirVal));
  }
  return parts.join(' ');
}

function updateAddCityPreview() {
  const out = document.getElementById('ac-output');
  const statusEl = document.getElementById('ac-copy-status');
  if (out) out.value = buildAddCityCommand();
  if (statusEl) statusEl.textContent = '';
}

function openAddCityDialog() {
  const dialog = document.getElementById('add-city-dialog');
  if (!dialog) return;
  const errEl = document.getElementById('ac-form-error');
  if (errEl) errEl.hidden = true;
  updateAddCityPreview();
  if (!dialog.open) dialog.showModal();
  const browseBtn = document.getElementById('ac-browse-btn');
  if (browseBtn) browseBtn.focus();
}

async function pickFolderIntoAddCity() {
  const browseBtn = document.getElementById('ac-browse-btn');
  const statusEl = document.getElementById('ac-copy-status');
  const errEl = document.getElementById('ac-form-error');
  const metaEl = document.getElementById('ac-detect-meta');
  if (errEl) errEl.hidden = true;
  if (browseBtn) browseBtn.disabled = true;
  if (statusEl) statusEl.textContent = 'Opening native folder picker…';

  try {
    const res = await apiFetch('/v1/system/pick-folder', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    if (res.cancelled || !res.path) {
      if (statusEl) statusEl.textContent = '';
      return;
    }
    const pathEl = document.getElementById('ac-path');
    const nameEl = document.getElementById('ac-name');
    const slugEl = document.getElementById('ac-slug');
    const typeEl = document.getElementById('ac-type');
    const specsEl = document.getElementById('ac-specs-dir');
    if (pathEl) pathEl.value = res.path;
    if (nameEl && res.name) nameEl.value = res.name;
    if (slugEl && res.slug) slugEl.value = res.slug;
    if (typeEl && res.type) typeEl.value = res.type;
    if (specsEl && res.specs_dir) specsEl.value = res.specs_dir;
    if (metaEl) {
      const pills = [
        res.is_git ? el('span', { class: 'pill pill-rec' }, 'git repo') : null,
        res.type ? el('span', { class: 'pill pill-agent' }, res.type) : null,
        res.specs_dir ? el('span', { class: 'pill pill-muted' }, res.specs_dir) : null,
      ].filter(Boolean);
      metaEl.hidden = pills.length === 0;
      metaEl.replaceChildren(...pills);
    }
    updateAddCityPreview();
    if (statusEl) statusEl.textContent = `Selected ${res.path}`;
  } catch (err) {
    if (errEl) {
      errEl.textContent = err?.message || 'Could not open folder picker — paste the path manually.';
      errEl.hidden = false;
    }
    if (statusEl) statusEl.textContent = '';
  } finally {
    if (browseBtn) browseBtn.disabled = false;
  }
}

async function pickFolderIntoMissionCwd() {
  const btn = document.getElementById('m-cwd-browse-btn');
  const cwdEl = document.getElementById('m-cwd');
  if (btn) btn.disabled = true;
  try {
    const res = await apiFetch('/v1/system/pick-folder', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    if (!res.cancelled && res.path && cwdEl) {
      cwdEl.value = res.path;
      updateMissionPreview(true);
    }
  } catch (err) {
    showBanner(`Folder picker failed: ${err.message}`, 'error');
  } finally {
    if (btn) btn.disabled = false;
  }
}

async function submitAddCityAndInstall(e) {
  e.preventDefault();
  const pathVal = document.getElementById('ac-path')?.value.trim() ?? '';
  const nameVal = document.getElementById('ac-name')?.value.trim() ?? '';
  const rawSlug = document.getElementById('ac-slug')?.value.trim() ?? '';
  const typeVal = document.getElementById('ac-type')?.value.trim() ?? '';
  const orchVal = document.getElementById('ac-orchestrator')?.value.trim() ?? '';
  const specsDirVal = document.getElementById('ac-specs-dir')?.value.trim() ?? '';
  const runInstaller = Boolean(document.getElementById('ac-install-skills')?.checked);
  const errEl = document.getElementById('ac-form-error');
  const statusEl = document.getElementById('ac-copy-status');
  const addBtn = document.getElementById('ac-add-btn');

  if (!pathVal || pathVal === '.') {
    if (errEl) {
      errEl.textContent = 'Pick a folder with Browse… or enter the absolute path to your repository.';
      errEl.hidden = false;
    }
    document.getElementById('ac-path')?.focus();
    return;
  }

  const slug = rawSlug || slugifyCityName(nameVal || pathVal.split('/').pop() || 'project');
  if (errEl) errEl.hidden = true;
  if (addBtn) addBtn.disabled = true;
  if (statusEl) statusEl.textContent = 'Registering project…';

  try {
    const proj = await apiFetch('/v1/projects', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        slug,
        name: nameVal || slug,
        path: pathVal,
        specs_dir: specsDirVal || undefined,
        orchestrator: orchVal || undefined,
        type: typeVal || undefined,
      }),
    });

    let installSummary = '';
    if (runInstaller) {
      if (statusEl) statusEl.textContent = 'Installing AgentInk skills…';
      const inst = await apiFetch(`/v1/projects/${encodeURIComponent(proj.slug)}/install`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sync_skills: true, create_specs_dir: true }),
      });
      installSummary = ` · installer synced ${inst.skills_changed} skill files (${(inst.targets ?? []).join(', ') || 'agents'})`;
    }

    await refreshAll();
    showBanner(`Added project ${proj.name} (${proj.slug})${installSummary}.`);
    document.getElementById('add-city-dialog')?.close();
  } catch (err) {
    if (errEl) {
      errEl.textContent = err?.message || 'Failed to register project.';
      errEl.hidden = false;
    }
    if (statusEl) statusEl.textContent = '';
  } finally {
    if (addBtn) addBtn.disabled = false;
  }
}

async function copyAddCityCommand(e) {
  e.preventDefault();
  const out = document.getElementById('ac-output');
  const statusEl = document.getElementById('ac-copy-status');
  const cmd = buildAddCityCommand();
  if (out) out.value = cmd;

  let copied = false;
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(cmd);
      copied = true;
    }
  } catch {
    copied = false;
  }

  if (!copied && out) {
    out.focus();
    out.select();
    try {
      copied = document.execCommand('copy');
    } catch {
      copied = false;
    }
  }

  if (statusEl) {
    statusEl.textContent = copied ? 'Copied CLI command to clipboard.' : 'Selected above — press Cmd/Ctrl+C to copy.';
  }
}

/* ---------- VIEW 2: PROJECT VILLAGE + SETTLERS HUD + BUILD MODE ---------- */
function renderVillageView() {
  const proj = getActiveVillageProject();
  const emptyBox = document.getElementById('village-empty');
  const workspace = document.getElementById('village-workspace');
  const paletteBar = document.getElementById('build-palette-bar');
  const buildBtn = document.getElementById('toggle-build-btn');
  const garrisonBtn = document.getElementById('open-garrison-btn');

  if (!proj) {
    document.getElementById('village-heading').textContent = 'Project Village';
    document.getElementById('hud-project-type').hidden = true;
    document.getElementById('hud-progress-fill').style.width = '0%';
    document.getElementById('hud-progress-text').textContent = '0/0 · No tasks yet';
    emptyBox.hidden = false;
    workspace.hidden = true;
    paletteBar.hidden = true;
    buildBtn.disabled = true;
    garrisonBtn.disabled = false;
    return;
  }

  emptyBox.hidden = true;
  workspace.hidden = false;
  buildBtn.disabled = false;
  garrisonBtn.disabled = false;

  const layout = getVillageLayout(proj.slug);
  const totals = projectTaskTotals(proj.slug);

  document.getElementById('village-heading').textContent = `${proj.name} Village`;
  const typePill = document.getElementById('hud-project-type');
  if (proj.type) {
    typePill.textContent = proj.type;
    typePill.hidden = false;
  } else {
    typePill.hidden = true;
  }

  const fill = document.getElementById('hud-progress-fill');
  fill.style.width = `${totals.pct}%`;
  fill.className = `settlers-bar-fill${totals.blocked > 0 || totals.critical > 0 ? ' is-blocked' : ''}`;
  document.getElementById('hud-progress-text').textContent =
    totals.total > 0
      ? `${totals.done}/${totals.total} tasks done · ${totals.remaining} remaining (${layout.buildings.length} buildings)`
      : `0/0 · No tasks yet (${layout.buildings.length} buildings)`;

  buildBtn.classList.toggle('btn-build-on', state.buildMode);
  buildBtn.setAttribute('aria-pressed', String(state.buildMode));
  document.getElementById('toggle-build-label').textContent = state.buildMode ? 'Done Building' : 'Build Village';

  paletteBar.hidden = !state.buildMode;
  if (state.buildMode) {
    renderBuildPalette();
  }

  renderIsoPixelVillage(proj, layout);
  renderBuildingInspector(proj, layout);
}

function renderBuildPalette() {
  for (const btn of document.querySelectorAll('[data-tool]')) {
    const active = btn.dataset.tool === state.buildTool;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-pressed', String(active));
  }

  const inst = document.getElementById('build-instruction');
  if (state.buildTool === 'place') {
    inst.textContent = 'Pick a building blueprint below, then click any highlighted tile on the island to place it.';
  } else if (state.buildTool === 'move') {
    inst.textContent = state.movingBuildingId
      ? 'Now click any open highlighted tile on the island to relocate the selected building.'
      : 'Click any existing building to pick it up, then click its destination tile.';
  } else if (state.buildTool === 'road') {
    inst.textContent = 'Click any open tile to paint or clear warm ochre village roads.';
  } else if (state.buildTool === 'remove') {
    inst.textContent = 'Click any building to demolish it (use Reset Layout anytime to restore defaults).';
  }

  const strip = document.getElementById('blueprint-strip');
  strip.hidden = state.buildTool !== 'place';
  strip.replaceChildren(
    ...BUILDING_CATALOG.map((bp) =>
      el(
        'button',
        {
          type: 'button',
          class: `blueprint-card${state.selectedBlueprint === bp.type ? ' is-picked' : ''}`,
          'aria-pressed': String(state.selectedBlueprint === bp.type),
          onClick: () => {
            state.selectedBlueprint = bp.type;
            state.buildTool = 'place';
            renderVillageView();
          },
        },
        el('img', { class: 'blueprint-thumb', src: bp.sprite, alt: '' }),
        el(
          'span',
          {},
          el('span', { class: 'blueprint-name' }, bp.name),
          el('span', { class: 'blueprint-role' }, bp.role),
        ),
      ),
    ),
  );
}

function buildBuildingNode(proj, layout, bld, leftPct, topPct, zIndex) {
  const bp = getBlueprint(bld.type);
  const m = getBuildingMetrics(proj, bld);
  const isSelected = state.selectedBuildingId === bld.id;
  const isMoving = state.movingBuildingId === bld.id;
  const isAlert = m.blocked;

  const statClass = isAlert
    ? 'overhead-stat is-alert'
    : m.queued
      ? 'overhead-stat is-todo'
      : m.count === 0 && m.kind !== 'garrison'
        ? 'overhead-stat is-empty'
        : 'overhead-stat';
  const barFillClass = isAlert
    ? 'settlers-bar-fill is-blocked'
    : m.queued
      ? 'settlers-bar-fill is-gold'
      : 'settlers-bar-fill';

  return el(
    'button',
    {
      type: 'button',
      class: `iso-building${isSelected ? ' is-selected' : ''}${isMoving ? ' is-moving' : ''}${isAlert ? ' is-alert' : ''}`,
      dataset: { buildingId: bld.id, buildingType: bld.type },
      style: { left: `${leftPct}%`, top: `${topPct}%`, zIndex: String(zIndex) },
      'aria-label': `${bld.label} (${bp.role}) — ${m.badgeText}`,
      onClick: (e) => {
        e.stopPropagation();
        onBuildingClick(proj, layout, bld);
      },
    },
    el(
      'div',
      { class: 'settlers-overhead' },
      el(
        'div',
        { class: 'overhead-top' },
        el('span', { class: 'overhead-name' }, bld.label),
        el('span', { class: statClass }, m.badgeText),
      ),
      m.total > 0 || m.kind === 'inbox'
        ? el(
            'div',
            { class: 'settlers-bar', 'aria-hidden': 'true' },
            el('div', { class: barFillClass, style: { width: `${m.pct}%` } }),
          )
        : m.queued
          ? el('span', { class: 'scaffolding-tag' }, 'Queued')
          : null,
      isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
    ),
    m.working && bp.smoke ? el('span', { class: 'work-smoke', 'aria-hidden': 'true' }) : null,
    m.working && bp.smoke ? el('span', { class: 'work-smoke s2', 'aria-hidden': 'true' }) : null,
    m.activeMissions?.length
      ? el(
          'div',
          { class: 'village-agent-avatars', 'aria-label': `${m.activeMissions.length} active agent mission(s)` },
          ...m.activeMissions.slice(0, 3).map((ms) =>
            el(
              'span',
              {
                class: `agent-avatar-badge is-${ms.status}${isWaitingMission(ms) ? ' is-waiting' : ''}`,
                title: `${ms.profile} (${missionActivityLabel(ms) || ms.status})${ms.spec_id ? ` · ${ms.spec_id}` : ''}`,
              },
              el('span', { class: 'agent-avatar-dot', 'aria-hidden': 'true' }),
              el('span', {}, ms.spec_id ? `${ms.profile}:${ms.spec_id}` : ms.profile),
            ),
          ),
        )
      : null,
    el('img', { class: 'building-sprite', src: bp.sprite, alt: '' }),
  );
}

function renderIsoPixelVillage(proj, layout) {
  const stage = document.getElementById('village-stage');
  const tw = 124;
  const th = 58;
  const originX = 800;
  const originY = 228;

  const toScreen = (gx, gy) => ({
    x: originX + (gx - gy) * (tw / 2),
    y: originY + (gx + gy) * (th / 2),
  });

  const occupied = new Map();
  for (const b of layout.buildings) {
    occupied.set(`${b.gx},${b.gy}`, b);
  }
  const roadSet = new Set(layout.roads || []);

  const svg = svgEl('svg', {
    class: 'iso-grid-svg',
    viewBox: '0 0 1600 900',
    preserveAspectRatio: 'xMidYMid slice',
    'aria-hidden': String(!state.buildMode),
  });

  for (let gy = 0; gy < GRID_SIZE; gy += 1) {
    for (let gx = 0; gx < GRID_SIZE; gx += 1) {
      const key = `${gx},${gy}`;
      const c = toScreen(gx, gy);
      const top = `${c.x},${c.y - th / 2}`;
      const right = `${c.x + tw / 2},${c.y}`;
      const bot = `${c.x},${c.y + th / 2}`;
      const left = `${c.x - tw / 2},${c.y}`;
      const isOcc = occupied.has(key);

      if (roadSet.has(key)) {
        const inset = `${c.x},${c.y - th * 0.42} ${c.x + tw * 0.42},${c.y} ${c.x},${c.y + th * 0.42} ${c.x - tw * 0.42},${c.y}`;
        svg.append(svgEl('polygon', { points: inset, class: 'iso-tile-road-decal', 'pointer-events': 'none' }));
      }

      const canPlaceHere =
        state.buildMode &&
        (state.buildTool === 'place' || (state.buildTool === 'move' && Boolean(state.movingBuildingId))) &&
        !isOcc;
      const canRoadHere = state.buildMode && state.buildTool === 'road' && !isOcc;

      if (canPlaceHere || canRoadHere) {
        const poly = svgEl('polygon', {
          points: `${top} ${right} ${bot} ${left}`,
          class: 'iso-tile is-clickable',
          'data-tile': key,
          tabindex: '0',
          role: 'button',
          'aria-label':
            state.buildTool === 'road'
              ? `Toggle road on tile ${gx},${gy}`
              : state.buildTool === 'move'
                ? `Move building to tile ${gx},${gy}`
                : `Place building on tile ${gx},${gy}`,
        });
        poly.addEventListener('click', () => onIsoTileClick(proj, layout, gx, gy));
        poly.addEventListener('keydown', (e) => {
          if (e.key === 'Enter') onIsoTileClick(proj, layout, gx, gy);
          if (e.key === ' ') e.preventDefault();
        });
        poly.addEventListener('keyup', (e) => {
          if (e.key === ' ') onIsoTileClick(proj, layout, gx, gy);
        });
        svg.append(poly);
      }
    }
  }

  const buildingNodes = layout.buildings.map((b) => {
    const pt = toScreen(b.gx, b.gy);
    const leftPct = (pt.x / 1600) * 100;
    const topPct = ((pt.y + 10) / 900) * 100;
    return buildBuildingNode(proj, layout, b, leftPct, topPct, b.gx + b.gy + 12);
  });

  stage.replaceChildren(
    el(
      'div',
      { class: 'iso-board-wrap' },
      el('img', {
        class: 'iso-island-img',
        src: '/assets/img/pixel-island-empty.jpg',
        alt: `Isometric pixel-art floating island for ${proj.name} Village`,
      }),
      el('div', { class: 'iso-board' }, svg, ...buildingNodes),
    ),
  );
}

function onBuildingClick(proj, layout, bld) {
  if (!state.buildMode) {
    state.selectedBuildingId = bld.id;
    renderVillageView();
    if (bld.type === 'garrison') {
      openMissionDialog(proj);
    }
    return;
  }

  if (state.buildTool === 'remove') {
    layout.buildings = layout.buildings.filter((b) => b.id !== bld.id);
    if (state.selectedBuildingId === bld.id) {
      state.selectedBuildingId = layout.buildings[0]?.id || null;
    }
    if (state.movingBuildingId === bld.id) {
      state.movingBuildingId = null;
    }
    saveVillageLayout(proj.slug, layout);
    showBanner(`Demolished "${bld.label}" in ${proj.name} Village.`);
    renderVillageView();
    return;
  }

  if (state.buildTool === 'move') {
    state.movingBuildingId = state.movingBuildingId === bld.id ? null : bld.id;
    state.selectedBuildingId = bld.id;
    renderVillageView();
    return;
  }

  state.selectedBuildingId = bld.id;
  renderVillageView();
}

function onIsoTileClick(proj, layout, gx, gy) {
  const cx = clampGridCoord(gx);
  const cy = clampGridCoord(gy);
  const key = `${cx},${cy}`;
  const occupiedBy = layout.buildings.find((b) => b.gx === cx && b.gy === cy);

  if (state.buildTool === 'road') {
    if (occupiedBy) {
      showBanner(`Tile (${cx}, ${cy}) is occupied by "${occupiedBy.label}".`);
      return;
    }
    const idx = layout.roads.indexOf(key);
    if (idx >= 0) layout.roads.splice(idx, 1);
    else layout.roads.push(key);
    saveVillageLayout(proj.slug, layout);
    renderVillageView();
    return;
  }

  if (state.buildTool === 'move' && state.movingBuildingId) {
    const bld = layout.buildings.find((b) => b.id === state.movingBuildingId);
    if (!bld) return;
    if (bld.gx === cx && bld.gy === cy) {
      state.movingBuildingId = null;
      renderVillageView();
      return;
    }
    if (occupiedBy) {
      showBanner(`Tile (${cx}, ${cy}) is already occupied by "${occupiedBy.label}".`);
      return;
    }
    bld.gx = cx;
    bld.gy = cy;
    state.movingBuildingId = null;
    saveVillageLayout(proj.slug, layout);
    showBanner(`Moved "${bld.label}" to tile (${cx}, ${cy}).`);
    renderVillageView();
    return;
  }

  if (state.buildTool === 'place') {
    if (occupiedBy) {
      showBanner(`Tile (${cx}, ${cy}) is already occupied by "${occupiedBy.label}".`);
      return;
    }
    if (layout.buildings.length >= MAX_BUILDINGS_PER_VILLAGE) {
      showBanner(`Village limit reached (${MAX_BUILDINGS_PER_VILLAGE} buildings). Demolish one before placing more.`);
      return;
    }
    const bp = getBlueprint(state.selectedBlueprint);
    const newBld = {
      id: `b-${bp.type}-${Date.now().toString(36)}`,
      type: bp.type,
      label: bp.name,
      gx: cx,
      gy: cy,
      filterArea: '',
    };
    layout.buildings.push(newBld);
    state.selectedBuildingId = newBld.id;
    saveVillageLayout(proj.slug, layout);
    showBanner(`Constructed "${newBld.label}" at tile (${cx}, ${cy}). Customize it in the inspector.`);
    renderVillageView();
  }
}

function renderBuildingInspector(proj, layout) {
  const root = document.getElementById('building-inspector');
  const bld = layout.buildings.find((b) => b.id === state.selectedBuildingId) || layout.buildings[0];
  if (!bld) {
    root.replaceChildren(
      el('div', { class: 'empty-state' }, 'No buildings placed yet. Turn on Build Village to construct your settlement.'),
    );
    return;
  }

  const bp = getBlueprint(bld.type);
  const m = getBuildingMetrics(proj, bld);

  const renameInput = el('input', {
    id: 'inspector-rename-input',
    type: 'text',
    class: 'text-input',
    value: bld.label,
    maxlength: '48',
  });
  const areaInput =
    bp.kind === 'area'
      ? el('input', {
          id: 'inspector-area-input',
          type: 'text',
          class: 'text-input',
          value: bld.filterArea || '',
          placeholder: 'Area or #tag (e.g. web, ocr)',
          maxlength: '64',
        })
      : null;
  const stagesInput =
    bp.kind === 'stage'
      ? el('input', {
          id: 'inspector-stages-input',
          type: 'text',
          class: 'text-input',
          value: (bld.boundStages ?? []).join(', '),
          placeholder: 'Optional custom stages (e.g. triage, investigate)',
          maxlength: '160',
        })
      : null;

  const saveEdit = () => {
    const val = renameInput.value.trim();
    if (val) bld.label = val;
    if (areaInput) bld.filterArea = areaInput.value.trim();
    if (stagesInput) {
      bld.boundStages = stagesInput.value
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
        .slice(0, 12);
    }
    saveVillageLayout(proj.slug, layout);
    showBanner(`Updated "${bld.label}" in ${proj.name} Village.`);
    renderVillageView();
  };

  const editBox = el(
    'div',
    { class: 'inspector-edit-box' },
    el('label', { for: 'inspector-rename-input', class: 'field-label' }, 'Building Name'),
    el(
      'div',
      { class: 'inspector-edit-row' },
      renameInput,
      el('button', { type: 'button', id: 'inspector-save-btn', class: 'btn btn-quiet btn-xs', onClick: saveEdit }, 'Save'),
    ),
    areaInput ? el('label', { for: 'inspector-area-input', class: 'field-label' }, 'Bound Area / Tag') : null,
    areaInput ? el('div', { class: 'inspector-edit-row' }, areaInput) : null,
    stagesInput ? el('label', { for: 'inspector-stages-input', class: 'field-label' }, 'Bound Workflow Stages') : null,
    stagesInput ? el('div', { class: 'inspector-edit-row' }, stagesInput) : null,
    el('span', { class: 'mono-meta' }, `Tile (${bld.gx}, ${bld.gy}) · ${bp.role}`),
  );

  const items = [];
  if (m.kind === 'garrison') {
    items.push(
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-primary',
          onClick: () => openMissionDialog(proj),
        },
        'Open Garrison Mission Dispatch',
      ),
    );
    for (const ms of (m.missions ?? []).slice(0, 6)) {
      items.push(renderMissionRow(ms));
    }
  } else if (m.kind === 'inbox') {
    if (!m.questions.length) {
      items.push(el('div', { class: 'empty-state' }, 'No open owner questions in this village.'));
    } else {
      for (const q of m.questions) {
        items.push(
          el(
            'button',
            {
              type: 'button',
              class: `inspector-item${q.critical ? ' is-critical' : ''}`,
              onClick: () => openQuestionDialog(q.question_id),
            },
            el(
              'div',
              { class: 'inspector-item-top' },
              el('span', { class: 'pill' }, q.kind),
              q.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : el('span', { class: 'pill' }, 'Answer'),
            ),
            el('div', { class: 'inspector-item-title' }, ...renderInlineMarkdown(q.title)),
            q.spec_id ? el('span', { class: 'mono-meta' }, `Spec ${q.spec_id}`) : null,
          ),
        );
      }
    }
  } else if (!m.specs.length) {
    items.push(el('div', { class: 'empty-state' }, 'No specs currently assigned to this building.'));
  } else {
    for (const sp of m.specs) {
      const taskLabel = sp.tasks_total > 0 ? `${sp.tasks_done}/${sp.tasks_total}` : '0/0';
      items.push(
        el(
          'button',
          {
            type: 'button',
            class: `inspector-item${sp.status === 'blocked' ? ' is-critical' : ''}`,
            onClick: () => openSpecDialog(sp.project, sp.id),
          },
          el(
            'div',
            { class: 'inspector-item-top' },
            el('span', { class: 'spec-card-id' }, sp.id),
            sp.archived
              ? el('span', { class: 'pill pill-rec' }, 'archived')
              : el('span', { class: `pill${sp.status === 'blocked' ? ' pill-blocked' : ''}` }, `${sp.column} · ${taskLabel}`),
          ),
          el('div', { class: 'inspector-item-title' }, ...renderInlineMarkdown(sp.title)),
        ),
      );
    }
  }

  const actions = el(
    'div',
    { class: 'inspector-actions' },
    el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        onClick: () => {
          selectProjectFilter(proj.slug);
          void refreshAll().then(() => switchView('kanban'));
        },
      },
      'Open Quest Board',
    ),
    el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        onClick: () => {
          selectProjectFilter(proj.slug);
          void refreshAll().then(() => switchView('inbox'));
        },
      },
      'Open Inbox',
    ),
  );

  root.replaceChildren(
    el(
      'div',
      { class: 'inspector-head' },
      el(
        'div',
        {},
        el('div', { class: 'inspector-kicker' }, bp.role),
        el('h2', { class: 'inspector-title' }, bld.label),
      ),
      el('img', { class: 'inspector-sprite-preview', src: bp.sprite, alt: '' }),
    ),
    el('p', { class: 'inspector-desc' }, bp.desc),
    editBox,
    el('div', { class: 'inspector-list' }, ...items),
    actions,
  );
}

/* ---------- GARRISON MISSION DISPATCH MODAL (Q4, Q7, INK-4) ---------- */
function newMissionKey() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `ui-${crypto.randomUUID()}`;
  }
  return `ui-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function renderMissionRow(ms) {
  const active = isActiveMission(ms);
  const launchOn = Boolean(state.hubStatus?.agent_launch_enabled);
  const statusClass =
    ms.status === 'running' || ms.status === 'launching' || ms.status === 'queued'
      ? 'pill pill-rec'
      : ms.status === 'failed'
        ? 'pill pill-blocked'
        : 'pill';

  return el(
    'div',
    { class: `mission-card is-${ms.status}`, dataset: { missionId: ms.mission_id } },
    el(
      'div',
      { class: 'mission-card-top' },
      el('span', { class: statusClass }, ms.status),
      missionActivityLabel(ms)
        ? el('span', { class: `pill pill-activity is-${ms.activity_state}${isWaitingMission(ms) ? ' is-waiting' : ''}` }, missionActivityLabel(ms))
        : null,
      el('span', { class: 'pill pill-agent' }, ms.profile || 'agy'),
      ms.spec_id ? el('span', { class: 'spec-card-id' }, ms.spec_id) : null,
      el('span', { class: 'mono-meta' }, ms.runtime_kind || 'rex'),
    ),
    ms.prompt ? el('div', { class: 'mission-card-prompt' }, ms.prompt.slice(0, 120)) : null,
    ms.reason ? el('div', { class: 'mono-meta mission-card-reason' }, ms.reason) : null,
    el(
      'div',
      { class: 'mission-card-actions' },
      el(
        'button',
        { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => openMissionTimeline(ms) },
        'Timeline',
      ),
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          onClick: () => {
            document.getElementById('mission-dialog')?.close();
            missionsController.selectRun(ms.mission_id);
            switchView('missions');
          },
        },
        'Missions',
      ),
      active
        ? el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              disabled: !launchOn || ms.status !== 'running',
              onClick: () => void focusMission(ms.mission_id),
            },
            'Focus in Rex',
          )
        : null,
      active
        ? el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              disabled: !launchOn,
              onClick: () => void stopMission(ms.mission_id),
            },
            'Stop',
          )
        : null,
    ),
  );
}

async function focusMission(missionId) {
  try {
    const res = await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/focus`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
    });
    showBanner(res.hint || `Focused mission ${missionId} in Rex.`);
  } catch (err) {
    showBanner(`Could not focus mission: ${err.message}`, 'error');
  }
}

async function sendMissionInput(missionId, payload) {
  const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
  const body = isKey
    ? { key: payload.key.trim() }
    : { text: payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '') };
  try {
    await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/input`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    showBanner(isKey ? `Sent key (${body.key}) to agent.` : 'Sent message to agent.');
    await refreshAll();
    return true;
  } catch (err) {
    showBanner(`Could not send message: ${err.message}`, 'error');
    return false;
  }
}

async function stopMission(missionId) {
  try {
    await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/stop`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
    });
    showBanner(`Stopped mission ${missionId}.`);
    await refreshAll();
    renderMissionHistoryInDialog();
  } catch (err) {
    showBanner(`Could not stop mission: ${err.message}`, 'error');
  }
}

function selectedMissionProject() {
  const slug = document.getElementById('m-project')?.value || '';
  if (!slug) return null;
  return (state.projects ?? []).find((p) => p.slug === slug) || null;
}

function syncMissionProjectOptions(selectedSlug) {
  const sel = document.getElementById('m-project');
  if (!sel) return;
  const chosen = selectedSlug && (state.projects ?? []).some((p) => p.slug === selectedSlug) ? selectedSlug : '';
  sel.replaceChildren(
    el('option', { value: '', selected: chosen === '' }, 'Global / standalone (no project)'),
    ...(state.projects ?? []).map((p) => el('option', { value: p.slug, selected: p.slug === chosen }, p.name)),
  );
}

function renderMissionDialogMeta(proj, cwdText = '') {
  const metaEl = document.getElementById('m-dialog-meta');
  if (!metaEl) return;
  if (proj) {
    metaEl.replaceChildren(
      el('span', { class: 'pill pill-rec' }, proj.name),
      proj.type ? el('span', { class: 'pill pill-agent' }, proj.type) : null,
      cwdText || proj.path ? el('span', { class: 'mono-meta' }, cwdText || proj.path) : null,
    );
  } else {
    metaEl.replaceChildren(
      el('span', { class: 'pill pill-rec' }, 'Global (standalone)'),
      cwdText ? el('span', { class: 'mono-meta' }, cwdText) : el('span', { class: 'mono-meta' }, '<data>/missions'),
    );
  }
}

function renderMissionHistoryInDialog() {
  const listEl = document.getElementById('m-missions-list');
  if (!listEl) return;
  const proj = selectedMissionProject();
  const rows = proj
    ? missionsForProject(proj.slug)
    : (state.missions ?? []).filter((m) => !m.project);
  if (!rows.length) {
    listEl.replaceChildren(
      el('span', { class: 'mono-meta' }, proj ? 'No missions recorded for this project yet.' : 'No standalone global missions yet.'),
    );
    return;
  }
  listEl.replaceChildren(...rows.slice(0, 8).map(renderMissionRow));
}

function getAvailableMissionProfiles() {
  return state.hubStatus?.agent_profiles?.length
    ? state.hubStatus.agent_profiles
    : [
        { id: 'agy', label: 'Antigravity CLI', default_model: 'gemini-4-neon-high', default_effort: 'high' },
        { id: 'claude', label: 'Claude Code', default_model: 'opus', default_effort: 'high', allowed_models: ['opus', 'fable', 'sonnet', 'haiku'], allowed_efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
      ];
}

function applySelectedMissionProfileDefaults(force = false) {
  const profiles = getAvailableMissionProfiles();
  const profSel = document.getElementById('m-profile');
  const prof = profiles.find((p) => p.id === profSel?.value) || profiles[0];
  if (!prof) return;

  const modelInput = document.getElementById('m-model');
  const modelList = document.getElementById('m-model-list');
  const allowedModels = prof.allowed_models?.length
    ? prof.allowed_models
    : [prof.default_model].filter(Boolean);
  if (modelList) {
    modelList.replaceChildren(...allowedModels.map((m) => el('option', { value: m })));
  }
  if (modelInput) {
    const cur = modelInput.value.trim();
    const disallowed = prof.allowed_models?.length && cur && !prof.allowed_models.includes(cur);
    if (force || !cur || disallowed) {
      modelInput.value = prof.default_model || prof.allowed_models?.[0] || '';
    }
  }

  const effortSel = document.getElementById('m-effort');
  if (effortSel) {
    const allowedEfforts = prof.allowed_efforts?.length
      ? prof.allowed_efforts
      : ['none', 'low', 'medium', 'high', 'xhigh', 'max'];
    const curEff = effortSel.value;
    const fallbackEff = allowedEfforts.includes('high') ? 'high' : allowedEfforts[0];
    const nextEff = force || !allowedEfforts.includes(curEff)
      ? (prof.default_effort && allowedEfforts.includes(prof.default_effort) ? prof.default_effort : fallbackEff)
      : curEff;
    effortSel.replaceChildren(
      ...allowedEfforts.map((ef) => el('option', { value: ef, selected: ef === nextEff }, ef)),
    );
  }
}

function syncMissionWorkflowOptions(proj) {
  const wfSel = document.getElementById('m-workflow');
  if (!wfSel) return;
  const wf = proj ? workflowForProject(proj.slug) : DEFAULT_WORKFLOW;
  const opts = [];
  if (wf.id && wf.id !== 'spec-flow') {
    opts.push({ value: wf.id, label: `${wf.label || wf.id} (${wf.id})` });
  }
  opts.push(
    { value: 'Single Mission', label: 'Single Mission (standalone)' },
    { value: 'spec-flow', label: 'spec-flow (structured spec)' },
    { value: 'Research Only', label: 'Research Only' },
    { value: 'Code Review', label: 'Code Review' },
    { value: 'Bug Investigation', label: 'Bug Investigation' },
  );
  const preferred = wf.id && wf.id !== 'spec-flow' ? wf.id : (wfSel.value || 'Single Mission');
  const selectedVal = opts.some((o) => o.value === preferred) ? preferred : opts[0].value;
  wfSel.replaceChildren(
    ...opts.map((o) => el('option', { value: o.value, selected: o.value === selectedVal }, o.label)),
  );
}

function syncMissionProfilesAndBanner(forceDefaults = false) {
  const profSel = document.getElementById('m-profile');
  const profiles = getAvailableMissionProfiles();
  if (profSel) {
    const prev = profSel.value;
    const chosen = profiles.some((p) => p.id === prev) ? prev : profiles[0].id;
    profSel.replaceChildren(
      ...profiles.map((p) =>
        el('option', { value: p.id, selected: p.id === chosen }, `${p.label || p.id} (${p.id})`),
      ),
    );
  }
  applySelectedMissionProfileDefaults(forceDefaults);

  const launchOn = Boolean(state.hubStatus?.agent_launch_enabled);
  const maxActive = state.hubStatus?.max_active_missions || 4;
  const banner = document.getElementById('m-launch-banner');
  if (banner) {
    banner.textContent = launchOn
      ? `Live Rex dispatch enabled (max ${maxActive} concurrent missions). Copy fallback also available.`
      : 'Live Rex dispatch is OFF (start inkd with --enable-agent-launch). Copy Command / Copy Brief fallback stays active.';
    banner.classList.toggle('is-live-on', launchOn);
  }

  const launchBtn = document.getElementById('m-launch-btn');
  if (launchBtn) {
    launchBtn.disabled = false;
    launchBtn.setAttribute('aria-disabled', String(!launchOn));
    launchBtn.classList.toggle('is-disabled-hint', !launchOn);
    launchBtn.title = launchOn ? 'Launch agent directly in Rex' : 'Start inkd with --enable-agent-launch to enable live launch';
  }
}

function syncMissionFormatButtons() {
  for (const btn of document.querySelectorAll('[data-mission-format]')) {
    const active = btn.dataset.missionFormat === state.garrisonFormat;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-pressed', String(active));
  }
  const copyBtn = document.getElementById('m-copy-btn');
  if (copyBtn) {
    copyBtn.textContent = state.garrisonFormat === 'agy' ? 'Copy Command' : 'Copy Brief';
  }
}

function readMissionFormInputs() {
  const rawPrompt = document.getElementById('m-prompt')?.value.trim() ?? '';
  return {
    project: document.getElementById('m-project')?.value || '',
    cwd: document.getElementById('m-cwd')?.value.trim() ?? '',
    profile: document.getElementById('m-profile')?.value || 'agy',
    prompt: missionDialogAttachments ? missionDialogAttachments.compose(rawPrompt) : rawPrompt,
    workflow: document.getElementById('m-workflow')?.value || 'Single Mission',
    model: document.getElementById('m-model')?.value.trim() ?? '',
    effort: document.getElementById('m-effort')?.value || 'high',
    tags: normalizeTags(document.getElementById('m-tags')?.value ?? ''),
    skipPermissions: Boolean(document.getElementById('m-skip-permissions')?.checked),
  };
}

function missionPreviewSignature(proj, f) {
  return JSON.stringify({
    slug: proj?.slug || '',
    cwd: f.cwd,
    profile: f.profile,
    model: f.model,
    effort: f.effort,
    workflow: f.workflow,
    prompt: f.prompt,
    tags: f.tags,
    skipPermissions: Boolean(f.skipPermissions),
  });
}

function buildMissionOutput(proj) {
  const f = readMissionFormInputs();
  if (!f.prompt) {
    return { ok: false, error: 'Enter a mission goal / prompt before copying.', text: '' };
  }

  const sig = missionPreviewSignature(proj, f);
  const preview = state.missionPreview;
  const freshPreview = preview && state.missionPreviewSig === sig ? preview : null;
  const preamble = preview?.preamble && state.missionPreviewProj === (proj?.slug || '') ? `${preview.preamble}\n\n` : '';

  if (state.garrisonFormat === 'brief') {
    if (freshPreview?.brief_preview) {
      return { ok: true, error: '', text: freshPreview.brief_preview };
    }
    const headerParts = ['Mission', proj?.slug || 'global', f.workflow, f.model || 'default', f.effort];
    if (f.tags.length) headerParts.push(f.tags.join(' '));
    return { ok: true, error: '', text: `${preamble}[${headerParts.join(' | ')}]\n${f.prompt}` };
  }

  const targetPath = f.cwd || proj?.path?.trim() || freshPreview?.cwd?.trim() || '';
  if (freshPreview?.command_preview) {
    const prefix = targetPath ? `cd ${shellQuote(targetPath)} && ` : '';
    return { ok: true, error: '', text: `${prefix}${freshPreview.command_preview}` };
  }

  const tagSegment = f.tags.length ? ` | ${f.tags.join(' ')}` : '';
  const fullBrief = `${preamble}[${f.workflow}${tagSegment}] ${f.prompt}`;
  const modelPart = f.model ? ` --model ${shellQuote(f.model)}` : '';
  const effortPart = f.effort ? ` --effort ${shellQuote(f.effort)}` : '';
  const skipPermPart = f.skipPermissions && (f.profile === 'agy' || f.profile === 'claude') ? ' --dangerously-skip-permissions' : '';
  // agy takes the prompt as --prompt-interactive=<p>; Claude Code and other CLIs take it positionally after "--".
  const promptPart = f.profile === 'agy' ? ` --prompt-interactive=${shellQuote(fullBrief)}` : ` -- ${shellQuote(fullBrief)}`;
  const prefix = targetPath ? `cd ${shellQuote(targetPath)} && ` : '';
  const cmd = `${prefix}${shellQuote(f.profile)}${modelPart}${effortPart}${skipPermPart}${promptPart}`;
  return { ok: true, error: '', text: cmd };
}

function renderMissionSkillsPreview(preview) {
  const box = document.getElementById('m-skills-preview');
  if (!box) return;
  const items = preview?.items ?? [];
  const warnings = preview?.warnings ?? [];
  if (!items.length && !warnings.length) {
    box.hidden = true;
    box.replaceChildren();
    return;
  }

  const children = [];
  if (items.length) {
    children.push(
      el('div', { class: 'field-label' }, `Read-first context injected (${items.length})`),
      el(
        'ul',
        { class: 'mission-skills-list' },
        ...items.map((it) =>
          el(
            'li',
            {},
            el('span', { class: 'pill pill-agent' }, it.kind),
            ' ',
            el('code', { class: 'md-code' }, it.path),
            it.label ? ` — ${it.label}` : '',
          ),
        ),
      ),
    );
  }
  for (const w of warnings) {
    children.push(el('div', { class: 'mission-skill-warning', role: 'alert' }, `Warning: ${w}`));
  }

  box.hidden = false;
  box.replaceChildren(...children);
}

let missionPreviewTimer = null;
let missionPreviewSeq = 0;

function scheduleMissionServerPreview() {
  state.missionIdempKey = newMissionKey();
  if (missionPreviewTimer) clearTimeout(missionPreviewTimer);
  missionPreviewTimer = setTimeout(() => {
    void fetchMissionServerPreview();
  }, 220);
}

async function fetchMissionServerPreview() {
  const proj = selectedMissionProject();
  const f = readMissionFormInputs();
  const sig = missionPreviewSignature(proj, f);
  const seq = ++missionPreviewSeq;
  const endpoint = proj ? `/v1/projects/${encodeURIComponent(proj.slug)}/missions/preview` : '/v1/missions/preview';

  try {
    const resp = await apiFetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        cwd: f.cwd || undefined,
        profile: f.profile,
        model: f.model,
        effort: f.effort,
        workflow: f.workflow,
        prompt: f.prompt,
        tags: f.tags.map((t) => t.replace(/^#/, '')),
        skip_permissions: f.skipPermissions || undefined,
      }),
    });
    if (seq !== missionPreviewSeq) return;
    state.missionPreview = resp;
    state.missionPreviewSig = sig;
    state.missionPreviewProj = proj?.slug || '';
    state.missionPreviewError = '';
    state.missionPreviewStatus = 0;
    renderMissionDialogMeta(proj, f.cwd || resp?.cwd || '');
    renderMissionSkillsPreview(resp);
    updateMissionPreview(false);
  } catch (err) {
    if (seq !== missionPreviewSeq) return;
    state.missionPreview = null;
    state.missionPreviewSig = '';
    state.missionPreviewError = err?.message || 'Preview failed';
    state.missionPreviewStatus = err?.status || 0;
    renderMissionSkillsPreview(null);
    updateMissionPreview(false);
  }
}

function updateMissionPreview(triggerServer = true) {
  const proj = selectedMissionProject();
  const outEl = document.getElementById('m-output');
  const errEl = document.getElementById('m-form-error');
  if (triggerServer) {
    state.missionPreviewSig = '';
    state.missionPreviewError = '';
    state.missionPreviewStatus = 0;
  }
  const result = buildMissionOutput(proj);

  if (result.ok) {
    outEl.value = result.text;
    if (state.missionPreviewError) {
      errEl.textContent = state.missionPreviewError;
      errEl.hidden = false;
    } else {
      errEl.hidden = true;
    }
  } else {
    outEl.value = '';
    if (state.missionPreviewError) {
      errEl.textContent = state.missionPreviewError;
      errEl.hidden = false;
    } else if (document.getElementById('m-prompt').value.trim()) {
      errEl.textContent = result.error;
      errEl.hidden = false;
    } else {
      errEl.hidden = true;
    }
  }

  if (triggerServer) {
    scheduleMissionServerPreview();
  }
  return result;
}

function openMissionDialog(proj, opts = {}) {
  const target = opts.allowGlobal ? proj || null : proj || getActiveVillageProject() || null;

  state.missionIdempKey = newMissionKey();
  state.missionPreview = null;
  state.missionPreviewSig = '';
  state.missionPreviewProj = target?.slug || '';
  state.missionPreviewError = '';

  const dialog = document.getElementById('mission-dialog');
  syncMissionProjectOptions(target?.slug || '');
  const cwdEl = document.getElementById('m-cwd');
  if (cwdEl) {
    cwdEl.value = '';
    cwdEl.placeholder = target?.path ? `${target.path} (project default)` : '/path/to/dir or leave blank for <data>/missions';
  }
  renderMissionDialogMeta(target);
  missionDialogAttachments?.clear();
  document.getElementById('m-form-error').hidden = true;
  document.getElementById('m-copy-status').textContent = '';

  syncMissionWorkflowOptions(target);
  syncMissionProfilesAndBanner(true);
  syncMissionFormatButtons();
  renderMissionHistoryInDialog();
  updateMissionPreview(true);

  if (!dialog.open) dialog.showModal();
  document.getElementById('m-prompt')?.focus();
}

function showMissionFormError(msg, focusEl = null) {
  const errEl = document.getElementById('m-form-error');
  const statusEl = document.getElementById('m-copy-status');
  if (errEl) {
    errEl.textContent = msg;
    errEl.hidden = false;
    if (typeof errEl.scrollIntoView === 'function') {
      errEl.scrollIntoView({ block: 'nearest' });
    }
  }
  if (statusEl) {
    statusEl.textContent = 'Launch failed — see error above.';
  }
  showBanner(msg, 'error');
  if (focusEl && typeof focusEl.focus === 'function') {
    focusEl.focus();
  }
}

async function submitMissionLaunch() {
  const proj = selectedMissionProject();
  const errEl = document.getElementById('m-form-error');
  const statusEl = document.getElementById('m-copy-status');
  const launchBtn = document.getElementById('m-launch-btn');
  const f = readMissionFormInputs();

  if (!Boolean(state.hubStatus?.agent_launch_enabled)) {
    showMissionFormError('Live Rex dispatch is disabled. Start inkd with --enable-agent-launch (or use Copy Command / Copy Brief).');
    return;
  }

  if (!f.prompt) {
    showMissionFormError('Enter a mission goal / prompt before launching.', document.getElementById('m-prompt'));
    return;
  }

  errEl.hidden = true;
  statusEl.textContent = 'Launching in Rex…';
  if (launchBtn) launchBtn.disabled = true;

  if (!state.missionIdempKey) {
    state.missionIdempKey = newMissionKey();
  }

  const endpoint = proj ? `/v1/projects/${encodeURIComponent(proj.slug)}/missions` : '/v1/missions';

  try {
    const m = await apiFetch(endpoint, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        cwd: f.cwd || undefined,
        profile: f.profile,
        model: f.model,
        effort: f.effort,
        workflow: f.workflow,
        prompt: f.prompt,
        tags: f.tags.map((t) => t.replace(/^#/, '')),
        idempotency_key: state.missionIdempKey,
        skip_permissions: f.skipPermissions || undefined,
      }),
    });
    state.missionIdempKey = newMissionKey();
    statusEl.textContent = `Launched ${m.mission_id} (${m.status}).`;
    showBanner(`Launched ${m.profile} mission in Rex${proj ? ` for ${proj.name}` : ' (Global)'}.`);
    missionsController.selectRun(m.mission_id);
    await refreshAll();
    renderMissionHistoryInDialog();
    if (state.view === 'missions') {
      document.getElementById('m-prompt').value = '';
      missionDialogAttachments?.clear();
      document.getElementById('mission-dialog')?.close();
    }
  } catch (err) {
    // Reset idempotency_key on failure so retry after starting Rex launches cleanly.
    state.missionIdempKey = newMissionKey();
    const detail = err?.status ? `${err.message} (HTTP ${err.status})` : (err?.message || 'Mission launch failed.');
    showMissionFormError(detail);
  } finally {
    syncMissionProfilesAndBanner();
  }
}

async function submitMissionCopy(event) {
  event.preventDefault();
  const proj = selectedMissionProject();
  const errEl = document.getElementById('m-form-error');
  const statusEl = document.getElementById('m-copy-status');
  const outEl = document.getElementById('m-output');

  const f = readMissionFormInputs();
  if (f.prompt && state.missionPreviewSig !== missionPreviewSignature(proj, f)) {
    if (missionPreviewTimer) {
      clearTimeout(missionPreviewTimer);
      missionPreviewTimer = null;
    }
    await fetchMissionServerPreview();
  }

  const result = buildMissionOutput(proj);
  if (state.missionPreviewError && state.missionPreviewStatus >= 400 && state.missionPreviewStatus < 500) {
    errEl.textContent = state.missionPreviewError;
    errEl.hidden = false;
    statusEl.textContent = '';
    return;
  }
  if (!result.ok) {
    errEl.textContent = result.error;
    errEl.hidden = false;
    statusEl.textContent = '';
    return;
  }

  if (state.missionPreviewError) {
    errEl.textContent = state.missionPreviewError;
    errEl.hidden = false;
  } else {
    errEl.hidden = true;
  }
  outEl.value = result.text;

  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(result.text);
      statusEl.textContent = 'Copied to clipboard.';
      showBanner(`Copied Garrison ${state.garrisonFormat === 'agy' ? 'command' : 'brief'} for ${proj?.name || 'project'}.`);
      return;
    }
  } catch {
    // Fall through to selectable readonly textarea fallback.
  }

  outEl.focus();
  outEl.select();
  let copied = false;
  try {
    copied = document.execCommand('copy');
  } catch {
    copied = false;
  }
  statusEl.textContent = copied ? 'Copied to clipboard.' : 'Selected above — press Cmd/Ctrl+C to copy.';
}

/* ---------- VIEW 3: WOOD & PARCHMENT QUEST BOARD (Workflow-agnostic) ---------- */
function renderWorkflowColumns(workflow, specs) {
  const stages = workflowStagesForSpecs(workflow, specs);
  const byCol = groupItems(specs, (s) => {
    const st = findWorkflowStage(workflow, s.column || 'Backlog');
    return st ? st.id : workflow.otherStage.id;
  });

  return stages.map((stage) => {
    const cards = byCol[stage.id] ?? [];
    const allowDrop = !stage.synthetic;

    const colNode = el(
      'section',
      {
        class: 'kanban-col',
        dataset: { column: stage.label, stageId: stage.id },
        onDragover: allowDrop
          ? (e) => {
              e.preventDefault();
              colNode.classList.add('is-drop-target');
            }
          : null,
        onDragleave: allowDrop ? () => colNode.classList.remove('is-drop-target') : null,
        onDrop: allowDrop
          ? async (e) => {
              e.preventDefault();
              colNode.classList.remove('is-drop-target');
              const raw = e.dataTransfer?.getData('application/json');
              if (!raw) return;
              try {
                const payload = JSON.parse(raw);
                if (payload.column === stage.label || payload.column === stage.id) return;
                await apiFetch(
                  `/v1/projects/${encodeURIComponent(payload.project)}/specs/${encodeURIComponent(payload.id)}/move`,
                  {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ spec_hash: payload.spec_hash, column: stage.id }),
                  },
                );
                clearBannerIfKind('error');
                await refreshAll();
              } catch (err) {
                showBanner(`Could not move card: ${err.message}`, 'error');
                await refreshAll();
              }
            }
          : null,
      },
      el(
        'div',
        { class: 'kanban-col-head' },
        el('h2', { class: 'kanban-col-title' }, stage.label),
        el('span', { class: 'pill' }, String(cards.length)),
      ),
      ...cards.map((sp) =>
        el(
          'button',
          {
            type: 'button',
            class: `spec-card${sp.status === 'blocked' ? ' is-blocked' : ''}`,
            draggable: 'true',
            onClick: () => openSpecDialog(sp.project, sp.id),
            onDragstart: (e) => {
              e.dataTransfer?.setData(
                'application/json',
                JSON.stringify({ project: sp.project, id: sp.id, spec_hash: sp.spec_hash, column: sp.column }),
              );
            },
          },
          el(
            'div',
            { class: 'spec-card-top' },
            el('span', { class: 'spec-card-id' }, sp.id),
            sp.status === 'blocked' ? el('span', { class: 'pill pill-blocked' }, 'blocked') : null,
          ),
          el('div', { class: 'spec-card-title' }, ...renderInlineMarkdown(sp.title)),
          sp.summary ? el('p', { class: 'spec-card-summary' }, ...renderInlineMarkdown(sp.summary)) : null,
          el(
            'div',
            { class: 'spec-card-foot' },
            sp.tasks_total > 0 ? el('span', { class: 'pill' }, `${sp.tasks_done}/${sp.tasks_total}`) : null,
            sp.open_questions > 0 ? el('span', { class: 'pill pill-critical' }, `${sp.open_questions} Q`) : null,
            sp.level ? el('span', { class: 'mono-meta' }, sp.level) : null,
            sp.area ? el('span', { class: 'pill' }, sp.area) : null,
            ...visibleSpecTags(sp.tags)
              .slice(0, 3)
              .map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
          ),
        ),
      ),
    );
    return colNode;
  });
}

function renderKanban() {
  const board = document.getElementById('kanban-board');
  const sub = document.getElementById('quest-workflow-sub');

  if (state.project) {
    const wf = workflowForProject(state.project);
    board.classList.remove('is-grouped-bands');
    if (sub) {
      sub.textContent = `${wf.label} workflow (${wf.stages.length} stages) · Drag cards between columns to advance work.`;
    }
    const nodes = [];
    if (wf.error) {
      nodes.push(el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${wf.error}`));
    }
    board.replaceChildren(...nodes, ...renderWorkflowColumns(wf, state.specs));
    renderSideQuests();
    return;
  }

  // All projects selected: group by distinct workflow so custom boards render with their own columns.
  const projectSlugs = state.projects.length
    ? state.projects.map((p) => p.slug)
    : [...new Set(state.specs.map((s) => s.project))];
  const groups = new Map();
  for (const slug of projectSlugs) {
    const wf = workflowForProject(slug);
    const key = wf.error ? `${wf.id}::err::${slug}` : wf.id;
    if (!groups.has(key)) {
      groups.set(key, { workflow: wf, projects: [], specs: [] });
    }
    groups.get(key).projects.push(slug);
  }
  for (const sp of state.specs) {
    const wf = workflowForProject(sp.project);
    const key = wf.error ? `${wf.id}::err::${sp.project}` : wf.id;
    if (!groups.has(key)) {
      groups.set(key, { workflow: wf, projects: [sp.project], specs: [] });
    }
    groups.get(key).specs.push(sp);
  }

  if (groups.size <= 1) {
    const only = [...groups.values()][0]?.workflow || DEFAULT_WORKFLOW;
    board.classList.remove('is-grouped-bands');
    if (sub) {
      sub.textContent = `${only.label} workflow · Drag cards between columns to move specs.`;
    }
    const nodes = [];
    if (only.error) {
      nodes.push(el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${only.error}`));
    }
    board.replaceChildren(...nodes, ...renderWorkflowColumns(only, state.specs));
    renderSideQuests();
    return;
  }

  board.classList.add('is-grouped-bands');
  if (sub) {
    sub.textContent = `All projects (${groups.size} workflows) · Grouped by project workflow definition.`;
  }

  const bands = [...groups.values()].map((g) =>
    el(
      'section',
      { class: 'kanban-band', dataset: { workflow: g.workflow.id } },
      el(
        'div',
        { class: 'kanban-band-head' },
        el('h2', { class: 'section-heading' }, g.workflow.label),
        el('span', { class: 'mono-meta' }, `${g.projects.join(', ')} · ${g.specs.length} card${g.specs.length === 1 ? '' : 's'}`),
      ),
      g.workflow.error
        ? el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${g.workflow.error}`)
        : null,
      el('div', { class: 'kanban-board' }, ...renderWorkflowColumns(g.workflow, g.specs)),
    ),
  );

  board.replaceChildren(...bands);
  renderSideQuests();
}

function renderSideQuests() {
  const strip = document.getElementById('side-quests-strip');
  const row = document.getElementById('side-quests-row');
  const countEl = document.getElementById('side-quests-count');

  const openQs = state.worldPendingInbox.filter((q) => !state.project || q.project === state.project);
  if (!openQs.length) {
    strip.hidden = true;
    row.replaceChildren();
    return;
  }

  strip.hidden = false;
  countEl.textContent = `${openQs.length} open`;
  row.replaceChildren(
    ...openQs.slice(0, 6).map((q) =>
      el(
        'button',
        {
          type: 'button',
          class: `side-quest-pill-card${q.critical ? ' is-critical' : ''}`,
          onClick: () => openQuestionDialog(q.question_id),
        },
        el(
          'div',
          { class: 'inspector-item-top' },
          el('span', { class: 'pill' }, q.kind),
          q.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : el('span', { class: 'mono-meta' }, q.project),
        ),
        el('div', { class: 'inspector-item-title' }, ...renderInlineMarkdown(q.title)),
        q.spec_id ? el('span', { class: 'mono-meta' }, `Spec ${q.spec_id}`) : null,
      ),
    ),
  );
}

/* ---------- VIEW 4: INBOX ---------- */
const inboxReplyDrafts = new Map();
const inboxReplySending = new Set();

function replaceInboxContent(root, nodes) {
  const active = document.activeElement;
  let focusSnap = null;
  if (active && root.contains(active) && active.classList.contains('inbox-waiting-input')) {
    focusSnap = {
      missionId: active.dataset.missionId || '',
      start: active.selectionStart,
      end: active.selectionEnd,
    };
  }

  root.replaceChildren(...nodes);

  if (focusSnap?.missionId) {
    const restored = root.querySelector(`.inbox-waiting-input[data-mission-id="${CSS.escape(focusSnap.missionId)}"]`);
    if (restored && !restored.disabled) {
      restored.focus({ preventScroll: true });
      if (typeof focusSnap.start === 'number' && typeof focusSnap.end === 'number') {
        restored.setSelectionRange(focusSnap.start, focusSnap.end);
      }
    }
  }
}

function renderInbox() {
  const root = document.getElementById('inbox-sections');
  const waiting = renderWaitingMissions();
  if (!state.inbox.length) {
    replaceInboxContent(root, [...(waiting ? [waiting] : []), el('div', { class: 'empty-state' }, 'No questions in this view.')]);
    return;
  }

  const keyFor = (row) => {
    switch (state.groupBy) {
      case 'spec':
        return row.spec_id ? `Spec ${row.spec_id}` : 'General / No spec';
      case 'area':
        return row.area ? `Area: ${row.area}` : 'General area';
      case 'plan':
        return row.plan_id ? `Plan: ${row.plan_id}` : 'Unplanned / Ad-hoc';
      case 'project':
        return `Project: ${row.project}`;
      default:
        return 'All Questions';
    }
  };

  const grouped = groupItems(state.inbox, keyFor);
  const sections = Object.entries(grouped).map(([heading, rows]) => {
    const pendingRows = rows.filter((r) => isPendingQuestionStatus(r.status));
    return el(
      'section',
      { class: 'inbox-group' },
      el(
        'div',
        { class: 'inbox-group-header' },
        el('h2', { class: 'inbox-group-title' }, heading),
        el(
          'div',
          { class: 'inbox-group-actions' },
          pendingRows.length > 1
            ? el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  title: `Withdraw all ${pendingRows.length} open questions in ${heading}`,
                  onClick: () => void withdrawQuestions(pendingRows, heading),
                },
                'Withdraw all',
              )
            : null,
          el('span', { class: 'pill' }, String(rows.length)),
        ),
      ),
      ...rows.map((row) => {
        const pending = isPendingQuestionStatus(row.status);
        return el(
          'div',
          { class: `inbox-item${row.critical ? ' is-critical' : ''}` },
          el(
            'button',
            {
              type: 'button',
              class: `inbox-row${row.critical ? ' is-critical' : ''}`,
              onClick: () => openQuestionDialog(row.question_id),
            },
            el(
              'div',
              {},
              el('span', { class: 'inbox-row-title' }, ...renderInlineMarkdown(row.title)),
              el(
                'div',
                { class: 'inbox-row-meta' },
                el('span', { class: 'pill' }, row.kind),
                row.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : null,
                row.spec_id ? el('span', { class: 'pill pill-agent' }, row.spec_id) : null,
                row.area ? el('span', { class: 'pill' }, row.area) : null,
                row.plan_id ? el('span', { class: 'pill' }, row.plan_id) : null,
                ...(row.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
                el('span', { class: 'mono-meta' }, `${row.project} · ${row.status}`),
              ),
            ),
            el('span', { class: 'pill' }, pending ? 'Answer' : 'View'),
          ),
          pending
            ? el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs inbox-withdraw',
                  title: 'Withdraw this stale question (removes it from the inbox)',
                  'aria-label': `Withdraw question: ${row.title}`,
                  onClick: () => void withdrawQuestions([row], row.spec_id || row.project),
                },
                'Withdraw',
              )
            : null,
        );
      }),
    );
  });

  replaceInboxContent(root, [...(waiting ? [waiting] : []), ...sections]);
}

async function submitInboxMissionReply(missionId, payload) {
  const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
  const text = payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '');
  if ((!isKey && !text.trim()) || inboxReplySending.has(missionId)) return;
  inboxReplySending.add(missionId);
  renderInbox();
  try {
    const ok = await sendMissionInput(missionId, isKey ? { key: payload.key.trim() } : text);
    if (ok && !isKey) inboxReplyDrafts.delete(missionId);
  } finally {
    inboxReplySending.delete(missionId);
    renderInbox();
  }
}

/* A mission waiting on the owner: not a question (no QuestionAsked, nothing
   for the e-ink page), so it has inline chat reply + Focus + Timeline and no
   Withdraw; it leaves when its state changes or it ends. */
function renderWaitingMissions() {
  const rows = waitingMissions();
  if (!rows.length) return null;
  const launchOn = Boolean(state.hubStatus?.agent_launch_enabled);
  return el(
    'section',
    { class: 'inbox-group inbox-waiting' },
    el(
      'div',
      { class: 'inbox-group-header' },
      el('h2', { class: 'inbox-group-title' }, 'Agents waiting on you'),
      el('span', { class: 'pill' }, String(rows.length)),
    ),
    ...rows.map((ms) => {
      const canSend = launchOn && ms.status === 'running';
      const isSending = inboxReplySending.has(ms.mission_id);
      const needsPerm = ms.activity_state === 'awaiting_permission';
      const permSpec = needsPerm ? permissionQuickActions(ms.profile, ms.activity_tool) : null;
      const inputId = `inbox-reply-${ms.mission_id}`;
      const textarea = el('textarea', {
        id: inputId,
        class: 'mission-chat-input is-compact inbox-waiting-input',
        rows: '1',
        disabled: !canSend || isSending,
        dataset: { missionId: ms.mission_id },
        placeholder: permSpec
          ? permSpec.placeholder
          : 'Reply directly to agent… (Enter to send, Shift+Enter for new line)',
        onInput: (e) => {
          inboxReplyDrafts.set(ms.mission_id, e.currentTarget.value);
        },
      });
      textarea.value = inboxReplyDrafts.get(ms.mission_id) ?? '';

      const quickButtons = permSpec && canSend
        ? permSpec.buttons.map((b) =>
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: isSending,
                onClick: () => void submitInboxMissionReply(ms.mission_id, b.payload),
              },
              b.label,
            ),
          )
        : [];

      const replyForm = el(
        'form',
        {
          class: 'inbox-waiting-chat',
          onSubmit: (e) => {
            e.preventDefault();
            void submitInboxMissionReply(ms.mission_id, textarea.value);
          },
        },
        el('label', { for: inputId, class: 'sr-only' }, `Reply to ${ms.profile || 'agent'} mission`),
        el(
          'div',
          { class: 'mission-chat-input-row' },
          textarea,
          ...quickButtons,
          el(
            'button',
            {
              type: 'submit',
              class: 'btn btn-primary btn-xs',
              disabled: !canSend || isSending,
            },
            isSending ? 'Sending…' : 'Send',
          ),
        ),
      );
      bindImeSafeEnterSubmit(textarea, replyForm);

      return el(
        'div',
        { class: 'inbox-item is-waiting', dataset: { missionId: ms.mission_id } },
        el(
          'div',
          { class: 'inbox-waiting-top' },
          el(
            'div',
            { class: 'inbox-row' },
            el(
              'div',
              {},
              el('span', { class: 'inbox-row-title' }, missionActivityLabel(ms)),
              el(
                'div',
                { class: 'inbox-row-meta' },
                el('span', { class: 'pill pill-agent' }, ms.profile || 'agy'),
                ms.spec_id ? el('span', { class: 'pill' }, ms.spec_id) : null,
                ms.prompt ? el('span', { class: 'mono-meta' }, ms.prompt.slice(0, 80)) : null,
                el('span', { class: 'mono-meta' }, ms.project),
              ),
            ),
          ),
          el(
            'div',
            { class: 'inbox-waiting-actions' },
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => {
                  missionsController.selectRun(ms.mission_id);
                  switchView('missions');
                },
              },
              'Open in Missions',
            ),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: !launchOn || ms.status !== 'running',
                title: launchOn ? 'Open this agent in Rex' : 'Live launch is off on this hub',
                onClick: () => void focusMission(ms.mission_id),
              },
              'Focus',
            ),
            el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => openMissionTimeline(ms) }, 'Timeline'),
          ),
        ),
        canSend ? replyForm : null,
      );
    }),
  );
}

const PENDING_QUESTION_STATUSES = new Set(['asked', 'rendered', 'published', 'received', 'confirming']);

function isPendingQuestionStatus(status) {
  return PENDING_QUESTION_STATUSES.has(status);
}

/* Withdraw = append QuestionWithdrawn; the question leaves every inbox view and
   an agent polling `ink answer` sees status "withdrawn". */
async function withdrawQuestions(rows, label) {
  if (!rows.length) return;
  const prompt = rows.length === 1
    ? `Withdraw this question?\n\n${rows[0].title}`
    : `Withdraw ${rows.length} open questions in ${label}?`;
  if (!window.confirm(`${prompt}\n\nIt disappears from the inbox; an agent waiting on it sees "withdrawn".`)) return;

  let done = 0;
  const failed = [];
  for (const r of rows) {
    try {
      await apiFetch(`/v1/questions/${encodeURIComponent(r.question_id)}/withdraw`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ reason: 'withdrawn from the inbox as stale', actor: 'owner' }),
      });
      done += 1;
    } catch (err) {
      failed.push(`${r.title}: ${err.message}`);
    }
  }

  await refreshAll();
  if (failed.length) {
    showBanner(`Withdrew ${done}; ${failed.length} failed — ${failed[0]}`, 'error');
  } else {
    showBanner(`Withdrew ${done} question${done === 1 ? '' : 's'}.`);
  }
}

/* ---------- VIEW 5: BASE PLANS ---------- */
function renderPlans() {
  const root = document.getElementById('plans-list');
  if (!state.plans.length) {
    root.replaceChildren(el('div', { class: 'empty-state' }, 'No base plans with <!-- spec-queue --> found yet.'));
    return;
  }

  const cards = state.plans.map((pl) =>
    el(
      'article',
      { class: 'plan-card' },
      el(
        'div',
        { class: 'plan-head' },
        el('h2', { class: 'plan-title' }, pl.title || pl.id),
        el('span', { class: 'mono-meta' }, `${pl.done_count}/${pl.total_count} done · ${pl.project}`),
      ),
      el('progress', { class: 'plan-progress', max: Math.max(pl.total_count, 1), value: pl.done_count }),
      el(
        'ol',
        { class: 'plan-queue' },
        ...(pl.items ?? []).map((it) =>
          el(
            'li',
            { class: 'plan-item' },
            it.spec_id && it.status !== 'unopened'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'plan-item-btn',
                    onClick: () => openSpecDialog(pl.project, it.spec_id),
                  },
                  ...renderInlineMarkdown(`${it.ord}. ${it.spec_id} — ${it.title}`),
                )
              : el('span', {}, ...renderInlineMarkdown(`${it.ord}. ${it.spec_id ? `${it.spec_id} — ` : ''}${it.title}`)),
            el(
              'span',
              { class: `pill${it.terminal || it.status === 'done' ? ' pill-rec' : it.status === 'blocked' ? ' pill-blocked' : ''}` },
              it.column || it.status,
            ),
          ),
        ),
      ),
    ),
  );

  root.replaceChildren(...cards);
}

/* ---------- QUESTION SCROLL DIALOG & MULTI-QUESTION ROUNDS (INK-4) ---------- */
function loadAllRoundDrafts() {
  try {
    const raw = sessionStorage.getItem(ROUND_DRAFTS_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') return parsed;
    }
  } catch {
    // Ignore sessionStorage read errors.
  }
  return {};
}

function persistRoundDrafts() {
  try {
    sessionStorage.setItem(ROUND_DRAFTS_KEY, JSON.stringify(state.roundDrafts));
  } catch {
    // Ignore sessionStorage write errors.
  }
}

function clearRoundDrafts(qids) {
  for (const id of qids) {
    delete state.roundDrafts[id];
  }
  persistRoundDrafts();
}

function hasDirtyRoundDrafts() {
  if (state.roundQueue.length <= 1) return false;
  return state.roundQueue.some((row) => Boolean(state.roundDrafts[row.question_id]?.staged));
}

function syncQuestionDirtyGuard() {
  const dialog = document.getElementById('question-dialog');
  if (!dialog) return;
  const dirty = hasDirtyRoundDrafts();
  dialog.setAttribute('closedby', dirty ? 'closerequest' : 'any');
  const warn = document.getElementById('q-dirty-warning');
  if (warn && (!dirty || !state.questionCloseArmed)) {
    warn.hidden = true;
    warn.textContent = '';
  }
}

function armDirtyCloseWarning() {
  state.questionCloseArmed = true;
  const warn = document.getElementById('q-dirty-warning');
  if (warn) {
    warn.textContent =
      'Masz robocze odpowiedzi zapisane dla tej rundy (zachowane w sessionStorage). Kliknij Zamknij lub naciśnij Esc ponownie, aby zamknąć, albo użyj Podsumowania rundy.';
    warn.hidden = false;
  }
  const closeBtn = document.querySelector('#question-dialog .dialog-close');
  if (closeBtn) {
    closeBtn.setAttribute('aria-describedby', 'q-dirty-warning');
    closeBtn.focus();
  }
}

function collectCurrentQuestionDraft() {
  const q = state.activeQuestion;
  const form = document.getElementById('q-answer-form');
  if (!q || !form || form.hidden) return null;

  const fields = {};
  const wordParts = [];

  const stampInput = form.querySelector('input[name="stamp"]:checked');
  let stampVal = null;
  if (stampInput) {
    stampVal = stampInput.value === 'true';
    fields.stamp = { kind: 'stamp', value: stampVal, confidence: 1, confirmed: true };
    wordParts.push(stampVal ? 'Approved' : 'Rejected');
  }

  const choiceInput = form.querySelector('input[name="choice"]:checked');
  const choiceVal = choiceInput ? choiceInput.value : '';
  if (choiceVal) {
    fields.choice = { kind: 'choice', value: choiceVal, confidence: 1, confirmed: true };
    wordParts.push(choiceVal);
  }

  const itemInputs = [...form.querySelectorAll('input[name="item"]')];
  const itemStates = {};
  if (itemInputs.length > 0) {
    const accepted = [];
    for (const inp of itemInputs) {
      itemStates[inp.value] = inp.checked;
      fields[`item_${inp.value}`] = { kind: 'check', value: inp.checked, confidence: 1, confirmed: true };
      if (inp.checked) accepted.push(inp.value);
    }
    wordParts.push(accepted.length ? `Accepted: ${accepted.join(', ')}` : 'None accepted');
  }

  const note = document.getElementById('q-note-input')?.value.trim() ?? '';
  if (note) {
    fields.note = { kind: 'text', value: note, confidence: 1, confirmed: true };
    wordParts.push(note);
  }

  const words = wordParts.join(' — ').trim();
  const hasAny = Boolean(words || stampVal !== null || choiceVal || note);

  return {
    question_id: q.question_id,
    question_rev: q.rev || 1,
    title: q.title,
    critical: Boolean(q.critical),
    stamp: stampVal,
    choice: choiceVal,
    items: itemStates,
    note,
    fields,
    words,
    include: true,
    staged: hasAny,
  };
}

function stageActiveQuestionDraft() {
  if (state.roundQueue.length <= 1 || !state.activeQuestion) return;
  const draft = collectCurrentQuestionDraft();
  if (!draft) return;
  const prev = state.roundDrafts[draft.question_id];
  if (prev && prev.include === false) {
    draft.include = false;
  }
  state.roundDrafts[draft.question_id] = draft;
  state.questionCloseArmed = false;
  persistRoundDrafts();
  renderRoundNavBar();
  syncQuestionDirtyGuard();
}

function buildRoundQueueFor(q) {
  const isAnswered = q.status === 'confirmed' || q.status === 'delivered';
  if (isAnswered) return [];

  let peers = [];
  if (q.round_id) {
    peers = state.worldPendingInbox.filter((r) => r.project === q.project && r.round_id === q.round_id);
  } else if (q.spec_id) {
    peers = state.worldPendingInbox.filter((r) => r.project === q.project && r.spec_id === q.spec_id && !r.round_id);
  }

  if (!peers.some((r) => r.question_id === q.question_id)) {
    peers = [q, ...peers];
  }
  return peers.length > 1 ? peers : [];
}

function renderRoundNavBar() {
  const bar = document.getElementById('q-round-bar');
  if (!bar) return;

  if (state.roundQueue.length <= 1) {
    bar.hidden = true;
    return;
  }

  bar.hidden = false;
  const total = state.roundQueue.length;
  const stagedCount = state.roundQueue.filter((r) => state.roundDrafts[r.question_id]?.staged).length;
  const roundLabel = state.activeQuestion?.round_id ? `Runda ${state.activeQuestion.round_id}` : `Runda ${state.activeQuestion?.spec_id || ''}`;

  document.getElementById('q-round-progress').textContent = state.roundSummaryMode
    ? `${roundLabel} · Podsumowanie`
    : `${roundLabel} · Pytanie ${state.roundIndex + 1} / ${total}`;
  document.getElementById('q-round-staged').textContent = `Zapisane roboczo: ${stagedCount}/${total}`;

  const prevBtn = document.getElementById('q-round-prev-btn');
  const nextBtn = document.getElementById('q-round-next-btn');
  const sumBtn = document.getElementById('q-round-summary-btn');
  if (prevBtn) prevBtn.disabled = state.roundSummaryMode ? false : state.roundIndex <= 0;
  if (nextBtn) nextBtn.disabled = state.roundSummaryMode || state.roundIndex >= total - 1;
  if (sumBtn) {
    sumBtn.textContent = state.roundSummaryMode ? 'Wróć do pytania' : `Podsumowanie rundy (${stagedCount}/${total})`;
  }
}

function renderRoundSummaryPanel() {
  const panel = document.getElementById('q-round-summary');
  const form = document.getElementById('q-answer-form');
  const errBox = document.getElementById('q-form-error');
  if (!panel) return;

  if (!state.roundSummaryMode || state.roundQueue.length <= 1) {
    panel.hidden = true;
    if (form && state.activeQuestion && state.activeQuestion.status !== 'confirmed' && state.activeQuestion.status !== 'delivered') {
      form.hidden = false;
    }
    return;
  }

  if (form) form.hidden = true;
  panel.hidden = false;

  const rows = state.roundQueue.map((row, idx) => {
    const draft = state.roundDrafts[row.question_id];
    const hasAnswer = Boolean(draft?.words);
    const missingStamp = Boolean(row.critical && (draft?.stamp === null || draft?.stamp === undefined));
    const ready = hasAnswer && !missingStamp;
    const checked = ready && (draft?.include !== false);

    return el(
      'div',
      { class: `round-summary-item${missingStamp ? ' is-warn' : ''}` },
      el(
        'label',
        { class: 'round-summary-check' },
        el('input', {
          type: 'checkbox',
          checked,
          disabled: !ready,
          onChange: (e) => {
            if (state.roundDrafts[row.question_id]) {
              state.roundDrafts[row.question_id].include = e.target.checked;
              persistRoundDrafts();
              renderRoundSummaryPanel();
            }
          },
        }),
        el(
          'div',
          { class: 'round-summary-main' },
          el(
            'div',
            { class: 'round-summary-title' },
            `${idx + 1}. ${row.title}`,
            row.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : null,
          ),
          el(
            'div',
            { class: 'mono-meta' },
            missingStamp
              ? 'Brak wymaganego stempla CRITICAL (Approve/Reject) — kliknij Edytuj'
              : hasAnswer
                ? `Odpowiedź: ${draft.words}`
                : 'Brak roboczej odpowiedzi — kliknij Edytuj',
          ),
        ),
      ),
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          onClick: () => {
            state.roundSummaryMode = false;
            state.roundIndex = idx;
            void openQuestionDialog(row.question_id, true);
          },
        },
        'Edytuj',
      ),
    );
  });

  const selectedDrafts = state.roundQueue
    .map((r) => state.roundDrafts[r.question_id])
    .filter((d) => d && d.include !== false && d.words && (!d.critical || typeof d.stamp === 'boolean'));

  const submitBtn = el(
    'button',
    {
      type: 'button',
      id: 'q-round-submit-btn',
      class: 'btn btn-primary',
      disabled: selectedDrafts.length === 0,
      onClick: () => void submitRoundBatch(selectedDrafts),
    },
    `Wyślij całą rundę (${selectedDrafts.length})`,
  );

  panel.replaceChildren(
    el('div', { class: 'pane-kicker' }, 'Podsumowanie rundy — jedna wysyłka'),
    el('p', { class: 'mono-meta' }, 'Wszystkie zaznaczone pytania zostaną potwierdzone atomowo, a sesja agenta dostanie jedno powiadomienie z ID pytań.'),
    el('div', { class: 'round-summary-list' }, ...rows),
    errBox && !errBox.hidden ? el('div', { class: 'form-error', role: 'alert' }, errBox.textContent) : null,
    el(
      'div',
      { class: 'sheet-footer' },
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet',
          onClick: () => {
            state.roundSummaryMode = false;
            renderRoundNavBar();
            renderRoundSummaryPanel();
          },
        },
        'Wróć do pytania',
      ),
      submitBtn,
    ),
  );
}

async function submitRoundBatch(selectedDrafts) {
  const errBox = document.getElementById('q-form-error');
  if (errBox) errBox.hidden = true;

  const roundId = state.activeQuestion?.round_id || '';
  const payload = {
    round_id: roundId,
    actor: 'owner',
    answers: selectedDrafts.map((d) => ({
      question_id: d.question_id,
      question_rev: d.question_rev || 1,
      fields: d.fields || {},
      words: d.words,
    })),
  };

  try {
    const res = await apiFetch('/v1/questions/confirm-batch', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    clearRoundDrafts(selectedDrafts.map((d) => d.question_id));
    state.roundQueue = [];
    state.roundSummaryMode = false;
    state.questionCloseArmed = false;
    syncQuestionDirtyGuard();
    document.getElementById('question-dialog').close();
    showBanner(`Potwierdzono rundę (${res.confirmed?.length ?? selectedDrafts.length} odpowiedzi) w jednej paczce.`);
    await refreshAll();
  } catch (err) {
    // Preserve all staged drafts on conflict/validation error so nothing is lost.
    if (errBox) {
      const parts = [err.message];
      const itemErrs = err.body?.errors;
      if (Array.isArray(itemErrs) && itemErrs.length > 0) {
        const byId = new Map(state.roundQueue.map((r, i) => [r.question_id, `#${i + 1} ${r.title}`]));
        parts.push(
          ...itemErrs.map((it) => `${byId.get(it.question_id) || it.question_id}: ${it.error}`),
        );
      }
      if (Array.isArray(err.body?.committed_ids) && err.body.committed_ids.length > 0) {
        parts.push(`Zapisane ID: ${err.body.committed_ids.join(', ')}`);
      }
      if (Array.isArray(err.body?.uncommitted_ids) && err.body.uncommitted_ids.length > 0) {
        parts.push(`Niezapisane ID: ${err.body.uncommitted_ids.join(', ')}`);
      }
      errBox.textContent = parts.join(' · ');
      errBox.hidden = false;
    }
    renderRoundSummaryPanel();
  }
}

async function openQuestionDialog(id, keepRound = false) {
  const dialog = document.getElementById('question-dialog');
  const errBox = document.getElementById('q-form-error');
  errBox.hidden = true;
  state.questionCloseArmed = false;

  try {
    const q = await apiFetch(`/v1/questions/${encodeURIComponent(id)}`);
    state.activeQuestion = q;
    const raw = q.question ?? {};

    if (!keepRound) {
      state.roundQueue = buildRoundQueueFor(q);
      state.roundSummaryMode = false;
    }
    if (state.roundQueue.length > 0) {
      const foundIdx = state.roundQueue.findIndex((r) => r.question_id === q.question_id);
      state.roundIndex = foundIdx >= 0 ? foundIdx : 0;
    } else {
      state.roundIndex = 0;
    }

    document.getElementById('q-dialog-title').replaceChildren(...renderInlineMarkdown(q.title));
    document.getElementById('q-dialog-meta').replaceChildren(
      el('span', { class: 'pill' }, q.kind),
      q.spec_id ? el('span', { class: 'pill pill-agent' }, q.spec_id) : null,
      q.round_id ? el('span', { class: 'pill pill-agent' }, `round:${q.round_id}`) : null,
      q.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${q.plan_id}`) : null,
      q.area ? el('span', { class: 'pill' }, q.area) : null,
      ...(q.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
      el('span', { class: 'mono-meta' }, `${q.project} · rev ${q.rev || 1} · ${q.status}`),
    );
    document.getElementById('q-dialog-critical').hidden = !q.critical;

    const bodyRoot = document.getElementById('q-dialog-body');
    const bodyNodes = [];
    if (raw.body) {
      bodyNodes.push(el('div', { class: 'md-prose' }, ...renderMarkdown(raw.body)));
    }
    const isAnswered = q.status === 'confirmed' || q.status === 'delivered';
    if (isAnswered) {
      bodyNodes.push(
        el(
          'div',
          { class: 'confirmed-box' },
          el('div', { class: 'field-label' }, 'Confirmed Answer'),
          el('div', { class: 'md-prose' }, ...renderMarkdown(q.words || '(empty)')),
        ),
      );
    }
    bodyRoot.replaceChildren(...bodyNodes);

    const form = document.getElementById('q-answer-form');
    const controls = document.getElementById('q-form-controls');
    if (isAnswered) {
      form.hidden = true;
      controls.replaceChildren();
    } else {
      form.hidden = false;
      controls.replaceChildren(...buildQuestionControls(q, raw, state.roundDrafts[q.question_id]));
    }

    const scratchEl = document.getElementById('q-owner-scratch');
    if (scratchEl) {
      scratchEl.value = loadQuestionScratch(q.question_id);
    }
    const copyScratchBtn = document.getElementById('q-copy-scratch-btn');
    if (copyScratchBtn) {
      copyScratchBtn.hidden = isAnswered;
    }
    renderQuestionAgentNotes(q, raw);
    renderRoundNavBar();
    renderRoundSummaryPanel();
    syncQuestionDialogView();
    syncQuestionDirtyGuard();

    if (!dialog.open) dialog.showModal();
    bodyRoot.scrollTop = 0;
    const sidePane = document.getElementById('q-side-pane');
    if (sidePane) sidePane.scrollTop = 0;
    const workspace = document.getElementById('q-workspace');
    if (workspace) workspace.scrollTop = 0;
  } catch (err) {
    showBanner(`Could not open question: ${err.message}`);
  }
}

function buildQuestionControls(q, raw, draft = null) {
  const nodes = [];

  if (q.critical || q.kind === 'stamp') {
    nodes.push(
      el(
        'fieldset',
        { class: 'stamp-group' },
        el('legend', { class: 'field-label' }, q.critical ? 'Required Critical Stamp' : 'Decision Stamp'),
        el(
          'label',
          { class: 'stamp-choice' },
          el('input', { type: 'radio', name: 'stamp', value: 'true', required: q.critical, checked: draft?.stamp === true }),
          el('span', {}, 'Approve (Yes)'),
        ),
        el(
          'label',
          { class: 'stamp-choice is-deny' },
          el('input', { type: 'radio', name: 'stamp', value: 'false', required: q.critical, checked: draft?.stamp === false }),
          el('span', {}, 'Reject (No)'),
        ),
      ),
    );
  }

  if (Array.isArray(raw.options) && raw.options.length > 0) {
    for (const opt of raw.options) {
      const checked = draft?.choice ? draft.choice === opt.key : Boolean(opt.recommended);
      nodes.push(
        el(
          'label',
          { class: `option-card${opt.recommended ? ' is-recommended' : ''}` },
          el('input', { type: 'radio', name: 'choice', value: opt.key, checked }),
          el(
            'div',
            {},
            el(
              'div',
              {},
              el('span', { class: 'option-key' }, `${opt.key}. `),
              el('strong', {}, ...renderInlineMarkdown(opt.label)),
              ' ',
              opt.recommended ? el('span', { class: 'pill pill-rec' }, 'recommended') : null,
            ),
            opt.why ? el('div', { class: 'mono-meta' }, ...renderInlineMarkdown(opt.why)) : null,
            opt.cost ? el('div', { class: 'mono-meta' }, 'Cost: ', ...renderInlineMarkdown(opt.cost)) : null,
          ),
        ),
      );
    }
  }

  if (Array.isArray(raw.items) && raw.items.length > 0) {
    for (const it of raw.items) {
      const checked = draft?.items && typeof draft.items[it.id] === 'boolean' ? draft.items[it.id] : true;
      nodes.push(
        el(
          'label',
          { class: 'option-card' },
          el('input', { type: 'checkbox', name: 'item', value: it.id, checked }),
          el(
            'div',
            {},
            el('strong', {}, `${it.id}${it.severity ? ` [${it.severity}]` : ''}: `),
            el('span', {}, ...renderInlineMarkdown(it.text)),
          ),
        ),
      );
    }
  }

  const noteArea = el('textarea', {
    id: 'q-note-input',
    class: 'text-area',
    placeholder: 'Optional rationale or free-text answer...',
    maxlength: '3500',
  });
  if (draft?.note) noteArea.value = draft.note;

  nodes.push(
    el('label', { for: 'q-note-input', class: 'field-label' }, 'Note / owner words'),
    noteArea,
  );

  return nodes;
}

async function submitQuestionAnswer(event) {
  event.preventDefault();
  const q = state.activeQuestion;
  if (!q) return;

  const errBox = document.getElementById('q-form-error');
  errBox.hidden = true;

  const form = event.currentTarget;
  const fields = {};
  const wordParts = [];

  const stampInput = form.querySelector('input[name="stamp"]:checked');
  if (q.critical && !stampInput) {
    errBox.textContent = 'Select Approve or Reject stamp before submitting a critical question.';
    errBox.hidden = false;
    return;
  }
  if (stampInput) {
    const approved = stampInput.value === 'true';
    fields.stamp = { kind: 'stamp', value: approved, confidence: 1, confirmed: true };
    wordParts.push(approved ? 'Approved' : 'Rejected');
  }

  const choiceInput = form.querySelector('input[name="choice"]:checked');
  if (choiceInput) {
    fields.choice = { kind: 'choice', value: choiceInput.value, confidence: 1, confirmed: true };
    wordParts.push(choiceInput.value);
  }

  const itemInputs = [...form.querySelectorAll('input[name="item"]')];
  if (itemInputs.length > 0) {
    const accepted = [];
    for (const inp of itemInputs) {
      fields[`item_${inp.value}`] = { kind: 'check', value: inp.checked, confidence: 1, confirmed: true };
      if (inp.checked) accepted.push(inp.value);
    }
    wordParts.push(accepted.length ? `Accepted: ${accepted.join(', ')}` : 'None accepted');
  }

  const note = document.getElementById('q-note-input')?.value.trim() ?? '';
  if (note) {
    fields.note = { kind: 'text', value: note, confidence: 1, confirmed: true };
    wordParts.push(note);
  }

  const words = wordParts.join(' — ').trim();
  if (!words) {
    errBox.textContent = 'Select an option or enter an answer note.';
    errBox.hidden = false;
    return;
  }

  try {
    await apiFetch(`/v1/questions/${encodeURIComponent(q.question_id)}/answer`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        question_rev: q.rev || 1,
        fields,
        words,
        actor: 'owner',
      }),
    });
    clearRoundDrafts([q.question_id]);
    state.questionCloseArmed = false;
    document.getElementById('question-dialog').close();
    await refreshAll();
    const specDialog = document.getElementById('spec-dialog');
    if (specDialog.open && state.activeSpec) {
      const fresh = await apiFetch(
        `/v1/projects/${encodeURIComponent(state.activeSpec.project)}/specs/${encodeURIComponent(state.activeSpec.id)}`,
      );
      state.activeSpec = fresh;
      renderSpecDialog(fresh);
    }
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  }
}

/* ---------- SPEC SCROLL DIALOG ---------- */
async function openSpecDialog(project, id) {
  const dialog = document.getElementById('spec-dialog');
  const errBox = document.getElementById('s-action-error');
  errBox.hidden = true;

  try {
    const detail = await apiFetch(`/v1/projects/${encodeURIComponent(project)}/specs/${encodeURIComponent(id)}`);
    state.activeSpec = detail;
    renderSpecDialog(detail);
    document.getElementById('s-agent-context').open = false;
    if (!dialog.open) dialog.showModal();
  } catch (err) {
    showBanner(`Could not open spec ${id}: ${err.message}`);
  }
}

function renderSpecDialog(d) {
  document.getElementById('s-dialog-title').replaceChildren(...renderInlineMarkdown(`${d.id} — ${d.title}`));
  const displayTags = [...new Set([...visibleSpecTags(d.tags), ...(d.agent_context?.project_tags ?? [])])];
  document.getElementById('s-dialog-meta').replaceChildren(
    el('span', { class: 'pill pill-rec' }, d.column),
    el('span', { class: `pill${d.status === 'blocked' ? ' pill-blocked' : ''}` }, d.status),
    d.level ? el('span', { class: 'pill' }, d.level) : null,
    d.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${d.plan_id}`) : null,
    d.area ? el('span', { class: 'pill' }, d.area) : null,
    ...displayTags.map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
    el('span', { class: 'mono-meta' }, `${d.project}${d.branch ? ` · ${d.branch}` : ''}`),
  );

  const summaryRoot = document.getElementById('s-dialog-summary');
  if (d.summary) {
    summaryRoot.replaceChildren(...renderMarkdown(d.summary));
  } else {
    summaryRoot.replaceChildren(el('p', { class: 'md-p mono-meta' }, 'No summary written yet.'));
  }

  const wf = workflowForProject(d.project);
  const currentStage = findWorkflowStage(wf, d.column) || findWorkflowStage(wf, d.step);
  const colSel = document.getElementById('s-move-column');
  colSel.replaceChildren(
    ...wf.stages.map((st) =>
      el('option', { value: st.id, selected: currentStage ? st.id === currentStage.id : st.label === d.column }, st.label),
    ),
  );
  syncStatusOptionsForColumn(colSel.value, d.status || 'doing', wf);
  document.getElementById('s-move-note').value = '';
  document.getElementById('s-log-msg').value = '';

  const qRoot = document.getElementById('s-dialog-questions');
  const openQs = (d.questions ?? []).filter((q) => q.status !== 'confirmed' && q.status !== 'delivered');
  if (!openQs.length) {
    qRoot.replaceChildren(el('span', { class: 'mono-meta' }, 'No open questions for this spec.'));
  } else {
    qRoot.replaceChildren(
      ...openQs.map((q) =>
        el(
          'button',
          {
            type: 'button',
            class: `inbox-row${q.critical ? ' is-critical' : ''}`,
            onClick: () => openQuestionDialog(q.question_id),
          },
          el('span', {}, q.title),
          el('span', { class: 'pill' }, 'Answer'),
        ),
      ),
    );
  }

  document.getElementById('s-tasks-progress').textContent =
    d.tasks_total > 0 ? `(${d.tasks_done}/${d.tasks_total})` : '';
  const tasksRoot = document.getElementById('s-dialog-tasks');
  if (!d.tasks?.length) {
    tasksRoot.replaceChildren(el('li', { class: 'mono-meta' }, 'No plan tasks listed yet.'));
  } else {
    tasksRoot.replaceChildren(
      ...d.tasks.map((t) =>
        el(
          'li',
          { class: `task-row${t.done ? ' is-done' : ''}` },
          el('span', { class: 'mono-meta' }, t.done ? '[x]' : '[ ]'),
          el('span', {}, `${t.index}. `, ...renderInlineMarkdown(t.text)),
        ),
      ),
    );
  }

  const ctx = d.agent_context ?? {};
  const fmLines = Object.entries(ctx.frontmatter ?? {})
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
  const logText = (ctx.log_lines ?? []).map((l) => `- ${l}`).join('\n');

  document.getElementById('s-agent-body').replaceChildren(
    el('div', { class: 'mono-meta' }, `Path: ${ctx.path || d.path}`),
    el('div', { class: 'mono-meta' }, `Hash: ${ctx.spec_hash || d.spec_hash}`),
    ctx.project_type || ctx.project_tags?.length
      ? el(
          'div',
          { class: 'mono-meta' },
          `Project profile: type=${ctx.project_type || '-'} tags=${(ctx.project_tags ?? []).join(', ') || '-'}`,
        )
      : null,
    fmLines ? el('div', {}, el('div', { class: 'field-label' }, 'Frontmatter'), el('pre', { class: 'agent-pre' }, fmLines)) : null,
    logText ? el('div', {}, el('div', { class: 'field-label' }, 'Recent Log'), el('pre', { class: 'agent-pre' }, logText)) : null,
    el(
      'div',
      {},
      el(
        'div',
        { class: 'spec-raw-head' },
        el('div', { class: 'field-label' }, 'Raw Markdown'),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () =>
              openCodeInCodeMirror({
                title: `${d.id} — ${d.title}`,
                language: 'markdown',
                path: ctx.path || d.path || '',
                content: ctx.raw_markdown || '',
              }),
          },
          'Open in CodeMirror',
        ),
      ),
      el('pre', { class: 'agent-pre' }, ctx.raw_markdown || ''),
    ),
  );
}

function syncStatusOptionsForColumn(column, preferredStatus, wfOverride) {
  const sel = document.getElementById('s-move-status');
  const wf = wfOverride || (state.activeSpec ? workflowForProject(state.activeSpec.project) : state.workflow);
  const allowed = stageAllowedStatuses(wf, column);
  const chosen = allowed.includes(preferredStatus) ? preferredStatus : allowed[0] || 'doing';
  sel.replaceChildren(
    ...allowed.map((st) => el('option', { value: st, selected: st === chosen }, st)),
  );
  sel.value = chosen;
}

async function submitSpecMove(event) {
  event.preventDefault();
  const sp = state.activeSpec;
  if (!sp) return;
  const errBox = document.getElementById('s-action-error');
  errBox.hidden = true;

  try {
    await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/move`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          spec_hash: sp.spec_hash,
          column: document.getElementById('s-move-column').value,
          status: document.getElementById('s-move-status').value,
          note: document.getElementById('s-move-note').value.trim(),
        }),
      },
    );
    const fresh = await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}`,
    );
    state.activeSpec = fresh;
    renderSpecDialog(fresh);
    await refreshAll();
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  }
}

async function submitSpecLog(event) {
  event.preventDefault();
  const sp = state.activeSpec;
  if (!sp) return;
  const errBox = document.getElementById('s-action-error');
  errBox.hidden = true;

  const msg = document.getElementById('s-log-msg').value.trim();
  if (!msg) return;

  try {
    await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/log`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ spec_hash: sp.spec_hash, message: msg }),
      },
    );
    const fresh = await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}`,
    );
    state.activeSpec = fresh;
    renderSpecDialog(fresh);
    await refreshAll();
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  }
}

/* ---------- DIALOG LIGHT-DISMISS, SSE, THEME & CROSS-TAB SYNC ---------- */
function wireDialogFallbacks() {
  if (!('focusGroup' in HTMLElement.prototype)) {
    document.addEventListener('keydown', (e) => {
      const bar = e.target?.closest?.('[role="toolbar"][focusgroup]');
      if (!bar) return;
      const items = [...bar.querySelectorAll('button:not([hidden]):not(:disabled), input:not([hidden]):not(:disabled)')].filter(
        (n) => !n.closest('[hidden]'),
      );
      const idx = items.indexOf(e.target);
      if (idx < 0 || !items.length) return;
      if (e.target.tagName === 'INPUT' && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) return;
      const rtl = getComputedStyle(bar).direction === 'rtl';
      let nextIdx = -1;
      if (e.key === 'ArrowRight') nextIdx = (idx + (rtl ? -1 : 1) + items.length) % items.length;
      else if (e.key === 'ArrowLeft') nextIdx = (idx + (rtl ? 1 : -1) + items.length) % items.length;
      else if (e.key === 'Home') nextIdx = 0;
      else if (e.key === 'End') nextIdx = items.length - 1;
      if (nextIdx >= 0) {
        e.preventDefault();
        items[nextIdx].focus();
      }
    });
  }

  for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
    dialog.addEventListener('close', () => {
      dialog.returnValue = '';
      if (dialog.id === 'question-dialog') {
        state.questionCloseArmed = false;
      }
    });
  }

  const outside = (e, dialog) => {
    const r = dialog.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };

  const qDialog = document.getElementById('question-dialog');
  if (qDialog) {
    qDialog.addEventListener('cancel', (e) => {
      if (hasDirtyRoundDrafts() && !state.questionCloseArmed) {
        e.preventDefault();
        armDirtyCloseWarning();
      }
    });

    // Unconditional backdrop handler for #question-dialog: when dirty (closedby="closerequest"),
    // first backdrop click warns and second closes across Chromium, Firefox, and Safari.
    let qPressedOutside = false;
    qDialog.addEventListener('pointerdown', (e) => {
      qPressedOutside = outside(e, qDialog);
    });
    qDialog.addEventListener('pointerup', (e) => {
      if (!qPressedOutside || !outside(e, qDialog)) return;
      if (hasDirtyRoundDrafts()) {
        if (!state.questionCloseArmed) {
          armDirtyCloseWarning();
        } else {
          state.questionCloseArmed = false;
          qDialog.close();
        }
        return;
      }
      if (!('closedBy' in HTMLDialogElement.prototype)) {
        qDialog.close();
      }
    });
  }

  /* Fallback for other dialogs on browsers without <dialog closedby="any"> (e.g. Safari). */
  if (!('closedBy' in HTMLDialogElement.prototype)) {
    for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
      if (dialog.id === 'question-dialog') continue;
      let pressedOutside = false;
      dialog.addEventListener('pointerdown', (e) => {
        pressedOutside = outside(e, dialog);
      });
      dialog.addEventListener('pointerup', (e) => {
        if (pressedOutside && outside(e, dialog)) {
          dialog.close();
        }
      });
    }
  }
}

let sseRefreshTimer = null;
function scheduleRefresh() {
  if (sseRefreshTimer) return;
  sseRefreshTimer = setTimeout(() => {
    sseRefreshTimer = null;
    void refreshAll();
  }, 200);
}

function wireSSE() {
  const badge = document.getElementById('sse-badge');
  const es = new EventSource('/v1/events');

  es.onopen = () => {
    badge.textContent = 'live';
  };
  es.onerror = () => {
    badge.textContent = 'reconnecting';
  };

  for (const evt of [
    'QuestionAsked',
    'QuestionWithdrawn',
    'AnswerConfirmed',
    'AnswerBatchConfirmed',
    'AnswerDelivered',
    'SpecChanged',
    'SpecsRescanned',
    'ProjectRegistered',
    'MissionQueued',
    'MissionLaunching',
    'MissionRunning',
    'MissionFinished',
    'MissionFailed',
    'MissionStopped',
    'ScoutExpeditionCreated',
    'ScoutExpeditionLaunched',
    'ScoutExpeditionStopped',
    'ScoutWaypointUpdated',
    'VillageLayoutUpdated',
  ]) {
    es.addEventListener(evt, (e) => {
      if (evt === 'VillageLayoutUpdated') {
        try {
          const msg = JSON.parse(e.data || '{}');
          if (msg?.project) {
            state.layouts.delete(msg.project);
            localStorage.removeItem(`${VILLAGE_LAYOUT_PREFIX}${msg.project}`);
          }
        } catch {
          // Ignore parse errors.
        }
      }
      scheduleRefresh();
    });
  }
  es.addEventListener('MissionStateChanged', refreshMissions);
}

function currentTheme() {
  const meta = document.querySelector('meta[name="color-scheme"]');
  return meta?.content === 'dark' ? 'dark' : 'light';
}

function applyTheme(scheme) {
  const next = scheme === 'dark' ? 'dark' : 'light';
  const meta = document.querySelector('meta[name="color-scheme"]');
  if (meta) meta.content = next;
  document.documentElement.dataset.theme = next;
  scoutController?.refreshTheme();
}

function wireThemeAndStorageSync() {
  applyTheme(currentTheme());

  const btn = document.getElementById('theme-toggle');
  if (btn) {
    btn.addEventListener('click', () => {
      const next = currentTheme() === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      try {
        localStorage.setItem(THEME_STORAGE_KEY, next);
      } catch {
        // Theme stays active for the session when storage is unavailable.
      }
    });
  }

  window.addEventListener('storage', (e) => {
    if (e.key === THEME_STORAGE_KEY || e.key === null) {
      applyTheme(e.newValue === 'dark' ? 'dark' : 'light');
    }
    if (e.key === GARRISON_FORMAT_KEY || e.key === null) {
      state.garrisonFormat = e.newValue === 'brief' ? 'brief' : 'agy';
      syncMissionFormatButtons();
      if (document.getElementById('mission-dialog')?.open) updateMissionPreview(false);
    }
    if (e.key === QUESTION_EXPANDED_KEY || e.key === null) {
      state.questionExpanded = e.newValue === 'true';
      syncQuestionDialogView();
    }
    if (e.key && e.key.startsWith(QUESTION_NOTE_PREFIX)) {
      const qid = e.key.slice(QUESTION_NOTE_PREFIX.length);
      if (state.activeQuestion?.question_id === qid) {
        const scratchEl = document.getElementById('q-owner-scratch');
        if (scratchEl) scratchEl.value = e.newValue ?? '';
      }
    } else if (e.key === null) {
      const scratchEl = document.getElementById('q-owner-scratch');
      if (scratchEl) scratchEl.value = '';
    }
    if (e.key && e.key.startsWith(VILLAGE_LAYOUT_PREFIX)) {
      const slug = e.key.slice(VILLAGE_LAYOUT_PREFIX.length);
      state.layouts.delete(slug);
      renderWorldMap();
      renderVillageView();
    } else if (e.key === null) {
      state.layouts.clear();
      renderWorldMap();
      renderVillageView();
    }
  });
}

async function copyTextHelper(text, okMsg) {
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(text);
      showBanner(okMsg || 'Skopiowano do schowka.');
      return;
    }
  } catch {
    // Fallback below.
  }
  showBanner('Zaznacz tekst powyżej i naciśnij Cmd/Ctrl+C.');
}

codeReviewModal = createCodeReviewModal({
  el,
  showBanner,
  onInsertReview: (mdText) => {
    if (missionTimeline.isOpen() && missionTimeline.insertIntoChat(mdText)) {
      showBanner('Inserted CodeMirror review comments into mission chat.');
      return;
    }
    if (missionsController.insertIntoChat(mdText)) {
      showBanner('Inserted CodeMirror review comments into mission chat.');
      return;
    }
    void copyTextHelper(mdText, 'No active mission chat open — review comments copied to clipboard.');
  },
});

const missionTimeline = createMissionTimeline({
  el,
  showBanner,
  sendInput: (id, text, kind) => (kind === 'scout' ? scoutController.sendExpeditionInput(id, text) : sendMissionInput(id, text)),
  onOpenFile: openFileInCodeMirror,
  onOpenCode: openCodeInCodeMirror,
});

function openMissionTimeline(ms) {
  missionTimeline.open(
    ms.mission_id,
    `Timeline — ${ms.profile || 'agent'}${ms.spec_id ? ` · ${ms.spec_id}` : ''}`,
    ms.prompt ? ms.prompt.slice(0, 160) : '',
    {
      canSend: ms.status === 'running' && Boolean(state.hubStatus?.agent_launch_enabled),
      kind: 'mission',
      profile: ms.profile || '',
      project: ms.project || '',
      cwd: ms.cwd || '',
      activityTool: ms.activity_tool || '',
      awaitingPermission: ms.activity_state === 'awaiting_permission',
    },
  );
}

const scoutController = createScoutController({
  apiFetch,
  el,
  openTimeline: (id, heading, metaText) => missionTimeline.open(id, heading, metaText, {
    canSend: Boolean(state.hubStatus?.agent_launch_enabled)
      && scoutController.getExpeditions().some((exp) => exp.id === id && exp.status === 'running'),
    kind: 'scout',
  }),
  renderMarkdown,
  showBanner,
  getProjects: () => state.projects,
  getHubStatus: () => state.hubStatus,
  copyText: copyTextHelper,
  openQuestionDialog,
  onOpenFile: openFileInCodeMirror,
});

const missionsController = createMissionsController({
  el,
  showBanner,
  getMissions: () => state.missions,
  getExpeditions: () => scoutController.getExpeditions(),
  getProjects: () => state.projects,
  getProjectFilter: () => state.project,
  getPendingInbox: () => state.worldPendingInbox,
  getHubStatus: () => state.hubStatus,
  isActiveMission,
  isWaitingMission,
  focusMission,
  stopMission,
  sendMissionInput,
  focusExpedition: (id) => scoutController.focusExpedition(id),
  stopExpedition: async (id) => {
    await scoutController.stopExpedition(id);
    missionsController.render();
  },
  sendExpeditionInput: (id, text) => scoutController.sendExpeditionInput(id, text),
  openInScout: (id) => {
    void scoutController.selectExpedition(id);
    switchView('scout');
  },
  openSpecDialog,
  openQuestionDialog,
  openMissionDialog,
  openNewScoutDialog: () => scoutController.openNewDialog(),
  openTimelineModal: (id, heading, metaText, opts) => missionTimeline.open(id, heading, metaText, opts),
  onOpenFile: openFileInCodeMirror,
  onOpenCode: openCodeInCodeMirror,
});

function init() {
  wireDialogFallbacks();
  wireThemeAndStorageSync();
  missionDialogAttachments = attachComposerEnhancements({
    el,
    showBanner,
    dropZoneEl: document.getElementById('m-prompt-dropzone'),
    textarea: document.getElementById('m-prompt'),
    chipsEl: document.getElementById('m-attach-chips'),
    fileInputEl: document.getElementById('m-attach-file-input'),
    attachFileBtn: document.getElementById('m-attach-file-btn'),
    attachPathBtn: document.getElementById('m-attach-path-btn'),
    pathPickerEl: document.getElementById('m-attach-picker'),
    getScope: () => ({
      project: document.getElementById('m-project')?.value || '',
      cwd: document.getElementById('m-cwd')?.value.trim() || '',
    }),
    onChange: () => updateMissionPreview(true),
    onOpenFile: openFileInCodeMirror,
  });
  scoutController.bindEvents();
  missionsController.bindEvents();
  stewardController = createStewardController({
    apiFetch,
    renderMarkdown,
    refreshAll,
    refreshMissions,
    getHubStatus: () => state.status,
    getEstateSnapshot: () => ({
      activeView: state.view,
      projectFilter: state.project,
      projects: state.projects || [],
      openQuestions: (state.worldPendingInbox || []).length,
      specsCount: (state.worldSpecs || []).length,
      activeMissions: (state.missions || []).filter((m) => m.status === 'running' || m.status === 'queued').length,
      expeditionsCount: (state.scoutExpeditions || []).length,
    }),
    navigate: async ({ view, project, spec_id, question_id }) => {
      if (project !== undefined && project !== null) {
        selectProjectFilter(project);
        const sel = document.getElementById('project-filter');
        if (sel) sel.value = project;
      }
      if (view) switchView(view);
      if (spec_id && project) {
        await openSpecDialog(project, spec_id);
      } else if (question_id) {
        await openQuestionDialog(question_id);
      }
    },
  });
  stewardController.bindEvents();

  for (const btn of document.querySelectorAll('.nav-tab')) {
    btn.addEventListener('click', () => switchView(btn.dataset.view));
  }

  window.addEventListener('hashchange', () => {
    const target = hashToView(window.location.hash);
    if (target && target !== state.view) {
      switchView(target, false);
    }
  });

  document.getElementById('back-to-world-btn').addEventListener('click', () => switchView('world'));

  document.getElementById('open-garrison-btn').addEventListener('click', () => {
    const active = getActiveVillageProject();
    openMissionDialog(active, { allowGlobal: !active });
  });

  document.getElementById('toggle-build-btn').addEventListener('click', () => {
    state.buildMode = !state.buildMode;
    state.movingBuildingId = null;
    renderVillageView();
  });

  for (const btn of document.querySelectorAll('[data-tool]')) {
    btn.addEventListener('click', () => {
      state.buildTool = btn.dataset.tool;
      state.movingBuildingId = null;
      renderVillageView();
    });
  }

  document.getElementById('reset-layout-btn').addEventListener('click', () => {
    const proj = getActiveVillageProject();
    if (!proj) return;
    resetVillageLayout(proj.slug);
    state.movingBuildingId = null;
    state.selectedBuildingId = 'b-forge';
    showBanner(`Reset ${proj.name} Village layout to the default 9 buildings.`);
    renderVillageView();
  });

  for (const btn of document.querySelectorAll('[data-mission-format]')) {
    btn.addEventListener('click', () => {
      saveGarrisonFormat(btn.dataset.missionFormat);
      syncMissionFormatButtons();
      updateMissionPreview(false);
    });
  }

  const projField = document.getElementById('m-project');
  if (projField) {
    projField.addEventListener('change', () => {
      const proj = selectedMissionProject();
      const cwdEl = document.getElementById('m-cwd');
      if (cwdEl) {
        cwdEl.placeholder = proj?.path ? `${proj.path} (project default)` : '/path/to/dir or leave blank for <data>/missions';
      }
      renderMissionDialogMeta(proj, cwdEl?.value.trim() || '');
      syncMissionWorkflowOptions(proj);
      renderMissionHistoryInDialog();
      updateMissionPreview(true);
    });
  }

  const profileField = document.getElementById('m-profile');
  if (profileField) {
    profileField.addEventListener('change', () => {
      applySelectedMissionProfileDefaults(true);
      updateMissionPreview(true);
    });
  }

  const skipPermEl = document.getElementById('m-skip-permissions');
  if (skipPermEl) {
    try {
      skipPermEl.checked = window.localStorage.getItem('agentink-skip-permissions') === '1';
    } catch {
      // ignore storage errors
    }
    skipPermEl.addEventListener('change', () => {
      try {
        window.localStorage.setItem('agentink-skip-permissions', skipPermEl.checked ? '1' : '0');
      } catch {
        // ignore storage errors
      }
      updateMissionPreview(true);
    });
  }

  for (const id of ['m-cwd', 'm-prompt', 'm-workflow', 'm-model', 'm-effort', 'm-tags']) {
    const field = document.getElementById(id);
    if (field) {
      field.addEventListener('input', () => updateMissionPreview(true));
      field.addEventListener('change', () => updateMissionPreview(true));
    }
  }

  document.getElementById('m-dispatch-form').addEventListener('submit', submitMissionCopy);
  document.getElementById('m-launch-btn')?.addEventListener('click', () => void submitMissionLaunch());

  for (const btn of document.querySelectorAll('[data-inbox-status]')) {
    btn.addEventListener('click', () => {
      state.inboxStatus = btn.dataset.inboxStatus;
      for (const b of document.querySelectorAll('[data-inbox-status]')) {
        b.classList.toggle('is-active', b === btn);
      }
      void refreshAll();
    });
  }

  for (const btn of document.querySelectorAll('[data-group-by]')) {
    btn.addEventListener('click', () => {
      state.groupBy = btn.dataset.groupBy;
      for (const b of document.querySelectorAll('[data-group-by]')) {
        b.classList.toggle('is-active', b === btn);
      }
      renderInbox();
    });
  }

  document.getElementById('project-filter').addEventListener('change', (e) => {
    selectProjectFilter(e.target.value);
    void refreshAll();
  });

  document.getElementById('kanban-plan-filter').addEventListener('change', (e) => {
    state.kanbanPlan = e.target.value;
    void refreshAll();
  });

  document.getElementById('kanban-area-filter').addEventListener('change', (e) => {
    state.kanbanArea = e.target.value;
    void refreshAll();
  });

  document.getElementById('kanban-archived-toggle').addEventListener('change', (e) => {
    state.includeArchived = e.target.checked;
    void refreshAll();
  });

  document.getElementById('refresh-btn').addEventListener('click', async () => {
    try {
      await apiFetch('/v1/workspace/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
    } catch {
      // Refresh UI even if workspace refresh endpoint returns an error.
    }
    await refreshAll();
  });

  for (const btn of document.querySelectorAll('[data-close-dialog]')) {
    btn.addEventListener('click', () => {
      const id = btn.dataset.closeDialog;
      if (id === 'question-dialog' && hasDirtyRoundDrafts() && !state.questionCloseArmed) {
        armDirtyCloseWarning();
        return;
      }
      state.questionCloseArmed = false;
      document.getElementById(id)?.close();
    });
  }

  document.getElementById('q-round-prev-btn')?.addEventListener('click', () => {
    if (state.roundQueue.length <= 1) return;
    if (state.roundSummaryMode) {
      state.roundSummaryMode = false;
      renderRoundNavBar();
      renderRoundSummaryPanel();
      return;
    }
    stageActiveQuestionDraft();
    if (state.roundIndex > 0) {
      state.roundIndex -= 1;
      void openQuestionDialog(state.roundQueue[state.roundIndex].question_id, true);
    }
  });

  document.getElementById('q-round-next-btn')?.addEventListener('click', () => {
    if (state.roundQueue.length <= 1 || state.roundSummaryMode) return;
    stageActiveQuestionDraft();
    if (state.roundIndex < state.roundQueue.length - 1) {
      state.roundIndex += 1;
      void openQuestionDialog(state.roundQueue[state.roundIndex].question_id, true);
    }
  });

  document.getElementById('q-round-summary-btn')?.addEventListener('click', () => {
    if (state.roundQueue.length <= 1) return;
    if (!state.roundSummaryMode) {
      stageActiveQuestionDraft();
    }
    state.roundSummaryMode = !state.roundSummaryMode;
    renderRoundNavBar();
    renderRoundSummaryPanel();
  });

  const qAnswerForm = document.getElementById('q-answer-form');
  qAnswerForm?.addEventListener('input', () => stageActiveQuestionDraft());
  qAnswerForm?.addEventListener('change', () => stageActiveQuestionDraft());

  document.getElementById('s-move-column').addEventListener('change', (e) => {
    syncStatusOptionsForColumn(e.target.value, document.getElementById('s-move-status').value);
  });

  document.getElementById('q-expand-btn')?.addEventListener('click', () => {
    saveQuestionExpanded(!state.questionExpanded);
    syncQuestionDialogView();
  });

  document.getElementById('q-notes-toggle-btn')?.addEventListener('click', () => {
    state.questionNotesOpen = !state.questionNotesOpen;
    syncQuestionDialogView();
  });

  document.getElementById('q-owner-scratch')?.addEventListener('input', (e) => {
    const qid = state.activeQuestion?.question_id;
    if (qid) saveQuestionScratch(qid, e.target.value);
  });

  document.getElementById('q-copy-scratch-btn')?.addEventListener('click', () => {
    const scratch = document.getElementById('q-owner-scratch')?.value.trim() ?? '';
    const noteInput = document.getElementById('q-note-input');
    if (!scratch || !noteInput) return;
    noteInput.value = noteInput.value.trim() ? `${noteInput.value.trim()}\n${scratch}` : scratch;
    stageActiveQuestionDraft();
    noteInput.focus();
  });

  document.getElementById('world-add-city-btn')?.addEventListener('click', () => openAddCityDialog());
  document.getElementById('world-empty-add-city-btn')?.addEventListener('click', () => openAddCityDialog());
  document.getElementById('ac-browse-btn')?.addEventListener('click', () => void pickFolderIntoAddCity());
  document.getElementById('m-cwd-browse-btn')?.addEventListener('click', () => void pickFolderIntoMissionCwd());
  document.getElementById('ac-copy-btn')?.addEventListener('click', (e) => void copyAddCityCommand(e));
  const addCityForm = document.getElementById('ac-form');
  addCityForm?.addEventListener('input', () => updateAddCityPreview());
  addCityForm?.addEventListener('change', () => updateAddCityPreview());
  addCityForm?.addEventListener('submit', submitAddCityAndInstall);

  document.getElementById('q-answer-form').addEventListener('submit', submitQuestionAnswer);
  document.getElementById('s-move-form').addEventListener('submit', submitSpecMove);
  document.getElementById('s-log-form').addEventListener('submit', submitSpecLog);

  wireSSE();
  void refreshAll();
}

init();
