/* INK-8 (ADR 0016): one mission's or expedition's timeline, read from
   GET /v1/missions/{id}/activity and kept live by its own stream, which only
   says a record landed (its seq); the record is read through GET. The stream
   is open only while the dialog is. */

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
  return prev.kind === 'hub_stopped' ? `Hub was down for ${span}.` : `Possible gap: the hub stopped without a marker; records may be missing for up to ${span}.`;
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

export function createMissionTimeline({ el, showBanner }) {
  const dialog = document.getElementById('timeline-dialog');
  const list = document.getElementById('tl-list');
  const title = document.getElementById('tl-dialog-title');
  const meta = document.getElementById('tl-dialog-meta');
  const stateEl = document.getElementById('tl-state');
  const liveEl = document.getElementById('tl-live');
  const deleteBtn = document.getElementById('tl-delete-btn');

  const tl = { id: '', after: 0, prev: null, stream: null, loading: false, again: false, open: false };

  const clipped = (c) => (c?.clipped ? el('span', { class: 'mono-meta' }, ` · clipped, ${formatBytes(c.original_bytes || 0)} in all`) : null);

  const block = (label, c) =>
    c?.text
      ? el(
          'details',
          { class: 'timeline-detail' },
          el('summary', {}, label, clipped(c)),
          el('pre', { class: 'timeline-pre' }, c.text),
        )
      : null;

  function renderRecord(r) {
    const hub = r.kind === 'hub_stopped' || r.kind === 'hub_started';
    const text = r.text?.text ?? '';
    const gap = hubGap(r, tl.prev);
    tl.prev = r;
    return el(
      'li',
      { class: `timeline-row is-${r.kind}${hub ? ' is-hub' : ''}`, dataset: { seq: String(r.seq) } },
      el(
        'div',
        { class: 'timeline-row-head' },
        el('time', { class: 'mono-meta', datetime: r.at }, formatTime(r.at)),
        el('span', { class: 'timeline-kind' }, KIND_LABELS[r.kind] ?? r.kind),
        r.tool ? el('span', { class: 'pill pill-agent' }, r.tool) : null,
        r.idle ? el('span', { class: 'mono-meta' }, 'idle') : null,
      ),
      gap ? el('p', { class: 'timeline-text timeline-gap' }, gap) : null,
      text && !hub ? el('p', { class: 'timeline-text' }, text.length > 400 ? `${text.slice(0, 400)}…` : text) : null,
      text.length > 400 ? block('Full text', r.text) : null,
      block('Input', r.input),
      block(r.kind === 'tool_failed' ? 'Error' : 'Result', r.output),
    );
  }

  function renderState(page) {
    const label = STATE_LABELS[page.state] ?? '';
    stateEl.textContent = label;
    stateEl.hidden = !label;
    stateEl.className = `pill pill-activity is-${page.state || 'none'}`;
  }

  function emptyItem() {
    return el(
      'li',
      { class: 'timeline-empty mono-meta' },
      'No activity recorded: no hook has reported yet, the run started before activity tracking, or its hooks were off.',
    );
  }

  async function loadMore() {
    if (!tl.open) return;
    if (tl.loading) {
      tl.again = true;
      return;
    }
    tl.loading = true;
    const id = tl.id;
    try {
      for (;;) {
        const page = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?after=${tl.after}&limit=${PAGE}`);
        if (id !== tl.id) return;
        renderState(page);
        if (page.records?.length) list.querySelector('.timeline-empty')?.remove();
        const stick = list.scrollTop + list.clientHeight >= list.scrollHeight - 8;
        list.append(...(page.records ?? []).map(renderRecord));
        if (stick) list.scrollTop = list.scrollHeight;
        const moved = page.next_after > tl.after;
        tl.after = Math.max(tl.after, page.next_after);
        if (!moved || (page.records ?? []).length < PAGE) break;
      }
      if (!list.children.length) list.replaceChildren(emptyItem());
    } catch (err) {
      if (id !== tl.id) return;
      if (err.status === 404) {
        if (!list.children.length) list.replaceChildren(emptyItem());
      } else {
        liveEl.textContent = `could not read: ${err.message}`;
      }
    } finally {
      tl.loading = false;
      if (tl.again) {
        tl.again = false;
        void loadMore();
      }
    }
  }

  function openStream() {
    closeStream();
    const es = new EventSource(`/v1/missions/${encodeURIComponent(tl.id)}/activity/stream`);
    es.onopen = () => {
      liveEl.textContent = 'live';
      void loadMore();
    };
    es.onerror = () => {
      liveEl.textContent = 'reconnecting';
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
    if (!window.confirm('Delete this run\'s whole timeline? Tool inputs and results go with it; the mission itself stays.')) return;
    try {
      const res = await fetch(`/v1/missions/${encodeURIComponent(tl.id)}/activity`, {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json' },
        signal: AbortSignal.timeout(10_000),
      });
      if (!res.ok && res.status !== 404) throw new Error(`HTTP ${res.status}`);
      tl.after = 0;
      tl.prev = null;
      list.replaceChildren(el('li', { class: 'timeline-empty mono-meta' }, 'History deleted.'));
      showBanner('Timeline deleted.');
    } catch (err) {
      showBanner(`Could not delete the timeline: ${err.message}`, 'error');
    }
  }

  dialog?.addEventListener('close', () => {
    tl.open = false;
    tl.id = '';
    closeStream();
  });
  deleteBtn?.addEventListener('click', () => void deleteHistory());

  return {
    open(id, heading, metaText = '') {
      if (!dialog || !id) return;
      tl.id = id;
      tl.after = 0;
      tl.prev = null;
      tl.open = true;
      title.textContent = heading || 'Mission timeline';
      meta.textContent = metaText;
      stateEl.hidden = true;
      liveEl.textContent = '';
      list.replaceChildren();
      if (!dialog.open) dialog.showModal();
      void loadMore();
      openStream();
    },
  };
}
