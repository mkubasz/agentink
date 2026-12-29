/* Inbox view: 3-tab area-views, grouping select, waiting missions with inline
   chat & permission quick-actions, stale question withdrawal, and inline split
   answer pane sharing question-dialog.js answer guards with distinct IDs. */

import { setChildren } from '../core/dom.js';
import { renderMarkdown } from '../markdown.js';
import { bindImeSafeEnterSubmit, permissionQuickActions } from '../mission-timeline.js';
import { panelText } from '../steward/i18n.js';
import {
  buildConfirmAnswerPayload,
  buildQuestionAnswerControls,
  isClosedQuestionStatus,
  readAnswerFormFields,
  syncAnswerModeUIForForm,
  validateAnswerSubmission,
} from './question-dialog.js';

const PENDING_QUESTION_STATUSES = new Set(['asked', 'rendered', 'published', 'received', 'confirming']);

const INBOX_DETAIL_IDS = {
  form: 'inbox-q-answer-form',
  clearChoiceBtn: 'inbox-q-clear-choice-btn',
  noteInput: 'inbox-q-note-input',
  clarifyHint: 'inbox-q-clarify-hint',
  submitBtn: 'inbox-q-submit-btn',
  formError: 'inbox-q-form-error',
};

const TAB_TO_STATUS = {
  open: 'pending',
  answered: 'answered',
  all: 'all',
};

const STATUS_TO_TAB = {
  pending: 'open',
  answered: 'answered',
  all: 'all',
};

export function isPendingQuestionStatus(status) {
  return PENDING_QUESTION_STATUSES.has(status);
}

export function createInboxView(ctx) {
  const {
    state,
    el,
    apiFetch,
    showBanner,
    refreshAll,
    groupItems,
    renderInlineMarkdown,
    waitingMissions,
    missionActivityLabel,
    openQuestionDialog,
    focusMission,
    sendMissionInput,
    openMissionTimeline,
    getMissionsController,
    switchView,
    retryQuestionDelivery,
    onQuestionsWithdrawn,
    askStewardAboutDecision,
  } = ctx;

  const inboxReplyDrafts = new Map();
  const inboxReplySending = new Set();
  const retryingDeliveryIds = new Set();
  const answeredCountByProject = new Map();
  const answeredCountProbed = new Set();

  const inlineDetail = {
    id: '',
    question: null,
    loading: false,
    error: '',
    submitting: false,
    fetchSeq: 0,
    drafts: new Map(),
  };

  function currentText() {
    return panelText(document.documentElement.lang);
  }

  function isPolish() {
    return document.documentElement.lang === 'pl';
  }

  async function handleRetryDelivery(questionId) {
    if (!questionId || retryingDeliveryIds.has(questionId)) return;
    const t = currentText();
    retryingDeliveryIds.add(questionId);
    renderInbox();
    if (inlineDetail.id === questionId) renderInlineDetailPane();
    try {
      if (typeof retryQuestionDelivery === 'function') {
        await retryQuestionDelivery(questionId);
      } else {
        await apiFetch(`/v1/questions/${encodeURIComponent(questionId)}/retry-delivery`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: '{}',
        });
        showBanner(t.retryWakeQueued, 'info');
      }
    } catch (err) {
      if (err?.status === 429) {
        showBanner(t.retryWakeQueueFull, 'error');
      } else if (err?.status === 503) {
        showBanner(t.retryWakeUnavailable, 'error');
      } else if (err?.status === 403) {
        showBanner(t.retryWakeLocalOnly, 'error');
      } else if (err?.status === 409) {
        showBanner(t.retryWakeConflict(err.message || 'conflict'), 'error');
      } else {
        showBanner(t.deliveryFailedBanner(err?.message || 'retry failed'), 'error');
      }
    } finally {
      retryingDeliveryIds.delete(questionId);
      renderInbox();
      if (inlineDetail.id === questionId) renderInlineDetailPane();
    }
  }

  function syncInboxControls() {
    const activeTab = STATUS_TO_TAB[state.inboxStatus] || 'open';
    for (const btn of document.querySelectorAll('[data-inbox-tab]')) {
      const active = btn.dataset.inboxTab === activeTab;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
      btn.setAttribute('aria-selected', String(active));
    }
    for (const btn of document.querySelectorAll('[data-inbox-status]')) {
      const active = btn.dataset.inboxStatus === state.inboxStatus;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }

    const groupSel = document.getElementById('inbox-group-select');
    if (groupSel && state.groupBy) {
      groupSel.value = state.groupBy;
    }

    const projKey = state.project || '';
    const pendingQuestions = (state.worldPendingInbox ?? []).filter((r) => !state.project || r.project === state.project);
    const openTotal = pendingQuestions.length + waitingMissions().length;
    const cntOpen = document.getElementById('inbox-cnt-open');
    if (cntOpen) cntOpen.textContent = String(openTotal);

    if (state.inboxStatus === 'answered') {
      answeredCountByProject.set(projKey, (state.inbox ?? []).length);
    } else if (state.inboxStatus === 'all') {
      answeredCountByProject.set(
        projKey,
        (state.inbox ?? []).filter((r) => !isPendingQuestionStatus(r.status)).length,
      );
    }

    const cntAnswered = document.getElementById('inbox-cnt-answered');
    if (cntAnswered) {
      if (answeredCountByProject.has(projKey)) {
        cntAnswered.textContent = String(answeredCountByProject.get(projKey));
      } else {
        cntAnswered.textContent = '';
        if (state.view === 'inbox' && !answeredCountProbed.has(projKey)) {
          answeredCountProbed.add(projKey);
          const params = new URLSearchParams({ status: 'answered' });
          if (projKey) params.set('project', projKey);
          void apiFetch(`/v1/inbox?${params.toString()}`)
            .then((rows) => {
              const count = Array.isArray(rows) ? rows.length : 0;
              answeredCountByProject.set(projKey, count);
              if ((state.project || '') === projKey) {
                const node = document.getElementById('inbox-cnt-answered');
                if (node) node.textContent = String(count);
              }
            })
            .catch(() => {
              answeredCountProbed.delete(projKey);
            });
        }
      }
    }
  }

  function syncSelectedRowStyles() {
    const root = document.getElementById('inbox-sections');
    if (!root) return;
    for (const item of root.querySelectorAll('.inbox-item[data-question-id]')) {
      const selected = Boolean(inlineDetail.id && item.dataset.questionId === inlineDetail.id);
      item.classList.toggle('is-selected', selected);
      item.style.background = selected ? 'color-mix(in srgb, var(--sage) 45%, var(--surface))' : '';
      item.style.boxShadow = selected ? 'inset 3px 0 0 var(--primary)' : '';
      const rowBtn = item.querySelector('.inbox-row');
      if (rowBtn) {
        rowBtn.classList.toggle('is-selected', selected);
        if (selected) rowBtn.setAttribute('aria-current', 'true');
        else rowBtn.removeAttribute('aria-current');
      }
    }
  }

  function closeInlineDetail() {
    inlineDetail.id = '';
    inlineDetail.question = null;
    inlineDetail.loading = false;
    inlineDetail.error = '';
    inlineDetail.submitting = false;
    inlineDetail.fetchSeq += 1;

    const split = document.getElementById('inbox-split');
    const pane = document.getElementById('inbox-detail-pane');
    if (split) split.classList.remove('has-detail');
    if (pane) {
      pane.hidden = true;
      pane.replaceChildren();
    }
    syncSelectedRowStyles();
  }

  function findRoundPeers(q) {
    if (!q || isClosedQuestionStatus(q.status)) return [];
    const pending = state.worldPendingInbox ?? [];
    let peers = [];
    if (q.round_id) {
      peers = pending.filter((r) => r.project === q.project && r.round_id === q.round_id);
    } else if (q.spec_id) {
      peers = pending.filter((r) => r.project === q.project && r.spec_id === q.spec_id && !r.round_id);
    }
    if (!peers.some((r) => r.question_id === q.question_id)) {
      peers = [q, ...peers];
    }
    return peers.length > 1 ? peers : [];
  }

  function snapshotInlineDraft(q) {
    const form = document.getElementById(INBOX_DETAIL_IDS.form);
    if (!q || !form) return null;
    const { stampVal, rawChoiceVal, isClarify, itemStates, note, fields, words } = readAnswerFormFields(
      form,
      document.getElementById(INBOX_DETAIL_IDS.noteInput),
    );
    const hasAny = Boolean(words || stampVal !== null || rawChoiceVal || note);
    if (!hasAny) {
      inlineDetail.drafts.delete(q.question_id);
      return null;
    }
    const draft = {
      question_id: q.question_id,
      question_rev: q.rev || 1,
      title: q.title,
      critical: Boolean(q.critical),
      stamp: stampVal,
      choice: rawChoiceVal,
      isClarify,
      items: itemStates,
      note,
      fields,
      words,
      include: true,
      staged: true,
    };
    inlineDetail.drafts.set(q.question_id, draft);
    return draft;
  }

  function expandToQuestionDialog(q) {
    if (!q) return;
    const draft = snapshotInlineDraft(q) || inlineDetail.drafts.get(q.question_id);
    if (draft && state.roundDrafts && typeof state.roundDrafts === 'object') {
      state.roundDrafts[q.question_id] = draft;
    }
    void openQuestionDialog(q.question_id);
  }

  async function submitInlineAnswer(event) {
    event.preventDefault();
    const q = inlineDetail.question;
    if (!q || inlineDetail.submitting) return;

    const form = event.currentTarget;
    const errBox = document.getElementById(INBOX_DETAIL_IDS.formError);
    if (errBox) {
      errBox.hidden = true;
      errBox.textContent = '';
    }

    const parsed = readAnswerFormFields(form, document.getElementById(INBOX_DETAIL_IDS.noteInput));
    const validationError = validateAnswerSubmission(q, parsed);
    if (validationError) {
      if (errBox) {
        errBox.textContent = validationError;
        errBox.hidden = false;
      }
      return;
    }

    const submitBtn = document.getElementById(INBOX_DETAIL_IDS.submitBtn);
    const pl = isPolish();
    inlineDetail.submitting = true;
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = pl ? 'Wysyłanie…' : 'Submitting…';
    }

    try {
      await apiFetch(`/v1/questions/${encodeURIComponent(q.question_id)}/answer`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(buildConfirmAnswerPayload(q, parsed)),
      });

      inlineDetail.drafts.delete(q.question_id);
      if (state.roundDrafts && q.question_id in state.roundDrafts) {
        delete state.roundDrafts[q.question_id];
      }

      const projKey = state.project || '';
      if (answeredCountByProject.has(projKey)) {
        answeredCountByProject.set(projKey, answeredCountByProject.get(projKey) + 1);
      }

      const mc = getMissionsController?.();
      mc?.optimisticMarkAnswered?.([
        {
          question_id: q.question_id,
          choice: parsed.isClarify ? 'Clarify' : parsed.choiceVal,
          words: parsed.words,
          isClarify: Boolean(parsed.isClarify),
        },
      ]);
      mc?.invalidateResume?.({ silent: true });

      showBanner(
        parsed.isClarify
          ? (pl ? 'Wysłano prośbę o wyjaśnienie (bez wyboru opcji).' : 'Clarification request sent (no option selected).')
          : (pl ? 'Odpowiedź potwierdzona.' : 'Answer confirmed.'),
      );

      if (state.inboxStatus === 'pending') {
        closeInlineDetail();
      } else {
        void openInlineDetail(q.question_id, { silent: true });
      }
      await refreshAll();
    } catch (err) {
      if (errBox) {
        errBox.textContent = err.message;
        errBox.hidden = false;
      }
    } finally {
      inlineDetail.submitting = false;
      if (submitBtn && document.contains(submitBtn)) {
        submitBtn.disabled = false;
        syncAnswerModeUIForForm({
          el,
          form: document.getElementById(INBOX_DETAIL_IDS.form),
          ids: INBOX_DETAIL_IDS,
          onClarifySwitch: () => snapshotInlineDraft(inlineDetail.question),
        });
      }
    }
  }

  function renderInlineDetailPane() {
    const split = document.getElementById('inbox-split');
    const pane = document.getElementById('inbox-detail-pane');
    if (!split || !pane) return;

    if (!inlineDetail.id) {
      split.classList.remove('has-detail');
      pane.hidden = true;
      pane.replaceChildren();
      return;
    }

    split.classList.add('has-detail');
    pane.hidden = false;

    const t = currentText();
    const pl = isPolish();

    if (inlineDetail.loading && !inlineDetail.question) {
      setChildren(
        pane,
        el(
          'div',
          { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' } },
          el('span', { class: 'mono-meta' }, pl ? 'Wczytywanie pytania…' : 'Loading question…'),
          el(
            'button',
            { type: 'button', class: 'btn btn-quiet btn-xs', 'aria-label': t.close, onClick: closeInlineDetail },
            '×',
          ),
        ),
      );
      return;
    }

    if (inlineDetail.error && !inlineDetail.question) {
      setChildren(
        pane,
        el(
          'div',
          { style: { display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px', marginBottom: '10px' } },
          el('span', { class: 'field-label' }, pl ? 'Nie udało się wczytać pytania' : 'Could not load question'),
          el(
            'button',
            { type: 'button', class: 'btn btn-quiet btn-xs', 'aria-label': t.close, onClick: closeInlineDetail },
            '×',
          ),
        ),
        el('div', { class: 'form-error', role: 'alert' }, inlineDetail.error),
      );
      return;
    }

    const q = inlineDetail.question;
    if (!q) return;

    const raw = q.question ?? {};
    const isAnswered = isClosedQuestionStatus(q.status);
    const roundPeers = findRoundPeers(q);

    const headerActions = [
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          title:
            roundPeers.length > 1
              ? (pl ? 'Otwórz pełny widok rundy i wysyłkę paczki' : 'Open full Round Batch dialog')
              : (pl ? 'Otwórz pełny widok pytania z notatkami' : 'Expand full question modal with notes'),
          onClick: () => expandToQuestionDialog(q),
        },
        roundPeers.length > 1
          ? (pl ? `Runda (${roundPeers.length})` : `Round (${roundPeers.length})`)
          : (pl ? 'Rozwiń' : 'Expand'),
      ),
      typeof askStewardAboutDecision === 'function'
        ? el(
            'button',
            {
              type: 'button',
              class: 'btn btn-agent btn-xs',
              onClick: () => askStewardAboutDecision(q),
            },
            t.askSteward,
          )
        : null,
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          title: t.close,
          'aria-label': t.close,
          onClick: closeInlineDetail,
        },
        '×',
      ),
    ];

    const header = el(
      'div',
      {
        style: {
          display: 'flex',
          flexWrap: 'wrap',
          justifyContent: 'space-between',
          alignItems: 'flex-start',
          gap: '10px',
          paddingBottom: '12px',
          borderBottom: '1px solid var(--border)',
        },
      },
      el(
        'div',
        { class: 'sheet-header-main' },
        el('h2', { class: 'sheet-title' }, ...renderInlineMarkdown(q.title)),
        el(
          'div',
          { class: 'meta-row' },
          el('span', { class: 'pill' }, q.kind),
          q.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : null,
          q.spec_id ? el('span', { class: 'pill pill-agent' }, q.spec_id) : null,
          q.round_id ? el('span', { class: 'pill pill-agent' }, `round:${q.round_id}`) : null,
          q.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${q.plan_id}`) : null,
          q.area ? el('span', { class: 'pill' }, q.area) : null,
          ...(q.tags ?? []).map((tag) => el('span', { class: 'pill pill-tag' }, `#${tag}`)),
          el('span', { class: 'mono-meta' }, `${q.project} · rev ${q.rev || 1} · ${q.status}`),
        ),
      ),
      el('div', { class: 'sheet-header-actions' }, ...headerActions),
    );

    const criticalBanner = q.critical
      ? el(
          'div',
          { class: 'critical-strip', style: { borderRadius: 'var(--r-sm)' } },
          el('span', { class: 'wax-seal-dot', 'aria-hidden': 'true' }, '!'),
          el(
            'span',
            {},
            pl
              ? 'Pytanie CRITICAL — wymaga jawnego stempla Approve / Reject przed potwierdzeniem.'
              : 'CRITICAL decision — requires an explicit Approve or Reject stamp before confirmation.',
          ),
        )
      : null;

    const roundBanner =
      !isAnswered && roundPeers.length > 1
        ? el(
            'div',
            {
              style: {
                display: 'flex',
                flexWrap: 'wrap',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: '8px',
                padding: '8px 12px',
                borderRadius: 'var(--r-sm)',
                background: 'var(--surface-soft)',
                border: '1px solid var(--border-soft)',
              },
            },
            el(
              'span',
              { class: 'mono-meta' },
              pl
                ? `Część rundy (${roundPeers.length} otwartych pytań) — możesz odpowiedzieć pojedynczo lub wysłać całą rundę naraz.`
                : `Part of a ${roundPeers.length}-question round — answer inline or submit the whole round in one batch.`,
            ),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => expandToQuestionDialog(q),
              },
              pl ? 'Otwórz pakiet rundy →' : 'Open Round Batch →',
            ),
          )
        : null;

    const bodyBlock = raw.body
      ? el('div', { class: 'md-prose', style: { paddingTop: '4px' } }, ...renderMarkdown(el, raw.body))
      : null;

    const deliveryFailedBlock = q.status === 'confirmed' && q.delivery_error
      ? el(
          'div',
          { class: 'delivery-failed-box', role: 'alert' },
          el(
            'div',
            { class: 'delivery-failed-head' },
            el('span', { class: 'pill pill-danger delivery-failed-badge' }, t.deliveryFailedBadge),
            q.can_retry_delivery
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-danger btn-xs delivery-retry-btn',
                    disabled: retryingDeliveryIds.has(q.question_id),
                    dataset: { retryQuestionId: q.question_id },
                    onClick: (e) => {
                      e.stopPropagation();
                      return handleRetryDelivery(q.question_id);
                    },
                  },
                  retryingDeliveryIds.has(q.question_id) ? t.retryingWakeBtn : t.retryWakeBtn,
                )
              : null,
          ),
          el('div', { class: 'mono-meta inbox-delivery-error' }, q.delivery_error),
        )
      : null;

    const answeredBlock = isAnswered
      ? el(
          'div',
          { class: 'confirmed-box' },
          el(
            'div',
            { class: 'field-label' },
            q.status === 'withdrawn'
              ? (pl ? 'Wycofane pytanie' : 'Withdrawn Question')
              : (pl ? 'Potwierdzona odpowiedź' : 'Confirmed Answer'),
          ),
          el(
            'div',
            { class: 'md-prose' },
            ...renderMarkdown(el, q.words || (q.status === 'withdrawn' ? '(withdrawn)' : '(empty)')),
          ),
        )
      : null;

    let answerForm = null;
    if (!isAnswered) {
      const savedDraft = inlineDetail.drafts.get(q.question_id) || state.roundDrafts?.[q.question_id] || null;
      const controls = buildQuestionAnswerControls({
        el,
        q,
        raw,
        draft: savedDraft,
        renderInlineMarkdown,
        ids: INBOX_DETAIL_IDS,
        onChange: () => snapshotInlineDraft(q),
        onClear: () => snapshotInlineDraft(q),
        onClarifySelect: () => snapshotInlineDraft(q),
      });

      answerForm = el(
        'form',
        {
          id: INBOX_DETAIL_IDS.form,
          class: 'answer-form question-answer-form',
          novalidate: true,
          style: { padding: '12px 0 0', background: 'transparent' },
          onSubmit: (e) => void submitInlineAnswer(e),
        },
        el('div', { class: 'pane-kicker', style: { padding: '6px 0' } }, pl ? 'Twoja decyzja' : 'Your Decision'),
        el('div', { class: 'form-controls' }, ...controls),
        el('div', { id: INBOX_DETAIL_IDS.formError, class: 'form-error', role: 'alert', hidden: true }),
        el(
          'div',
          { class: 'sheet-footer' },
          el('button', { type: 'button', class: 'btn btn-quiet', onClick: closeInlineDetail }, t.cancel),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet',
              onClick: () => void withdrawQuestions([q], q.spec_id || q.project),
            },
            pl ? 'Wycofaj' : 'Withdraw',
          ),
          el(
            'button',
            { type: 'submit', id: INBOX_DETAIL_IDS.submitBtn, class: 'btn btn-primary' },
            pl ? 'Potwierdź odpowiedź' : 'Confirm Answer',
          ),
        ),
      );
    }

    setChildren(
      pane,
      el(
        'div',
        { style: { display: 'flex', flexDirection: 'column', gap: '12px' } },
        header,
        criticalBanner,
        roundBanner,
        bodyBlock,
        deliveryFailedBlock,
        answeredBlock,
        answerForm,
      ),
    );

    if (answerForm) {
      syncAnswerModeUIForForm({
        el,
        form: answerForm,
        ids: INBOX_DETAIL_IDS,
        onClarifySwitch: () => snapshotInlineDraft(q),
      });
    }
  }

  async function openInlineDetail(questionId, opts = {}) {
    if (!questionId) return;
    if (inlineDetail.question && inlineDetail.question.question_id !== questionId) {
      snapshotInlineDraft(inlineDetail.question);
    }

    const seq = ++inlineDetail.fetchSeq;
    const switching = inlineDetail.id !== questionId;
    inlineDetail.id = questionId;
    inlineDetail.error = '';
    if (switching) {
      inlineDetail.question = null;
      inlineDetail.loading = true;
    } else if (!opts.silent) {
      inlineDetail.loading = true;
    }

    syncSelectedRowStyles();
    if (!opts.silent || switching) {
      renderInlineDetailPane();
    }

    try {
      const q = await apiFetch(`/v1/questions/${encodeURIComponent(questionId)}`);
      if (seq !== inlineDetail.fetchSeq || inlineDetail.id !== questionId) return;
      inlineDetail.question = q;
      inlineDetail.loading = false;
      inlineDetail.error = '';
      renderInlineDetailPane();
      if (!opts.silent && window.matchMedia?.('(max-width: 980px)')?.matches) {
        document.getElementById('inbox-detail-pane')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      }
    } catch (err) {
      if (seq !== inlineDetail.fetchSeq || inlineDetail.id !== questionId) return;
      inlineDetail.loading = false;
      inlineDetail.error = err.message;
      renderInlineDetailPane();
    }
  }

  function bindInboxControls() {
    const groupSel = document.getElementById('inbox-group-select');
    if (groupSel && groupSel.dataset.inboxBound !== '1') {
      groupSel.dataset.inboxBound = '1';
      groupSel.addEventListener('change', (e) => {
        state.groupBy = e.currentTarget.value || 'spec';
        renderInbox();
      });
    }

    for (const btn of document.querySelectorAll('[data-inbox-tab]')) {
      if (btn.dataset.inboxTabBound === '1') continue;
      btn.dataset.inboxTabBound = '1';
      btn.addEventListener('click', () => {
        const tab = btn.dataset.inboxTab || 'open';
        const mappedStatus = TAB_TO_STATUS[tab] || 'pending';
        for (const other of document.querySelectorAll('[data-inbox-tab]')) {
          const active = other === btn;
          other.classList.toggle('is-active', active);
          other.setAttribute('aria-pressed', String(active));
          other.setAttribute('aria-selected', String(active));
        }
        /* app.js already handles click -> refreshAll() for buttons carrying data-inbox-status. */
        if (!btn.dataset.inboxStatus) {
          state.inboxStatus = mappedStatus;
          void refreshAll();
        }
      });
    }

    const detailPane = document.getElementById('inbox-detail-pane');
    if (detailPane && detailPane.dataset.inboxKeyBound !== '1') {
      detailPane.dataset.inboxKeyBound = '1';
      detailPane.addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && inlineDetail.id && !document.querySelector('dialog[open]')) {
          e.preventDefault();
          e.stopPropagation();
          closeInlineDetail();
        }
      });
    }
  }

  function replaceInboxContent(root, nodes) {
    const active = document.activeElement;
    let focusSnap = null;
    if (active && root.contains(active) && active.classList.contains('inbox-waiting-input')) {
      focusSnap = {
        missionId: active.dataset.missionId || '',
        start: active.selectionStart,
        end: active.selectionEnd,
      };
    }

    root.replaceChildren(...nodes);

    if (focusSnap?.missionId) {
      const restored = root.querySelector(`.inbox-waiting-input[data-mission-id="${CSS.escape(focusSnap.missionId)}"]`);
      if (restored && !restored.disabled) {
        restored.focus({ preventScroll: true });
        if (typeof focusSnap.start === 'number' && typeof focusSnap.end === 'number') {
          restored.setSelectionRange(focusSnap.start, focusSnap.end);
        }
      }
    }
  }

  async function submitInboxMissionReply(missionId, payload) {
    const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
    const text = payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '');
    if ((!isKey && !text.trim()) || inboxReplySending.has(missionId)) return;
    inboxReplySending.add(missionId);
    renderInbox();
    try {
      const ok = await sendMissionInput(missionId, isKey ? { key: payload.key.trim() } : text);
      if (ok && !isKey) inboxReplyDrafts.delete(missionId);
    } finally {
      inboxReplySending.delete(missionId);
      renderInbox();
    }
  }

  /* A mission waiting on the owner: not a question (no QuestionAsked, nothing
     for the e-ink page), so it has inline chat reply + Focus + Timeline and no
     Withdraw; it leaves when its state changes or it ends. */
  function renderWaitingMissions() {
    const rows = waitingMissions();
    if (!rows.length) return null;
    const launchOn = Boolean(state.hubStatus?.agent_launch_enabled);
    const t = currentText();
    const pl = isPolish();
    return el(
      'section',
      { class: 'inbox-group inbox-waiting' },
      el('div', { class: 'inbox-group-header' }, el('h2', { class: 'inbox-group-title' }, t.inboxWaitingHeading || 'Agents waiting on you'), el('span', { class: 'pill' }, String(rows.length))),
      ...rows.map((ms) => {
        const isExternal = ms.runtime_kind === 'external';
        const canSend = launchOn && ms.status === 'running' && !isExternal;
        const isSending = inboxReplySending.has(ms.mission_id);
        const needsPerm = ms.activity_state === 'awaiting_permission';
        const permSpec = needsPerm
          ? permissionQuickActions(ms.wait_keys, ms.activity_tool, ms.activity_detail, ms.pending_permissions)
          : null;
        const inputId = `inbox-reply-${ms.mission_id}`;
        const textarea = el('textarea', {
          id: inputId,
          class: 'mission-chat-input is-compact inbox-waiting-input',
          rows: '1',
          disabled: !canSend || isSending,
          dataset: { missionId: ms.mission_id },
          placeholder: permSpec ? permSpec.placeholder : 'Reply directly to agent… (Enter to send, Shift+Enter for new line)',
          onInput: (e) => {
            inboxReplyDrafts.set(ms.mission_id, e.currentTarget.value);
          },
        });
        textarea.value = inboxReplyDrafts.get(ms.mission_id) ?? '';

        const permBtnClass = (tone) => {
          if (tone === 'primary') return 'btn btn-primary btn-xs';
          if (tone === 'danger') return 'btn btn-danger btn-xs';
          return 'btn btn-quiet btn-xs';
        };

        const quickButtons =
          permSpec && canSend
            ? permSpec.buttons.map((b) =>
                el(
                  'button',
                  {
                    type: 'button',
                    class: permBtnClass(b.tone),
                    disabled: isSending,
                    onClick: () => void submitInboxMissionReply(ms.mission_id, b.payload),
                  },
                  b.label,
                ),
              )
            : [];

        const permPanel = permSpec
          ? el(
              'div',
              { class: 'inbox-perm-box', role: 'group', 'aria-label': `Permission approval for ${ms.activity_tool || 'command'}` },
              el(
                'div',
                { class: 'inbox-perm-head' },
                el('span', { class: 'pill pill-danger' }, ms.activity_tool ? `Permission: ${ms.activity_tool}` : 'Permission required'),
                permSpec.queuedCount > 0
                  ? el('span', { class: 'pill' }, pl ? `+${permSpec.queuedCount} w kolejce` : `+${permSpec.queuedCount} queued`)
                  : null,
                permSpec.lastKeySent
                  ? el(
                      'span',
                      { class: 'mono-meta inbox-perm-retry' },
                      pl
                        ? `Wysłano „${permSpec.lastKeySent}” · nadal czeka? Kliknij ponownie, jeśli terminal dalej pyta`
                        : `Sent "${permSpec.lastKeySent}" · still waiting? Click again if terminal still asks`,
                    )
                  : el('span', { class: 'mono-meta' }, permSpec.hint),
              ),
              ms.activity_detail ? el('pre', { class: 'inbox-perm-cmd' }, el('code', {}, ms.activity_detail)) : null,
              quickButtons.length
                ? el('div', { class: 'inbox-perm-actions' }, ...quickButtons)
                : el(
                    'p',
                    { class: 'mono-meta' },
                    isExternal
                      ? pl
                        ? 'Odpowiedz w zewnętrznym terminalu, w którym działa ta sesja.'
                        : 'Answer in the external terminal where this session is running.'
                      : 'Enable --enable-agent-launch on agentinkd to approve directly from Inbox.',
                  ),
            )
          : null;

        const replyForm = el(
          'form',
          {
            class: 'inbox-waiting-chat',
            onSubmit: (e) => {
              e.preventDefault();
              void submitInboxMissionReply(ms.mission_id, textarea.value);
            },
          },
          el('label', { for: inputId, class: 'sr-only' }, `Reply to ${ms.profile || 'agent'} mission`),
          el(
            'div',
            { class: 'mission-chat-input-row' },
            textarea,
            el('button', { type: 'submit', class: 'btn btn-primary btn-xs', disabled: !canSend || isSending }, isSending ? (pl ? 'Wysyłanie…' : 'Sending…') : (pl ? 'Wyślij' : 'Send')),
          ),
        );
        bindImeSafeEnterSubmit(textarea, replyForm);

        return el(
          'div',
          { class: `inbox-item is-waiting${needsPerm ? ' is-permission' : ''}`, dataset: { missionId: ms.mission_id } },
          el(
            'div',
            { class: 'inbox-waiting-top' },
            el(
              'div',
              { class: 'inbox-row' },
              el(
                'div',
                {},
                el('span', { class: 'inbox-row-title' }, missionActivityLabel(ms)),
                el(
                  'div',
                  { class: 'inbox-row-meta' },
                  el('span', { class: 'pill pill-agent' }, ms.profile || 'agy'),
                  ms.spec_id ? el('span', { class: 'pill' }, ms.spec_id) : null,
                  ms.prompt ? el('span', { class: 'mono-meta' }, ms.prompt.slice(0, 80)) : null,
                  el('span', { class: 'mono-meta' }, ms.project),
                ),
              ),
            ),
            el(
              'div',
              { class: 'inbox-waiting-actions' },
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  onClick: () => {
                    getMissionsController()?.selectRun(ms.mission_id);
                    switchView('missions');
                  },
                },
                t.openInMissions || 'Open in Missions',
              ),
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  disabled: !launchOn || ms.status !== 'running',
                  title: launchOn ? 'Open this agent in Rex' : 'Live launch is off on this hub',
                  onClick: () => void focusMission(ms.mission_id),
                },
                'Focus',
              ),
              el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => openMissionTimeline(ms) }, 'Timeline'),
            ),
          ),
          permPanel,
          canSend ? replyForm : null,
        );
      }),
    );
  }

  /* Withdraw = append QuestionWithdrawn; the question leaves every inbox view and
     an agent polling `agentink-cli answer` sees status "withdrawn". */
  async function withdrawQuestions(rows, label) {
    if (!rows.length) return;
    const prompt = rows.length === 1 ? `Withdraw this question?\n\n${rows[0].title}` : `Withdraw ${rows.length} open questions in ${label}?`;
    if (!window.confirm(`${prompt}\n\nIt disappears from the inbox; an agent waiting on it sees "withdrawn".`)) return;

    let done = 0;
    const doneIds = [];
    const failed = [];
    for (const r of rows) {
      try {
        await apiFetch(`/v1/questions/${encodeURIComponent(r.question_id)}/withdraw`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ reason: 'withdrawn from the inbox as stale', actor: 'owner' }),
        });
        done += 1;
        doneIds.push(r.question_id);
      } catch (err) {
        failed.push(`${r.title}: ${err.message}`);
      }
    }

    if (inlineDetail.id && doneIds.includes(inlineDetail.id)) {
      inlineDetail.drafts.delete(inlineDetail.id);
      closeInlineDetail();
    }

    if (doneIds.length && typeof onQuestionsWithdrawn === 'function') {
      onQuestionsWithdrawn(doneIds);
    }
    await refreshAll();
    if (failed.length) {
      showBanner(`Withdrew ${done}; ${failed.length} failed — ${failed[0]}`, 'error');
    } else {
      showBanner(`Withdrew ${done} question${done === 1 ? '' : 's'}.`);
    }
  }

  function renderInbox() {
    bindInboxControls();
    syncInboxControls();

    const root = document.getElementById('inbox-sections');
    if (!root) return;
    const t = currentText();
    const pl = isPolish();
    const waiting = state.inboxStatus === 'answered' ? null : renderWaitingMissions();

    if (!state.inbox.length) {
      if (inlineDetail.id) closeInlineDetail();
      replaceInboxContent(root, [
        ...(waiting ? [waiting] : []),
        el('div', { class: 'empty-state' }, pl ? 'Brak pytań w tym widoku.' : 'No questions in this view.'),
      ]);
      return;
    }

    const keyFor = (row) => {
      switch (state.groupBy) {
        case 'spec':
          return row.spec_id ? `Spec ${row.spec_id}` : (pl ? 'Ogólne / Bez speca' : 'General / No spec');
        case 'area':
          return row.area ? `${pl ? 'Obszar' : 'Area'}: ${row.area}` : (pl ? 'Obszar ogólny' : 'General area');
        case 'plan':
          return row.plan_id ? `Plan: ${row.plan_id}` : (pl ? 'Bez planu / Ad-hoc' : 'Unplanned / Ad-hoc');
        case 'project':
          return `${pl ? 'Projekt' : 'Project'}: ${row.project}`;
        default:
          return pl ? 'Wszystkie pytania' : 'All Questions';
      }
    };

    const grouped = groupItems(state.inbox, keyFor);
    const sections = Object.entries(grouped).map(([heading, rows]) => {
      const pendingRows = rows.filter((r) => isPendingQuestionStatus(r.status));
      return el(
        'section',
        { class: 'inbox-group' },
        el(
          'div',
          { class: 'inbox-group-header' },
          el('h2', { class: 'inbox-group-title' }, heading),
          el(
            'div',
            { class: 'inbox-group-actions' },
            pendingRows.length > 1
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs',
                    title: `Withdraw all ${pendingRows.length} open questions in ${heading}`,
                    onClick: () => void withdrawQuestions(pendingRows, heading),
                  },
                  pl ? 'Wycofaj wszystkie' : 'Withdraw all',
                )
              : null,
            el('span', { class: 'pill' }, String(rows.length)),
          ),
        ),
        ...rows.map((row) => {
          const pending = isPendingQuestionStatus(row.status);
          const selected = row.question_id === inlineDetail.id;
          const hasDeliveryFailure = row.status === 'confirmed' && Boolean(row.delivery_error);
          const retrying = retryingDeliveryIds.has(row.question_id);
          return el(
            'div',
            {
              class: `inbox-item${row.critical ? ' is-critical' : ''}${selected ? ' is-selected' : ''}${hasDeliveryFailure ? ' is-delivery-failed' : ''}`,
              dataset: { questionId: row.question_id },
              style: selected
                ? { background: 'color-mix(in srgb, var(--sage) 45%, var(--surface))', boxShadow: 'inset 3px 0 0 var(--primary)' }
                : undefined,
            },
            el(
              'button',
              {
                type: 'button',
                class: `inbox-row${row.critical ? ' is-critical' : ''}${selected ? ' is-selected' : ''}`,
                'aria-current': selected ? 'true' : undefined,
                onClick: () => void openInlineDetail(row.question_id),
              },
              el(
                'div',
                {},
                el('span', { class: 'inbox-row-title' }, ...renderInlineMarkdown(row.title)),
                el(
                  'div',
                  { class: 'inbox-row-meta' },
                  el('span', { class: 'pill' }, row.kind),
                  row.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : null,
                  hasDeliveryFailure ? el('span', { class: 'pill pill-danger delivery-failed-badge' }, t.deliveryFailedBadge) : null,
                  row.spec_id ? el('span', { class: 'pill pill-agent' }, row.spec_id) : null,
                  row.area ? el('span', { class: 'pill' }, row.area) : null,
                  row.plan_id ? el('span', { class: 'pill' }, row.plan_id) : null,
                  ...(row.tags ?? []).map((tag) => el('span', { class: 'pill pill-tag' }, `#${tag}`)),
                  el('span', { class: 'mono-meta' }, `${row.project} · ${row.status}`),
                ),
                hasDeliveryFailure
                  ? el('div', { class: 'mono-meta inbox-delivery-error' }, row.delivery_error)
                  : null,
              ),
              el('span', { class: 'pill' }, pending ? (t.decideBtn || 'Answer') : (pl ? 'Podgląd' : 'View')),
            ),
            el(
              'div',
              { class: 'inbox-item-actions' },
              hasDeliveryFailure && row.can_retry_delivery
                ? el(
                    'button',
                    {
                      type: 'button',
                      class: 'btn btn-danger btn-xs delivery-retry-btn',
                      disabled: retrying,
                      dataset: { retryQuestionId: row.question_id },
                      onClick: (e) => {
                        e.stopPropagation();
                        return handleRetryDelivery(row.question_id);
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
                      class: 'btn btn-agent btn-xs',
                      title: pl
                        ? 'Zapytaj Zarządcę Włości o precedensy, kompromisy lub historię decyzji'
                        : 'Ask Estate Steward about precedents, trade-offs, or decision history',
                      onClick: () => askStewardAboutDecision(row),
                    },
                    t.askSteward,
                  )
                : null,
              pending
                ? el(
                    'button',
                    {
                      type: 'button',
                      class: 'btn btn-quiet btn-xs inbox-withdraw',
                      title: pl ? 'Wycofaj to nieaktualne pytanie' : 'Withdraw this stale question (removes it from the inbox)',
                      'aria-label': `Withdraw question: ${row.title}`,
                      onClick: () => void withdrawQuestions([row], row.spec_id || row.project),
                    },
                    pl ? 'Wycofaj' : 'Withdraw',
                  )
                : null,
            ),
          );
        }),
      );
    });

    replaceInboxContent(root, [...(waiting ? [waiting] : []), ...sections]);

    if (inlineDetail.id) {
      const matchingRow = state.inbox.find((r) => r.question_id === inlineDetail.id);
      if (!matchingRow) {
        closeInlineDetail();
      } else if (
        inlineDetail.question &&
        (matchingRow.status !== inlineDetail.question.status ||
          (matchingRow.delivery_error || '') !== (inlineDetail.question.delivery_error || ''))
      ) {
        void openInlineDetail(inlineDetail.id, { silent: true });
      }
    }
  }

  function cssEscape(value) {
    if (typeof CSS !== 'undefined' && typeof CSS.escape === 'function') {
      return CSS.escape(String(value));
    }
    return String(value).replace(/["\\]/g, '\\$&');
  }

  function revealItem(target) {
    const qid =
      typeof target === 'string'
        ? target.trim()
        : String(target?.questionId ?? target?.question_id ?? target?.id ?? '').trim();
    const mid =
      typeof target === 'string'
        ? target.trim()
        : String(target?.missionId ?? target?.mission_id ?? '').trim();
    const root = document.getElementById('inbox-sections');
    if (!root) return null;

    if (qid) {
      let item = root.querySelector(`.inbox-item[data-question-id="${cssEscape(qid)}"]`);
      if (!item && Array.isArray(state.inbox) && state.inbox.some((r) => r.question_id === qid)) {
        renderInbox();
        item = root.querySelector(`.inbox-item[data-question-id="${cssEscape(qid)}"]`);
      }
      if (item) {
        void openInlineDetail(qid);
        return item;
      }
    }

    if (mid) {
      let mItem = root.querySelector(`.inbox-item[data-mission-id="${cssEscape(mid)}"]`);
      if (!mItem) {
        renderInbox();
        mItem = root.querySelector(`.inbox-item[data-mission-id="${cssEscape(mid)}"]`);
      }
      if (mItem) {
        return mItem;
      }
    }

    return null;
  }

  function selectQuestion(questionId) {
    const qid = String(questionId ?? '').trim();
    if (!qid) return null;
    return revealItem({ questionId: qid });
  }

  bindInboxControls();

  return {
    renderInbox,
    renderWaitingMissions,
    openInlineDetail,
    closeInlineDetail,
    revealItem,
    selectQuestion,
    focusQuestion: selectQuestion,
  };
}
