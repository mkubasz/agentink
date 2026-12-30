/* Scout controller facade: orchestrates expedition state, PixiMap, Marimo
   sandbox lifecycle, API actions, and delegates UI sections to scout/*.js. */

import { ScoutPixiMap } from '/assets/scout-map.js';
import { createScoutMarimoWorkbench } from '/assets/scout-marimo.js';
import { createScoutPlanReportViews } from '/assets/scout/plan-report.js';
import { createScoutDialogs } from '/assets/scout/dialogs.js';
import { createScoutSidebarPanels } from '/assets/scout/sidebar-panels.js';
import { cleanAll } from '/assets/core/plain-text.js';
import { panelText } from '/assets/steward/i18n.js';

const SCOUT_TABS = new Set(['plan', 'report', 'sandbox', 'journal']);

const STATUS_LABELS = {
  planned: 'Planned',
  running: 'Running',
  paused: 'Paused',
  done: 'Completed',
  stopped: 'Stopped',
  failed: 'Failed',
};

const STATUS_LABELS_PL = {
  planned: 'Zaplanowana',
  running: 'W trakcie',
  paused: 'Wstrzymana',
  done: 'Zakończona',
  stopped: 'Zatrzymana',
  failed: 'Błąd',
};

function currentLang() {
  return document.documentElement.lang === 'pl' ? 'pl' : 'en';
}

function statusLabel(status) {
  const map = currentLang() === 'pl' ? STATUS_LABELS_PL : STATUS_LABELS;
  return map[status] || status;
}

const SCOUT_PLAN_COLLAPSED_KEY = 'agentink-scout-plan-collapsed';
const SCOUT_REPORT_COLLAPSED_KEY = 'agentink-scout-report-collapsed';

function loadBoolPref(key, fallback = false) {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return fallback;
    return raw === 'true';
  } catch {
    return fallback;
  }
}

function saveBoolPref(key, value) {
  try {
    window.localStorage.setItem(key, String(Boolean(value)));
  } catch {
    // Ignore storage quota / private mode errors.
  }
}

function fmtTime(iso) {
  if (!iso) return '';
  try {
    return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  } catch {
    return '';
  }
}

function statusPillClass(status) {
  switch (status) {
    case 'running':
      return 'pill-agent';
    case 'done':
      return 'pill-ok';
    case 'paused':
    case 'failed':
      return 'pill-danger';
    default:
      return 'pill-muted';
  }
}

export function createScoutController(deps) {
  const {
    apiFetch,
    el: rawEl,
    renderMarkdown,
    showBanner,
    getProjects,
    getHubStatus,
    copyText,
    openQuestionDialog,
    openTimeline,
    onOpenFile,
  } = deps;

  const el = (tag, attrs = {}, ...children) =>
    rawEl(
      tag,
      attrs,
      ...children.flat(Infinity).filter((c) => c !== '' && c !== null && c !== undefined && c !== false),
    );

  const scoutState = {
    activeTab: 'plan',
    equipment: [],
    expeditions: [],
    questions: [],
    activeId: '',
    activeDetail: null,
    activeSandbox: null,
    selectedWaypointId: '',
    openWaypoints: new Set(),
    planCollapsed: loadBoolPref(SCOUT_PLAN_COLLAPSED_KEY, false),
    reportCollapsed: loadBoolPref(SCOUT_REPORT_COLLAPSED_KEY, false),
    reportExpanded: false,
    editingPlan: false,
    editingReport: false,
    planDraft: [],
    planNoteDraft: '',
    pixiMap: null,
    initialized: false,
    langObserver: null,
  };

  let shown = { of: null, exp: null };

  function ensureJournalInMainCol() {
    const view = document.getElementById('view-scout');
    const mainCol = view?.querySelector('.scout-main-col');
    const journalPanel = document.getElementById('scout-journal-panel');
    if (mainCol && journalPanel && journalPanel.parentNode !== mainCol) {
      mainCol.append(journalPanel);
    }
  }

  function syncAreaViewTabs() {
    const nav = document.getElementById('scout-area-views');
    if (!nav) return;
    for (const btn of nav.querySelectorAll('[data-scout-tab]')) {
      const isActive = btn.dataset.scoutTab === scoutState.activeTab;
      btn.classList.toggle('is-active', isActive);
      btn.setAttribute('aria-pressed', String(isActive));
    }
  }

  function setActiveTab(tab) {
    if (!SCOUT_TABS.has(tab) || scoutState.activeTab === tab) return;
    scoutState.activeTab = tab;
    syncAreaViewTabs();
    render();
  }

  const marimoWorkbench = createScoutMarimoWorkbench({
    apiFetch,
    el,
    showBanner,
    copyText,
    getHubStatus,
    onOpenFile,
    onSandboxUpdated: (sb) => {
      scoutState.activeSandbox = sb;
    },
  });

  /** The expedition that is open, fit to be shown. Its editors take the words from
      activeDetail, which is as it was written. */
  function getActiveExpedition() {
    const detail = scoutState.activeDetail;
    if (detail && detail.id === scoutState.activeId) {
      if (shown.of !== detail) shown = { of: detail, exp: cleanAll(detail) };
      return shown.exp;
    }
    return scoutState.expeditions.find((e) => e.id === scoutState.activeId) || scoutState.expeditions[0] || null;
  }

  async function refreshData() {
    try {
      const [equipment, expeditions, questions] = await Promise.all([
        apiFetch('/v1/scout/equipment'),
        apiFetch('/v1/scout/expeditions'),
        apiFetch('/v1/inbox?status=all&area=scout').catch(() => []),
      ]);
      scoutState.equipment = Array.isArray(equipment) ? equipment : [];
      scoutState.expeditions = Array.isArray(expeditions) ? expeditions : [];
      scoutState.questions = Array.isArray(questions) ? questions : [];

      if (
        scoutState.expeditions.length > 0 &&
        (!scoutState.activeId || !scoutState.expeditions.some((e) => e.id === scoutState.activeId))
      ) {
        scoutState.activeId = scoutState.expeditions[0].id;
      }

      if (scoutState.activeId) {
        const [detail, sandbox] = await Promise.all([
          apiFetch(`/v1/scout/expeditions/${encodeURIComponent(scoutState.activeId)}`).catch(() => null),
          apiFetch(`/v1/scout/expeditions/${encodeURIComponent(scoutState.activeId)}/sandbox`).catch(() => null),
        ]);
        scoutState.activeDetail = detail;
        scoutState.activeSandbox = sandbox;
      } else {
        scoutState.activeDetail = null;
        scoutState.activeSandbox = null;
      }

      const active = getActiveExpedition();
      if (active?.waypoints?.length) {
        if (!active.waypoints.some((w) => w.id === scoutState.selectedWaypointId)) {
          const focusWp = active.waypoints.find((w) => w.status === 'active') || active.waypoints[0];
          scoutState.selectedWaypointId = focusWp.id;
          scoutState.openWaypoints.add(focusWp.id);
        }
      } else {
        scoutState.selectedWaypointId = '';
      }
    } catch {
      // Keep previous state on transient network hiccup.
    }
  }

  function updateNavBadge() {
    const badge = document.getElementById('nav-scout-count');
    if (!badge) return;
    const running = scoutState.expeditions.filter((e) => e.status === 'running').length;
    badge.textContent = String(running);
    badge.hidden = running === 0;
  }

  function ensurePixiMap() {
    const stage = document.getElementById('scout-pixi-stage');
    const panel = document.getElementById('view-scout');
    if (!stage || !panel || panel.hidden) return;
    if (!scoutState.pixiMap) {
      scoutState.pixiMap = new ScoutPixiMap(stage, {
        onSelectWaypoint: (wpId) => {
          scoutState.selectedWaypointId = wpId;
          scoutState.openWaypoints.add(wpId);
          if (scoutState.planCollapsed) {
            scoutState.planCollapsed = false;
            saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, false);
          }
          render();
        },
      });
    }
    void scoutState.pixiMap.ensureInit().then((ok) => {
      if (ok) {
        scoutState.pixiMap.setExpedition(getActiveExpedition(), scoutState.selectedWaypointId);
      }
    });
  }

  function refreshTheme() {
    scoutState.pixiMap?.refreshTheme();
  }

  function setVisible(visible) {
    const show = Boolean(visible);
    scoutState.pixiMap?.setPaused(!show);
    if (!show) {
      marimoWorkbench.pausePolling();
    } else if (scoutState.activeTab === 'sandbox' && !document.getElementById('view-scout')?.hidden) {
      renderSandboxPanel(getActiveExpedition());
    }
  }

  async function handleLaunchExpedition(id) {
    try {
      const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/launch`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      scoutState.activeDetail = updated;
      await refreshData();
      showBanner('Scout dispatched on expedition!');
      render();
    } catch (err) {
      showBanner(`Could not launch Scout: ${err.message}`, 'error');
    }
  }

  async function handleFocusExpedition(id) {
    try {
      const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/focus`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      showBanner(res.hint || 'Focused Scout pane in Rex.');
    } catch (err) {
      showBanner(`Focus in Rex failed: ${err.message}`, 'error');
    }
  }

  async function handleSendExpeditionInput(id, payload) {
    const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
    const body = isKey
      ? { key: payload.key.trim() }
      : { text: payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '') };
    try {
      await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/input`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      showBanner(isKey ? `Sent key (${body.key}) to Scout.` : 'Sent message to Scout.');
      return true;
    } catch (err) {
      showBanner(`Failed to send message: ${err.message}`, 'error');
      return false;
    }
  }

  async function handleStopExpedition(id) {
    try {
      const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/stop`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      scoutState.activeDetail = updated;
      await refreshData();
      showBanner('Scout expedition stopped.');
      render();
    } catch (err) {
      showBanner(`Stop failed: ${err.message}`, 'error');
    }
  }

  async function handleWaypointStatus(expId, wpId, status) {
    try {
      const updated = await apiFetch(
        `/v1/scout/expeditions/${encodeURIComponent(expId)}/waypoints/${encodeURIComponent(wpId)}`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ status, actor: 'owner' }),
        },
      );
      scoutState.activeDetail = updated;
      scoutState.selectedWaypointId = wpId;
      await refreshData();
      render();
    } catch (err) {
      showBanner(`Failed to update waypoint: ${err.message}`, 'error');
    }
  }

  const dialogs = createScoutDialogs({
    scoutState,
    el,
    apiFetch,
    showBanner,
    getProjects,
    getHubStatus,
    copyText,
    refreshData,
    render,
  });

  const planReportViews = createScoutPlanReportViews({
    scoutState,
    el,
    apiFetch,
    renderMarkdown,
    showBanner,
    getProjects,
    copyText,
    fmtTime,
    currentLang,
    panelText,
    saveBoolPref,
    SCOUT_PLAN_COLLAPSED_KEY,
    SCOUT_REPORT_COLLAPSED_KEY,
    refreshData,
    render,
    openNewExpeditionDialog: () => dialogs.openNewExpeditionDialog(),
    handleWaypointStatus,
  });

  const sidebarPanels = createScoutSidebarPanels({
    scoutState,
    el,
    apiFetch,
    renderMarkdown,
    showBanner,
    openQuestionDialog,
    STATUS_LABELS,
    statusLabel,
    statusPillClass,
    fmtTime,
    currentLang,
    panelText,
    saveBoolPref,
    SCOUT_PLAN_COLLAPSED_KEY,
    refreshData,
    render,
    openEquipmentDialog: () => dialogs.openEquipmentDialog(),
    openNewExpeditionDialog: () => dialogs.openNewExpeditionDialog(),
  });

  function renderMapToolbar(exp) {
    const bar = document.getElementById('scout-map-toolbar');
    if (!bar) return;

    const isPl = currentLang() === 'pl';
    const t = panelText(currentLang());

    if (!exp) {
      bar.replaceChildren(
        el('div', { class: 'scout-map-meta' }, [
          el(
            'span',
            { class: 'mono-meta' },
            isPl
              ? 'Brak ekspedycji badawczych. Kliknij „+ Nowa ekspedycja”, aby Scholar wyznaczył plan szlaku.'
              : 'No research expeditions yet. Click “+ New Expedition” so the Scholar can chart a plan.',
          ),
        ]),
      );
      return;
    }

    const doneCount = (exp.waypoints || []).filter((w) => w.status === 'done').length;
    const totalCount = (exp.waypoints || []).length;
    const pct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;

    const fill = el('div', { class: 'settlers-bar-fill' });
    Object.assign(fill.style, { width: `${pct}%` });

    const hub = getHubStatus();
    const canLiveLaunch = Boolean(hub?.agent_launch_enabled) && exp.runtime_mode !== 'api';

    const actions = [];
    if (exp.status === 'planned' || exp.status === 'stopped' || exp.status === 'paused') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            onClick: () => void handleLaunchExpedition(exp.id),
            title: canLiveLaunch
              ? (isPl ? 'Uruchom Scouta w Rex z wybranym wyposażeniem' : 'Launch Scout in Rex with selected equipment')
              : (isPl
                  ? 'Wymaga uruchomienia agentinkd z --enable-agent-launch (lub użyj Podglądu Brief / CLI)'
                  : 'Requires starting agentinkd with --enable-agent-launch (or use Brief / CLI Preview)'),
          },
          isPl ? 'Wyślij Scouta' : 'Dispatch Scout',
        ),
      );
    }
    if (exp.status === 'running') {
      actions.push(
        el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void handleFocusExpedition(exp.id) }, t.focusInRex),
        el('button', { type: 'button', class: 'btn btn-danger btn-xs', onClick: () => void handleStopExpedition(exp.id) }, t.stopMission),
      );
    }
    if (exp.status !== 'planned' && typeof openTimeline === 'function') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            title: isPl ? 'Co robił Scout: prompty, narzędzia z parametrami i wynikami' : 'What the Scout did: prompts, tools with inputs and results',
            onClick: () => openTimeline(exp.id, `${isPl ? 'Oś czasu' : 'Timeline'} — ${exp.topic}`, `${statusLabel(exp.status)} · ${exp.profile || 'agy'}`),
          },
          isPl ? 'Oś czasu' : 'Timeline',
        ),
      );
    }
    actions.push(
      el(
        'button',
        { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void dialogs.openPreviewDialog(exp.id) },
        isPl ? 'Brief / CLI' : 'Brief / CLI Preview',
      ),
    );

    bar.replaceChildren(
      el('div', { class: 'scout-map-meta' }, [
        el('strong', { class: 'scout-map-topic' }, exp.topic),
        el('span', { class: `pill ${statusPillClass(exp.status)}` }, statusLabel(exp.status)),
        el('span', { class: 'pill pill-muted' }, exp.runtime_mode === 'api' ? 'API (INK-7)' : `Rex · ${exp.profile || 'agy'}`),
        el('div', { class: 'scout-progress-inline' }, [
          el('div', { class: 'settlers-bar', 'aria-hidden': 'true' }, [fill]),
          el('span', { class: 'mono-meta' }, `${doneCount}/${totalCount} (${pct}%)`),
        ]),
      ]),
      el('div', { class: 'scout-map-actions' }, actions),
    );
  }

  function renderSandboxPanel(exp) {
    const host = document.getElementById('scout-sandbox-panel');
    if (!host) return;

    const isSandboxTab = scoutState.activeTab === 'sandbox';
    if (!isSandboxTab) {
      // Non-destructively hide the sandbox panel without removing or recreating
      // any mounted CodeMirror editor or Marimo iframe managed by scout-marimo.js.
      host.hidden = true;
      marimoWorkbench.pausePolling();
      return;
    }

    const isPl = currentLang() === 'pl';
    const t = panelText(currentLang());
    host.hidden = false;

    if (!exp) {
      marimoWorkbench.unmount();
      host.replaceChildren(
        el('div', { class: 'empty-state' }, [
          el('p', { class: 'empty-title' }, isPl ? 'Brak wybranej ekspedycji' : 'No expedition selected'),
          el(
            'p',
            { class: 'mono-meta' },
            isPl
              ? 'Utwórz ekspedycję badawczą, aby uruchomić izolowany sandbox Python 3.14 + Marimo w OpenShell.'
              : 'Create a research expedition to initialize an isolated Python 3.14 + Marimo OpenShell sandbox.',
          ),
          el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => dialogs.openNewExpeditionDialog() }, t.newExpedition),
        ]),
      );
      return;
    }

    const sb = scoutState.activeSandbox;
    const cfg = sb?.config || exp.sandbox || null;
    const isReady = cfg?.status === 'ready' || cfg?.status === 'running';
    const cmds = sb?.commands || null;

    const initSandbox = async () => {
      try {
        const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/sandbox/init`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ marimo_port: cfg?.marimo_port || 2718 }),
        });
        scoutState.activeSandbox = res;
        await refreshData();
        showBanner(
          isPl
            ? 'Przygotowano sandbox badawczy OpenShell + Python 3.14 + uv_build + Marimo.'
            : 'Prepared OpenShell + Python 3.14 + uv_build + Marimo research sandbox.',
        );
        render();
      } catch (err) {
        showBanner(`${isPl ? 'Błąd konfiguracji sandboxu' : 'Sandbox setup failed'}: ${err.message}`, 'error');
      }
    };

    if (isReady && cmds && sb) {
      marimoWorkbench.mount(host, exp, sb, { onRefreshTemplate: initSandbox });
      return;
    }

    marimoWorkbench.unmount();

    const runtimePills = sb
      ? [
          el(
            'span',
            { class: `pill ${sb.openshell_installed ? 'pill-ok' : 'pill-warn'}` },
            sb.openshell_installed ? 'openshell ✓' : (isPl ? 'openshell: brak w PATH' : 'openshell: not in PATH'),
          ),
          el(
            'span',
            { class: `pill ${sb.docker_installed ? 'pill-ok' : 'pill-muted'}` },
            sb.docker_installed ? 'docker ✓' : (isPl ? 'docker: brak' : 'docker: missing'),
          ),
          el(
            'span',
            { class: `pill ${sb.uv_installed ? 'pill-ok' : 'pill-muted'}` },
            sb.uv_installed ? 'uv ✓' : (isPl ? 'uv: brak' : 'uv: missing'),
          ),
        ]
      : [];

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, isPl ? 'Sandbox wdrożeniowy (OpenShell + Marimo)' : 'Implementation Sandbox (OpenShell + Marimo)'),
        el('span', { class: 'pill pill-muted' }, isPl ? 'Niezainicjalizowany' : 'Not initialized'),
        ...runtimePills,
      ]),
      el('div', { class: 'scout-wp-card-actions' }, [
        el(
          'button',
          { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void initSandbox() },
          isPl ? 'Inicjalizuj sandbox (Py 3.14 + Marimo)' : 'Initialize sandbox (Py 3.14 + Marimo)',
        ),
      ]),
    ]);

    host.replaceChildren(
      head,
      el(
        'p',
        { class: 'mono-meta' },
        isPl
          ? 'Wygeneruj izolowany obszar roboczy Python 3.14 (`uv` + `uv_build`) z interaktywnym notatnikiem Marimo (`notebooks/research_lab.py`), edytorem CodeMirror 6, plikiem `Dockerfile` i polityką NVIDIA OpenShell (`openshell-policy.yaml`).'
          : 'Generate an isolated Python 3.14 workspace (`uv` + `uv_build`) with an interactive Marimo notebook (`notebooks/research_lab.py`), CodeMirror 6 editor, `Dockerfile`, and NVIDIA OpenShell policy (`openshell-policy.yaml`).',
      ),
    );
  }

  function render() {
    updateNavBadge();
    const panel = document.getElementById('view-scout');
    if (!panel || panel.hidden) {
      marimoWorkbench.pausePolling();
      return;
    }

    ensureJournalInMainCol();
    syncAreaViewTabs();
    ensurePixiMap();
    const exp = getActiveExpedition();
    if (scoutState.pixiMap) {
      scoutState.pixiMap.setExpedition(exp, scoutState.selectedWaypointId);
    }

    sidebarPanels.renderTopSummary(exp);
    renderMapToolbar(exp);
    sidebarPanels.renderTrailChips(exp);
    sidebarPanels.renderScoutQuestions(exp);
    planReportViews.renderScholarPlan(exp);
    planReportViews.renderReportPanel(exp);
    renderSandboxPanel(exp);
    sidebarPanels.renderSidebarList(exp);
    sidebarPanels.renderLoadoutSummary(exp);
    sidebarPanels.renderJournal(exp);

    if (document.getElementById('scout-equipment-dialog')?.open) {
      dialogs.renderEquipmentDialogBody();
    }

    deps.onRendered?.();
  }

  function bindEvents() {
    if (scoutState.initialized) return;
    scoutState.initialized = true;
    dialogs.bindDialogEvents();
    ensureJournalInMainCol();

    const tabsNav = document.getElementById('scout-area-views');
    if (tabsNav) {
      const tabBtns = Array.from(tabsNav.querySelectorAll('[data-scout-tab]'));
      for (const btn of tabBtns) {
        btn.addEventListener('click', () => {
          const next = btn.dataset.scoutTab;
          if (next) setActiveTab(next);
        });
      }
      tabsNav.addEventListener('keydown', (e) => {
        const idx = tabBtns.indexOf(document.activeElement);
        if (idx < 0) return;
        let nextIdx = -1;
        if (e.key === 'ArrowRight') nextIdx = (idx + 1) % tabBtns.length;
        else if (e.key === 'ArrowLeft') nextIdx = (idx - 1 + tabBtns.length) % tabBtns.length;
        else if (e.key === 'Home') nextIdx = 0;
        else if (e.key === 'End') nextIdx = tabBtns.length - 1;
        if (nextIdx >= 0) {
          e.preventDefault();
          tabBtns[nextIdx].focus();
          const next = tabBtns[nextIdx].dataset.scoutTab;
          if (next) setActiveTab(next);
        }
      });
      syncAreaViewTabs();
    }

    if (typeof MutationObserver !== 'undefined' && !scoutState.langObserver) {
      scoutState.langObserver = new MutationObserver(() => {
        const exp = getActiveExpedition();
        sidebarPanels.renderTopSummary(exp);
        const panel = document.getElementById('view-scout');
        if (panel && !panel.hidden) {
          render();
        }
      });
      scoutState.langObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
    }
  }

  async function selectExpeditionById(id) {
    if (!id) return;
    scoutState.activeId = id;
    scoutState.openWaypoints.clear();
    scoutState.editingPlan = false;
    scoutState.editingReport = false;
    try {
      const [detail, sandbox] = await Promise.all([
        apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}`).catch(() => null),
        apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/sandbox`).catch(() => null),
      ]);
      scoutState.activeDetail = detail;
      scoutState.activeSandbox = sandbox;
      const waypoints = detail?.waypoints || [];
      if (waypoints.length > 0) {
        const focusWp = waypoints.find((w) => w.status === 'active') || waypoints[0];
        scoutState.selectedWaypointId = focusWp.id;
        scoutState.openWaypoints.add(focusWp.id);
      } else {
        scoutState.selectedWaypointId = '';
      }
    } catch {
      // Keep fallback summary from expeditions list.
    }
    render();
  }

  return {
    bindEvents,
    refreshData,
    render,
    updateNavBadge,
    setVisible,
    refreshTheme,
    setActiveTab,
    getExpeditions: () => scoutState.expeditions,
    selectExpedition: selectExpeditionById,
    focusExpedition: handleFocusExpedition,
    stopExpedition: handleStopExpedition,
    sendExpeditionInput: handleSendExpeditionInput,
    openNewDialog: (preset) => dialogs.openNewExpeditionDialog(preset),
  };
}
