/* Scout controller facade: orchestrates expedition state, PixiMap, Marimo
   sandbox lifecycle, API actions, and delegates UI sections to scout/*.js. */

import { ScoutPixiMap } from '/assets/scout-map.js';
import { createScoutMarimoWorkbench } from '/assets/scout-marimo.js';
import { createScoutPlanReportViews } from '/assets/scout/plan-report.js';
import { createScoutDialogs } from '/assets/scout/dialogs.js';
import { createScoutSidebarPanels } from '/assets/scout/sidebar-panels.js';

const STATUS_LABELS = {
  planned: 'Planned',
  running: 'Running',
  paused: 'Paused',
  done: 'Completed',
  stopped: 'Stopped',
  failed: 'Failed',
};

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
  };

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

  function getActiveExpedition() {
    if (scoutState.activeDetail && scoutState.activeDetail.id === scoutState.activeId) {
      return scoutState.activeDetail;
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
    statusPillClass,
    fmtTime,
    refreshData,
    render,
    openEquipmentDialog: () => dialogs.openEquipmentDialog(),
  });

  function renderMapToolbar(exp) {
    const bar = document.getElementById('scout-map-toolbar');
    if (!bar) return;

    if (!exp) {
      bar.replaceChildren(
        el('div', { class: 'scout-map-meta' }, [
          el('span', { class: 'mono-meta' }, 'No research expeditions yet. Click “New Expedition” so the Scholar can chart a plan.'),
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
              ? 'Launch Scout in Rex with selected equipment'
              : 'Requires starting inkd with --enable-agent-launch (or use Brief / CLI Preview)',
          },
          'Dispatch Scout',
        ),
      );
    }
    if (exp.status === 'running') {
      actions.push(
        el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void handleFocusExpedition(exp.id) }, 'Focus in Rex'),
        el('button', { type: 'button', class: 'btn btn-danger btn-xs', onClick: () => void handleStopExpedition(exp.id) }, 'Stop'),
      );
    }
    if (exp.status !== 'planned' && typeof openTimeline === 'function') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            title: 'What the Scout did: prompts, tools with inputs and results',
            onClick: () => openTimeline(exp.id, `Timeline — ${exp.topic}`, `${STATUS_LABELS[exp.status] || exp.status} · ${exp.profile || 'agy'}`),
          },
          'Timeline',
        ),
      );
    }
    actions.push(
      el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void dialogs.openPreviewDialog(exp.id) }, 'Brief / CLI Preview'),
    );

    bar.replaceChildren(
      el('div', { class: 'scout-map-meta' }, [
        el('strong', { class: 'scout-map-topic' }, exp.topic),
        el('span', { class: `pill ${statusPillClass(exp.status)}` }, STATUS_LABELS[exp.status] || exp.status),
        el('span', { class: 'pill pill-muted' }, exp.runtime_mode === 'api' ? 'API (INK-7)' : `Rex · ${exp.profile || 'agy'}`),
        el('div', { class: 'scout-progress-inline' }, [
          el('div', { class: 'settlers-bar', 'aria-hidden': 'true' }, [fill]),
          el('span', { class: 'mono-meta' }, `${doneCount}/${totalCount} waypoints`),
        ]),
      ]),
      el('div', { class: 'scout-map-actions' }, actions),
    );
  }

  function renderSandboxPanel(exp) {
    const host = document.getElementById('scout-sandbox-panel');
    if (!host) return;

    if (!exp) {
      marimoWorkbench.unmount();
      host.hidden = true;
      host.replaceChildren();
      return;
    }

    host.hidden = false;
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
        showBanner('Prepared OpenShell + Python 3.14 + uv_build + Marimo research sandbox.');
        render();
      } catch (err) {
        showBanner(`Sandbox setup failed: ${err.message}`, 'error');
      }
    };

    if (isReady && cmds && sb) {
      marimoWorkbench.mount(host, exp, sb, { onRefreshTemplate: initSandbox });
      return;
    }

    marimoWorkbench.unmount();

    const runtimePills = sb
      ? [
          el('span', { class: `pill ${sb.openshell_installed ? 'pill-ok' : 'pill-warn'}` }, sb.openshell_installed ? 'openshell ✓' : 'openshell: not in PATH'),
          el('span', { class: `pill ${sb.docker_installed ? 'pill-ok' : 'pill-muted'}` }, sb.docker_installed ? 'docker ✓' : 'docker: missing'),
          el('span', { class: `pill ${sb.uv_installed ? 'pill-ok' : 'pill-muted'}` }, sb.uv_installed ? 'uv ✓' : 'uv: missing'),
        ]
      : [];

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Implementation Sandbox (OpenShell + Marimo)'),
        el('span', { class: 'pill pill-muted' }, 'Not initialized'),
        ...runtimePills,
      ]),
      el('div', { class: 'scout-wp-card-actions' }, [
        el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void initSandbox() }, 'Initialize sandbox (Py 3.14 + Marimo)'),
      ]),
    ]);

    host.replaceChildren(
      head,
      el(
        'p',
        { class: 'mono-meta' },
        'Generate an isolated Python 3.14 workspace (`uv` + `uv_build`) with an interactive Marimo notebook (`notebooks/research_lab.py`), CodeMirror 6 editor, `Dockerfile`, and NVIDIA OpenShell policy (`openshell-policy.yaml`).',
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
  }

  function bindEvents() {
    if (scoutState.initialized) return;
    scoutState.initialized = true;
    dialogs.bindDialogEvents();
  }

  async function selectExpeditionById(id) {
    if (!id) return;
    scoutState.activeId = id;
    try {
      const [detail, sandbox] = await Promise.all([
        apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}`).catch(() => null),
        apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/sandbox`).catch(() => null),
      ]);
      scoutState.activeDetail = detail;
      scoutState.activeSandbox = sandbox;
    } catch {
      // Keep fallback summary from expeditions list.
    }
    render();
  }

  return {
    bindEvents,
    refreshData,
    render,
    refreshTheme,
    getExpeditions: () => scoutState.expeditions,
    selectExpedition: selectExpeditionById,
    focusExpedition: handleFocusExpedition,
    stopExpedition: handleStopExpedition,
    sendExpeditionInput: handleSendExpeditionInput,
    openNewDialog: () => dialogs.openNewExpeditionDialog(),
  };
}
