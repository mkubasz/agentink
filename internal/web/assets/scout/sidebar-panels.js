/* Scout secondary panels: header stats, trail chips, expedition questions,
   sidebar list, loadout summary, and field journal. */

export function createScoutSidebarPanels(ctx) {
  const {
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
    openEquipmentDialog,
  } = ctx;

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
      pills.length > 0 ? el('div', { class: 'scout-loadout-pills' }, pills) : el('p', { class: 'mono-meta' }, 'No tools equipped.'),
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

  return {
    renderTopSummary,
    renderTrailChips,
    renderScoutQuestions,
    renderSidebarList,
    renderLoadoutSummary,
    renderJournal,
  };
}
