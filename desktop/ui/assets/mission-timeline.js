/* INK-8 (ADR 0016): one mission's or expedition's timeline, read from
   GET /v1/missions/{id}/activity and kept live by its own stream, which only
   says a record landed (its seq); the record is read through GET. The stream
   is open only while attached (either in the inline Missions view or in the
   modal dialog). */

import { attachComposerEnhancements } from '/assets/attachments.js';
import { createJsonViewer, summarizeJSON, tryParseJSON } from '/assets/json-viewer.js';
import { copyWithFeedback, renderMarkdown } from '/assets/markdown.js';
import { toolWritePath } from '/assets/mission-changes.js';
import { isToolGroupKind, summarizeToolGroup } from '/assets/app/zen-state.js';

const KIND_LABELS = {
  session_start: 'Session started',
  prompt: 'Prompt',
  tool_start: 'Tool',
  tool_end: 'Tool done',
  tool_failed: 'Tool failed',
  notification: 'Notification',
  permission_request: 'Asks permission',
  subagent_start: 'Subagent started',
  subagent_stop: 'Subagent finished',
  turn_end: 'Turn ended',
  assistant_message: 'Agent message',
  thinking: 'Thinking',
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
const TAIL_PAGE = 200;
const CHAT_INLINE_LIMIT = 12000;
const DEFAULT_INLINE_LIMIT = 600;
const SCROLL_BOTTOM_THRESHOLD_PX = 24;

function plPlural(n, one, few, many) {
  if (n === 1) return one;
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 10 || mod100 >= 20)) return few;
  return many;
}

function formatToolGroupSummary(records) {
  const pl = typeof document !== 'undefined' && document.documentElement?.lang === 'pl';
  const { toolCount, commandCount, fileCount } = summarizeToolGroup(records);
  if (toolCount > 0) {
    const parts = [
      pl
        ? `${toolCount} ${plPlural(toolCount, 'narzędzie', 'narzędzia', 'narzędzi')}`
        : `${toolCount} ${toolCount === 1 ? 'tool' : 'tools'}`,
    ];
    if (commandCount > 0) {
      parts.push(
        pl
          ? `${commandCount} ${plPlural(commandCount, 'komenda', 'komendy', 'komend')}`
          : `${commandCount} ${commandCount === 1 ? 'command' : 'commands'}`,
      );
    }
    if (fileCount > 0) {
      parts.push(
        pl
          ? `${fileCount} ${plPlural(fileCount, 'plik', 'pliki', 'plików')}`
          : `${fileCount} ${fileCount === 1 ? 'file' : 'files'}`,
      );
    }
    return parts.join(' · ');
  }
  const n = records.length;
  return pl ? `Rozumowanie (${n})` : `Thinking (${n})`;
}

export function isOwnerQuestionTool(tool) {
  return tool === 'ask_question' || tool === 'AskUserQuestion';
}

/* Permission & interactive TUI choice actions. The keys come from the
   mission's profile (`wait_keys` on the mission view, resolved by the hub
   for what it waits on now: a command menu, an owner question, or an agy
   subagent's command behind the root-pane banner). A profile that names no
   keys falls back to y / n text replies. */
export function permissionQuickActions(waitKeys, activityTool, activityDetail = '', pendingPermissions = null) {
  const keys = Array.isArray(waitKeys) ? waitKeys.filter((k) => k && k.key) : [];
  const pending = Array.isArray(pendingPermissions) ? pendingPermissions : [];
  const queuedCount = pending.length > 1 ? pending.length - 1 : 0;
  const lastKeySent = pending[0]?.last_key_sent ? String(pending[0].last_key_sent) : '';
  const question = isOwnerQuestionTool(activityTool);
  if (keys.length) {
    const labels = keys.map((k) => k.label || k.key).join(' · ');
    return {
      placeholder: question
        ? 'Agent asked a choice question in terminal — pick above, Focus pane, or send reply…'
        : 'Agent needs permission — pick above or send custom input…',
      hint: question ? `Choice question in terminal — ${labels}` : `Permission — ${labels}`,
      detail: activityDetail || '',
      queuedCount,
      lastKeySent,
      buttons: keys.map((k) => ({
        label: k.label || k.key,
        payload: { key: k.key },
        tone: k.tone || 'quiet',
      })),
    };
  }
  return {
    placeholder: 'Agent needs permission — reply or click Allow / Deny…',
    hint: 'Agent asks permission — reply or use Allow / Deny',
    detail: activityDetail || '',
    queuedCount,
    lastKeySent,
    buttons: [
      { label: 'Allow (y)', payload: { text: 'y' }, tone: 'primary' },
      { label: 'Deny (n)', payload: { text: 'n' }, tone: 'danger' },
    ],
  };
}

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

export function createTimelineView({
  el,
  showBanner,
  listEl,
  stateEl,
  liveEl,
  deleteBtn,
  matchCountEl,
  onStateChange,
  onDeleted,
  onOpenFile,
  onOpenCode,
  onOpenDiff,
  groupTools = false,
  onUnreadChange = null,
  onRecordsChange = null,
}) {
  const tl = {
    id: '',
    after: 0,
    oldestSeq: 0,
    hasMoreBefore: false,
    initialized: false,
    gen: 0,
    stream: null,
    loading: false,
    loadingOlder: false,
    again: false,
    open: false,
    live: true,
    count: 0,
    query: '',
    kind: 'all',
    groupTools: Boolean(groupTools),
    records: [],
    unreadCount: 0,
  };
  const groupRecordsMap = new WeakMap();
  let loadOlderRow = null;
  let loadOlderBtn = null;

  function loadOlderLabel(busy) {
    const pl = typeof document !== 'undefined' && document.documentElement?.lang === 'pl';
    if (busy) return pl ? 'Wczytywanie starszych…' : 'Loading older…';
    return pl ? 'Wczytaj starsze' : 'Load older';
  }

  function syncLoadOlderButton() {
    if (!listEl) return;
    if (!tl.open || !tl.hasMoreBefore || isFiltered()) {
      if (loadOlderRow) {
        loadOlderRow.remove();
        loadOlderRow = null;
        loadOlderBtn = null;
      }
      return;
    }
    if (!loadOlderRow) {
      loadOlderBtn = el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs timeline-load-older',
          disabled: tl.loadingOlder,
          onClick: () => void loadOlder(),
        },
        loadOlderLabel(tl.loadingOlder),
      );
      loadOlderRow = el('li', { class: 'timeline-load-older-row' }, loadOlderBtn);
    } else if (loadOlderBtn) {
      loadOlderBtn.disabled = tl.loadingOlder;
      loadOlderBtn.textContent = loadOlderLabel(tl.loadingOlder);
    }
    if (listEl.children?.[0] !== loadOlderRow) {
      if (typeof listEl.prepend === 'function') {
        listEl.prepend(loadOlderRow);
      } else if (typeof listEl.insertBefore === 'function') {
        listEl.insertBefore(loadOlderRow, listEl.children?.[0] ?? null);
      } else {
        listEl.append(loadOlderRow);
      }
    }
  }

  function isNearBottom() {
    if (!listEl) return true;
    const scrollHeight = Number(listEl.scrollHeight || 0);
    const clientHeight = Number(listEl.clientHeight || 0);
    const scrollTop = Number(listEl.scrollTop || 0);
    return scrollTop + clientHeight >= scrollHeight - SCROLL_BOTTOM_THRESHOLD_PX;
  }

  function setUnread(next, force = false) {
    const val = Math.max(0, next);
    if (!force && val === tl.unreadCount) return;
    tl.unreadCount = val;
    if (typeof onUnreadChange === 'function') onUnreadChange(val);
  }

  function buildGroupedNodes(recs, prevBeforeBatch = null) {
    const nodes = [];
    for (let i = 0; i < recs.length; i += 1) {
      const r = recs[i];
      const prevRec = i > 0 ? recs[i - 1] : prevBeforeBatch;
      if (isToolGroupKind(r.kind)) {
        const lastNode = nodes[nodes.length - 1] ?? null;
        if (lastNode && lastNode.classList?.contains('timeline-tool-group')) {
          const groupRecs = groupRecordsMap.get(lastNode) ?? [];
          groupRecs.push(r);
          groupRecordsMap.set(lastNode, groupRecs);
          const innerList = lastNode.querySelector('.timeline-tool-group-list');
          if (innerList) innerList.append(renderRecord(r, prevRec));
          const summaryEl = lastNode.querySelector('summary');
          if (summaryEl) summaryEl.textContent = formatToolGroupSummary(groupRecs);
        } else {
          const groupRecs = [r];
          const summaryEl = el('summary', {});
          summaryEl.textContent = formatToolGroupSummary(groupRecs);
          const innerList = el('ul', { class: 'timeline-tool-group-list' }, renderRecord(r, prevRec));
          const detailsEl = el('details', { class: 'timeline-tool-group' }, summaryEl, innerList);
          groupRecordsMap.set(detailsEl, groupRecs);
          nodes.push(detailsEl);
        }
      } else {
        nodes.push(renderRecord(r, prevRec));
      }
    }
    return nodes;
  }

  function appendRecordsToList(recs, prevBeforeBatch = null) {
    if (!listEl || !recs.length) return;
    if (!tl.groupTools) {
      listEl.append(...recs.map((r, i) => renderRecord(r, i > 0 ? recs[i - 1] : prevBeforeBatch)));
      return;
    }
    for (let i = 0; i < recs.length; i += 1) {
      const r = recs[i];
      const prevRec = i > 0 ? recs[i - 1] : prevBeforeBatch;
      if (isToolGroupKind(r.kind)) {
        const lastEl = listEl.children?.[listEl.children.length - 1] ?? null;
        if (lastEl && lastEl.classList?.contains('timeline-tool-group')) {
          const groupRecs = groupRecordsMap.get(lastEl) ?? [];
          groupRecs.push(r);
          groupRecordsMap.set(lastEl, groupRecs);
          const innerList = lastEl.querySelector('.timeline-tool-group-list');
          if (innerList) innerList.append(renderRecord(r, prevRec));
          const summaryEl = lastEl.querySelector('summary');
          if (summaryEl) summaryEl.textContent = formatToolGroupSummary(groupRecs);
        } else {
          const groupRecs = [r];
          const summaryEl = el('summary', {});
          summaryEl.textContent = formatToolGroupSummary(groupRecs);
          const innerList = el('ul', { class: 'timeline-tool-group-list' }, renderRecord(r, prevRec));
          const detailsEl = el('details', { class: 'timeline-tool-group' }, summaryEl, innerList);
          groupRecordsMap.set(detailsEl, groupRecs);
          listEl.append(detailsEl);
        }
      } else {
        listEl.append(renderRecord(r, prevRec));
      }
    }
  }

  function insertNodesBefore(parent, nodes, refNode) {
    for (const node of nodes) {
      if (typeof parent.insertBefore === 'function') {
        parent.insertBefore(node, refNode);
      } else if (!refNode) {
        parent.append(node);
      } else {
        parent.prepend(node);
      }
    }
  }

  function prependRecordsToList(olderRecs, prevFirstExisting = null) {
    if (!listEl || !olderRecs.length) return;
    const firstContentEl =
      loadOlderRow && listEl.children?.[0] === loadOlderRow
        ? (listEl.children?.[1] ?? null)
        : (listEl.children?.[0] ?? null);

    let anchorEl = firstContentEl;
    if (
      prevFirstExisting &&
      prevFirstExisting.kind === 'hub_started' &&
      anchorEl &&
      anchorEl.dataset?.seq === String(prevFirstExisting.seq)
    ) {
      const updatedBoundary = renderRecord(prevFirstExisting, olderRecs[olderRecs.length - 1]);
      if (typeof listEl.insertBefore === 'function') {
        listEl.insertBefore(updatedBoundary, anchorEl);
      } else {
        listEl.prepend(updatedBoundary);
      }
      anchorEl.remove();
      anchorEl = updatedBoundary;
    }

    if (!tl.groupTools) {
      const nodes = olderRecs.map((r, i) => renderRecord(r, i > 0 ? olderRecs[i - 1] : null));
      insertNodesBefore(listEl, nodes, anchorEl);
      return;
    }

    // Merge contiguous trailing tool/thinking records into an existing leading tool group
    // without replacing the <details> element or resetting its open state.
    let splitIdx = olderRecs.length;
    if (anchorEl && anchorEl.classList?.contains('timeline-tool-group')) {
      while (splitIdx > 0 && isToolGroupKind(olderRecs[splitIdx - 1].kind)) {
        splitIdx -= 1;
      }
    }

    if (splitIdx < olderRecs.length && anchorEl) {
      const trailingTools = olderRecs.slice(splitIdx);
      const innerList = anchorEl.querySelector('.timeline-tool-group-list');
      if (innerList) {
        const firstInner = innerList.children?.[0] ?? null;
        const toolNodes = trailingTools.map((r, idx) => {
          const globalIdx = splitIdx + idx;
          const prevRec = globalIdx > 0 ? olderRecs[globalIdx - 1] : null;
          return renderRecord(r, prevRec);
        });
        insertNodesBefore(innerList, toolNodes, firstInner);
      }
      const existingGroupRecs = groupRecordsMap.get(anchorEl) ?? [];
      const mergedGroupRecs = [...trailingTools, ...existingGroupRecs];
      groupRecordsMap.set(anchorEl, mergedGroupRecs);
      const summaryEl = anchorEl.querySelector('summary');
      if (summaryEl) summaryEl.textContent = formatToolGroupSummary(mergedGroupRecs);
    }

    const prefixRecs = olderRecs.slice(0, splitIdx);
    if (prefixRecs.length) {
      const prefixNodes = buildGroupedNodes(prefixRecs, null);
      insertNodesBefore(listEl, prefixNodes, anchorEl);
    }
  }

  if (listEl && typeof listEl.addEventListener === 'function') {
    listEl.addEventListener(
      'scroll',
      () => {
        if (tl.unreadCount > 0 && isNearBottom()) {
          setUnread(0);
        }
      },
      { passive: true },
    );
  }

  const clipped = (c) => (c?.clipped ? el('span', { class: 'mono-meta' }, ` · clipped, ${formatBytes(c.original_bytes || 0)} in all`) : null);

  const block = (label, c, toolName = '') => {
    if (!c?.text) return null;
    const parsedJson = tryParseJSON(c.text);
    const jsonSummary = parsedJson ? summarizeJSON(parsedJson) : '';
    const blockTitle = toolName ? `${toolName} · ${label}` : label;
    const bodySlot = el('div', { class: 'timeline-detail-body' });
    let mounted = false;

    const mountBody = () => {
      if (mounted) return;
      mounted = true;
      if (parsedJson) {
        const viewer = createJsonViewer({
          el,
          rawText: c.text,
          parsedValue: parsedJson,
          title: blockTitle,
          onOpenCode,
        });
        if (viewer) {
          bodySlot.replaceChildren(viewer);
          return;
        }
      }

      const liveTip = el('span', { class: 'copy-tip', role: 'status' });
      const copyBtn = el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          'aria-label': `Copy ${blockTitle}`,
          onClick: (e) => copyWithFeedback(e.currentTarget, c.text, liveTip),
        },
        'Copy',
      );
      const cmBtn =
        typeof onOpenCode === 'function'
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                'aria-label': `Open ${blockTitle} in CodeMirror`,
                onClick: () =>
                  onOpenCode({
                    title: blockTitle,
                    language: label === 'Full text' ? 'markdown' : 'text',
                    content: c.text,
                  }),
              },
              'CodeMirror',
            )
          : null;

      bodySlot.replaceChildren(
        el(
          'div',
          { class: 'timeline-pre-bar' },
          el('span', { class: 'mono-meta' }, `${c.text.length} chars`),
          el('div', { class: 'timeline-pre-actions' }, cmBtn, el('span', { class: 'copy-wrap' }, copyBtn, liveTip)),
        ),
        el('pre', { class: 'timeline-pre', role: 'region', 'aria-label': label, tabindex: '0' }, el('code', {}, c.text)),
      );
    };

    return el(
      'details',
      {
        class: `timeline-detail${parsedJson ? ' is-json' : ''}`,
        onToggle: (e) => {
          if (e.currentTarget.open) mountBody();
        },
      },
      el(
        'summary',
        {},
        el('span', { class: 'timeline-detail-label' }, label),
        parsedJson ? el('span', { class: 'pill pill-muted timeline-json-pill' }, 'JSON') : null,
        jsonSummary ? el('span', { class: 'mono-meta timeline-json-summary' }, jsonSummary) : null,
        clipped(c),
      ),
      bodySlot,
    );
  };

  /* INK-13: a finished Write/Edit row opens the mission's Changes tab at the
     file it wrote (inline Missions view only). */
  function diffLink(r) {
    if (typeof onOpenDiff !== 'function' || r.kind !== 'tool_end') return null;
    const path = toolWritePath(r);
    if (!path) return null;
    const name = path.split('/').pop();
    return el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs timeline-diff-link',
        title: path,
        'aria-label': `diff ${name}`,
        onClick: () => onOpenDiff({ path }),
      },
      'diff',
    );
  }

  function renderRecord(r, prevRecord = null) {
    const hub = r.kind === 'hub_stopped' || r.kind === 'hub_started';
    const text = r.text?.text ?? '';
    const gap = hubGap(r, prevRecord);
    const isThinking = r.kind === 'thinking';
    const isChatTurn = r.kind === 'prompt' || r.kind === 'turn_end' || r.kind === 'assistant_message' || isThinking;
    const inlineLimit = isChatTurn ? CHAT_INLINE_LIMIT : DEFAULT_INLINE_LIMIT;
    const kindLabel = r.kind === 'turn_end' && text ? 'Agent reply' : (KIND_LABELS[r.kind] ?? r.kind);
    const mdOpts = { onOpenFile, onOpenCode };
    const displayText = text.length > inlineLimit ? `${text.slice(0, inlineLimit)}…` : text;
    const md = () => el('div', { class: 'timeline-md md-prose' }, ...renderMarkdown(el, displayText, mdOpts));
    /* INK-15: an agent's reasoning stays folded under its first line. */
    const bodyNode =
      text && !hub
        ? isThinking
          ? el(
              'details',
              { class: 'timeline-thinking' },
              el('summary', {}, el('span', { class: 'timeline-thinking-preview' }, text.split('\n', 1)[0].slice(0, 160))),
              md(),
            )
          : isChatTurn || r.kind === 'notification'
            ? md()
            : el('p', { class: 'timeline-text' }, displayText)
        : null;
    return el(
      'li',
      { class: `timeline-row is-${r.kind}${hub ? ' is-hub' : ''}${isChatTurn && text ? ' is-chat-turn' : ''}`, dataset: { seq: String(r.seq) } },
      el(
        'div',
        { class: 'timeline-row-head' },
        el('time', { class: 'mono-meta', datetime: r.at }, formatTime(r.at)),
        el('span', { class: 'timeline-kind' }, kindLabel),
        r.subagent_id
          ? el('span', { class: 'pill pill-subagent', title: r.subagent_id }, r.subagent_type || `subagent:${String(r.subagent_id).slice(0, 8)}`)
          : null,
        r.tool ? el('span', { class: 'pill pill-agent' }, r.tool) : null,
        r.idle ? el('span', { class: 'mono-meta' }, 'idle') : null,
        diffLink(r),
      ),
      gap ? el('p', { class: 'timeline-text timeline-gap' }, gap) : null,
      bodyNode,
      text.length > inlineLimit ? block('Full text', r.text, r.tool || kindLabel) : null,
      block('Input', r.input, r.tool),
      block(r.kind === 'tool_failed' ? 'Error' : 'Result', r.output, r.tool),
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

  function isFiltered() {
    return Boolean(tl.query.trim()) || (tl.kind && tl.kind !== 'all');
  }

  function updateMatchBadge(matched, total) {
    if (!matchCountEl) return;
    if (!isFiltered()) {
      matchCountEl.hidden = true;
      matchCountEl.textContent = '';
      return;
    }
    matchCountEl.hidden = false;
    matchCountEl.textContent = `${matched} / ${total} matches`;
  }

  async function loadOlder() {
    if (!tl.open || !listEl || tl.loadingOlder || !tl.hasMoreBefore || !tl.oldestSeq || isFiltered()) return;
    tl.loadingOlder = true;
    syncLoadOlderButton();
    const gen = tl.gen;
    const id = tl.id;
    const beforeSeq = tl.oldestSeq;
    try {
      const page = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?before=${beforeSeq}&limit=${TAIL_PAGE}`);
      if (gen !== tl.gen || id !== tl.id || !tl.open || isFiltered()) return;
      const olderRecs = page.records ?? [];
      const prevScrollHeight = Number(listEl.scrollHeight || 0);
      const prevFirstExisting = tl.records[0] ?? null;

      tl.hasMoreBefore = Boolean(page.has_more_before);
      if (olderRecs.length) {
        tl.records = [...olderRecs, ...tl.records];
        tl.count = tl.records.length;
        tl.oldestSeq = tl.records[0]?.seq ?? 0;
        prependRecordsToList(olderRecs, prevFirstExisting);
      }
      syncLoadOlderButton();

      const nextScrollHeight = Number(listEl.scrollHeight || 0);
      const delta = nextScrollHeight - prevScrollHeight;
      if (delta !== 0) {
        listEl.scrollTop = Number(listEl.scrollTop || 0) + delta;
      }
      if (olderRecs.length && typeof onRecordsChange === 'function') {
        onRecordsChange([...tl.records]);
      }
    } catch (err) {
      if (gen !== tl.gen || id !== tl.id || !tl.open) return;
      if (liveEl) {
        liveEl.textContent = `could not load older: ${err.message}`;
      }
    } finally {
      if (gen !== tl.gen) return;
      tl.loadingOlder = false;
      syncLoadOlderButton();
    }
  }

  async function loadMore() {
    if (!tl.open || !listEl) return;
    if (tl.loading) {
      tl.again = true;
      return;
    }
    tl.loading = true;
    const gen = tl.gen;
    const id = tl.id;
    const activeQuery = tl.query.trim();
    const activeKind = tl.kind || 'all';
    const filtered = Boolean(activeQuery) || activeKind !== 'all';
    try {
      if (filtered) {
        syncLoadOlderButton();
        const params = new URLSearchParams({ limit: String(PAGE) });
        if (activeQuery) params.set('q', activeQuery);
        if (activeKind !== 'all') params.set('kind', activeKind);
        const page = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?${params.toString()}`);
        if (gen !== tl.gen || id !== tl.id || !tl.open || activeQuery !== tl.query.trim() || activeKind !== (tl.kind || 'all')) return;
        renderState(page);
        const recs = page.records ?? [];
        tl.count = recs.length;
        updateMatchBadge(page.total_matched ?? recs.length, page.total_records ?? recs.length);
        if (recs.length) {
          listEl.replaceChildren(...recs.map((r, i) => renderRecord(r, i > 0 ? recs[i - 1] : null)));
        } else {
          const msg = activeQuery
            ? `No mission log records match "${activeQuery}".`
            : `No ${activeKind} log records in this mission.`;
          listEl.replaceChildren(emptyItem(msg));
        }
        return;
      }

      updateMatchBadge(0, 0);
      const initialLoad = !tl.initialized;
      const stick = initialLoad || isNearBottom();
      let addedCount = 0;

      if (initialLoad) {
        const page = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?tail=${TAIL_PAGE}`);
        if (gen !== tl.gen || id !== tl.id || !tl.open || isFiltered()) return;
        renderState(page);
        const pageRecs = page.records ?? [];

        if (typeof page.has_more_before === 'boolean') {
          if (pageRecs.length) {
            listEl.querySelector('.timeline-empty')?.remove();
            tl.count += pageRecs.length;
            tl.records.push(...pageRecs);
            addedCount += pageRecs.length;
            appendRecordsToList(pageRecs, null);
          }
          tl.oldestSeq = tl.records[0]?.seq ?? 0;
          tl.after = Math.max(tl.after, page.next_after ?? 0);
          tl.hasMoreBefore = page.has_more_before;
          tl.initialized = true;
          syncLoadOlderButton();
          if (!tl.records.length) listEl.replaceChildren(emptyItem());
          listEl.scrollTop = listEl.scrollHeight;
          setUnread(0);
          if (typeof onRecordsChange === 'function') onRecordsChange([...tl.records]);
          return;
        }

        // Older hub fallback when has_more_before is absent: consume this page and drain forward.
        if (pageRecs.length) {
          listEl.querySelector('.timeline-empty')?.remove();
          const prevRec = tl.records[tl.records.length - 1] ?? null;
          tl.count += pageRecs.length;
          tl.records.push(...pageRecs);
          addedCount += pageRecs.length;
          appendRecordsToList(pageRecs, prevRec);
        }
        const movedFirst = (page.next_after ?? 0) > tl.after;
        tl.after = Math.max(tl.after, page.next_after ?? 0);
        tl.oldestSeq = tl.records[0]?.seq ?? 0;
        tl.hasMoreBefore = false;

        if (movedFirst && pageRecs.length >= TAIL_PAGE) {
          for (;;) {
            const nextPage = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?after=${tl.after}&limit=${PAGE}`);
            if (gen !== tl.gen || id !== tl.id || !tl.open || isFiltered()) return;
            renderState(nextPage);
            const nextRecs = nextPage.records ?? [];
            if (nextRecs.length) {
              listEl.querySelector('.timeline-empty')?.remove();
              const prevRec = tl.records[tl.records.length - 1] ?? null;
              tl.count += nextRecs.length;
              tl.records.push(...nextRecs);
              addedCount += nextRecs.length;
              appendRecordsToList(nextRecs, prevRec);
            }
            const moved = (nextPage.next_after ?? 0) > tl.after;
            tl.after = Math.max(tl.after, nextPage.next_after ?? 0);
            if (!moved || nextRecs.length < PAGE) break;
          }
        }
        tl.initialized = true;
        if (!tl.records.length) listEl.replaceChildren(emptyItem());
        listEl.scrollTop = listEl.scrollHeight;
        setUnread(0);
        if (typeof onRecordsChange === 'function') onRecordsChange([...tl.records]);
        return;
      }

      for (;;) {
        const page = await getJSON(`/v1/missions/${encodeURIComponent(id)}/activity?after=${tl.after}&limit=${PAGE}`);
        if (gen !== tl.gen || id !== tl.id || !tl.open || isFiltered()) return;
        renderState(page);
        const pageRecs = page.records ?? [];
        const savedScrollTop = listEl.scrollTop;
        if (pageRecs.length) {
          listEl.querySelector('.timeline-empty')?.remove();
          const prevRec = tl.records[tl.records.length - 1] ?? null;
          tl.count += pageRecs.length;
          tl.records.push(...pageRecs);
          addedCount += pageRecs.length;
          appendRecordsToList(pageRecs, prevRec);
        }
        if (stick) {
          listEl.scrollTop = listEl.scrollHeight;
        } else if (pageRecs.length) {
          listEl.scrollTop = savedScrollTop;
        }
        const moved = (page.next_after ?? 0) > tl.after;
        tl.after = Math.max(tl.after, page.next_after ?? 0);
        if (!moved || pageRecs.length < PAGE) break;
      }
      if (!tl.records.length) listEl.replaceChildren(emptyItem());
      if (addedCount > 0) {
        if (!stick) {
          setUnread(tl.unreadCount + addedCount);
        }
        if (typeof onRecordsChange === 'function') onRecordsChange([...tl.records]);
      }
    } catch (err) {
      if (gen !== tl.gen || id !== tl.id || !tl.open) return;
      if (err.status === 404) {
        tl.initialized = true;
        if (!tl.records.length) listEl.replaceChildren(emptyItem());
      } else if (liveEl) {
        liveEl.textContent = `could not read: ${err.message}`;
      }
    } finally {
      if (gen !== tl.gen) return;
      tl.loading = false;
      if (tl.again && tl.open) {
        tl.again = false;
        void loadMore();
      }
    }
  }

  function openStream() {
    closeStream();
    let openedOnce = false;
    const es = new EventSource(`/v1/missions/${encodeURIComponent(tl.id)}/activity/stream`);
    es.onopen = () => {
      if (liveEl) liveEl.textContent = 'live';
      if (openedOnce) void loadMore();
      openedOnce = true;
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
      tl.gen += 1;
      tl.after = 0;
      tl.oldestSeq = 0;
      tl.hasMoreBefore = false;
      tl.initialized = true;
      tl.loading = false;
      tl.loadingOlder = false;
      tl.again = false;
      tl.count = 0;
      tl.records = [];
      loadOlderRow = null;
      loadOlderBtn = null;
      setUnread(0);
      listEl?.replaceChildren(emptyItem('History deleted.'));
      if (typeof onRecordsChange === 'function') onRecordsChange([]);
      showBanner('Timeline deleted.');
      if (typeof onDeleted === 'function') onDeleted(tl.id);
    } catch (err) {
      showBanner(`Could not delete the timeline: ${err.message}`, 'error');
    }
  }

  deleteBtn?.addEventListener('click', () => void deleteHistory());

  return {
    attach(id, opts = {}) {
      if (!id || !listEl) return;
      const wantLive = opts.live !== false;
      if (tl.open && tl.id === id) {
        if (tl.live !== wantLive) {
          tl.live = wantLive;
          if (wantLive) {
            void loadMore();
            openStream();
          } else {
            closeStream();
            if (liveEl) liveEl.textContent = 'history';
          }
        }
        return;
      }
      tl.gen += 1;
      tl.id = id;
      tl.after = 0;
      tl.oldestSeq = 0;
      tl.hasMoreBefore = false;
      tl.initialized = false;
      tl.loading = false;
      tl.loadingOlder = false;
      tl.again = false;
      tl.count = 0;
      tl.records = [];
      loadOlderRow = null;
      loadOlderBtn = null;
      setUnread(0);
      tl.open = true;
      tl.live = wantLive;
      if (stateEl) stateEl.hidden = true;
      if (liveEl) liveEl.textContent = wantLive ? '' : 'history';
      listEl.replaceChildren();
      void loadMore();
      if (wantLive) openStream();
      else closeStream();
    },
    setFilter(query, kind) {
      const nextQ = String(query ?? '');
      const nextK = String(kind ?? 'all') || 'all';
      if (nextQ === tl.query && nextK === tl.kind) return;
      tl.gen += 1;
      tl.query = nextQ;
      tl.kind = nextK;
      tl.after = 0;
      tl.oldestSeq = 0;
      tl.hasMoreBefore = false;
      tl.initialized = false;
      tl.loading = false;
      tl.loadingOlder = false;
      tl.again = false;
      tl.count = 0;
      tl.records = [];
      loadOlderRow = null;
      loadOlderBtn = null;
      setUnread(0);
      if (tl.open && listEl) {
        listEl.replaceChildren();
        void loadMore();
      }
    },
    setGroupTools(enabled) {
      const next = Boolean(enabled);
      if (next === tl.groupTools) return;
      tl.groupTools = next;
      if (!tl.open || !listEl || isFiltered()) return;
      const stick = isNearBottom();
      loadOlderRow = null;
      loadOlderBtn = null;
      listEl.replaceChildren();
      if (tl.records.length) {
        appendRecordsToList(tl.records, null);
        syncLoadOlderButton();
      } else {
        listEl.replaceChildren(emptyItem());
      }
      if (stick) {
        listEl.scrollTop = listEl.scrollHeight;
        setUnread(0);
      }
    },
    scrollToBottom() {
      if (listEl) listEl.scrollTop = listEl.scrollHeight;
      setUnread(0, true);
    },
    getRecords() {
      return [...tl.records];
    },
    detach() {
      tl.gen += 1;
      tl.open = false;
      tl.id = '';
      tl.after = 0;
      tl.oldestSeq = 0;
      tl.hasMoreBefore = false;
      tl.initialized = false;
      tl.loading = false;
      tl.loadingOlder = false;
      tl.again = false;
      tl.count = 0;
      tl.records = [];
      loadOlderRow = null;
      loadOlderBtn = null;
      listEl?.replaceChildren();
      setUnread(0);
      updateMatchBadge(0, 0);
      closeStream();
    },
    currentId() {
      return tl.open ? tl.id : '';
    },
    deleteHistory,
  };
}

export function createMissionTimeline({ el, showBanner, sendInput, onOpenFile, onOpenCode }) {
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
    profile: '',
    project: '',
    cwd: '',
    activityTool: '',
    activityDetail: '',
    waitKeys: [],
    pendingPermissions: [],
    canSend: false,
    sending: false,
    awaitingPermission: false,
  };
  const drafts = new Map();

  const attachments = attachComposerEnhancements({
    el,
    showBanner,
    dropZoneEl: chatForm,
    textarea: chatInput,
    chipsEl: document.getElementById('tl-chat-chips'),
    fileInputEl: document.getElementById('tl-chat-file-input'),
    attachFileBtn: document.getElementById('tl-chat-attach-file'),
    attachPathBtn: document.getElementById('tl-chat-attach-path'),
    pathPickerEl: document.getElementById('tl-chat-picker'),
    getScope: () => ({ project: modalState.project, cwd: modalState.cwd }),
    onOpenFile,
  });

  function syncModalChat() {
    if (!chatForm || !chatInput || !chatSend) return;
    const show = Boolean(modalState.id && modalState.canSend && typeof sendInput === 'function');
    chatForm.hidden = !show;
    if (!show) return;
    chatInput.disabled = modalState.sending;
    chatSend.disabled = modalState.sending;
    chatSend.textContent = modalState.sending ? 'Sending…' : 'Send';
    const permSpec = modalState.awaitingPermission
      ? permissionQuickActions(
          modalState.waitKeys,
          modalState.activityTool,
          modalState.activityDetail,
          modalState.pendingPermissions,
        )
      : null;
    if (chatQuick) {
      chatQuick.hidden = !permSpec || modalState.sending;
      if (permSpec) {
        const permBtnClass = (tone) => {
          if (tone === 'primary') return 'btn btn-primary btn-xs';
          if (tone === 'danger') return 'btn btn-danger btn-xs';
          return 'btn btn-quiet btn-xs';
        };
        const nodes = [];
        if (permSpec.queuedCount > 0) {
          nodes.push(el('span', { class: 'pill' }, `+${permSpec.queuedCount} queued`));
        }
        if (permSpec.lastKeySent) {
          nodes.push(el('span', { class: 'mono-meta' }, `Sent "${permSpec.lastKeySent}" · click again if terminal still asks`));
        }
        if (permSpec.detail) {
          nodes.push(el('code', { class: 'mission-perm-inline-cmd' }, permSpec.detail));
        }
        for (const b of permSpec.buttons) {
          nodes.push(
            el(
              'button',
              {
                type: 'button',
                class: permBtnClass(b.tone),
                disabled: modalState.sending,
                onClick: () => void submitPayload(b.payload),
              },
              b.label,
            ),
          );
        }
        chatQuick.replaceChildren(...nodes);
      }
    }
    chatInput.placeholder = permSpec
      ? permSpec.placeholder
      : 'Reply to agent… (Enter to send, Shift+Enter for new line)';
    if (chatHint) {
      chatHint.textContent = permSpec
        ? permSpec.hint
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
    onOpenFile,
    onOpenCode,
    onStateChange: (state) => {
      modalState.awaitingPermission = state === 'awaiting_permission';
      if (state === 'ended') modalState.canSend = false;
      syncModalChat();
    },
  });

  async function submitPayload(payload) {
    if (!modalState.id || !modalState.canSend || modalState.sending || typeof sendInput !== 'function') return;
    const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
    const rawText = payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '');
    const composed = isKey ? '' : attachments.compose(rawText);
    if (!isKey && !composed.trim()) return;
    const targetId = modalState.id;
    const targetKind = modalState.kind;
    modalState.sending = true;
    syncModalChat();
    try {
      const ok = await sendInput(targetId, isKey ? { key: payload.key.trim() } : composed, targetKind);
      if (ok && !isKey && modalState.id === targetId && chatInput) {
        drafts.delete(targetId);
        chatInput.value = '';
        attachments.clear();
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
    void submitPayload(chatInput?.value || '');
  });

  dialog?.addEventListener('close', () => {
    dialog.returnValue = '';
    if (modalState.id && chatInput) drafts.set(modalState.id, chatInput.value);
    modalState.id = '';
    modalState.profile = '';
    modalState.project = '';
    modalState.cwd = '';
    modalState.activityTool = '';
    modalState.activityDetail = '';
    modalState.waitKeys = [];
    modalState.pendingPermissions = [];
    modalState.canSend = false;
    attachments.closePicker();
    view.detach();
  });

  return {
    open(id, heading, metaText = '', opts = {}) {
      if (!dialog || !id) return;
      if (modalState.id && chatInput) drafts.set(modalState.id, chatInput.value);
      modalState.id = id;
      modalState.kind = opts.kind || 'mission';
      modalState.profile = opts.profile || '';
      modalState.project = opts.project || '';
      modalState.cwd = opts.cwd || '';
      modalState.activityTool = opts.activityTool || '';
      modalState.activityDetail = opts.activityDetail || '';
      modalState.waitKeys = Array.isArray(opts.waitKeys) ? opts.waitKeys : [];
      modalState.pendingPermissions = Array.isArray(opts.pendingPermissions) ? opts.pendingPermissions : [];
      modalState.canSend = Boolean(opts.canSend);
      modalState.awaitingPermission = Boolean(opts.awaitingPermission);
      modalState.sending = false;
      attachments.clear();
      if (title) title.textContent = heading || 'Mission timeline';
      if (meta) meta.textContent = metaText;
      if (chatInput) chatInput.value = drafts.get(id) ?? '';
      syncModalChat();
      if (!dialog.open) dialog.showModal();
      view.detach();
      view.attach(id, { live: opts.live !== false });
    },
    isOpen() {
      return Boolean(dialog?.open);
    },
    insertIntoChat(text) {
      if (!chatInput || !dialog?.open) return false;
      const cur = chatInput.value.trim();
      chatInput.value = cur ? `${cur}\n\n${text}` : text;
      if (modalState.id) drafts.set(modalState.id, chatInput.value);
      chatInput.focus();
      return true;
    },
  };
}
