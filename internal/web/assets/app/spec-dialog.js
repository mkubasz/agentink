/* Spec Detail modal dialog: summary, tasks, questions, column move & log append. */

import { setChildren } from '/assets/core/dom.js';

export function createSpecDialogController(ctx) {
  const {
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
    openQuestionDialog,
    openCodeInCodeMirror,
  } = ctx;

  function syncStatusOptionsForColumn(column, preferredStatus, wfOverride) {
    const sel = document.getElementById('s-move-status');
    const wf = wfOverride || (state.activeSpec ? workflowForProject(state.activeSpec.project) : state.workflow);
    const allowed = stageAllowedStatuses(wf, column);
    const chosen = allowed.includes(preferredStatus) ? preferredStatus : allowed[0] || 'doing';
    sel.replaceChildren(...allowed.map((st) => el('option', { value: st, selected: st === chosen }, st)));
    sel.value = chosen;
  }

  function renderSpecDialog(d) {
    document.getElementById('s-dialog-title').replaceChildren(...renderInlineMarkdown(`${d.id} — ${d.title}`));
    const displayTags = [...new Set([...visibleSpecTags(d.tags), ...(d.agent_context?.project_tags ?? [])])];
    setChildren(
      document.getElementById('s-dialog-meta'),
      el('span', { class: 'pill pill-rec' }, d.column),
      el('span', { class: `pill${d.status === 'blocked' ? ' pill-blocked' : ''}` }, d.status),
      d.level ? el('span', { class: 'pill' }, d.level) : null,
      d.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${d.plan_id}`) : null,
      d.area ? el('span', { class: 'pill' }, d.area) : null,
      ...displayTags.map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
      el('span', { class: 'mono-meta' }, `${d.project}${d.branch ? ` · ${d.branch}` : ''}`),
    );

    const summaryRoot = document.getElementById('s-dialog-summary');
    if (d.summary) {
      summaryRoot.replaceChildren(...renderMarkdown(d.summary));
    } else {
      summaryRoot.replaceChildren(el('p', { class: 'md-p mono-meta' }, 'No summary written yet.'));
    }

    const wf = workflowForProject(d.project);
    const currentStage = findWorkflowStage(wf, d.column) || findWorkflowStage(wf, d.step);
    const colSel = document.getElementById('s-move-column');
    colSel.replaceChildren(
      ...wf.stages.map((st) => el('option', { value: st.id, selected: currentStage ? st.id === currentStage.id : st.label === d.column }, st.label)),
    );
    syncStatusOptionsForColumn(colSel.value, d.status || 'doing', wf);
    document.getElementById('s-move-note').value = '';
    document.getElementById('s-log-msg').value = '';

    const qRoot = document.getElementById('s-dialog-questions');
    const openQs = (d.questions ?? []).filter((q) => q.status !== 'confirmed' && q.status !== 'delivered');
    if (!openQs.length) {
      qRoot.replaceChildren(el('span', { class: 'mono-meta' }, 'No open questions for this spec.'));
    } else {
      qRoot.replaceChildren(
        ...openQs.map((q) =>
          el(
            'button',
            {
              type: 'button',
              class: `inbox-row${q.critical ? ' is-critical' : ''}`,
              onClick: () => openQuestionDialog(q.question_id),
            },
            el('span', {}, q.title),
            el('span', { class: 'pill' }, 'Answer'),
          ),
        ),
      );
    }

    document.getElementById('s-tasks-progress').textContent = d.tasks_total > 0 ? `(${d.tasks_done}/${d.tasks_total})` : '';
    const tasksRoot = document.getElementById('s-dialog-tasks');
    if (!d.tasks?.length) {
      tasksRoot.replaceChildren(el('li', { class: 'mono-meta' }, 'No plan tasks listed yet.'));
    } else {
      tasksRoot.replaceChildren(
        ...d.tasks.map((t) =>
          el(
            'li',
            { class: `task-row${t.done ? ' is-done' : ''}` },
            el('span', { class: 'mono-meta' }, t.done ? '[x]' : '[ ]'),
            el('span', {}, `${t.index}. `, ...renderInlineMarkdown(t.text)),
          ),
        ),
      );
    }

    const agentCtx = d.agent_context ?? {};
    const fmLines = Object.entries(agentCtx.frontmatter ?? {})
      .map(([k, v]) => `${k}: ${v}`)
      .join('\n');
    const logText = (agentCtx.log_lines ?? []).map((l) => `- ${l}`).join('\n');

    setChildren(
      document.getElementById('s-agent-body'),
      el('div', { class: 'mono-meta' }, `Path: ${agentCtx.path || d.path}`),
      el('div', { class: 'mono-meta' }, `Hash: ${agentCtx.spec_hash || d.spec_hash}`),
      agentCtx.project_type || agentCtx.project_tags?.length
        ? el('div', { class: 'mono-meta' }, `Project profile: type=${agentCtx.project_type || '-'} tags=${(agentCtx.project_tags ?? []).join(', ') || '-'}`)
        : null,
      fmLines ? el('div', {}, el('div', { class: 'field-label' }, 'Frontmatter'), el('pre', { class: 'agent-pre' }, fmLines)) : null,
      logText ? el('div', {}, el('div', { class: 'field-label' }, 'Recent Log'), el('pre', { class: 'agent-pre' }, logText)) : null,
      el(
        'div',
        {},
        el(
          'div',
          { class: 'spec-raw-head' },
          el('div', { class: 'field-label' }, 'Raw Markdown'),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () =>
                openCodeInCodeMirror({
                  title: `${d.id} — ${d.title}`,
                  language: 'markdown',
                  path: agentCtx.path || d.path || '',
                  content: agentCtx.raw_markdown || '',
                }),
            },
            'Open in CodeMirror',
          ),
        ),
        el('pre', { class: 'agent-pre' }, agentCtx.raw_markdown || ''),
      ),
    );
  }

  async function openSpecDialog(project, id) {
    const dialog = document.getElementById('spec-dialog');
    const errBox = document.getElementById('s-action-error');
    errBox.hidden = true;

    try {
      const detail = await apiFetch(`/v1/projects/${encodeURIComponent(project)}/specs/${encodeURIComponent(id)}`);
      state.activeSpec = detail;
      renderSpecDialog(detail);
      document.getElementById('s-agent-context').open = false;
      if (!dialog.open) dialog.showModal();
    } catch (err) {
      showBanner(`Could not open spec ${id}: ${err.message}`);
    }
  }

  async function submitSpecMove(event) {
    event.preventDefault();
    const sp = state.activeSpec;
    if (!sp) return;
    const errBox = document.getElementById('s-action-error');
    errBox.hidden = true;

    try {
      await apiFetch(`/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/move`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          spec_hash: sp.spec_hash,
          column: document.getElementById('s-move-column').value,
          status: document.getElementById('s-move-status').value,
          note: document.getElementById('s-move-note').value.trim(),
        }),
      });
      const fresh = await apiFetch(`/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}`);
      state.activeSpec = fresh;
      renderSpecDialog(fresh);
      await refreshAll();
    } catch (err) {
      errBox.textContent = err.message;
      errBox.hidden = false;
    }
  }

  async function submitSpecLog(event) {
    event.preventDefault();
    const sp = state.activeSpec;
    if (!sp) return;
    const errBox = document.getElementById('s-action-error');
    errBox.hidden = true;

    const msg = document.getElementById('s-log-msg').value.trim();
    if (!msg) return;

    try {
      await apiFetch(`/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/log`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ spec_hash: sp.spec_hash, message: msg }),
      });
      const fresh = await apiFetch(`/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}`);
      state.activeSpec = fresh;
      renderSpecDialog(fresh);
      await refreshAll();
    } catch (err) {
      errBox.textContent = err.message;
      errBox.hidden = false;
    }
  }

  return {
    openSpecDialog,
    renderSpecDialog,
    syncStatusOptionsForColumn,
    submitSpecMove,
    submitSpecLog,
  };
}
