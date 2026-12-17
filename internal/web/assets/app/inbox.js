/* Inbox view: grouped owner questions, waiting missions with inline chat &
   permission quick-actions, and stale question withdrawal. */

import { bindImeSafeEnterSubmit, permissionQuickActions } from '/assets/mission-timeline.js';

const PENDING_QUESTION_STATUSES = new Set(['asked', 'rendered', 'published', 'received', 'confirming']);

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
  } = ctx;

  const inboxReplyDrafts = new Map();
  const inboxReplySending = new Set();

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
    return el(
      'section',
      { class: 'inbox-group inbox-waiting' },
      el('div', { class: 'inbox-group-header' }, el('h2', { class: 'inbox-group-title' }, 'Agents waiting on you'), el('span', { class: 'pill' }, String(rows.length))),
      ...rows.map((ms) => {
        const canSend = launchOn && ms.status === 'running';
        const isSending = inboxReplySending.has(ms.mission_id);
        const needsPerm = ms.activity_state === 'awaiting_permission';
        const permSpec = needsPerm ? permissionQuickActions(ms.profile, ms.activity_tool, ms.activity_detail) : null;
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
                el('span', { class: 'mono-meta' }, permSpec.hint),
              ),
              ms.activity_detail ? el('pre', { class: 'inbox-perm-cmd' }, el('code', {}, ms.activity_detail)) : null,
              quickButtons.length
                ? el('div', { class: 'inbox-perm-actions' }, ...quickButtons)
                : el('p', { class: 'mono-meta' }, 'Enable --enable-agent-launch on inkd to approve directly from Inbox.'),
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
            el('button', { type: 'submit', class: 'btn btn-primary btn-xs', disabled: !canSend || isSending }, isSending ? 'Sending…' : 'Send'),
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
                'Open in Missions',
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
     an agent polling `ink answer` sees status "withdrawn". */
  async function withdrawQuestions(rows, label) {
    if (!rows.length) return;
    const prompt = rows.length === 1 ? `Withdraw this question?\n\n${rows[0].title}` : `Withdraw ${rows.length} open questions in ${label}?`;
    if (!window.confirm(`${prompt}\n\nIt disappears from the inbox; an agent waiting on it sees "withdrawn".`)) return;

    let done = 0;
    const failed = [];
    for (const r of rows) {
      try {
        await apiFetch(`/v1/questions/${encodeURIComponent(r.question_id)}/withdraw`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ reason: 'withdrawn from the inbox as stale', actor: 'owner' }),
        });
        done += 1;
      } catch (err) {
        failed.push(`${r.title}: ${err.message}`);
      }
    }

    await refreshAll();
    if (failed.length) {
      showBanner(`Withdrew ${done}; ${failed.length} failed — ${failed[0]}`, 'error');
    } else {
      showBanner(`Withdrew ${done} question${done === 1 ? '' : 's'}.`);
    }
  }

  function renderInbox() {
    const root = document.getElementById('inbox-sections');
    const waiting = renderWaitingMissions();
    if (!state.inbox.length) {
      replaceInboxContent(root, [...(waiting ? [waiting] : []), el('div', { class: 'empty-state' }, 'No questions in this view.')]);
      return;
    }

    const keyFor = (row) => {
      switch (state.groupBy) {
        case 'spec':
          return row.spec_id ? `Spec ${row.spec_id}` : 'General / No spec';
        case 'area':
          return row.area ? `Area: ${row.area}` : 'General area';
        case 'plan':
          return row.plan_id ? `Plan: ${row.plan_id}` : 'Unplanned / Ad-hoc';
        case 'project':
          return `Project: ${row.project}`;
        default:
          return 'All Questions';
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
                  'Withdraw all',
                )
              : null,
            el('span', { class: 'pill' }, String(rows.length)),
          ),
        ),
        ...rows.map((row) => {
          const pending = isPendingQuestionStatus(row.status);
          return el(
            'div',
            { class: `inbox-item${row.critical ? ' is-critical' : ''}` },
            el(
              'button',
              {
                type: 'button',
                class: `inbox-row${row.critical ? ' is-critical' : ''}`,
                onClick: () => openQuestionDialog(row.question_id),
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
                  row.spec_id ? el('span', { class: 'pill pill-agent' }, row.spec_id) : null,
                  row.area ? el('span', { class: 'pill' }, row.area) : null,
                  row.plan_id ? el('span', { class: 'pill' }, row.plan_id) : null,
                  ...(row.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
                  el('span', { class: 'mono-meta' }, `${row.project} · ${row.status}`),
                ),
              ),
              el('span', { class: 'pill' }, pending ? 'Answer' : 'View'),
            ),
            pending
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs inbox-withdraw',
                    title: 'Withdraw this stale question (removes it from the inbox)',
                    'aria-label': `Withdraw question: ${row.title}`,
                    onClick: () => void withdrawQuestions([row], row.spec_id || row.project),
                  },
                  'Withdraw',
                )
              : null,
          );
        }),
      );
    });

    replaceInboxContent(root, [...(waiting ? [waiting] : []), ...sections]);
  }

  return {
    renderInbox,
    renderWaitingMissions,
  };
}
