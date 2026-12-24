/* Spec Detail modal dialog: summary, data-driven stage/status move, checklist progress,
   linked open questions, log append, and collapsible agent context. */

import { setChildren } from '/assets/core/dom.js';
import { MOVE_TIMEOUT_MS, refusalView } from '/assets/app/spec-checks.js';

function tx(en, pl) {
  return document.documentElement.lang === 'pl' ? pl : en;
}

function makeTaskProgressBar(pct, blocked = false) {
  const safePct = Math.max(0, Math.min(100, Number(pct) || 0));
  const bar = document.createElement('div');
  bar.className = 'settlers-bar';
  const fill = document.createElement('div');
  fill.className = `settlers-bar-fill${blocked ? ' is-blocked' : ''}`;
  Object.assign(fill.style, { width: `${safePct}%` });
  bar.appendChild(fill);
  return bar;
}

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
    specChecks,
  } = ctx;

  function syncStatusOptionsForColumn(column, preferredStatus, wfOverride) {
    const sel = document.getElementById('s-move-status');
    if (!sel) return;
    const wf = wfOverride || (state.activeSpec ? workflowForProject(state.activeSpec.project) : state.workflow);
    const allowed = stageAllowedStatuses(wf, column);
    const chosen = allowed.includes(preferredStatus) ? preferredStatus : allowed[0] || 'doing';
    sel.replaceChildren(...allowed.map((st) => el('option', { value: st, selected: st === chosen }, st)));
    sel.value = chosen;
  }

  function standing(d) {
    const wf = workflowForProject(d.project);
    const currentStage = findWorkflowStage(wf, d.column) || findWorkflowStage(wf, d.step);
    return { wf, currentStage, isTerminal: Boolean(currentStage?.terminal || d.status === 'done') };
  }

  function renderSpecDialog(d) {
    const { wf, currentStage, isTerminal } = standing(d);

    const titleNode = document.getElementById('s-dialog-title');
    if (titleNode) {
      titleNode.replaceChildren(...renderInlineMarkdown(`${d.id} — ${d.title}`));
    }

    const idCopyChip = el(
      'button',
      {
        type: 'button',
        class: 'chip-outline',
        title: tx(`Copy ${d.id}`, `Kopiuj ${d.id}`),
        style: { cursor: 'pointer' },
        onClick: async () => {
          try {
            await navigator.clipboard.writeText(d.id);
            showBanner(tx(`Copied ${d.id} to clipboard.`, `Skopiowano ${d.id} do schowka.`));
          } catch {
            // Clipboard unavailable in non-secure contexts.
          }
        },
      },
      d.id,
    );

    const displayTags = [...new Set([...visibleSpecTags(d.tags), ...(d.agent_context?.project_tags ?? [])])];
    setChildren(
      document.getElementById('s-dialog-meta'),
      idCopyChip,
      el('span', { class: isTerminal ? 'pill pill-ok' : 'pill pill-rec' }, currentStage?.label || d.column || d.step),
      el(
        'span',
        { class: `pill${d.status === 'blocked' ? ' pill-blocked' : d.status === 'done' ? ' pill-ok' : ''}` },
        d.status,
      ),
      d.level ? el('span', { class: 'pill pill-muted' }, d.level) : null,
      d.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${d.plan_id}`) : null,
      d.area ? el('span', { class: 'chip-outline' }, d.area) : null,
      ...displayTags.map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
      el(
        'span',
        { class: 'mono-meta' },
        `${d.project}${d.branch ? ` · ${d.branch}` : ''}${d.updated ? ` · ${String(d.updated).slice(0, 10)}` : ''}`,
      ),
    );

    const summaryRoot = document.getElementById('s-dialog-summary');
    if (summaryRoot) {
      if (d.summary) {
        summaryRoot.replaceChildren(...renderMarkdown(d.summary));
      } else {
        summaryRoot.replaceChildren(
          el('p', { class: 'md-p mono-meta' }, tx('No summary written yet.', 'Brak jeszcze podsumowania.')),
        );
      }
    }

    const colSel = document.getElementById('s-move-column');
    if (colSel) {
      colSel.replaceChildren(
        ...wf.stages.map((st) =>
          el(
            'option',
            { value: st.id, selected: currentStage ? st.id === currentStage.id : st.label === d.column },
            st.label,
          ),
        ),
      );
      syncStatusOptionsForColumn(colSel.value, d.status || 'doing', wf);
    }

    const moveNote = document.getElementById('s-move-note');
    if (moveNote) moveNote.value = '';
    const logMsg = document.getElementById('s-log-msg');
    if (logMsg) logMsg.value = '';

    const qRoot = document.getElementById('s-dialog-questions');
    const openQs = (d.questions ?? []).filter(
      (q) => q.status !== 'confirmed' && q.status !== 'delivered' && q.status !== 'withdrawn',
    );
    if (qRoot) {
      if (!openQs.length) {
        qRoot.replaceChildren(
          el('span', { class: 'mono-meta' }, tx('No open questions for this spec.', 'Brak otwartych pytań dla tego speca.')),
        );
      } else {
        qRoot.replaceChildren(
          ...openQs.map((q) =>
            el(
              'button',
              {
                type: 'button',
                class: `inbox-row${q.critical ? ' is-critical' : ''}`,
                onClick: () => void openQuestionDialog(q.question_id),
              },
              el(
                'span',
                { style: { display: 'inline-flex', alignItems: 'center', gap: '8px', minWidth: '0' } },
                el(
                  'span',
                  { class: `pill ${q.critical ? 'pill-critical' : 'pill-warn'}` },
                  q.critical ? 'CRIT' : tx('Open', 'Otwarte'),
                ),
                el('span', {}, ...renderInlineMarkdown(q.title)),
              ),
              el('span', { class: 'pill' }, tx('Answer', 'Odpowiedz')),
            ),
          ),
        );
      }
    }

    const pct = d.tasks_total > 0 ? Math.round((d.tasks_done / d.tasks_total) * 100) : 0;
    const progressEl = document.getElementById('s-tasks-progress');
    if (progressEl) {
      progressEl.textContent = d.tasks_total > 0 ? `(${d.tasks_done}/${d.tasks_total} · ${pct}%)` : '';
    }

    const tasksRoot = document.getElementById('s-dialog-tasks');
    if (tasksRoot) {
      if (!d.tasks?.length) {
        tasksRoot.replaceChildren(
          el('li', { class: 'mono-meta' }, tx('No plan tasks listed yet.', 'Brak jeszcze listy zadań w planie.')),
        );
      } else {
        const progressItem =
          d.tasks_total > 0
            ? el(
                'li',
                { style: { listStyle: 'none', padding: '0 0 8px', margin: '0' } },
                makeTaskProgressBar(pct, d.status === 'blocked'),
              )
            : null;
        setChildren(
          tasksRoot,
          progressItem,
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
        ? el(
            'div',
            { class: 'mono-meta' },
            `Project profile: type=${agentCtx.project_type || '-'} tags=${(agentCtx.project_tags ?? []).join(', ') || '-'}`,
          )
        : null,
      fmLines ? el('div', {}, el('div', { class: 'field-label' }, 'Frontmatter'), el('pre', { class: 'agent-pre' }, fmLines)) : null,
      logText ? el('div', {}, el('div', { class: 'field-label' }, tx('Recent Log', 'Ostatni log')), el('pre', { class: 'agent-pre' }, logText)) : null,
      el(
        'div',
        {},
        el(
          'div',
          { class: 'spec-raw-head' },
          el('div', { class: 'field-label' }, tx('Raw Markdown', 'Surowy Markdown')),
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
            tx('Open in CodeMirror', 'Otwórz w CodeMirror'),
          ),
        ),
        el('pre', { class: 'agent-pre' }, agentCtx.raw_markdown || ''),
      ),
    );
  }

  async function openSpecDialog(project, id) {
    const dialog = document.getElementById('spec-dialog');
    const errBox = document.getElementById('s-action-error');
    if (errBox) errBox.hidden = true;

    try {
      const detail = await apiFetch(`/v1/projects/${encodeURIComponent(project)}/specs/${encodeURIComponent(id)}`);
      state.activeSpec = detail;
      renderSpecDialog(detail);
      const agentCtxEl = document.getElementById('s-agent-context');
      if (agentCtxEl) agentCtxEl.open = false;
      if (dialog && !dialog.open) dialog.showModal();
      void specChecks.show(detail.project, detail.id, standing(detail).isTerminal);
    } catch (err) {
      showBanner(tx(`Could not open spec ${id}: ${err.message}`, `Nie udało się otworzyć speca ${id}: ${err.message}`), 'error');
    }
  }

  async function submitSpecMove(event) {
    event.preventDefault();
    const sp = state.activeSpec;
    if (!sp) return;
    const errBox = document.getElementById('s-action-error');
    if (errBox) errBox.hidden = true;

    try {
      await apiFetch(`/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/move`, {
        method: 'POST',
        timeoutMs: MOVE_TIMEOUT_MS,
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
      void specChecks.refresh(standing(fresh).isTerminal);
      await refreshAll();
    } catch (err) {
      if (errBox) {
        errBox.replaceChildren(...(refusalView(el, err.body) ?? [document.createTextNode(err.message)]));
        errBox.hidden = false;
      }
    }
  }

  async function submitSpecLog(event) {
    event.preventDefault();
    const sp = state.activeSpec;
    if (!sp) return;
    const errBox = document.getElementById('s-action-error');
    if (errBox) errBox.hidden = true;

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
      if (errBox) {
        errBox.textContent = err.message;
        errBox.hidden = false;
      }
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
