/* Quest Board (Data-driven Workflow Kanban: Board/List/Peek, Display popover,
   Swimlanes, Auto-collapsed empty column dock with drag-and-drop) and
   Base Plans (4-tab Overview / Specs / Updates / Timeline over real /v1/plans & /v1/specs). */

import { setChildren } from '../core/dom.js';
import { panelText } from '../steward/i18n.js';
import { formatLocalClock } from './mission-waiting.js';
import { MOVE_TIMEOUT_MS, refusalLine } from './spec-checks.js';

/** Formats a SpecSummary.mission_overlay into display badges (prepared + state)
    without touching spec frontmatter status (ADR 0077). */
export function specOverlayBadge(overlay, lang = currentLang()) {
  if (!overlay || !overlay.state) return [];
  const pl = lang === 'pl';
  const badges = [];
  if (overlay.prepared) {
    badges.push({
      cls: 'pill pill-ok spec-overlay-pill spec-overlay-prepared',
      label: pl ? 'przygotowane' : 'prepared',
    });
  }
  const clock = overlay.not_before ? formatLocalClock(overlay.not_before) : '';
  const stateMap = {
    running: { cls: 'pill pill-agent spec-overlay-pill', label: pl ? 'działa' : 'running' },
    pre_clarifying: { cls: 'pill pill-agent spec-overlay-pill', label: pl ? 'pre-klaryfikacja' : 'pre-clarifying' },
    prep_questions: { cls: 'pill pill-warn spec-overlay-pill', label: pl ? 'pytania wstępne' : 'prep Qs' },
    dependency_blocked: { cls: 'pill pill-blocked spec-overlay-pill', label: pl ? 'zależność zablokowana' : 'dep blocked' },
    prep_failed: { cls: 'pill pill-blocked spec-overlay-pill', label: pl ? 'błąd przygotowania' : 'prep failed' },
    scheduled: {
      cls: 'pill pill-rec spec-overlay-pill',
      label: clock ? `${pl ? 'zaplanowane' : 'scheduled'} ${clock}` : (pl ? 'zaplanowane' : 'scheduled'),
    },
    queued: { cls: 'pill pill-muted spec-overlay-pill', label: pl ? 'w kolejce' : 'queued' },
  };
  const item = stateMap[overlay.state];
  if (item) badges.push(item);
  return badges;
}

const PLAN_UPDATES_STORAGE_PREFIX = 'agentink-plan-updates-v1:';
const PLAN_SLUG_RE = /^[a-z0-9][a-z0-9-]{0,63}$/;

export const VALID_PLAN_HEALTH_VALUES = Object.freeze(['', 'on_track', 'at_risk', 'off_track']);

export function normalizeApiPlanHealth(raw) {
  const s = String(raw ?? '').trim().toLowerCase().replace(/-/g, '_');
  if (s === 'on_track' || s === 'at_risk' || s === 'off_track') return s;
  return '';
}

export function apiHealthToCssClass(health) {
  const norm = normalizeApiPlanHealth(health);
  if (norm === 'on_track') return 'on-track';
  if (norm === 'at_risk') return 'at-risk';
  if (norm === 'off_track') return 'off-track';
  return '';
}

export function cssHealthToApiValue(code) {
  return normalizeApiPlanHealth(code);
}

export function computeAutoPlanHealth({ blockedCount = 0, openQuestionsCount = 0, criticalQuestionsCount = 0 } = {}) {
  if (Number(blockedCount) >= 2 || Number(criticalQuestionsCount) > 0) return 'off_track';
  if (Number(blockedCount) === 1 || Number(openQuestionsCount) > 0) return 'at_risk';
  return 'on_track';
}

export function effectivePlanHealth(planHealth, computedInput = {}) {
  const explicit = normalizeApiPlanHealth(planHealth);
  const autoApi =
    typeof computedInput === 'string'
      ? normalizeApiPlanHealth(computedInput) || 'on_track'
      : computeAutoPlanHealth(computedInput);
  if (explicit) {
    return {
      apiHealth: explicit,
      effectiveApiHealth: explicit,
      cssClass: apiHealthToCssClass(explicit),
      isAuto: false,
    };
  }
  return {
    apiHealth: '',
    effectiveApiHealth: autoApi,
    cssClass: apiHealthToCssClass(autoApi),
    isAuto: true,
  };
}

export function slugifyPlanTitle(title) {
  const ascii = String(title ?? '')
    .replace(/ł/g, 'l')
    .replace(/Ł/g, 'L')
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase();
  return ascii
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 64)
    .replace(/-+$/g, '');
}

export function isValidPlanSlug(slug) {
  return PLAN_SLUG_RE.test(String(slug ?? ''));
}

export function buildCreatePlanPayload({ id = '', title = '', health = '', summary = '' } = {}) {
  return {
    id: String(id ?? '').trim(),
    title: String(title ?? '').trim(),
    health: normalizeApiPlanHealth(health),
    summary: String(summary ?? '').trim(),
  };
}

export function buildPatchPlanPayload(plan, nextHealth) {
  return {
    plan_hash: String(plan?.plan_hash ?? ''),
    health: normalizeApiPlanHealth(nextHealth),
  };
}

async function defaultApiFetch(path, options = {}) {
  const res = await fetch(path, options);
  let body = null;
  try {
    body = await res.json();
  } catch {
    // Non-JSON response body.
  }
  if (!res.ok) {
    const err = new Error(body?.error || `HTTP ${res.status}`);
    err.status = res.status;
    err.body = body;
    throw err;
  }
  return body;
}

function currentLang() {
  return typeof document !== 'undefined' && document?.documentElement?.lang ? document.documentElement.lang : 'en';
}

function isPl() {
  return currentLang() === 'pl';
}

function tr() {
  return panelText(currentLang());
}

function tx(en, pl) {
  return isPl() ? pl : en;
}

function makeProgressBar(pct, extraFillClass = '') {
  const safePct = Math.max(0, Math.min(100, Number(pct) || 0));
  const bar = document.createElement('div');
  bar.className = 'settlers-bar';
  const fill = document.createElement('div');
  fill.className = `settlers-bar-fill${extraFillClass ? ` ${extraFillClass}` : ''}`;
  Object.assign(fill.style, { width: `${safePct}%` });
  bar.appendChild(fill);
  return bar;
}

function parseDateMs(raw) {
  if (!raw) return null;
  const s = String(raw).trim();
  if (!s) return null;
  const ms = Date.parse(s.length === 10 ? `${s}T00:00:00Z` : s);
  return Number.isFinite(ms) ? ms : null;
}

function formatShortDate(raw) {
  if (!raw) return '';
  const s = String(raw).trim();
  if (/^\d{4}-\d{2}-\d{2}/.test(s)) return s.slice(0, 10);
  const ms = parseDateMs(s);
  if (ms === null) return s;
  return new Date(ms).toISOString().slice(0, 10);
}

function loadLocalPlanUpdates(planKey) {
  try {
    const raw = localStorage.getItem(`${PLAN_UPDATES_STORAGE_PREFIX}${planKey}`);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function saveLocalPlanUpdates(planKey, list) {
  try {
    localStorage.setItem(`${PLAN_UPDATES_STORAGE_PREFIX}${planKey}`, JSON.stringify(list.slice(0, 40)));
  } catch {
    // Ignore storage quota / privacy mode errors.
  }
}

export function createKanbanPlansViews(ctx) {
  const {
    state,
    el,
    DEFAULT_WORKFLOW,
    workflowForProject,
    findWorkflowStage,
    workflowStagesForSpecs,
    groupItems,
    visibleSpecTags,
    renderInlineMarkdown,
    openSpecDialog,
    openQuestionDialog,
    openMissionDialog,
    askStewardAboutDecision,
  } = ctx;

  const apiFetch = typeof ctx.apiFetch === 'function' ? ctx.apiFetch : defaultApiFetch;
  const showBanner = typeof ctx.showBanner === 'function' ? ctx.showBanner : () => {};
  const clearBannerIfKind = typeof ctx.clearBannerIfKind === 'function' ? ctx.clearBannerIfKind : () => {};
  const refreshAll = typeof ctx.refreshAll === 'function' ? ctx.refreshAll : async () => {};
  const selectProjectFilter =
    typeof ctx.selectProjectFilter === 'function'
      ? ctx.selectProjectFilter
      : (slug) => {
          state.project = slug;
        };

  const boardUi = {
    layout: 'board', // 'board' | 'list'
    groupBy: 'stage', // 'stage' | 'plan' | 'area'
    swimlane: 'none', // 'none' | 'plan' | 'area'
    showEmptyCols: false,
    props: {
      summary: true,
      progress: true,
      questions: true,
      tags: true,
      area: true,
    },
    collapsedCols: new Set(),
    expandedEmptyCols: new Set(),
    collapsedLanes: new Set(),
    peekSpecKey: '', // `${project}::${id}`
    draggingSpec: null,
  };

  const planUi = {
    tab: 'overview', // 'overview' | 'specs' | 'updates' | 'timeline'
    selectedPlanKey: '', // `${project}::${id}`
    specSearch: '',
    specStage: '',
    specStatus: '',
    healthErrors: new Map(), // planKey -> localized error/conflict string
    savingHealthKeys: new Set(), // planKey while PATCH is in flight
    localUpdates: new Map(), // planKey -> Array<{ id, health, time, author, text }>
  };

  const planCreateUi = {
    slugEdited: false,
    submitting: false,
  };

  function specKey(sp) {
    return `${sp.project}::${sp.id}`;
  }

  function planKey(pl) {
    return `${pl.project}::${pl.id}`;
  }

  function navigateToView(viewName) {
    if (typeof ctx.switchView === 'function') {
      ctx.switchView(viewName);
      return;
    }
    const tabBtn = document.querySelector(`.nav-tab[data-view="${viewName}"]`);
    if (tabBtn) tabBtn.click();
  }

  function filterBoardByPlan(pl, peekSpecId = '') {
    state.kanbanPlan = pl.id;
    const pf = document.getElementById('kanban-plan-filter');
    if (pf) {
      if (![...pf.options].some((o) => o.value === pl.id)) {
        pf.appendChild(el('option', { value: pl.id }, pl.title || pl.id));
      }
      pf.value = pl.id;
    }
    if (peekSpecId) {
      boardUi.peekSpecKey = `${pl.project}::${peekSpecId}`;
    }
    navigateToView('kanban');
    void refreshAll();
  }

  function isStageTerminal(wf, stageOrCol, status) {
    const st = findWorkflowStage(wf, stageOrCol);
    if (st) return Boolean(st.terminal);
    return status === 'done' || String(stageOrCol || '').toLowerCase() === 'done';
  }

  function allowedStatusesForStage(wf, stageOrCol, currentStatus) {
    const st = findWorkflowStage(wf, stageOrCol);
    const base = st?.allowedStatuses?.length ? [...st.allowedStatuses] : ['todo', 'doing', 'blocked', 'done'];
    if (currentStatus && !base.includes(currentStatus)) {
      base.push(currentStatus);
    }
    return base;
  }

  function findPeekSpec() {
    if (!boardUi.peekSpecKey) return null;
    return (
      state.specs.find((s) => specKey(s) === boardUi.peekSpecKey) ||
      state.worldSpecs.find((s) => specKey(s) === boardUi.peekSpecKey) ||
      null
    );
  }

  function syncEmptyColsControls() {
    const t = tr();
    const chk = document.getElementById('kanban-empty-cols-toggle');
    if (chk) chk.checked = boardUi.showEmptyCols;
    const quickBtn = document.getElementById('kanban-quick-empty-btn');
    if (quickBtn) {
      quickBtn.textContent = boardUi.showEmptyCols ? t.hideEmptyBtn : t.showEmptyBtn;
      quickBtn.setAttribute('aria-pressed', String(boardUi.showEmptyCols));
    }
  }

  function syncLayoutButtons() {
    for (const b of document.querySelectorAll('[data-kanban-layout]')) {
      const active = b.dataset.kanbanLayout === boardUi.layout;
      b.classList.toggle('is-active', active);
      b.setAttribute('aria-pressed', String(active));
    }
  }

  function ensureBoardBannerControls(visibleCount, totalCount) {
    const banner = document.querySelector('#view-kanban .quest-board-banner');
    if (!banner) return;
    let right = document.getElementById('kanban-banner-right');
    if (!right) {
      right = el('div', {
        id: 'kanban-banner-right',
        style: {
          display: 'inline-flex',
          alignItems: 'center',
          gap: '8px',
          flexWrap: 'wrap',
          marginLeft: 'auto',
        },
      });
      const quickEmptyBtn = el(
        'button',
        {
          id: 'kanban-quick-empty-btn',
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          'aria-pressed': String(boardUi.showEmptyCols),
          onClick: () => {
            boardUi.showEmptyCols = !boardUi.showEmptyCols;
            if (!boardUi.showEmptyCols) boardUi.expandedEmptyCols.clear();
            syncEmptyColsControls();
            renderKanban();
          },
        },
        tr().showEmptyBtn,
      );
      const countBadge = el('span', {
        id: 'kanban-honest-count',
        class: 'chip-outline',
        title: tx('Visible specs / total in scope', 'Widoczne spece / wszystkie w zakresie'),
      });
      right.append(quickEmptyBtn, countBadge);
      banner.appendChild(right);
    }
    syncEmptyColsControls();
    const countEl = document.getElementById('kanban-honest-count');
    if (countEl) {
      countEl.textContent = `${visibleCount} / ${Math.max(visibleCount, totalCount)}`;
    }
  }

  async function moveSpecToStage(sp, stageId, statusVal) {
    try {
      const body = { spec_hash: sp.spec_hash, column: stageId };
      if (statusVal) body.status = statusVal;
      await apiFetch(`/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/move`, {
        method: 'POST',
        timeoutMs: MOVE_TIMEOUT_MS,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      boardUi.collapsedCols.delete(stageId);
      boardUi.expandedEmptyCols.add(stageId);
      clearBannerIfKind('error');
      await refreshAll();
    } catch (err) {
      const why = refusalLine(err);
      showBanner(tx(`Could not move card: ${why}`, `Nie udało się przenieść karty: ${why}`), 'error');
      await refreshAll();
    }
  }

  async function handleCardDrop(e, targetId, targetLabel) {
    e.preventDefault();
    const raw = e.dataTransfer?.getData('application/json');
    let payload = boardUi.draggingSpec;
    if (raw) {
      try {
        payload = JSON.parse(raw);
      } catch {
        // Fall back to in-memory draggingSpec.
      }
    }
    boardUi.draggingSpec = null;
    if (!payload?.project || !payload?.id) return;

    const wf = workflowForProject(payload.project);
    const curStage = findWorkflowStage(wf, payload.column);
    if (
      payload.column === targetLabel ||
      payload.column === targetId ||
      (curStage && curStage.id === targetId)
    ) {
      return;
    }

    await moveSpecToStage(payload, targetId);
  }

  function renderSpecCard(sp) {
    const isPeeked = boardUi.peekSpecKey === specKey(sp);
    const pct = sp.tasks_total > 0 ? Math.round((sp.tasks_done / sp.tasks_total) * 100) : 0;
    const footNodes = [];
    if (boardUi.props.progress && sp.tasks_total > 0) {
      footNodes.push(el('span', { class: 'pill pill-muted' }, `${sp.tasks_done}/${sp.tasks_total}`));
    }
    if (boardUi.props.questions && sp.open_questions > 0) {
      footNodes.push(el('span', { class: 'pill pill-critical' }, `♦ ${sp.open_questions} Q`));
    }
    if (boardUi.props.area && sp.area) {
      footNodes.push(el('span', { class: 'chip-outline' }, sp.area));
    }
    if (boardUi.props.tags) {
      for (const t of visibleSpecTags(sp.tags).slice(0, 3)) {
        footNodes.push(el('span', { class: 'pill pill-tag' }, `#${t}`));
      }
    }
    const overlayBadges = specOverlayBadge(sp.mission_overlay);
    for (const b of overlayBadges) {
      footNodes.push(el('span', { class: b.cls }, b.label));
    }
    const isBacklogUnscheduled = !sp.mission_overlay && (String(sp.column || '').toLowerCase() === 'backlog' || sp.status === 'todo');
    if (isBacklogUnscheduled && typeof openMissionDialog === 'function') {
      footNodes.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs spec-card-schedule-btn',
            onClick: (e) => {
              e?.stopPropagation?.();
              const proj = (state.projects ?? []).find((p) => p.slug === sp.project) ?? { slug: sp.project, name: sp.project };
              openMissionDialog(proj, { specId: sp.id, workflow: 'spec-flow', preClarify: true });
            },
          },
          tx('Schedule', 'Zaplanuj'),
        ),
      );
    }

    const topRightBadge =
      sp.status === 'blocked'
        ? el('span', { class: 'pill pill-blocked' }, tx('blocked', 'zablokowane'))
        : sp.archived
          ? el('span', { class: 'pill pill-muted' }, tx('archived', 'archiwum'))
          : sp.level
            ? el('span', { class: 'mono-meta' }, sp.level)
            : null;

    const card = el(
      'button',
      {
        type: 'button',
        class: `spec-card${sp.status === 'blocked' ? ' is-blocked' : ''}${isPeeked ? ' is-peeked' : ''}`,
        draggable: 'true',
        dataset: { specKey: specKey(sp), specId: sp.id },
        'aria-pressed': isPeeked ? 'true' : 'false',
        onClick: () => {
          boardUi.peekSpecKey = isPeeked ? '' : specKey(sp);
          renderKanban();
        },
        onDblclick: () => void openSpecDialog(sp.project, sp.id),
        onDragstart: (e) => {
          const payload = {
            project: sp.project,
            id: sp.id,
            spec_hash: sp.spec_hash,
            column: sp.column,
          };
          boardUi.draggingSpec = payload;
          card.classList.add('is-dragging');
          e.dataTransfer?.setData('application/json', JSON.stringify(payload));
          if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
        },
        onDragend: () => {
          boardUi.draggingSpec = null;
          card.classList.remove('is-dragging');
          for (const target of document.querySelectorAll('#view-kanban .is-drop-target')) {
            target.classList.remove('is-drop-target');
          }
        },
      },
      el('div', { class: 'spec-card-top' }, el('span', { class: 'spec-card-id' }, sp.id), topRightBadge),
      el('div', { class: 'spec-card-title' }, ...renderInlineMarkdown(sp.title)),
      boardUi.props.summary && sp.summary
        ? el('p', { class: 'spec-card-summary' }, ...renderInlineMarkdown(sp.summary))
        : null,
      boardUi.props.progress && sp.tasks_total > 0
        ? makeProgressBar(pct, sp.status === 'blocked' ? 'is-blocked' : '')
        : null,
      footNodes.length ? el('div', { class: 'spec-card-foot' }, ...footNodes) : null,
    );
    return card;
  }

  function renderCollapsedDock(collapsedStages) {
    const dock = document.getElementById('kanban-collapsed-dock');
    if (!dock) return;
    if (!collapsedStages.length) {
      dock.hidden = true;
      dock.replaceChildren();
      return;
    }
    const deduped = new Map();
    for (const item of collapsedStages) {
      const prev = deduped.get(item.id);
      if (prev) {
        prev.count += item.count;
        prev.allowDrop = prev.allowDrop || item.allowDrop;
      } else {
        deduped.set(item.id, { ...item });
      }
    }
    const t = tr();
    dock.hidden = false;
    dock.setAttribute('aria-label', t.collapsedDockLabel);

    const pills = [...deduped.values()].map(({ id, label, count, allowDrop }) => {
      const pillBtn = el(
        'button',
        {
          type: 'button',
          class: 'dock-col-pill',
          dataset: { stageId: id, dropStage: allowDrop ? id : '' },
          title: allowDrop
            ? tx(`Expand ${label} or drop a card here`, `Rozwiń kolumnę ${label} lub upuść kartę tutaj`)
            : tx(`Expand ${label} column`, `Rozwiń kolumnę ${label}`),
          onClick: () => {
            boardUi.collapsedCols.delete(id);
            boardUi.expandedEmptyCols.add(id);
            renderKanban();
          },
          onDragover: allowDrop
            ? (e) => {
                e.preventDefault();
                if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
                pillBtn.classList.add('is-drop-target');
              }
            : null,
          onDragleave: allowDrop
            ? (e) => {
                if (!pillBtn.contains(e.relatedTarget)) {
                  pillBtn.classList.remove('is-drop-target');
                }
              }
            : null,
          onDrop: allowDrop
            ? (e) => {
                pillBtn.classList.remove('is-drop-target');
                void handleCardDrop(e, id, label);
              }
            : null,
        },
        el('span', {}, `+ ${label}`),
        el('span', { class: 'pill pill-muted' }, String(count)),
      );
      return pillBtn;
    });

    const showAllBtn = el(
      'button',
      {
        type: 'button',
        id: 'kanban-dock-unhide-all',
        class: 'btn btn-quiet btn-xs',
        onClick: () => {
          boardUi.collapsedCols.clear();
          boardUi.showEmptyCols = true;
          syncEmptyColsControls();
          renderKanban();
        },
      },
      t.showAllCollapsed,
    );

    setChildren(
      dock,
      el('span', { class: 'dock-kicker mono-meta' }, `${t.collapsedDockLabel} (${deduped.size})`),
      ...pills,
      showAllBtn,
    );
  }

  function renderPeekDrawer() {
    const peek = document.getElementById('kanban-peek');
    if (!peek) return;
    const sp = findPeekSpec();
    if (!sp) {
      peek.hidden = true;
      peek.replaceChildren();
      return;
    }

    peek.hidden = false;
    const wf = workflowForProject(sp.project);
    const currentStage = findWorkflowStage(wf, sp.column) || findWorkflowStage(wf, sp.step);
    const openQs = state.worldPendingInbox.filter((q) => q.project === sp.project && q.spec_id === sp.id);
    const linkedMission = (state.missions ?? []).find(
      (m) =>
        m.project === sp.project &&
        m.spec_id === sp.id &&
        (m.status === 'running' || m.status === 'launching' || m.status === 'queued'),
    );
    const overlay = sp.mission_overlay || null;
    const overlayBadges = specOverlayBadge(overlay);
    const pct = sp.tasks_total > 0 ? Math.round((sp.tasks_done / sp.tasks_total) * 100) : 0;
    const allowedStatuses = allowedStatusesForStage(wf, currentStage?.id || sp.column, sp.status);

    const stageSelect = el(
      'select',
      {
        class: 'select-compact',
        'aria-label': tx('Change spec stage', 'Zmień etap speca'),
        onChange: (e) => void moveSpecToStage(sp, e.currentTarget.value),
      },
      ...wf.stages.map((st) =>
        el(
          'option',
          { value: st.id, selected: currentStage ? st.id === currentStage.id : st.id === sp.column || st.label === sp.column },
          st.label,
        ),
      ),
    );

    const statusSelect = el(
      'select',
      {
        class: 'select-compact',
        'aria-label': tx('Change spec status', 'Zmień status speca'),
        onChange: (e) =>
          void moveSpecToStage(sp, currentStage?.id || sp.column || wf.stages[0]?.id || 'Backlog', e.currentTarget.value),
      },
      ...allowedStatuses.map((st) => el('option', { value: st, selected: st === sp.status }, st)),
    );

    const idCopyBtn = el(
      'button',
      {
        type: 'button',
        class: 'chip-outline',
        title: tx(`Copy ${sp.id}`, `Kopiuj ${sp.id}`),
        style: { cursor: 'pointer' },
        onClick: async () => {
          try {
            await navigator.clipboard.writeText(sp.id);
            showBanner(tx(`Copied ${sp.id} to clipboard.`, `Skopiowano ${sp.id} do schowka.`));
          } catch {
            // Clipboard unavailable in non-secure contexts.
          }
        },
      },
      `${sp.id} · ${sp.project}`,
    );

    const matchedPlan = sp.plan_id ? state.plans.find((p) => p.project === sp.project && p.id === sp.plan_id) : null;

    setChildren(
      peek,
      el(
        'div',
        { class: 'peek-head' },
        el(
          'div',
          { class: 'peek-title-wrap' },
          el(
            'div',
            { style: { display: 'flex', alignItems: 'center', gap: '6px', flexWrap: 'wrap', marginBottom: '4px' } },
            el('span', { class: 'pill pill-ok' }, 'Peek'),
            idCopyBtn,
          ),
          el('h2', { class: 'peek-title' }, ...renderInlineMarkdown(sp.title)),
        ),
        el(
          'div',
          { class: 'peek-head-actions' },
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-primary btn-xs',
              onClick: () => void openSpecDialog(sp.project, sp.id),
            },
            tx('Full Dialog ↗', 'Pełny widok ↗'),
          ),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              'aria-label': tx('Close quick preview', 'Zamknij podgląd Peek'),
              title: tx('Close (Esc)', 'Zamknij (Esc)'),
              onClick: () => {
                boardUi.peekSpecKey = '';
                renderKanban();
              },
            },
            '✕',
          ),
        ),
      ),
      sp.summary ? el('p', { class: 'peek-summary' }, ...renderInlineMarkdown(sp.summary)) : null,
      sp.tasks_total > 0
        ? el(
            'div',
            { style: { display: 'flex', flexDirection: 'column', gap: '5px' } },
            el(
              'div',
              { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' } },
              el('strong', { class: 'mono-meta' }, `${tx('Tasks', 'Zadania')}: ${sp.tasks_done}/${sp.tasks_total} (${pct}%)`),
              sp.level ? el('span', { class: 'mono-meta' }, `level: ${sp.level}`) : null,
            ),
            makeProgressBar(pct, sp.status === 'blocked' ? 'is-blocked' : ''),
          )
        : null,
      el(
        'div',
        { class: 'peek-props' },
        el('label', { class: 'peek-prop-row' }, el('span', { class: 'field-label' }, tx('Stage', 'Etap')), stageSelect),
        el('label', { class: 'peek-prop-row' }, el('span', { class: 'field-label' }, tx('Status', 'Status')), statusSelect),
        sp.area
          ? el(
              'div',
              { class: 'peek-prop-row' },
              el('span', { class: 'field-label' }, tx('Area', 'Obszar')),
              el('span', { class: 'chip-outline' }, sp.area),
            )
          : null,
        sp.plan_id
          ? el(
              'div',
              { class: 'peek-prop-row' },
              el('span', { class: 'field-label' }, tx('Plan', 'Plan')),
              matchedPlan
                ? el(
                    'button',
                    {
                      type: 'button',
                      class: 'pill pill-agent',
                      style: { cursor: 'pointer', border: '0' },
                      title: tx('Open in Base Plans', 'Otwórz w Planach bazowych'),
                      onClick: () => {
                        planUi.selectedPlanKey = planKey(matchedPlan);
                        planUi.tab = 'overview';
                        navigateToView('plans');
                        renderPlans();
                      },
                    },
                    matchedPlan.title || sp.plan_id,
                  )
                : el('span', { class: 'pill pill-agent' }, sp.plan_id),
            )
          : null,
        sp.updated
          ? el(
              'div',
              { class: 'peek-prop-row' },
              el('span', { class: 'field-label' }, tx('Updated', 'Aktualizacja')),
              el('span', { class: 'mono-meta' }, formatShortDate(sp.updated)),
            )
          : null,
      ),
      linkedMission || overlay
        ? el(
            'div',
            { class: 'peek-section' },
            el(
              'div',
              { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
              el('span', { class: 'field-label' }, tx('Linked Mission', 'Powiązana misja')),
              ...(overlayBadges.length
                ? overlayBadges.map((b) => el('span', { class: b.cls }, b.label))
                : [el('span', { class: 'pill pill-ok' }, linkedMission?.status ?? overlay?.state ?? '')]),
            ),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => navigateToView('missions'),
              },
              tx('Open in Missions →', 'Otwórz w Misjach →'),
            ),
          )
        : typeof openMissionDialog === 'function' && sp.status !== 'done'
          ? el(
              'div',
              { class: 'peek-section' },
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  onClick: () => {
                    const proj = (state.projects ?? []).find((p) => p.slug === sp.project) ?? { slug: sp.project, name: sp.project };
                    openMissionDialog(proj, { specId: sp.id, workflow: 'spec-flow', preClarify: true });
                  },
                },
                tx('Schedule Mission…', 'Zaplanuj misję…'),
              ),
            )
          : null,
      openQs.length
        ? el(
            'div',
            { class: 'peek-section' },
            el('div', { class: 'field-label' }, `${tx('Open Questions', 'Otwarte pytania')} (${openQs.length})`),
            ...openQs.map((q) =>
              el(
                'div',
                { class: 'peek-q-row' },
                el(
                  'button',
                  {
                    type: 'button',
                    class: 'peek-q-btn',
                    onClick: () => void openQuestionDialog(q.question_id),
                  },
                  el('span', { class: `pill ${q.critical ? 'pill-critical' : 'pill-warn'}` }, q.critical ? 'CRIT' : tx('Open', 'Otwarte')),
                  el('span', {}, ...renderInlineMarkdown(q.title)),
                ),
                typeof askStewardAboutDecision === 'function'
                  ? el(
                      'button',
                      {
                        type: 'button',
                        class: 'btn btn-agent btn-xs',
                        onClick: () => askStewardAboutDecision(q),
                      },
                      tr().askSteward,
                    )
                  : null,
              ),
            ),
          )
        : null,
      el(
        'div',
        { class: 'peek-foot', style: { display: 'flex', flexWrap: 'wrap', gap: '6px', paddingTop: '6px', borderTop: '1px dotted var(--border)' } },
        typeof askStewardAboutDecision === 'function'
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-agent btn-xs',
                onClick: () =>
                  askStewardAboutDecision({
                    question_id: sp.id,
                    title: `Spec ${sp.id}: ${sp.title}`,
                    project: sp.project,
                    spec_id: sp.id,
                    area: sp.area,
                    status: sp.status,
                  }),
              },
              tx('Ask Steward about Spec', 'Zapytaj Zarządcę o spec'),
            )
          : null,
      ),
    );
  }

  function resolvePlanTitle(planId) {
    if (!planId) return tx('Unplanned', 'Bez planu');
    const found = state.plans.find((p) => p.id === planId);
    return found?.title || planId;
  }

  function buildBoardGroups(workflow, specs) {
    if (boardUi.groupBy === 'stage') {
      const stages = workflowStagesForSpecs(workflow, specs);
      const byCol = groupItems(specs, (s) => {
        const st = findWorkflowStage(workflow, s.column || s.step || wfFirstStageId(workflow));
        return st ? st.id : workflow.otherStage.id;
      });
      return stages.map((st) => ({
        id: st.id,
        label: st.label,
        terminal: Boolean(st.terminal),
        allowDrop: !st.synthetic,
        cards: byCol[st.id] ?? [],
      }));
    }
    if (boardUi.groupBy === 'plan') {
      const byPlan = groupItems(specs, (s) => s.plan_id || '');
      const knownIds = state.plans.map((p) => p.id);
      const keys = [...new Set([...knownIds, ...Object.keys(byPlan)])];
      return keys.map((k) => ({
        id: `plan:${k || 'unplanned'}`,
        label: resolvePlanTitle(k),
        terminal: false,
        allowDrop: false,
        cards: byPlan[k] ?? [],
      }));
    }
    const byArea = groupItems(specs, (s) => s.area || '');
    const keys = Object.keys(byArea).sort((a, b) => (a || 'zzz').localeCompare(b || 'zzz'));
    return keys.map((k) => ({
      id: `area:${k || 'general'}`,
      label: k || tx('General', 'Ogólne'),
      terminal: false,
      allowDrop: false,
      cards: byArea[k] ?? [],
    }));
  }

  function wfFirstStageId(wf) {
    return wf?.stages?.[0]?.id || 'Backlog';
  }

  function renderWorkflowColumns(workflow, specs, collapsedCollector = [], allowCollapse = true) {
    const groups = buildBoardGroups(workflow, specs);
    const t = tr();

    const colNodes = [];
    for (const grp of groups) {
      const autoCollapsed =
        allowCollapse && !boardUi.showEmptyCols && grp.cards.length === 0 && !boardUi.expandedEmptyCols.has(grp.id);
      if (allowCollapse && (boardUi.collapsedCols.has(grp.id) || autoCollapsed)) {
        collapsedCollector.push({ id: grp.id, label: grp.label, count: grp.cards.length, allowDrop: grp.allowDrop });
        continue;
      }

      const countPillCls = grp.terminal ? 'pill pill-ok' : grp.cards.length > 0 ? 'pill' : 'pill pill-muted';

      const colNode = el(
        'section',
        {
          class: 'kanban-col',
          dataset: { column: grp.label, stageId: grp.id },
          onDragover: grp.allowDrop
            ? (e) => {
                e.preventDefault();
                if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
                colNode.classList.add('is-drop-target');
              }
            : null,
          onDragleave: grp.allowDrop
            ? (e) => {
                if (!colNode.contains(e.relatedTarget)) {
                  colNode.classList.remove('is-drop-target');
                }
              }
            : null,
          onDrop: grp.allowDrop
            ? (e) => {
                colNode.classList.remove('is-drop-target');
                void handleCardDrop(e, grp.id, grp.label);
              }
            : null,
        },
        el(
          'div',
          { class: 'kanban-col-head' },
          el('h2', { class: 'kanban-col-title' }, grp.label),
          el(
            'div',
            { class: 'kanban-col-head-right' },
            el('span', { class: countPillCls }, String(grp.cards.length)),
            allowCollapse
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs col-collapse-btn',
                    title: tx(`Collapse ${grp.label} column`, `Zwiń kolumnę ${grp.label}`),
                    'aria-label': tx(`Collapse ${grp.label} column`, `Zwiń kolumnę ${grp.label}`),
                    onClick: () => {
                      boardUi.expandedEmptyCols.delete(grp.id);
                      boardUi.collapsedCols.add(grp.id);
                      renderKanban();
                    },
                  },
                  '−',
                )
              : null,
          ),
        ),
        ...(grp.cards.length
          ? grp.cards.map(renderSpecCard)
          : [el('span', { class: 'mono-meta', style: { padding: '8px 4px', opacity: '0.8' } }, t.noCards)]),
      );
      colNodes.push(colNode);
    }
    return colNodes;
  }

  function renderListLayout(workflow, specs) {
    const groups = buildBoardGroups(workflow, specs);
    const t = tr();

    return groups
      .filter((g) => boardUi.showEmptyCols || g.cards.length > 0)
      .map((g) => {
        const cards = g.cards;
        const countPillCls = g.terminal ? 'pill pill-ok' : cards.length > 0 ? 'pill' : 'pill pill-muted';
        return el(
          'section',
          { class: 'kanban-list-group' },
          el(
            'div',
            { class: 'kanban-list-group-head' },
            el('h2', { class: 'kanban-col-title' }, g.label),
            el('span', { class: countPillCls }, String(cards.length)),
          ),
          cards.length
            ? el(
                'div',
                { class: 'kanban-list-rows' },
                ...cards.map((sp) => {
                  const isPeeked = boardUi.peekSpecKey === specKey(sp);
                  const pct = sp.tasks_total > 0 ? Math.round((sp.tasks_done / sp.tasks_total) * 100) : 0;
                  return el(
                    'button',
                    {
                      type: 'button',
                      class: `kanban-list-row${sp.status === 'blocked' ? ' is-blocked' : ''}${isPeeked ? ' is-peeked' : ''}`,
                      dataset: { specKey: specKey(sp), specId: sp.id },
                      onClick: () => {
                        boardUi.peekSpecKey = isPeeked ? '' : specKey(sp);
                        renderKanban();
                      },
                      onDblclick: () => void openSpecDialog(sp.project, sp.id),
                    },
                    el('span', { class: 'spec-card-id', style: { flexShrink: '0', minWidth: '58px' } }, sp.id),
                    el(
                      'span',
                      { class: 'kanban-list-title', style: { minWidth: '0', display: 'flex', flexDirection: 'column', gap: '2px' } },
                      el('span', {}, ...renderInlineMarkdown(sp.title)),
                      boardUi.props.summary && sp.summary
                        ? el(
                            'span',
                            {
                              class: 'mono-meta',
                              style: {
                                fontWeight: '400',
                                whiteSpace: 'nowrap',
                                overflow: 'hidden',
                                textOverflow: 'ellipsis',
                              },
                            },
                            sp.summary,
                          )
                        : null,
                    ),
                    boardUi.props.progress && sp.tasks_total > 0
                      ? el(
                          'span',
                          { style: { display: 'inline-flex', alignItems: 'center', gap: '6px', minWidth: '96px', flexShrink: '0' } },
                          el('span', { style: { width: '54px', display: 'block' } }, makeProgressBar(pct, sp.status === 'blocked' ? 'is-blocked' : '')),
                          el('span', { class: 'mono-meta' }, `${sp.tasks_done}/${sp.tasks_total}`),
                        )
                      : null,
                    sp.status === 'blocked' ? el('span', { class: 'pill pill-blocked' }, tx('blocked', 'zablokowane')) : null,
                    ...specOverlayBadge(sp.mission_overlay).map((b) => el('span', { class: b.cls }, b.label)),
                    boardUi.props.questions && sp.open_questions > 0
                      ? el('span', { class: 'pill pill-critical' }, `♦ ${sp.open_questions} Q`)
                      : null,
                    boardUi.props.area && sp.area ? el('span', { class: 'chip-outline' }, sp.area) : null,
                    boardUi.groupBy !== 'stage' ? el('span', { class: 'pill pill-muted' }, sp.column || sp.step || '') : null,
                  );
                }),
              )
            : el('p', { class: 'mono-meta kanban-list-empty' }, t.noCards),
        );
      });
  }

  function renderSideQuests() {
    const strip = document.getElementById('side-quests-strip');
    const row = document.getElementById('side-quests-row');
    const countEl = document.getElementById('side-quests-count');
    if (!strip || !row || !countEl) return;

    const openQs = state.worldPendingInbox.filter((q) => !state.project || q.project === state.project);
    if (!openQs.length) {
      strip.hidden = true;
      row.replaceChildren();
      return;
    }

    strip.hidden = false;
    countEl.textContent = tx(`${openQs.length} open`, `${openQs.length} otwartych`);

    const head = strip.querySelector('.side-quests-head');
    if (head && !document.getElementById('side-quests-open-inbox-btn')) {
      const openInboxBtn = el(
        'button',
        {
          id: 'side-quests-open-inbox-btn',
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          onClick: () => navigateToView('inbox'),
        },
        tx('Open Inbox →', 'Otwórz Inbox →'),
      );
      head.appendChild(openInboxBtn);
    } else {
      const openInboxBtn = document.getElementById('side-quests-open-inbox-btn');
      if (openInboxBtn) openInboxBtn.textContent = tx('Open Inbox →', 'Otwórz Inbox →');
    }

    row.replaceChildren(
      ...openQs.slice(0, 6).map((q) =>
        el(
          'button',
          {
            type: 'button',
            class: `side-quest-pill-card${q.critical ? ' is-critical' : ''}`,
            onClick: () => void openQuestionDialog(q.question_id),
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

  function renderWithOptionalSwimlanes(wf, specs, collapsedCollector) {
    if (boardUi.layout === 'list') {
      return renderListLayout(wf, specs);
    }
    if (boardUi.swimlane === 'none') {
      return renderWorkflowColumns(wf, specs, collapsedCollector, true);
    }
    const keyFn = boardUi.swimlane === 'plan' ? (s) => s.plan_id || '' : (s) => s.area || '';
    const lanes = groupItems(specs, keyFn);
    return Object.entries(lanes).map(([laneKey, laneSpecs]) => {
      const laneId = `${boardUi.swimlane}:${laneKey || 'none'}`;
      const isCollapsed = boardUi.collapsedLanes.has(laneId);
      const laneTitle =
        boardUi.swimlane === 'plan'
          ? `${tx('Plan', 'Plan')}: ${resolvePlanTitle(laneKey)}`
          : `${tx('Area', 'Obszar')}: ${laneKey || tx('General', 'Ogólne')}`;

      return el(
        'section',
        { class: 'kanban-swimlane' },
        el(
          'button',
          {
            type: 'button',
            class: 'kanban-swimlane-head',
            style: {
              width: '100%',
              background: 'var(--surface-soft, var(--card-rim))',
              border: '1px solid var(--border)',
              borderRadius: 'var(--radius-sm)',
              padding: '7px 10px',
              cursor: 'pointer',
              color: 'inherit',
            },
            'aria-expanded': String(!isCollapsed),
            onClick: () => {
              if (isCollapsed) boardUi.collapsedLanes.delete(laneId);
              else boardUi.collapsedLanes.add(laneId);
              renderKanban();
            },
          },
          el(
            'span',
            { style: { display: 'inline-flex', alignItems: 'center', gap: '8px' } },
            el('span', { class: 'mono-meta' }, isCollapsed ? '▸' : '▾'),
            el('h3', { class: 'section-heading', style: { margin: '0' } }, laneTitle),
            el('span', { class: 'pill pill-muted' }, String(laneSpecs.length)),
          ),
          el(
            'span',
            { class: 'mono-meta' },
            isCollapsed ? tx('Click to expand', 'Kliknij aby rozwinąć') : tx('Click to collapse', 'Kliknij aby zwinąć'),
          ),
        ),
        isCollapsed
          ? null
          : el('div', { class: 'kanban-board' }, ...renderWorkflowColumns(wf, laneSpecs, collapsedCollector, false)),
      );
    });
  }

  function renderKanban() {
    const board = document.getElementById('kanban-board');
    if (!board) return;
    const sub = document.getElementById('quest-workflow-sub');
    const emptyHint = document.getElementById('kanban-empty-hint');
    if (emptyHint) {
      emptyHint.hidden = state.specs.length > 0;
    }

    const totalInScope = (state.worldSpecs ?? []).filter(
      (s) => (!state.project || s.project === state.project) && (state.includeArchived || !s.archived),
    ).length;
    ensureBoardBannerControls(state.specs.length, totalInScope);

    const collapsedCollector = [];
    board.classList.toggle('is-list-layout', boardUi.layout === 'list');
    board.classList.toggle('is-swimlanes', boardUi.layout === 'board' && boardUi.swimlane !== 'none');

    if (state.project) {
      const wf = workflowForProject(state.project);
      board.classList.remove('is-grouped-bands');
      if (sub) {
        sub.textContent = tx(
          `${wf.label} (${wf.stages.length} stages) · Drag onto columns or collapsed pills · Click for Peek · ⌘B Board/List`,
          `${wf.label} (${wf.stages.length} etapów) · Przeciągnij na kolumnę lub zwiniętą pigułkę · Kliknij dla Peek · ⌘B Tablica/Lista`,
        );
      }
      const nodes = [];
      if (wf.error) {
        nodes.push(el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${wf.error}`));
      }
      setChildren(board, ...nodes, ...renderWithOptionalSwimlanes(wf, state.specs, collapsedCollector));
      renderCollapsedDock(collapsedCollector);
      renderPeekDrawer();
      renderSideQuests();
      return;
    }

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
        sub.textContent = tx(
          `${only.label} (${only.stages.length} stages) · Drag onto columns or collapsed pills · Click for Peek · ⌘B Board/List`,
          `${only.label} (${only.stages.length} etapów) · Przeciągnij na kolumnę lub zwiniętą pigułkę · Kliknij dla Peek · ⌘B Tablica/Lista`,
        );
      }
      const nodes = [];
      if (only.error) {
        nodes.push(el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${only.error}`));
      }
      setChildren(board, ...nodes, ...renderWithOptionalSwimlanes(only, state.specs, collapsedCollector));
      renderCollapsedDock(collapsedCollector);
      renderPeekDrawer();
      renderSideQuests();
      return;
    }

    board.classList.add('is-grouped-bands');
    if (sub) {
      sub.textContent = tx(
        `All projects (${groups.size} workflows) · Grouped by project workflow definition.`,
        `Wszystkie projekty (${groups.size} workflow) · Pogrupowane wg definicji workflow projektu.`,
      );
    }

    const innerBoardClass = `kanban-board${boardUi.layout === 'list' ? ' is-list-layout' : ''}${boardUi.layout === 'board' && boardUi.swimlane !== 'none' ? ' is-swimlanes' : ''}`;
    const bands = [...groups.values()].map((g) =>
      el(
        'section',
        { class: 'kanban-band', dataset: { workflow: g.workflow.id } },
        el(
          'div',
          { class: 'kanban-band-head' },
          el('h2', { class: 'section-heading' }, g.workflow.label),
          el('span', { class: 'mono-meta' }, `${g.projects.join(', ')} · ${g.specs.length} ${tx(g.specs.length === 1 ? 'card' : 'cards', 'kart')}`),
        ),
        g.workflow.error ? el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${g.workflow.error}`) : null,
        el('div', { class: innerBoardClass }, ...renderWithOptionalSwimlanes(g.workflow, g.specs, collapsedCollector)),
      ),
    );

    setChildren(board, ...bands);
    renderCollapsedDock(collapsedCollector);
    renderPeekDrawer();
    renderSideQuests();
  }

  /* ======================== BASE PLANS (4-TAB PROJECTIONS) ======================== */

  function healthMeta(code) {
    const css = apiHealthToCssClass(code) || 'on-track';
    const t = tr();
    if (css === 'off-track') {
      return {
        code: 'off-track',
        apiCode: 'off_track',
        label: t.planHealthOffTrack || '♦ Off Track',
        pillCls: 'pill pill-danger plan-health-badge is-health-off-track',
      };
    }
    if (css === 'at-risk') {
      return {
        code: 'at-risk',
        apiCode: 'at_risk',
        label: t.planHealthAtRisk || '▲ At Risk',
        pillCls: 'pill pill-warn plan-health-badge is-health-at-risk',
      };
    }
    return {
      code: 'on-track',
      apiCode: 'on_track',
      label: t.planHealthOnTrack || '● On Track',
      pillCls: 'pill pill-ok plan-health-badge is-health-on-track',
    };
  }

  function resolvePlanModel(pl) {
    const wf = workflowForProject(pl.project);
    const allSpecsPool = state.worldSpecs?.length ? state.worldSpecs : state.specs ?? [];
    const projSpecs = allSpecsPool.filter((s) => s.project === pl.project);
    const specById = new Map(projSpecs.map((s) => [s.id, s]));

    const seenIds = new Set();
    const entries = [];

    for (const it of pl.items ?? []) {
      const sp = it.spec_id ? specById.get(it.spec_id) : null;
      if (it.spec_id) seenIds.add(it.spec_id);
      const col = sp?.column || it.column || '';
      const step = sp?.step || it.step || '';
      const status = sp?.status || it.status || 'unopened';
      const terminal = Boolean(it.terminal || isStageTerminal(wf, col || step, status));
      entries.push({
        ord: it.ord,
        spec_id: it.spec_id || '',
        title: sp?.title || it.title || it.spec_id || '',
        note: it.note || '',
        summary: sp?.summary || '',
        area: sp?.area || '',
        level: sp?.level || '',
        tags: visibleSpecTags(sp?.tags),
        column: col,
        step,
        status,
        terminal,
        opened: Boolean(it.spec_id && status !== 'unopened' && (sp || it.status !== 'unopened')),
        archived: Boolean(sp?.archived),
        tasks_done: Number(sp?.tasks_done ?? it.tasks_done ?? 0),
        tasks_total: Number(sp?.tasks_total ?? it.tasks_total ?? 0),
        open_questions: Number(sp?.open_questions ?? 0),
        created: sp?.created || '',
        updated: sp?.updated || '',
        spec: sp || null,
      });
    }

    // Include any real specs tagged with this plan_id that aren't explicitly listed in <!-- spec-queue -->
    let extraOrd = entries.length;
    for (const sp of projSpecs) {
      if (sp.plan_id !== pl.id || seenIds.has(sp.id)) continue;
      seenIds.add(sp.id);
      extraOrd += 1;
      const terminal = isStageTerminal(wf, sp.column || sp.step, sp.status);
      entries.push({
        ord: extraOrd,
        spec_id: sp.id,
        title: sp.title || sp.id,
        note: '',
        summary: sp.summary || '',
        area: sp.area || '',
        level: sp.level || '',
        tags: visibleSpecTags(sp.tags),
        column: sp.column || '',
        step: sp.step || '',
        status: sp.status || 'doing',
        terminal,
        opened: true,
        archived: Boolean(sp.archived),
        tasks_done: Number(sp.tasks_done ?? 0),
        tasks_total: Number(sp.tasks_total ?? 0),
        open_questions: Number(sp.open_questions ?? 0),
        created: sp.created || '',
        updated: sp.updated || '',
        spec: sp,
      });
    }

    const totalCount = entries.length || Number(pl.total_count ?? 0);
    const doneCount = entries.length
      ? entries.filter((e) => e.terminal || e.status === 'done').length
      : Number(pl.done_count ?? 0);
    const specPct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;

    let tasksDone = 0;
    let tasksTotal = 0;
    let blockedCount = 0;
    let latestUpdated = '';
    let latestMs = -1;

    for (const e of entries) {
      tasksDone += e.tasks_done;
      tasksTotal += e.tasks_total;
      if (e.status === 'blocked') blockedCount += 1;
      const ms = parseDateMs(e.updated || e.created);
      if (ms !== null && ms > latestMs) {
        latestMs = ms;
        latestUpdated = formatShortDate(e.updated || e.created);
      }
    }
    const taskPct = tasksTotal > 0 ? Math.round((tasksDone / tasksTotal) * 100) : specPct;

    const openQuestions = (state.worldPendingInbox ?? []).filter(
      (q) => q.project === pl.project && (q.plan_id === pl.id || (q.spec_id && seenIds.has(q.spec_id))),
    );
    const criticalQuestions = openQuestions.filter((q) => q.critical);

    const healthState = effectivePlanHealth(pl.health, {
      blockedCount,
      openQuestionsCount: openQuestions.length,
      criticalQuestionsCount: criticalQuestions.length,
    });
    const computedHealth = apiHealthToCssClass(
      computeAutoPlanHealth({
        blockedCount,
        openQuestionsCount: openQuestions.length,
        criticalQuestionsCount: criticalQuestions.length,
      }),
    );

    const pKey = planKey(pl);
    const health = healthMeta(healthState.cssClass);

    let planStatus = tx('Queued', 'W kolejce');
    if (totalCount > 0 && doneCount >= totalCount) planStatus = tx('Completed', 'Ukończony');
    else if (blockedCount > 0) planStatus = tx('Blocked', 'Zablokowany');
    else if (doneCount > 0 || entries.some((e) => e.status === 'doing')) planStatus = tx('In Progress', 'W trakcie');

    const linkedMissions = (state.missions ?? []).filter(
      (m) => m.project === pl.project && m.spec_id && seenIds.has(m.spec_id),
    );

    return {
      plan: pl,
      key: pKey,
      workflow: wf,
      entries,
      totalCount,
      doneCount,
      specPct,
      tasksDone,
      tasksTotal,
      taskPct,
      blockedCount,
      openQuestions,
      criticalQuestions,
      computedHealth,
      explicitHealth: healthState.apiHealth,
      isAutoHealth: healthState.isAuto,
      health,
      planStatus,
      latestUpdated,
      linkedMissions,
    };
  }

  function buildPlanMilestones(model) {
    const entries = model.entries;
    if (!entries.length) return [];

    // Group by area when multiple distinct areas exist; otherwise group cleanly by lifecycle milestone phase.
    const distinctAreas = [...new Set(entries.map((e) => e.area).filter(Boolean))];
    if (distinctAreas.length >= 2) {
      const grouped = new Map();
      for (const e of entries) {
        const key = e.area || (e.opened ? 'general' : 'queue');
        if (!grouped.has(key)) grouped.set(key, []);
        grouped.get(key).push(e);
      }
      return [...grouped.entries()].map(([areaKey, items]) => ({
        id: areaKey,
        label:
          areaKey === 'queue'
            ? tx('Upcoming Queue', 'Kolejka zaplanowana')
            : areaKey === 'general'
              ? tx('Core Specs', 'Główne spece')
              : `${tx('Area', 'Obszar')}: ${areaKey}`,
        items,
      }));
    }

    const active = entries.filter((e) => !e.terminal && e.status !== 'done' && e.status !== 'unopened' && e.status !== 'todo');
    const queued = entries.filter((e) => !e.terminal && (e.status === 'unopened' || e.status === 'todo'));
    const done = entries.filter((e) => e.terminal || e.status === 'done');

    const buckets = [];
    if (active.length) buckets.push({ id: 'active', label: tx('Active Work', 'Aktywne prace'), items: active });
    if (queued.length) buckets.push({ id: 'queued', label: tx('Queued / Upcoming', 'W kolejce / Nadchodzące'), items: queued });
    if (done.length) buckets.push({ id: 'done', label: tx('Completed Milestones', 'Zakończone kamienie milowe'), items: done });
    return buckets;
  }

  function stageBadgeClass(entry) {
    if (entry.terminal || entry.status === 'done') return 'pill pill-ok';
    if (entry.status === 'blocked') return 'pill pill-blocked';
    if (entry.status === 'unopened') return 'pill pill-muted';
    return 'pill pill-rec';
  }

  function renderPlanSpecRow(pl, entry) {
    const labelText = entry.spec_id ? `${entry.ord}. ${entry.spec_id} — ${entry.title}` : `${entry.ord}. ${entry.title}`;
    const rightMeta = el(
      'span',
      { style: { display: 'inline-flex', alignItems: 'center', gap: '6px', flexShrink: '0', flexWrap: 'wrap' } },
      entry.open_questions > 0 ? el('span', { class: 'pill pill-critical' }, `♦ ${entry.open_questions} Q`) : null,
      entry.tasks_total > 0 ? el('span', { class: 'mono-meta' }, `${entry.tasks_done}/${entry.tasks_total}`) : null,
      entry.area ? el('span', { class: 'chip-outline' }, entry.area) : null,
      el('span', { class: stageBadgeClass(entry) }, entry.column || entry.step || entry.status),
    );

    if (entry.opened && entry.spec_id) {
      return el(
        'button',
        {
          type: 'button',
          class: 'plan-item',
          style: {
            width: '100%',
            cursor: 'pointer',
            textAlign: 'left',
            font: 'inherit',
            color: 'inherit',
          },
          onClick: () => void openSpecDialog(pl.project, entry.spec_id),
        },
        el(
          'span',
          { style: { minWidth: '0', display: 'flex', flexDirection: 'column', gap: '2px' } },
          el('span', { class: 'plan-item-btn' }, ...renderInlineMarkdown(labelText)),
          entry.note ? el('span', { class: 'mono-meta' }, entry.note) : null,
        ),
        rightMeta,
      );
    }

    return el(
      'div',
      { class: 'plan-item' },
      el(
        'span',
        { style: { minWidth: '0', display: 'flex', flexDirection: 'column', gap: '2px' } },
        el('span', {}, ...renderInlineMarkdown(labelText)),
        entry.note ? el('span', { class: 'mono-meta' }, entry.note) : null,
      ),
      rightMeta,
    );
  }

  async function updatePlanHealth(pl, nextHealth) {
    const pKey = planKey(pl);
    if (planUi.savingHealthKeys.has(pKey)) return;
    planUi.savingHealthKeys.add(pKey);
    planUi.healthErrors.delete(pKey);
    renderPlans();

    const payload = buildPatchPlanPayload(pl, nextHealth);
    try {
      const res = await apiFetch(
        `/v1/projects/${encodeURIComponent(pl.project)}/plans/${encodeURIComponent(pl.id)}`,
        {
          method: 'PATCH',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload),
        },
      );
      const updated = res?.plan;
      if (updated && Array.isArray(state.plans)) {
        const idx = state.plans.findIndex((p) => p.project === pl.project && p.id === pl.id);
        if (idx >= 0) {
          state.plans[idx] = updated;
        }
      }
      planUi.healthErrors.delete(pKey);
      clearBannerIfKind('error');
    } catch (err) {
      const t = tr();
      if (err?.status === 409) {
        const msg =
          t.planHealthConflict ||
          tx(
            'Plan file changed on disk (409 Conflict). Refreshed latest plans — please retry.',
            'Plik planu został zmieniony na dysku (konflikt 409). Odświeżono plany — spróbuj ponownie.',
          );
        planUi.healthErrors.set(pKey, msg);
        showBanner(msg, 'error');
        await refreshAll();
      } else {
        const msg = tx(
          `Could not update plan health: ${err?.message || 'request failed'}`,
          `Nie udało się zapisać kondycji planu: ${err?.message || 'błąd żądania'}`,
        );
        planUi.healthErrors.set(pKey, msg);
        showBanner(msg, 'error');
      }
    } finally {
      planUi.savingHealthKeys.delete(pKey);
      renderPlans();
    }
  }

  function renderPlanPropertiesSidebar(model) {
    const {
      plan: pl,
      health,
      explicitHealth,
      planStatus,
      doneCount,
      totalCount,
      tasksDone,
      tasksTotal,
      taskPct,
      specPct,
      openQuestions,
      latestUpdated,
    } = model;
    const t = tr();
    const isSaving = planUi.savingHealthKeys.has(model.key);
    const healthErr = planUi.healthErrors.get(model.key) || '';

    const propRowStyle = {
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: '8px',
      padding: '7px 0',
      borderBottom: '1px dotted var(--border)',
      fontSize: '13px',
    };

    const healthSelect = el(
      'select',
      {
        id: 'plan-health-select',
        class: 'select-compact',
        'aria-label': tx('Plan health', 'Kondycja planu'),
        disabled: isSaving,
        onChange: (e) => {
          void updatePlanHealth(pl, e.currentTarget.value);
        },
      },
      el(
        'option',
        { value: '', selected: explicitHealth === '' },
        t.planHealthAuto || tx('Auto (computed)', 'Auto (wyliczana)'),
      ),
      el('option', { value: 'on_track', selected: explicitHealth === 'on_track' }, t.planHealthOnTrack || '● On Track'),
      el('option', { value: 'at_risk', selected: explicitHealth === 'at_risk' }, t.planHealthAtRisk || '▲ At Risk'),
      el('option', { value: 'off_track', selected: explicitHealth === 'off_track' }, t.planHealthOffTrack || '♦ Off Track'),
    );
    healthSelect.value = explicitHealth;

    return el(
      'aside',
      {
        class: 'shad-card',
        'aria-label': tx('Plan properties', 'Właściwości planu'),
        style: {
          flex: '1 0 270px',
          minWidth: '250px',
          position: 'sticky',
          top: 'calc(var(--topbar-h, 52px) + 12px)',
        },
      },
      el('h3', { class: 'section-heading', style: { margin: '0' } }, tx('Properties', 'Właściwości')),
      el(
        'div',
        { style: { display: 'flex', flexDirection: 'column' } },
        el('div', { style: propRowStyle }, el('span', { class: 'mono-meta' }, tx('Health', 'Kondycja')), healthSelect),
        healthErr ? el('p', { id: 'plan-health-status', class: 'plan-health-status is-error', role: 'alert' }, healthErr) : null,
        el('div', { style: propRowStyle }, el('span', { class: 'mono-meta' }, tx('Status', 'Status')), el('strong', {}, planStatus)),
        el('div', { style: propRowStyle }, el('span', { class: 'mono-meta' }, tx('Project', 'Projekt')), el('span', { class: 'chip-outline' }, pl.project)),
        pl.path
          ? el(
              'div',
              { style: propRowStyle },
              el('span', { class: 'mono-meta' }, tx('Source', 'Plik')),
              el(
                'span',
                {
                  class: 'mono-meta',
                  title: pl.path,
                  style: { maxWidth: '165px', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' },
                },
                pl.path,
              ),
            )
          : null,
        el('div', { style: propRowStyle }, el('span', { class: 'mono-meta' }, tx('Specs', 'Specyfikacje')), el('span', { class: 'mono-meta' }, `${doneCount}/${totalCount} (${specPct}%)`)),
        tasksTotal > 0
          ? el('div', { style: propRowStyle }, el('span', { class: 'mono-meta' }, tx('Tasks', 'Zadania')), el('span', { class: 'mono-meta' }, `${tasksDone}/${tasksTotal} (${taskPct}%)`))
          : null,
        el(
          'div',
          { style: propRowStyle },
          el('span', { class: 'mono-meta' }, tx('Open decisions', 'Otwarte decyzje')),
          el('span', { class: openQuestions.length ? 'pill pill-critical' : 'pill pill-ok' }, openQuestions.length ? `♦ ${openQuestions.length}` : '✓ 0'),
        ),
        latestUpdated
          ? el('div', { style: { ...propRowStyle, borderBottom: '0' } }, el('span', { class: 'mono-meta' }, tx('Updated', 'Aktualizacja')), el('span', { class: 'mono-meta' }, latestUpdated))
          : null,
      ),
      makeProgressBar(tasksTotal > 0 ? taskPct : specPct, health.code === 'off-track' ? 'is-blocked' : ''),
      el(
        'button',
        {
          type: 'button',
          id: 'plan-prop-board-btn',
          class: 'btn btn-primary btn-sm',
          onClick: () => filterBoardByPlan(pl),
        },
        tx('Filter Board →', 'Filtruj Tablicę →'),
      ),
    );
  }

  function renderPlanOverviewTab(model) {
    const { plan: pl, health, entries, doneCount, totalCount, specPct, tasksDone, tasksTotal, taskPct, openQuestions, workflow } = model;
    const milestones = buildPlanMilestones(model);

    // Stage breakdown pills driven purely by workflow stages present in this plan.
    const stageCounts = new Map();
    for (const e of entries) {
      const st = findWorkflowStage(workflow, e.column || e.step);
      const label = st ? st.label : e.column || e.status || tx('Unopened', 'Nieotwarte');
      stageCounts.set(label, (stageCounts.get(label) || 0) + 1);
    }

    const summaryCard = el(
      'article',
      { class: 'shad-card' },
      el(
        'div',
        { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '10px', flexWrap: 'wrap' } },
        el('h2', { class: 'plan-title', style: { margin: '0' } }, pl.title || pl.id),
        el('span', { class: health.pillCls }, health.label),
      ),
      el(
        'p',
        { class: 'mono-meta', style: { margin: '0', lineHeight: '1.5' } },
        tx(
          `${doneCount} of ${totalCount} queued specs done (${specPct}%)${tasksTotal > 0 ? ` · ${tasksDone}/${tasksTotal} checklist tasks (${taskPct}%)` : ''} · ${pl.path || pl.id}`,
          `Ukończono ${doneCount} z ${totalCount} specyfikacji (${specPct}%)${tasksTotal > 0 ? ` · ${tasksDone}/${tasksTotal} zadań (${taskPct}%)` : ''} · ${pl.path || pl.id}`,
        ),
      ),
      makeProgressBar(specPct, health.code === 'off-track' ? 'is-blocked' : ''),
      stageCounts.size
        ? el(
            'div',
            { style: { display: 'flex', flexWrap: 'wrap', gap: '6px' } },
            ...[...stageCounts.entries()].map(([label, cnt]) => el('span', { class: 'chip-outline' }, `${label}: ${cnt}`)),
          )
        : null,
    );

    const milestoneCards = milestones.map((ms) => {
      const msDone = ms.items.filter((e) => e.terminal || e.status === 'done').length;
      const msPct = ms.items.length ? Math.round((msDone / ms.items.length) * 100) : 0;
      return el(
        'section',
        { class: 'shad-card' },
        el(
          'div',
          { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
          el('h3', { class: 'section-heading', style: { margin: '0' } }, ms.label),
          el('span', { class: 'mono-meta' }, `${msDone}/${ms.items.length} ${tx('done', 'gotowe')} · ${msPct}%`),
        ),
        makeProgressBar(msPct),
        el(
          'div',
          { style: { display: 'flex', flexDirection: 'column', gap: '6px' } },
          ...ms.items.map((entry) => renderPlanSpecRow(pl, entry)),
        ),
      );
    });

    const decisionsCard = openQuestions.length
      ? el(
          'section',
          { class: 'shad-card' },
          el(
            'div',
            { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' } },
            el('h3', { class: 'section-heading', style: { margin: '0' } }, `${tx('Open Decisions in Plan', 'Otwarte decyzje w planie')} (${openQuestions.length})`),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => navigateToView('inbox'),
              },
              tx('Open Inbox →', 'Otwórz Inbox →'),
            ),
          ),
          ...openQuestions.map((q) =>
            el(
              'button',
              {
                type: 'button',
                class: `inbox-row${q.critical ? ' is-critical' : ''}`,
                onClick: () => void openQuestionDialog(q.question_id),
              },
              el('span', {}, ...renderInlineMarkdown(q.title)),
              el('span', { class: `pill ${q.critical ? 'pill-critical' : 'pill-warn'}` }, q.critical ? 'CRITICAL' : tx('Decide', 'Zdecyduj')),
            ),
          ),
        )
      : null;

    return el(
      'div',
      { style: { display: 'flex', flexDirection: 'column', gap: '12px' } },
      summaryCard,
      ...(milestoneCards.length
        ? milestoneCards
        : [el('div', { class: 'empty-state' }, tx('No specs queued in this plan yet.', 'Ten plan nie ma jeszcze specyfikacji w kolejce.'))]),
      decisionsCard,
    );
  }

  function renderPlanSpecsTab(model) {
    const { plan: pl, entries, workflow } = model;

    // Populate stage options dynamically from workflow + any observed columns in entries.
    const stageOptions = [];
    const seenStages = new Set();
    for (const st of workflow.stages) {
      seenStages.add(st.label.toLowerCase());
      stageOptions.push(st.label);
    }
    for (const e of entries) {
      const lbl = e.column || e.step;
      if (lbl && !seenStages.has(lbl.toLowerCase())) {
        seenStages.add(lbl.toLowerCase());
        stageOptions.push(lbl);
      }
    }

    const q = planUi.specSearch.trim().toLowerCase();
    const filtered = entries.filter((e) => {
      if (planUi.specStage && (e.column || e.step || '').toLowerCase() !== planUi.specStage.toLowerCase()) return false;
      if (planUi.specStatus && (e.status || '').toLowerCase() !== planUi.specStatus.toLowerCase()) return false;
      if (q) {
        const hay = `${e.spec_id} ${e.title} ${e.area} ${e.summary} ${e.note} ${(e.tags ?? []).join(' ')}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    const searchInput = el('input', {
      type: 'search',
      class: 'text-input',
      value: planUi.specSearch,
      placeholder: tx('Filter specs (ID, title, area, tag)…', 'Filtruj spece (ID, tytuł, obszar, tag)…'),
      'aria-label': tx('Filter plan specs', 'Filtruj specyfikacje w planie'),
      style: { flex: '1 1 200px', minWidth: '160px' },
      onInput: (e) => {
        planUi.specSearch = e.currentTarget.value;
        const pos = e.currentTarget.selectionStart;
        renderPlans();
        const restored = document.querySelector('#plan-detail-root input[type="search"]');
        if (restored) {
          restored.focus();
          if (typeof pos === 'number') restored.setSelectionRange(pos, pos);
        }
      },
    });

    const stageSelect = el(
      'select',
      {
        class: 'select-compact',
        'aria-label': tx('Filter by stage', 'Filtruj wg etapu'),
        onChange: (e) => {
          planUi.specStage = e.currentTarget.value;
          renderPlans();
        },
      },
      el('option', { value: '', selected: !planUi.specStage }, tx('All stages', 'Wszystkie etapy')),
      ...stageOptions.map((st) => el('option', { value: st, selected: planUi.specStage === st }, st)),
    );

    const statusOptions = [...new Set(['doing', 'blocked', 'todo', 'done', 'unopened', ...entries.map((e) => e.status).filter(Boolean)])];
    const statusSelect = el(
      'select',
      {
        class: 'select-compact',
        'aria-label': tx('Filter by status', 'Filtruj wg statusu'),
        onChange: (e) => {
          planUi.specStatus = e.currentTarget.value;
          renderPlans();
        },
      },
      el('option', { value: '', selected: !planUi.specStatus }, tx('All statuses', 'Wszystkie statusy')),
      ...statusOptions.map((st) => el('option', { value: st, selected: planUi.specStatus === st }, st)),
    );

    const thStyle = {
      textAlign: 'left',
      padding: '8px 10px',
      borderBottom: '1px solid var(--border)',
      fontSize: '12px',
      color: 'var(--muted-fg)',
      whiteSpace: 'nowrap',
    };
    const tdStyle = {
      padding: '9px 10px',
      borderBottom: '1px solid var(--border-soft, var(--border))',
      verticalAlign: 'middle',
      fontSize: '13px',
    };

    const tableRows = filtered.map((entry) =>
      el(
        'tr',
        {},
        el('td', { style: { ...tdStyle, whiteSpace: 'nowrap' } }, el('span', { class: 'spec-card-id' }, entry.spec_id || `#${entry.ord}`)),
        el(
          'td',
          { style: { ...tdStyle, minWidth: '200px' } },
          entry.opened && entry.spec_id
            ? el(
                'button',
                {
                  type: 'button',
                  class: 'plan-item-btn',
                  onClick: () => void openSpecDialog(pl.project, entry.spec_id),
                },
                ...renderInlineMarkdown(entry.title),
              )
            : el('span', {}, ...renderInlineMarkdown(entry.title)),
          entry.area
            ? el('div', { style: { marginTop: '3px', display: 'flex', gap: '5px', flexWrap: 'wrap' } }, el('span', { class: 'chip-outline' }, entry.area))
            : null,
        ),
        el('td', { style: { ...tdStyle, whiteSpace: 'nowrap' } }, el('span', { class: stageBadgeClass(entry) }, entry.column || entry.step || '—')),
        el('td', { style: { ...tdStyle, whiteSpace: 'nowrap' } }, el('span', { class: 'mono-meta' }, entry.status || '—')),
        el(
          'td',
          { style: { ...tdStyle, whiteSpace: 'nowrap' } },
          entry.tasks_total > 0 ? el('span', { class: 'mono-meta' }, `${entry.tasks_done}/${entry.tasks_total}`) : el('span', { class: 'mono-meta' }, '—'),
        ),
        el(
          'td',
          { style: { ...tdStyle, whiteSpace: 'nowrap' } },
          entry.open_questions > 0 ? el('span', { class: 'pill pill-critical' }, `♦ ${entry.open_questions}`) : el('span', { class: 'mono-meta' }, '0'),
        ),
        el('td', { style: { ...tdStyle, whiteSpace: 'nowrap' } }, el('span', { class: 'mono-meta' }, formatShortDate(entry.updated || entry.created) || '—')),
      ),
    );

    const hasFilters = Boolean(q || planUi.specStage || planUi.specStatus);

    return el(
      'section',
      { class: 'shad-card' },
      el(
        'div',
        { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
        el(
          'h2',
          { class: 'section-heading', style: { margin: '0' } },
          `${tx('Specs in', 'Specyfikacje w')} ${pl.title || pl.id} (${filtered.length}/${entries.length})`,
        ),
        el(
          'button',
          {
            type: 'button',
            id: 'plan-open-board-btn',
            class: 'btn btn-quiet btn-xs',
            onClick: () => filterBoardByPlan(pl),
          },
          tx('Open on Quest Board →', 'Otwórz na Tablicy →'),
        ),
      ),
      el(
        'div',
        { style: { display: 'flex', flexWrap: 'wrap', gap: '8px', alignItems: 'center' } },
        searchInput,
        stageSelect,
        statusSelect,
        hasFilters
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => {
                  planUi.specSearch = '';
                  planUi.specStage = '';
                  planUi.specStatus = '';
                  renderPlans();
                },
              },
              tr().clear,
            )
          : null,
      ),
      filtered.length
        ? el(
            'div',
            { style: { overflowX: 'auto', width: '100%' } },
            el(
              'table',
              { style: { width: '100%', borderCollapse: 'collapse' } },
              el(
                'thead',
                {},
                el(
                  'tr',
                  {},
                  el('th', { style: thStyle }, 'ID'),
                  el('th', { style: thStyle }, tx('Specification', 'Specyfikacja')),
                  el('th', { style: thStyle }, tx('Stage', 'Etap')),
                  el('th', { style: thStyle }, tx('Status', 'Status')),
                  el('th', { style: thStyle }, tx('Tasks', 'Zadania')),
                  el('th', { style: thStyle }, 'Q'),
                  el('th', { style: thStyle }, tx('Updated', 'Aktualizacja')),
                ),
              ),
              el('tbody', {}, ...tableRows),
            ),
          )
        : el('div', { class: 'empty-state' }, tx('No specs match the current filter.', 'Brak specyfikacji pasujących do filtra.')),
    );
  }

  function renderPlanUpdatesTab(model) {
    const { plan: pl, entries, health, doneCount, totalCount, taskPct, openQuestions, blockedCount, linkedMissions } = model;

    if (!planUi.localUpdates.has(model.key)) {
      planUi.localUpdates.set(model.key, loadLocalPlanUpdates(model.key));
    }
    const localNotes = planUi.localUpdates.get(model.key) || [];

    const textarea = el('textarea', {
      id: 'plan-update-text',
      class: 'text-area',
      rows: '2',
      placeholder: tx(
        'Summarize progress, risks, or settled decisions (stored locally in this browser)…',
        'Podsumuj postęp, ryzyka lub rozstrzygnięte decyzje (zapisywane lokalnie w przeglądarce)…',
      ),
    });

    const composer = el(
      'form',
      {
        id: 'plan-update-form',
        class: 'shad-card',
        onSubmit: (e) => {
          e.preventDefault();
          const txt = textarea.value.trim();
          if (!txt) return;
          const next = [
            {
              id: `u-${Date.now()}`,
              health: health.code,
              time: new Date().toISOString().slice(0, 16).replace('T', ' '),
              author: tx('Owner note (local)', 'Wpis właściciela (lokalnie)'),
              text: txt,
            },
            ...localNotes,
          ];
          planUi.localUpdates.set(model.key, next);
          saveLocalPlanUpdates(model.key, next);
          renderPlans();
        },
      },
      el(
        'div',
        { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
        el('strong', { class: 'section-heading', style: { margin: '0' } }, tx('New status update (Plan chronicle)', 'Nowy wpis statusu (Kronika planu)')),
        el(
          'button',
          {
            type: 'button',
            id: 'plan-steward-draft',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              textarea.value = tx(
                `Progress for ${pl.title || pl.id}: ${doneCount}/${totalCount} specs done (${taskPct}% tasks). Blocked: ${blockedCount}. Open decisions: ${openQuestions.length}.`,
                `Postęp planu ${pl.title || pl.id}: ${doneCount}/${totalCount} speców ukończonych (${taskPct}% zadań). Zablokowane: ${blockedCount}. Otwarte decyzje: ${openQuestions.length}.`,
              );
              textarea.focus();
            },
          },
          tx('Draft summary', 'Wygeneruj szkic'),
        ),
      ),
      textarea,
      el(
        'div',
        { style: { display: 'flex', justifyContent: 'flex-end', gap: '8px' } },
        el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, tx('Post update', 'Dodaj wpis')),
      ),
    );

    // Derive chronicle cards cleanly from real spec summary fields + open decisions + missions (zero extra fetches).
    const derivedCards = [];

    for (const note of localNotes) {
      const nh = healthMeta(note.health);
      derivedCards.push(
        el(
          'article',
          { class: 'shad-card' },
          el(
            'div',
            { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
            el('span', { class: nh.pillCls }, nh.label),
            el(
              'span',
              { style: { display: 'inline-flex', alignItems: 'center', gap: '8px' } },
              el('span', { class: 'mono-meta' }, `${note.author} · ${note.time}`),
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  title: tx('Remove local note', 'Usuń wpis lokalny'),
                  onClick: () => {
                    const remaining = localNotes.filter((n) => n.id !== note.id);
                    planUi.localUpdates.set(model.key, remaining);
                    saveLocalPlanUpdates(model.key, remaining);
                    renderPlans();
                  },
                },
                '✕',
              ),
            ),
          ),
          el('p', { style: { margin: '0', lineHeight: '1.5' } }, note.text),
        ),
      );
    }

    const sortedSpecs = [...entries]
      .filter((e) => e.opened)
      .sort((a, b) => (parseDateMs(b.updated || b.created) || 0) - (parseDateMs(a.updated || a.created) || 0));

    for (const entry of sortedSpecs) {
      const entryHealth =
        entry.status === 'blocked'
          ? healthMeta('off-track')
          : entry.open_questions > 0
            ? healthMeta('at-risk')
            : healthMeta('on-track');
      const dateStr = formatShortDate(entry.updated || entry.created) || tx('No date', 'Brak daty');
      derivedCards.push(
        el(
          'article',
          { class: 'shad-card' },
          el(
            'div',
            { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
            el(
              'span',
              { style: { display: 'inline-flex', alignItems: 'center', gap: '6px', flexWrap: 'wrap' } },
              el('span', { class: entryHealth.pillCls }, entry.column || entry.step || entry.status),
              el(
                'button',
                {
                  type: 'button',
                  class: 'plan-item-btn',
                  onClick: () => void openSpecDialog(pl.project, entry.spec_id),
                },
                `${entry.spec_id} — ${entry.title}`,
              ),
            ),
            el('span', { class: 'mono-meta' }, `${entry.status} · ${dateStr}`),
          ),
          entry.summary
            ? el('p', { class: 'mono-meta', style: { margin: '0', lineHeight: '1.45' } }, ...renderInlineMarkdown(entry.summary))
            : null,
          el(
            'div',
            { style: { display: 'flex', gap: '8px', alignItems: 'center', flexWrap: 'wrap' } },
            entry.tasks_total > 0 ? el('span', { class: 'pill pill-muted' }, `${tx('Tasks', 'Zadania')}: ${entry.tasks_done}/${entry.tasks_total}`) : null,
            entry.area ? el('span', { class: 'chip-outline' }, entry.area) : null,
            entry.open_questions > 0 ? el('span', { class: 'pill pill-critical' }, `♦ ${entry.open_questions} Q`) : null,
          ),
        ),
      );
    }

    for (const ms of linkedMissions.slice(0, 6)) {
      derivedCards.push(
        el(
          'article',
          { class: 'shad-card' },
          el(
            'div',
            { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
            el(
              'span',
              { style: { display: 'inline-flex', alignItems: 'center', gap: '6px' } },
              el('span', { class: 'pill pill-agent' }, tx('Mission', 'Misja')),
              el('strong', {}, `${ms.spec_id || ''} · ${ms.stage || ms.profile || 'agent'}`),
            ),
            el('span', { class: 'mono-meta' }, `${ms.status} · ${formatShortDate(ms.updated_at || ms.started_at)}`),
          ),
          ms.prompt ? el('p', { class: 'mono-meta', style: { margin: '0' } }, ms.prompt.slice(0, 180)) : null,
        ),
      );
    }

    return el(
      'div',
      { style: { display: 'flex', flexDirection: 'column', gap: '12px' } },
      composer,
      ...(derivedCards.length
        ? derivedCards
        : [el('div', { class: 'empty-state' }, tx('No spec activity or status updates recorded yet.', 'Brak jeszcze wpisów statusu lub aktywności specyfikacji.'))]),
    );
  }

  function renderPlanTimelineTab(allModels, selectedModel) {
    // Gather date range across all entries if valid timestamps exist.
    const allEntries = allModels.flatMap((m) => m.entries.map((e) => ({ model: m, entry: e })));
    const datePoints = [];
    for (const { entry } of allEntries) {
      const cMs = parseDateMs(entry.created);
      const uMs = parseDateMs(entry.updated);
      if (cMs !== null) datePoints.push(cMs);
      if (uMs !== null) datePoints.push(uMs);
    }
    const minMs = datePoints.length ? Math.min(...datePoints) : null;
    const maxMs = datePoints.length ? Math.max(...datePoints) : null;
    const hasDateSpan = minMs !== null && maxMs !== null && maxMs > minMs;
    const rangeLabel = hasDateSpan
      ? `${new Date(minMs).toISOString().slice(0, 10)} — ${new Date(maxMs).toISOString().slice(0, 10)}`
      : minMs !== null
        ? new Date(minMs).toISOString().slice(0, 10)
        : tx('Workflow stage progression', 'Postęp wg etapów workflow');

    const rows = allModels.flatMap((m) => {
      const stages = m.workflow.stages || DEFAULT_WORKFLOW.stages;
      const stageCount = Math.max(stages.length, 1);
      const isSelectedPlan = m.key === selectedModel.key;

      return m.entries.map((entry, idx) => {
        let startPct = 0;
        let widthPct = 24;

        if (hasDateSpan && (entry.created || entry.updated)) {
          const sMs = parseDateMs(entry.created) ?? parseDateMs(entry.updated) ?? minMs;
          const eMs = parseDateMs(entry.updated) ?? sMs;
          const span = maxMs - minMs;
          startPct = Math.max(0, Math.min(80, Math.round(((sMs - minMs) / span) * 100)));
          const rawW = Math.round(((Math.max(eMs, sMs) - sMs) / span) * 100);
          widthPct = Math.max(20, Math.min(100 - startPct, rawW || 22));
        } else {
          const st = findWorkflowStage(m.workflow, entry.column || entry.step);
          const stageIdx = st ? stages.findIndex((s) => s.id === st.id) : -1;
          if (entry.terminal || entry.status === 'done') {
            startPct = 0;
            widthPct = 100;
          } else if (stageIdx >= 0) {
            const pct = Math.round(((stageIdx + 1) / stageCount) * 100);
            startPct = 0;
            widthPct = Math.max(18, Math.min(100, pct));
          } else {
            // Unopened queue item positioned sequentially across remaining runway
            const slotW = Math.max(18, Math.round(100 / Math.max(m.entries.length, 1)));
            startPct = Math.min(80, Math.round((idx / Math.max(m.entries.length, 1)) * 75));
            widthPct = Math.min(100 - startPct, slotW);
          }
        }

        const barBg =
          entry.status === 'blocked'
            ? 'var(--attention)'
            : entry.terminal || entry.status === 'done'
              ? 'var(--sage)'
              : entry.opened
                ? 'color-mix(in srgb, var(--primary) 22%, var(--sage))'
                : 'var(--surface-2, var(--card-rim))';
        const barBorder =
          entry.status === 'blocked'
            ? 'var(--attention-border)'
            : entry.opened
              ? 'var(--primary)'
              : 'var(--border)';

        const labelLeft = entry.spec_id || `#${entry.ord}`;
        const dateNote = formatShortDate(entry.updated || entry.created);
        const barText = `${labelLeft} · ${entry.column || entry.step || entry.status}${entry.tasks_total > 0 ? ` (${entry.tasks_done}/${entry.tasks_total})` : ''}`;

        return el(
          'div',
          {
            style: {
              display: 'grid',
              gridTemplateColumns: 'minmax(180px, 240px) minmax(0, 1fr)',
              gap: '12px',
              alignItems: 'center',
              padding: '10px 12px',
              border: `1px solid ${isSelectedPlan ? 'var(--border-strong, var(--border))' : 'var(--border)'}`,
              borderRadius: 'var(--radius-md)',
              background: isSelectedPlan ? 'var(--surface-raised, var(--bg))' : 'var(--bg)',
            },
          },
          el(
            'div',
            { style: { minWidth: '0', display: 'flex', flexDirection: 'column', gap: '3px' } },
            el(
              'div',
              { style: { display: 'flex', alignItems: 'center', gap: '6px', flexWrap: 'wrap' } },
              entry.opened && entry.spec_id
                ? el(
                    'button',
                    {
                      type: 'button',
                      class: 'plan-item-btn',
                      onClick: () => void openSpecDialog(m.plan.project, entry.spec_id),
                    },
                    labelLeft,
                  )
                : el('strong', { class: 'mono-meta' }, labelLeft),
              el('span', { class: m.health.pillCls }, m.plan.title || m.plan.id),
            ),
            el(
              'span',
              {
                class: 'mono-meta',
                title: entry.title,
                style: { whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' },
              },
              `${entry.title}${dateNote ? ` · ${dateNote}` : ''}`,
            ),
          ),
          el(
            'div',
            {
              style: {
                position: 'relative',
                height: '28px',
                borderRadius: 'var(--radius-pill, 9999px)',
                background: 'var(--surface-2, var(--card-rim))',
                border: '1px solid var(--border)',
                overflow: 'hidden',
              },
            },
            el(
              'div',
              {
                title: `${entry.title} (${entry.column || entry.status})`,
                style: {
                  position: 'absolute',
                  top: '2px',
                  bottom: '2px',
                  left: `${startPct}%`,
                  width: `${widthPct}%`,
                  borderRadius: 'var(--radius-pill, 9999px)',
                  background: barBg,
                  border: `1px solid ${barBorder}`,
                  display: 'flex',
                  alignItems: 'center',
                  padding: '0 10px',
                  fontSize: '11.5px',
                  fontWeight: '700',
                  color: 'var(--fg)',
                  whiteSpace: 'nowrap',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                },
              },
              barText,
            ),
          ),
        );
      });
    });

    return el(
      'section',
      { class: 'shad-card' },
      el(
        'div',
        { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', flexWrap: 'wrap' } },
        el('h2', { class: 'section-heading', style: { margin: '0' } }, tx('Milestone & Spec Timeline Across Base Plans', 'Oś kamieni milowych i speców Base Plans')),
        el('span', { class: 'chip-outline' }, rangeLabel),
      ),
      rows.length
        ? el('div', { style: { display: 'flex', flexDirection: 'column', gap: '8px' } }, ...rows)
        : el('div', { class: 'empty-state' }, tx('No specs in base plans to plot yet.', 'Brak specyfikacji w planach do wyświetlenia na osi czasu.')),
    );
  }

  function syncPlanTabs() {
    for (const btn of document.querySelectorAll('#plans-area-views [data-plan-tab], [data-plan-tab]')) {
      const active = btn.dataset.planTab === planUi.tab;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }
  }

  function renderPlans() {
    const strip = document.getElementById('plans-strip');
    const legacyList = document.getElementById('plans-list');
    const detailRoot = document.getElementById('plan-detail-root');
    syncPlanTabs();

    if (!state.plans?.length) {
      if (strip) strip.replaceChildren();
      if (detailRoot) detailRoot.replaceChildren();
      if (legacyList) {
        legacyList.hidden = false;
        legacyList.replaceChildren(
          el(
            'div',
            { class: 'empty-state' },
            tx('No base plans with <!-- spec-queue --> found yet.', 'Nie znaleziono jeszcze planów bazowych z <!-- spec-queue -->.'),
          ),
        );
      }
      return;
    }

    // Preserve #plans-list hook while letting #plans-strip + #plan-detail-root own the active layout.
    if (legacyList) {
      legacyList.hidden = true;
      legacyList.replaceChildren();
    }

    const models = state.plans.map(resolvePlanModel);
    if (!models.some((m) => m.key === planUi.selectedPlanKey)) {
      planUi.selectedPlanKey = models[0].key;
    }
    const selected = models.find((m) => m.key === planUi.selectedPlanKey) || models[0];

    if (strip) {
      setChildren(
        strip,
        ...models.map((m) => {
          const isSelected = m.key === selected.key;
          return el(
            'button',
            {
              type: 'button',
              class: `plan-summary-card${isSelected ? ' is-selected' : ''}`,
              dataset: { selectPlan: m.key, planId: m.plan.id, planKey: m.key },
              'aria-pressed': String(isSelected),
              style: {
                textAlign: 'left',
                background: isSelected ? 'color-mix(in srgb, var(--sage) 34%, var(--card-rim))' : 'var(--card-rim)',
                border: `1.5px solid ${isSelected ? 'var(--primary)' : 'var(--border)'}`,
                borderRadius: 'var(--radius-md)',
                padding: '12px 14px',
                display: 'flex',
                flexDirection: 'column',
                gap: '8px',
                cursor: 'pointer',
                color: 'var(--fg)',
                font: 'inherit',
              },
              onClick: () => {
                planUi.selectedPlanKey = m.key;
                renderPlans();
              },
            },
            el(
              'div',
              { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' } },
              el('strong', { class: 'plan-title', style: { fontSize: '16px', margin: '0' } }, m.plan.title || m.plan.id),
              el('span', { class: m.health.pillCls }, m.health.label),
            ),
            makeProgressBar(m.specPct, m.health.code === 'off-track' ? 'is-blocked' : ''),
            el(
              'div',
              { class: 'mono-meta', style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' } },
              el('span', {}, `${m.doneCount}/${m.totalCount} ${tx('specs', 'speców')} · ${m.specPct}%`),
              el('span', {}, m.latestUpdated ? `${m.plan.project} · ${m.latestUpdated}` : m.plan.project),
            ),
          );
        }),
      );
    }

    if (!detailRoot) return;

    if (planUi.tab === 'timeline') {
      setChildren(detailRoot, renderPlanTimelineTab(models, selected));
      return;
    }

    const mainTabNode =
      planUi.tab === 'specs'
        ? renderPlanSpecsTab(selected)
        : planUi.tab === 'updates'
          ? renderPlanUpdatesTab(selected)
          : renderPlanOverviewTab(selected);

    setChildren(
      detailRoot,
      el(
        'div',
        {
          class: 'plan-project-layout',
          style: {
            display: 'flex',
            flexWrap: 'wrap',
            gap: '16px',
            alignItems: 'flex-start',
          },
        },
        el('div', { style: { flex: '999 1 500px', minWidth: '0' } }, mainTabNode),
        renderPlanPropertiesSidebar(selected),
      ),
    );
  }

  function showPlanCreateError(msg) {
    const errEl = document.getElementById('plan-create-error');
    if (!errEl) {
      if (msg) showBanner(msg, 'error');
      return;
    }
    errEl.textContent = msg || '';
    errEl.hidden = !msg;
  }

  function syncPlanCreateHealthOptions() {
    const healthSel = document.getElementById('plan-create-health');
    if (!healthSel) return;
    const t = tr();
    const labels = {
      '': t.planHealthAuto || tx('Auto (computed)', 'Auto (wyliczana)'),
      on_track: t.planHealthOnTrack || '● On Track',
      at_risk: t.planHealthAtRisk || '▲ At Risk',
      off_track: t.planHealthOffTrack || '♦ Off Track',
    };
    for (const opt of healthSel.options) {
      if (opt.value in labels) {
        opt.textContent = labels[opt.value];
      }
    }
  }

  function openCreatePlanDialog() {
    const dialog = document.getElementById('plan-create-dialog');
    if (!dialog) {
      showBanner(
        tx(
          'Create a Markdown plan file in docs/plans/<slug>.md with <!-- spec-queue --> and click Refresh.',
          'Utwórz plik planu w docs/plans/<slug>.md z <!-- spec-queue --> i kliknij Odśwież.',
        ),
      );
      return;
    }

    const projectSel = document.getElementById('plan-create-project');
    const titleInput = document.getElementById('plan-create-title');
    const idInput = document.getElementById('plan-create-id');
    const healthSel = document.getElementById('plan-create-health');
    const summaryInput = document.getElementById('plan-create-summary');
    const submitBtn = document.getElementById('plan-create-submit-btn');
    const emptyNotice = document.getElementById('plan-create-empty-notice');
    const t = tr();

    planCreateUi.slugEdited = false;
    planCreateUi.submitting = false;

    if (titleInput) titleInput.value = '';
    if (idInput) idInput.value = '';
    if (summaryInput) summaryInput.value = '';
    if (healthSel) {
      syncPlanCreateHealthOptions();
      healthSel.value = '';
    }
    showPlanCreateError('');

    const projects = state.projects ?? [];
    if (projects.length === 0) {
      if (projectSel) {
        projectSel.replaceChildren(
          el('option', { value: '' }, tx('No registered projects', 'Brak zarejestrowanych projektów')),
        );
        projectSel.value = '';
        projectSel.disabled = true;
      }
      if (submitBtn) submitBtn.disabled = true;
      const noticeMsg =
        t.planCreateNoProjects ||
        tx(
          'Register a project first (World Map → + Add City) before creating a Base Plan.',
          'Najpierw zarejestruj projekt (Mapa świata → + Dodaj osadę), aby utworzyć Plan bazowy.',
        );
      if (emptyNotice) {
        emptyNotice.textContent = noticeMsg;
        emptyNotice.hidden = false;
      } else {
        showPlanCreateError(noticeMsg);
      }
    } else {
      if (emptyNotice) {
        emptyNotice.textContent = '';
        emptyNotice.hidden = true;
      }
      if (projectSel) {
        projectSel.disabled = false;
        const defaultSlug = projects.some((p) => p.slug === state.project) ? state.project : projects[0].slug;
        projectSel.replaceChildren(
          ...projects.map((p) =>
            el(
              'option',
              { value: p.slug, selected: p.slug === defaultSlug },
              p.name && p.name !== p.slug ? `${p.name} (${p.slug})` : p.slug,
            ),
          ),
        );
        projectSel.value = defaultSlug;
      }
      if (submitBtn) submitBtn.disabled = false;
    }

    if (typeof dialog.showModal === 'function') {
      if (!dialog.open) dialog.showModal();
    } else {
      dialog.open = true;
      dialog.hidden = false;
    }
    if (projects.length > 0 && titleInput && typeof titleInput.focus === 'function') {
      titleInput.focus();
    }
  }

  async function handleCreatePlanSubmit(e) {
    e?.preventDefault?.();
    if (planCreateUi.submitting) return;

    const dialog = document.getElementById('plan-create-dialog');
    const projectSel = document.getElementById('plan-create-project');
    const titleInput = document.getElementById('plan-create-title');
    const idInput = document.getElementById('plan-create-id');
    const healthSel = document.getElementById('plan-create-health');
    const summaryInput = document.getElementById('plan-create-summary');
    const submitBtn = document.getElementById('plan-create-submit-btn');
    const t = tr();

    const projects = state.projects ?? [];
    const project = String(projectSel?.value || '').trim();
    const title = String(titleInput?.value || '').trim();
    const rawSlug = String(idInput?.value || '').trim() || slugifyPlanTitle(title);
    const health = normalizeApiPlanHealth(healthSel?.value || '');
    const summary = String(summaryInput?.value || '').trim();

    if (!projects.length || !project) {
      showPlanCreateError(
        t.planCreateNoProjects ||
          tx(
            'Register a project first (World Map → + Add City) before creating a Base Plan.',
            'Najpierw zarejestruj projekt (Mapa świata → + Dodaj osadę), aby utworzyć Plan bazowy.',
          ),
      );
      return;
    }
    if (!title) {
      showPlanCreateError(tx('Plan title is required.', 'Tytuł planu jest wymagany.'));
      return;
    }
    if (!isValidPlanSlug(rawSlug)) {
      showPlanCreateError(
        t.planCreateBadSlug ||
          tx(
            'Slug must start with a lowercase letter or digit and use only a-z, 0-9, and hyphens (max 64 chars).',
            'Slug musi zaczynać się od małej litery lub cyfry i zawierać tylko a-z, 0-9 oraz myślniki (maks. 64 znaki).',
          ),
      );
      return;
    }

    planCreateUi.submitting = true;
    if (submitBtn) submitBtn.disabled = true;
    showPlanCreateError('');

    const payload = buildCreatePlanPayload({ id: rawSlug, title, health, summary });
    try {
      const res = await apiFetch(`/v1/projects/${encodeURIComponent(project)}/plans`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const created = res?.plan || {
        project,
        id: payload.id,
        title: payload.title,
        path: `docs/plans/${payload.id}.md`,
        health: payload.health,
        plan_hash: '',
        total_count: 0,
        done_count: 0,
        items: [],
      };
      const targetProject = created.project || project;
      const targetId = created.id || payload.id;

      if (dialog) {
        if (typeof dialog.close === 'function') dialog.close();
        else dialog.open = false;
      }

      if (state.project && state.project !== targetProject) {
        selectProjectFilter(targetProject);
        const pf = document.getElementById('project-filter');
        if (pf) pf.value = targetProject;
      }

      planUi.selectedPlanKey = `${targetProject}::${targetId}`;
      planUi.tab = 'overview';
      await refreshAll();

      if (
        Array.isArray(state.plans) &&
        (!state.project || state.project === targetProject) &&
        !state.plans.some((p) => p.project === targetProject && p.id === targetId)
      ) {
        state.plans = [...state.plans, created];
      }

      selectPlan(targetProject, targetId);
      clearBannerIfKind('error');
      showBanner(
        tx(
          `Created base plan "${created.title || targetId}".`,
          `Utworzono plan bazowy „${created.title || targetId}”.`,
        ),
      );
    } catch (err) {
      let msg = err?.message || tx('Could not create base plan.', 'Nie udało się utworzyć planu bazowego.');
      if (err?.status === 409) {
        msg =
          t.planCreateExists ||
          tx(
            'A plan with this slug already exists in this project. Choose a different slug.',
            'Plan o tym slugu już istnieje w tym projekcie. Wybierz inny slug.',
          );
      } else if (err?.status === 403) {
        msg =
          t.planCreateForbidden ||
          tx(
            'Plan creation is blocked on non-local listeners (403 Forbidden).',
            'Tworzenie planów jest zablokowane dla nasłuchu nielokalnego (403 Forbidden).',
          );
      }
      showPlanCreateError(msg);
    } finally {
      planCreateUi.submitting = false;
      if (submitBtn) submitBtn.disabled = !(state.projects ?? []).length;
    }
  }

  function selectPlan(projectOrId, maybePlanId) {
    let project = '';
    let planId = '';
    if (maybePlanId !== undefined && maybePlanId !== null && String(maybePlanId).trim() !== '') {
      project = String(projectOrId || '').trim();
      planId = String(maybePlanId).trim();
    } else {
      const raw = String(projectOrId || '').trim();
      if (raw.includes('::')) {
        const idx = raw.indexOf('::');
        project = raw.slice(0, idx);
        planId = raw.slice(idx + 2);
      } else {
        planId = raw;
      }
    }
    if (!planId) return null;

    const matched = (state.plans ?? []).find(
      (p) => p.id === planId && (!project || p.project === project),
    );
    if (!matched) return null;

    planUi.selectedPlanKey = planKey(matched);
    renderPlans();

    const cards = document.querySelectorAll('#plans-strip .plan-summary-card');
    for (const card of cards) {
      if (card.dataset?.selectPlan === planUi.selectedPlanKey) {
        return card;
      }
    }
    return document.getElementById('plan-detail-root');
  }

  function revealSpecCard(projectOrSpecId, maybeSpecId) {
    let project = '';
    let specId = '';
    if (maybeSpecId !== undefined && maybeSpecId !== null && String(maybeSpecId).trim() !== '') {
      project = String(projectOrSpecId || '').trim();
      specId = String(maybeSpecId).trim();
    } else {
      specId = String(projectOrSpecId || '').trim();
    }
    if (!specId) return null;

    const sp = (state.specs ?? []).find(
      (s) => s.id === specId && (!project || s.project === project),
    );
    if (!sp) return null;

    if (boardUi.layout === 'list') {
      boardUi.layout = 'board';
      syncLayoutButtons();
    }

    if (boardUi.groupBy === 'stage') {
      const wf = workflowForProject(sp.project);
      const st = findWorkflowStage(wf, sp.column || sp.step || wfFirstStageId(wf));
      const colId = st ? st.id : wf.otherStage?.id;
      if (colId) {
        boardUi.collapsedCols.delete(colId);
        boardUi.expandedEmptyCols.add(colId);
      }
    } else if (boardUi.groupBy === 'plan') {
      const colId = `plan:${sp.plan_id || 'unplanned'}`;
      boardUi.collapsedCols.delete(colId);
      boardUi.expandedEmptyCols.add(colId);
    } else {
      const colId = `area:${sp.area || 'general'}`;
      boardUi.collapsedCols.delete(colId);
      boardUi.expandedEmptyCols.add(colId);
    }

    if (boardUi.swimlane !== 'none') {
      const laneKey = boardUi.swimlane === 'plan' ? sp.plan_id || '' : sp.area || '';
      boardUi.collapsedLanes.delete(`${boardUi.swimlane}:${laneKey || 'none'}`);
    }

    renderKanban();

    const targetKey = specKey(sp);
    const candidates = document.querySelectorAll('#kanban-board .spec-card, #kanban-board .kanban-list-row');
    for (const node of candidates) {
      if (node.dataset?.specKey === targetKey) return node;
    }
    for (const node of candidates) {
      if (node.dataset?.specId === sp.id) return node;
    }
    return null;
  }

  function bindBoardControls() {
    for (const btn of document.querySelectorAll('[data-kanban-layout]')) {
      btn.addEventListener('click', () => {
        boardUi.layout = btn.dataset.kanbanLayout === 'list' ? 'list' : 'board';
        syncLayoutButtons();
        renderKanban();
      });
    }

    document.getElementById('kanban-group-by')?.addEventListener('change', (e) => {
      boardUi.groupBy = e.currentTarget.value || 'stage';
      renderKanban();
    });

    document.getElementById('kanban-swimlane')?.addEventListener('change', (e) => {
      boardUi.swimlane = e.currentTarget.value || 'none';
      renderKanban();
    });

    document.getElementById('kanban-empty-cols-toggle')?.addEventListener('change', (e) => {
      boardUi.showEmptyCols = Boolean(e.currentTarget.checked);
      if (!boardUi.showEmptyCols) boardUi.expandedEmptyCols.clear();
      syncEmptyColsControls();
      renderKanban();
    });

    for (const pill of document.querySelectorAll('#kanban-prop-toggles [data-kb-prop]')) {
      pill.addEventListener('click', () => {
        const prop = pill.dataset.kbProp;
        if (!prop || !(prop in boardUi.props)) return;
        boardUi.props[prop] = !boardUi.props[prop];
        pill.classList.toggle('is-on', boardUi.props[prop]);
        pill.setAttribute('aria-pressed', String(boardUi.props[prop]));
        renderKanban();
      });
    }

    // Wire Base Plans 4-tab .area-views bar
    for (const btn of document.querySelectorAll('[data-plan-tab]')) {
      btn.addEventListener('click', () => {
        const next = btn.dataset.planTab;
        if (!next) return;
        planUi.tab = next;
        renderPlans();
      });
    }

    // Wire "+ New Plan" action button to native #plan-create-dialog (POST /v1/projects/{slug}/plans)
    document.getElementById('plans-new-btn')?.addEventListener('click', () => {
      openCreatePlanDialog();
    });

    document.getElementById('plan-create-title')?.addEventListener('input', (e) => {
      if (!planCreateUi.slugEdited) {
        const idInput = document.getElementById('plan-create-id');
        if (idInput) idInput.value = slugifyPlanTitle(e.currentTarget.value);
      }
      showPlanCreateError('');
    });

    document.getElementById('plan-create-id')?.addEventListener('input', (e) => {
      planCreateUi.slugEdited = String(e.currentTarget.value || '').trim().length > 0;
      showPlanCreateError('');
    });

    document.getElementById('plan-create-form')?.addEventListener('submit', (e) => {
      void handleCreatePlanSubmit(e);
    });

    document.getElementById('plan-create-cancel-btn')?.addEventListener('click', () => {
      const dialog = document.getElementById('plan-create-dialog');
      if (dialog?.open) {
        if (typeof dialog.close === 'function') dialog.close();
        else dialog.open = false;
      }
    });

    // Re-render dynamic localized strings immediately when EN/PL language toggles
    if (typeof MutationObserver === 'function' && document.documentElement) {
      const langObserver = new MutationObserver(() => {
        if (state.view === 'kanban') renderKanban();
        if (state.view === 'plans') renderPlans();
      });
      langObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
    }

    document.addEventListener('keydown', (e) => {
      if (state.view !== 'kanban') return;
      if (document.querySelector('dialog[open]')) return;
      const tag = document.activeElement?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (e.key === 'Escape' && boardUi.peekSpecKey) {
        boardUi.peekSpecKey = '';
        renderKanban();
      } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'b') {
        e.preventDefault();
        boardUi.layout = boardUi.layout === 'board' ? 'list' : 'board';
        syncLayoutButtons();
        renderKanban();
      } else if (!e.metaKey && !e.ctrlKey && !e.altKey && e.shiftKey && e.key.toLowerCase() === 'v') {
        const menu = document.getElementById('kanban-display-menu');
        if (menu) menu.open = !menu.open;
      } else if (e.key === ' ' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const focusedKey = document.activeElement?.dataset?.specKey;
        if (focusedKey) {
          e.preventDefault();
          boardUi.peekSpecKey = boardUi.peekSpecKey === focusedKey ? '' : focusedKey;
          renderKanban();
        }
      }
    });
  }

  return {
    bindBoardControls,
    renderKanban,
    renderPeekDrawer,
    renderSideQuests,
    renderPlans,
    selectPlan,
    revealSpecCard,
    openCreatePlanDialog,
    closePeek() {
      if (!boardUi.peekSpecKey) return;
      boardUi.peekSpecKey = '';
      renderKanban();
    },
  };
}

export const createKanbanPlansController = createKanbanPlansViews;
