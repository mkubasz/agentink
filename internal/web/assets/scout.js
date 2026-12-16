import { ScoutPixiMap } from '/assets/scout-map.js';

const STATUS_LABELS = {
  planned: 'Zaplanowana',
  running: 'W trasie',
  paused: 'Wstrzymana',
  done: 'Ukończona',
  stopped: 'Zatrzymana',
  failed: 'Błąd',
};

const WP_STATUS_LABELS = {
  pending: 'Oczekuje',
  active: 'W trakcie',
  done: 'Zbadane',
  blocked: 'Blokada',
};

const CATEGORY_LABELS = {
  browser: 'Przeglądarka',
  search: 'Wyszukiwarka',
  academic: 'Źródła / Kod',
  custom: 'Własne',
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
      eqBtnLabel.textContent = `Ekwipunek (${enabledCount}/${scoutState.equipment.length})`;
    }

    const stats = document.getElementById('scout-header-stats');
    if (!stats) return;
    const running = scoutState.expeditions.filter((e) => e.status === 'running').length;
    const done = scoutState.expeditions.filter((e) => e.status === 'done').length;
    stats.replaceChildren(
      el('span', { class: 'pill pill-agent' }, `Aktywne: ${running}`),
      el('span', { class: 'pill pill-ok' }, `Ukończone: ${done}`),
      exp ? el('span', { class: 'pill pill-muted' }, `Wybrana: ${STATUS_LABELS[exp.status] || exp.status}`) : '',
    );
  }

  function renderMapToolbar(exp) {
    const bar = document.getElementById('scout-map-toolbar');
    if (!bar) return;

    if (!exp) {
      bar.replaceChildren(
        el('div', { class: 'scout-map-meta' }, [
          el('span', { class: 'mono-meta' }, 'Brak wypraw badawczych. Kliknij „Nowa wyprawa”, aby Uczony ułożył plan.'),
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
              ? 'Uruchom Zwiadowcę w Rex z wybranym ekwipunkiem'
              : 'Wymaga uruchomienia inkd z --enable-agent-launch (lub użyj Podglądu komendy)',
          },
          'Wyślij Zwiadowcę',
        ),
      );
    }
    if (exp.status === 'running') {
      actions.push(
        el(
          'button',
          { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void handleFocusExpedition(exp.id) },
          'Skup w Rex',
        ),
        el(
          'button',
          { type: 'button', class: 'btn btn-danger btn-xs', onClick: () => void handleStopExpedition(exp.id) },
          'Zatrzymaj',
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
            title: 'Co Zwiadowca robił: prompty, narzędzia z wejściem i wynikiem',
            onClick: () => openTimeline(exp.id, `Oś czasu — ${exp.topic}`, `${STATUS_LABELS[exp.status] || exp.status} · ${exp.profile || 'agy'}`),
          },
          'Oś czasu',
        ),
      );
    }
    actions.push(
      el(
        'button',
        { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void openPreviewDialog(exp.id) },
        'Podgląd briefu / CLI',
      ),
    );

    bar.replaceChildren(
      el('div', { class: 'scout-map-meta' }, [
        el('strong', { class: 'scout-map-topic' }, exp.topic),
        el('span', { class: `pill ${statusPillClass(exp.status)}` }, STATUS_LABELS[exp.status] || exp.status),
        el('span', { class: 'pill pill-muted' }, exp.runtime_mode === 'api' ? 'API (INK-7)' : `Rex · ${exp.profile || 'agy'}`),
        el('div', { class: 'scout-progress-inline' }, [
          el('div', { class: 'settlers-bar', 'aria-hidden': 'true' }, [fill]),
          el('span', { class: 'mono-meta' }, `${doneCount}/${totalCount} etapów`),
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
            wp.sources_count > 0 ? el('span', { class: 'scout-wp-src' }, `${wp.sources_count} źr.`) : '',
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
        el('h2', { class: 'section-heading' }, 'Pytania i decyzje wyprawy'),
        openCount > 0
          ? el('span', { class: 'pill pill-danger' }, `Czeka decyzji: ${openCount}`)
          : el('span', { class: 'pill pill-muted' }, qs.length > 0 ? `Rozstrzygnięte: ${qs.length}` : 'Brak otwartych'),
      ]),
    ]);

    if (qs.length === 0) {
      host.replaceChildren(
        head,
        el(
          'p',
          { class: 'mono-meta' },
          `Pytania decyzyjne wysłane przez Zwiadowcę (\`ink scout ask ${exp.id} --title "..." --option "A:..." --option "B:..."\`) pojawią się tutaj oraz w zakładce Inbox.`,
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
              el('span', { class: `pill ${pending ? 'pill-agent' : 'pill-ok'}` }, pending ? 'Czeka na decyzję' : 'Odpowiedziano'),
              q.critical ? el('span', { class: 'pill pill-danger' }, 'KRYTYCZNE') : '',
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
            pending ? 'Podejmij decyzję' : 'Podgląd',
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
          el('p', { class: 'empty-title' }, 'Gotowy na długi research?'),
          el(
            'p',
            { class: 'mono-meta' },
            'Ustaw temat (np. „tokenizer from scratch”), wyposaż Zwiadowcę w agent-browser i wyszukiwarki, a Uczony rozpisze trasę po mapie.',
          ),
          el(
            'button',
            { type: 'button', class: 'btn btn-primary', onClick: openNewExpeditionDialog },
            '+ Zaplanuj pierwszą wyprawę',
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
      scoutState.planCollapsed ? 'Pokaż plan' : 'Schowaj plan',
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
          allStepsOpen ? 'Zwiń kroki' : 'Rozwiń kroki',
        )
      : '';

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Plan Uczonego (Nadzorcy)'),
        el('span', { class: 'pill pill-muted' }, `${doneCount}/${waypoints.length} etapów`),
        activeWp ? el('span', { class: 'pill pill-agent' }, `Aktywny: ${activeWp.title}`) : '',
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
          'Edytuj plan',
        ),
        togglePlanBtn,
      ]),
    ]);

    const objectiveBlock = exp.objective
      ? el('div', { class: 'scout-objective-box md-prose' }, [
          el('span', { class: 'scout-step-sublabel' }, 'Cel wyprawy'),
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
                wp.sources_count > 0 ? el('span', { class: 'mono-meta' }, `${wp.sources_count} źródeł`) : '',
                wp.note ? el('span', { class: 'pill pill-muted' }, 'notatka') : '',
              ]),
            ]),
            el('div', { class: 'scout-wp-body' }, [
              wp.goal
                ? el('div', { class: 'scout-wp-goal-md md-prose' }, [
                    el('span', { class: 'scout-step-sublabel' }, 'Cel etapu'),
                    ...renderMarkdown(wp.goal),
                  ])
                : '',
              wp.note
                ? el('div', { class: 'scout-wp-note-md md-prose' }, [
                    el('span', { class: 'scout-step-sublabel' }, 'Ustalenia Zwiadowcy'),
                    ...renderMarkdown(wp.note),
                  ])
                : el('p', { class: 'mono-meta' }, 'Brak notatek dla tego etapu.'),
              el('div', { class: 'scout-wp-body-foot' }, [
                wp.updated_at ? el('span', { class: 'mono-meta' }, `Aktualizacja: ${fmtTime(wp.updated_at)}`) : el('span', {}),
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
                        'Gotowe',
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
                        'Blokada',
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
            toggleAllStepsBtn.textContent = allNow ? 'Zwiń kroki' : 'Rozwiń kroki';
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
          'Plan Uczonego jest zwinięty — kliknij „Pokaż plan” albo wybierz etap na mapie powyżej, aby go rozwinąć.',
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
        placeholder: 'Nazwa etapu',
        value: wp.title,
        onInput: (e) => {
          wp.title = e.target.value;
        },
      });
      const goalInput = el('input', {
        type: 'text',
        class: 'text-input',
        placeholder: 'Cel badawczy etapu',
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
            'aria-label': `Usuń etap ${idx + 1}`,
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
            showBanner('Plan Uczonego zaktualizowany.');
            render();
          } catch (err) {
            showBanner(`Błąd zapisu planu: ${err.message}`, 'error');
          }
        },
      },
      [
        el('div', { class: 'scout-section-head' }, [
          el('h2', { class: 'section-heading' }, 'Edycja planu Uczonego'),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                const n = scoutState.planDraft.length + 1;
                scoutState.planDraft.push({
                  id: `wp-${n}`,
                  title: `Etap ${n}`,
                  goal: '',
                  status: 'pending',
                });
                renderScholarPlanEditor(host, exp);
              },
            },
            '+ Dodaj etap',
          ),
        ]),
        el('label', { for: 'scout-edit-scholar-note', class: 'field-label' }, 'Wskazówki Uczonego / Nadzorcy'),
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
            'Anuluj',
          ),
          el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, 'Zapisz plan'),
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
        { id: 'scout-export-project', class: 'select-compact', 'aria-label': 'Projekt docelowy eksportu' },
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
                showBanner(`Raport wyeksportowany do ${res.project}/${res.path}`);
                render();
              } catch (err) {
                showBanner(`Błąd eksportu: ${err.message}`, 'error');
              }
            },
          },
          'Eksportuj do projektu',
        ),
      );
    }

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Raport z wyprawy (Markdown)'),
        exp.has_report ? el('span', { class: 'pill pill-ok' }, 'Zapisany') : el('span', { class: 'pill pill-muted' }, 'Brak'),
        exp.exported_path ? el('span', { class: 'mono-meta' }, `Wyeksportowano: ${exp.exported_path}`) : '',
      ]),
      el('div', { class: 'scout-report-actions' }, [
        ...exportControls,
        exp.report_markdown
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => void copyText(exp.report_markdown, 'Skopiowano raport Markdown.'),
              },
              'Kopiuj MD',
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
              scoutState.reportExpanded ? 'Kompaktowy' : 'Pełna wysokość',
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
          scoutState.editingReport ? 'Podgląd' : exp.has_report ? 'Edytuj raport' : 'Wpisz / wklej raport',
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
              scoutState.reportCollapsed ? 'Pokaż raport' : 'Schowaj raport',
            )
          : '',
      ]),
    ]);

    if (scoutState.editingReport) {
      const textarea = el('textarea', {
        id: 'scout-report-input',
        class: 'text-area scout-report-editor',
        rows: '10',
        placeholder: '# Raport z researchu\n\n## Podsumowanie\n...',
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
                  summary: 'Zapisano z panelu Scout',
                }),
              });
              scoutState.activeDetail = updated;
              scoutState.editingReport = false;
              await refreshData();
              showBanner('Raport z wyprawy zapisany.');
              render();
            } catch (err) {
              showBanner(`Błąd zapisu raportu: ${err.message}`, 'error');
            }
          },
        },
        [
          el('label', { for: 'scout-report-input', class: 'sr-only' }, 'Treść raportu Markdown'),
          textarea,
          el('div', { class: 'scout-report-form-foot' }, [
            el('label', { class: 'checkbox-inline', for: 'scout-report-complete' }, [
              completeCb,
              el('span', {}, 'Oznacz wyprawę jako ukończoną'),
            ]),
            el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, 'Zapisz raport'),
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
          `Raport pojawi się tutaj automatycznie, gdy Zwiadowca uruchomi \`ink scout report ${exp.id} --file <raport.md>\`, lub możesz wkleić go ręcznie.`,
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
      ? el('p', { class: 'mono-meta scout-collapsed-hint' }, 'Raport jest zwinięty — kliknij „Pokaż raport”, aby rozwinąć.')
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
        showBanner('Przygotowano kontener badawczy OpenShell + Python 3.14 + uv_build + Marimo.');
        render();
      } catch (err) {
        showBanner(`Błąd przygotowania sandboxu: ${err.message}`, 'error');
      }
    };

    const runtimePills = sb
      ? [
          el('span', { class: `pill ${sb.openshell_installed ? 'pill-ok' : 'pill-warn'}` }, sb.openshell_installed ? 'openshell ✓' : 'openshell: brak w PATH'),
          el('span', { class: `pill ${sb.docker_installed ? 'pill-ok' : 'pill-muted'}` }, sb.docker_installed ? 'docker ✓' : 'docker: brak'),
          el('span', { class: `pill ${sb.uv_installed ? 'pill-ok' : 'pill-muted'}` }, sb.uv_installed ? 'uv ✓' : 'uv: brak'),
        ]
      : [];

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Kontener implementacji (OpenShell + Marimo)'),
        el('span', { class: `pill ${isReady ? 'pill-ok' : 'pill-muted'}` }, isReady ? 'Gotowy · Py 3.14 + uv' : 'Nieprzygotowany'),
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
              `Otwórz Marimo (${cfg.marimo_port || 2718})`,
            )
          : '',
        el(
          'button',
          {
            type: 'button',
            class: `btn ${isReady ? 'btn-quiet' : 'btn-primary'} btn-xs`,
            onClick: () => void initSandbox(),
          },
          isReady ? 'Odśwież szablon i report.md' : 'Przygotuj kontener (Py 3.14 + Marimo)',
        ),
      ]),
    ]);

    if (!isReady || !cmds) {
      host.replaceChildren(
        head,
        el(
          'p',
          { class: 'mono-meta' },
          'Wygeneruj izolowany workspace Python 3.14 (`uv` + `uv_build`, wzorzec z `aiwatcher`) z interaktywnym notebookiem Marimo, `Dockerfile` oraz polityką NVIDIA OpenShell (`openshell-policy.yaml`) do bezpiecznej implementacji i weryfikacji wyników researchu.',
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
            'Kopiuj',
          ),
        ]),
      ]);

    const filesList = (sb?.files || []).map((f) => el('code', { class: 'md-code' }, f));

    const details = el('details', { class: 'scout-sandbox-details' }, [
      el('summary', { class: 'scout-wp-summary' }, [
        el('span', { class: 'scout-wp-summary-title' }, 'Szczegóły sandboxu, pliki i openshell-policy.yaml'),
        el('span', { class: 'mono-meta' }, `${filesList.length} plików`),
      ]),
      el('div', { class: 'scout-wp-body' }, [
        el('p', { class: 'mono-meta' }, `Katalog roboczy: ${cfg.workspace_dir}${cfg.image_tag ? ` · Obraz: ${cfg.image_tag}` : ''}`),
        filesList.length > 0 ? el('div', { class: 'scout-sandbox-files' }, filesList) : '',
        cmds.build_image_cmd ? cmdRow('1. Zbuduj lokalny obraz (Docker)', cmds.build_image_cmd, 'Skopiowano komendę docker build.') : '',
        cmdRow('Forward portu Marimo', cmds.forward_cmd, 'Skopiowano komendę openshell forward.'),
        cmdRow('Połącz shell do sandboxu', cmds.connect_cmd, 'Skopiowano komendę openshell connect.'),
        cmdRow('Walidacja polityki (offline)', cmds.policy_lint_cmd, 'Skopiowano komendę openshell policy lint.'),
        cmdRow('Lokalny podgląd Marimo (uv)', cmds.local_marimo_cmd, 'Skopiowano lokalną komendę uv + marimo.'),
        sb?.policy_preview
          ? el('div', { class: 'scout-sandbox-policy' }, [
              el('span', { class: 'scout-step-sublabel' }, 'openshell-policy.yaml (Landlock + default-deny egress)'),
              el(
                'pre',
                { class: 'md-pre', role: 'region', 'aria-label': 'Polityka OpenShell YAML', tabindex: '0' },
                el('code', { class: 'language-yaml' }, sb.policy_preview),
              ),
            ])
          : '',
      ]),
    ]);

    host.replaceChildren(
      head,
      el('div', { class: 'scout-sandbox-primary' }, [
        cmdRow('Uruchom Marimo w kontenerze NVIDIA OpenShell', cmds.create_cmd, 'Skopiowano komendę openshell sandbox create.'),
      ]),
      details,
    );
  }

  function renderSidebarList(activeExp) {
    const host = document.getElementById('scout-expeditions-list');
    if (!host) return;
    if (scoutState.expeditions.length === 0) {
      host.replaceChildren(el('p', { class: 'mono-meta' }, 'Brak zapisanych wypraw.'));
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
              el('span', {}, `${done}/${total} etapów`),
              el('span', {}, exp.project ? `#${exp.project}` : 'globalna'),
              openQ > 0 ? el('span', { class: 'pill pill-danger' }, `${openQ} dec.`) : '',
              exp.has_report ? el('span', {}, '• raport') : '',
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
        el('h2', { class: 'section-heading' }, 'Ekwipunek wyprawy'),
        el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: openEquipmentDialog }, 'Konfiguruj'),
      ]),
      pills.length > 0
        ? el('div', { class: 'scout-loadout-pills' }, pills)
        : el('p', { class: 'mono-meta' }, 'Brak przypisanych narzędzi.'),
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
            el('strong', {}, entry.actor === 'scholar' ? 'Uczony' : entry.actor === 'owner' ? 'Właściciel' : 'Zwiadowca'),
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
      placeholder: 'Dodaj wskazówkę Uczonego lub notatkę...',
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
            showBanner(`Błąd dodawania notatki: ${err.message}`, 'error');
          }
        },
      },
      [
        el('label', { for: 'scout-note-input', class: 'sr-only' }, 'Notatka do dziennika wyprawy'),
        input,
        el('button', { type: 'submit', class: 'btn btn-quiet btn-xs' }, 'Dodaj'),
      ],
    );

    host.replaceChildren(el('h2', { class: 'section-heading' }, 'Dziennik wyprawy'), form, list);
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
      showBanner('Zwiadowca wyruszył na wyprawę!');
      render();
    } catch (err) {
      showBanner(`Nie uruchomiono Zwiadowcy: ${err.message}`, 'error');
    }
  }

  async function handleFocusExpedition(id) {
    try {
      const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/focus`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      showBanner(res.hint || 'Skupiono okno Zwiadowcy w Rex.');
    } catch (err) {
      showBanner(`Focus w Rex: ${err.message}`, 'error');
    }
  }

  async function handleSendExpeditionInput(id, text) {
    try {
      await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/input`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ text }),
      });
      showBanner('Wysłano wiadomość do Zwiadowcy.');
      return true;
    } catch (err) {
      showBanner(`Nie udało się wysłać wiadomości: ${err.message}`, 'error');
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
      showBanner('Wyprawa Zwiadowcy zatrzymana.');
      render();
    } catch (err) {
      showBanner(`Błąd zatrzymywania: ${err.message}`, 'error');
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
      showBanner(`Błąd zmiany etapu: ${err.message}`, 'error');
    }
  }

  function openNewExpeditionDialog() {
    const dlg = document.getElementById('scout-new-dialog');
    if (!dlg) return;

    const projSel = document.getElementById('sc-project');
    if (projSel) {
      projSel.replaceChildren(
        el('option', { value: '' }, 'Globalna wyprawa (bez projektu)'),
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
              ? el('span', { class: 'pill pill-warn' }, 'brak tokenu')
              : el('span', { class: 'pill pill-muted' }, 'gotowe');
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
            ? `Zapisany (${item.token_hint}) — wpisz nowy aby zastąpić`
            : item.env_var
              ? `Wpisz token dla ${item.env_var}`
              : 'Opcjonalny klucz API',
        });

        const revealBtn = el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-pressed': 'false',
            'aria-label': `Pokaż lub ukryj wpisany token dla ${item.name}`,
            onClick: () => {
              const show = tokInput.type === 'password';
              tokInput.type = show ? 'text' : 'password';
              revealBtn.setAttribute('aria-pressed', String(show));
              revealBtn.textContent = show ? 'Ukryj' : 'Pokaż';
            },
          },
          'Pokaż',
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
            showBanner(`Zapisano ekwipunek: ${item.name}`);
          } catch (err) {
            showBanner(`Błąd zapisu ekwipunku: ${err.message}`, 'error');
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
                  ? el('span', { class: 'pill pill-warn' }, 'Wymaga tokenu')
                  : el('span', { class: 'pill pill-muted' }, 'Bez tokenu'),
            ]),
          ]),
          item.description ? el('p', { class: 'mono-meta' }, item.description) : '',
          engineSelect
            ? el('div', { class: 'scout-equip-option-row' }, [
                el('label', { for: engId, class: 'field-label' }, 'Domyślna wyszukiwarka przeglądarki'),
                engineSelect,
              ])
            : '',
          el('div', { class: 'scout-equip-token-row' }, [
            el('label', { for: tokId, class: 'sr-only' }, `Token API dla ${item.name}`),
            tokInput,
            revealBtn,
            el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void saveItem(false) }, 'Zapisz'),
            item.has_token
              ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void saveItem(true) }, 'Wyczyść token')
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
                        showBanner(`Błąd usuwania: ${err.message}`, 'error');
                      }
                    },
                  },
                  'Usuń',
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
      if (cmdEl) cmdEl.value = prev.command_preview || '(brak komendy CLI dla tego trybu)';
      if (briefEl) briefEl.value = prev.brief_preview || '';
      if (envEl) {
        const names = prev.env_var_names?.length ? prev.env_var_names.join(', ') : 'brak dodatkowych zmiennych ENV';
        envEl.textContent = `Wstrzykiwane zmienne ENV (wartości ukryte): ${names}`;
      }
      dlg.showModal();
    } catch (err) {
      showBanner(`Nie udało się pobrać podglądu: ${err.message}`, 'error');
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
          errBox.textContent = 'Wpisz temat researchu (np. tokenizer from scratch).';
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
        showBanner(`Uczony wytyczył plan wyprawy „${created.topic}” (${created.waypoints.length} etapów).`);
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
        showBanner('Podaj ID (np. perplexity) oraz nazwę narzędzia.', 'error');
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
        showBanner(`Dodano narzędzie „${name}” do ekwipunku.`);
      } catch (err) {
        showBanner(`Błąd dodawania narzędzia: ${err.message}`, 'error');
      }
    });

    document.getElementById('sc-copy-cmd-btn')?.addEventListener('click', () => {
      const val = document.getElementById('sc-preview-cmd')?.value || '';
      if (val) void copyText(val, 'Skopiowano komendę CLI Zwiadowcy.');
    });

    document.getElementById('sc-copy-brief-btn')?.addEventListener('click', () => {
      const val = document.getElementById('sc-preview-brief')?.value || '';
      if (val) void copyText(val, 'Skopiowano brief Uczonego/Zwiadowcy.');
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
