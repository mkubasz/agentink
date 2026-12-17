/* Quest Board (Kanban + Side Quests) and Base Plans views. */

export function createKanbanPlansViews(ctx) {
  const {
    state,
    el,
    DEFAULT_WORKFLOW,
    apiFetch,
    showBanner,
    clearBannerIfKind,
    refreshAll,
    workflowForProject,
    findWorkflowStage,
    workflowStagesForSpecs,
    groupItems,
    visibleSpecTags,
    renderInlineMarkdown,
    openSpecDialog,
    openQuestionDialog,
  } = ctx;

  function renderWorkflowColumns(workflow, specs) {
    const stages = workflowStagesForSpecs(workflow, specs);
    const byCol = groupItems(specs, (s) => {
      const st = findWorkflowStage(workflow, s.column || 'Backlog');
      return st ? st.id : workflow.otherStage.id;
    });

    return stages.map((stage) => {
      const cards = byCol[stage.id] ?? [];
      const allowDrop = !stage.synthetic;

      const colNode = el(
        'section',
        {
          class: 'kanban-col',
          dataset: { column: stage.label, stageId: stage.id },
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
                  if (payload.column === stage.label || payload.column === stage.id) return;
                  await apiFetch(`/v1/projects/${encodeURIComponent(payload.project)}/specs/${encodeURIComponent(payload.id)}/move`, {
                    method: 'POST',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({ spec_hash: payload.spec_hash, column: stage.id }),
                  });
                  clearBannerIfKind('error');
                  await refreshAll();
                } catch (err) {
                  showBanner(`Could not move card: ${err.message}`, 'error');
                  await refreshAll();
                }
              }
            : null,
        },
        el('div', { class: 'kanban-col-head' }, el('h2', { class: 'kanban-col-title' }, stage.label), el('span', { class: 'pill' }, String(cards.length))),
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

  function renderKanban() {
    const board = document.getElementById('kanban-board');
    const sub = document.getElementById('quest-workflow-sub');
    const emptyHint = document.getElementById('kanban-empty-hint');
    if (emptyHint) {
      emptyHint.hidden = state.specs.length > 0;
    }

    if (state.project) {
      const wf = workflowForProject(state.project);
      board.classList.remove('is-grouped-bands');
      if (sub) {
        sub.textContent = `${wf.label} workflow (${wf.stages.length} stages) · Drag cards between columns to advance work.`;
      }
      const nodes = [];
      if (wf.error) {
        nodes.push(el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${wf.error}`));
      }
      board.replaceChildren(...nodes, ...renderWorkflowColumns(wf, state.specs));
      renderSideQuests();
      return;
    }

    const projectSlugs = state.projects.length ? state.projects.map((p) => p.slug) : [...new Set(state.specs.map((s) => s.project))];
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
        sub.textContent = `${only.label} workflow · Drag cards between columns to move specs.`;
      }
      const nodes = [];
      if (only.error) {
        nodes.push(el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${only.error}`));
      }
      board.replaceChildren(...nodes, ...renderWorkflowColumns(only, state.specs));
      renderSideQuests();
      return;
    }

    board.classList.add('is-grouped-bands');
    if (sub) {
      sub.textContent = `All projects (${groups.size} workflows) · Grouped by project workflow definition.`;
    }

    const bands = [...groups.values()].map((g) =>
      el(
        'section',
        { class: 'kanban-band', dataset: { workflow: g.workflow.id } },
        el(
          'div',
          { class: 'kanban-band-head' },
          el('h2', { class: 'section-heading' }, g.workflow.label),
          el('span', { class: 'mono-meta' }, `${g.projects.join(', ')} · ${g.specs.length} card${g.specs.length === 1 ? '' : 's'}`),
        ),
        g.workflow.error ? el('div', { class: 'workflow-error-strip', role: 'alert' }, `Workflow config error: ${g.workflow.error}`) : null,
        el('div', { class: 'kanban-board' }, ...renderWorkflowColumns(g.workflow, g.specs)),
      ),
    );

    board.replaceChildren(...bands);
    renderSideQuests();
  }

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
                { class: `pill${it.terminal || it.status === 'done' ? ' pill-rec' : it.status === 'blocked' ? ' pill-blocked' : ''}` },
                it.column || it.status,
              ),
            ),
          ),
        ),
      ),
    );

    root.replaceChildren(...cards);
  }

  return {
    renderKanban,
    renderSideQuests,
    renderPlans,
  };
}
