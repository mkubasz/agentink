/* INK-13: the "Changes" tab of a mission card. Lists what this agent wrote
   since the mission started, committed or not, then what else in the mission's
   repository differs from HEAD (GET /v1/missions/{id}/changes), and shows one
   file at a time as a read-only CodeMirror diff mounted in a shadow root
   (strict CSP). Files of the modules the owner marked as critical, and those
   other projects depend on, open the list (INK-17). "Viewed" belongs to a file
   version, so a file the agent rewrites after it was viewed shows as changed
   again. CodeMirror is imported on first use, which keeps the pure helpers
   below importable by node --test. */

// Relative, so node --test imports this module without the /assets/ resolver.
import { changesHostNotes } from './hosts.js';

const VIEWED_PREFIX = 'agentink-changes-viewed:v1:';

const STR = {
  en: {
    loading: 'Reading changes…',
    notGit: 'This mission’s folder is not a git repository, so there is nothing to diff.',
    noWorkdir: 'This mission has no working folder inside a registered project.',
    failed: 'Could not read the changes',
    empty: 'No changes: this agent’s files are as they were when the mission started, and nothing else is uncommitted.',
    files: (n) => `${n} ${n === 1 ? 'file' : 'files'}`,
    firstGroup: 'Check first',
    critical: (name) => `Critical module: ${name}`,
    usedBy: (projects) => `Used by: ${projects.join(', ')}`,
    byAgent: 'by this agent',
    byUnknown: 'author unknown',
    agentGroup: 'This agent',
    otherGroup: 'Other uncommitted changes',
    otherHint: 'Not committed yet, and not written by this agent’s Write/Edit.',
    base: (c) => `against HEAD ${c}: the branch has no commit from before the mission`,
    since: (start, c) => `this agent’s files since the mission started (${start}), the rest against HEAD ${c}`,
    viewedOf: (v, n) => `Viewed ${v} of ${n}`,
    refresh: 'Refresh',
    pick: 'Pick a file on the left.',
    deleted: (n) => `File deleted (${n} ${n === 1 ? 'line' : 'lines'}).`,
    binary: 'Binary file — no text diff.',
    tooLarge: 'File is over the 2 MiB preview limit.',
    readFailed: 'Could not read this file',
    hostTooLarge: 'File too large: the machine sent no diff of it.',
    hostOffline: (h) => `The machine ${h} is disconnected: its files can be read when it is back.`,
    hostSlow: (h) => `${h} did not answer within 15 s.`,
    outside: 'The file is outside the mission folder.',
    chunk: (i, n) => (n === 0 ? 'No changes' : `Change ${i} of ${n}`),
    prevChunk: 'Previous change (p)',
    nextChunk: 'Next change (n)',
    unified: 'Unified',
    split: 'Split',
    comment: 'Comment',
    commentTitle: 'Open this file in the review dialog and send line comments to the agent',
    viewed: 'Viewed',
    changedSince: 'changed since viewed',
    status: { added: 'added', modified: 'modified', deleted: 'deleted' },
    keys: 'j / k file · n / p change · v viewed',
  },
  pl: {
    loading: 'Czytam zmiany…',
    notGit: 'Folder tej misji nie jest repozytorium git, więc nie ma z czym porównać.',
    noWorkdir: 'Ta misja nie ma folderu roboczego w zarejestrowanym projekcie.',
    failed: 'Nie udało się odczytać zmian',
    empty: 'Brak zmian: pliki tego agenta są takie jak na starcie misji i nic innego nie czeka na commit.',
    files: (n) => `${n} ${n === 1 ? 'plik' : n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 10 || n % 100 >= 20) ? 'pliki' : 'plików'}`,
    firstGroup: 'Sprawdź najpierw',
    critical: (name) => `Kluczowy moduł: ${name}`,
    usedBy: (projects) => `Korzysta: ${projects.join(', ')}`,
    byAgent: 'zapisał ten agent',
    byUnknown: 'autor nieznany',
    agentGroup: 'Ten agent',
    otherGroup: 'Inne zmiany bez commita',
    otherHint: 'Jeszcze niezacommitowane i niezapisane przez Write/Edit tego agenta.',
    base: (c) => `względem HEAD ${c}: na gałęzi nie ma commita sprzed misji`,
    since: (start, c) => `pliki tego agenta od startu misji (${start}), reszta względem HEAD ${c}`,
    viewedOf: (v, n) => `Obejrzane ${v} z ${n}`,
    refresh: 'Odśwież',
    pick: 'Wybierz plik po lewej.',
    deleted: (n) => `Plik usunięty (${n} linii).`,
    binary: 'Plik binarny — brak diffu tekstowego.',
    tooLarge: 'Plik przekracza limit podglądu 2 MiB.',
    readFailed: 'Nie udało się odczytać pliku',
    hostTooLarge: 'Plik za duży: maszyna nie wysłała jego diffu.',
    hostOffline: (h) => `Maszyna ${h} jest rozłączona: jej pliki da się przeczytać, gdy wróci.`,
    hostSlow: (h) => `${h} nie odpowiedziała w 15 s.`,
    outside: 'Plik jest poza katalogiem misji.',
    chunk: (i, n) => (n === 0 ? 'Brak zmian' : `Zmiana ${i} z ${n}`),
    prevChunk: 'Poprzednia zmiana (p)',
    nextChunk: 'Następna zmiana (n)',
    unified: 'Jedna kolumna',
    split: 'Obok siebie',
    comment: 'Komentarz',
    commentTitle: 'Otwórz plik w oknie przeglądu i wyślij agentowi komentarze do linii',
    viewed: 'Obejrzany',
    changedSince: 'zmieniony od obejrzenia',
    status: { added: 'nowy', modified: 'zmieniony', deleted: 'usunięty' },
    keys: 'j / k plik · n / p zmiana · v obejrzany',
  },
};

const STATUS_LETTER = { added: 'A', modified: 'M', deleted: 'D' };

function text(lang = typeof document !== 'undefined' ? document.documentElement.lang : 'en') {
  return lang === 'pl' ? STR.pl : STR.en;
}

/** What the list is compared with, or '' before the repository's first commit. */
export function comparedWith(data, lang) {
  if (!data?.base_commit) return '';
  const head = data.base_commit.slice(0, 7);
  return data.start_commit ? text(lang).since(data.start_commit.slice(0, 7), head) : text(lang).base(head);
}

/** The file's text and its original at the commit the list compares it with. */
export function contentQuery(path, f) {
  const qs = new URLSearchParams({ path, diff: '1' });
  if (f.base) qs.set('base', f.base);
  return qs;
}

/** Where a file of the list is read: a machine's mission through the hub
    (ADR 0022: a machine's folder is not a path on this Mac), any other from disk. */
export function fileRequest(missionId, data, f) {
  if (data?.host) return `/v1/missions/${encodeURIComponent(missionId)}/file?path=${encodeURIComponent(f.path)}`;
  return `/v1/files/content?${contentQuery(`${String(data?.root ?? '').replace(/\/$/, '')}/${f.path}`, f)}`;
}

/** Why a file is not read at all; '' when it is. */
export function fileNote(f, data, lang) {
  return data?.host && f?.too_large ? text(lang).hostTooLarge : '';
}

/** What the pane says when reading a file failed with this HTTP status. */
export function readFailedNote(status, data, lang, detail) {
  const t = text(lang);
  const host = data?.host;
  if (status === 413) return host ? t.hostTooLarge : t.tooLarge;
  if (status === 415) return t.binary;
  if (host && status === 409) return t.hostOffline(host);
  if (host && status === 504) return t.hostSlow(host);
  if (host && status === 403) return t.outside;
  return `${t.readFailed}: ${detail || status}`;
}

/** Why a file is to be checked first; [] for any other. */
function reasons(f, lang) {
  const t = text(lang);
  return [f.critical && t.critical(f.module || f.path), f.used_by?.length && t.usedBy(f.used_by)].filter(Boolean);
}

/** Splits the response's files into those to check first, the rest of this
    agent's and the others, in list order. */
export function groupChanges(files) {
  const first = [];
  const agent = [];
  const other = [];
  for (const f of files ?? []) (reasons(f).length ? first : f.by_agent ? agent : other).push(f);
  return { first, agent, other, order: [...first, ...agent, ...other].map((f) => f.path) };
}

/** The reasons, and who wrote the file; [] for a file with none. */
export function changeNotes(f, lang) {
  const why = reasons(f, lang);
  return why.length ? [...why, f.by_agent ? text(lang).byAgent : text(lang).byUnknown] : [];
}

/** What the bar over a file says about it: its status, why it is checked
    first, its line counts and whether it moved since it was viewed. */
export function fileMeta(f, viewed, lang) {
  const t = text(lang);
  const out = [{ class: `pill mc-pill st-${f.status}`, text: t.status[f.status] || f.status }];
  for (const why of reasons(f, lang)) out.push({ class: 'pill pill-honey mc-pill', text: why });
  if (!f.binary) out.push({ class: 'mc-add mono-meta', text: `+${f.additions}` }, { class: 'mc-del mono-meta', text: `−${f.deletions}` });
  if (viewed === 'changed') out.push({ class: 'mc-since-label mono-meta', text: t.changedSince });
  return out;
}

/** A file's version: what it looks like in the list now. A rewrite by the
    agent moves last_seq, any other edit moves the line counts. */
export function fileVersion(f) {
  return `${f.status}:${f.additions ?? 0}:${f.deletions ?? 0}:${f.last_seq ?? 0}`;
}

export function loadViewed(storage, missionId) {
  try {
    const raw = storage?.getItem(VIEWED_PREFIX + missionId);
    const parsed = raw ? JSON.parse(raw) : {};
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
}

export function writeViewed(storage, missionId, viewed, file, on) {
  const next = { ...viewed };
  if (on) next[file.path] = fileVersion(file);
  else delete next[file.path];
  try {
    storage?.setItem(VIEWED_PREFIX + missionId, JSON.stringify(next));
  } catch {
    /* storage full or blocked: the mark lives for this page only */
  }
  return next;
}

/** 'viewed' at this version, 'changed' since it was viewed, or 'new'. */
export function viewedState(viewed, file) {
  const at = viewed?.[file.path];
  if (!at) return 'new';
  return at === fileVersion(file) ? 'viewed' : 'changed';
}

export function nextFilePath(order, current, step) {
  if (!order.length) return '';
  const i = order.indexOf(current);
  if (i < 0) return order[0];
  return order[Math.min(order.length - 1, Math.max(0, i + step))];
}

export function changesTabLabel(data) {
  if (!data) return '';
  const n = data.files?.length ?? 0;
  if (!n) return '0';
  return `${n} · +${data.additions ?? 0} −${data.deletions ?? 0}`;
}

const WRITE_TOOLS = new Set(['write', 'edit', 'multiedit', 'notebookedit', 'edit_file', 'write_file']);
const PATH_KEY_RE = /"(?:file_path|filePath|notebook_path|path|Path)"\s*:\s*("(?:[^"\\]|\\.)*")/;

/** The path a finished Write/Edit activity record wrote, read from its
    (possibly clipped) JSON input the way agentink-service reads it; '' otherwise. */
export function toolWritePath(record) {
  if (!record || (record.kind !== 'tool_end' && record.kind !== 'tool_start')) return '';
  if (!WRITE_TOOLS.has(String(record.tool || '').toLowerCase())) return '';
  const m = PATH_KEY_RE.exec(record.input?.text ?? '');
  if (!m) return '';
  try {
    return String(JSON.parse(m[1])).trim();
  } catch {
    return '';
  }
}

/** A path relative to root, or '' when it lies outside. */
export function relativeTo(root, path) {
  if (!root || !path) return '';
  if (!path.startsWith('/')) return path.replace(/^\.\//, '');
  const base = root.endsWith('/') ? root : `${root}/`;
  if (path.startsWith(base)) return path.slice(base.length);
  const priv = `/private${path}`;
  return priv.startsWith(base) ? priv.slice(base.length) : '';
}

function splitPath(path) {
  const i = path.lastIndexOf('/');
  return i < 0 ? ['', path] : [path.slice(0, i + 1), path.slice(i + 1)];
}

function langOf(path) {
  const ext = path.includes('.') ? path.slice(path.lastIndexOf('.') + 1) : '';
  return ext.toLowerCase();
}

function isTypingTarget(node) {
  if (!node || !(node instanceof Element)) return false;
  if (node.closest('.cm-editor')) return false;
  return Boolean(node.closest('input, textarea, select, [contenteditable="true"]'));
}

/**
 * @param {{ el: Function, paneEl: HTMLElement, onOpenFile?: Function, onCount?: Function, storage?: Storage }} deps
 */
export function createMissionChanges({ el: baseEl, paneEl, onOpenFile, onCount, storage = globalThis.localStorage }) {
  /* The panel's el() takes a class string and flat children; this module
     writes class arrays and nested child lists. */
  const el = (tag, attrs = {}, ...kids) =>
    baseEl(tag, Array.isArray(attrs.class) ? { ...attrs, class: attrs.class.filter(Boolean).join(' ') } : attrs, ...kids.flat(Infinity));
  const state = {
    missionId: '',
    data: null,
    error: '',
    loading: false,
    selected: '',
    targetLine: 0,
    pendingPath: '',
    mode: 'unified',
    viewed: {},
    seq: 0,
    fileSeq: 0,
    cm: null,
    view: null,
    mergeView: null,
    shadow: null,
    mount: null,
    chunkIndex: 0,
    chunkCount: 0,
    otherOpen: false,
    visible: false,
  };

  const refs = {};

  function file(path) {
    return state.data?.files?.find((f) => f.path === path) ?? null;
  }

  function absPath(f) {
    return `${state.data.root.replace(/\/$/, '')}/${f.path}`;
  }

  function ensureSkeleton() {
    if (refs.list) return;
    const t = text();
    refs.summary = el('p', { class: 'mc-summary mono-meta', role: 'status', 'aria-live': 'polite' });
    refs.progress = el('span', { class: 'mc-progress mono-meta' });
    refs.refresh = el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void reload() }, t.refresh);
    refs.list = el('nav', { class: 'mc-files', 'aria-label': t.files(0).replace(/^0 /, '') });
    refs.path = el('h3', { class: 'mc-path' });
    refs.meta = el('span', { class: 'mc-meta' });
    refs.prev = el('button', { type: 'button', class: 'btn btn-quiet btn-xs mc-nav', 'aria-label': t.prevChunk, title: t.prevChunk, onClick: () => moveChunk(-1) }, '↑');
    refs.chunk = el('span', { class: 'mc-chunk mono-meta', 'aria-live': 'polite' });
    refs.next = el('button', { type: 'button', class: 'btn btn-quiet btn-xs mc-nav', 'aria-label': t.nextChunk, title: t.nextChunk, onClick: () => moveChunk(1) }, '↓');
    refs.unified = el('button', { type: 'button', class: 'seg-btn', 'aria-pressed': 'true', onClick: () => setMode('unified') }, t.unified);
    refs.split = el('button', { type: 'button', class: 'seg-btn', 'aria-pressed': 'false', onClick: () => setMode('split') }, t.split);
    refs.comment = el(
      'button',
      { type: 'button', class: 'btn btn-quiet btn-xs', title: t.commentTitle, onClick: openComment },
      t.comment,
    );
    refs.viewedBox = el('input', { type: 'checkbox', class: 'mc-viewed-box', onChange: (e) => setViewed(e.target.checked) });
    refs.viewedLabel = el('label', { class: 'mc-viewed' }, refs.viewedBox, el('span', {}, t.viewed));
    refs.bar = el(
      'div',
      { class: 'mc-filebar' },
      el('div', { class: 'mc-file-id' }, refs.path, refs.meta),
      el(
        'div',
        { class: 'mc-tools' },
        el('div', { class: 'mc-chunks' }, refs.prev, refs.chunk, refs.next),
        el('div', { class: 'segmented mc-mode', role: 'group', 'aria-label': `${t.unified} / ${t.split}` }, refs.unified, refs.split),
        refs.comment,
        refs.viewedLabel,
      ),
    );
    refs.note = el('p', { class: 'mc-note', hidden: true });
    refs.editor = el('div', { class: 'mc-editor' });
    refs.diff = el('section', { class: 'mc-diff', 'aria-label': 'Diff' }, refs.bar, refs.note, refs.editor);
    refs.keys = el('p', { class: 'mc-keys mono-meta' }, t.keys);
    paneEl.replaceChildren(
      el('div', { class: 'mc-head' }, refs.summary, el('div', { class: 'mc-head-tools' }, refs.progress, refs.refresh)),
      el('div', { class: 'mc-body' }, refs.list, refs.diff),
      refs.keys,
    );
    paneEl.addEventListener('keydown', onKey);
  }

  function ensureShadow() {
    if (!state.shadow) {
      state.shadow = refs.editor.attachShadow({ mode: 'open' });
      const inner = document.createElement('div');
      Object.assign(inner.style, { height: '100%', width: '100%', display: 'flex', flexDirection: 'column' });
      state.shadow.append(inner);
      state.mount = inner;
    }
    return state.shadow;
  }

  function destroyEditor() {
    // Any render still waiting on a fetch or on CodeMirror is now stale.
    state.fileSeq += 1;
    state.mergeView?.destroy();
    state.view?.destroy();
    state.mergeView = null;
    state.view = null;
    state.mount?.replaceChildren();
  }

  async function load(missionId) {
    const seq = ++state.seq;
    state.loading = true;
    state.error = '';
    renderSummary();
    try {
      const res = await fetch(`/v1/missions/${encodeURIComponent(missionId)}/changes`, { signal: AbortSignal.timeout(10_000) });
      const body = await res.json().catch(() => ({}));
      if (seq !== state.seq) return;
      if (!res.ok) {
        const t = text();
        state.data = null;
        state.error = res.status === 422 ? t.notGit : res.status === 404 ? t.noWorkdir : `${t.failed}: ${body.error || res.status}`;
      } else {
        state.data = body;
      }
    } catch (err) {
      if (seq !== state.seq) return;
      state.data = null;
      state.error = `${text().failed}: ${err?.message || err}`;
    } finally {
      if (seq === state.seq) state.loading = false;
    }
    onCount?.(state.missionId, state.data);
  }

  async function reload() {
    if (!state.missionId) return;
    await load(state.missionId);
    renderAll();
  }

  function renderSummary() {
    if (!refs.summary) return;
    const t = text();
    if (state.loading && !state.data) {
      refs.summary.textContent = t.loading;
      refs.progress.textContent = '';
      return;
    }
    if (state.error) {
      refs.summary.textContent = state.error;
      refs.progress.textContent = '';
      return;
    }
    const d = state.data;
    const files = d?.files ?? [];
    const bits = [t.files(files.length), `+${d?.additions ?? 0} −${d?.deletions ?? 0}`];
    bits.push(comparedWith(d), ...changesHostNotes(d));
    refs.summary.textContent = bits.filter(Boolean).join(' · ');
    const seen = files.filter((f) => viewedState(state.viewed, f) === 'viewed').length;
    refs.progress.textContent = files.length ? t.viewedOf(seen, files.length) : '';
  }

  function fileRow(f) {
    const t = text();
    const [dir, name] = splitPath(f.path);
    const vs = viewedState(state.viewed, f);
    const current = f.path === state.selected;
    const notes = changeNotes(f);
    return el(
      'li',
      {},
      el(
        'button',
        {
          type: 'button',
          class: ['mc-file', current ? 'is-current' : '', vs === 'viewed' ? 'is-viewed' : ''],
          'aria-current': current ? 'true' : null,
          dataset: { path: f.path },
          title: f.path,
          onClick: () => void select(f.path),
        },
        el('span', { class: `mc-status st-${f.status}`, 'aria-label': t.status[f.status] || f.status }, STATUS_LETTER[f.status] || '?'),
        el('span', { class: 'mc-name' }, dir ? el('span', { class: 'mc-dir' }, dir) : null, el('span', { class: 'mc-base' }, name)),
        vs === 'changed' ? el('span', { class: 'mc-since', title: t.changedSince }, '↻') : null,
        vs === 'viewed' ? el('span', { class: 'mc-check', 'aria-label': t.viewed }, '✓') : null,
        el(
          'span',
          { class: 'mc-counts mono-meta' },
          f.binary ? 'bin' : [f.additions ? el('span', { class: 'mc-add' }, `+${f.additions}`) : null, f.deletions ? el('span', { class: 'mc-del' }, ` −${f.deletions}`) : null],
        ),
        notes.length ? el('span', { class: 'mc-why' }, notes.join(' · ')) : null,
      ),
    );
  }

  function renderList() {
    const t = text();
    const { first, agent, other } = groupChanges(state.data?.files);
    const parts = [];
    if (first.length) {
      parts.push(el('h4', { class: 'mc-group mc-first' }, `${t.firstGroup} · ${first.length}`), el('ul', { class: 'mc-list' }, ...first.map(fileRow)));
    }
    if (agent.length) {
      parts.push(el('h4', { class: 'mc-group' }, `${t.agentGroup} · ${agent.length}`), el('ul', { class: 'mc-list' }, ...agent.map(fileRow)));
    }
    if (other.length) {
      const open = state.otherOpen || !(first.length || agent.length) || other.some((f) => f.path === state.selected);
      parts.push(
        el(
          'details',
          {
            class: 'mc-other',
            open,
            onToggle: (e) => {
              state.otherOpen = e.currentTarget.open;
            },
          },
          el('summary', { class: 'mc-group', title: t.otherHint }, `${t.otherGroup} · ${other.length}`),
          el('ul', { class: 'mc-list' }, ...other.map(fileRow)),
        ),
      );
    }
    refs.list.replaceChildren(...parts);
    refs.list.hidden = !parts.length;
  }

  function renderAll() {
    ensureSkeleton();
    renderSummary();
    if (!state.data || !state.data.files?.length) {
      refs.list.replaceChildren();
      refs.list.hidden = true;
      refs.diff.hidden = true;
      refs.keys.hidden = true;
      if (state.data && !state.error) refs.summary.textContent = text().empty;
      destroyEditor();
      return;
    }
    refs.diff.hidden = false;
    refs.keys.hidden = false;
    if (state.pendingPath) {
      const rel = relativeTo(state.data.root, state.pendingPath) || state.pendingPath;
      state.pendingPath = '';
      // A relative tool path names a file under the mission's folder.
      const hit = file(rel) ?? state.data.files.find((x) => x.path.endsWith(`/${rel}`));
      if (hit) state.selected = hit.path;
    }
    if (!file(state.selected)) state.selected = groupChanges(state.data.files).order[0];
    renderList();
    void renderFile();
  }

  function syncBar(f) {
    const [dir, name] = splitPath(f.path);
    refs.path.replaceChildren(dir ? el('span', { class: 'mc-dir' }, dir) : '', name);
    refs.meta.replaceChildren(...fileMeta(f, viewedState(state.viewed, f)).map((m) => el('span', { class: m.class }, m.text)));
    refs.viewedBox.checked = viewedState(state.viewed, f) === 'viewed';
    // A comment opens the file by its path on this Mac, which a machine's mission does not have.
    refs.comment.disabled = f.status === 'deleted' || Boolean(f.binary) || Boolean(state.data?.host);
    refs.unified.setAttribute('aria-pressed', String(state.mode === 'unified'));
    refs.split.setAttribute('aria-pressed', String(state.mode === 'split'));
    refs.unified.classList.toggle('is-active', state.mode === 'unified');
    refs.split.classList.toggle('is-active', state.mode === 'split');
  }

  function showNote(msg) {
    refs.note.textContent = msg;
    refs.note.hidden = !msg;
    refs.editor.hidden = Boolean(msg);
  }

  async function renderFile() {
    const f = file(state.selected);
    if (!f) return;
    const t = text();
    syncBar(f);
    destroyEditor();
    const seq = state.fileSeq;
    setChunkLabel(0, 0);

    if (f.binary) {
      showNote(t.binary);
      return;
    }
    if (f.status === 'deleted') {
      showNote(t.deleted(f.deletions));
      return;
    }
    const skip = fileNote(f, state.data);
    if (skip) {
      showNote(skip);
      return;
    }

    showNote('');
    let content = '';
    let original = '';
    try {
      // A machine answers within 15 s or the hub says 504; give it that long.
      const res = await fetch(fileRequest(state.missionId, state.data, f), { signal: AbortSignal.timeout(state.data?.host ? 20_000 : 10_000) });
      // The hub's file route of a machine answers plain text; the Mac's one JSON.
      const isJSON = (res.headers?.get?.('content-type') ?? 'application/json').includes('json');
      const body = isJSON ? await res.json().catch(() => ({})) : { content: await res.text().catch(() => '') };
      if (seq !== state.fileSeq) return;
      if (!res.ok) {
        showNote(readFailedNote(res.status, state.data, undefined, body.error));
        return;
      }
      content = body.content ?? '';
      original = body.has_diff ? body.original ?? '' : f.status === 'added' ? '' : content;
    } catch (err) {
      if (seq !== state.fileSeq) return;
      showNote(`${t.readFailed}: ${err?.message || err}`);
      return;
    }

    const { loadCM, languageExtension, buildAgentInkTheme } = await import('/assets/code-review.js');
    const cm = state.cm ?? (state.cm = await loadCM());
    if (seq !== state.fileSeq) return;
    const shadow = ensureShadow();
    const base = [
      cm.lineNumbers(),
      cm.highlightSpecialChars(),
      cm.drawSelection(),
      cm.highlightActiveLine(),
      cm.EditorState.readOnly.of(true),
      cm.EditorView.editable.of(false),
      cm.keymap.of([...cm.defaultKeymap]),
      languageExtension(cm, langOf(f.path)),
      ...buildAgentInkTheme(cm),
    ];
    const collapse = { margin: 3, minSize: 8 };

    if (state.mode === 'split') {
      state.mergeView = new cm.MergeView({
        a: { doc: original, extensions: base },
        b: { doc: content, extensions: base },
        parent: state.mount,
        root: shadow,
        highlightChanges: true,
        gutter: true,
        collapseUnchanged: collapse,
      });
    } else {
      state.view = new cm.EditorView({
        doc: content,
        extensions: [...base, cm.unifiedMergeView({ original, highlightChanges: true, gutter: true, mergeControls: false, collapseUnchanged: collapse })],
        parent: state.mount,
        root: shadow,
      });
    }

    const view = targetView();
    const chunks = chunkList();
    let line = state.targetLine;
    state.targetLine = 0;
    if (!line && chunks.length) line = view.state.doc.lineAt(Math.min(chunks[0].fromB, view.state.doc.length)).number;
    if (line > 0 && line <= view.state.doc.lines) {
      const pos = view.state.doc.line(line).from;
      view.dispatch({ selection: { anchor: pos }, effects: cm.EditorView.scrollIntoView(pos, { y: 'center' }) });
    }
    syncChunkIndex();
  }

  function targetView() {
    return state.mergeView ? state.mergeView.b : state.view;
  }

  function chunkList() {
    const view = targetView();
    if (!view || !state.cm) return [];
    if (state.mergeView) return state.mergeView.chunks ?? [];
    return state.cm.getChunks(view.state)?.chunks ?? [];
  }

  function setChunkLabel(i, n) {
    state.chunkIndex = i;
    state.chunkCount = n;
    if (refs.chunk) refs.chunk.textContent = text().chunk(i, n);
    if (refs.prev) refs.prev.disabled = n === 0;
    if (refs.next) refs.next.disabled = n === 0;
  }

  function syncChunkIndex() {
    const view = targetView();
    const chunks = chunkList();
    if (!view || !chunks.length) {
      setChunkLabel(0, chunks.length);
      return;
    }
    const head = view.state.selection.main.head;
    let i = chunks.findIndex((c) => head <= Math.max(c.fromB, c.toB));
    if (i < 0) i = chunks.length - 1;
    setChunkLabel(i + 1, chunks.length);
  }

  function moveChunk(step) {
    const view = targetView();
    const chunks = chunkList();
    if (!view || !chunks.length || !state.cm) return;
    const i = Math.min(chunks.length - 1, Math.max(0, state.chunkIndex - 1 + step));
    const pos = Math.min(chunks[i].fromB, view.state.doc.length);
    view.dispatch({ selection: { anchor: pos }, effects: state.cm.EditorView.scrollIntoView(pos, { y: 'center' }) });
    setChunkLabel(i + 1, chunks.length);
  }

  function setMode(mode) {
    if (state.mode === mode) return;
    state.mode = mode;
    void renderFile();
  }

  function setViewed(on) {
    const f = file(state.selected);
    if (!f) return;
    state.viewed = writeViewed(storage, state.missionId, state.viewed, f, on);
    renderSummary();
    renderList();
    syncBar(f);
  }

  function openComment() {
    const f = file(state.selected);
    if (!f || typeof onOpenFile !== 'function') return;
    const view = targetView();
    const line = view ? view.state.doc.lineAt(view.state.selection.main.head).number : 0;
    onOpenFile({ path: absPath(f), startLine: line, label: f.path, project: state.data.project || '' });
  }

  async function select(path, line = 0) {
    state.selected = path;
    state.targetLine = line;
    renderList();
    await renderFile();
    refs.list.querySelector(`[data-path="${CSS.escape(path)}"]`)?.scrollIntoView({ block: 'nearest' });
  }

  function onKey(e) {
    if (!state.visible || e.metaKey || e.ctrlKey || e.altKey || isTypingTarget(e.target)) return;
    const order = groupChanges(state.data?.files).order;
    switch (e.key) {
      case 'j':
      case 'k': {
        const next = nextFilePath(order, state.selected, e.key === 'j' ? 1 : -1);
        if (next && next !== state.selected) void select(next);
        break;
      }
      case 'n':
        moveChunk(1);
        break;
      case 'p':
        moveChunk(-1);
        break;
      case 'v':
        if (file(state.selected)) setViewed(!refs.viewedBox.checked);
        break;
      default:
        return;
    }
    e.preventDefault();
  }

  return {
    /** Shows the tab for a mission; path/line land on one file (from the log). */
    async show(missionId, { path = '', line = 0 } = {}) {
      state.visible = true;
      ensureSkeleton();
      const fresh = missionId !== state.missionId;
      if (fresh) {
        state.missionId = missionId;
        state.data = null;
        state.selected = '';
        state.otherOpen = false;
        state.viewed = loadViewed(storage, missionId);
        destroyEditor();
      }
      if (path) {
        state.pendingPath = path;
        state.targetLine = line;
      }
      if (fresh || !state.data) {
        renderAll();
        await load(missionId);
      } else {
        await load(missionId);
      }
      renderAll();
    },
    hide() {
      state.visible = false;
      destroyEditor();
    },
    /** Reads only the counts, for the tab's label, without rendering. */
    async count(missionId) {
      if (missionId === state.missionId && state.data) return state.data;
      try {
        const res = await fetch(`/v1/missions/${encodeURIComponent(missionId)}/changes`, { signal: AbortSignal.timeout(10_000) });
        return res.ok ? await res.json() : null;
      } catch {
        return null;
      }
    },
    isVisible: () => state.visible,
  };
}
