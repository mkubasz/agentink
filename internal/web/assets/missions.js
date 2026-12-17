/* Dedicated Missions view: unified live tracker for standalone agents,
   project missions, and Scout expeditions, with an inline INK-8 live
   activity timeline. */

import { setChildren } from '/assets/core/dom.js';
import { attachComposerEnhancements } from '/assets/attachments.js';
import { renderMarkdown } from '/assets/markdown.js';
import { bindImeSafeEnterSubmit, createTimelineView, permissionQuickActions } from '/assets/mission-timeline.js';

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
    reopenMission,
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
  } = deps;

  const ui = {
    kindFilter: 'all',
    statusFilter: 'all',
    search: '',
    logQuery: '',
    logKind: 'all',
    selectedId: '',
    chatBoundId: '',
    visible: false,
    promptOpenFor: '',
  };

  const drafts = new Map();
  const sendingIds = new Set();
  const resumeCache = new Map();
  let resumeFetchSeq = 0;
  let logSearchTimer = null;
  let currentRun = null;

  let timeline = null;
  let chatAttachments = null;

  function ensureTimeline() {
    if (timeline) return timeline;
    timeline = createTimelineView({
      el,
      showBanner,
      listEl: document.getElementById('mtl-list'),
      stateEl: document.getElementById('mtl-state'),
      liveEl: document.getElementById('mtl-live'),
      deleteBtn: document.getElementById('mtl-delete-btn'),
      matchCountEl: document.getElementById('mtl-match-count'),
      onOpenFile,
      onOpenCode,
    });
    return timeline;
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
      activity_label: activityText,
      created_at: m.created_at || '',
      updated_at: m.updated_at || m.created_at || '',
      finished_at: m.finished_at || '',
      exit_code: m.exit_code,
      reason: m.reason || '',
      is_active: active,
      is_waiting: waiting || needsPerm,
      needs_permission: needsPerm,
      agent_session_id: m.agent_session_id || '',
      can_focus: m.status === 'running' && Boolean(getHubStatus()?.agent_launch_enabled) && m.runtime_kind !== 'external',
      can_send: m.status === 'running' && Boolean(getHubStatus()?.agent_launch_enabled) && m.runtime_kind !== 'external',
      can_stop: active && Boolean(getHubStatus()?.agent_launch_enabled),
      can_reopen: !active && Boolean(getHubStatus()?.agent_launch_enabled),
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

  function filterRuns(all) {
    const projFilter = getProjectFilter();
    const q = ui.search.trim().toLowerCase();

    return all.filter((r) => {
      if (projFilter && r.project !== projFilter) return false;
      if (ui.kindFilter !== 'all' && r.kind !== ui.kindFilter) return false;
      if (ui.statusFilter === 'active' && !r.is_active) return false;
      if (ui.statusFilter === 'waiting' && !r.is_waiting) return false;
      if (ui.statusFilter === 'ended' && r.is_active) return false;
      if (q) {
        const hay = [r.title, r.prompt, r.id, r.project || 'global', r.cwd, r.profile, r.model, r.workflow, r.spec_id, r.status]
          .join(' ')
          .toLowerCase();
        if (!hay.includes(q)) return false;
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

  function renderHeaderStats(all) {
    const statsEl = document.getElementById('missions-header-stats');
    if (!statsEl) return;
    const active = all.filter((r) => r.is_active).length;
    const waiting = all.filter((r) => r.is_waiting).length;
    const missionsCount = all.filter((r) => r.kind === 'mission').length;
    const scoutsCount = all.filter((r) => r.kind === 'scout').length;

    setChildren(
      statsEl,
      el('span', { class: `pill ${active > 0 ? 'pill-agent' : 'pill-muted'}` }, `${active} active`),
      waiting > 0 ? el('span', { class: 'pill pill-warn' }, `${waiting} waiting`) : null,
      el('span', { class: 'pill pill-muted' }, `${missionsCount} missions`),
      scoutsCount > 0 ? el('span', { class: 'pill pill-muted' }, `${scoutsCount} scout`) : null,
    );
  }

  function renderFeedItem(run) {
    const selected = run.id === ui.selectedId;
    const statusText = run.activity_label || run.status;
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
            if (changed) {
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
        ),
      ),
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
    const delBtn = document.getElementById('mtl-delete-btn');

    if (!emptyEl || !cardEl || !headEl) return;

    if (!run) {
      currentRun = null;
      emptyEl.hidden = false;
      cardEl.hidden = true;
      const titleNode = emptyEl.querySelector('.empty-title');
      if (titleNode) {
        titleNode.textContent = allCount === 0 ? 'No agent missions yet.' : 'No missions match the current filters.';
      }
      syncChatComposer(null);
      ensureTimeline().detach();
      return;
    }

    currentRun = run;
    emptyEl.hidden = true;
    cardEl.hidden = false;

    const actions = [];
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
          'Focus in Rex',
        ),
      );
    }
    if (run.can_stop) {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-danger btn-xs',
            onClick: () => {
              if (run.kind === 'scout') void stopExpedition(run.id);
              else void stopMission(run.id);
            },
          },
          'Stop',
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
          run.agent_session_id ? 'Resume session' : 'Reopen',
        ),
      );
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
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => void openSpecDialog(run.project, run.spec_id),
          },
          `Open ${run.spec_id}`,
        ),
      );
    }
    if (typeof openKnowledgeGraph === 'function') {
      const scope =
        run.kind === 'scout'
          ? { project: run.project, scopeKind: 'scout', scoutId: run.id }
          : { project: run.project, scopeKind: 'mission', missionId: run.id };
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => openKnowledgeGraph(scope),
          },
          run.kind === 'scout' ? 'Scout Graph' : 'Mission Graph',
        ),
      );
    }
    if (typeof openBusinessReport === 'function') {
      const scope =
        run.kind === 'scout'
          ? { project: run.project, scopeKind: 'scout', scoutId: run.id }
          : { project: run.project, scopeKind: 'mission', missionId: run.id };
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => openBusinessReport(scope),
          },
          'Business Report',
        ),
      );
    }
    if (run.has_timeline) {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () =>
              openTimelineModal(run.id, `${run.kind === 'scout' ? 'Scout' : 'Mission'} — ${run.title}`, run.prompt.slice(0, 160), {
                canSend: run.can_send,
                live: run.is_active,
                kind: run.kind,
                profile: run.profile,
                project: run.project,
                cwd: run.cwd,
                activityTool: run.activity_tool,
                awaitingPermission: run.needs_permission,
              }),
          },
          'Pop-out modal',
        ),
      );
    }

    const questions = linkedQuestionsFor(run);
    const metaItems = [
      el('span', { class: `pill ${run.kind === 'scout' ? 'pill-rec' : 'pill-muted'}` }, run.kind === 'scout' ? 'Scout Expedition' : run.workflow),
      el('span', { class: `pill ${runStatusPillClass(run)}` }, run.status),
      el('span', { class: 'pill pill-muted' }, run.project ? projectNameFor(run.project) : 'Global (no project)'),
      el('span', { class: 'pill pill-agent' }, `${run.profile}${run.model ? ` · ${run.model}` : ''}${run.effort ? ` · ${run.effort}` : ''}`),
      run.spec_id ? el('span', { class: 'pill pill-rec' }, run.spec_id) : null,
      run.exit_code !== null && run.exit_code !== undefined ? el('span', { class: 'mono-meta' }, `exit ${run.exit_code}`) : null,
    ];

    const timeBits = [];
    if (run.created_at) timeBits.push(`Started ${fmtDateTime(run.created_at)}`);
    if (run.finished_at) timeBits.push(`Ended ${fmtDateTime(run.finished_at)}`);
    if (run.cwd) timeBits.push(`cwd: ${run.cwd}`);
    timeBits.push(`id: ${run.id}`);

    const promptBlock = run.prompt
      ? el(
          'details',
          {
            class: 'missions-prompt-details',
            open: ui.promptOpenFor === run.id || run.prompt.length <= 220,
            onToggle: (e) => {
              ui.promptOpenFor = e.currentTarget.open ? run.id : '';
            },
          },
          el('summary', {}, 'Mission prompt / brief'),
          el('div', { class: 'missions-prompt-text md-prose' }, ...renderMarkdown(el, run.prompt, { onOpenFile, onOpenCode })),
        )
      : null;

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

    setChildren(
      headEl,
      el(
        'div',
        { class: 'missions-detail-top' },
        el('h2', { class: 'missions-detail-title' }, run.title),
        el('div', { class: 'missions-detail-actions' }, ...actions),
      ),
      el('div', { class: 'meta-row missions-detail-meta' }, ...metaItems),
      el('div', { class: 'mono-meta missions-detail-submeta' }, timeBits.join(' · ')),
      run.reason ? el('div', { class: 'form-error missions-detail-reason', role: 'status' }, run.reason) : null,
      questionsBlock,
      promptBlock,
    );

    syncChatComposer(run);
    renderSessionResume(run);

    const tl = ensureTimeline();
    if (!ui.visible) {
      tl.detach();
      return;
    }

    if (!run.has_timeline) {
      tl.detach();
      if (stateEl) stateEl.hidden = true;
      if (liveEl) liveEl.textContent = 'not launched';
      if (delBtn) delBtn.hidden = true;
      listEl?.replaceChildren(
        el('li', { class: 'timeline-empty mono-meta' }, 'This Scout expedition is still planned. Launch it in Scout to stream its live activity here.'),
      );
      return;
    }

    if (delBtn) delBtn.hidden = false;
    tl.attach(run.id, { live: run.is_active });
    tl.setFilter(ui.logQuery, ui.logKind);
  }

  function resetLogSearch() {
    ui.logQuery = '';
    ui.logKind = 'all';
    const inp = document.getElementById('mtl-search');
    if (inp) inp.value = '';
    syncSegmented('mtl-kind', 'all');
    timeline?.setFilter('', 'all');
  }

  function renderResumeQuestionItem(q, isPending) {
    const choiceText = q.answer_label || q.answer_words || q.answer_choice || '';
    return el(
      'li',
      { class: `resume-q-item ${isPending ? 'is-pending' : 'is-answered'}` },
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
          q.domain ? el('span', { class: 'pill pill-muted' }, `domain:${q.domain}`) : null,
          q.impact ? el('span', { class: 'pill pill-muted' }, `impact:${q.impact}`) : null,
          el('span', { class: 'mono-meta resume-q-time' }, fmtShortTime(q.answered_at || q.asked_at)),
        ),
        el('div', { class: 'resume-q-title' }, q.title || q.question_id),
        !isPending && choiceText
          ? el('div', { class: 'resume-q-answer mono-meta' }, `→ ${choiceText}`)
          : null,
      ),
    );
  }

  function paintResumeCard(panel, run, data) {
    const w = data.where_left_off || {};
    const pending = data.pending_questions || [];
    const answered = data.answered_questions || [];

    const statsRow = el(
      'div',
      { class: 'resume-stats-row' },
      el('span', { class: `pill ${w.waiting_for_owner ? 'pill-warn' : 'pill-agent'}` }, w.resume_headline || run.status),
      el('span', { class: 'mono-meta' }, `${w.turns || 0} turns · ${w.tool_calls || 0} tools${w.tool_failures ? ` · ${w.tool_failures} failed` : ''}`),
      data.spec
        ? el('span', { class: 'pill pill-rec' }, `${data.spec.id}: ${data.spec.column} (${data.spec.tasks_done}/${data.spec.tasks_total})`)
        : null,
    );

    const lastReplyBlock = w.last_agent_reply
      ? el(
          'details',
          { class: 'resume-last-reply', open: w.last_agent_reply.length <= 240 },
          el('summary', {}, 'Ostatnia odpowiedź agenta / Last agent reply'),
          el('p', { class: 'resume-reply-text' }, w.last_agent_reply),
        )
      : null;

    const pendingCol = el(
      'div',
      { class: 'resume-q-col' },
      el('h3', { class: 'resume-q-heading' }, `Otwarte pytania / Pending (${pending.length})`),
      pending.length
        ? el('ul', { class: 'resume-q-list', role: 'list' }, ...pending.map((q) => renderResumeQuestionItem(q, true)))
        : el('p', { class: 'mono-meta resume-q-empty' }, 'Brak otwartych pytań dla tej sesji.'),
    );

    const answeredCol = el(
      'div',
      { class: 'resume-q-col' },
      el('h3', { class: 'resume-q-heading' }, `Odpowiedziane / Answered (${answered.length})`),
      answered.length
        ? el('ul', { class: 'resume-q-list', role: 'list' }, ...answered.map((q) => renderResumeQuestionItem(q, false)))
        : el('p', { class: 'mono-meta resume-q-empty' }, 'Brak rozstrzygniętych pytań w tej sesji.'),
    );

    setChildren(
      panel,
      el(
        'div',
        { class: 'resume-card-head' },
        el('span', { class: 'section-heading' }, 'Powrót do sesji / Session Resume'),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              resumeCache.delete(run.id);
              renderSessionResume(run);
            },
          },
          'Refresh summary',
        ),
      ),
      statsRow,
      lastReplyBlock,
      el('div', { class: 'resume-q-grid' }, pendingCol, answeredCol),
    );
  }

  function renderSessionResume(run) {
    const panel = document.getElementById('missions-resume-panel');
    if (!panel) return;
    if (!run || run.kind !== 'mission') {
      panel.hidden = true;
      panel.replaceChildren();
      return;
    }

    panel.hidden = false;
    const cached = resumeCache.get(run.id);
    if (cached) {
      paintResumeCard(panel, run, cached);
      return;
    }

    panel.replaceChildren(el('p', { class: 'mono-meta' }, 'Loading session summary & linked decisions…'));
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
        panel.hidden = true;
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
      ? permissionQuickActions(run.profile, run.activity_tool, run.activity_detail)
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
        hintEl.textContent = 'Start inkd with --enable-agent-launch to send chat replies.';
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

  function render() {
    const all = buildAllRuns();
    renderNavBadge(all);
    renderHeaderStats(all);

    const filtered = filterRuns(all);
    const metaEl = document.getElementById('missions-list-meta');
    if (metaEl) {
      metaEl.textContent = `Showing ${filtered.length} of ${all.length} run${all.length === 1 ? '' : 's'}`;
    }

    if (filtered.length > 0 && !filtered.some((r) => r.id === ui.selectedId)) {
      ui.selectedId = filtered[0].id;
    }
    const selected = filtered.find((r) => r.id === ui.selectedId) || null;

    const feedEl = document.getElementById('missions-feed');
    if (feedEl) {
      if (!filtered.length) {
        feedEl.replaceChildren(
          el(
            'li',
            { class: 'missions-feed-empty mono-meta' },
            all.length === 0 ? 'No missions launched yet.' : 'No runs match the active filters.',
          ),
        );
      } else {
        feedEl.replaceChildren(...filtered.map(renderFeedItem));
      }
    }

    renderDetail(selected, all.length);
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

    for (const btn of document.querySelectorAll('[data-missions-status]')) {
      btn.addEventListener('click', () => {
        ui.statusFilter = btn.dataset.missionsStatus || 'all';
        syncSegmented('missions-status', ui.statusFilter);
        render();
      });
    }

    document.getElementById('missions-search')?.addEventListener('input', (e) => {
      ui.search = e.currentTarget.value || '';
      render();
    });

    document.getElementById('mtl-search')?.addEventListener('input', (e) => {
      ui.logQuery = e.currentTarget.value || '';
      clearTimeout(logSearchTimer);
      logSearchTimer = setTimeout(() => {
        ensureTimeline().setFilter(ui.logQuery, ui.logKind);
      }, 220);
    });

    for (const btn of document.querySelectorAll('[data-mtl-kind]')) {
      btn.addEventListener('click', () => {
        ui.logKind = btn.dataset.mtlKind || 'all';
        syncSegmented('mtl-kind', ui.logKind);
        ensureTimeline().setFilter(ui.logQuery, ui.logKind);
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

  function setVisible(visible) {
    ui.visible = Boolean(visible);
    if (!ui.visible) {
      timeline?.detach();
    } else {
      render();
    }
  }

  function selectRun(id) {
    if (!id) return;
    ui.selectedId = id;
    ui.kindFilter = 'all';
    ui.statusFilter = 'all';
    ui.search = '';
    syncSegmented('missions-kind', 'all');
    syncSegmented('missions-status', 'all');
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

  return {
    bindEvents,
    render,
    setVisible,
    selectRun,
    insertIntoChat,
    invalidateResume() {
      resumeCache.clear();
      if (ui.visible && currentRun) renderSessionResume(currentRun);
    },
  };
}
