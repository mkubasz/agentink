/* INK-8 (ADR 0016): one mission's or expedition's timeline, read from
   GET /v1/missions/{id}/activity and kept live by its own stream, which only
   says a record landed (its seq); the record is read through GET. The stream
   is open only while attached (either in the inline Missions view or in the
   modal dialog). */

const KIND_LABELS = {
  session_start: 'Session started',
  prompt: 'Prompt',
  tool_start: 'Tool',
  tool_end: 'Tool done',
  tool_failed: 'Tool failed',
  notification: 'Notification',
  permission_request: 'Asks permission',
  turn_end: 'Turn ended',
  session_end: 'Session ended',
  hub_stopped: 'Hub stopped',
  hub_started: 'Hub started',
};

const STATE_LABELS = {
  working: 'working',
  awaiting_permission: 'needs permission',
  awaiting_prompt: 'waiting for you',
  ended: 'ended',
};

const PAGE = 500;
const CHAT_INLINE_LIMIT = 2400;
const DEFAULT_INLINE_LIMIT = 400;

/* IME-safe Enter-to-submit: Enter submits unless Shift is held or an IME
   composition is active (checking both isComposing and Safari's keyCode 229). */
export function bindImeSafeEnterSubmit(textarea, form) {
  if (!textarea || !form) return;
  textarea.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      if (event.isComposing || event.keyCode === 229) {
        return;
      }
      form.requestSubmit();
    }
  });
}

function formatSpan(ms) {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 90) return `${s} s`;
  if (s < 5400) return `${Math.round(s / 60)} min`;
  return `${(s / 3600).toFixed(1)} h`;
}

/* The gap a hub_started closes (AQ4 A): after hub_stopped the hub was down;
   with no hub_stopped before it (a crash), records may be missing since the
   last one. */
function hubGap(r, prev) {
  if (r.kind !== 'hub_started' || !prev) return '';
  const span = formatSpan(new Date(r.at) - new Date(prev.at));
  return prev.kind === 'hub_stopped'
    ? `Hub was down for ${span}.`
    : `Possible gap: the hub stopped without a marker; records may be missing for up to ${span}.`;
}

function formatBytes(n) {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} B`;
}

function formatTime(iso) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

async function getJSON(path) {
  const res = await fetch(path, { signal: AbortSignal.timeout(10_000) });
  if (!res.ok) {
    const err = new Error(`HTTP ${res.status}`);
    err.status = res.status;
    throw err;
  }
  return res.json();
}

export function createTimelineView({ el, showBanner, listEl, stateEl, liveEl, deleteBtn, onStateChange, onDeleted }) {
  const tl = { id: '', after: 0, prev: null, stream: null, loading: false, again: false, open: false, count: 0 };

  const clipped = (c) => (c?.clipped ? el('span', { class: 'mono-meta' }, ` · clipped, ${formatBytes(c.original_bytes || 0)} in all`) : null);

  const block = (label, c) =>
    c?.text
      ? el(
          'details',
          { class: 'timeline-detail' },
          el('summary', {}, label, clipped(c)),
          el('pre', { class: 'timeline-pre', role: 'region', 'aria-label': label, tabindex: '0' }, el('code', {}, c.text)),
        )
      : null;

  function renderRecord(r) {
    const hub = r.kind === 'hub_stopped' || r.kind === 'hub_started';
    const text = r.text?.text ?? '';
    const gap = hubGap(r, tl.prev);
    tl.prev = r;
    const isChatTurn = r.kind === 'prompt' || r.kind === 'turn_end';
    const inlineLimit = isChatTurn ? CHAT_INLINE_LIMIT : DEFAULT_INLINE_LIMIT;
    const kindLabel = r.kind === 'turn_end' && text ? 'Agent reply' : (KIND_LABELS[r.kind] ?? r.kind);
    return el(
      'li',
      { class: `timeline-row is-${r.kind}${hub ? ' is-hub' : ''}${isChatTurn && text ? ' is-chat-turn' : ''}`, dataset: { seq: String(r.seq) } },
      el(
        'div',
        { class: 'timeline-row-head' },
        el('time', { class: 'mono-meta', datetime: r.at }, formatTime(r.at)),
        el('span', { class: 'timeline-kind' }, kindLabel),
        r.tool ? el('span', { class: 'pill pill-agent' }, r.tool) : null,
        r.idle ? el('span', { class: 'mono-meta' }, 'idle') : null,
      ),
      gap ? el('p', { class: 'timeline-text timeline-gap' }, gap) : null,
      text && !hub ? el('p', { class: 'timeline-text' }, text.length > inlineLimit ? `${text.slice(0, inlineLimit)}…` : text) : null,
      text.length > inlineLimit ? block('Full text', r.text) : null,
      block('Input', r.input),
      block(r.kind === 'tool_failed' ? 'Error' : 'Result', r.output),
    );
  }

  function renderState(page) {
    if (!stateEl) return;
    const label = STATE_LABELS[page.state] ?? '';
    stateEl.textContent = label;
    stateEl.hidden = !label;
    stateEl.className = `pill pill-activity is-${page.state || 'none'}`;
    if (typeof onStateChange === 'function') onStateChange(page.state || '');
  }

  function emptyItem(msg) {
    return el(
      'li',
      { class: 'timeline-empty mono-meta' },
      msg || 'No activity recorded: no hook has reported yet, the run started before activity tracking, or its hooks were off.',
    );
  }

  async function loadMore() {
    if (!tl.open || !listEl) return;
    if (tl.loading) {
      tl.again = true;
      return;
    }
    tl.loading = true;
    const id = tl.id;
    try {
      for (;;) {
        const page = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?after=${tl.after}&limit=${PAGE}`);
        if (id !== tl.id || !tl.open) return;
        renderState(page);
        if (page.records?.length) {
          listEl.querySelector('.timeline-empty')?.remove();
          tl.count += page.records.length;
        }
        const stick = listEl.scrollTop + listEl.clientHeight >= listEl.scrollHeight - 16;
        listEl.append(...(page.records ?? []).map(renderRecord));
        if (stick) listEl.scrollTop = listEl.scrollHeight;
        const moved = page.next_after > tl.after;
        tl.after = Math.max(tl.after, page.next_after);
        if (!moved || (page.records ?? []).length < PAGE) break;
      }
      if (!listEl.children.length) listEl.replaceChildren(emptyItem());
    } catch (err) {
      if (id !== tl.id || !tl.open) return;
      if (err.status === 404) {
        if (!listEl.children.length) listEl.replaceChildren(emptyItem());
      } else if (liveEl) {
        liveEl.textContent = `could not read: ${err.message}`;
      }
    } finally {
      tl.loading = false;
      if (tl.again && tl.open) {
        tl.again = false;
        void loadMore();
      }
    }
  }

  function openStream() {
    closeStream();
    const es = new EventSource(`/v1/missions/${encodeURIComponent(tl.id)}/activity/stream`);
    es.onopen = () => {
      if (liveEl) liveEl.textContent = 'live';
      void loadMore();
    };
    es.onerror = () => {
      if (liveEl) liveEl.textContent = 'reconnecting';
    };
    es.addEventListener('activity', () => void loadMore());
    tl.stream = es;
  }

  function closeStream() {
    tl.stream?.close();
    tl.stream = null;
  }

  async function deleteHistory() {
    if (!tl.id) return;
    if (!window.confirm("Delete this run's whole timeline? Tool inputs and results go with it; the mission itself stays.")) return;
    try {
      const res = await fetch(`/v1/missions/${encodeURIComponent(tl.id)}/activity`, {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        signal: AbortSignal.timeout(10_000),
      });
      if (!res.ok && res.status !== 404) throw new Error(`HTTP ${res.status}`);
      tl.after = 0;
      tl.prev = null;
      tl.count = 0;
      listEl?.replaceChildren(emptyItem('History deleted.'));
      showBanner('Timeline deleted.');
      if (typeof onDeleted === 'function') onDeleted(tl.id);
    } catch (err) {
      showBanner(`Could not delete the timeline: ${err.message}`, 'error');
    }
  }

  deleteBtn?.addEventListener('click', () => void deleteHistory());

  return {
    attach(id) {
      if (!id || !listEl) return;
      if (tl.open && tl.id === id) return;
      tl.id = id;
      tl.after = 0;
      tl.prev = null;
      tl.count = 0;
      tl.open = true;
      if (stateEl) stateEl.hidden = true;
      if (liveEl) liveEl.textContent = '';
      listEl.replaceChildren();
      void loadMore();
      openStream();
    },
    detach() {
      tl.open = false;
      tl.id = '';
      tl.after = 0;
      tl.prev = null;
      tl.count = 0;
      closeStream();
    },
    currentId() {
      return tl.open ? tl.id : '';
    },
    deleteHistory,
  };
}

export function createMissionTimeline({ el, showBanner, sendInput }) {
  const dialog = document.getElementById('timeline-dialog');
  const title = document.getElementById('tl-dialog-title');
  const meta = document.getElementById('tl-dialog-meta');
  const chatForm = document.getElementById('tl-chat-form');
  const chatInput = document.getElementById('tl-chat-input');
  const chatSend = document.getElementById('tl-chat-send');
  const chatQuick = document.getElementById('tl-chat-quick');
  const chatHint = document.getElementById('tl-chat-hint');

  const modalState = {
    id: '',
    kind: 'mission',
    canSend: false,
    sending: false,
    awaitingPermission: false,
  };
  const drafts = new Map();

  function syncModalChat() {
    if (!chatForm || !chatInput || !chatSend) return;
    const show = Boolean(modalState.id && modalState.canSend && typeof sendInput === 'function');
    chatForm.hidden = !show;
    if (!show) return;
    chatInput.disabled = modalState.sending;
    chatSend.disabled = modalState.sending;
    chatSend.textContent = modalState.sending ? 'Sending…' : 'Send';
    if (chatQuick) chatQuick.hidden = !modalState.awaitingPermission || modalState.sending;
    if (chatHint) {
      chatHint.textContent = modalState.awaitingPermission
        ? 'Agent asks permission — reply or use Allow / Deny'
        : 'Enter to send · Shift+Enter for newline';
    }
  }

  const view = createTimelineView({
    el,
    showBanner,
    listEl: document.getElementById('tl-list'),
    stateEl: document.getElementById('tl-state'),
    liveEl: document.getElementById('tl-live'),
    deleteBtn: document.getElementById('tl-delete-btn'),
    onStateChange: (state) => {
      modalState.awaitingPermission = state === 'awaiting_permission';
      if (state === 'ended') modalState.canSend = false;
      syncModalChat();
    },
  });

  async function submitText(rawText) {
    if (!modalState.id || !modalState.canSend || modalState.sending || typeof sendInput !== 'function') return;
    const text = String(rawText ?? '');
    if (!text.trim()) return;
    const targetId = modalState.id;
    const targetKind = modalState.kind;
    modalState.sending = true;
    syncModalChat();
    try {
      const ok = await sendInput(targetId, text, targetKind);
      if (ok && modalState.id === targetId && chatInput) {
        drafts.delete(targetId);
        chatInput.value = '';
        chatInput.focus();
      }
    } finally {
      modalState.sending = false;
      syncModalChat();
    }
  }

  chatInput?.addEventListener('input', () => {
    if (modalState.id) drafts.set(modalState.id, chatInput.value);
  });

  bindImeSafeEnterSubmit(chatInput, chatForm);

  chatForm?.addEventListener('submit', (e) => {
    e.preventDefault();
    void submitText(chatInput?.value || '');
  });

  for (const btn of document.querySelectorAll('[data-tl-quick-reply]')) {
    btn.addEventListener('click', () => {
      void submitText(btn.dataset.tlQuickReply || '');
    });
  }

  dialog?.addEventListener('close', () => {
    if (modalState.id && chatInput) drafts.set(modalState.id, chatInput.value);
    modalState.id = '';
    modalState.canSend = false;
    view.detach();
  });

  return {
    open(id, heading, metaText = '', opts = {}) {
      if (!dialog || !id) return;
      if (modalState.id && chatInput) drafts.set(modalState.id, chatInput.value);
      modalState.id = id;
      modalState.kind = opts.kind || 'mission';
      modalState.canSend = Boolean(opts.canSend);
      modalState.awaitingPermission = Boolean(opts.awaitingPermission);
      modalState.sending = false;
      if (title) title.textContent = heading || 'Mission timeline';
      if (meta) meta.textContent = metaText;
      if (chatInput) chatInput.value = drafts.get(id) ?? '';
      syncModalChat();
      if (!dialog.open) dialog.showModal();
      view.detach();
      view.attach(id);
    },
  };
}
