import { transitionView } from '/assets/core/dom.js';
import { createViewScheduler } from '/assets/core/view-scheduler.js';
import { createTabSync } from '/assets/core/http.js';
import { offerSignIn, signInOffered } from '/assets/core/sign-in-again.js';
import { formatHubError } from '/assets/core/hub-errors.js';
import { line } from '/assets/core/plain-text.js';
import { createRealtimeClient } from '/assets/core/realtime.js';
import { attachComposerEnhancements } from '/assets/attachments.js';
import { refreshReviews } from '/assets/app/mission-review.js';
import { createCodeReviewModal } from '/assets/code-review.js';
import { renderInlineMarkdown as renderInlineMarkdownShared, renderMarkdown as renderMarkdownShared } from '/assets/markdown.js';
import { createScoutController } from '/assets/scout.js';
import { createMissionTimeline, isOwnerQuestionTool } from '/assets/mission-timeline.js';
import { createMissionsController } from '/assets/missions.js';
import { createKnowledgeController } from '/assets/knowledge.js';
import { createModulesDialog } from '/assets/modules.js';
import { createStewardController } from '/assets/steward.js';
import { applyPanelI18n, panelText } from '/assets/steward/i18n.js';
import { createWorldMapController } from '/assets/app/world-map.js';
import {
  BUILDING_CATALOG,
  GRID_SIZE,
  MAX_BUILDINGS_PER_VILLAGE,
  clampGridCoord,
  createVillageController,
  defaultVillageLayout,
  getBlueprint,
} from '/assets/app/village.js';
import {
  normalizeTheme as normalizeVillageTheme,
  resolveGridSize as resolveVillageGridSize,
} from '/assets/app/village-rules.js';
import { createMissionDialogController } from '/assets/app/mission-dialog.js';
import { watchWaits } from '/assets/app/mission-waiting.js';
import { directoriesLeft } from '/assets/app/mission-worktree.js';
import { createKanbanPlansViews } from '/assets/app/kanban-plans.js';
import { createQuestionDialogController, loadAllRoundDrafts } from '/assets/app/question-dialog.js';
import { createSpecDialogController } from '/assets/app/spec-dialog.js';
import { createSpecChecksController } from '/assets/app/spec-checks.js';
import { createWorkflowEditorController } from '/assets/app/workflow-editor.js';
import {
  DEFAULT_WORKFLOW,
  computeBuildingMetrics,
  computeProjectTaskTotals,
  findWorkflowStage,
  groupItems,
  hashToView,
  isActiveMission,
  normalizeTags,
  normalizeWorkflowDef,
  shellQuote,
  stageAllowedStatuses,
  viewToHash,
  visibleSpecTags,
  workflowStagesForSpecs,
} from '/assets/app/workflow-metrics.js';
import { createInboxView } from '/assets/app/inbox.js';
import { createImproveController } from '/assets/app/orders-improve.js';
import { createOrdersController } from '/assets/app/orders.js';
import { createSettingsView } from '/assets/app/settings.js';
import { createImproveSettings } from '/assets/settings/improve.js';
import { createEmpireMapView } from '/assets/app/empire-map-view.js';
import { getEmpireMap } from '/assets/app/campaigns.js';
import { createCampaignsView } from '/assets/app/campaigns-view.js';
import { createWorldController } from '/assets/app/world-controller.js';
import { worldName, worldPremise, worlds } from '/assets/app/worlds.js';
import { parseSettingsHash, settingsHash } from '/assets/settings/registry.js';
import { createZenController } from '/assets/app/zen-controller.js';
import { ZEN_MODE_STORAGE_KEY, loadZenPreference, saveZenPreference } from '/assets/app/zen-state.js';

const SVG_NS = 'http://www.w3.org/2000/svg';
/* The first nine are the 1-9 shortcuts; settings sits after them and opens with ",". */
const RAIL_VIEWS = ['village', 'world', 'missions', 'inbox', 'kanban', 'orders', 'scout', 'knowledge', 'plans', 'campaigns', 'settings'];
const THEME_STORAGE_KEY = 'agentink-color-scheme';
const DENSITY_STORAGE_KEY = 'agentink-ui-density';
const VILLAGE_LAYOUT_PREFIX = 'agentink-village-layout-v1:';
const GARRISON_FORMAT_KEY = 'agentink-garrison-format';
const QUESTION_EXPANDED_KEY = 'agentink-question-expanded';
const QUESTION_NOTE_PREFIX = 'agentink-question-note:';

const state = {
  workflow: DEFAULT_WORKFLOW,
  workflowsByProject: new Map(),
  workflowPresets: [],
  hubStatus: null,
  missions: [],
  missionsLoaded: false,
  hosts: [],
  missionPreview: null,
  missionIdempKey: '',
  view: 'world',
  zenMode: false,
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
  villageMutationSeq: 0,
  missionsSeq: 0,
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

function sanitizeVillageLayout(raw) {
  const fallback = defaultVillageLayout();
  if (!raw || typeof raw !== 'object' || !Array.isArray(raw.buildings)) {
    return fallback;
  }

  const gridSize = resolveVillageGridSize(raw);
  const theme = normalizeVillageTheme(raw.theme);
  const style = typeof raw.style === 'string' ? raw.style.trim().toLowerCase().slice(0, 32) : '';
  const seed = typeof raw.seed === 'string' ? raw.seed.trim().slice(0, 96) : '';

  const seenTiles = new Set();
  const seenIds = new Set();
  const cleanBuildings = [];

  for (const item of raw.buildings) {
    if (cleanBuildings.length >= MAX_BUILDINGS_PER_VILLAGE) break;
    if (!item || typeof item !== 'object') continue;
    const bp = BUILDING_CATALOG.find((c) => c.type === item.type);
    if (!bp) continue;
    const gx = clampGridCoord(item.gx, gridSize);
    const gy = clampGridCoord(item.gy, gridSize);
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
      const gx = clampGridCoord(parts[0], gridSize);
      const gy = clampGridCoord(parts[1], gridSize);
      const key = `${gx},${gy}`;
      if (!roadSeen.has(key)) {
        roadSeen.add(key);
        cleanRoads.push(key);
      }
    }
  }

  const cleanTiles = [];
  if (Array.isArray(raw.tiles)) {
    const tileSeen = new Set();
    for (const t of raw.tiles) {
      if (!t || typeof t !== 'object') continue;
      const gx = clampGridCoord(t.gx, gridSize);
      const gy = clampGridCoord(t.gy, gridSize);
      const key = `${gx},${gy}`;
      if (tileSeen.has(key)) continue;
      tileSeen.add(key);
      const kind = typeof t.kind === 'string' && t.kind.trim() ? t.kind.trim().toLowerCase() : 'grass';
      const elevation = Number(t.elevation) > 0 ? 1 : 0;
      const prop = typeof t.prop === 'string' ? t.prop.trim().toLowerCase() : '';
      cleanTiles.push({ gx, gy, kind, elevation, prop });
    }
  }

  return {
    gridSize,
    theme,
    style,
    seed,
    buildings: cleanBuildings,
    roads: cleanRoads,
    tiles: cleanTiles,
  };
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
    const pl = document.documentElement.lang === 'pl';
    const detail = formatHubError(err, pl ? 'pl' : 'en');
    showBanner(pl ? `Nie udało się zapisać układu wioski w hubie: ${detail}` : `Could not save village layout to hub: ${detail}`, 'error');
  });
}

function saveVillageLayout(slug, layout) {
  if (!slug) return;
  state.villageMutationSeq += 1;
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
  state.villageMutationSeq += 1;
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
    const pl = document.documentElement.lang === 'pl';
    const detail = formatHubError(err, pl ? 'pl' : 'en');
    showBanner(pl ? `Nie udało się zresetować układu wioski w hubie: ${detail}` : `Could not reset village layout on hub: ${detail}`, 'error');
  });
}

async function refreshProjectVillage(slug) {
  if (!slug) return;
  const seq = state.villageMutationSeq;
  try {
    const pv = await apiFetch(`/v1/projects/${encodeURIComponent(slug)}/village`);
    if (state.villageMutationSeq !== seq || !pv?.layout) return;
    const clean = sanitizeVillageLayout(pv.layout);
    state.layouts.set(slug, clean);
    if (pv.source === 'file') {
      try {
        localStorage.setItem(`${VILLAGE_LAYOUT_PREFIX}${slug}`, JSON.stringify(clean));
      } catch {
        // Ignore storage write errors.
      }
    }
    if (state.view === 'village' && getActiveVillageProject()?.slug === slug && !state.zenMode) {
      viewScheduler.markDirty('village', 'world');
      viewScheduler.renderIfDirty('village');
    } else {
      viewScheduler.markDirty('village', 'world');
    }
  } catch {
    // Keep current in-memory layout on transient fetch error.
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

function saveGarrisonFormat(fmt) {
  state.garrisonFormat = fmt === 'brief' ? 'brief' : 'agy';
  try {
    localStorage.setItem(GARRISON_FORMAT_KEY, state.garrisonFormat);
  } catch {
    // Ignore storage errors.
  }
}

function workflowForProject(slug) {
  if (slug && state.workflowsByProject.has(slug)) {
    return state.workflowsByProject.get(slug);
  }
  return DEFAULT_WORKFLOW;
}

function projectTaskTotals(slug) {
  return computeProjectTaskTotals(slug, state.worldSpecs, state.worldPendingInbox);
}

function getBuildingMetrics(project, bld) {
  return computeBuildingMetrics({
    project,
    bld,
    bp: getBlueprint(bld.type),
    workflow: workflowForProject(project.slug),
    worldSpecs: state.worldSpecs,
    worldPendingInbox: state.worldPendingInbox,
    projMissions: missionsForProject(project.slug),
  });
}

async function apiFetch(path, options = {}) {
  const { timeoutMs, headers: rawHeaders, ...rest } = options;
  const headers = new Headers(rawHeaders || undefined);
  const method = String(rest.method || 'GET').toUpperCase();
  const isMutating = method === 'POST' || method === 'PUT' || method === 'PATCH' || method === 'DELETE';
  const isFormData = typeof FormData !== 'undefined' && rest.body instanceof FormData;
  if ((typeof rest.body === 'string' || (isMutating && !isFormData)) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const signal = rest.signal ?? AbortSignal.timeout(timeoutMs ?? 10_000);
  const res = await fetch(path, { ...rest, headers, signal });
  offerSignIn(res);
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
function showBanner(msg, kind = 'info', action = null) {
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
    ...(action
      ? [el('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: action.title, onClick: () => { showBanner(''); void action.onClick(); } }, action.label)]
      : []),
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
  const projSel = document.getElementById('project-filter');
  if (projSel) projSel.value = slug;
  const planSel = document.getElementById('kanban-plan-filter');
  if (planSel) planSel.value = '';
  const areaSel = document.getElementById('kanban-area-filter');
  if (areaSel) areaSel.value = '';
}

let codeReviewModal = null;
let missionDialogAttachments = null;
let stewardController = null;

/* The active world is owned by the server; this controller loads the packs and follows it (ADR 0029). */
let campaignsView = null;
let empireMapView = null;
const worldController = createWorldController({
  apiFetch: (path, options) => apiFetch(path, options),
  onChange: () => {
    applyPanelI18n(document.documentElement.lang || 'en');
    renderWorldSetting();
    viewScheduler.markDirty('village', 'world', 'campaigns', 'scout', 'settings');
    if (!state.zenMode) {
      viewScheduler.renderIfDirty(state.view);
    }
  },
});

/* The big Imperium map lives in the World Map view; the Expeditions view keeps the concrete expeditions. */
/** Worlds with an empire map show only that map on World Map (INK-24); others keep the settlement map. */
function renderWorldMode() {
  const host = document.getElementById('world-empire-map'); const frame = document.getElementById('world-map-frame');
  if (!host || !frame) return;
  const has = Boolean(getEmpireMap(worlds.getActive()));
  host.hidden = !has;
  frame.classList.toggle('is-covered', has);
  if (has) empireMapView?.render();
}

function renderWorldSetting() {
  const select = document.getElementById('settings-world');
  if (!select) return;
  const lang = document.documentElement.lang === 'pl' ? 'pl' : 'en';
  for (const opt of select.options) {
    opt.textContent = worldName(worlds.get(opt.value), lang) || opt.textContent;
  }
  select.value = worlds.getActive();
  const premise = document.getElementById('settings-world-premise');
  if (premise) premise.textContent = worldPremise(worlds.activeWorld(), lang);
  for (const btn of document.querySelectorAll('[data-village-theme-btn]')) {
    const on = btn.dataset.villageThemeBtn === worlds.getActive();
    btn.classList.toggle('is-active', on);
    btn.setAttribute('aria-pressed', String(on));
  }
}
const settingsView = createSettingsView({
  onShow: () => void improveSettings.show(),
  getLanguage: () => document.documentElement.lang || 'en',
  getHubStatus: () => state.hubStatus,
  onRetry: () => void stewardController?.loadConfig(),
});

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
  const openCount = Number(state.hubStatus?.open_questions ?? state.worldPendingInbox.length);
  const total = openCount + waitingMissions().length;
  if (navBadge) {
    navBadge.textContent = String(total);
    navBadge.classList.toggle('has-critical', state.worldPendingInbox.some((q) => q.critical));
  }
  updateDocumentTitle();
}

/* INK-19: registered machines (ADR 0022). A machine's reach is live state, not
   an event, so the Missions view asks again every 30 s while it shows one; a
   mission's own status never moves because of it. */
const HOSTS_POLL_MS = 30_000;
let hostsPolling = false;

async function refreshHosts() {
  if (hostsPolling) return;
  hostsPolling = true;
  try {
    const resp = await apiFetch('/v1/hosts');
    state.hosts = resp?.hosts ?? [];
    if (state.view === 'missions') missionsController.render();
  } catch {
    /* the next poll or full sync tries again */
  } finally {
    hostsPolling = false;
  }
}

setInterval(() => {
  if (state.view === 'missions' && state.hosts.length && !document.hidden) void refreshHosts();
}, HOSTS_POLL_MS);

watchWaits(() => state.missions, () => void refreshMissions());

/* The hub answers a dismissal and a branch action with no body (204/202). */
async function hostRequest(path, method, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(10_000),
  });
  if (res.ok) return;
  let msg = `HTTP ${res.status}`;
  try {
    const b = await res.json();
    if (b?.error) msg = b.error;
  } catch {
    // Keep the status.
  }
  const err = new Error(msg);
  err.status = res.status;
  throw err;
}

const BRANCH_DONE = {
  release: 'Hub sprawdza gałąź jeszcze raz i wypchnie ją, jeśli nic nowego jej nie wstrzyma.',
  retry: 'Hub sprawdza gałąź ponownie przed wypchnięciem.',
  drop: 'Gałąź porzucona.',
};

async function runBranchAction(missionId, action, btn) {
  if (btn) btn.disabled = true;
  try {
    await hostRequest(action.path, action.method, action.body);
    showBanner(BRANCH_DONE[action.kind] || action.label);
  } catch (err) {
    // 409: the hub's list moved on since it was shown; show the new one.
    const msg = err.status === 409 ? 'Gałąź zmieniła się od wyświetlenia: sprawdź ją jeszcze raz.' : `${action.label}: ${err.message}`;
    showBanner(msg, 'error');
  } finally {
    if (btn) btn.disabled = false;
    refreshMissions();
  }
}

async function dismissHostAttention(item, btn) {
  if (btn) btn.disabled = true;
  try {
    await hostRequest(item.dismiss.path, item.dismiss.method);
    state.hosts = state.hosts.map((h) => ({ ...h, attention: (h.attention ?? []).filter((a) => a.id !== item.id) }));
    missionsController.render();
  } catch (err) {
    if (btn) btn.disabled = false;
    showBanner(`Nie udało się odrzucić: ${err.message}`, 'error');
  }
}

function renderWaitingViews() {
  renderNavOpenCount();
  missionsController.updateNavBadge();
  viewScheduler.markDirty('village', 'inbox', 'missions');
  if (state.zenMode) {
    zenController.render();
  } else {
    viewScheduler.renderIfDirty(state.view);
  }
  if (document.getElementById('mission-dialog')?.open) {
    renderMissionHistoryInDialog();
  }
  scheduleInboxTimer();
}

/* Debounced Quest Board overlay refresh: keeps spec cards' mission_overlay fresh
   without a full workspace rescan whenever missions, prep, or answers change (ADR 0077). */
let specsRefreshTimer = null;

function refreshSpecs() {
  if (specsRefreshTimer) return;
  specsRefreshTimer = setTimeout(async () => {
    specsRefreshTimer = null;
    try {
      const qs = new URLSearchParams();
      if (state.project) qs.set('project', state.project);
      if (state.kanbanPlan) qs.set('plan_id', state.kanbanPlan);
      if (state.includeArchived) qs.set('include_archived', 'true');
      const query = qs.toString();
      const [scoped, all] = await Promise.all([
        apiFetch(`/v1/specs${query ? `?${query}` : ''}`),
        state.project || state.kanbanPlan ? apiFetch(`/v1/specs${state.includeArchived ? '?include_archived=true' : ''}`).catch(() => null) : Promise.resolve(null),
      ]);
      if (Array.isArray(scoped)) {
        state.specs = scoped;
        state.worldSpecs = Array.isArray(all) ? all : scoped;
      }
      viewScheduler.markDirty('kanban');
      if (!state.zenMode) {
        viewScheduler.renderIfDirty(state.view);
      }
    } catch {
      /* next event or full refresh retries */
    }
  }, 200);
}

/* MissionStateChanged patches the missions alone; the rest of the panel
   stays as it is (Must not 6). */
let missionsRefreshTimer = null;

function refreshMissions() {
  if (missionsRefreshTimer) return;
  missionsRefreshTimer = setTimeout(async () => {
    missionsRefreshTimer = null;
    const seq = ++state.missionsSeq;
    try {
      const [next, hostsResp] = await Promise.all([
        apiFetch('/v1/missions?limit=500'),
        apiFetch('/v1/hosts').catch(() => null),
      ]);
      if (seq !== state.missionsSeq) return;
      if (Array.isArray(next)) {
        state.missions = next;
        state.missionsLoaded = true;
      }
      if (hostsResp) state.hosts = hostsResp.hosts ?? [];
      renderWaitingViews();
      missionsController.invalidateResume({ silent: true });
      refreshSpecs();
    } catch {
      /* the next event or full sync tries again */
    }
  }, 200);
}

/* Fast, targeted Inbox patch: fetches only status + inbox endpoints (2 requests
   in the default view) and cancels stale overlapping requests via AbortController. */
let inboxRefreshTimer = null;
let inboxFetchAC = null;

function refreshInbox() {
  if (inboxRefreshTimer) return;
  inboxRefreshTimer = setTimeout(async () => {
    inboxRefreshTimer = null;
    if (inboxFetchAC) {
      inboxFetchAC.abort();
    }
    const ac = new AbortController();
    inboxFetchAC = ac;
    try {
      const inboxParams = new URLSearchParams({ status: state.inboxStatus });
      if (state.project) inboxParams.set('project', state.project);
      const sameAsPending = state.inboxStatus === 'pending' && !state.project;

      const reqs = [
        apiFetch('/v1/status', { signal: ac.signal }),
        apiFetch('/v1/inbox?status=pending', { signal: ac.signal }),
      ];
      if (!sameAsPending) {
        reqs.push(apiFetch(`/v1/inbox?${inboxParams.toString()}`, { signal: ac.signal }));
      }
      const [status, worldPendingInbox, filteredInbox] = await Promise.all(reqs);
      if (ac.signal.aborted) return;

      state.hubStatus = status;
      hubStatusChanged();
      state.worldPendingInbox = worldPendingInbox || [];
      state.inbox = sameAsPending ? state.worldPendingInbox : (filteredInbox || []);

      renderNavOpenCount();
      viewScheduler.markDirty('inbox', 'world', 'village', 'kanban', 'plans', 'missions');
      if (state.zenMode) {
        zenController.render();
      } else if (state.view === 'kanban') {
        renderSideQuests();
        renderPeekDrawer();
      } else {
        viewScheduler.renderIfDirty(state.view);
      }
      missionsController.invalidateResume({ silent: true });
      stewardController?.refreshContextTray?.();
    } catch {
      /* Abort or transient error; next SSE event or resync retries cleanly. */
    } finally {
      if (inboxFetchAC === ac) {
        inboxFetchAC = null;
      }
    }
  }, 80);
}

function updateDocumentTitle() {
  const proj = getActiveVillageProject();
  let baseTitle = 'AgentInk — Forest Village & Quest Hub';
  if (state.zenMode) {
    baseTitle = 'Zen Mode — AgentInk';
  } else switch (state.view) {
    case 'world':
      baseTitle = 'World Map — AgentInk';
      break;
    case 'village':
      baseTitle = proj ? `${proj.name} Village — AgentInk` : 'Village — AgentInk';
      break;
    case 'kanban':
      baseTitle = 'Quest Board — AgentInk';
      break;
    case 'missions':
      baseTitle = 'Missions — AgentInk';
      break;
    case 'inbox':
      baseTitle = 'Inbox — AgentInk';
      break;
    case 'plans':
      baseTitle = 'Base Plans — AgentInk';
      break;
    case 'scout':
      baseTitle = 'Scout Expedition Map — AgentInk';
      break;
    case 'campaigns':
      baseTitle = 'Campaigns — AgentInk';
      break;
    case 'orders':
      baseTitle = 'Orders — AgentInk';
      break;
    case 'knowledge':
      baseTitle = 'Knowledge Base & Business Reports — AgentInk';
      break;
    default:
      break;
  }
  const openCount = Number(state.hubStatus?.open_questions ?? state.worldPendingInbox.length);
  const total = openCount + waitingMissions().length;
  document.title = total > 0 ? `(${total}) ${baseTitle}` : baseTitle;
}

/* The Settings view shows live hub facts (About, the Hub card). */
function hubStatusChanged() {
  settingsView.renderAbout();
  stewardController?.refreshSettingsHub?.();
}

function switchView(name, updateHash = true, opts = {}) {
  if (!RAIL_VIEWS.includes(name)) return Promise.resolve();
  if (state.zenMode && updateHash) {
    exitZenMode({ skipHash: true, skipRender: true });
  }
  const prevView = state.view;
  const applySwitch = () => {
    const showFull = !state.zenMode;
    if (prevView && prevView !== name) {
      if (prevView === 'village') villageCtrl.setVisible(false);
      if (prevView === 'scout') scoutController.setVisible(false);
      if (prevView === 'missions') missionsController.setVisible(false);
      if (prevView === 'knowledge') knowledgeController.setVisible(false);
    }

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
        history.replaceState(null, '', name === 'settings' ? settingsHash(opts.section || '') : viewToHash(name));
      } catch {
        // Ignore history errors in restricted contexts.
      }
    }
    updateDocumentTitle();
    renderHeaderState();

    villageCtrl.setVisible(showFull && name === 'village');
    scoutController.setVisible(showFull && name === 'scout');
    missionsController.setVisible(showFull && name === 'missions', { render: false });
    knowledgeController.setVisible(showFull && name === 'knowledge');
    if (name === 'orders' && !ordersController.isLoaded()) {
      void ordersController.load();
    }
    if (name === 'settings') {
      settingsView.show(opts.section || parseSettingsHash(window.location.hash) || '');
    }
    if (showFull) {
      if (name === 'missions') {
        viewScheduler.markDirty('missions');
      }
      viewScheduler.renderIfDirty(name);
    }
    stewardController?.refreshContextTray?.();
  };

  const panel = document.getElementById(`view-${name}`);
  const headingId = panel?.getAttribute('aria-labelledby');
  const focusTarget = (updateHash && prevView && prevView !== name)
    ? ((headingId && document.getElementById(headingId)) || panel)
    : null;

  return transitionView(applySwitch, {
    focusTarget,
    skipAnimation: true,
  });
}

let topbarResizeObserver = null;
let observedZenTopbar = null;

function syncTopbarHeight() {
  const target = state.zenMode
    ? document.querySelector('.zen-topbar')
    : document.querySelector('.top-bar');
  const rectH = target ? Math.round(target.getBoundingClientRect().height) : 0;
  const fallback = state.zenMode ? 44 : 48;
  const h = Math.max(40, rectH || fallback);
  document.documentElement.style.setProperty('--topbar-h', `${h}px`);
}

function observeZenTopbar() {
  if (!topbarResizeObserver) return;
  const zenBar = document.querySelector('.zen-topbar');
  if (zenBar && zenBar !== observedZenTopbar) {
    observedZenTopbar = zenBar;
    topbarResizeObserver.observe(zenBar);
  }
}

function enterZenMode({ updateHash = true, persist = true } = {}) {
  state.zenMode = true;
  document.body.classList.add('is-zen-mode');
  document.getElementById('app-workspace')?.classList.add('is-zen-mode');
  const viewZen = document.getElementById('view-zen');
  if (viewZen) viewZen.hidden = false;
  const toggleBtn = document.getElementById('zen-toggle-btn');
  if (toggleBtn) {
    toggleBtn.setAttribute('aria-pressed', 'true');
    toggleBtn.classList.add('is-active');
  }
  if (persist) {
    saveZenPreference(ZEN_MODE_STORAGE_KEY, '1');
  }
  if (updateHash) {
    try {
      history.replaceState(null, '', viewToHash('zen'));
    } catch {
      // Ignore history errors in restricted contexts.
    }
  }
  villageCtrl.setVisible(false);
  scoutController.setVisible(false);
  missionsController.setVisible(false);
  knowledgeController.setVisible(false);
  zenController.setVisible(true);
  if (!ordersController.isLoaded()) {
    void ordersController.load();
  }
  observeZenTopbar();
  syncTopbarHeight();
  updateDocumentTitle();
  stewardController?.refreshContextTray?.();
}

function exitZenMode({ updateHash = true, persist = true, skipHash = false, skipRender = false } = {}) {
  const shouldUpdateHash = updateHash && !skipHash;
  state.zenMode = false;
  document.body.classList.remove('is-zen-mode');
  document.getElementById('app-workspace')?.classList.remove('is-zen-mode');
  const viewZen = document.getElementById('view-zen');
  if (viewZen) viewZen.hidden = true;
  const toggleBtn = document.getElementById('zen-toggle-btn');
  if (toggleBtn) {
    toggleBtn.setAttribute('aria-pressed', 'false');
    toggleBtn.classList.remove('is-active');
  }
  if (persist) {
    saveZenPreference(ZEN_MODE_STORAGE_KEY, '0');
  }
  zenController.setVisible(false);
  if (!skipRender) {
    villageCtrl.setVisible(state.view === 'village');
    scoutController.setVisible(state.view === 'scout');
    missionsController.setVisible(state.view === 'missions', { render: false });
    knowledgeController.setVisible(state.view === 'knowledge');
    if (state.view === 'missions') {
      viewScheduler.markDirty('missions');
    }
  }
  if (shouldUpdateHash) {
    try {
      history.replaceState(null, '', viewToHash(state.view));
    } catch {
      // Ignore history errors in restricted contexts.
    }
  }
  syncTopbarHeight();
  updateDocumentTitle();
  if (!skipRender) {
    renderSharedChrome();
    viewScheduler.renderIfDirty(state.view);
  }
  stewardController?.refreshContextTray?.();
}

function toggleZenMode() {
  if (state.zenMode) exitZenMode();
  else enterZenMode();
}

function enterProjectVillage(slug) {
  state.activeVillageProject = slug;
  const layout = getVillageLayout(slug);
  if (!layout.buildings.some((b) => b.id === state.selectedBuildingId)) {
    state.selectedBuildingId = layout.buildings[0]?.id || null;
  }
  state.movingBuildingId = null;
  viewScheduler.markDirty('village');
  switchView('village');
}

async function refreshAll() {
  try {
    const villageSeqAtStart = state.villageMutationSeq;
    const missionsSeqAtStart = ++state.missionsSeq;
    const inboxParams = new URLSearchParams({ status: state.inboxStatus });
    if (state.project) inboxParams.set('project', state.project);

    const specParams = new URLSearchParams();
    if (state.project) specParams.set('project', state.project);
    if (state.kanbanPlan) specParams.set('plan_id', state.kanbanPlan);
    if (state.kanbanArea) specParams.set('area', state.kanbanArea);
    if (state.includeArchived) specParams.set('include_archived', 'true');

    const planParams = new URLSearchParams();
    if (state.project) planParams.set('project', state.project);

    const [status, projects, workflowsResp, presetsResp, villagesResp, missions, worldSpecs, worldPendingInbox, inbox, specs, plans, , hostsResp] = await Promise.all([
      apiFetch('/v1/status'),
      apiFetch('/v1/projects'),
      apiFetch('/v1/workflows').catch(() => ({ workflows: [] })),
      apiFetch('/v1/workflow-presets').catch(() => ({ presets: [] })),
      apiFetch('/v1/villages').catch(() => ({ villages: [] })),
      apiFetch('/v1/missions?limit=500').catch(() => null),
      apiFetch('/v1/specs?include_archived=true'),
      apiFetch('/v1/inbox?status=pending'),
      apiFetch(`/v1/inbox?${inboxParams}`),
      apiFetch(`/v1/specs?${specParams}`),
      apiFetch(`/v1/plans?${planParams}`),
      scoutController.refreshData(),
      apiFetch('/v1/hosts').catch(() => null),
    ]);

    state.hubStatus = status ?? null;
    hubStatusChanged();
    state.projects = projects ?? [];
    state.workflowPresets = presetsResp?.presets ?? [];
    state.workflowsByProject.clear();
    for (const pw of workflowsResp?.workflows ?? []) {
      if (pw?.project) {
        state.workflowsByProject.set(pw.project, normalizeWorkflowDef(pw));
      }
    }
    if (state.villageMutationSeq === villageSeqAtStart) {
      for (const pv of villagesResp?.villages ?? []) {
        if (!pv?.project || !pv.layout) continue;
        if (pv.source === 'file' || !state.layouts.has(pv.project)) {
          const clean = sanitizeVillageLayout(pv.layout);
          state.layouts.set(pv.project, clean);
          if (pv.source === 'file') {
            try {
              localStorage.setItem(`${VILLAGE_LAYOUT_PREFIX}${pv.project}`, JSON.stringify(clean));
            } catch {
              // Ignore storage write errors.
            }
          }
        }
      }
    }
    state.workflow = state.project ? workflowForProject(state.project) : DEFAULT_WORKFLOW;
    if (state.missionsSeq === missionsSeqAtStart && Array.isArray(missions)) {
      state.missions = missions;
      state.missionsLoaded = true;
    }
    if (hostsResp) state.hosts = hostsResp.hosts ?? [];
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

    renderSharedChrome();
    viewScheduler.markAllDirty();
    scheduleInboxTimer();

    if (!state.hasRoutedInitial) {
      state.hasRoutedInitial = true;
      const hashed = hashToView(window.location.hash);
      const savedZen = loadZenPreference(ZEN_MODE_STORAGE_KEY, '0') === '1';
      const defaultFullView = state.projects.length >= 1 ? 'village' : 'world';
      if (state.projects.length >= 1) {
        state.activeVillageProject = state.activeVillageProject || state.projects[0].slug;
      }
      if (hashed === 'zen') {
        switchView(defaultFullView, false);
        enterZenMode({ updateHash: false, persist: true });
      } else if (hashed) {
        switchView(hashed, false);
      } else {
        switchView(defaultFullView, false);
        if (savedZen) {
          enterZenMode({ updateHash: true, persist: false });
        }
      }
    } else {
      renderAllViews();
      if (!state.zenMode && state.view === 'knowledge') {
        knowledgeController.setVisible(true);
      }
      missionsController.invalidateResume({ silent: true });
    }

    clearBannerIfKind('sync-error');
  } catch (err) {
    if (!state.hasRoutedInitial) {
      state.hasRoutedInitial = true;
      viewScheduler.markAllDirty();
      const hashed = hashToView(window.location.hash);
      const savedZen = loadZenPreference(ZEN_MODE_STORAGE_KEY, '0') === '1';
      if (hashed === 'zen') {
        switchView('world', false);
        enterZenMode({ updateHash: false, persist: true });
      } else if (hashed) {
        switchView(hashed, false);
      } else {
        switchView('world', false);
        if (savedZen) {
          enterZenMode({ updateHash: true, persist: false });
        }
      }
    }
    const pl = document.documentElement.lang === 'pl';
    const detail = formatHubError(err, pl ? 'pl' : 'en');
    showBanner(pl ? `Błąd synchronizacji z hubem: ${detail}` : `Hub sync error: ${detail}`, 'sync-error');
  }
}

function renderSharedChrome() {
  renderHeaderState();
  renderFilterOptions();
  renderNavOpenCount();
  missionsController.updateNavBadge();
  scoutController.updateNavBadge();
}

function renderAllViews() {
  renderSharedChrome();
  viewScheduler.markAllDirty();
  if (state.zenMode) {
    zenController.render();
  } else {
    viewScheduler.renderActive(state.view);
  }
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
  const t = panelText(document.documentElement.lang);
  const projSel = document.getElementById('project-filter');
  const prevProj = state.project;
  projSel.replaceChildren(
    el('option', { value: '' }, t.allProjects || 'All projects'),
    ...state.projects.map((p) =>
      el('option', { value: p.slug, selected: p.slug === prevProj }, `${p.name} (${p.slug})`),
    ),
  );

  const planSel = document.getElementById('kanban-plan-filter');
  planSel.replaceChildren(
    el('option', { value: '' }, t.allPlans || 'All plans'),
    ...state.plans.map((pl) =>
      el('option', { value: pl.id, selected: pl.id === state.kanbanPlan }, pl.title || pl.id),
    ),
  );

  const areas = [...state.allAreas].toSorted();
  const areaSel = document.getElementById('kanban-area-filter');
  areaSel.replaceChildren(
    el('option', { value: '' }, t.allAreas || 'All areas'),
    ...areas.map((a) => el('option', { value: a, selected: a === state.kanbanArea }, a)),
  );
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

let ordersRefreshTimer = null;
function refreshOrders() {
  if (ordersRefreshTimer) return;
  ordersRefreshTimer = setTimeout(() => {
    ordersRefreshTimer = null;
    void ordersController.load();
  }, 120);
}

function wireSSE() {
  const badge = document.getElementById('sse-badge');
  const es = createRealtimeClient({
    url: '/v1/events',
    onStatus: (next) => {
      if (!badge) return;
      badge.dataset.sseState = next;
      const isPl = document.documentElement.lang === 'pl';
      const labels = isPl
        ? { live: 'na żywo', connecting: 'łączenie', reconnecting: 'ponowne łączenie', offline: 'offline' }
        : { live: 'live', connecting: 'connecting', reconnecting: 'reconnecting', offline: 'offline' };
      badge.textContent = labels[next] || next;
    },
    onResync: (reason) => {
      if (reason === 'fallback' && signInOffered()) return;
      refreshReviews();
      if (reason === 'reconnect' || reason === 'online') {
        scheduleRefresh();
        refreshOrders();
      } else {
        refreshInbox();
        refreshMissions();
      }
    },
  });

  for (const evt of [
    'QuestionAsked',
    'QuestionWithdrawn',
    'AnswerConfirmed',
    'AnswerBatchConfirmed',
    'AnswerDelivered',
    'InkReceived',
    'PagePublished',
  ]) {
    es.addEventListener(evt, () => {
      if (
        evt === 'QuestionAsked' ||
        evt === 'QuestionWithdrawn' ||
        evt === 'AnswerConfirmed' ||
        evt === 'AnswerBatchConfirmed'
      ) {
        zenController.invalidateDecisions();
      }
      refreshInbox();
    });
  }

  es.addEventListener('DeliveryFailed', (e) => {
    const t = panelText(document.documentElement.lang);
    let reason = '';
    try {
      const msg = JSON.parse(e.data || '{}');
      reason = line(msg?.reason || msg?.data?.reason).trim();
    } catch {
      // Fall back to generic message if payload is unparseable.
    }
    showBanner(t.deliveryFailedBanner(reason || 'unknown error'), 'error');
    refreshInbox();
    missionsController.invalidateResume({ silent: true });
  });

  for (const evt of [
    'SpecChanged',
    'SpecsRescanned',
    'ProjectRegistered',
    'MissionQueued',
    'MissionLaunching',
    'MissionRunning',
    'MissionFinished',
    'MissionFailed',
    'MissionStopped',
    'MissionReopened',
    'MissionRequeued',
    'MissionEndConfirmed',
    'MissionWorktreeRemoved',
    'MissionPrepStarted',
    'MissionPrepFinished',
    'MissionPrepFailed',
    'WorkflowUpdated',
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
          const slug = msg?.project || msg?.data?.project;
          if (slug) {
            void refreshProjectVillage(slug);
            return;
          }
        } catch {
          // Fall through to scheduled refresh on parse errors.
        }
      }
      scheduleRefresh();
    });
  }
  for (const evt of ['spec_checks_changed', 'SpecChanged', 'AnswerConfirmed', 'AnswerBatchConfirmed', 'QuestionWithdrawn']) {
    es.addEventListener(evt, (e) => {
      refreshSpecs();
      try {
        specChecksCtrl.onHubEvent(JSON.parse(e.data || '{}'));
      } catch {
        // A malformed event changes nothing; the rows are read when a spec is opened.
      }
    });
  }
  es.addEventListener('WorldSelected', () => void worldController.sync());
  es.addEventListener('ProjectModulesSet', (e) => {
    try {
      modulesDialog.onModulesChanged(JSON.parse(e.data || '{}').project);
    } catch {
      // A malformed event changes nothing; the window reads the map when opened.
    }
  });
  es.addEventListener('MissionStateChanged', refreshMissions);
  es.addEventListener('MissionRuntimeUpdated', refreshMissions);
  es.addEventListener('MissionBranchChanged', refreshMissions);
  for (const evt of ['ReviewCommentPut', 'ReviewCommentRemoved', 'ReviewFinished', 'ReviewDelivered', 'ReviewDeliveryFailed']) {
    es.addEventListener(evt, refreshReviews);
  }
  es.addEventListener('OrdersUpdated', refreshOrders);
  es.addEventListener('improve_changed', () => void improveCtrl.onHubEvent());
  es.addEventListener('KnowledgeUpdated', () => {
    if (knowledgeController.isVisible()) {
      void knowledgeController.loadGraph();
    }
  });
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
  viewScheduler?.markDirty('village');
  if (!state.zenMode && state.view === 'village') {
    viewScheduler?.renderIfDirty('village');
  }
}

function wireThemeAndStorageSync() {
  applyTheme(currentTheme());

  const tabSync = createTabSync('agentink-ui', (msg) => {
    if (msg && msg.type === 'theme') {
      applyTheme(msg.value === 'dark' ? 'dark' : 'light');
    }
  });

  const btn = document.getElementById('theme-toggle');
  if (btn) {
    btn.addEventListener('click', () => {
      const next = currentTheme() === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      tabSync.post({ type: 'theme', value: next });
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
      viewScheduler.markDirty('world', 'village');
      if (!state.zenMode) viewScheduler.renderIfDirty(state.view);
    } else if (e.key === null) {
      state.layouts.clear();
      viewScheduler.markDirty('world', 'village');
      if (!state.zenMode) viewScheduler.renderIfDirty(state.view);
    }
  });
}

async function copyTextHelper(text, okMsg) {
  const isPl = document.documentElement.lang === 'pl';
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(text);
      showBanner(okMsg || (isPl ? 'Skopiowano do schowka.' : 'Copied to clipboard.'));
      return;
    }
  } catch {
    // Fallback below.
  }
  showBanner(isPl ? 'Zaznacz tekst powyżej i naciśnij Cmd/Ctrl+C.' : 'Select the text above and press Cmd/Ctrl+C.');
}

async function retryQuestionDelivery(questionId) {
  if (!questionId) return false;
  const t = panelText(document.documentElement.lang);
  try {
    await apiFetch(`/v1/questions/${encodeURIComponent(questionId)}/retry-delivery`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}',
    });
    showBanner(t.retryWakeQueued, 'info');
    refreshInbox();
    missionsController.invalidateResume({ silent: true });
    return true;
  } catch (err) {
    if (err?.status === 429) {
      showBanner(t.retryWakeQueueFull, 'error');
    } else if (err?.status === 503) {
      showBanner(t.retryWakeUnavailable, 'error');
    } else if (err?.status === 403) {
      showBanner(t.retryWakeLocalOnly, 'error');
    } else if (err?.status === 409) {
      showBanner(t.retryWakeConflict(err.message || 'conflict'), 'error');
    } else {
      showBanner(t.deliveryFailedBanner(err?.message || 'retry failed'), 'error');
    }
    return false;
  }
}

/* ---------- FEATURE CONTROLLERS (MODULAR APP/* VIEWS & DIALOGS) ---------- */
const questionDialogCtrl = createQuestionDialogController({
  state,
  el,
  apiFetch,
  showBanner,
  refreshAll,
  renderInlineMarkdown,
  renderMarkdown,
  loadQuestionScratch,
  openSpecDialog: (...args) => specDialogCtrl.openSpecDialog(...args),
  renderSpecDialog: (...args) => specDialogCtrl.renderSpecDialog(...args),
  retryQuestionDelivery,
  onQuestionsAnswered: (items) => {
    missionsController.optimisticMarkAnswered(items);
    missionsController.invalidateResume({ silent: true });
  },
  askStewardAboutDecision: (q) => stewardController?.askAboutDecision?.(q),
});

const specChecksCtrl = createSpecChecksController({
  el,
  apiFetch,
  renderInlineMarkdown,
  openQuestionDialog: (...args) => questionDialogCtrl.openQuestionDialog(...args),
});

const specDialogCtrl = createSpecDialogController({
  state,
  el,
  apiFetch,
  showBanner,
  refreshAll,
  workflowForProject,
  findWorkflowStage,
  stageAllowedStatuses,
  visibleSpecTags,
  renderInlineMarkdown,
  renderMarkdown,
  openQuestionDialog: (...args) => questionDialogCtrl.openQuestionDialog(...args),
  openCodeInCodeMirror,
  specChecks: specChecksCtrl,
});

const missionDialogCtrl = createMissionDialogController({
  state,
  el,
  DEFAULT_WORKFLOW,
  apiFetch,
  showBanner,
  shellQuote,
  normalizeTags,
  workflowForProject,
  getActiveVillageProject,
  isActiveMission,
  isWaitingMission,
  missionsForProject,
  missionActivityLabel,
  openMissionTimeline: (ms) => openMissionTimeline(ms),
  getMissionsController: () => missionsController,
  getMissionDialogAttachments: () => missionDialogAttachments,
  onMissionLaunched: (m) => {
    if (!state.zenMode) return false;
    zenController.selectMission(m.mission_id, { ensureVisible: true });
    return true;
  },
  selectProjectFilter,
  switchView,
  refreshAll,
});

const worldMapCtrl = createWorldMapController({
  state,
  el,
  apiFetch,
  showBanner,
  shellQuote,
  projectTaskTotals,
  getVillageLayout,
  getBlueprint,
  enterProjectVillage,
  updateMissionPreview: (...args) => missionDialogCtrl.updateMissionPreview(...args),
  refreshAll,
  switchView,
  isActiveMission,
});

const villageCtrl = createVillageController({
  state,
  el,
  svgEl,
  showBanner,
  getActiveVillageProject,
  getVillageLayout,
  saveVillageLayout,
  projectTaskTotals,
  getBuildingMetrics,
  isWaitingMission,
  missionActivityLabel,
  renderInlineMarkdown,
  renderMissionRow: (...args) => missionDialogCtrl.renderMissionRow(...args),
  openMissionDialog: (...args) => missionDialogCtrl.openMissionDialog(...args),
  openQuestionDialog: (...args) => questionDialogCtrl.openQuestionDialog(...args),
  openSpecDialog: (...args) => specDialogCtrl.openSpecDialog(...args),
  selectProjectFilter,
  refreshAll,
  switchView,
});

const kanbanPlansViews = createKanbanPlansViews({
  state,
  el,
  DEFAULT_WORKFLOW,
  apiFetch,
  showBanner,
  clearBannerIfKind,
  refreshAll,
  selectProjectFilter,
  switchView,
  workflowForProject,
  findWorkflowStage,
  workflowStagesForSpecs,
  groupItems,
  visibleSpecTags,
  renderInlineMarkdown,
  openSpecDialog: (...args) => specDialogCtrl.openSpecDialog(...args),
  openQuestionDialog: (...args) => questionDialogCtrl.openQuestionDialog(...args),
  openMissionDialog: (...args) => missionDialogCtrl.openMissionDialog(...args),
  askStewardAboutDecision: (q) => stewardController?.askAboutDecision?.(q),
});

const {
  hasDirtyRoundDrafts,
  syncQuestionDirtyGuard,
  armDirtyCloseWarning,
  syncQuestionDialogView,
  stageActiveQuestionDraft,
  renderRoundNavBar,
  renderRoundSummaryPanel,
  openQuestionDialog,
  submitQuestionAnswer,
} = questionDialogCtrl;

const {
  openSpecDialog,
  syncStatusOptionsForColumn,
  submitSpecMove,
  submitSpecLog,
} = specDialogCtrl;

const {
  focusMission,
  sendMissionInput,
  stopMission,
  finishMission,
  reopenMission,
  requeueMission,
  releaseMission,
  removeWorktree,
  selectedMissionProject,
  renderMissionDialogMeta,
  renderMissionHistoryInDialog,
  applySelectedMissionProfileDefaults,
  syncMissionDependencyOptions,
  syncMissionWorkflowOptions,
  syncMissionCwdVisibility,
  syncMissionWorkflowHint,
  syncMissionProfilesAndBanner,
  syncMissionFormatButtons,
  updateMissionPreview,
  openMissionDialog,
  handleUploadError: handleMissionUploadError,
  submitMissionLaunch,
  submitMissionCopy,
} = missionDialogCtrl;

const {
  renderWorldMap,
  updateAddCityPreview,
  openAddCityDialog,
  pickFolderIntoAddCity,
  pickFolderIntoMissionCwd,
  submitAddCityAndInstall,
  copyAddCityCommand,
} = worldMapCtrl;

const { renderVillageView } = villageCtrl;
const { renderKanban, renderPeekDrawer, renderSideQuests, renderPlans, bindBoardControls, closePeek } = kanbanPlansViews;

const workflowEditorCtrl = createWorkflowEditorController({
  state,
  el,
  apiFetch,
  showBanner,
  refreshAll,
  openMissionDialog,
});
const { openWorkflowStudio } = workflowEditorCtrl;

const inboxView = createInboxView({
  state,
  el,
  apiFetch,
  showBanner,
  refreshAll,
  groupItems,
  renderInlineMarkdown,
  waitingMissions,
  missionActivityLabel,
  openQuestionDialog: (...args) => questionDialogCtrl.openQuestionDialog(...args),
  focusMission: (...args) => missionDialogCtrl.focusMission(...args),
  sendMissionInput: (...args) => missionDialogCtrl.sendMissionInput(...args),
  openMissionTimeline: (ms) => openMissionTimeline(ms),
  getMissionsController: () => missionsController,
  switchView,
  retryQuestionDelivery,
  onQuestionsWithdrawn: (ids) => {
    missionsController.optimisticWithdraw(ids);
    missionsController.invalidateResume({ silent: true });
  },
  askStewardAboutDecision: (q) => stewardController?.askAboutDecision?.(q),
});

const { renderInbox } = inboxView;

const improveCtrl = createImproveController({
  el,
  apiFetch,
  getProjects: () => state.projects,
  getActiveProject: () => getActiveVillageProject()?.slug ?? '',
  getSpecs: () => state.worldSpecs,
  getOrders: () => ordersController.getOrders(),
  savePrompt: (id) => ordersController.savePrompt(id),
  onRuns: (waiting) => ordersController.setWaitingRuns(waiting),
  showRuns: () => ordersController.showRuns(),
});

const improveSettings = createImproveSettings({ el, apiFetch });

const ordersController = createOrdersController({
  improve: improveCtrl,
  el,
  apiFetch,
  showBanner,
  copyText: copyTextHelper,
  getMissions: () => state.missions,
  getPendingInbox: () => state.worldPendingInbox,
  openMissionWithPrompt: (promptText, { model = '' } = {}) => {
    const active = getActiveVillageProject();
    openMissionDialog(active, { allowGlobal: !active, model });
    const promptEl = document.getElementById('m-prompt');
    if (promptEl) {
      promptEl.value = promptText;
      updateMissionPreview(true);
    }
  },
  askStewardAboutOrder: (ord) => stewardController?.askAboutOrder?.(ord),
  onOrdersChanged: () => zenController.refreshOrders(),
});

codeReviewModal = createCodeReviewModal({
  el,
  showBanner,
  onInsertReview: (mdText) => {
    if (state.zenMode && zenController.insertIntoChat(mdText)) {
      showBanner('Inserted CodeMirror review comments into Zen chat.');
      return;
    }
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
  retryQuestionDelivery,
  askStewardAboutDecision: (q) => stewardController?.askAboutDecision?.(q),
});

function openMissionTimeline(ms) {
  missionTimeline.open(
    ms.mission_id,
    `Timeline — ${ms.profile || 'agent'}${ms.spec_id ? ` · ${ms.spec_id}` : ''}`,
    ms.prompt ? ms.prompt.slice(0, 160) : '',
    {
      canSend: ms.status === 'running' && Boolean(state.hubStatus?.agent_launch_enabled) && ms.runtime_kind !== 'external',
      live: isActiveMission(ms),
      kind: 'mission',
      profile: ms.profile || '',
      project: ms.project || '',
      cwd: ms.cwd || '',
      activityTool: ms.activity_tool || '',
      activityDetail: ms.activity_detail || '',
      waitKeys: ms.wait_keys || [],
      pendingPermissions: ms.pending_permissions || [],
      awaitingPermission: ms.activity_state === 'awaiting_permission',
    },
  );
}

const scoutController = createScoutController({
  onRendered: () => {
    campaignsView.render();
    renderWorldMode();
  },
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

campaignsView = createCampaignsView({
  el,
  getExpeditions: () => scoutController.getExpeditions(),
  openNewDialog: (preset) => scoutController.openNewDialog(preset),
  focusExpedition: (id) => scoutController.selectExpedition(id),
});

empireMapView = createEmpireMapView({
  el,
  getTheatres: (placeId) => campaignsView.theatresAt(placeId),
  onLaunch: (campaign, theatre) => campaignsView.launch(campaign, theatre),
  onOpenExpedition: (id) => campaignsView.openExpedition(id),
  getProjects: () => state.projects,
  onAddCity: (placeId) => openAddCityDialog(placeId),
  onOpenCity: (slug) => enterProjectVillage(slug),
  onCityMission: (slug) => openMissionDialog(state.projects.find((p) => p.slug === slug) ?? null, { allowGlobal: false }),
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
  getHosts: () => state.hosts,
  onBranchAction: runBranchAction,
  onDismissAttention: dismissHostAttention,
  isActiveMission,
  isWaitingMission,
  focusMission,
  stopMission,
  finishMission,
  reopenMission,
  requeueMission,
  releaseMission,
  removeWorktree,
  sendMissionInput,
  focusExpedition: (id) => scoutController.focusExpedition(id),
  stopExpedition: async (id) => {
    await scoutController.stopExpedition(id);
    missionsController.render();
  },
  sendExpeditionInput: (id, text) => scoutController.sendExpeditionInput(id, text),
  openInScout: (id) => {
    void scoutController.selectExpedition(id);
    viewScheduler.markDirty('scout');
    switchView('scout');
  },
  openSpecDialog,
  openQuestionDialog,
  openMissionDialog,
  openNewScoutDialog: () => scoutController.openNewDialog(),
  openTimelineModal: (id, heading, metaText, opts) => missionTimeline.open(id, heading, metaText, opts),
  openBusinessReport: (scope) => {
    switchView('knowledge');
    knowledgeController.openReportFor(scope);
  },
  openKnowledgeGraph: (scope) => {
    switchView('knowledge');
    knowledgeController.openGraphFor(scope);
  },
  onOpenFile: openFileInCodeMirror,
  onOpenCode: openCodeInCodeMirror,
  retryQuestionDelivery,
  askStewardAboutDecision: (q) => stewardController?.askAboutDecision?.(q),
});

const modulesDialog = createModulesDialog({ apiFetch, projects: () => state.projects });

const knowledgeController = createKnowledgeController({
  el,
  apiFetch,
  showBanner,
  getProjects: () => state.projects,
  getProjectFilter: () => state.project,
  getPlans: () => state.plans,
  getMissions: () => state.missions,
  getSpecs: () => state.worldSpecs,
  getExpeditions: () => scoutController.getExpeditions(),
  openQuestionDialog,
  openMissionRun: (missionId) => {
    missionsController.selectRun(missionId);
    switchView('missions');
  },
  openScoutExpedition: (scoutId) => {
    void scoutController.selectExpedition(scoutId);
    viewScheduler.markDirty('scout');
    switchView('scout');
  },
});

const zenController = createZenController({
  el,
  apiFetch,
  showBanner,
  refreshAll,
  getMissions: () => state.missions,
  getProjects: () => state.projects,
  getProjectFilter: () => state.project,
  getPendingInbox: () => state.worldPendingInbox,
  getHubStatus: () => state.hubStatus,
  getOrders: () => ordersController.getOrders(),
  getHosts: () => state.hosts,
  getSpecs: () => (state.worldSpecs.length ? state.worldSpecs : state.specs),
  isMissionsLoaded: () => Boolean(state.missionsLoaded),
  sendMissionInput,
  focusMission,
  stopMission,
  finishMission,
  reopenMission,
  openMissionDialog: () => openMissionDialog(getActiveVillageProject(), { allowGlobal: true }),
  openQuestionDialog: (qid) => openQuestionDialog(qid),
  onOpenFile: openFileInCodeMirror,
  onOpenCode: openCodeInCodeMirror,
  askStewardAboutDecision: (q) => stewardController?.askAboutDecision?.(q),
  onExitZen: () => exitZenMode(),
  onToggleSteward: () => stewardController?.toggleSheet?.(),
  onActiveMissionChange: () => stewardController?.refreshContextChip?.(),
  onQuestionsAnswered: (items) => {
    missionsController.optimisticMarkAnswered(items);
    missionsController.invalidateResume({ silent: true });
  },
});

const viewScheduler = createViewScheduler(RAIL_VIEWS, {
  village: () => renderVillageView(),
  world: () => {
    renderWorldMap();
    renderWorldMode();
  },
  missions: () => missionsController.render(),
  inbox: () => renderInbox(),
  kanban: () => renderKanban(),
  orders: () => ordersController.render(),
  scout: () => scoutController.render(),
  campaigns: () => campaignsView?.render(),
  knowledge: () => {},
  plans: () => renderPlans(),
  settings: () => {
    renderWorldSetting();
    settingsView.renderAbout();
  },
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
    onUploadError: (err, file) => handleMissionUploadError(err, file),
    onOpenFile: openFileInCodeMirror,
  });
  scoutController.bindEvents();
  missionsController.bindEvents();
  knowledgeController.bindEvents();
  ordersController.bindEvents();
  zenController.bindEvents();
  bindBoardControls();
  document.getElementById('zen-toggle-btn')?.addEventListener('click', () => toggleZenMode());
  /* Wire global shortcuts & Esc priority BEFORE stewardController.bindEvents()
     so #steward-add-menu state can be inspected before steward.js closes it. */
  const isEditableNode = (node) => {
    if (!node || node.nodeType !== 1) return false;
    const tag = node.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
    if (node.isContentEditable) return true;
    return Boolean(node.closest?.('[contenteditable], .cm-editor'));
  };

  const hasOpenModalDialog = () => Boolean(document.querySelector('dialog[open]'));
  const hasOpenNonStewardDialog = () => [...document.querySelectorAll('dialog[open]')].some((d) => d.id !== 'steward-sheet');

  const isInPermissionPromptContext = (digit) => {
    if (digit < 1 || digit > 4) return false;
    if (state.zenMode) return zenController.isInPermissionContext(digit);
    if (missionTimeline.isOpen()) return true;
    const active = document.activeElement;
    if (active?.closest?.('#missions-chat-quick, #tl-chat-quick, .inbox-perm-actions, .mission-chat-quick')) {
      return true;
    }
    const missionsQuick = document.getElementById('missions-chat-quick');
    return Boolean(state.view === 'missions' && missionsQuick && !missionsQuick.hidden);
  };

  let openCmdPalette = () => {};

  document.addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && !e.altKey && (e.key === '\\' || e.code === 'Backslash')) {
      e.preventDefault();
      toggleZenMode();
      return;
    }

    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      openCmdPalette();
      return;
    }

    if (e.key === 'Escape') {
      if (e.defaultPrevented) return;

      /* Let Steward's "+" context popover close on first Esc before anything underneath. */
      const stewardAddMenu = document.getElementById('steward-add-menu');
      if (stewardAddMenu && !stewardAddMenu.hidden) return;

      /* Let open modal <dialog> (#question-dialog, #code-review-dialog, #mission-dialog, #cmd-palette-dialog) handle Escape before Zen or Steward. */
      if (hasOpenNonStewardDialog()) return;

      /* Zen Mode popovers / subview / decision collapse take precedence over docked Steward; Esc never exits Zen Mode. */
      if (state.zenMode && zenController.handleEscape()) {
        e.preventDefault();
        return;
      }

      /* Esc priority 1: active DSL input clear (#mtl-search / DSL bar). */
      const mtlSearch = document.getElementById('mtl-search');
      const dslActive = Boolean(
        mtlSearch &&
        state.view === 'missions' &&
        mtlSearch.value.trim() &&
        (document.activeElement === mtlSearch || document.activeElement?.closest?.('#mtl-dsl-chips, .mtl-search-bar')),
      );
      if (dslActive) {
        e.preventDefault();
        const clearBtn = document.getElementById('mtl-dsl-clear');
        if (clearBtn) {
          clearBtn.click();
        } else {
          mtlSearch.value = '';
          mtlSearch.dispatchEvent(new Event('input', { bubbles: true }));
        }
        return;
      }

      /* Close open header/board <details class="options-menu"> popovers without dismissing Steward. */
      const openMenus = [...document.querySelectorAll('details.options-menu[open]')];
      if (openMenus.length > 0) {
        for (const menu of openMenus) menu.open = false;
        return;
      }

      /* Esc priority 2: let any remaining open modal <dialog> handle Escape (never close Steward underneath). */
      if (hasOpenModalDialog()) return;

      /* Esc priority 3: close docked Estate Steward (#steward-sheet). */
      if (stewardController?.isOpen?.()) {
        e.preventDefault();
        stewardController.closeSheet();
      }
      return;
    }

    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return;
    if (isEditableNode(document.activeElement) || isEditableNode(e.target)) return;
    if (hasOpenModalDialog()) return;
    if (/^[1-9]$/.test(e.key)) {
      const digit = Number.parseInt(e.key, 10);
      if (isInPermissionPromptContext(digit)) return;
      if (state.zenMode) return;
      e.preventDefault();
      switchView(RAIL_VIEWS[digit - 1]);
    } else if (e.key === ',') {
      e.preventDefault();
      switchView('settings');
    }
  });

  let spotlightPulseTimer = null;
  let spotlightPulsedNode = null;

  const cssEscape = (value) => {
    if (typeof CSS !== 'undefined' && typeof CSS.escape === 'function') {
      return CSS.escape(String(value));
    }
    return String(value).replace(/["\\]/g, '\\$&');
  };

  const pulseSpotlight = (node) => {
    if (!node) return;
    if (spotlightPulseTimer) {
      clearTimeout(spotlightPulseTimer);
      spotlightPulseTimer = null;
    }
    if (spotlightPulsedNode) {
      spotlightPulsedNode.classList.remove('is-steward-spotlight');
      spotlightPulsedNode = null;
    }
    for (const prev of document.querySelectorAll('.is-steward-spotlight')) {
      prev.classList.remove('is-steward-spotlight');
    }
    node.scrollIntoView?.({ behavior: 'smooth', block: 'center', inline: 'nearest' });
    node.classList.remove('is-steward-spotlight');
    void node.offsetWidth;
    node.classList.add('is-steward-spotlight');
    spotlightPulsedNode = node;
    spotlightPulseTimer = setTimeout(() => {
      node.classList.remove('is-steward-spotlight');
      if (spotlightPulsedNode === node) spotlightPulsedNode = null;
      spotlightPulseTimer = null;
    }, 1800);
  };

  const syncInboxStatusTabs = (status) => {
    const tabForStatus = status === 'pending' ? 'open' : status === 'answered' ? 'answered' : 'all';
    for (const b of document.querySelectorAll('[data-inbox-status], [data-inbox-tab]')) {
      const active = b.dataset.inboxStatus
        ? b.dataset.inboxStatus === status
        : b.dataset.inboxTab === tabForStatus;
      b.classList.toggle('is-active', active);
      b.setAttribute('aria-pressed', String(active));
      if (b.hasAttribute('aria-selected')) {
        b.setAttribute('aria-selected', String(active));
      }
    }
  };

  const SPOTLIGHT_ENTITY_TYPES = new Set(['building', 'spec', 'plan', 'decision', 'question', 'mission', 'order']);

  const spotlightInPanel = async (target = {}) => {
    const targetType = String(target?.target_type || target?.targetType || '').trim();
    const rawId = String(target?.id || '').trim();
    const targetProject = String(target?.project || '').trim();
    const rawView = String(target?.view || '').trim();

    if (targetType === 'view') {
      const view = rawView || rawId;
      if (!RAIL_VIEWS.includes(view)) {
        return { success: false, error: `Spotlight target not found: view ${view}` };
      }
      if (state.zenMode) {
        exitZenMode({ skipHash: true, skipRender: true });
      }
      if (targetProject && state.project !== targetProject) {
        selectProjectFilter(targetProject);
        await refreshAll();
      }
      await switchView(view, true, { skipAnimation: true });
      const viewEl = document.getElementById(`view-${view}`);
      if (!viewEl) {
        return { success: false, error: `Spotlight target not found: view ${view}` };
      }
      pulseSpotlight(viewEl);
      return {
        success: true,
        data: { view, target_type: 'view', id: view, selector: `#view-${view}` },
      };
    }

    if (!rawId) {
      return { success: false, error: `Spotlight target not found: ${targetType || 'unknown'} (missing id)` };
    }
    if (!SPOTLIGHT_ENTITY_TYPES.has(targetType)) {
      return { success: false, error: `Unsupported spotlight target_type: ${targetType}` };
    }

    if (state.zenMode) {
      exitZenMode({ skipHash: true, skipRender: true });
    }

    if (targetType === 'building') {
      if (targetProject) {
        state.activeVillageProject = targetProject;
        viewScheduler.markDirty('village');
        if (state.project && state.project !== targetProject) {
          selectProjectFilter(targetProject);
          await refreshAll();
        }
      }
      await switchView('village', true, { skipAnimation: true });
      const node = villageCtrl.focusBuilding(rawId);
      if (!node) {
        return { success: false, error: `Spotlight target not found: building ${rawId}` };
      }
      pulseSpotlight(node);
      const bId = node.dataset?.buildingId || rawId;
      return {
        success: true,
        data: { view: 'village', target_type: 'building', id: bId, selector: `[data-building-id="${bId}"]` },
      };
    }

    if (targetType === 'spec') {
      await switchView('kanban', true, { skipAnimation: true });
      let node = kanbanPlansViews.revealSpecCard(targetProject, rawId);
      if (!node) {
        let filterChanged = false;
        if (targetProject && state.project !== targetProject) {
          selectProjectFilter(targetProject);
          filterChanged = true;
        } else if (!targetProject && state.project) {
          selectProjectFilter('');
          filterChanged = true;
        }
        if (state.kanbanPlan) {
          state.kanbanPlan = '';
          const planSel = document.getElementById('kanban-plan-filter');
          if (planSel) planSel.value = '';
          filterChanged = true;
        }
        if (state.kanbanArea) {
          state.kanbanArea = '';
          const areaSel = document.getElementById('kanban-area-filter');
          if (areaSel) areaSel.value = '';
          filterChanged = true;
        }
        if (!state.includeArchived) {
          state.includeArchived = true;
          const archEl = document.getElementById('kanban-archived-toggle');
          if (archEl) archEl.checked = true;
          filterChanged = true;
        }
        if (filterChanged) {
          await refreshAll();
          node = kanbanPlansViews.revealSpecCard(targetProject, rawId);
        }
      }
      if (!node) {
        return { success: false, error: `Spotlight target not found: spec ${rawId}` };
      }
      pulseSpotlight(node);
      return {
        success: true,
        data: { view: 'kanban', target_type: 'spec', id: rawId, selector: `[data-spec-id="${rawId}"]` },
      };
    }

    if (targetType === 'plan') {
      if (targetProject && state.project && state.project !== targetProject) {
        selectProjectFilter(targetProject);
        await refreshAll();
      }
      await switchView('plans', true, { skipAnimation: true });
      let node = kanbanPlansViews.selectPlan(targetProject, rawId);
      if (!node) {
        let filterChanged = false;
        if (targetProject && state.project !== targetProject) {
          selectProjectFilter(targetProject);
          filterChanged = true;
        } else if (!targetProject && state.project) {
          selectProjectFilter('');
          filterChanged = true;
        }
        if (filterChanged) {
          await refreshAll();
          node = kanbanPlansViews.selectPlan(targetProject, rawId);
        }
      }
      if (!node) {
        return { success: false, error: `Spotlight target not found: plan ${rawId}` };
      }
      pulseSpotlight(node);
      const sel = node.dataset?.selectPlan
        ? `.plan-summary-card[data-select-plan="${node.dataset.selectPlan}"]`
        : '#plan-detail-root';
      return {
        success: true,
        data: { view: 'plans', target_type: 'plan', id: rawId, selector: sel },
      };
    }

    if (targetType === 'decision' || targetType === 'question') {
      await switchView('inbox', true, { skipAnimation: true });
      let node = inboxView.revealItem({ questionId: rawId, missionId: rawId });
      if (!node) {
        let filterChanged = false;
        if (state.inboxStatus !== 'all') {
          state.inboxStatus = 'all';
          syncInboxStatusTabs('all');
          filterChanged = true;
        }
        if (targetProject && state.project !== targetProject) {
          selectProjectFilter(targetProject);
          filterChanged = true;
        } else if (!targetProject && state.project) {
          selectProjectFilter('');
          filterChanged = true;
        }
        if (filterChanged) {
          await refreshAll();
          node = inboxView.revealItem({ questionId: rawId, missionId: rawId });
        }
      }
      if (!node) {
        return { success: false, error: `Spotlight target not found: ${targetType} ${rawId}` };
      }
      pulseSpotlight(node);
      const selector = !node.dataset?.questionId && node.dataset?.missionId
        ? `.inbox-item[data-mission-id="${node.dataset.missionId}"]`
        : `.inbox-item[data-question-id="${node.dataset?.questionId || rawId}"]`;
      return {
        success: true,
        data: { view: 'inbox', target_type: targetType, id: rawId, selector },
      };
    }

    if (targetType === 'mission') {
      const findMissionNode = () =>
        document.querySelector(`#missions-feed .mission-feed-item[data-run-id="${cssEscape(rawId)}"]`);
      await switchView('missions', true, { skipAnimation: true });
      missionsController.setRunsCollapsed(false);
      missionsController.selectRun(rawId);
      let node = findMissionNode();
      if (!node) {
        let filterChanged = false;
        if (targetProject && state.project !== targetProject) {
          selectProjectFilter(targetProject);
          filterChanged = true;
        } else if (state.project) {
          selectProjectFilter('');
          filterChanged = true;
        }
        const profSel = document.getElementById('missions-profile-filter');
        if (profSel && profSel.value) {
          profSel.value = '';
          profSel.dispatchEvent(new Event('change', { bubbles: true }));
        }
        if (filterChanged) {
          await refreshAll();
        }
        missionsController.setRunsCollapsed(false);
        missionsController.selectRun(rawId);
        node = findMissionNode();
      }
      if (!node) {
        return { success: false, error: `Spotlight target not found: mission ${rawId}` };
      }
      pulseSpotlight(node);
      return {
        success: true,
        data: { view: 'missions', target_type: 'mission', id: rawId, selector: `.mission-feed-item[data-run-id="${rawId}"]` },
      };
    }

    if (targetType === 'order') {
      await switchView('orders', true, { skipAnimation: true });
      if (!ordersController.isLoaded()) {
        await ordersController.load();
      }
      let selected = ordersController.selectOrder(rawId);
      if (!selected) {
        await ordersController.load();
        selected = ordersController.selectOrder(rawId);
      }
      if (!selected) {
        return { success: false, error: `Spotlight target not found: order ${rawId}` };
      }
      const esc = cssEscape(rawId);
      const node =
        document.querySelector(`.order-list-item[data-order-id="${esc}"]`) ||
        document.querySelector(`.order-detail-card[data-order-id="${esc}"]`);
      if (!node) {
        return { success: false, error: `Spotlight target not found: order ${rawId}` };
      }
      pulseSpotlight(node);
      return {
        success: true,
        data: { view: 'orders', target_type: 'order', id: rawId, selector: `[data-order-id="${rawId}"]` },
      };
    }

    return { success: false, error: `Unsupported spotlight target_type: ${targetType}` };
  };

  stewardController = createStewardController({
    apiFetch,
    renderMarkdown,
    refreshAll,
    refreshMissions,
    refreshHubStatus: async () => {
      try {
        state.hubStatus = await apiFetch('/v1/status');
        hubStatusChanged();
        syncMissionProfilesAndBanner(false);
      } catch {
        // Ignore transient status refresh error.
      }
    },
    getWorkflowPresets: () => state.workflowPresets || [],
    openSettings: (section) => void switchView('settings', true, { section }),
    setSettingsStatus: (message, isError) => settingsView.setStatus(message, isError),
    setSettingsLoadError: (message) => settingsView.setLoadError(message),
    openWorkflowStudio: (opts) => void openWorkflowStudio(opts),
    getHubStatus: () => state.hubStatus,
    onDockOpenedNarrow: () => {
      if (window.innerWidth < 1280) {
        missionsController.setRunsCollapsed(true);
        ordersController.setCollapsed(true);
      }
      closePeek();
    },
    getEstateSnapshot: () => ({
      activeView: state.view,
      projectFilter: state.project,
      projects: state.projects || [],
      openQuestions: (state.worldPendingInbox || []).length,
      pendingQuestions: state.worldPendingInbox || [],
      inbox: state.inbox || [],
      specsCount: (state.worldSpecs || []).length,
      specs: state.worldSpecs || [],
      missions: state.missions || [],
      plans: state.plans || [],
      activeMissions: (state.missions || []).filter((m) => m.status === 'running' || m.status === 'queued').length,
      expeditionsCount: (scoutController.getExpeditions() || []).length,
      zenMode: state.zenMode,
      activeZenMission: state.zenMode ? zenController.getActiveMissionSnapshot() : null,
    }),
    spotlight: spotlightInPanel,
    navigate: async ({ view, project, spec_id, question_id }) => {
      if (project !== undefined && project !== null) {
        selectProjectFilter(project);
        const sel = document.getElementById('project-filter');
        if (sel) sel.value = project;
        renderSharedChrome();
        viewScheduler.markAllDirty();
      }
      if (view === 'zen') {
        enterZenMode();
      } else if (view) {
        switchView(view);
      } else if (project !== undefined && project !== null) {
        if (state.zenMode) zenController.render();
        else viewScheduler.renderIfDirty(state.view);
      }
      if (spec_id && project) {
        await openSpecDialog(project, spec_id);
      } else if (question_id) {
        await openQuestionDialog(question_id);
      }
    },
  });
  stewardController.bindEvents();

  /* Wire unified .explain-btn[data-explain] info (i) toggles across all 9 views. */
  for (const btn of document.querySelectorAll('.explain-btn[data-explain]')) {
    const targetId = btn.dataset.explain;
    const target = targetId ? document.getElementById(targetId) : null;
    if (!target) continue;
    btn.setAttribute('aria-controls', targetId);
    btn.setAttribute('aria-expanded', String(!target.hidden));
    btn.addEventListener('click', () => {
      const nextOpen = target.hidden;
      target.hidden = !nextOpen;
      btn.setAttribute('aria-expanded', String(nextOpen));
    });
  }

  /* Re-render localized active view & dropdowns whenever Profile language (EN <-> PL) changes. */
  if (typeof MutationObserver === 'function' && document.documentElement) {
    const langObserver = new MutationObserver(() => {
      renderSharedChrome();
      improveSettings.draw();
      updateDocumentTitle();
      viewScheduler.markAllDirty();
      if (state.zenMode) {
        zenController.render();
      } else {
        viewScheduler.renderIfDirty(state.view);
      }
    });
    langObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
  }

  for (const btn of document.querySelectorAll('.nav-tab')) {
    btn.addEventListener('click', () => switchView(btn.dataset.view));
  }
  settingsView.bind();

  document.getElementById('brand-home-btn')?.addEventListener('click', () => {
    switchView(state.projects.length >= 1 ? 'village' : 'world');
  });

  const zoom = window.agentInkNative && window.webkit?.messageHandlers?.agentInkZoom;
  if (zoom) {
    const slider = document.getElementById('zoom-slider');
    const output = document.getElementById('zoom-value');
    const previewZoom = () => {
      output.value = `${slider.value}%`;
      slider.setAttribute('aria-valuetext', output.value);
    };
    const applyZoom = () => {
      previewZoom();
      zoom.postMessage(slider.valueAsNumber);
      try {
        sessionStorage.setItem('agentink-zoom', slider.value);
      } catch {
        // Zoom still works in a storage-disabled preview.
      }
    };
    try {
      slider.value = sessionStorage.getItem('agentink-zoom') || slider.defaultValue;
    } catch {
      slider.value = slider.defaultValue;
    }
    slider.addEventListener('input', previewZoom);
    slider.addEventListener('change', applyZoom);
    document.getElementById('zoom-reset').addEventListener('click', () => {
      slider.value = slider.defaultValue;
      applyZoom();
    });
    document.getElementById('desktop-zoom').hidden = false;
    applyZoom();
  }

  /* Density preference (Compact / Normal / Large) in Page Options */
  const applyDensity = (mode) => {
    const clean = mode === 'compact' || mode === 'large' ? mode : 'normal';
    document.documentElement.dataset.density = clean;
    for (const btn of document.querySelectorAll('button[data-density]')) {
      const active = btn.dataset.density === clean;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }
    try {
      localStorage.setItem(DENSITY_STORAGE_KEY, clean);
    } catch {
      // Ignore storage errors.
    }
  };
  try {
    applyDensity(localStorage.getItem(DENSITY_STORAGE_KEY) || 'normal');
  } catch {
    applyDensity('normal');
  }
  for (const btn of document.querySelectorAll('button[data-density]')) {
    btn.addEventListener('click', () => applyDensity(btn.dataset.density));
  }

  /* Command Palette (⌘K / Ctrl+K) + 1-9 RPG rail shortcuts */
  const cmdDialog = document.getElementById('cmd-palette-dialog');
  const cmdInput = document.getElementById('cmd-palette-input');
  const cmdList = document.getElementById('cmd-palette-list');
  let cmdActiveIdx = 0;
  let cmdItems = [];

  const buildCommandItems = (q) => {
    const needle = String(q ?? '').trim().toLowerCase();
    const base = [
      { kind: 'View', label: 'Village', sub: 'Shortcut 1', run: () => switchView('village') },
      { kind: 'View', label: 'World Map', sub: 'Shortcut 2', run: () => switchView('world') },
      { kind: 'View', label: 'Missions', sub: 'Shortcut 3', run: () => switchView('missions') },
      { kind: 'View', label: 'Inbox & Decisions', sub: 'Shortcut 4', run: () => switchView('inbox') },
      { kind: 'View', label: 'Quest Board', sub: 'Shortcut 5', run: () => switchView('kanban') },
      { kind: 'View', label: 'Orders (Prompt Pipeline)', sub: 'Shortcut 6', run: () => switchView('orders') },
      { kind: 'View', label: 'Scout Expeditions', sub: 'Shortcut 7', run: () => switchView('scout') },
      { kind: 'View', label: 'Campaigns', sub: 'Rail', run: () => switchView('campaigns') },
      { kind: 'View', label: 'Knowledge Graph', sub: 'Shortcut 8', run: () => switchView('knowledge') },
      { kind: 'View', label: 'Base Plans', sub: 'Shortcut 9', run: () => switchView('plans') },
      { kind: 'View', label: 'Settings', sub: 'Shortcut ,', run: () => switchView('settings') },
      { kind: 'View', label: 'Zen Mode', sub: 'Shortcut ⌘\\', run: () => toggleZenMode() },
      { kind: 'Action', label: '+ New Mission', sub: 'Open Garrison', run: () => openMissionDialog(getActiveVillageProject(), { allowGlobal: true }) },
      { kind: 'Action', label: 'Toggle Estate Steward', sub: '⌘.', run: () => stewardController?.toggleSheet?.() },
      { kind: 'Action', label: 'Open AI Visualization Studio', sub: 'Graph / Impact / Canvas', run: () => stewardController?.openVizStudio?.({ mode: 'graph' }) },
      ...(state.worldPendingInbox ?? []).slice(0, 10).map((row) => ({
        kind: 'Decision',
        label: row.title || row.question_id,
        sub: `${row.project}${row.spec_id ? ` · ${row.spec_id}` : ''}`,
        run: () => void openQuestionDialog(row.question_id),
      })),
      ...(state.worldSpecs ?? []).filter((s) => !s.archived).slice(0, 12).map((sp) => ({
        kind: 'Spec',
        label: `${sp.id} — ${sp.title}`,
        sub: `${sp.project} · ${sp.column}`,
        run: () => void openSpecDialog(sp.project, sp.id),
      })),
      ...(state.missions ?? []).slice(0, 10).map((m) => ({
        kind: 'Mission',
        label: (m.prompt || m.mission_id).slice(0, 70),
        sub: `${m.status} · ${m.profile || 'agent'}`,
        run: () => {
          missionsController.selectRun(m.mission_id);
          switchView('missions');
        },
      })),
    ];
    if (!needle) return base.slice(0, 14);
    return base.filter((it) => `${it.kind} ${it.label} ${it.sub}`.toLowerCase().includes(needle)).slice(0, 14);
  };

  const renderCmdList = () => {
    if (!cmdList) return;
    cmdItems = buildCommandItems(cmdInput?.value || '');
    if (cmdActiveIdx >= cmdItems.length) cmdActiveIdx = 0;
    if (!cmdItems.length) {
      cmdList.replaceChildren(el('li', { class: 'cmd-empty mono-meta' }, 'No matching views, specs, decisions, or missions.'));
      return;
    }
    cmdList.replaceChildren(
      ...cmdItems.map((it, idx) =>
        el(
          'li',
          { role: 'presentation' },
          el(
            'button',
            {
              type: 'button',
              role: 'option',
              'aria-selected': String(idx === cmdActiveIdx),
              class: `cmd-item${idx === cmdActiveIdx ? ' is-active' : ''}`,
              onClick: () => {
                cmdDialog?.close();
                it.run();
              },
            },
            el('span', { class: 'pill pill-muted' }, it.kind),
            el('span', { class: 'cmd-item-label' }, it.label),
            el('span', { class: 'mono-meta cmd-item-sub' }, it.sub),
          ),
        ),
      ),
    );
  };

  openCmdPalette = () => {
    if (!cmdDialog) return;
    if (cmdInput) cmdInput.value = '';
    cmdActiveIdx = 0;
    renderCmdList();
    if (!cmdDialog.open) cmdDialog.showModal();
    cmdInput?.focus();
  };

  document.getElementById('cmd-palette-btn')?.addEventListener('click', openCmdPalette);
  cmdInput?.addEventListener('input', () => {
    cmdActiveIdx = 0;
    renderCmdList();
  });
  cmdInput?.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (cmdItems.length) { cmdActiveIdx = (cmdActiveIdx + 1) % cmdItems.length; renderCmdList(); }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (cmdItems.length) { cmdActiveIdx = (cmdActiveIdx - 1 + cmdItems.length) % cmdItems.length; renderCmdList(); }
    } else if (e.key === 'Enter' && cmdItems[cmdActiveIdx]) {
      e.preventDefault();
      const target = cmdItems[cmdActiveIdx];
      cmdDialog?.close();
      target.run();
    }
  });

  window.addEventListener('hashchange', () => {
    const target = hashToView(window.location.hash);
    if (!target) return;
    if (target === 'zen') {
      if (!state.zenMode) enterZenMode({ updateHash: false, persist: true });
      return;
    }
    if (state.zenMode) {
      if (target !== state.view) {
        exitZenMode({ skipHash: true, persist: true, skipRender: true });
        switchView(target, false);
      } else {
        exitZenMode({ skipHash: true, persist: true });
      }
      return;
    }
    if (target !== state.view) {
      switchView(target, false);
    } else if (target === 'settings') {
      settingsView.show(parseSettingsHash(window.location.hash) || '');
    } else {
      villageCtrl.setVisible(target === 'village');
      scoutController.setVisible(target === 'scout');
      missionsController.setVisible(target === 'missions', { render: false });
      knowledgeController.setVisible(target === 'knowledge');
      if (target === 'missions') viewScheduler.markDirty('missions');
      viewScheduler.renderIfDirty(target);
    }
  });

  document.getElementById('back-to-world-btn').addEventListener('click', () => switchView('world'));

  document.getElementById('open-garrison-btn').addEventListener('click', () => {
    const active = getActiveVillageProject();
    openMissionDialog(active, { allowGlobal: !active });
  });

  document.getElementById('hud-directories').addEventListener('click', () => {
    const [newest] = directoriesLeft(state.missions, getActiveVillageProject()?.slug);
    if (!newest) return;
    missionsController.selectRun(newest.mission_id);
    switchView('missions');
  });
  document.getElementById('open-modules-btn').addEventListener('click', () => {
    const active = getActiveVillageProject();
    if (active) void modulesDialog.open(active);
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

  async function generateActiveVillage(syncWorkflow, overrideTheme = '') {
    const proj = getActiveVillageProject();
    if (!proj) return;
    const style = document.getElementById('village-style-select')?.value || 'auto';
    const curLayout = getVillageLayout(proj.slug);
    const theme = overrideTheme || worlds.getActive() || curLayout?.theme || 'forest';
    state.villageMutationSeq += 1;
    const mySeq = state.villageMutationSeq;
    try {
      const pv = await apiFetch(`/v1/projects/${encodeURIComponent(proj.slug)}/village/generate`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          style,
          theme,
          sync_workflow: Boolean(syncWorkflow),
        }),
      });
      if (state.villageMutationSeq !== mySeq) return;
      if (pv?.layout) {
        const clean = sanitizeVillageLayout({ ...pv.layout, theme: pv.layout.theme || theme });
        state.layouts.set(proj.slug, clean);
        try {
          localStorage.setItem(`${VILLAGE_LAYOUT_PREFIX}${proj.slug}`, JSON.stringify(clean));
        } catch {
          // Ignore storage write errors.
        }
        state.selectedBuildingId = clean.buildings[0]?.id || null;
      }
      state.movingBuildingId = null;
      const themeLabel = theme === 'edo' ? 'Old Japan (Edo)' : 'Forest Herbarium';
      showBanner(
        syncWorkflow
          ? `Synced ${proj.name} Village buildings to active workflow (${themeLabel} · ${style}).`
          : `Generated fresh ${themeLabel} (${style === 'auto' ? 'procedural' : style}) map for ${proj.name} Village.`,
      );
      renderVillageView();
    } catch (err) {
      const pl = document.documentElement.lang === 'pl';
      const detail = formatHubError(err, pl ? 'pl' : 'en');
      showBanner(pl ? `Nie udało się wygenerować układu wioski: ${detail}` : `Could not generate village layout: ${detail}`, 'error');
    }
  }

  document.getElementById('shuffle-village-btn')?.addEventListener('click', () => void generateActiveVillage(false));
  document.getElementById('sync-village-wf-btn')?.addEventListener('click', () => void generateActiveVillage(true));
  document.getElementById('village-theme-select')?.addEventListener('change', (e) => {
    void worldController.select(e.target.value);
  });
  for (const btn of document.querySelectorAll('[data-village-theme-btn]')) {
    btn.addEventListener('click', () => {
      const next = btn.dataset.villageThemeBtn;
      if (worlds.getActive() === next) return;
      void worldController.select(next);
    });
  }
  document.getElementById('open-workflow-studio-btn')?.addEventListener('click', () => {
    void openWorkflowStudio({ projectSlug: state.project || state.projects?.[0]?.slug || '' });
  });
  const openNewSpecTask = () => {
    const proj = state.project
      ? state.projects.find((p) => p.slug === state.project) || getActiveVillageProject()
      : getActiveVillageProject();
    const wf = proj ? workflowForProject(proj.slug) : DEFAULT_WORKFLOW;
    openMissionDialog(proj, { allowGlobal: !proj, workflow: wf?.id || 'spec-flow' });
  };
  document.getElementById('kanban-new-spec-btn')?.addEventListener('click', openNewSpecTask);
  document.getElementById('kanban-empty-new-spec-btn')?.addEventListener('click', openNewSpecTask);

  /* Keep --topbar-h synced with actual header height (.zen-topbar in Zen Mode, .top-bar in Full Mode) */
  const topBarEl = document.querySelector('.top-bar');
  if (typeof ResizeObserver === 'function') {
    topbarResizeObserver = new ResizeObserver(syncTopbarHeight);
    if (topBarEl) topbarResizeObserver.observe(topBarEl);
    observeZenTopbar();
  }
  syncTopbarHeight();

  // Size the map from its actual position after header wrapping and font changes.
  const frame = document.getElementById('world-map-frame');
  const canvas = frame?.querySelector('.world-canvas');
  if (canvas && typeof ResizeObserver === 'function') {
    const fitMap = () => {
      if (!frame.getClientRects().length) return;
      const top = canvas.getBoundingClientRect().top + window.scrollY;
      const bottom = frame.getBoundingClientRect().bottom - canvas.getBoundingClientRect().bottom;
      const height = Math.max(200, Math.floor(window.innerHeight - top - bottom - 12));
      canvas.style.setProperty('--world-canvas-max-h', `${height}px`);
    };
    const observer = new ResizeObserver(fitMap);
    for (const el of document.querySelectorAll('.top-bar, .world-header, #world-empty, #world-chronicle, .rpg-rail')) {
      observer.observe(el);
    }
    window.addEventListener('resize', fitMap);
    fitMap();
  }

  /* Dismiss <details class="options-menu"> popovers on outside click (Escape is handled in unified priority handler above). */
  document.addEventListener('click', (e) => {
    for (const menu of document.querySelectorAll('details.options-menu[open]')) {
      if (!menu.contains(e.target)) menu.open = false;
    }
  });

  const guideDialog = document.getElementById('guide-dialog');
  document.getElementById('guide-btn')?.addEventListener('click', () => {
    if (guideDialog && !guideDialog.open) guideDialog.showModal();
  });
  document.getElementById('guide-add-city-btn')?.addEventListener('click', () => {
    guideDialog?.close();
    openAddCityDialog();
  });
  document.getElementById('guide-new-spec-btn')?.addEventListener('click', () => {
    guideDialog?.close();
    openNewSpecTask();
  });
  document.getElementById('guide-new-mission-btn')?.addEventListener('click', () => {
    guideDialog?.close();
    const proj = state.project
      ? state.projects.find((p) => p.slug === state.project) || getActiveVillageProject()
      : getActiveVillageProject();
    openMissionDialog(proj, { allowGlobal: !proj });
  });
  document.getElementById('guide-new-scout-btn')?.addEventListener('click', () => {
    guideDialog?.close();
    scoutController.openNewDialog();
  });
  document.getElementById('m-edit-workflow-btn')?.addEventListener('click', () => {
    const proj = selectedMissionProject();
    void openWorkflowStudio({
      projectSlug: proj?.slug || state.project || '',
      tab: 'json',
    });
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
      const overrideCheck = document.getElementById('m-cwd-override');
      if (overrideCheck) overrideCheck.checked = false;
      const cwdEl = document.getElementById('m-cwd');
      if (cwdEl) cwdEl.value = '';
      syncMissionCwdVisibility();
      renderMissionDialogMeta(proj, cwdEl?.value.trim() || '');
      syncMissionDependencyOptions(proj?.slug || '');
      syncMissionWorkflowOptions(proj);
      syncMissionWorkflowHint();
      renderMissionHistoryInDialog();
      updateMissionPreview(true);
    });
  }

  document.getElementById('m-cwd-override')?.addEventListener('change', () => {
    syncMissionCwdVisibility();
    const proj = selectedMissionProject();
    const cwdEl = document.getElementById('m-cwd');
    renderMissionDialogMeta(proj, cwdEl?.value.trim() || '');
    updateMissionPreview(true);
  });

  document.getElementById('m-workflow')?.addEventListener('change', () => {
    syncMissionWorkflowHint();
  });

  const profileField = document.getElementById('m-profile');
  if (profileField) {
    profileField.addEventListener('change', () => {
      applySelectedMissionProfileDefaults(true);
      syncMissionWorkflowHint();
      updateMissionPreview(true);
    });
  }

  const skipPermEl = document.getElementById('m-skip-permissions');
  if (skipPermEl) {
    skipPermEl.checked = false;
    skipPermEl.addEventListener('change', () => {
      updateMissionPreview(true);
    });
  }

  for (const id of ['m-cwd', 'm-spec-id', 'm-depends-on', 'm-not-before', 'm-pre-clarify', 'm-auto-exit', 'm-prompt', 'm-workflow', 'm-model', 'm-effort', 'm-tags']) {
    const field = document.getElementById(id);
    if (field) {
      field.addEventListener('input', () => updateMissionPreview(true));
      field.addEventListener('change', () => updateMissionPreview(true));
    }
  }

  document.getElementById('m-dispatch-form').addEventListener('submit', submitMissionCopy);
  document.getElementById('m-launch-btn')?.addEventListener('click', () => void submitMissionLaunch());
  // ⌘↵ / Ctrl+↵ anywhere in the mission dialog launches in Rex (plain Enter keeps the form's Copy submit).
  document.getElementById('mission-dialog')?.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' || !(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey || e.isComposing) return;
    e.preventDefault();
    if (document.getElementById('m-launch-btn')?.disabled) return;
    void submitMissionLaunch();
  });

  for (const btn of document.querySelectorAll('[data-inbox-status]')) {
    btn.addEventListener('click', () => {
      state.inboxStatus = btn.dataset.inboxStatus;
      for (const b of document.querySelectorAll('[data-inbox-status]')) {
        const active = b === btn;
        b.classList.toggle('is-active', active);
        b.setAttribute('aria-pressed', String(active));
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
    await Promise.all([refreshAll(), ordersController.load()]);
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
    noteInput.dispatchEvent(new Event('input', { bubbles: true }));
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
  document.getElementById('settings-world')?.addEventListener('change', (e) => {
    void worldController.select(e.target.value).catch((err) => showBanner(`Could not change the world: ${err.message}`, 'error'));
  });
  void worldController.boot().finally(() => refreshAll());
  void ordersController.load();
}

init();
