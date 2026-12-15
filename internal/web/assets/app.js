const SVG_NS = 'http://www.w3.org/2000/svg';
const THEME_STORAGE_KEY = 'agentink-color-scheme';
const VILLAGE_LAYOUT_PREFIX = 'agentink-village-layout-v1:';
const GARRISON_FORMAT_KEY = 'agentink-garrison-format';
const QUESTION_EXPANDED_KEY = 'agentink-question-expanded';
const QUESTION_NOTE_PREFIX = 'agentink-question-note:';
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
    cleanBuildings.push({ id, type: bp.type, label, gx, gy, filterArea });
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

function saveVillageLayout(slug, layout) {
  if (!slug) return;
  const clean = sanitizeVillageLayout(layout);
  state.layouts.set(slug, clean);
  try {
    localStorage.setItem(`${VILLAGE_LAYOUT_PREFIX}${slug}`, JSON.stringify(clean));
  } catch {
    // Layout remains active in memory when storage is unavailable.
  }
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

function workflowStagesForSpecs(workflow, specs) {
  const known = new Set(workflow.stages.map((s) => s.id));
  const hasUnknown = (specs ?? []).some((sp) => {
    const col = sp.column || 'Backlog';
    return !known.has(col);
  });
  return hasUnknown ? [...workflow.stages, workflow.otherStage] : [...workflow.stages];
}

function stageAllowedStatuses(workflow, stageId) {
  const stage = workflow.stages.find((s) => s.id === stageId);
  return stage ? stage.allowedStatuses : workflow.otherStage.allowedStatuses;
}

async function apiFetch(path, options = {}) {
  const signal = AbortSignal.timeout(10_000);
  const res = await fetch(path, { ...options, signal });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = await res.json();
      if (body?.error) msg = body.error;
    } catch {
      // Keep status text.
    }
    const err = new Error(msg);
    err.status = res.status;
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

const INLINE_MD_RE = /`([^`\n]+)`|\*\*([^*\n]+(?:\*(?!\*)[^*\n]*)*)\*\*|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(?<!\w)_([^_\n]+)_(?!\w)|\*([^*\n]+)\*/g;

function renderInlineMarkdown(text, depth = 0) {
  const input = String(text ?? '');
  if (depth > 3) return [document.createTextNode(input)];
  const nodes = [];
  let lastIndex = 0;

  for (const match of input.matchAll(INLINE_MD_RE)) {
    const idx = match.index ?? 0;
    if (idx > lastIndex) {
      nodes.push(document.createTextNode(input.slice(lastIndex, idx)));
    }

    if (match[1] !== undefined) {
      nodes.push(el('code', { class: 'md-code' }, match[1]));
    } else if (match[2] !== undefined) {
      nodes.push(el('strong', {}, ...renderInlineMarkdown(match[2], depth + 1)));
    } else if (match[3] !== undefined && match[4] !== undefined) {
      nodes.push(
        el(
          'a',
          { class: 'md-link', href: match[4], target: '_blank', rel: 'noopener noreferrer' },
          ...renderInlineMarkdown(match[3], depth + 1),
        ),
      );
    } else if (match[5] !== undefined) {
      nodes.push(el('em', {}, ...renderInlineMarkdown(match[5], depth + 1)));
    } else if (match[6] !== undefined) {
      nodes.push(el('em', {}, ...renderInlineMarkdown(match[6], depth + 1)));
    }

    lastIndex = idx + match[0].length;
  }

  if (lastIndex < input.length) {
    nodes.push(document.createTextNode(input.slice(lastIndex)));
  }

  return nodes;
}

function renderMarkdown(text) {
  const raw = String(text ?? '').replaceAll('\r\n', '\n').trim();
  if (!raw) return [];

  const lines = raw.split('\n');
  const blocks = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i += 1;
      continue;
    }

    if (line.trimStart().startsWith('```')) {
      const codeLines = [];
      i += 1;
      while (i < lines.length && !lines[i].trimStart().startsWith('```')) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length) i += 1;
      blocks.push(el('pre', { class: 'md-pre' }, el('code', {}, codeLines.join('\n'))));
      continue;
    }

    const headingMatch = line.match(/^#{1,4}\s+(.+)$/);
    if (headingMatch) {
      blocks.push(el('h3', { class: 'md-h' }, ...renderInlineMarkdown(headingMatch[1].trim())));
      i += 1;
      continue;
    }

    if (line.startsWith('> ')) {
      const quoteLines = [];
      while (i < lines.length && lines[i].startsWith('> ')) {
        quoteLines.push(lines[i].slice(2));
        i += 1;
      }
      blocks.push(el('blockquote', { class: 'md-quote' }, ...renderInlineMarkdown(quoteLines.join(' '))));
      continue;
    }

    if (/^\s*[-*]\s+/.test(line)) {
      const items = [];
      while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*[-*]\s+/, '');
        items.push(el('li', {}, ...renderInlineMarkdown(itemText)));
        i += 1;
      }
      blocks.push(el('ul', { class: 'md-list' }, ...items));
      continue;
    }

    if (/^\s*\d+\.\s+/.test(line)) {
      const items = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*\d+\.\s+/, '');
        items.push(el('li', {}, ...renderInlineMarkdown(itemText)));
        i += 1;
      }
      blocks.push(el('ol', { class: 'md-list' }, ...items));
      continue;
    }

    const paraLines = [];
    while (
      i < lines.length &&
      lines[i].trim() &&
      !lines[i].trimStart().startsWith('```') &&
      !/^#{1,4}\s+/.test(lines[i]) &&
      !lines[i].startsWith('> ') &&
      !/^\s*[-*]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i])
    ) {
      paraLines.push(lines[i].trim());
      i += 1;
    }
    blocks.push(el('p', { class: 'md-p' }, ...renderInlineMarkdown(paraLines.join(' '))));
  }

  return blocks;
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

function getBuildingMetrics(project, bld) {
  const bp = getBlueprint(bld.type);
  const allProjSpecs = state.worldSpecs.filter((s) => s.project === project.slug);
  const activeProjSpecs = allProjSpecs.filter((s) => !s.archived);
  const openQs = state.worldPendingInbox.filter((q) => q.project === project.slug);

  if (bp.kind === 'garrison') {
    return {
      kind: 'garrison',
      count: 0,
      done: 0,
      total: 0,
      remaining: 0,
      pct: 0,
      working: false,
      blocked: false,
      queued: false,
      specs: [],
      questions: [],
      badgeText: 'Ready',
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
      badgeText: openQs.length > 0 ? `${openQs.length} Q` : 'clear',
    };
  }

  let matchedSpecs = [];
  if (bp.kind === 'archive') {
    matchedSpecs = allProjSpecs.filter((s) => s.column === 'Done' || Boolean(s.archived));
  } else if (bp.kind === 'area') {
    const needle = (bld.filterArea || '').trim().replace(/^#/, '').toLowerCase();
    matchedSpecs = needle
      ? activeProjSpecs.filter(
          (s) =>
            (s.area || '').toLowerCase() === needle ||
            visibleSpecTags(s.tags).some((t) => t.toLowerCase() === needle),
        )
      : activeProjSpecs.filter((s) => s.column !== 'Done');
  } else {
    matchedSpecs = activeProjSpecs.filter((s) => bp.stages.includes(s.column));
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
  const hasCriticalQ = openQs.some((q) => q.critical && q.spec_id && specIds.has(q.spec_id));
  const blocked = matchedSpecs.some((s) => s.status === 'blocked') || hasCriticalQ;
  const working = matchedSpecs.some((s) => s.status === 'doing');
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
    case 'inbox':
      return 'inbox';
    case 'plans':
      return 'plans';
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
    case 'inbox':
      document.title = 'Inbox — AgentInk';
      break;
    case 'plans':
      document.title = 'Base Plans — AgentInk';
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

    const [status, projects, worldSpecs, worldPendingInbox, inbox, specs, plans] = await Promise.all([
      apiFetch('/v1/status'),
      apiFetch('/v1/projects'),
      apiFetch('/v1/specs?include_archived=true'),
      apiFetch('/v1/inbox?status=pending'),
      apiFetch(`/v1/inbox?${inboxParams}`),
      apiFetch(`/v1/specs?${specParams}`),
      apiFetch(`/v1/plans?${planParams}`),
    ]);

    state.projects = projects ?? [];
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

    const openCount = Number(status?.open_questions ?? state.worldPendingInbox.length);
    const navBadge = document.getElementById('nav-open-count');
    navBadge.textContent = String(openCount);
    navBadge.classList.toggle('has-critical', state.worldPendingInbox.some((q) => q.critical));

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
  renderInbox();
  renderPlans();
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
    mapFrame.hidden = true;
    directorySec.hidden = true;
    nodesRoot.replaceChildren();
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
  nodesRoot.replaceChildren(...pins);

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
    garrisonBtn.disabled = true;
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
  buildBtn.textContent = state.buildMode ? 'Done Building' : 'Build Village';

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

  const saveEdit = () => {
    const val = renameInput.value.trim();
    if (val) bld.label = val;
    if (areaInput) bld.filterArea = areaInput.value.trim();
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

/* ---------- GARRISON MISSION DISPATCH MODAL (Q4, Q7) ---------- */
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

function buildMissionOutput(proj) {
  const prompt = document.getElementById('m-prompt')?.value.trim() ?? '';
  const workflow = document.getElementById('m-workflow')?.value || 'Single Mission';
  const model = document.getElementById('m-model')?.value.trim() || 'opus';
  const effort = document.getElementById('m-effort')?.value || 'high';
  const tags = normalizeTags(document.getElementById('m-tags')?.value ?? '');

  if (!prompt) {
    return { ok: false, error: 'Enter a mission goal / prompt before copying.', text: '' };
  }

  if (state.garrisonFormat === 'brief') {
    const headerParts = ['Mission', proj?.slug || 'workspace', workflow, model, effort];
    if (tags.length) headerParts.push(tags.join(' '));
    return { ok: true, error: '', text: `[${headerParts.join(' | ')}]\n${prompt}` };
  }

  const projectPath = proj?.path?.trim() ?? '';
  if (!projectPath) {
    return {
      ok: false,
      error: 'Selected project has no filesystem path configured. Switch to "Brief only" or register a project path.',
      text: '',
    };
  }

  const tagSegment = tags.length ? ` | ${tags.join(' ')}` : '';
  const fullBrief = `[${workflow}${tagSegment}] ${prompt}`;
  const cmd = `cd ${shellQuote(projectPath)} && agy --model ${shellQuote(model)} --effort ${shellQuote(effort)} -i ${shellQuote(fullBrief)}`;
  return { ok: true, error: '', text: cmd };
}

function updateMissionPreview() {
  const proj = getActiveVillageProject();
  const outEl = document.getElementById('m-output');
  const errEl = document.getElementById('m-form-error');
  const result = buildMissionOutput(proj);

  if (result.ok) {
    outEl.value = result.text;
    errEl.hidden = true;
  } else {
    outEl.value = '';
    if (document.getElementById('m-prompt').value.trim()) {
      errEl.textContent = result.error;
      errEl.hidden = false;
    } else {
      errEl.hidden = true;
    }
  }
  return result;
}

function openMissionDialog(proj) {
  const target = proj || getActiveVillageProject();
  if (!target) return;

  const dialog = document.getElementById('mission-dialog');
  document.getElementById('m-dialog-meta').replaceChildren(
    el('span', { class: 'pill pill-rec' }, target.name),
    target.type ? el('span', { class: 'pill pill-agent' }, target.type) : null,
    target.path ? el('span', { class: 'mono-meta' }, target.path) : null,
  );
  document.getElementById('m-form-error').hidden = true;
  document.getElementById('m-copy-status').textContent = '';

  syncMissionFormatButtons();
  updateMissionPreview();

  if (!dialog.open) dialog.showModal();
  document.getElementById('m-prompt')?.focus();
}

async function submitMissionCopy(event) {
  event.preventDefault();
  const proj = getActiveVillageProject();
  const errEl = document.getElementById('m-form-error');
  const statusEl = document.getElementById('m-copy-status');
  const outEl = document.getElementById('m-output');

  const result = buildMissionOutput(proj);
  if (!result.ok) {
    errEl.textContent = result.error;
    errEl.hidden = false;
    statusEl.textContent = '';
    return;
  }

  errEl.hidden = true;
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
function renderKanban() {
  const board = document.getElementById('kanban-board');
  const sub = document.getElementById('quest-workflow-sub');
  if (sub) {
    sub.textContent = `${state.workflow.label} workflow · Drag cards between columns to move specs.`;
  }

  const stages = workflowStagesForSpecs(state.workflow, state.specs);
  const knownIds = new Set(state.workflow.stages.map((s) => s.id));
  const byCol = groupItems(state.specs, (s) => {
    const col = s.column || 'Backlog';
    return knownIds.has(col) ? col : state.workflow.otherStage.id;
  });

  const cols = stages.map((stage) => {
    const cards = byCol[stage.id] ?? [];
    const allowDrop = !stage.synthetic;

    const colNode = el(
      'section',
      {
        class: 'kanban-col',
        dataset: { column: stage.id },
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
                if (payload.column === stage.id) return;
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

  board.replaceChildren(...cols);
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
function renderInbox() {
  const root = document.getElementById('inbox-sections');
  if (!state.inbox.length) {
    root.replaceChildren(el('div', { class: 'empty-state' }, 'No questions in this view.'));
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
  const sections = Object.entries(grouped).map(([heading, rows]) =>
    el(
      'section',
      { class: 'inbox-group' },
      el(
        'div',
        { class: 'inbox-group-header' },
        el('h2', { class: 'inbox-group-title' }, heading),
        el('span', { class: 'pill' }, String(rows.length)),
      ),
      ...rows.map((row) =>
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
          el('span', { class: 'pill' }, row.status === 'confirmed' || row.status === 'delivered' ? 'View' : 'Answer'),
        ),
      ),
    ),
  );

  root.replaceChildren(...sections);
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
              { class: `pill${it.status === 'done' ? ' pill-rec' : it.status === 'blocked' ? ' pill-blocked' : ''}` },
              it.column || it.status,
            ),
          ),
        ),
      ),
    ),
  );

  root.replaceChildren(...cards);
}

/* ---------- QUESTION SCROLL DIALOG ---------- */
async function openQuestionDialog(id) {
  const dialog = document.getElementById('question-dialog');
  const errBox = document.getElementById('q-form-error');
  errBox.hidden = true;

  try {
    const q = await apiFetch(`/v1/questions/${encodeURIComponent(id)}`);
    state.activeQuestion = q;
    const raw = q.question ?? {};

    document.getElementById('q-dialog-title').replaceChildren(...renderInlineMarkdown(q.title));
    document.getElementById('q-dialog-meta').replaceChildren(
      el('span', { class: 'pill' }, q.kind),
      q.spec_id ? el('span', { class: 'pill pill-agent' }, q.spec_id) : null,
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
      controls.replaceChildren(...buildQuestionControls(q, raw));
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
    syncQuestionDialogView();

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

function buildQuestionControls(q, raw) {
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
          el('input', { type: 'radio', name: 'stamp', value: 'true', required: q.critical }),
          el('span', {}, 'Approve (Yes)'),
        ),
        el(
          'label',
          { class: 'stamp-choice is-deny' },
          el('input', { type: 'radio', name: 'stamp', value: 'false', required: q.critical }),
          el('span', {}, 'Reject (No)'),
        ),
      ),
    );
  }

  if (Array.isArray(raw.options) && raw.options.length > 0) {
    for (const opt of raw.options) {
      nodes.push(
        el(
          'label',
          { class: `option-card${opt.recommended ? ' is-recommended' : ''}` },
          el('input', { type: 'radio', name: 'choice', value: opt.key, checked: Boolean(opt.recommended) }),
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
      nodes.push(
        el(
          'label',
          { class: 'option-card' },
          el('input', { type: 'checkbox', name: 'item', value: it.id, checked: true }),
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

  nodes.push(
    el('label', { for: 'q-note-input', class: 'field-label' }, 'Note / owner words'),
    el('textarea', {
      id: 'q-note-input',
      class: 'text-area',
      placeholder: 'Optional rationale or free-text answer...',
      maxlength: '3500',
    }),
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

  const colSel = document.getElementById('s-move-column');
  colSel.replaceChildren(
    ...state.workflow.stages.map((st) => el('option', { value: st.id, selected: st.id === d.column }, st.label)),
  );
  syncStatusOptionsForColumn(colSel.value, d.status || 'doing');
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
    el('div', {}, el('div', { class: 'field-label' }, 'Raw Markdown'), el('pre', { class: 'agent-pre' }, ctx.raw_markdown || '')),
  );
}

function syncStatusOptionsForColumn(column, preferredStatus) {
  const sel = document.getElementById('s-move-status');
  const allowed = stageAllowedStatuses(state.workflow, column);
  for (const opt of sel.options) {
    opt.disabled = !allowed.includes(opt.value);
  }
  sel.value = allowed.includes(preferredStatus) ? preferredStatus : allowed[0];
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
  for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
    dialog.addEventListener('close', () => {
      dialog.returnValue = '';
    });
  }

  /* Fallback for browsers without <dialog closedby="any"> (e.g. Safari). */
  if (!('closedBy' in HTMLDialogElement.prototype)) {
    const outside = (e, dialog) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
      let pressedOutside = false;
      dialog.addEventListener('pointerdown', (e) => {
        pressedOutside = outside(e, dialog);
      });
      dialog.addEventListener('pointerup', (e) => {
        if (pressedOutside && outside(e, dialog)) dialog.close();
      });
    }
  }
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

  for (const evt of ['QuestionAsked', 'QuestionWithdrawn', 'AnswerConfirmed', 'AnswerDelivered', 'SpecChanged', 'ProjectRegistered']) {
    es.addEventListener(evt, () => {
      void refreshAll();
    });
  }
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
      if (document.getElementById('mission-dialog')?.open) updateMissionPreview();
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

function init() {
  wireDialogFallbacks();
  wireThemeAndStorageSync();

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

  document.getElementById('open-garrison-btn').addEventListener('click', () => openMissionDialog());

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
      updateMissionPreview();
    });
  }

  for (const id of ['m-prompt', 'm-workflow', 'm-model', 'm-effort', 'm-tags']) {
    const field = document.getElementById(id);
    if (field) {
      field.addEventListener('input', updateMissionPreview);
      field.addEventListener('change', updateMissionPreview);
    }
  }

  document.getElementById('m-dispatch-form').addEventListener('submit', submitMissionCopy);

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
      document.getElementById(btn.dataset.closeDialog)?.close();
    });
  }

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
    noteInput.focus();
  });

  document.getElementById('q-answer-form').addEventListener('submit', submitQuestionAnswer);
  document.getElementById('s-move-form').addEventListener('submit', submitSpecMove);
  document.getElementById('s-log-form').addEventListener('submit', submitSpecLog);

  wireSSE();
  void refreshAll();
}

init();
