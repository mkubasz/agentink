/* Question Scroll modal dialog & multi-question Round Batch workflow (INK-4). */

import { setChildren } from '/assets/core/dom.js';

export const ROUND_DRAFTS_KEY = 'agentink-round-drafts:v1';

export function loadAllRoundDrafts() {
  try {
    const raw = sessionStorage.getItem(ROUND_DRAFTS_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') return parsed;
    }
  } catch {
    // Ignore sessionStorage read errors.
  }
  return {};
}

export function createQuestionDialogController(ctx) {
  const {
    state,
    el,
    apiFetch,
    showBanner,
    refreshAll,
    renderInlineMarkdown,
    renderMarkdown,
    loadQuestionScratch,
    openSpecDialog,
    renderSpecDialog,
  } = ctx;

  function persistRoundDrafts() {
    try {
      sessionStorage.setItem(ROUND_DRAFTS_KEY, JSON.stringify(state.roundDrafts));
    } catch {
      // Ignore sessionStorage write errors.
    }
  }

  function clearRoundDrafts(qids) {
    for (const id of qids) {
      delete state.roundDrafts[id];
    }
    persistRoundDrafts();
  }

  function hasDirtyRoundDrafts() {
    if (state.roundQueue.length <= 1) return false;
    return state.roundQueue.some((row) => Boolean(state.roundDrafts[row.question_id]?.staged));
  }

  function syncQuestionDirtyGuard() {
    const dialog = document.getElementById('question-dialog');
    if (!dialog) return;
    const dirty = hasDirtyRoundDrafts();
    dialog.setAttribute('closedby', dirty ? 'closerequest' : 'any');
    const warn = document.getElementById('q-dirty-warning');
    if (warn && (!dirty || !state.questionCloseArmed)) {
      warn.hidden = true;
      warn.textContent = '';
    }
  }

  function armDirtyCloseWarning() {
    state.questionCloseArmed = true;
    const warn = document.getElementById('q-dirty-warning');
    if (warn) {
      warn.textContent =
        'Masz robocze odpowiedzi zapisane dla tej rundy (zachowane w sessionStorage). Kliknij Zamknij lub naciśnij Esc ponownie, aby zamknąć, albo użyj Podsumowania rundy.';
      warn.hidden = false;
    }
    const closeBtn = document.querySelector('#question-dialog .dialog-close');
    if (closeBtn) {
      closeBtn.setAttribute('aria-describedby', 'q-dirty-warning');
      closeBtn.focus();
    }
  }

  function syncQuestionDialogView() {
    const dialog = document.getElementById('question-dialog');
    const expandBtn = document.getElementById('q-expand-btn');
    const workspace = document.getElementById('q-workspace');
    const notesBtn = document.getElementById('q-notes-toggle-btn');
    const formHidden = Boolean(document.getElementById('q-answer-form')?.hidden);
    const singlePane = formHidden && !state.questionNotesOpen;

    if (dialog) dialog.classList.toggle('is-expanded', state.questionExpanded);
    if (expandBtn) expandBtn.setAttribute('aria-pressed', state.questionExpanded ? 'true' : 'false');
    if (workspace) {
      workspace.classList.toggle('is-notes-hidden', !state.questionNotesOpen);
      workspace.classList.toggle('is-single-pane', singlePane);
    }
    if (notesBtn) notesBtn.setAttribute('aria-pressed', state.questionNotesOpen ? 'true' : 'false');
  }

  function renderQuestionAgentNotes(q, raw) {
    const root = document.getElementById('q-agent-notes');
    if (!root) return;

    const rows = [];
    if (q.spec_id) {
      rows.push(
        el(
          'div',
          { class: 'agent-note-row' },
          el('span', { class: 'agent-note-key' }, 'Spec:'),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                const qDialog = document.getElementById('question-dialog');
                if (qDialog?.open) qDialog.close();
                void openSpecDialog(q.project, q.spec_id);
              },
            },
            `Otwórz ${q.spec_id}`,
          ),
        ),
      );
    }
    if (raw.spec?.path) {
      const loc = raw.spec.anchor ? `${raw.spec.path}#${raw.spec.anchor}` : raw.spec.path;
      rows.push(el('div', { class: 'agent-note-row' }, el('span', { class: 'agent-note-key' }, 'Źródło:'), el('code', { class: 'md-code' }, loc)));
    }
    if (q.plan_id || q.area) {
      rows.push(
        el(
          'div',
          { class: 'agent-note-row' },
          el('span', { class: 'agent-note-key' }, 'Zakres:'),
          q.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${q.plan_id}`) : null,
          q.area ? el('span', { class: 'pill' }, q.area) : null,
        ),
      );
    }
    if (raw.agent?.orchestrator) {
      const rexInfo = raw.agent.rex ? [raw.agent.rex.session, raw.agent.rex.block].filter(Boolean).join(' / ') : '';
      rows.push(
        el(
          'div',
          { class: 'agent-note-row' },
          el('span', { class: 'agent-note-key' }, 'Agent:'),
          el('span', {}, rexInfo ? `${raw.agent.orchestrator} (${rexInfo})` : raw.agent.orchestrator),
        ),
      );
    }
    rows.push(el('div', { class: 'agent-note-row' }, el('span', { class: 'agent-note-key' }, 'ID pytania:'), el('code', { class: 'md-code' }, q.question_id)));
    rows.push(
      el(
        'div',
        { class: 'agent-note-row' },
        el('span', { class: 'agent-note-key' }, 'Odbiór agenta:'),
        el('code', { class: 'md-code' }, `ink answer ${q.question_id} --json`),
      ),
    );
    if (q.words) {
      rows.push(el('div', { class: 'agent-note-row' }, el('span', { class: 'agent-note-key' }, 'Zapisana odpowiedź:'), el('span', {}, q.words)));
    }

    root.replaceChildren(...rows);
  }

  function readAnswerFormFields(form) {
    const fields = {};
    const wordParts = [];

    const stampInput = form.querySelector('input[name="stamp"]:checked');
    let stampVal = null;
    if (stampInput) {
      stampVal = stampInput.value === 'true';
      fields.stamp = { kind: 'stamp', value: stampVal, confidence: 1, confirmed: true };
      wordParts.push(stampVal ? 'Approved' : 'Rejected');
    }

    const choiceInput = form.querySelector('input[name="choice"]:checked');
    const choiceVal = choiceInput ? choiceInput.value : '';
    if (choiceVal) {
      fields.choice = { kind: 'choice', value: choiceVal, confidence: 1, confirmed: true };
      wordParts.push(choiceVal);
    }

    const itemInputs = [...form.querySelectorAll('input[name="item"]')];
    const itemStates = {};
    if (itemInputs.length > 0) {
      const accepted = [];
      for (const inp of itemInputs) {
        itemStates[inp.value] = inp.checked;
        fields[`item_${inp.value}`] = { kind: 'check', value: inp.checked, confidence: 1, confirmed: true };
        if (inp.checked) accepted.push(inp.value);
      }
      wordParts.push(accepted.length ? `Accepted: ${accepted.join(', ')}` : 'None accepted');
    }

    const note = document.getElementById('q-note-input')?.value.trim() ?? '';
    if (note) {
      fields.note = { kind: 'text', value: note, confidence: 1, confirmed: true };
      wordParts.push(note);
    }

    const words = wordParts.join(' — ').trim();
    return { stampVal, choiceVal, itemStates, note, fields, words };
  }

  function collectCurrentQuestionDraft() {
    const q = state.activeQuestion;
    const form = document.getElementById('q-answer-form');
    if (!q || !form || form.hidden) return null;

    const { stampVal, choiceVal, itemStates, note, fields, words } = readAnswerFormFields(form);
    const hasAny = Boolean(words || stampVal !== null || choiceVal || note);

    return {
      question_id: q.question_id,
      question_rev: q.rev || 1,
      title: q.title,
      critical: Boolean(q.critical),
      stamp: stampVal,
      choice: choiceVal,
      items: itemStates,
      note,
      fields,
      words,
      include: true,
      staged: hasAny,
    };
  }

  function stageActiveQuestionDraft() {
    if (state.roundQueue.length <= 1 || !state.activeQuestion) return;
    const draft = collectCurrentQuestionDraft();
    if (!draft) return;
    const prev = state.roundDrafts[draft.question_id];
    if (prev && prev.include === false) {
      draft.include = false;
    }
    state.roundDrafts[draft.question_id] = draft;
    state.questionCloseArmed = false;
    persistRoundDrafts();
    renderRoundNavBar();
    syncQuestionDirtyGuard();
  }

  function buildRoundQueueFor(q) {
    const isAnswered = q.status === 'confirmed' || q.status === 'delivered';
    if (isAnswered) return [];

    let peers = [];
    if (q.round_id) {
      peers = state.worldPendingInbox.filter((r) => r.project === q.project && r.round_id === q.round_id);
    } else if (q.spec_id) {
      peers = state.worldPendingInbox.filter((r) => r.project === q.project && r.spec_id === q.spec_id && !r.round_id);
    }

    if (!peers.some((r) => r.question_id === q.question_id)) {
      peers = [q, ...peers];
    }
    return peers.length > 1 ? peers : [];
  }

  function renderRoundNavBar() {
    const bar = document.getElementById('q-round-bar');
    if (!bar) return;

    if (state.roundQueue.length <= 1) {
      bar.hidden = true;
      return;
    }

    bar.hidden = false;
    const total = state.roundQueue.length;
    const stagedCount = state.roundQueue.filter((r) => state.roundDrafts[r.question_id]?.staged).length;
    const roundLabel = state.activeQuestion?.round_id ? `Runda ${state.activeQuestion.round_id}` : `Runda ${state.activeQuestion?.spec_id || ''}`;

    document.getElementById('q-round-progress').textContent = state.roundSummaryMode
      ? `${roundLabel} · Podsumowanie`
      : `${roundLabel} · Pytanie ${state.roundIndex + 1} / ${total}`;
    document.getElementById('q-round-staged').textContent = `Zapisane roboczo: ${stagedCount}/${total}`;

    const prevBtn = document.getElementById('q-round-prev-btn');
    const nextBtn = document.getElementById('q-round-next-btn');
    const sumBtn = document.getElementById('q-round-summary-btn');
    if (prevBtn) prevBtn.disabled = state.roundSummaryMode ? false : state.roundIndex <= 0;
    if (nextBtn) nextBtn.disabled = state.roundSummaryMode || state.roundIndex >= total - 1;
    if (sumBtn) {
      sumBtn.textContent = state.roundSummaryMode ? 'Wróć do pytania' : `Podsumowanie rundy (${stagedCount}/${total})`;
    }
  }

  function renderRoundSummaryPanel() {
    const panel = document.getElementById('q-round-summary');
    const form = document.getElementById('q-answer-form');
    const errBox = document.getElementById('q-form-error');
    if (!panel) return;

    if (!state.roundSummaryMode || state.roundQueue.length <= 1) {
      panel.hidden = true;
      if (form && state.activeQuestion && state.activeQuestion.status !== 'confirmed' && state.activeQuestion.status !== 'delivered') {
        form.hidden = false;
      }
      return;
    }

    if (form) form.hidden = true;
    panel.hidden = false;

    const rows = state.roundQueue.map((row, idx) => {
      const draft = state.roundDrafts[row.question_id];
      const hasAnswer = Boolean(draft?.words);
      const missingStamp = Boolean(row.critical && (draft?.stamp === null || draft?.stamp === undefined));
      const ready = hasAnswer && !missingStamp;
      const checked = ready && draft?.include !== false;

      return el(
        'div',
        { class: `round-summary-item${missingStamp ? ' is-warn' : ''}` },
        el(
          'label',
          { class: 'round-summary-check' },
          el('input', {
            type: 'checkbox',
            checked,
            disabled: !ready,
            onChange: (e) => {
              if (state.roundDrafts[row.question_id]) {
                state.roundDrafts[row.question_id].include = e.target.checked;
                persistRoundDrafts();
                renderRoundSummaryPanel();
              }
            },
          }),
          el(
            'div',
            { class: 'round-summary-main' },
            el('div', { class: 'round-summary-title' }, `${idx + 1}. ${row.title}`, row.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : null),
            el(
              'div',
              { class: 'mono-meta' },
              missingStamp
                ? 'Brak wymaganego stempla CRITICAL (Approve/Reject) — kliknij Edytuj'
                : hasAnswer
                  ? `Odpowiedź: ${draft.words}`
                  : 'Brak roboczej odpowiedzi — kliknij Edytuj',
            ),
          ),
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              state.roundSummaryMode = false;
              state.roundIndex = idx;
              void openQuestionDialog(row.question_id, true);
            },
          },
          'Edytuj',
        ),
      );
    });

    const selectedDrafts = state.roundQueue
      .map((r) => state.roundDrafts[r.question_id])
      .filter((d) => d && d.include !== false && d.words && (!d.critical || typeof d.stamp === 'boolean'));

    const submitBtn = el(
      'button',
      {
        type: 'button',
        id: 'q-round-submit-btn',
        class: 'btn btn-primary',
        disabled: selectedDrafts.length === 0,
        onClick: () => void submitRoundBatch(selectedDrafts),
      },
      `Wyślij całą rundę (${selectedDrafts.length})`,
    );

    setChildren(
      panel,
      el('div', { class: 'pane-kicker' }, 'Podsumowanie rundy — jedna wysyłka'),
      el('p', { class: 'mono-meta' }, 'Wszystkie zaznaczone pytania zostaną potwierdzone atomowo, a sesja agenta dostanie jedno powiadomienie z ID pytań.'),
      el('div', { class: 'round-summary-list' }, ...rows),
      errBox && !errBox.hidden ? el('div', { class: 'form-error', role: 'alert' }, errBox.textContent) : null,
      el(
        'div',
        { class: 'sheet-footer' },
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet',
            onClick: () => {
              state.roundSummaryMode = false;
              renderRoundNavBar();
              renderRoundSummaryPanel();
            },
          },
          'Wróć do pytania',
        ),
        submitBtn,
      ),
    );
  }

  async function submitRoundBatch(selectedDrafts) {
    const errBox = document.getElementById('q-form-error');
    if (errBox) errBox.hidden = true;

    const roundId = state.activeQuestion?.round_id || '';
    const payload = {
      round_id: roundId,
      actor: 'owner',
      answers: selectedDrafts.map((d) => ({
        question_id: d.question_id,
        question_rev: d.question_rev || 1,
        fields: d.fields || {},
        words: d.words,
      })),
    };

    try {
      const res = await apiFetch('/v1/questions/confirm-batch', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      clearRoundDrafts(selectedDrafts.map((d) => d.question_id));
      state.roundQueue = [];
      state.roundSummaryMode = false;
      state.questionCloseArmed = false;
      syncQuestionDirtyGuard();
      document.getElementById('question-dialog').close();
      showBanner(`Potwierdzono rundę (${res.confirmed?.length ?? selectedDrafts.length} odpowiedzi) w jednej paczce.`);
      await refreshAll();
    } catch (err) {
      if (errBox) {
        const parts = [err.message];
        const itemErrs = err.body?.errors;
        if (Array.isArray(itemErrs) && itemErrs.length > 0) {
          const byId = new Map(state.roundQueue.map((r, i) => [r.question_id, `#${i + 1} ${r.title}`]));
          parts.push(...itemErrs.map((it) => `${byId.get(it.question_id) || it.question_id}: ${it.error}`));
        }
        if (Array.isArray(err.body?.committed_ids) && err.body.committed_ids.length > 0) {
          parts.push(`Zapisane ID: ${err.body.committed_ids.join(', ')}`);
        }
        if (Array.isArray(err.body?.uncommitted_ids) && err.body.uncommitted_ids.length > 0) {
          parts.push(`Niezapisane ID: ${err.body.uncommitted_ids.join(', ')}`);
        }
        errBox.textContent = parts.join(' · ');
        errBox.hidden = false;
      }
      renderRoundSummaryPanel();
    }
  }

  function buildQuestionControls(q, raw, draft = null) {
    const nodes = [];

    if (q.critical || q.kind === 'stamp') {
      nodes.push(
        el(
          'fieldset',
          { class: 'stamp-group' },
          el('legend', { class: 'field-label' }, q.critical ? 'Required Critical Stamp' : 'Decision Stamp'),
          el(
            'label',
            { class: 'stamp-choice' },
            el('input', { type: 'radio', name: 'stamp', value: 'true', required: q.critical, checked: draft?.stamp === true }),
            el('span', {}, 'Approve (Yes)'),
          ),
          el(
            'label',
            { class: 'stamp-choice is-deny' },
            el('input', { type: 'radio', name: 'stamp', value: 'false', required: q.critical, checked: draft?.stamp === false }),
            el('span', {}, 'Reject (No)'),
          ),
        ),
      );
    }

    if (Array.isArray(raw.options) && raw.options.length > 0) {
      for (const opt of raw.options) {
        const checked = draft?.choice ? draft.choice === opt.key : Boolean(opt.recommended);
        nodes.push(
          el(
            'label',
            { class: `option-card${opt.recommended ? ' is-recommended' : ''}` },
            el('input', { type: 'radio', name: 'choice', value: opt.key, checked }),
            el(
              'div',
              {},
              el(
                'div',
                {},
                el('span', { class: 'option-key' }, `${opt.key}. `),
                el('strong', {}, ...renderInlineMarkdown(opt.label)),
                ' ',
                opt.recommended ? el('span', { class: 'pill pill-rec' }, 'recommended') : null,
              ),
              opt.why ? el('div', { class: 'mono-meta' }, ...renderInlineMarkdown(opt.why)) : null,
              opt.cost ? el('div', { class: 'mono-meta' }, 'Cost: ', ...renderInlineMarkdown(opt.cost)) : null,
            ),
          ),
        );
      }
    }

    if (Array.isArray(raw.items) && raw.items.length > 0) {
      for (const it of raw.items) {
        const checked = draft?.items && typeof draft.items[it.id] === 'boolean' ? draft.items[it.id] : true;
        nodes.push(
          el(
            'label',
            { class: 'option-card' },
            el('input', { type: 'checkbox', name: 'item', value: it.id, checked }),
            el('div', {}, el('strong', {}, `${it.id}${it.severity ? ` [${it.severity}]` : ''}: `), el('span', {}, ...renderInlineMarkdown(it.text))),
          ),
        );
      }
    }

    const noteArea = el('textarea', {
      id: 'q-note-input',
      class: 'text-area',
      placeholder: 'Optional rationale or free-text answer...',
      maxlength: '3500',
    });
    if (draft?.note) noteArea.value = draft.note;

    nodes.push(el('label', { for: 'q-note-input', class: 'field-label' }, 'Note / owner words'), noteArea);

    return nodes;
  }

  async function openQuestionDialog(id, keepRound = false) {
    const dialog = document.getElementById('question-dialog');
    const errBox = document.getElementById('q-form-error');
    errBox.hidden = true;
    state.questionCloseArmed = false;

    try {
      const q = await apiFetch(`/v1/questions/${encodeURIComponent(id)}`);
      state.activeQuestion = q;
      const raw = q.question ?? {};

      if (!keepRound) {
        state.roundQueue = buildRoundQueueFor(q);
        state.roundSummaryMode = false;
      }
      if (state.roundQueue.length > 0) {
        const foundIdx = state.roundQueue.findIndex((r) => r.question_id === q.question_id);
        state.roundIndex = foundIdx >= 0 ? foundIdx : 0;
      } else {
        state.roundIndex = 0;
      }

      document.getElementById('q-dialog-title').replaceChildren(...renderInlineMarkdown(q.title));
      setChildren(
        document.getElementById('q-dialog-meta'),
        el('span', { class: 'pill' }, q.kind),
        q.spec_id ? el('span', { class: 'pill pill-agent' }, q.spec_id) : null,
        q.round_id ? el('span', { class: 'pill pill-agent' }, `round:${q.round_id}`) : null,
        q.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${q.plan_id}`) : null,
        q.area ? el('span', { class: 'pill' }, q.area) : null,
        ...(q.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
        el('span', { class: 'mono-meta' }, `${q.project} · rev ${q.rev || 1} · ${q.status}`),
      );
      document.getElementById('q-dialog-critical').hidden = !q.critical;

      const bodyRoot = document.getElementById('q-dialog-body');
      const bodyNodes = [];
      if (raw.body) {
        bodyNodes.push(el('div', { class: 'md-prose' }, ...renderMarkdown(raw.body)));
      }
      const isAnswered = q.status === 'confirmed' || q.status === 'delivered';
      if (isAnswered) {
        bodyNodes.push(
          el(
            'div',
            { class: 'confirmed-box' },
            el('div', { class: 'field-label' }, 'Confirmed Answer'),
            el('div', { class: 'md-prose' }, ...renderMarkdown(q.words || '(empty)')),
          ),
        );
      }
      bodyRoot.replaceChildren(...bodyNodes);

      const form = document.getElementById('q-answer-form');
      const controls = document.getElementById('q-form-controls');
      if (isAnswered) {
        form.hidden = true;
        controls.replaceChildren();
      } else {
        form.hidden = false;
        controls.replaceChildren(...buildQuestionControls(q, raw, state.roundDrafts[q.question_id]));
      }

      const scratchEl = document.getElementById('q-owner-scratch');
      if (scratchEl) {
        scratchEl.value = loadQuestionScratch(q.question_id);
      }
      const copyScratchBtn = document.getElementById('q-copy-scratch-btn');
      if (copyScratchBtn) {
        copyScratchBtn.hidden = isAnswered;
      }
      renderQuestionAgentNotes(q, raw);
      renderRoundNavBar();
      renderRoundSummaryPanel();
      syncQuestionDialogView();
      syncQuestionDirtyGuard();

      if (!dialog.open) dialog.showModal();
      bodyRoot.scrollTop = 0;
      const sidePane = document.getElementById('q-side-pane');
      if (sidePane) sidePane.scrollTop = 0;
      const workspace = document.getElementById('q-workspace');
      if (workspace) workspace.scrollTop = 0;
    } catch (err) {
      showBanner(`Could not open question: ${err.message}`);
    }
  }

  async function submitQuestionAnswer(event) {
    event.preventDefault();
    const q = state.activeQuestion;
    if (!q) return;

    const errBox = document.getElementById('q-form-error');
    errBox.hidden = true;

    const { stampVal, fields, words } = readAnswerFormFields(event.currentTarget);
    if (q.critical && stampVal === null) {
      errBox.textContent = 'Select Approve or Reject stamp before submitting a critical question.';
      errBox.hidden = false;
      return;
    }
    if (!words) {
      errBox.textContent = 'Select an option or enter an answer note.';
      errBox.hidden = false;
      return;
    }

    try {
      await apiFetch(`/v1/questions/${encodeURIComponent(q.question_id)}/answer`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          question_rev: q.rev || 1,
          fields,
          words,
          actor: 'owner',
        }),
      });
      clearRoundDrafts([q.question_id]);
      state.questionCloseArmed = false;
      document.getElementById('question-dialog').close();
      await refreshAll();
      const specDialog = document.getElementById('spec-dialog');
      if (specDialog.open && state.activeSpec) {
        const fresh = await apiFetch(
          `/v1/projects/${encodeURIComponent(state.activeSpec.project)}/specs/${encodeURIComponent(state.activeSpec.id)}`,
        );
        state.activeSpec = fresh;
        renderSpecDialog(fresh);
      }
    } catch (err) {
      errBox.textContent = err.message;
      errBox.hidden = false;
    }
  }

  return {
    hasDirtyRoundDrafts,
    syncQuestionDirtyGuard,
    armDirtyCloseWarning,
    syncQuestionDialogView,
    stageActiveQuestionDraft,
    renderRoundNavBar,
    renderRoundSummaryPanel,
    openQuestionDialog,
    submitQuestionAnswer,
  };
}
