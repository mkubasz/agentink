import { ScoutPixiMap } from '/assets/scout-map.js';

const STATUS_LABELS = {
  planned: 'Planned',
  running: 'Running',
  paused: 'Paused',
  done: 'Completed',
  stopped: 'Stopped',
  failed: 'Failed',
};

const WP_STATUS_LABELS = {
  pending: 'Pending',
  active: 'In progress',
  done: 'Explored',
  blocked: 'Blocked',
};

const CATEGORY_LABELS = {
  browser: 'Browser',
  search: 'Search',
  academic: 'Papers / Code',
  custom: 'Custom',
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

export function createScoutController(deps) {
  const { apiFetch, el: rawEl, renderMarkdown, showBanner, getProjects, getHubStatus, copyText, openQuestionDialog, openTimeline } = deps;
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

  function render() {
    updateNavBadge();
    const panel = document.getElementById('view-scout');
    if (!panel || panel.hidden) return;

    ensurePixiMap();
    const exp = getActiveExpedition();
    if (scoutState.pixiMap) {
      scoutState.pixiMap.setExpedition(exp, scoutState.selectedWaypointId);
    }

    renderTopSummary(exp);
    renderMapToolbar(exp);
    renderTrailChips(exp);
    renderScoutQuestions(exp);
    renderScholarPlan(exp);
    renderReportPanel(exp);
    renderSandboxPanel(exp);
    renderSidebarList(exp);
    renderLoadoutSummary(exp);
    renderJournal(exp);

    if (document.getElementById('scout-equipment-dialog')?.open) {
      renderEquipmentDialogBody();
    }
  }

  function renderTopSummary(exp) {
    const eqBtnLabel = document.getElementById('scout-equip-btn-label');
    if (eqBtnLabel) {
      const enabledCount = scoutState.equipment.filter((i) => i.enabled).length;
      eqBtnLabel.textContent = `Equipment (${enabledCount}/${scoutState.equipment.length})`;
    }

    const stats = document.getElementById('scout-header-stats');
    if (!stats) return;
    const running = scoutState.expeditions.filter((e) => e.status === 'running').length;
    const done = scoutState.expeditions.filter((e) => e.status === 'done').length;
    stats.replaceChildren(
      el('span', { class: 'pill pill-agent' }, `Active: ${running}`),
      el('span', { class: 'pill pill-ok' }, `Completed: ${done}`),
      exp ? el('span', { class: 'pill pill-muted' }, `Selected: ${STATUS_LABELS[exp.status] || exp.status}`) : '',
    );
  }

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
        el(
          'button',
          { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void handleFocusExpedition(exp.id) },
          'Focus in Rex',
        ),
        el(
          'button',
          { type: 'button', class: 'btn btn-danger btn-xs', onClick: () => void handleStopExpedition(exp.id) },
          'Stop',
        ),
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
      el(
        'button',
        { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void openPreviewDialog(exp.id) },
        'Brief / CLI Preview',
      ),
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

  function renderTrailChips(exp) {
    const host = document.getElementById('scout-trail-chips');
    if (!host) return;
    if (!exp?.waypoints?.length) {
      host.replaceChildren();
      return;
    }

    host.replaceChildren(
      ...exp.waypoints.map((wp, idx) =>
        el(
          'button',
          {
            type: 'button',
            class: `scout-wp-chip is-${wp.status} ${wp.id === scoutState.selectedWaypointId ? 'is-selected' : ''}`,
            'aria-pressed': String(wp.id === scoutState.selectedWaypointId),
            onClick: () => {
              scoutState.selectedWaypointId = wp.id;
              scoutState.openWaypoints.add(wp.id);
              render();
            },
          },
          [
            el('span', { class: 'scout-wp-idx' }, String(idx + 1)),
            el('span', {}, wp.title),
            wp.sources_count > 0 ? el('span', { class: 'scout-wp-src' }, `${wp.sources_count} src`) : '',
          ],
        ),
      ),
    );
  }

  function questionsForExpedition(exp) {
    if (!exp) return [];
    const tag = `scout/${exp.id}`;
    const round = `scout-${exp.id}`;
    return scoutState.questions.filter(
      (q) => q.round_id === round || (Array.isArray(q.tags) && q.tags.includes(tag)),
    );
  }

  function isPendingQuestion(q) {
    return q.status !== 'confirmed' && q.status !== 'answered' && q.status !== 'withdrawn';
  }

  function renderScoutQuestions(exp) {
    const host = document.getElementById('scout-questions-panel');
    if (!host) return;
    if (!exp) {
      host.hidden = true;
      host.replaceChildren();
      return;
    }

    const qs = questionsForExpedition(exp);
    const openCount = qs.filter(isPendingQuestion).length;
    host.hidden = false;

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-q-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Expedition Questions & Decisions'),
        openCount > 0
          ? el('span', { class: 'pill pill-danger' }, `Awaiting decision: ${openCount}`)
          : el('span', { class: 'pill pill-muted' }, qs.length > 0 ? `Resolved: ${qs.length}` : 'None open'),
      ]),
    ]);

    if (qs.length === 0) {
      host.replaceChildren(
        head,
        el(
          'p',
          { class: 'mono-meta' },
          `Decision questions sent by the Scout (\`ink scout ask ${exp.id} --title "..." --option "A:..." --option "B:..."\`) will appear here and in the Inbox tab.`,
        ),
      );
      return;
    }

    const list = el(
      'div',
      { class: 'scout-questions-list' },
      qs.map((q) => {
        const pending = isPendingQuestion(q);
        return el('article', { class: `scout-q-card ${pending ? 'is-pending' : 'is-answered'}` }, [
          el('div', { class: 'scout-q-card-main' }, [
            el('div', { class: 'scout-q-card-meta' }, [
              el('span', { class: `pill ${pending ? 'pill-agent' : 'pill-ok'}` }, pending ? 'Needs decision' : 'Answered'),
              q.critical ? el('span', { class: 'pill pill-danger' }, 'CRITICAL') : '',
              el('span', { class: 'mono-meta' }, q.kind),
            ]),
            el('strong', { class: 'scout-q-title' }, q.title),
          ]),
          el(
            'button',
            {
              type: 'button',
              class: `btn ${pending ? 'btn-primary' : 'btn-quiet'} btn-xs`,
              onClick: () => {
                if (typeof openQuestionDialog === 'function') {
                  void openQuestionDialog(q.question_id);
                }
              },
            },
            pending ? 'Decide' : 'View',
          ),
        ]);
      }),
    );

    host.replaceChildren(head, list);
  }

  function renderScholarPlan(exp) {
    const host = document.getElementById('scout-scholar-plan');
    if (!host) return;

    if (!exp) {
      host.replaceChildren(
        el('div', { class: 'empty-state' }, [
          el('p', { class: 'empty-title' }, 'Ready for deep research?'),
          el(
            'p',
            { class: 'mono-meta' },
            'Set a topic (e.g. “tokenizer from scratch”), equip the Scout with agent-browser and search tools, and the Scholar will chart a trail on the map.',
          ),
          el(
            'button',
            { type: 'button', class: 'btn btn-primary', onClick: openNewExpeditionDialog },
            '+ Plan first expedition',
          ),
        ]),
      );
      return;
    }

    if (scoutState.editingPlan) {
      renderScholarPlanEditor(host, exp);
      return;
    }

    const waypoints = exp.waypoints || [];
    const doneCount = waypoints.filter((w) => w.status === 'done').length;
    const activeWp = waypoints.find((w) => w.status === 'active');
    const allStepsOpen = waypoints.length > 0 && waypoints.every((w) => scoutState.openWaypoints.has(w.id));

    const togglePlanBtn = el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        'aria-expanded': String(!scoutState.planCollapsed),
        onClick: () => {
          scoutState.planCollapsed = !scoutState.planCollapsed;
          saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, scoutState.planCollapsed);
          renderScholarPlan(exp);
        },
      },
      scoutState.planCollapsed ? 'Show plan' : 'Hide plan',
    );

    const toggleAllStepsBtn = !scoutState.planCollapsed && waypoints.length > 0
      ? el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-expanded': String(allStepsOpen),
            onClick: () => {
              if (allStepsOpen) {
                scoutState.openWaypoints.clear();
              } else {
                for (const wp of waypoints) {
                  scoutState.openWaypoints.add(wp.id);
                }
              }
              renderScholarPlan(exp);
            },
          },
          allStepsOpen ? 'Collapse steps' : 'Expand steps',
        )
      : '';

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Scholar Plan (Supervisor)'),
        el('span', { class: 'pill pill-muted' }, `${doneCount}/${waypoints.length} waypoints`),
        activeWp ? el('span', { class: 'pill pill-agent' }, `Active: ${activeWp.title}`) : '',
      ]),
      el('div', { class: 'scout-wp-card-actions' }, [
        toggleAllStepsBtn,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              scoutState.planCollapsed = false;
              saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, false);
              scoutState.editingPlan = true;
              scoutState.planNoteDraft = exp.scholar_note || '';
              scoutState.planDraft = waypoints.map((w) => ({ ...w }));
              renderScholarPlan(exp);
            },
          },
          'Edit plan',
        ),
        togglePlanBtn,
      ]),
    ]);

    const objectiveBlock = exp.objective
      ? el('div', { class: 'scout-objective-box md-prose' }, [
          el('span', { class: 'scout-step-sublabel' }, 'Expedition objective'),
          ...renderMarkdown(exp.objective),
        ])
      : '';

    const brief = exp.scholar_note
      ? el('div', { class: 'scout-scholar-brief md-prose' }, renderMarkdown(exp.scholar_note))
      : '';

    const list = el(
      'div',
      { class: 'scout-waypoint-list' },
      waypoints.map((wp, idx) => {
        const isSel = wp.id === scoutState.selectedWaypointId;
        const isOpen = scoutState.openWaypoints.has(wp.id);
        const detailsNode = el(
          'details',
          {
            class: `scout-wp-details is-${wp.status} ${isSel ? 'is-selected' : ''}`,
          },
          [
            el('summary', { class: 'scout-wp-summary' }, [
              el('span', { class: 'scout-wp-summary-idx' }, `${idx + 1}.`),
              el('span', { class: 'scout-wp-summary-title' }, wp.title),
              el('span', { class: 'scout-wp-summary-meta' }, [
                el('span', { class: `pill ${wpPillClass(wp.status)}` }, WP_STATUS_LABELS[wp.status] || wp.status),
                el('code', { class: 'md-code' }, wp.id),
                wp.sources_count > 0 ? el('span', { class: 'mono-meta' }, `${wp.sources_count} sources`) : '',
                wp.note ? el('span', { class: 'pill pill-muted' }, 'note') : '',
              ]),
            ]),
            el('div', { class: 'scout-wp-body' }, [
              wp.goal
                ? el('div', { class: 'scout-wp-goal-md md-prose' }, [
                    el('span', { class: 'scout-step-sublabel' }, 'Waypoint goal'),
                    ...renderMarkdown(wp.goal),
                  ])
                : '',
              wp.note
                ? el('div', { class: 'scout-wp-note-md md-prose' }, [
                    el('span', { class: 'scout-step-sublabel' }, 'Scout findings'),
                    ...renderMarkdown(wp.note),
                  ])
                : el('p', { class: 'mono-meta' }, 'No notes for this waypoint yet.'),
              el('div', { class: 'scout-wp-body-foot' }, [
                wp.updated_at ? el('span', { class: 'mono-meta' }, `Updated: ${fmtTime(wp.updated_at)}`) : el('span', {}),
                el('div', { class: 'scout-wp-card-actions' }, [
                  wp.status !== 'active'
                    ? el(
                        'button',
                        {
                          type: 'button',
                          class: 'btn btn-quiet btn-xs',
                          onClick: () => void handleWaypointStatus(exp.id, wp.id, 'active'),
                        },
                        'Start',
                      )
                    : '',
                  wp.status !== 'done'
                    ? el(
                        'button',
                        {
                          type: 'button',
                          class: 'btn btn-quiet btn-xs',
                          onClick: () => void handleWaypointStatus(exp.id, wp.id, 'done'),
                        },
                        'Done',
                      )
                    : '',
                  wp.status !== 'blocked'
                    ? el(
                        'button',
                        {
                          type: 'button',
                          class: 'btn btn-quiet btn-xs',
                          onClick: () => void handleWaypointStatus(exp.id, wp.id, 'blocked'),
                        },
                        'Blocked',
                      )
                    : '',
                ]),
              ]),
            ]),
          ],
        );
        detailsNode.open = isOpen;
        detailsNode.addEventListener('toggle', () => {
          if (detailsNode.open) {
            scoutState.openWaypoints.add(wp.id);
            scoutState.selectedWaypointId = wp.id;
          } else {
            scoutState.openWaypoints.delete(wp.id);
          }
          if (toggleAllStepsBtn) {
            const allNow = waypoints.every((w) => scoutState.openWaypoints.has(w.id));
            toggleAllStepsBtn.setAttribute('aria-expanded', String(allNow));
            toggleAllStepsBtn.textContent = allNow ? 'Collapse steps' : 'Expand steps';
          }
        });
        return detailsNode;
      }),
    );

    const bodyWrap = el('div', { class: 'scout-plan-body' }, [objectiveBlock, brief, list]);
    if (scoutState.planCollapsed) {
      bodyWrap.setAttribute('hidden', 'until-found');
    }
    bodyWrap.addEventListener('beforematch', () => {
      scoutState.planCollapsed = false;
      saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, false);
      renderScholarPlan(exp);
    });

    const collapsedHint = scoutState.planCollapsed
      ? el(
          'p',
          { class: 'mono-meta scout-collapsed-hint' },
          'Scholar plan is collapsed — click “Show plan” or select a waypoint on the map above to expand.',
        )
      : '';

    host.replaceChildren(head, collapsedHint, bodyWrap);
  }

  function renderScholarPlanEditor(host, exp) {
    const noteArea = el('textarea', {
      id: 'scout-edit-scholar-note',
      class: 'text-area',
      rows: '2',
      value: scoutState.planNoteDraft,
      onInput: (e) => {
        scoutState.planNoteDraft = e.target.value;
      },
    });
    noteArea.value = scoutState.planNoteDraft;

    const rows = scoutState.planDraft.map((wp, idx) => {
      const titleInput = el('input', {
        type: 'text',
        class: 'text-input',
        placeholder: 'Waypoint title',
        value: wp.title,
        onInput: (e) => {
          wp.title = e.target.value;
        },
      });
      const goalInput = el('input', {
        type: 'text',
        class: 'text-input',
        placeholder: 'Waypoint research goal',
        value: wp.goal || '',
        onInput: (e) => {
          wp.goal = e.target.value;
        },
      });

      return el('div', { class: 'scout-plan-edit-row' }, [
        el('span', { class: 'mono-meta' }, `${idx + 1}.`),
        titleInput,
        goalInput,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-label': `Remove waypoint ${idx + 1}`,
            onClick: () => {
              if (scoutState.planDraft.length <= 1) return;
              scoutState.planDraft.splice(idx, 1);
              renderScholarPlanEditor(host, exp);
            },
          },
          '✕',
        ),
      ]);
    });

    const form = el(
      'form',
      {
        class: 'scout-plan-editor',
        onSubmit: async (e) => {
          e.preventDefault();
          try {
            const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/plan`, {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                objective: exp.objective || '',
                scholar_note: scoutState.planNoteDraft,
                equipment_ids: exp.equipment_ids || [],
                waypoints: scoutState.planDraft,
              }),
            });
            scoutState.activeDetail = updated;
            scoutState.editingPlan = false;
            await refreshData();
            showBanner('Scholar plan updated.');
            render();
          } catch (err) {
            showBanner(`Failed to save plan: ${err.message}`, 'error');
          }
        },
      },
      [
        el('div', { class: 'scout-section-head' }, [
          el('h2', { class: 'section-heading' }, 'Edit Scholar Plan'),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                const n = scoutState.planDraft.length + 1;
                scoutState.planDraft.push({
                  id: `wp-${n}`,
                  title: `Stage ${n}`,
                  goal: '',
                  status: 'pending',
                });
                renderScholarPlanEditor(host, exp);
              },
            },
            '+ Add waypoint',
          ),
        ]),
        el('label', { for: 'scout-edit-scholar-note', class: 'field-label' }, 'Scholar / Supervisor Guidance'),
        noteArea,
        el('div', { class: 'scout-plan-edit-list' }, rows),
        el('div', { class: 'scout-plan-edit-actions' }, [
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                scoutState.editingPlan = false;
                renderScholarPlan(exp);
              },
            },
            'Cancel',
          ),
          el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, 'Save plan'),
        ]),
      ],
    );

    host.replaceChildren(form);
  }

  function renderReportPanel(exp) {
    const host = document.getElementById('scout-report-panel');
    if (!host) return;

    if (!exp) {
      host.replaceChildren();
      return;
    }

    const projects = getProjects();
    const exportControls = [];
    if (exp.has_report && projects.length > 0) {
      const sel = el(
        'select',
        { id: 'scout-export-project', class: 'select-compact', 'aria-label': 'Target export project' },
        projects.map((p) => el('option', { value: p.slug, selected: p.slug === exp.project }, p.name || p.slug)),
      );
      exportControls.push(
        sel,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: async () => {
              try {
                const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/export`, {
                  method: 'POST',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({ project: sel.value }),
                });
                await refreshData();
                showBanner(`Report exported to ${res.project}/${res.path}`);
                render();
              } catch (err) {
                showBanner(`Export failed: ${err.message}`, 'error');
              }
            },
          },
          'Export to project',
        ),
      );
    }

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Expedition Report (Markdown)'),
        exp.has_report ? el('span', { class: 'pill pill-ok' }, 'Saved') : el('span', { class: 'pill pill-muted' }, 'Empty'),
        exp.exported_path ? el('span', { class: 'mono-meta' }, `Exported: ${exp.exported_path}`) : '',
      ]),
      el('div', { class: 'scout-report-actions' }, [
        ...exportControls,
        exp.report_markdown
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => void copyText(exp.report_markdown, 'Copied Markdown report.'),
              },
              'Copy MD',
            )
          : '',
        exp.report_markdown && !scoutState.editingReport && !scoutState.reportCollapsed
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                'aria-pressed': String(scoutState.reportExpanded),
                onClick: () => {
                  scoutState.reportExpanded = !scoutState.reportExpanded;
                  renderReportPanel(exp);
                },
              },
              scoutState.reportExpanded ? 'Compact' : 'Full height',
            )
          : '',
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              scoutState.reportCollapsed = false;
              saveBoolPref(SCOUT_REPORT_COLLAPSED_KEY, false);
              scoutState.editingReport = !scoutState.editingReport;
              renderReportPanel(exp);
            },
          },
          scoutState.editingReport ? 'Preview' : exp.has_report ? 'Edit report' : 'Write / paste report',
        ),
        !scoutState.editingReport
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                'aria-expanded': String(!scoutState.reportCollapsed),
                onClick: () => {
                  scoutState.reportCollapsed = !scoutState.reportCollapsed;
                  saveBoolPref(SCOUT_REPORT_COLLAPSED_KEY, scoutState.reportCollapsed);
                  renderReportPanel(exp);
                },
              },
              scoutState.reportCollapsed ? 'Show report' : 'Hide report',
            )
          : '',
      ]),
    ]);

    if (scoutState.editingReport) {
      const textarea = el('textarea', {
        id: 'scout-report-input',
        class: 'text-area scout-report-editor',
        rows: '10',
        placeholder: '# Research Report\n\n## Summary\n...',
      });
      textarea.value = exp.report_markdown || '';
      const completeCb = el('input', { type: 'checkbox', id: 'scout-report-complete', checked: true });

      const form = el(
        'form',
        {
          class: 'scout-report-form',
          onSubmit: async (e) => {
            e.preventDefault();
            try {
              const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/report`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                  markdown: textarea.value,
                  complete: completeCb.checked,
                  summary: 'Saved from Scout panel',
                }),
              });
              scoutState.activeDetail = updated;
              scoutState.editingReport = false;
              await refreshData();
              showBanner('Expedition report saved.');
              render();
            } catch (err) {
              showBanner(`Failed to save report: ${err.message}`, 'error');
            }
          },
        },
        [
          el('label', { for: 'scout-report-input', class: 'sr-only' }, 'Markdown report content'),
          textarea,
          el('div', { class: 'scout-report-form-foot' }, [
            el('label', { class: 'checkbox-inline', for: 'scout-report-complete' }, [
              completeCb,
              el('span', {}, 'Mark expedition as completed'),
            ]),
            el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, 'Save report'),
          ]),
        ],
      );
      host.replaceChildren(head, form);
      return;
    }

    const body = exp.report_markdown
      ? el(
          'div',
          { class: `scout-report-prose md-prose ${scoutState.reportExpanded ? 'is-expanded' : ''}` },
          renderMarkdown(exp.report_markdown),
        )
      : el(
          'p',
          { class: 'mono-meta' },
          `The report will appear here automatically once the Scout runs \`ink scout report ${exp.id} --file <report.md>\`, or you can paste it manually.`,
        );

    const wrap = el('div', { class: 'scout-report-body-wrap' }, [body]);
    if (scoutState.reportCollapsed) {
      wrap.setAttribute('hidden', 'until-found');
    }
    wrap.addEventListener('beforematch', () => {
      scoutState.reportCollapsed = false;
      saveBoolPref(SCOUT_REPORT_COLLAPSED_KEY, false);
      renderReportPanel(exp);
    });

    const collapsedHint = scoutState.reportCollapsed
      ? el('p', { class: 'mono-meta scout-collapsed-hint' }, 'Report is collapsed — click “Show report” to expand.')
      : '';

    host.replaceChildren(head, collapsedHint, wrap);
  }

  function renderSandboxPanel(exp) {
    const host = document.getElementById('scout-sandbox-panel');
    if (!host) return;

    if (!exp) {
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
        el('span', { class: `pill ${isReady ? 'pill-ok' : 'pill-muted'}` }, isReady ? 'Ready · Py 3.14 + uv' : 'Not initialized'),
        ...runtimePills,
      ]),
      el('div', { class: 'scout-wp-card-actions' }, [
        isReady && cfg?.marimo_url
          ? el(
              'a',
              {
                class: 'btn btn-quiet btn-xs',
                href: cfg.marimo_url,
                target: '_blank',
                rel: 'noopener noreferrer',
              },
              `Open Marimo (${cfg.marimo_port || 2718})`,
            )
          : '',
        el(
          'button',
          {
            type: 'button',
            class: `btn ${isReady ? 'btn-quiet' : 'btn-primary'} btn-xs`,
            onClick: () => void initSandbox(),
          },
          isReady ? 'Refresh template & report.md' : 'Initialize sandbox (Py 3.14 + Marimo)',
        ),
      ]),
    ]);

    if (!isReady || !cmds) {
      host.replaceChildren(
        head,
        el(
          'p',
          { class: 'mono-meta' },
          'Generate an isolated Python 3.14 workspace (`uv` + `uv_build`) with an interactive Marimo notebook, `Dockerfile`, and NVIDIA OpenShell policy (`openshell-policy.yaml`) to safely implement and verify research findings.',
        ),
      );
      return;
    }

    const cmdRow = (label, value, toastMsg) =>
      el('div', { class: 'scout-sandbox-cmd-row' }, [
        el('span', { class: 'scout-step-sublabel' }, label),
        el('div', { class: 'scout-sandbox-cmd-bar' }, [
          el('code', { class: 'scout-sandbox-cmd-code' }, value),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => void copyText(value, toastMsg),
            },
            'Copy',
          ),
        ]),
      ]);

    const filesList = (sb?.files || []).map((f) => el('code', { class: 'md-code' }, f));

    const details = el('details', { class: 'scout-sandbox-details' }, [
      el('summary', { class: 'scout-wp-summary' }, [
        el('span', { class: 'scout-wp-summary-title' }, 'Sandbox details, files, and openshell-policy.yaml'),
        el('span', { class: 'mono-meta' }, `${filesList.length} files`),
      ]),
      el('div', { class: 'scout-wp-body' }, [
        el('p', { class: 'mono-meta' }, `Workspace: ${cfg.workspace_dir}${cfg.image_tag ? ` · Image: ${cfg.image_tag}` : ''}`),
        filesList.length > 0 ? el('div', { class: 'scout-sandbox-files' }, filesList) : '',
        cmds.build_image_cmd ? cmdRow('1. Build local Docker image', cmds.build_image_cmd, 'Copied docker build command.') : '',
        cmdRow('Forward Marimo port', cmds.forward_cmd, 'Copied openshell forward command.'),
        cmdRow('Connect sandbox shell', cmds.connect_cmd, 'Copied openshell connect command.'),
        cmdRow('Validate policy (offline)', cmds.policy_lint_cmd, 'Copied openshell policy lint command.'),
        cmdRow('Local Marimo preview (uv)', cmds.local_marimo_cmd, 'Copied local uv + marimo command.'),
        sb?.policy_preview
          ? el('div', { class: 'scout-sandbox-policy' }, [
              el('span', { class: 'scout-step-sublabel' }, 'openshell-policy.yaml (Landlock + default-deny egress)'),
              el(
                'pre',
                { class: 'md-pre', role: 'region', 'aria-label': 'OpenShell Policy YAML', tabindex: '0' },
                el('code', { class: 'language-yaml' }, sb.policy_preview),
              ),
            ])
          : '',
      ]),
    ]);

    host.replaceChildren(
      head,
      el('div', { class: 'scout-sandbox-primary' }, [
        cmdRow('Run Marimo in NVIDIA OpenShell container', cmds.create_cmd, 'Copied openshell sandbox create command.'),
      ]),
      details,
    );
  }

  function renderSidebarList(activeExp) {
    const host = document.getElementById('scout-expeditions-list');
    if (!host) return;
    if (scoutState.expeditions.length === 0) {
      host.replaceChildren(el('p', { class: 'mono-meta' }, 'No expeditions saved yet.'));
      return;
    }

    host.replaceChildren(
      ...scoutState.expeditions.map((exp) => {
        const done = (exp.waypoints || []).filter((w) => w.status === 'done').length;
        const total = (exp.waypoints || []).length;
        const openQ = questionsForExpedition(exp).filter(isPendingQuestion).length;
        const isCurrent = activeExp && exp.id === activeExp.id;
        return el(
          'button',
          {
            type: 'button',
            class: `scout-exp-item ${isCurrent ? 'is-active' : ''}`,
            'aria-current': isCurrent ? 'true' : undefined,
            onClick: async () => {
              scoutState.activeId = exp.id;
              scoutState.openWaypoints.clear();
              scoutState.editingPlan = false;
              scoutState.editingReport = false;
              await refreshData();
              render();
            },
          },
          [
            el('div', { class: 'scout-exp-item-top' }, [
              el('strong', {}, exp.topic),
              el('span', { class: `pill ${statusPillClass(exp.status)}` }, STATUS_LABELS[exp.status] || exp.status),
            ]),
            el('div', { class: 'scout-exp-item-meta mono-meta' }, [
              el('span', {}, `${done}/${total} waypoints`),
              el('span', {}, exp.project ? `#${exp.project}` : 'global'),
              openQ > 0 ? el('span', { class: 'pill pill-danger' }, `${openQ} dec.`) : '',
              exp.has_report ? el('span', {}, '• report') : '',
            ]),
          ],
        );
      }),
    );
  }

  function renderLoadoutSummary(exp) {
    const host = document.getElementById('scout-loadout-summary');
    if (!host) return;
    const eqMap = new Map(scoutState.equipment.map((e) => [e.id, e]));
    const ids = exp?.equipment_ids?.length
      ? exp.equipment_ids
      : scoutState.equipment.filter((e) => e.enabled).map((e) => e.id);

    const pills = ids
      .map((id) => eqMap.get(id))
      .filter(Boolean)
      .map((item) => {
        const extra =
          item.id === 'agent-browser' && item.options?.search_engine
            ? ` (${item.options.search_engine})`
            : item.has_token
              ? ' ✓'
              : item.requires_token
                ? ' !'
                : '';
        return el('span', { class: `pill ${item.has_token || !item.requires_token ? 'pill-ok' : 'pill-warn'}` }, `${item.name}${extra}`);
      });

    host.replaceChildren(
      el('div', { class: 'scout-section-head' }, [
        el('h2', { class: 'section-heading' }, 'Expedition Equipment'),
        el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: openEquipmentDialog }, 'Configure'),
      ]),
      pills.length > 0
        ? el('div', { class: 'scout-loadout-pills' }, pills)
        : el('p', { class: 'mono-meta' }, 'No tools equipped.'),
    );
  }

  function renderJournal(exp) {
    const host = document.getElementById('scout-journal-panel');
    if (!host) return;

    if (!exp) {
      host.replaceChildren();
      return;
    }

    const entries = [...(exp.journal || [])].reverse();
    const list = el(
      'ul',
      { class: 'scout-journal-list' },
      entries.map((entry) =>
        el('li', { class: `scout-journal-entry actor-${entry.actor || 'scout'}` }, [
          el('div', { class: 'scout-journal-meta mono-meta' }, [
            el('strong', {}, entry.actor === 'scholar' ? 'Scholar' : entry.actor === 'owner' ? 'Owner' : 'Scout'),
            el('span', {}, fmtTime(entry.at)),
          ]),
          el('div', { class: 'scout-journal-body md-prose' }, renderMarkdown(entry.message)),
        ]),
      ),
    );

    const input = el('input', {
      id: 'scout-note-input',
      type: 'text',
      class: 'text-input',
      placeholder: 'Add Scholar guidance or field note…',
      maxlength: '300',
    });

    const form = el(
      'form',
      {
        class: 'scout-journal-form',
        onSubmit: async (e) => {
          e.preventDefault();
          const msg = input.value.trim();
          if (!msg) return;
          try {
            const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/notes`, {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ actor: 'owner', message: msg, waypoint_id: scoutState.selectedWaypointId }),
            });
            scoutState.activeDetail = updated;
            input.value = '';
            await refreshData();
            render();
          } catch (err) {
            showBanner(`Failed to add note: ${err.message}`, 'error');
          }
        },
      },
      [
        el('label', { for: 'scout-note-input', class: 'sr-only' }, 'Expedition journal note'),
        input,
        el('button', { type: 'submit', class: 'btn btn-quiet btn-xs' }, 'Add'),
      ],
    );

    host.replaceChildren(el('h2', { class: 'section-heading' }, 'Expedition Journal'), form, list);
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

  function openNewExpeditionDialog() {
    const dlg = document.getElementById('scout-new-dialog');
    if (!dlg) return;

    const projSel = document.getElementById('sc-project');
    if (projSel) {
      projSel.replaceChildren(
        el('option', { value: '' }, 'Global expedition (no project)'),
        ...getProjects().map((p) => el('option', { value: p.slug }, `${p.name} (${p.slug})`)),
      );
    }

    const profSel = document.getElementById('sc-profile');
    const hub = getHubStatus();
    const profiles = hub?.agent_profiles || [];
    if (profSel && profiles.length > 0) {
      profSel.replaceChildren(
        ...profiles.map((p) => el('option', { value: p.id }, `${p.label} (${p.id})`)),
      );
    }

    const eqHost = document.getElementById('sc-equipment-checks');
    if (eqHost) {
      eqHost.replaceChildren(
        ...scoutState.equipment.map((item) => {
          const id = `sc-eq-${item.id}`;
          const badge = item.has_token
            ? el('span', { class: 'pill pill-ok' }, `token ${item.token_hint}`)
            : item.requires_token
              ? el('span', { class: 'pill pill-warn' }, 'missing token')
              : el('span', { class: 'pill pill-muted' }, 'ready');
          return el('label', { class: 'scout-eq-check', for: id }, [
            el('input', {
              type: 'checkbox',
              id,
              name: 'equipment',
              value: item.id,
              checked: Boolean(item.enabled),
            }),
            el('span', { class: 'scout-eq-check-text' }, [el('strong', {}, item.name), badge]),
          ]);
        }),
      );
    }

    const errBox = document.getElementById('sc-new-error');
    if (errBox) {
      errBox.hidden = true;
      errBox.textContent = '';
    }

    dlg.showModal();
    document.getElementById('sc-topic')?.focus();
  }

  function openEquipmentDialog() {
    const dlg = document.getElementById('scout-equipment-dialog');
    if (!dlg) return;
    renderEquipmentDialogBody();
    dlg.showModal();
  }

  function renderEquipmentDialogBody() {
    const host = document.getElementById('scout-equipment-list');
    if (!host) return;

    host.replaceChildren(
      ...scoutState.equipment.map((item) => {
        const enabledId = `eq-en-${item.id}`;
        const tokId = `eq-tok-${item.id}`;
        const engId = `eq-eng-${item.id}`;

        const enBox = el('input', {
          type: 'checkbox',
          id: enabledId,
          checked: Boolean(item.enabled),
        });

        const tokInput = el('input', {
          type: 'password',
          id: tokId,
          class: 'text-input',
          autocomplete: 'new-password',
          autocorrect: 'off',
          autocapitalize: 'none',
          spellcheck: 'false',
          placeholder: item.has_token
            ? `Saved (${item.token_hint}) — enter a new one to replace`
            : item.env_var
              ? `Enter token for ${item.env_var}`
              : 'Optional API key',
        });

        const revealBtn = el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-pressed': 'false',
            'aria-label': `Show or hide token for ${item.name}`,
            onClick: () => {
              const show = tokInput.type === 'password';
              tokInput.type = show ? 'text' : 'password';
              revealBtn.setAttribute('aria-pressed', String(show));
              revealBtn.textContent = show ? 'Hide' : 'Show';
            },
          },
          'Show',
        );

        let engineSelect = null;
        if (item.id === 'agent-browser') {
          const curEng = item.options?.search_engine || 'google';
          engineSelect = el(
            'select',
            { id: engId, class: 'select-compact' },
            ['google', 'duckduckgo', 'bing', 'scholar'].map((eng) =>
              el('option', { value: eng, selected: eng === curEng }, eng),
            ),
          );
        }

        const saveItem = async (clearToken = false) => {
          const payload = { enabled: enBox.checked };
          if (clearToken) {
            payload.token = '';
          } else if (tokInput.value.trim() !== '') {
            payload.token = tokInput.value.trim();
          }
          if (engineSelect) {
            payload.options = { ...(item.options || {}), search_engine: engineSelect.value };
          }
          try {
            await apiFetch(`/v1/scout/equipment/${encodeURIComponent(item.id)}`, {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(payload),
            });
            tokInput.value = '';
            await refreshData();
            renderEquipmentDialogBody();
            render();
            showBanner(`Saved equipment: ${item.name}`);
          } catch (err) {
            showBanner(`Failed to save equipment: ${err.message}`, 'error');
          }
        };

        return el('article', { class: 'scout-equip-card' }, [
          el('div', { class: 'scout-equip-head' }, [
            el('label', { class: 'checkbox-inline', for: enabledId }, [
              enBox,
              el('strong', {}, item.name),
            ]),
            el('div', { class: 'scout-equip-badges' }, [
              el('span', { class: 'pill pill-muted' }, CATEGORY_LABELS[item.category] || item.category),
              item.env_var ? el('code', { class: 'md-code' }, item.env_var) : '',
              item.has_token
                ? el('span', { class: 'pill pill-ok' }, `Token ${item.token_hint}`)
                : item.requires_token
                  ? el('span', { class: 'pill pill-warn' }, 'Token required')
                  : el('span', { class: 'pill pill-muted' }, 'No token needed'),
            ]),
          ]),
          item.description ? el('p', { class: 'mono-meta' }, item.description) : '',
          engineSelect
            ? el('div', { class: 'scout-equip-option-row' }, [
                el('label', { for: engId, class: 'field-label' }, 'Default browser search engine'),
                engineSelect,
              ])
            : '',
          el('div', { class: 'scout-equip-token-row' }, [
            el('label', { for: tokId, class: 'sr-only' }, `API token for ${item.name}`),
            tokInput,
            revealBtn,
            el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void saveItem(false) }, 'Save'),
            item.has_token
              ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void saveItem(true) }, 'Clear token')
              : '',
            !item.builtin
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-danger btn-xs',
                    onClick: async () => {
                      try {
                        await apiFetch(`/v1/scout/equipment/${encodeURIComponent(item.id)}`, { method: 'DELETE' });
                        await refreshData();
                        renderEquipmentDialogBody();
                        render();
                      } catch (err) {
                        showBanner(`Delete failed: ${err.message}`, 'error');
                      }
                    },
                  },
                  'Delete',
                )
              : '',
          ]),
        ]);
      }),
    );
  }

  async function openPreviewDialog(id) {
    const dlg = document.getElementById('scout-preview-dialog');
    if (!dlg) return;
    try {
      const prev = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/preview`);
      const cmdEl = document.getElementById('sc-preview-cmd');
      const briefEl = document.getElementById('sc-preview-brief');
      const envEl = document.getElementById('sc-preview-env');
      if (cmdEl) cmdEl.value = prev.command_preview || '(no CLI command for this mode)';
      if (briefEl) briefEl.value = prev.brief_preview || '';
      if (envEl) {
        const names = prev.env_var_names?.length ? prev.env_var_names.join(', ') : 'no extra ENV variables';
        envEl.textContent = `Injected ENV variables (values hidden): ${names}`;
      }
      dlg.showModal();
    } catch (err) {
      showBanner(`Could not load preview: ${err.message}`, 'error');
    }
  }

  function bindEvents() {
    if (scoutState.initialized) return;
    scoutState.initialized = true;

    document.getElementById('scout-new-btn')?.addEventListener('click', openNewExpeditionDialog);
    document.getElementById('scout-equip-btn')?.addEventListener('click', openEquipmentDialog);

    const newForm = document.getElementById('scout-new-form');
    newForm?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const topicEl = document.getElementById('sc-topic');
      const errBox = document.getElementById('sc-new-error');
      const topic = topicEl?.value.trim() || '';
      if (!topic) {
        if (errBox) {
          errBox.textContent = 'Enter a research topic (e.g. tokenizer from scratch).';
          errBox.hidden = false;
        }
        topicEl?.focus();
        return;
      }

      const checkedEquip = Array.from(document.querySelectorAll('#sc-equipment-checks input[name="equipment"]:checked')).map(
        (n) => n.value,
      );
      const runtimeMode = document.querySelector('input[name="sc-runtime"]:checked')?.value || 'rex';
      const maxTurns = Number(document.getElementById('sc-max-turns')?.value || 40);
      const timeoutMin = Number(document.getElementById('sc-timeout-min')?.value || 45);
      const sandboxEnabled = Boolean(document.getElementById('sc-sandbox-enabled')?.checked);
      const marimoPort = Number(document.getElementById('sc-marimo-port')?.value || 2718);

      try {
        const created = await apiFetch('/v1/scout/expeditions', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            topic,
            objective: document.getElementById('sc-objective')?.value.trim() || '',
            project: document.getElementById('sc-project')?.value || '',
            runtime_mode: runtimeMode,
            profile: document.getElementById('sc-profile')?.value || 'agy',
            model: document.getElementById('sc-model')?.value.trim() || '',
            effort: document.getElementById('sc-effort')?.value || 'high',
            auto_start: Boolean(document.getElementById('sc-autostart')?.checked),
            budget: { max_turns: maxTurns, timeout_minutes: timeoutMin },
            sandbox: sandboxEnabled ? { enabled: true, marimo_port: marimoPort } : undefined,
            equipment_ids: checkedEquip,
          }),
        });
        scoutState.activeId = created.id;
        scoutState.activeDetail = created;
        scoutState.editingPlan = false;
        scoutState.editingReport = false;
        newForm.reset();
        document.getElementById('scout-new-dialog')?.close();
        await refreshData();
        showBanner(`Scholar charted expedition “${created.topic}” (${created.waypoints.length} waypoints).`);
        render();
      } catch (err) {
        if (errBox) {
          errBox.textContent = err.message;
          errBox.hidden = false;
        }
      }
    });

    const addEquipForm = document.getElementById('scout-add-equip-form');
    addEquipForm?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const id = document.getElementById('sc-custom-id')?.value.trim().toLowerCase() || '';
      const name = document.getElementById('sc-custom-name')?.value.trim() || '';
      const envVar = document.getElementById('sc-custom-env')?.value.trim().toUpperCase() || '';
      const desc = document.getElementById('sc-custom-desc')?.value.trim() || '';
      const token = document.getElementById('sc-custom-token')?.value.trim() || '';
      if (!id || !name) {
        showBanner('Enter an ID (e.g. perplexity) and tool name.', 'error');
        return;
      }
      try {
        await apiFetch(`/v1/scout/equipment/${encodeURIComponent(id)}`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            name,
            category: 'custom',
            description: desc,
            env_var: envVar,
            requires_token: Boolean(envVar),
            enabled: true,
            token: token || undefined,
          }),
        });
        addEquipForm.reset();
        await refreshData();
        renderEquipmentDialogBody();
        render();
        showBanner(`Added tool “${name}” to equipment.`);
      } catch (err) {
        showBanner(`Failed to add tool: ${err.message}`, 'error');
      }
    });

    document.getElementById('sc-copy-cmd-btn')?.addEventListener('click', () => {
      const val = document.getElementById('sc-preview-cmd')?.value || '';
      if (val) void copyText(val, 'Copied Scout CLI command.');
    });

    document.getElementById('sc-copy-brief-btn')?.addEventListener('click', () => {
      const val = document.getElementById('sc-preview-brief')?.value || '';
      if (val) void copyText(val, 'Copied Scholar/Scout brief.');
    });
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
    openNewDialog: openNewExpeditionDialog,
  };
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

function wpPillClass(status) {
  switch (status) {
    case 'active':
      return 'pill-agent';
    case 'done':
      return 'pill-ok';
    case 'blocked':
      return 'pill-danger';
    default:
      return 'pill-muted';
  }
}
