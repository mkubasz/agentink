/* Dedicated Missions view: unified live tracker for standalone agents,
   project missions, and Scout expeditions, with an inline INK-8 live
   activity timeline. */

import { setChildren } from '/assets/core/dom.js';
import { line } from '/assets/core/plain-text.js';
import { attachComposerEnhancements } from '/assets/attachments.js';
import { renderMarkdown } from '/assets/markdown.js';
import { missionHostView, renderHostsPanel, renderMissionHost } from '/assets/hosts.js';
import { canFinish, canFocus, canStop, changesKey, formatLocalClock, parseNotBeforeInput, waitText, waitView } from '/assets/app/mission-waiting.js';
import { folderText, keptView, lacksDirectory, leavesDirectory, worktreeText } from '/assets/app/mission-worktree.js';
import { isTerminalStatus } from '/assets/app/zen-state.js';
import { changesTabLabel, createMissionChanges } from '/assets/mission-changes.js';
import { bindImeSafeEnterSubmit, createTimelineView, permissionQuickActions } from '/assets/mission-timeline.js';
import { panelText } from '/assets/steward/i18n.js';

const SVG_NS = 'http://www.w3.org/2000/svg';

function buildPopoutIcon() {
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '0 0 16 16');
  svg.setAttribute('width', '14');
  svg.setAttribute('height', '14');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '1.6');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('class', 'ui-icon');
  const box = document.createElementNS(SVG_NS, 'path');
  box.setAttribute('d', 'M6.5 3H3.5A1.5 1.5 0 0 0 2 4.5v8A1.5 1.5 0 0 0 3.5 14h8a1.5 1.5 0 0 0 1.5-1.5V9.5');
  const arrow = document.createElementNS(SVG_NS, 'path');
  arrow.setAttribute('d', 'M9.5 2H14v4.5M14 2L7.5 8.5');
  svg.append(box, arrow);
  return svg;
}

function fmtDateTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function fmtShortTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

/* Today needs only the clock; an older run needs its date to be unambiguous. */
function fmtRunTime(iso) {
  if (!iso) return '';
  return new Date(iso).toDateString() === new Date().toDateString() ? fmtShortTime(iso) : fmtDateTime(iso);
}

function summarizePrompt(text, fallback) {
  const clean = String(text ?? '').replace(/\s+/g, ' ').trim();
  if (!clean) return fallback;
  return clean.length > 96 ? `${clean.slice(0, 95)}…` : clean;
}

function missionActivityText(ms) {
  switch (ms.activity_state) {
    case 'working':
      return ms.activity_tool ? `working: ${ms.activity_tool}` : 'working';
    case 'awaiting_permission':
      if (ms.activity_tool === 'ask_question' || ms.activity_tool === 'AskUserQuestion') {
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

function runStatusPillClass(run) {
  if (run.needs_permission) return 'pill-danger';
  if (run.is_waiting) return 'pill-warn';
  if (run.is_active) return 'pill-agent';
  if (run.status === 'finished' || run.status === 'done') return 'pill-ok';
  if (run.status === 'failed' || run.status === 'paused') return 'pill-danger';
  return 'pill-muted';
}

const RUNS_COLLAPSED_KEY = 'agentink-runs-collapsed:v1';
const DETAILS_OPEN_KEY = 'agentink-mission-details-open:v1';

function normalizeDslType(rawVal) {
  const v = String(rawVal ?? '').toLowerCase();
  if (/^(decis|decyz|question|q$|pyt)/.test(v)) return 'decision';
  if (/^(tool|narz)/.test(v)) return 'tool';
  if (/^(chat|msg|rozm|wiad)/.test(v)) return 'chat';
  if (/^(prompt|brief)/.test(v)) return 'prompt';
  if (/^(err|blad|błąd)/.test(v)) return 'error';
  return '';
}

function normalizeDslStatus(rawVal) {
  const v = String(rawVal ?? '').toLowerCase();
  if (/^(open|pending|otwart|wait|czek)/.test(v)) return 'open';
  if (/^(answ|confirm|done|gotow|rozstrz)/.test(v)) return 'answered';
  return '';
}

/* Parse lightweight Mission Search DSL: e.g. `type:decision status:open tool:Bash auth` */
export function parseMissionSearchDSL(raw) {
  const tokens = String(raw ?? '').trim().split(/\s+/).filter(Boolean);
  const out = {
    types: [],
    statuses: [],
    tools: [],
    actors: [],
    specs: [],
    terms: [],
    invalidTokens: [],
    hasQuery: tokens.length > 0,
  };
  for (const tok of tokens) {
    const m = /^([a-zA-Z]{1,16}):(.*)$/.exec(tok);
    if (m && !tok.includes('//')) {
      const k = m[1].toLowerCase();
      const v = m[2].toLowerCase();
      if (!v) {
        out.invalidTokens.push(tok);
        continue;
      }
      if (k === 'type' || k === 't' || k === 'is' || k === 'kind') {
        const nt = normalizeDslType(v);
        if (nt) out.types.push(nt);
        else out.invalidTokens.push(tok);
        continue;
      }
      if (k === 'status' || k === 'state' || k === 's') {
        const ns = normalizeDslStatus(v);
        if (ns) out.statuses.push(ns);
        else out.invalidTokens.push(tok);
        continue;
      }
      if (k === 'tool') {
        out.tools.push(v);
        continue;
      }
      if (k === 'actor' || k === 'by' || k === 'a') {
        out.actors.push(v);
        continue;
      }
      if (k === 'spec') {
        out.specs.push(v);
        continue;
      }
      out.invalidTokens.push(tok);
      continue;
    }
    out.terms.push(tok);
  }
  out.hasDecisionFilter = out.types.some((t) => t === 'decision') || out.statuses.length > 0;
  out.wantsPrompt = out.types.includes('prompt');
  out.textQuery = [...out.tools, ...out.actors, ...out.specs, ...out.terms].join(' ').trim();
  return out;
}

export function createMissionsController(deps) {
  const {
    el,
    showBanner,
    getMissions,
    getExpeditions,
    getProjects,
    getProjectFilter,
    getPendingInbox,
    getHubStatus,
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
    focusExpedition,
    stopExpedition,
    sendExpeditionInput,
    openInScout,
    openSpecDialog,
    openQuestionDialog,
    openMissionDialog,
    openNewScoutDialog,
    openTimelineModal,
    openBusinessReport,
    openKnowledgeGraph,
    onOpenFile,
    onOpenCode,
    retryQuestionDelivery,
    askStewardAboutDecision,
    getHosts = () => [],
    onBranchAction,
    onDismissAttention,
  } = deps;

  /* ADR 0022: a mission on a registered machine names it; its reach comes
     from GET /v1/hosts and never changes the mission's own status. */
  const hostOf = (name) => (name ? (getHosts() ?? []).find((h) => h.name === name) ?? null : null);

  const loadFlag = (key) => {
    try {
      return localStorage.getItem(key) === '1';
    } catch {
      return false;
    }
  };

  const saveFlag = (key, on) => {
    try {
      localStorage.setItem(key, on ? '1' : '0');
    } catch {
      // Ignore storage errors.
    }
  };

  const scheduleDrafts = new Map();

  const ui = {
    kindFilter: 'all',
    statusFilter: 'active',
    profileFilter: '',
    search: '',
    logQuery: '',
    logKind: 'all',
    selectedId: '',
    pinnedSelectedId: '',
    chatBoundId: '',
    visible: false,
    promptOpenFor: '',
    decisionsOpenFor: '',
    finishedSubOpenFor: '',
    finishedShellOpenFor: '',
    dslOpen: false,
    detailsOpen: loadFlag(DETAILS_OPEN_KEY),
    moreOpenFor: '',
    runsCollapsed: loadFlag(RUNS_COLLAPSED_KEY),
    stopConfirmId: '',
    stopConfirmTimer: null,
    missionTab: 'activity',
    changesFor: '',
  };

  function clearStopConfirm() {
    if (ui.stopConfirmTimer) {
      clearTimeout(ui.stopConfirmTimer);
      ui.stopConfirmTimer = null;
    }
    ui.stopConfirmId = '';
  }

  function currentText() {
    return panelText(document.documentElement.lang);
  }

  function isPolish() {
    return document.documentElement.lang === 'pl';
  }

  const drafts = new Map();
  const sendingIds = new Set();
  const retryingDeliveryIds = new Set();
  const resumeCache = new Map();
  let resumeFetchSeq = 0;
  let logSearchTimer = null;
  let currentRun = null;

  let timeline = null;
  let chatAttachments = null;
  let changes = null;
  const changeCounts = new Map();
  const removing = new Set(); // missions whose directory the hub is removing
  const kept = new Map(); // by mission: what kept its directory, until it is asked again

  function ensureTimeline() {
    if (timeline) return timeline;
    timeline = createTimelineView({
      el,
      showBanner,
      listEl: document.getElementById('mtl-list'),
      stateEl: document.getElementById('mtl-state'),
      liveEl: document.getElementById('mtl-live'),
      matchCountEl: document.getElementById('mtl-match-count'),
      onOpenFile,
      onOpenCode,
      onOpenDiff: ({ path, line }) => setMissionTab('changes', { path, line }),
    });
    return timeline;
  }

  /* INK-13: the mission card's Activity | Changes tabs. */
  function ensureChanges() {
    if (changes) return changes;
    const paneEl = document.getElementById('mission-changes-pane');
    if (!paneEl) return null;
    changes = createMissionChanges({
      el,
      paneEl,
      onOpenFile,
      onCount: setChangesCount,
      isLive: (id) => currentRun?.id !== id || !isTerminalStatus(currentRun.status),
    });
    return changes;
  }

  function setChangesCount(id, data) {
    changeCounts.set(id, { at: Date.now(), label: changesTabLabel(data) });
    const countEl = document.getElementById('mission-tab-changes-count');
    if (countEl && currentRun?.id === id) countEl.textContent = changeCounts.get(id).label;
  }

  function refreshChangesCount(run) {
    const countEl = document.getElementById('mission-tab-changes-count');
    const cached = changeCounts.get(run.id);
    if (countEl) countEl.textContent = cached?.label ?? '';
    if (cached && Date.now() - cached.at < 30_000) return;
    changeCounts.set(run.id, { at: Date.now(), label: cached?.label ?? '' });
    const ctl = ensureChanges();
    if (ctl) void ctl.count(run.id).then((data) => setChangesCount(run.id, data));
  }

  function syncMissionTabs(run, land = null) {
    const cardEl = document.getElementById('missions-detail-card');
    const tabsEl = document.getElementById('mission-view-tabs');
    const activityPane = document.getElementById('mission-activity-pane');
    const changesPane = document.getElementById('mission-changes-pane');
    const resumePanel = document.getElementById('missions-resume-panel');
    const isMission = run?.kind === 'mission';
    const tab = isMission ? ui.missionTab : 'activity';
    if (tabsEl) tabsEl.hidden = !isMission;
    if (cardEl) cardEl.classList.toggle('is-tab-activity', tab === 'activity');
    for (const btn of document.querySelectorAll('[data-mission-tab]')) {
      const on = btn.dataset.missionTab === tab;
      btn.classList.toggle('is-active', on);
      btn.setAttribute('aria-selected', String(on));
      btn.tabIndex = on ? 0 : -1;
    }
    if (activityPane) activityPane.hidden = tab !== 'activity';
    const toolsEl = document.getElementById('mission-activity-tools');
    if (toolsEl) toolsEl.hidden = tab !== 'activity';
    if (changesPane) changesPane.hidden = tab !== 'changes';
    if (resumePanel) resumePanel.hidden = !isMission || tab !== 'resume';
    if (isMission) refreshChangesCount(run);
    if (tab === 'changes' && ui.visible) {
      const shown = changesKey(run.raw);
      if (ui.changesFor !== shown || land) {
        ui.changesFor = shown;
        void ensureChanges()?.show(run.id, land ?? {});
      }
      return;
    }
    if (changes?.isVisible()) changes.hide();
    ui.changesFor = '';
  }

  function setMissionTab(tab, land = null) {
    if (currentRun?.kind !== 'mission') return;
    ui.missionTab = tab === 'changes' ? 'changes' : tab === 'resume' ? 'resume' : 'activity';
    if (currentRun) syncMissionTabs(currentRun, ui.missionTab === 'changes' ? land ?? {} : null);
    if (ui.missionTab === 'changes') document.getElementById('mission-changes-pane')?.focus?.({ preventScroll: true });
    if (ui.missionTab === 'resume') document.getElementById('missions-resume-panel')?.focus?.({ preventScroll: true });
  }

  function projectNameFor(slug) {
    if (!slug) return 'Global';
    const found = (getProjects() ?? []).find((p) => p.slug === slug);
    return found ? found.name : slug;
  }

  function normalizeMission(m) {
    const active = isActiveMission(m);
    const waiting = isWaitingMission(m);
    const needsPerm = active && m.activity_state === 'awaiting_permission';
    const activityText = missionActivityText(m);
    const subagents = Array.isArray(m.subagents) ? m.subagents : [];
    const subagentCount = Number.isFinite(m.subagent_count) ? m.subagent_count : subagents.length;
    const hasSubagents = Boolean(m.has_subagents) || subagentCount > 0;
    const finishedSubagents = Array.isArray(m.finished_subagents) ? m.finished_subagents : [];
    const finishedSubagentCount = Number.isFinite(m.finished_subagent_count) ? m.finished_subagent_count : finishedSubagents.length;
    const shells = Array.isArray(m.shells) ? m.shells : [];
    const shellCount = Number.isFinite(m.shell_count) ? m.shell_count : shells.length;
    const hasShells = Boolean(m.has_shells) || shellCount > 0;
    const finishedShells = Array.isArray(m.finished_shells) ? m.finished_shells : [];
    const finishedShellCount = Number.isFinite(m.finished_shell_count) ? m.finished_shell_count : finishedShells.length;
    return {
      kind: 'mission',
      id: m.mission_id,
      title: summarizePrompt(m.prompt, m.spec_id ? `${m.spec_id} mission` : `${m.profile || 'agent'} mission`),
      prompt: m.prompt || '',
      project: m.project || '',
      cwd: m.cwd || '',
      profile: m.profile || 'agent',
      model: m.model || '',
      effort: m.effort || '',
      workflow: m.workflow || 'Single Mission',
      spec_id: m.spec_id || '',
      status: m.status || 'unknown',
      activity_state: m.activity_state || '',
      activity_tool: m.activity_tool || '',
      activity_detail: m.activity_detail || '',
      wait_keys: Array.isArray(m.wait_keys) ? m.wait_keys : [],
      pending_permissions: Array.isArray(m.pending_permissions) ? m.pending_permissions : [],
      activity_label: activityText,
      has_subagents: active && hasSubagents,
      subagent_count: active ? subagentCount : 0,
      subagents: active ? subagents : [],
      finished_subagent_count: active ? finishedSubagentCount : 0,
      finished_subagents: active ? finishedSubagents : [],
      has_shells: active && hasShells,
      shell_count: active ? shellCount : 0,
      shells: active ? shells : [],
      finished_shell_count: active ? finishedShellCount : 0,
      finished_shells: active ? finishedShells : [],
      created_at: m.created_at || '',
      updated_at: m.updated_at || m.created_at || '',
      finished_at: m.finished_at || '',
      exit_code: m.exit_code,
      reason: m.reason || '',
      wait: waitView(m, getMissions(), undefined, Boolean(getHubStatus()?.agent_launch_enabled)),
      is_active: active,
      is_waiting: waiting || needsPerm,
      needs_permission: needsPerm,
      agent_session_id: m.agent_session_id || '',
      host: m.host || '',
      remote_dir: m.remote_dir || '',
      worktree: m.worktree ?? null,
      can_remove_worktree: leavesDirectory(m) && !m.end_unconfirmed,
      // A machine's window is not on this Mac, and a reopen would launch here.
      can_focus: canFocus(m, getHubStatus()?.agent_launch_enabled),
      can_finish: canFinish(m, getHubStatus()?.agent_launch_enabled),
      can_send: m.status === 'running' && Boolean(getHubStatus()?.agent_launch_enabled) && m.runtime_kind !== 'external',
      can_stop: canStop(m, getHubStatus()?.agent_launch_enabled),
      can_reopen: !active && Boolean(getHubStatus()?.agent_launch_enabled) && !m.host && !m.end_unconfirmed && !lacksDirectory(m),
      has_timeline: true,
      raw: m,
    };
  }

  function normalizeExpedition(exp) {
    const active = exp.status === 'running';
    const hasTimeline = Boolean(exp.mission_id) || exp.status !== 'planned';
    const doneWps = (exp.waypoints ?? []).filter((w) => w.status === 'done').length;
    const totalWps = (exp.waypoints ?? []).length;
    const wpSummary = totalWps > 0 ? `${doneWps}/${totalWps} waypoints` : '';
    return {
      kind: 'scout',
      id: exp.id,
      title: exp.topic || `Scout ${exp.id}`,
      prompt: exp.objective || '',
      project: exp.project || '',
      cwd: '',
      profile: exp.profile || 'agy',
      model: exp.model || '',
      effort: exp.effort || '',
      workflow: 'Scout Expedition',
      spec_id: '',
      status: exp.status || 'planned',
      activity_state: '',
      activity_tool: '',
      activity_label: wpSummary,
      has_subagents: false,
      subagent_count: 0,
      subagents: [],
      has_shells: false,
      shell_count: 0,
      shells: [],
      created_at: exp.created_at || '',
      updated_at: exp.updated_at || exp.created_at || '',
      finished_at: '',
      exit_code: null,
      reason: '',
      is_active: active,
      is_waiting: false,
      needs_permission: false,
      can_focus: active && Boolean(getHubStatus()?.agent_launch_enabled),
      can_send: active && Boolean(getHubStatus()?.agent_launch_enabled),
      can_stop: active && Boolean(getHubStatus()?.agent_launch_enabled),
      has_timeline: hasTimeline,
      raw: exp,
    };
  }

  function buildAllRuns() {
    const missions = (getMissions() ?? []).map(normalizeMission);
    const scouts = (getExpeditions() ?? []).map(normalizeExpedition);
    const all = [...missions, ...scouts];

    all.sort((a, b) => {
      const rank = (r) => (r.needs_permission ? 0 : r.is_waiting ? 1 : r.is_active ? 2 : 3);
      const rd = rank(a) - rank(b);
      if (rd !== 0) return rd;
      const ta = Date.parse(a.updated_at || a.created_at) || 0;
      const tb = Date.parse(b.updated_at || b.created_at) || 0;
      if (ta !== tb) return tb - ta;
      return String(b.id).localeCompare(String(a.id));
    });

    return all;
  }

  function scopeRunsByProject(all) {
    const projFilter = getProjectFilter();
    if (!projFilter) return all;
    return all.filter((r) => r.project === projFilter);
  }

  function filterRuns(scoped) {
    const q = ui.search.trim().toLowerCase();
    const tokens = q ? q.split(/\s+/).filter(Boolean) : [];

    return scoped.filter((r) => {
      if (ui.kindFilter !== 'all' && r.kind !== ui.kindFilter) return false;
      if (ui.profileFilter && String(r.profile || '').toLowerCase() !== ui.profileFilter.toLowerCase()) return false;
      if (ui.statusFilter === 'active' && !r.is_active) return false;
      if (ui.statusFilter === 'waiting' && !r.is_waiting) return false;
      if (ui.statusFilter === 'ended' && r.is_active) return false;
      if (tokens.length > 0) {
        const subHay = (r.subagents ?? []).map((s) => `${s.role || ''} ${s.agent_type || ''} ${s.id || ''}`).join(' ');
        const shellHay = (r.shells ?? []).map((s) => `${s.name || ''} ${s.command || ''} ${s.pid || ''}`).join(' ');
        const hay = [
          r.title, r.prompt, r.id, r.project || 'global', r.cwd, r.profile, r.model, r.workflow, r.spec_id,
          r.status, r.activity_label, r.activity_detail,
          r.has_subagents ? 'subagent subagents' : '',
          r.has_shells ? 'shell shells' : '',
          subHay,
          shellHay,
        ]
          .join(' ')
          .toLowerCase();
        for (const tok of tokens) {
          if (tok.startsWith('profile:') && tok.length > 8) {
            if (String(r.profile || '').toLowerCase() !== tok.slice(8)) return false;
          } else if (tok.startsWith('spec:') && tok.length > 5) {
            if (!String(r.spec_id || '').toLowerCase().includes(tok.slice(5))) return false;
          } else if (tok.startsWith('status:') && tok.length > 7) {
            const sv = tok.slice(7);
            if (sv === 'waiting' && !r.is_waiting) return false;
            if (sv === 'active' && !r.is_active) return false;
            if (sv === 'ended' && r.is_active) return false;
          } else if (tok.startsWith('has:') && tok.length > 4) {
            const hv = tok.slice(4);
            if ((hv === 'subagent' || hv === 'subagents') && !r.has_subagents) return false;
            if ((hv === 'shell' || hv === 'shells') && !r.has_shells) return false;
          } else if (!hay.includes(tok)) {
            return false;
          }
        }
      }
      return true;
    });
  }

  function renderNavBadge(all) {
    const badge = document.getElementById('nav-missions-count');
    if (!badge) return;
    const activeCount = all.filter((r) => r.is_active).length;
    const hasPerm = all.some((r) => r.needs_permission);
    badge.textContent = String(activeCount);
    badge.hidden = activeCount === 0;
    badge.classList.toggle('has-critical', hasPerm);
  }

  function syncStatusTabs(activeVal) {
    const buttons = new Set([
      ...document.querySelectorAll('[data-m-status]'),
      ...document.querySelectorAll('[data-missions-status]'),
    ]);
    for (const btn of buttons) {
      const val = btn.dataset.mStatus || btn.dataset.missionsStatus || '';
      const active = val === activeVal;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
      btn.setAttribute('aria-selected', String(active));
    }
  }

  function renderStatusTabCounters(scoped) {
    const activeCount = scoped.filter((r) => r.is_active).length;
    const waitingCount = scoped.filter((r) => r.is_waiting).length;
    const endedCount = scoped.filter((r) => !r.is_active).length;

    const setCnt = (id, count) => {
      const node = document.getElementById(id);
      if (node) node.textContent = String(count);
    };
    setCnt('missions-cnt-active', activeCount);
    setCnt('missions-cnt-waiting', waitingCount);
    setCnt('missions-cnt-all', scoped.length);
    setCnt('missions-cnt-ended', endedCount);
    syncStatusTabs(ui.statusFilter);
  }

  function renderHeaderStats(scoped) {
    const statsEl = document.getElementById('missions-header-stats');
    if (!statsEl) return;
    const t = currentText();
    const pl = isPolish();
    const active = scoped.filter((r) => r.is_active).length;
    const waiting = scoped.filter((r) => r.is_waiting).length;
    const missionsCount = scoped.filter((r) => r.kind === 'mission').length;
    const scoutsCount = scoped.filter((r) => r.kind === 'scout').length;
    const totalSubagents = scoped.reduce((sum, r) => sum + (r.is_active ? (r.subagent_count || 0) : 0), 0);
    const totalShells = scoped.reduce((sum, r) => sum + (r.is_active ? (r.shell_count || 0) : 0), 0);

    setChildren(
      statsEl,
      el('span', { class: `pill ${active > 0 ? 'pill-agent' : 'pill-muted'}` }, pl ? `${active} aktywne` : `${active} active`),
      waiting > 0 ? el('span', { class: 'pill pill-warn' }, pl ? `${waiting} czeka` : `${waiting} waiting`) : null,
      totalSubagents > 0 ? el('span', { class: 'pill pill-subagent' }, t.subagentsPill(totalSubagents)) : null,
      totalShells > 0 ? el('span', { class: 'pill pill-shell' }, t.shellsPill(totalShells)) : null,
      el('span', { class: 'pill pill-muted' }, pl ? `${missionsCount} misje` : `${missionsCount} missions`),
      scoutsCount > 0 ? el('span', { class: 'pill pill-muted' }, `${scoutsCount} scout`) : null,
    );
  }

  function renderFeedItem(run) {
    const selected = run.id === ui.selectedId;
    const statusText = (!run.is_active && run.wait?.short) || run.activity_label || run.wait?.short || run.status;
    const t = currentText();
    const hasRuntimeBadges = run.is_active && (run.has_subagents || run.has_shells);
    const shellFeedText = run.shell_count === 1 && run.shells[0]?.name
      ? `${t.shellsPill(1)} · ${run.shells[0].name}`
      : t.shellsPill(run.shell_count);
    return el(
      'li',
      { class: 'missions-feed-li' },
      el(
        'button',
        {
          type: 'button',
          class: `mission-feed-item is-${run.kind} is-${run.status}${selected ? ' is-selected' : ''}${run.is_waiting ? ' is-waiting' : ''}`,
          'aria-current': selected ? 'true' : undefined,
          dataset: { runId: run.id },
          onClick: () => {
            const changed = ui.selectedId !== run.id;
            ui.selectedId = run.id;
            ui.pinnedSelectedId = '';
            if (changed) {
              clearStopConfirm();
              resetLogSearch();
              resumeCache.delete(run.id);
            }
            render();
            document.getElementById('missions-detail-card')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
          },
        },
        el(
          'div',
          { class: 'mission-feed-top' },
          el('span', { class: `pill ${run.kind === 'scout' ? 'pill-rec' : 'pill-muted'}` }, run.kind === 'scout' ? 'Scout' : 'Mission'),
          el('span', { class: `pill ${runStatusPillClass(run)}` }, statusText),
          el('span', { class: 'mono-meta mission-feed-time' }, fmtShortTime(run.updated_at || run.created_at)),
        ),
        el('div', { class: 'mission-feed-title' }, run.title),
        el(
          'div',
          { class: 'mission-feed-meta mono-meta' },
          el('span', { class: 'mission-feed-scope' }, projectNameFor(run.project)),
          ' · ',
          run.profile,
          run.model ? ` (${run.model})` : '',
          run.spec_id ? ` · ${run.spec_id}` : '',
          run.host ? el('span', { class: 'mission-feed-host' }, ` · ${missionHostView(run.raw, hostOf(run.host))?.badge ?? run.host}`) : '',
        ),
        hasRuntimeBadges
          ? el(
              'div',
              { class: 'mission-feed-runtime' },
              run.has_subagents ? el('span', { class: 'pill pill-subagent' }, t.subagentsPill(run.subagent_count)) : null,
              run.has_shells ? el('span', { class: 'pill pill-shell' }, shellFeedText) : null,
            )
          : null,
      ),
    );
  }

  /** What a mission waits for, or why it still holds its folder, and what the owner can do about it. */
  function renderWait(run) {
    const t = waitText();
    const { text, share, worktree, holder, release, retryPrep, reschedule } = run.wait;
    const launchOn = Boolean(getHubStatus()?.agent_launch_enabled);
    const canEditSchedule = run.status === 'queued' && !run.host && launchOn;
    let schedInput = null;
    if (canEditSchedule) {
      const initialVal = scheduleDrafts.has(run.id)
        ? scheduleDrafts.get(run.id)
        : (run.raw?.not_before ? formatLocalClock(run.raw.not_before) : '');
      schedInput = el('input', {
        type: 'text',
        class: 'input input-xs missions-wait-schedule-input',
        value: initialVal,
        placeholder: t.reschedulePlaceholder,
        title: t.rescheduleTitle,
        dataset: { headKey: 'wait-schedule-input' },
        onInput: (e) => scheduleDrafts.set(run.id, e.target?.value ?? ''),
      });
    }
    const submitSchedule = () => {
      const parsed = parseNotBeforeInput(schedInput?.value || '');
      if (!parsed.ok) {
        showBanner(parsed.error, 'error');
        return;
      }
      scheduleDrafts.delete(run.id);
      if (!parsed.iso) {
        void requeueMission(run.id, { clear_not_before: true });
        return;
      }
      void requeueMission(run.id, { not_before: parsed.iso });
    };
    return el(
      'div',
      { class: 'missions-wait', role: 'status' },
      el('span', {}, text),
      holder ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', dataset: { headKey: 'wait-holder' }, onClick: () => selectRun(holder) }, t.show) : null,
      retryPrep && launchOn
        ? el('button', { type: 'button', class: 'btn btn-primary btn-xs', title: t.retryPrepTitle, dataset: { headKey: 'wait-retry-prep' }, onClick: () => void requeueMission(run.id, { retry_prep: true }) }, t.retryPrep)
        : null,
      canEditSchedule ? schedInput : null,
      canEditSchedule
        ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: t.rescheduleTitle, dataset: { headKey: 'wait-reschedule' }, onClick: submitSchedule }, t.reschedule)
        : null,
      (reschedule || run.raw?.not_before) && canEditSchedule
        ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: t.clearScheduleTitle, dataset: { headKey: 'wait-clear-schedule' }, onClick: () => { scheduleDrafts.delete(run.id); void requeueMission(run.id, { clear_not_before: true }); } }, t.clearSchedule)
        : null,
      worktree && launchOn
        ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: t.worktreeTitle, dataset: { headKey: 'wait-worktree' }, onClick: () => void requeueMission(run.id, { worktree: true }) }, t.worktree)
        : null,
      share && launchOn
        ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: t.shareTitle, dataset: { headKey: 'wait-share' }, onClick: () => void requeueMission(run.id, { share_folder: true }) }, t.share)
        : null,
      release
        ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: t.releaseTitle, dataset: { headKey: 'wait-release' }, onClick: () => void releaseMission(run.id) }, t.release)
        : null,
    );
  }

  async function removeDirectory(run, ignoredSeen) {
    if (removing.has(run.id)) return;
    removing.add(run.id);
    render();
    const refusal = await removeWorktree(run.id, ignoredSeen);
    removing.delete(run.id);
    if (refusal) kept.set(run.id, refusal);
    else kept.delete(run.id);
    render();
  }

  /** Why the directory of an ended mission stays; files that git ignores can be given up here. */
  function renderKept(run) {
    const t = worktreeText();
    const { reasons, ignored, confirm } = keptView(kept.get(run.id), getMissions());
    if (!confirm) {
      return el(
        'div',
        { class: 'missions-wait', role: 'status' },
        el('span', {}, `${t.kept} ${reasons.map((r) => r.text).join('; ')}.`),
        ...reasons.filter((r) => r.holder).map((r) =>
          el('button', { type: 'button', class: 'btn btn-quiet btn-xs', dataset: { headKey: `kept-${r.holder}` }, onClick: () => selectRun(r.holder) }, waitText().show)),
      );
    }
    return el(
      'div',
      { class: 'missions-wait', role: 'status' },
      el('span', {}, t.ignored),
      el('ul', { class: 'missions-kept-files', role: 'list', tabindex: '0', 'aria-label': t.ignored }, ...ignored.map((name) => el('li', {}, el('code', {}, name)))),
      el('button', { type: 'button', class: 'btn btn-danger btn-xs', disabled: removing.has(run.id), dataset: { headKey: 'remove-ignored' }, onClick: () => void removeDirectory(run, true) }, t.removeAnyway),
    );
  }

  function linkedQuestionsFor(run) {
    const pending = getPendingInbox() ?? [];
    if (run.kind === 'scout') {
      return pending.filter((q) => q.area === 'scout' && (!run.project || q.project === run.project));
    }
    if (run.spec_id) {
      return pending.filter((q) => q.spec_id === run.spec_id && (!run.project || q.project === run.project));
    }
    return [];
  }

  function renderDetail(run, allCount) {
    const emptyEl = document.getElementById('missions-detail-empty');
    const cardEl = document.getElementById('missions-detail-card');
    const headEl = document.getElementById('missions-detail-head');
    const listEl = document.getElementById('mtl-list');
    const stateEl = document.getElementById('mtl-state');
    const liveEl = document.getElementById('mtl-live');

    if (!emptyEl || !cardEl || !headEl) return;

    if (!run) {
      currentRun = null;
      emptyEl.hidden = false;
      cardEl.hidden = true;
      const titleNode = emptyEl.querySelector('.empty-title');
      if (titleNode) {
        if (allCount === 0) {
          titleNode.textContent = 'No agent missions yet.';
        } else if (ui.statusFilter === 'active') {
          titleNode.textContent = `No active missions right now (${allCount} ended/archived available).`;
        } else {
          titleNode.textContent = 'No missions match the current filters.';
        }
      }
      let showAllBtn = document.getElementById('missions-show-all-btn');
      if (allCount > 0 && ui.statusFilter !== 'all') {
        if (!showAllBtn) {
          showAllBtn = el(
            'button',
            {
              type: 'button',
              id: 'missions-show-all-btn',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                ui.statusFilter = 'all';
                syncStatusTabs('all');
                render();
              },
            },
            `Show all ${allCount} runs`,
          );
          emptyEl.append(showAllBtn);
        } else {
          showAllBtn.textContent = `Show all ${allCount} runs`;
          showAllBtn.hidden = false;
        }
      } else if (showAllBtn) {
        showAllBtn.hidden = true;
      }
      syncChatComposer(null);
      renderSessionResume(null);
      ensureTimeline().detach();
      if (changes?.isVisible()) changes.hide();
      ui.changesFor = '';
      return;
    }

    currentRun = run;
    emptyEl.hidden = true;
    cardEl.hidden = false;

    const t = currentText();
    const pl = isPolish();
    const actions = [];
    const moreItems = [];
    const addMoreItem = (label, onSelect, extraClass = '') => {
      moreItems.push(
        el(
          'button',
          {
            type: 'button',
            class: `btn btn-quiet btn-xs${extraClass}`,
            onClick: () => {
              ui.moreOpenFor = '';
              const menu = document.getElementById('missions-more-menu');
              if (menu) menu.open = false;
              onSelect();
            },
          },
          label,
        ),
      );
    };
    if (run.can_focus) {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            onClick: () => {
              if (run.kind === 'scout') void focusExpedition(run.id);
              else void focusMission(run.id);
            },
          },
          t.focusInRex,
        ),
      );
    }
    if (run.can_finish && run.kind === 'mission' && typeof finishMission === 'function') {
      const wt = waitText();
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            title: wt.finishTitle,
            dataset: { headKey: 'finish' },
            onClick: () => void finishMission(run.id),
          },
          wt.finish,
        ),
      );
    }
    if (run.can_stop) {
      const armed = ui.stopConfirmId === run.id;
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: `btn btn-danger btn-xs btn-stop-separated${armed ? ' is-confirming' : ''}`,
            'aria-live': 'polite',
            onClick: () => {
              if (ui.stopConfirmId !== run.id) {
                clearStopConfirm();
                ui.stopConfirmId = run.id;
                ui.stopConfirmTimer = setTimeout(() => {
                  clearStopConfirm();
                  if (ui.visible) render();
                }, 4000);
                render();
                return;
              }
              clearStopConfirm();
              if (run.kind === 'scout') void stopExpedition(run.id);
              else void stopMission(run.id);
            },
          },
          armed ? t.stopConfirm : t.stopMission,
        ),
      );
    }
    if (run.can_reopen && run.kind === 'mission' && typeof reopenMission === 'function') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            onClick: () => void reopenMission(run.id),
          },
          run.agent_session_id ? t.resumeSession : (pl ? 'Wznów' : 'Reopen'),
        ),
      );
    }
    if (run.can_remove_worktree) {
      const busy = removing.has(run.id);
      const tr = worktreeText();
      actions.push(
        el(
          'button',
          { type: 'button', class: 'btn btn-quiet btn-xs', title: tr.removeTitle, disabled: busy, dataset: { headKey: 'remove-directory' }, onClick: () => void removeDirectory(run, false) },
          busy ? tr.removing : tr.remove,
        ),
      );
    } else {
      kept.delete(run.id);
    }
    if (run.kind === 'scout') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => openInScout(run.id),
          },
          'Open in Scout',
        ),
      );
    }
    if (run.spec_id && run.project) {
      addMoreItem(`Open ${run.spec_id}`, () => void openSpecDialog(run.project, run.spec_id));
    }
    const knowledgeScope =
      run.kind === 'scout'
        ? { project: run.project, scopeKind: 'scout', scoutId: run.id }
        : { project: run.project, scopeKind: 'mission', missionId: run.id };
    if (typeof openKnowledgeGraph === 'function') {
      addMoreItem(run.kind === 'scout' ? 'Scout Graph' : 'Mission Graph', () => openKnowledgeGraph(knowledgeScope));
    }
    if (typeof openBusinessReport === 'function') {
      addMoreItem('Business Report', () => openBusinessReport(knowledgeScope));
    }
    if (run.has_timeline) {
      addMoreItem(t.deleteHistory, () => void ensureTimeline().deleteHistory(), ' missions-more-danger');
    }
    if (run.has_timeline) {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs btn-icon',
            dataset: { headKey: 'popout' },
            'aria-label': t.popoutModal,
            title: t.popoutModal,
            onClick: () =>
              openTimelineModal(run.id, `${run.kind === 'scout' ? 'Scout' : 'Mission'} — ${run.title}`, run.prompt.slice(0, 160), {
                canSend: run.can_send,
                live: run.is_active,
                kind: run.kind,
                profile: run.profile,
                project: run.project,
                cwd: run.cwd,
                activityTool: run.activity_tool,
                activityDetail: run.activity_detail,
                waitKeys: run.wait_keys,
                pendingPermissions: run.pending_permissions,
                awaitingPermission: run.needs_permission,
              }),
          },
          buildPopoutIcon(),
        ),
      );
    }

    if (moreItems.length) {
      actions.push(
        el(
          'details',
          {
            id: 'missions-more-menu',
            class: 'options-menu missions-more-menu',
            open: ui.moreOpenFor === run.id,
            onToggle: (e) => {
              if (e.currentTarget.open) ui.moreOpenFor = run.id;
              else if (ui.moreOpenFor === run.id) ui.moreOpenFor = '';
            },
          },
          el('summary', { class: 'btn btn-quiet btn-xs', dataset: { headKey: 'more' } }, `${t.missionMore} ▾`),
          el('div', { class: 'options-pop missions-more-pop' }, ...moreItems),
        ),
      );
    }

    const questions = linkedQuestionsFor(run);
    const statusText = (cls, text) => el('span', { class: `missions-status-text${cls}` }, text);
    const startedText = fmtRunTime(run.created_at);
    const endedText = fmtRunTime(run.finished_at);
    const statusItems = [
      el('span', { class: `pill ${runStatusPillClass(run)}` }, run.status),
      run.raw?.pre_clarify && run.raw?.prep_state === 'ready' && run.raw?.waits_for?.reason !== 'prep_questions'
        ? el('span', { class: 'pill pill-ok' }, pl ? 'przygotowane' : 'prepared')
        : null,
      run.raw?.not_before
        ? el('span', { class: 'chip-outline' }, `${pl ? 'po' : 'after'} ${formatLocalClock(run.raw.not_before)}`)
        : null,
      run.kind === 'scout' ? statusText('', 'Scout Expedition') : null,
      statusText(' is-agent', [run.profile, run.model, run.effort].filter(Boolean).join(' · ')),
      statusText('', run.project ? projectNameFor(run.project) : t.noProject),
      startedText ? statusText('', endedText ? `${startedText} – ${endedText}` : startedText) : null,
      run.is_active && run.has_subagents ? el('span', { class: 'pill pill-subagent' }, t.subagentsPill(run.subagent_count)) : null,
      run.is_active && run.has_shells ? el('span', { class: 'pill pill-shell' }, t.shellsPill(run.shell_count)) : null,
      run.spec_id ? el('span', { class: 'pill pill-rec' }, run.spec_id) : null,
      run.host ? el('span', { class: 'pill pill-muted mission-host-pill' }, missionHostView(run.raw, hostOf(run.host))?.badge ?? run.host) : null,
      run.exit_code !== null && run.exit_code !== undefined ? el('span', { class: 'mono-meta' }, `exit ${run.exit_code}`) : null,
    ];

    const renderSubagentChip = (sub, isFinished = false) => {
      const primary = sub.role || sub.agent_type || sub.id;
      const secondary = sub.role && sub.agent_type && sub.agent_type !== sub.role ? sub.agent_type : '';
      return el(
        'li',
        {
          class: `missions-runtime-chip ${isFinished ? 'is-finished-chip' : 'is-subagent'}`,
          title: `${primary}${sub.id ? ` (${sub.id})` : ''}${sub.source ? ` · ${sub.source}` : ''}`,
        },
        el('span', { class: 'missions-runtime-chip-name' }, primary),
        secondary ? el('span', { class: 'mono-meta' }, secondary) : null,
        isFinished && sub.finished_at ? el('span', { class: 'mono-meta' }, fmtShortTime(sub.finished_at)) : null,
      );
    };

    const renderShellChip = (sh, isFinished = false) =>
      el(
        'li',
        {
          class: `missions-runtime-chip ${isFinished ? 'is-finished-chip' : 'is-shell'}`,
          title: sh.command || sh.name || sh.id,
        },
        el('span', { class: 'missions-runtime-chip-name' }, sh.name || 'shell'),
        !isFinished && sh.pid ? el('span', { class: 'mono-meta' }, `PID ${sh.pid}`) : null,
        !isFinished && sh.background ? el('span', { class: 'missions-runtime-bg-tag' }, t.shellBgBadge) : null,
        sh.command ? el('code', { class: 'missions-runtime-chip-cmd' }, sh.command) : null,
        isFinished && sh.finished_at ? el('span', { class: 'mono-meta' }, fmtShortTime(sh.finished_at)) : null,
      );

    const runtimeStrip = run.is_active && run.kind === 'mission'
      ? el(
          'div',
          { class: 'missions-runtime-strip', role: 'region', 'aria-label': t.runtimeStripAria },
          el(
            'div',
            { class: 'missions-runtime-group' },
            el(
              'div',
              { class: 'missions-runtime-group-head' },
              el('span', { class: 'field-label' }, t.subagentsLabel),
              el(
                'span',
                { class: `pill ${run.has_subagents ? 'pill-subagent' : 'pill-muted'}` },
                run.has_subagents ? t.subagentsYes(run.subagent_count) : t.subagentsNone,
              ),
              run.finished_subagent_count > 0
                ? el(
                    'details',
                    {
                      class: 'missions-runtime-finished',
                      open: ui.finishedSubOpenFor === run.id,
                      onToggle: (e) => {
                        ui.finishedSubOpenFor = e.currentTarget.open ? run.id : '';
                      },
                    },
                    el('summary', { class: 'missions-runtime-finished-toggle mono-meta' }, t.finishedCount(run.finished_subagent_count)),
                    el(
                      'div',
                      { class: 'missions-runtime-finished-body' },
                      run.finished_subagents.length
                        ? el('ul', { class: 'missions-runtime-chips is-finished', role: 'list' }, ...run.finished_subagents.map((s) => renderSubagentChip(s, true)))
                        : null,
                      run.finished_subagent_count > run.finished_subagents.length
                        ? el('span', { class: 'mono-meta missions-runtime-cap' }, t.finishedShowingCap(run.finished_subagents.length, run.finished_subagent_count))
                        : null,
                    ),
                  )
                : null,
            ),
            run.subagents.length
              ? el('ul', { class: 'missions-runtime-chips', role: 'list' }, ...run.subagents.map((sub) => renderSubagentChip(sub, false)))
              : null,
          ),
          el(
            'div',
            { class: 'missions-runtime-group' },
            el(
              'div',
              { class: 'missions-runtime-group-head' },
              el('span', { class: 'field-label' }, t.shellsLabel),
              el(
                'span',
                { class: `pill ${run.has_shells ? 'pill-shell' : 'pill-muted'}` },
                run.has_shells ? t.shellsActive(run.shell_count) : t.shellsNone,
              ),
              run.finished_shell_count > 0
                ? el(
                    'details',
                    {
                      class: 'missions-runtime-finished',
                      open: ui.finishedShellOpenFor === run.id,
                      onToggle: (e) => {
                        ui.finishedShellOpenFor = e.currentTarget.open ? run.id : '';
                      },
                    },
                    el('summary', { class: 'missions-runtime-finished-toggle mono-meta' }, t.finishedCount(run.finished_shell_count)),
                    el(
                      'div',
                      { class: 'missions-runtime-finished-body' },
                      run.finished_shells.length
                        ? el('ul', { class: 'missions-runtime-chips is-finished', role: 'list' }, ...run.finished_shells.map((sh) => renderShellChip(sh, true)))
                        : null,
                      run.finished_shell_count > run.finished_shells.length
                        ? el('span', { class: 'mono-meta missions-runtime-cap' }, t.finishedShowingCap(run.finished_shells.length, run.finished_shell_count))
                        : null,
                    ),
                  )
                : null,
            ),
            run.shells.length
              ? el('ul', { class: 'missions-runtime-chips', role: 'list' }, ...run.shells.map((sh) => renderShellChip(sh, false)))
              : null,
          ),
        )
      : null;

    const facts = [
      [t.missionFactCwd, folderText(run.worktree, run.cwd), true],
      [t.missionFactBranch, run.worktree?.branch, true],
      [run.host, run.remote_dir, true],
      [t.missionFactId, run.id, true],
      [t.missionFactWorkflow, run.kind === 'mission' ? run.workflow : '', false],
      [t.missionFactStarted, fmtDateTime(run.created_at), false],
      [t.missionFactEnded, fmtDateTime(run.finished_at), false],
    ].filter(([, value]) => value);

    const detailsPanel = el(
      'details',
      {
        class: 'missions-detail-info',
        open: ui.detailsOpen,
        onToggle: (e) => {
          if (ui.detailsOpen === e.currentTarget.open) return;
          ui.detailsOpen = e.currentTarget.open;
          saveFlag(DETAILS_OPEN_KEY, ui.detailsOpen);
        },
      },
      el(
        'summary',
        { class: 'missions-detail-status', dataset: { headKey: 'details' } },
        ...statusItems,
        el('span', { class: 'missions-detail-info-toggle' }, t.missionDetails),
      ),
      el(
        'div',
        { class: 'missions-detail-info-body' },
        el(
          'dl',
          { class: 'missions-detail-facts' },
          ...facts.map(([label, value, mono]) =>
            el('div', { class: 'missions-detail-fact' }, el('dt', {}, label), el('dd', { class: mono ? 'mono-meta' : '' }, value)),
          ),
        ),
        runtimeStrip,
      ),
    );

    const dsl = parseMissionSearchDSL(ui.logQuery);
    const promptSlot = document.getElementById('missions-prompt-slot');
    if (promptSlot) {
      if (run.prompt) {
        promptSlot.hidden = false;
        const promptDetails = el(
          'details',
          {
            class: 'missions-prompt-details',
            open: ui.promptOpenFor === run.id || dsl.wantsPrompt,
            onToggle: (e) => {
              ui.promptOpenFor = e.currentTarget.open ? run.id : '';
            },
          },
          el(
            'summary',
            { class: 'missions-prompt-summary' },
            el('strong', {}, t.promptMetaHeading),
            run.cwd ? el('span', { class: 'mono-meta missions-prompt-cwd' }, run.cwd) : null,
          ),
          el('div', { class: 'missions-prompt-text md-prose' }, ...renderMarkdown(el, run.prompt, { onOpenFile, onOpenCode })),
        );
        setChildren(promptSlot, promptDetails);
      } else {
        promptSlot.hidden = true;
        promptSlot.replaceChildren();
      }
    }

    const questionsBlock = questions.length
      ? el(
          'div',
          { class: 'missions-linked-questions' },
          el('span', { class: 'field-label' }, `Waiting Inbox questions (${questions.length}): `),
          ...questions.map((q) =>
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => void openQuestionDialog(q.question_id),
              },
              q.title || q.question_id,
            ),
          ),
        )
      : null;

    /* A live mission re-renders this head often: keep keyboard focus on the same control. */
    const focusKey = document.activeElement?.dataset?.headKey;
    setChildren(
      headEl,
      el(
        'div',
        { class: 'missions-detail-top' },
        el('h2', { class: 'missions-detail-title' }, run.title),
        el('div', { class: 'missions-detail-actions' }, ...actions),
      ),
      detailsPanel,
      run.reason ? el('div', { class: 'form-error missions-detail-reason', role: 'status' }, line(run.reason)) : null,
      run.wait ? renderWait(run) : null,
      kept.has(run.id) ? renderKept(run) : null,
      run.kind === 'mission' && run.host
        ? renderMissionHost(el, run.raw, hostOf(run.host), { onBranchAction: (action, btn) => onBranchAction?.(run.id, action, btn) })
        : null,
      questionsBlock,
    );
    if (focusKey) headEl.querySelector(`[data-head-key="${focusKey}"]`)?.focus({ preventScroll: true });

    syncChatComposer(run);
    renderSessionResume(run);
    syncMissionTabs(run);

    const tl = ensureTimeline();
    if (!ui.visible) {
      tl.detach();
      return;
    }

    if (!run.has_timeline) {
      tl.detach();
      if (stateEl) stateEl.hidden = true;
      if (liveEl) liveEl.textContent = 'not launched';
      listEl?.replaceChildren(
        el('li', { class: 'timeline-empty mono-meta' }, 'This Scout expedition is still planned. Launch it in Scout to stream its live activity here.'),
      );
      return;
    }

    tl.attach(run.id, { live: run.is_active });
    applyLogFilter();
  }

  function syncDslPanel() {
    const toggleBtn = document.getElementById('missions-dsl-toggle');
    const card = document.getElementById('missions-dsl-card');
    const hasQuery = Boolean(String(ui.logQuery ?? '').trim());
    const expanded = ui.dslOpen || hasQuery;
    if (card) card.hidden = !expanded;
    if (toggleBtn) {
      toggleBtn.setAttribute('aria-expanded', String(expanded));
      toggleBtn.classList.toggle('is-active', expanded);
    }
  }

  function syncDslAssist() {
    syncDslPanel();
    const t = currentText();
    const raw = String(ui.logQuery ?? '').trim();
    const clearBtn = document.getElementById('mtl-dsl-clear');
    if (clearBtn) {
      clearBtn.hidden = !raw;
      clearBtn.textContent = `× ${t.dslClear}`;
      clearBtn.title = t.dslClearTitle;
      clearBtn.setAttribute('aria-label', t.dslClear);
    }
    const hintEl = document.getElementById('mtl-dsl-hint');
    if (!hintEl) return;
    hintEl.classList.add('dsl-hint');
    const dsl = parseMissionSearchDSL(raw);
    const bad = dsl.invalidTokens[0];
    if (bad) {
      hintEl.textContent = t.dslUnknownHint(bad);
      hintEl.hidden = false;
    } else {
      hintEl.textContent = '';
      hintEl.hidden = true;
    }
  }

  function clearDslSearch() {
    ui.logQuery = '';
    const inp = document.getElementById('mtl-search');
    if (inp) inp.value = '';
    syncDslAssist();
    applyLogFilter();
    inp?.focus();
  }

  function applyLogFilter() {
    const dsl = parseMissionSearchDSL(ui.logQuery);
    let mappedKind = ui.logKind;
    if (mappedKind === 'all' && dsl.types.length > 0) {
      if (dsl.types.includes('tool')) mappedKind = 'tools';
      else if (dsl.types.includes('chat')) mappedKind = 'chat';
      else if (dsl.types.includes('error')) mappedKind = 'errors';
    }
    const effectiveQuery = dsl.hasDecisionFilter && !dsl.textQuery ? '' : dsl.textQuery;
    ensureTimeline().setFilter(effectiveQuery, mappedKind);
    syncDslChips();
    syncDslAssist();
    if (dsl.wantsPrompt) {
      const promptDetails = document.querySelector('#missions-prompt-slot .missions-prompt-details');
      if (promptDetails) promptDetails.open = true;
    }
    if (currentRun && currentRun.kind === 'mission') {
      const cached = resumeCache.get(currentRun.id);
      const panel = document.getElementById('missions-resume-panel');
      if (cached && panel) paintResumeCard(panel, currentRun, cached);
    }
  }

  function syncDslChips() {
    const tokens = new Set(String(ui.logQuery ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean));
    for (const chip of document.querySelectorAll('#mtl-dsl-chips [data-dsl]')) {
      const active = tokens.has(chip.dataset.dsl.toLowerCase());
      chip.classList.toggle('is-active', active);
      chip.setAttribute('aria-pressed', String(active));
    }
  }

  function resetLogSearch() {
    ui.logQuery = '';
    ui.logKind = 'all';
    const inp = document.getElementById('mtl-search');
    if (inp) inp.value = '';
    syncSegmented('mtl-kind', 'all');
    syncDslChips();
    syncDslAssist();
    timeline?.setFilter('', 'all');
  }

  async function handleRetryMissionQuestion(questionId) {
    if (!questionId || retryingDeliveryIds.has(questionId) || typeof retryQuestionDelivery !== 'function') return;
    retryingDeliveryIds.add(questionId);
    const cached = currentRun ? resumeCache.get(currentRun.id) : null;
    const panel = document.getElementById('missions-resume-panel');
    if (cached && panel && currentRun) paintResumeCard(panel, currentRun, cached);
    try {
      await retryQuestionDelivery(questionId);
    } finally {
      retryingDeliveryIds.delete(questionId);
      const latest = currentRun ? resumeCache.get(currentRun.id) : null;
      if (latest && panel && currentRun) paintResumeCard(panel, currentRun, latest);
    }
  }

  function syncMissionDeliveryUI(run, data) {
    const badgeEl = document.getElementById('mission-tab-resume-badge');
    const alertEl = document.getElementById('missions-delivery-alert');
    const t = currentText();
    const failed = Array.isArray(data?.answered_questions)
      ? data.answered_questions.filter((q) => Boolean(q?.delivery_error))
      : [];

    if (badgeEl) {
      if (failed.length > 0 && run?.kind === 'mission') {
        badgeEl.textContent = String(failed.length);
        badgeEl.title = t.deliveryFailedBadge;
        badgeEl.hidden = false;
      } else {
        badgeEl.textContent = '';
        badgeEl.hidden = true;
      }
    }

    if (alertEl) {
      if (!failed.length || run?.kind !== 'mission') {
        alertEl.hidden = true;
        alertEl.replaceChildren();
        return;
      }
      const first = failed[0];
      const retrying = retryingDeliveryIds.has(first.question_id);
      const summaryText = failed.length > 1
        ? `${t.deliveryFailedBadge} (${failed.length}): ${first.delivery_error}`
        : `${t.deliveryFailedBadge}: ${first.delivery_error}`;
      alertEl.hidden = false;
      setChildren(
        alertEl,
        el('span', { class: 'missions-delivery-alert-text', title: summaryText }, summaryText),
        el(
          'div',
          { class: 'missions-delivery-alert-actions' },
          first.can_retry_delivery && typeof retryQuestionDelivery === 'function'
            ? el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-danger btn-xs delivery-retry-btn',
                  disabled: retrying,
                  dataset: { retryQuestionId: first.question_id },
                  onClick: (e) => {
                    e.stopPropagation();
                    return handleRetryMissionQuestion(first.question_id);
                  },
                },
                retrying ? t.retryingWakeBtn : t.retryWakeBtn,
              )
            : null,
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => setMissionTab('resume'),
            },
            t.viewInResumeBtn,
          ),
        ),
      );
    }
  }

  function renderResumeQuestionItem(q, isPending) {
    const t = currentText();
    const choiceText = q.answer_label || q.answer_words || q.answer_choice || '';
    const hasFailure = !isPending && Boolean(q.delivery_error);
    const retrying = retryingDeliveryIds.has(q.question_id);
    return el(
      'li',
      { class: `resume-q-item ${isPending ? 'is-pending' : 'is-answered'}${hasFailure ? ' is-delivery-failed' : ''}` },
      el(
        'button',
        {
          type: 'button',
          class: 'resume-q-btn',
          onClick: () => void openQuestionDialog(q.question_id),
        },
        el(
          'div',
          { class: 'resume-q-top' },
          el('span', { class: `pill ${isPending ? (q.critical ? 'pill-danger' : 'pill-warn') : 'pill-ok'}` }, isPending ? (q.critical ? 'Critical open' : 'Open') : (q.answer_choice || 'Answered')),
          hasFailure ? el('span', { class: 'pill pill-danger delivery-failed-badge' }, t.deliveryFailedBadge) : null,
          q.domain ? el('span', { class: 'pill pill-muted' }, `domain:${q.domain}`) : null,
          q.impact ? el('span', { class: 'pill pill-muted' }, `impact:${q.impact}`) : null,
          el('span', { class: 'mono-meta resume-q-time' }, fmtShortTime(q.answered_at || q.asked_at)),
        ),
        el('div', { class: 'resume-q-title' }, q.title || q.question_id),
        !isPending && choiceText
          ? el('div', { class: 'resume-q-answer mono-meta' }, `→ ${choiceText}`)
          : null,
        hasFailure
          ? el('div', { class: 'resume-q-delivery-err mono-meta' }, q.delivery_error)
          : null,
      ),
      hasFailure && q.can_retry_delivery && typeof retryQuestionDelivery === 'function'
        ? el(
            'button',
            {
              type: 'button',
              class: 'btn btn-danger btn-xs delivery-retry-btn resume-q-retry',
              disabled: retrying,
              dataset: { retryQuestionId: q.question_id },
              onClick: (e) => {
                e.stopPropagation();
                return handleRetryMissionQuestion(q.question_id);
              },
            },
            retrying ? t.retryingWakeBtn : t.retryWakeBtn,
          )
        : null,
      typeof askStewardAboutDecision === 'function'
        ? el(
            'button',
            {
              type: 'button',
              class: 'btn btn-agent btn-xs resume-q-ask',
              title: isPolish()
                ? 'Zapytaj Zarządcę Włości o tę decyzję lub wcześniejsze precedensy'
                : 'Ask Estate Steward about this decision or similar past decisions',
              onClick: (e) => {
                e.stopPropagation();
                askStewardAboutDecision({ ...q, project: currentRun?.project || q.project || '' });
              },
            },
            t.askSteward,
          )
        : null,
    );
  }

  function filterResumeQuestions(rows, isPending, dsl) {
    if (!dsl.hasDecisionFilter && !dsl.terms.length) return rows;
    if (dsl.statuses.length > 0) {
      const wantOpen = dsl.statuses.includes('open') || dsl.statuses.includes('pending');
      const wantAnswered = dsl.statuses.includes('answered') || dsl.statuses.includes('confirmed');
      if (isPending && !wantOpen && wantAnswered) return [];
      if (!isPending && !wantAnswered && wantOpen) return [];
    }
    if (!dsl.terms.length) return rows;
    const needles = dsl.terms.map((t) => t.toLowerCase());
    return rows.filter((q) => {
      const hay = [q.title, q.question_id, q.domain, q.impact, q.answer_choice, q.answer_label, q.answer_words].join(' ').toLowerCase();
      return needles.every((n) => hay.includes(n));
    });
  }

  function paintResumeCard(panel, run, data) {
    syncMissionDeliveryUI(run, data);
    const w = data.where_left_off || {};
    const rawPending = data.pending_questions || [];
    const rawAnswered = data.answered_questions || [];
    const dsl = parseMissionSearchDSL(ui.logQuery);
    const pending = filterResumeQuestions(rawPending, true, dsl);
    const answered = filterResumeQuestions(rawAnswered, false, dsl);
    const totalDecisions = rawPending.length + rawAnswered.length;

    const statsRow = el(
      'div',
      { class: 'resume-stats-row' },
      el('span', { class: `pill ${w.waiting_for_owner ? 'pill-warn' : 'pill-agent'}` }, w.resume_headline || run.status),
      el('span', { class: 'mono-meta' }, `${w.turns || 0} turns · ${w.tool_calls || 0} tools${w.tool_failures ? ` · ${w.tool_failures} failed` : ''}`),
      data.spec
        ? el('span', { class: 'pill pill-rec' }, `${data.spec.id}: ${data.spec.column} (${data.spec.tasks_done}/${data.spec.tasks_total})`)
        : null,
    );

    const t = currentText();
    const pl = isPolish();
    const lastReplyBlock = w.last_agent_reply
      ? el(
          'details',
          { class: 'resume-last-reply', open: w.last_agent_reply.length <= 240 },
          el('summary', {}, pl ? 'Ostatnia odpowiedź agenta' : 'Last agent reply'),
          el('p', { class: 'resume-reply-text' }, w.last_agent_reply),
        )
      : null;

    const pendingCol = el(
      'div',
      { class: 'resume-q-col' },
      el('h3', { class: 'resume-q-heading' }, pl ? `Otwarte pytania (${pending.length})` : `Pending questions (${pending.length})`),
      pending.length
        ? el('ul', { class: 'resume-q-list', role: 'list' }, ...pending.map((q) => renderResumeQuestionItem(q, true)))
        : el('p', { class: 'mono-meta resume-q-empty' }, pl ? 'Brak otwartych pytań dla tej sesji.' : 'No open questions for this session.'),
    );

    const answeredCol = el(
      'div',
      { class: 'resume-q-col' },
      el('h3', { class: 'resume-q-heading' }, pl ? `Rozstrzygnięte (${answered.length})` : `Answered (${answered.length})`),
      answered.length
        ? el('ul', { class: 'resume-q-list', role: 'list' }, ...answered.map((q) => renderResumeQuestionItem(q, false)))
        : el('p', { class: 'mono-meta resume-q-empty' }, pl ? 'Brak rozstrzygniętych pytań w tej sesji.' : 'No answered questions in this session.'),
    );

    const decisionsOpen = rawPending.length > 0 || dsl.hasDecisionFilter || ui.decisionsOpenFor === run.id;
    const decisionsSummary =
      rawPending.length > 0
        ? pl
          ? `${t.decisionsHeading} (${rawPending.length} otwarte · ${rawAnswered.length} rozstrzygnięte)`
          : `${t.decisionsHeading} (${rawPending.length} open · ${rawAnswered.length} answered)`
        : pl
          ? `${t.decisionsHeading} (${totalDecisions})`
          : `${t.decisionsHeading} (${totalDecisions})`;

    const decisionsBlock = el(
      'details',
      {
        class: `resume-decisions-disclosure${dsl.hasDecisionFilter ? ' is-dsl-highlighted' : ''}`,
        open: decisionsOpen,
        onToggle: (e) => {
          ui.decisionsOpenFor = e.currentTarget.open ? run.id : '';
        },
      },
      el(
        'summary',
        {},
        el('span', {}, decisionsSummary),
        dsl.hasDecisionFilter ? el('span', { class: 'pill pill-agent' }, `DSL: ${pending.length + answered.length} match`) : null,
      ),
      el('div', { class: 'resume-q-grid' }, pendingCol, answeredCol),
    );

    setChildren(
      panel,
      el(
        'div',
        { class: 'resume-card-head' },
        el('span', { class: 'section-heading' }, t.resumeSession),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              renderSessionResume(run, { force: true, silent: true });
            },
          },
          t.refresh,
        ),
      ),
      statsRow,
      lastReplyBlock,
      decisionsBlock,
    );
  }

  function renderSessionResume(run, opts = {}) {
    const panel = document.getElementById('missions-resume-panel');
    if (!run || run.kind !== 'mission') {
      syncMissionDeliveryUI(null, null);
      if (panel) {
        panel.hidden = true;
        panel.replaceChildren();
      }
      return;
    }
    if (!panel) return;

    const cached = resumeCache.get(run.id);
    if (cached) {
      paintResumeCard(panel, run, cached);
      if (!opts.force) return;
    } else {
      syncMissionDeliveryUI(run, null);
      if (!opts.silent) {
        panel.replaceChildren(el('p', { class: 'mono-meta' }, 'Loading session summary & linked decisions…'));
      }
    }

    const seq = ++resumeFetchSeq;
    const targetId = run.id;

    void fetch(`/v1/missions/${encodeURIComponent(targetId)}/resume`, { signal: AbortSignal.timeout(8_000) })
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error(`HTTP ${res.status}`))))
      .then((data) => {
        resumeCache.set(targetId, data);
        if (seq !== resumeFetchSeq || currentRun?.id !== targetId) return;
        paintResumeCard(panel, run, data);
      })
      .catch(() => {
        if (seq !== resumeFetchSeq || currentRun?.id !== targetId) return;
        if (!resumeCache.has(targetId)) {
          syncMissionDeliveryUI(run, null);
          if (ui.missionTab === 'resume') {
            panel.replaceChildren(el('p', { class: 'mono-meta' }, 'Session summary unavailable.'));
          }
        }
      });
  }

  function syncChatComposer(run) {
    const form = document.getElementById('missions-chat-form');
    const input = document.getElementById('missions-chat-input');
    const sendBtn = document.getElementById('missions-chat-send');
    const quickEl = document.getElementById('missions-chat-quick');
    const hintEl = document.getElementById('missions-chat-hint');
    if (!form || !input || !sendBtn) return;

    if (!run || !run.is_active) {
      form.hidden = true;
      ui.chatBoundId = '';
      return;
    }

    const launchOn = Boolean(getHubStatus()?.agent_launch_enabled);
    const isRunning = run.status === 'running';
    const isSending = sendingIds.has(run.id);
    form.hidden = false;

    if (ui.chatBoundId !== run.id) {
      if (ui.chatBoundId) drafts.set(ui.chatBoundId, input.value);
      ui.chatBoundId = run.id;
      input.value = drafts.get(run.id) ?? '';
      chatAttachments?.clear();
    }

    const disabled = !run.can_send || isSending;
    input.disabled = disabled;
    sendBtn.disabled = disabled;
    sendBtn.textContent = isSending ? 'Sending…' : 'Send';

    const permSpec = run.needs_permission
      ? permissionQuickActions(run.wait_keys, run.activity_tool, run.activity_detail, run.pending_permissions)
      : null;

    if (permSpec) {
      input.placeholder = permSpec.placeholder;
    } else if (run.is_waiting) {
      input.placeholder = 'Agent is waiting for you — type your reply…';
    } else {
      input.placeholder = 'Send a message to this agent… (Enter to send, Shift+Enter for new line)';
    }

    if (quickEl) {
      quickEl.hidden = !permSpec || disabled;
      if (permSpec) {
        setChildren(
          quickEl,
          permSpec.queuedCount > 0 ? el('span', { class: 'pill' }, `+${permSpec.queuedCount} queued`) : null,
          permSpec.lastKeySent
            ? el('span', { class: 'mono-meta' }, `Sent "${permSpec.lastKeySent}" · click again if terminal still asks`)
            : null,
          permSpec.detail ? el('code', { class: 'mission-perm-inline-cmd' }, permSpec.detail) : null,
          ...permSpec.buttons.map((b) =>
            el(
              'button',
              {
                type: 'button',
                class: b.tone === 'primary' ? 'btn btn-primary btn-xs' : b.tone === 'danger' ? 'btn btn-danger btn-xs' : 'btn btn-quiet btn-xs',
                disabled,
                onClick: () => void submitChatPayload(b.payload),
              },
              b.label,
            ),
          ),
        );
      }
    }
    if (hintEl) {
      if (!launchOn) {
        hintEl.textContent = 'Start agentinkd with --enable-agent-launch to send chat replies.';
      } else if (!isRunning) {
        hintEl.textContent = 'Waiting for agent to start running…';
      } else if (permSpec) {
        hintEl.textContent = permSpec.hint;
      } else {
        hintEl.textContent = 'Enter to send · Shift+Enter for newline';
      }
    }
  }

  async function submitChatPayload(payload) {
    const run = currentRun;
    if (!run || !run.can_send || sendingIds.has(run.id)) return;
    const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
    const rawText = payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '');
    const composed = isKey ? '' : (chatAttachments ? chatAttachments.compose(rawText) : rawText.trim());
    if (!isKey && !composed.trim()) return;

    const input = document.getElementById('missions-chat-input');
    const targetId = run.id;
    const targetKind = run.kind;
    sendingIds.add(targetId);
    syncChatComposer(run);

    const reqPayload = isKey ? { key: payload.key.trim() } : composed;

    try {
      const ok = targetKind === 'scout'
        ? await sendExpeditionInput(targetId, reqPayload)
        : await sendMissionInput(targetId, reqPayload);
      if (ok && !isKey) {
        drafts.delete(targetId);
        chatAttachments?.clear();
        if (input && ui.chatBoundId === targetId) {
          input.value = '';
          input.focus();
        }
      }
    } finally {
      sendingIds.delete(targetId);
      syncChatComposer(currentRun);
    }
  }

  function syncRunsPanelState() {
    const ws = document.getElementById('missions-workspace');
    const btn = document.getElementById('missions-panel-toggle');
    const pl = isPolish();
    if (ws) ws.classList.toggle('is-runs-collapsed', ui.runsCollapsed);
    if (btn) {
      const label = ui.runsCollapsed
        ? (pl ? 'Rozwiń panel listy misji' : 'Expand Runs panel')
        : (pl ? 'Zwiń panel listy misji' : 'Collapse Runs panel');
      btn.setAttribute('aria-expanded', String(!ui.runsCollapsed));
      btn.textContent = ui.runsCollapsed ? '›' : '‹';
      btn.title = label;
      btn.setAttribute('aria-label', label);
    }
  }

  /* The registered machines above the runs: reach, warnings and what the hub
     refused from them, each refusal dismissed on its own. */
  function renderHostsSlot() {
    const slot = document.getElementById('missions-hosts');
    if (!slot) return;
    const panel = renderHostsPanel(el, getHosts() ?? [], { onDismiss: (item, btn) => onDismissAttention?.(item, btn) });
    slot.hidden = !panel;
    slot.replaceChildren(...(panel ? [panel] : []));
  }

  function updateNavBadge() {
    renderNavBadge(buildAllRuns());
  }

  function render() {
    const all = buildAllRuns();
    renderNavBadge(all);
    if (document.getElementById('view-missions')?.hidden === true) {
      return;
    }
    syncRunsPanelState();
    syncDslAssist();
    renderHostsSlot();
    const scoped = scopeRunsByProject(all);
    renderStatusTabCounters(scoped);
    renderHeaderStats(scoped);

    const profileSel = document.getElementById('missions-profile-filter');
    if (profileSel) {
      const plNow = isPolish();
      const profiles = [...new Set(scoped.map((r) => String(r.profile || '').trim()).filter(Boolean))].sort();
      const opts = [
        el('option', { value: '' }, plNow ? 'Profil: wszystkie' : 'Profile: all'),
        ...profiles.map((p) => el('option', { value: p }, p)),
      ];
      setChildren(profileSel, ...opts);
      profileSel.value = profiles.includes(ui.profileFilter) ? ui.profileFilter : '';
    }

    const filtered = filterRuns(scoped);
    const metaEl = document.getElementById('missions-list-meta');
    if (metaEl) {
      metaEl.textContent = `${filtered.length} / ${scoped.length}`;
    }

    if (ui.pinnedSelectedId && filtered.some((r) => r.id === ui.pinnedSelectedId)) {
      ui.selectedId = ui.pinnedSelectedId;
    } else if (filtered.length > 0 && !filtered.some((r) => r.id === ui.selectedId)) {
      ui.selectedId = filtered[0].id;
    }
    const selected = filtered.find((r) => r.id === ui.selectedId) || null;
    const pl = isPolish();

    const feedEl = document.getElementById('missions-feed');
    if (feedEl) {
      if (!filtered.length) {
        const emptyNodes = [
          el(
            'li',
            { class: 'missions-feed-empty mono-meta' },
            scoped.length === 0
              ? (pl ? 'Nie uruchomiono jeszcze żadnych misji.' : 'No missions launched yet.')
              : (pl ? 'Brak uruchomień pasujących do filtra.' : `No ${ui.statusFilter === 'all' ? '' : `${ui.statusFilter} `}runs match.`),
            scoped.length > 0 && ui.statusFilter !== 'all'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs missions-feed-reset',
                    onClick: () => {
                      ui.statusFilter = 'all';
                      syncStatusTabs('all');
                      render();
                    },
                  },
                  pl ? `Pokaż wszystkie (${scoped.length})` : `Show all (${scoped.length})`,
                )
              : null,
          ),
        ];
        feedEl.replaceChildren(...emptyNodes);
      } else {
        const waitingRuns = filtered.filter((r) => r.is_waiting);
        const activeRuns = filtered.filter((r) => r.is_active && !r.is_waiting);
        const endedRuns = filtered.filter((r) => !r.is_active && !r.is_waiting);
        const groups = [
          { label: pl ? 'Wymaga uwagi' : 'Needs attention', tone: 'warn', rows: waitingRuns },
          { label: pl ? 'Aktywne' : 'Active', tone: 'sage', rows: activeRuns },
          { label: pl ? 'Zakończone' : 'Ended', tone: 'muted', rows: endedRuns },
        ].filter((g) => g.rows.length > 0);

        const nodes = [];
        for (const g of groups) {
          if (groups.length > 1 || ui.statusFilter === 'all') {
            nodes.push(
              el(
                'li',
                { class: `missions-feed-group is-${g.tone}`, role: 'presentation' },
                el('span', {}, g.label),
                el('span', { class: 'pill pill-muted' }, String(g.rows.length)),
              ),
            );
          }
          for (const r of g.rows) nodes.push(renderFeedItem(r));
        }
        feedEl.replaceChildren(...nodes);
      }
    }

    renderDetail(selected, scoped.length);
  }

  function syncSegmented(attr, activeVal) {
    for (const btn of document.querySelectorAll(`[data-${attr}]`)) {
      const key = attr.replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
      const active = btn.dataset[key] === activeVal;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }
  }

  function bindEvents() {
    for (const btn of document.querySelectorAll('[data-missions-kind]')) {
      btn.addEventListener('click', () => {
        ui.kindFilter = btn.dataset.missionsKind || 'all';
        syncSegmented('missions-kind', ui.kindFilter);
        render();
      });
    }

    const statusTabs = new Set([
      ...document.querySelectorAll('[data-m-status]'),
      ...document.querySelectorAll('[data-missions-status]'),
    ]);
    for (const btn of statusTabs) {
      btn.addEventListener('click', () => {
        ui.statusFilter = btn.dataset.mStatus || btn.dataset.missionsStatus || 'all';
        syncStatusTabs(ui.statusFilter);
        render();
      });
    }

    document.getElementById('missions-search')?.addEventListener('input', (e) => {
      ui.search = e.currentTarget.value || '';
      render();
    });

    document.getElementById('missions-profile-filter')?.addEventListener('change', (e) => {
      ui.profileFilter = e.currentTarget.value || '';
      render();
    });

    const toggleRunsCollapsed = (nextState) => {
      ui.runsCollapsed = typeof nextState === 'boolean' ? nextState : !ui.runsCollapsed;
      saveFlag(RUNS_COLLAPSED_KEY, ui.runsCollapsed);
      syncRunsPanelState();
    };

    document.getElementById('missions-panel-toggle')?.addEventListener('click', () => {
      toggleRunsCollapsed();
    });

    document.querySelector('#missions-list-col .runs-panel-head')?.addEventListener('click', (e) => {
      if (!ui.runsCollapsed) return;
      if (e.target.closest('#missions-panel-toggle')) return;
      toggleRunsCollapsed(false);
    });

    document.getElementById('mtl-search')?.addEventListener('input', (e) => {
      ui.logQuery = e.currentTarget.value || '';
      syncDslAssist();
      clearTimeout(logSearchTimer);
      logSearchTimer = setTimeout(() => {
        applyLogFilter();
      }, 220);
    });

    document.getElementById('mtl-search')?.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && ui.logQuery) {
        e.preventDefault();
        e.stopPropagation();
        clearDslSearch();
      }
    });

    document.getElementById('missions-dsl-toggle')?.addEventListener('click', () => {
      ui.dslOpen = !ui.dslOpen;
      syncDslPanel();
      if (ui.dslOpen) document.getElementById('mtl-search')?.focus();
    });

    document.getElementById('mtl-dsl-clear')?.addEventListener('click', clearDslSearch);
    const tabBtns = [...document.querySelectorAll('[data-mission-tab]')];
    for (const btn of tabBtns) {
      btn.addEventListener('click', () => setMissionTab(btn.dataset.missionTab));
      btn.addEventListener('keydown', (e) => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
        e.preventDefault();
        const next = tabBtns[(tabBtns.indexOf(btn) + (e.key === 'ArrowRight' ? 1 : tabBtns.length - 1)) % tabBtns.length];
        setMissionTab(next.dataset.missionTab);
        next.focus();
      });
    }

    for (const chip of document.querySelectorAll('#mtl-dsl-chips [data-dsl]')) {
      chip.addEventListener('click', () => {
        const tok = chip.dataset.dsl || '';
        const inp = document.getElementById('mtl-search');
        const parts = String(ui.logQuery ?? '').trim().split(/\s+/).filter(Boolean);
        const idx = parts.findIndex((p) => p.toLowerCase() === tok.toLowerCase());
        if (idx >= 0) parts.splice(idx, 1);
        else parts.push(tok);
        ui.logQuery = parts.join(' ');
        if (inp) inp.value = ui.logQuery;
        syncDslAssist();
        applyLogFilter();
      });
    }

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && ui.stopConfirmId && ui.visible) {
        clearStopConfirm();
        render();
      }
    });

    for (const btn of document.querySelectorAll('[data-mtl-kind]')) {
      btn.addEventListener('click', () => {
        ui.logKind = btn.dataset.mtlKind || 'all';
        syncSegmented('mtl-kind', ui.logKind);
        applyLogFilter();
      });
    }

    const openNewMission = () => {
      const projects = getProjects() ?? [];
      const slug = getProjectFilter();
      const proj = slug ? projects.find((p) => p.slug === slug) || null : null;
      openMissionDialog(proj, { allowGlobal: projects.length === 0 });
    };

    document.getElementById('missions-new-btn')?.addEventListener('click', openNewMission);
    document.getElementById('missions-empty-new-btn')?.addEventListener('click', openNewMission);
    document.getElementById('missions-new-scout-btn')?.addEventListener('click', () => openNewScoutDialog());

    const chatForm = document.getElementById('missions-chat-form');
    const chatInput = document.getElementById('missions-chat-input');
    chatAttachments = attachComposerEnhancements({
      el,
      showBanner,
      dropZoneEl: chatForm,
      textarea: chatInput,
      chipsEl: document.getElementById('missions-chat-chips'),
      fileInputEl: document.getElementById('missions-chat-file-input'),
      attachFileBtn: document.getElementById('missions-chat-attach-file'),
      attachPathBtn: document.getElementById('missions-chat-attach-path'),
      pathPickerEl: document.getElementById('missions-chat-picker'),
      getScope: () => ({ project: currentRun?.project || '', cwd: currentRun?.cwd || '' }),
      onOpenFile,
    });
    chatInput?.addEventListener('input', () => {
      if (ui.chatBoundId) drafts.set(ui.chatBoundId, chatInput.value);
    });
    bindImeSafeEnterSubmit(chatInput, chatForm);
    chatForm?.addEventListener('submit', (e) => {
      e.preventDefault();
      void submitChatPayload(chatInput?.value || '');
    });
  }

  function setVisible(visible, opts = {}) {
    ui.visible = Boolean(visible);
    if (!ui.visible) {
      timeline?.detach();
      if (changes?.isVisible()) changes.hide();
      ui.changesFor = '';
    } else if (opts.render !== false) {
      render();
    }
  }

  function selectRun(id) {
    if (!id) return;
    clearStopConfirm();
    ui.selectedId = id;
    ui.pinnedSelectedId = id;
    ui.kindFilter = 'all';
    ui.statusFilter = 'all';
    ui.profileFilter = '';
    ui.search = '';
    syncSegmented('missions-kind', 'all');
    syncStatusTabs('all');
    const searchEl = document.getElementById('missions-search');
    if (searchEl) searchEl.value = '';
    render();
  }

  function insertIntoChat(text) {
    const input = document.getElementById('missions-chat-input');
    const form = document.getElementById('missions-chat-form');
    if (!input || !form || form.hidden) return false;
    const cur = input.value.trim();
    input.value = cur ? `${cur}\n\n${text}` : text;
    if (ui.chatBoundId) drafts.set(ui.chatBoundId, input.value);
    input.focus();
    return true;
  }

  function optimisticMarkAnswered(items) {
    if (!Array.isArray(items) || !items.length) return;
    const byId = new Map(items.map((it) => [it.question_id, it]));
    const nowIso = new Date().toISOString();
    for (const [runId, data] of resumeCache.entries()) {
      if (!data) continue;
      const pending = Array.isArray(data.pending_questions) ? data.pending_questions : [];
      const answered = Array.isArray(data.answered_questions) ? data.answered_questions : [];
      let changed = false;
      const nextPending = [];
      const moved = [];
      for (const q of pending) {
        const match = byId.get(q.question_id);
        if (match) {
          changed = true;
          moved.push({
            ...q,
            answer_choice: match.choice || (match.isClarify ? 'Clarify' : 'Answered'),
            answer_words: match.words || '',
            answered_at: nowIso,
          });
        } else {
          nextPending.push(q);
        }
      }
      if (changed) {
        data.pending_questions = nextPending;
        data.answered_questions = [...moved, ...answered];
        if (currentRun?.id === runId && ui.visible) {
          const panel = document.getElementById('missions-resume-panel');
          if (panel) paintResumeCard(panel, currentRun, data);
        }
      }
    }
  }

  function optimisticWithdraw(ids) {
    if (!Array.isArray(ids) || !ids.length) return;
    const idSet = new Set(ids);
    for (const [runId, data] of resumeCache.entries()) {
      if (!data || !Array.isArray(data.pending_questions)) continue;
      const nextPending = data.pending_questions.filter((q) => !idSet.has(q.question_id));
      if (nextPending.length !== data.pending_questions.length) {
        data.pending_questions = nextPending;
        if (currentRun?.id === runId && ui.visible) {
          const panel = document.getElementById('missions-resume-panel');
          if (panel) paintResumeCard(panel, currentRun, data);
        }
      }
    }
  }

  return {
    bindEvents,
    render,
    updateNavBadge,
    setVisible,
    selectRun,
    insertIntoChat,
    optimisticMarkAnswered,
    optimisticWithdraw,
    setRunsCollapsed(collapsed) {
      ui.runsCollapsed = Boolean(collapsed);
      syncRunsPanelState();
    },
    invalidateResume(opts = {}) {
      if (opts.silent && ui.visible && currentRun && currentRun.kind === 'mission') {
        const curId = currentRun.id;
        for (const k of [...resumeCache.keys()]) {
          if (k !== curId) resumeCache.delete(k);
        }
        renderSessionResume(currentRun, { force: true, silent: true });
        return;
      }
      resumeCache.clear();
      if (ui.visible && currentRun) renderSessionResume(currentRun, { force: true, silent: Boolean(opts.silent) });
    },
  };
}
