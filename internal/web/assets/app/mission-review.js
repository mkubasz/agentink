/* INK-27: the owner's review of a mission's changes (ADR 0034). The hub keeps the
   comments, so they are the same in every tab and after a reload; it also says
   where each stands in the file as it is now, or that its lines are gone.

   - a store per mission: the open review, the finished ones, and the writes, one
     after another, because each names the revision it was made against;
   - a board: the comments on one file, drawn into CodeMirror, and the one that is
     being written, which outlives a redrawn editor;
   - the bar with "Finish review", and whether the agent heard of the last one.

   Relative imports, so node --test loads this module without the /assets/ resolver. */

import { h, setChildren } from '../core/dom.js';
import { apiRequest } from '../core/http.js';
import { clean, line } from '../core/plain-text.js';

const MAX_COMMENT_CHARS = 4000;
const MAX_NOTE_CHARS = 8000;
const MAX_QUOTE_CHARS = 400;

const few = (n) => n % 10 >= 2 && n % 10 <= 4 && (n % 100 < 10 || n % 100 >= 20);

const STR = {
  en: {
    region: 'Review',
    comments: (n) => (n === 0 ? 'No comments yet' : `${n} ${n === 1 ? 'comment' : 'comments'} not sent yet`),
    count: (n) => `${n} ${n === 1 ? 'comment' : 'comments'}`,
    hint: 'Click + beside a line, or press c.',
    loadFailed: 'Could not read the review',
    finish: 'Finish review',
    cancel: 'Cancel',
    verdict: 'What next',
    accept: 'Accept the work',
    changes: 'Send back with comments',
    close: 'Close the mission: stops its agent and frees the folder',
    reopens: 'The mission has ended: sending it back starts its agent again.',
    dirGone: 'The mission’s directory is gone: its agent cannot go on with the changes.',
    hostNoChanges: 'This mission runs on another machine: its review cannot be sent back from here.',
    note: 'Note to the whole work',
    notePlaceholder: 'Optional',
    needWords: 'Say what to change: in a comment on a line, or here.',
    listed: (n) => `Comments in this review: ${n}`,
    show: 'Show',
    remove: 'Delete',
    removeSure: 'Delete it?',
    edit: 'Edit',
    save: 'Save comment',
    commentOn: (range) => `Comment on ${range}`,
    addOn: (line) => `Comment on line ${line}`,
    placeholder: 'What should change here? (Cmd/Ctrl+Enter saves)',
    outdated: 'outdated',
    outdatedTitle: 'These lines have changed since the comment was written.',
    oldSide: 'old version',
    stale: 'The review was changed in another window. It is read again: try once more.',
    accepted: (at) => `Accepted ${at}`,
    sentBack: (at) => `Sent back ${at}`,
    delivery: { not_sent: 'the agent has not heard of it', sending: 'telling the agent…', input: 'the agent has it', reopen: 'the agent was started again with it', failed: 'not delivered' },
    resend: 'Send again',
    resendAnyway: 'Send anyway',
    resendAnywayTitle: 'Starts the agent, though another mission holds the folder.',
    copy: 'Copy the command',
    copied: 'Copied',
    closedToo: 'Accepted, and the mission is closed.',
    notClosed: (why) => `Accepted, but the mission may still run: ${why}`,
    closeUnknown: 'Accepted. The hub did not say whether the mission was closed: see its state.',
  },
  pl: {
    region: 'Przegląd',
    comments: (n) => (n === 0 ? 'Jeszcze bez uwag' : `${n} ${n === 1 ? 'uwaga czeka' : few(n) ? 'uwagi czekają' : 'uwag czeka'} na odesłanie`),
    count: (n) => `${n} ${n === 1 ? 'uwaga' : few(n) ? 'uwagi' : 'uwag'}`,
    hint: 'Kliknij + przy linii albo naciśnij c.',
    loadFailed: 'Nie udało się odczytać przeglądu',
    finish: 'Zakończ przegląd',
    cancel: 'Anuluj',
    verdict: 'Co dalej',
    accept: 'Przyjmij pracę',
    changes: 'Odeślij z uwagami',
    close: 'Zamknij misję: zatrzymuje agenta i zwalnia folder',
    reopens: 'Misja jest zakończona: odesłanie uruchomi jej agenta ponownie.',
    dirGone: 'Katalogu misji już nie ma: jej agent nie może wrócić do zmian.',
    hostNoChanges: 'Ta misja działa na innej maszynie: stąd nie da się odesłać przeglądu.',
    note: 'Uwaga do całości',
    notePlaceholder: 'Nieobowiązkowa',
    needWords: 'Napisz, co zmienić: w uwadze przy linii albo tutaj.',
    listed: (n) => `Uwagi w tym przeglądzie: ${n}`,
    show: 'Pokaż',
    remove: 'Usuń',
    removeSure: 'Na pewno usunąć?',
    edit: 'Edytuj',
    save: 'Zapisz uwagę',
    commentOn: (range) => `Uwaga do ${range}`,
    addOn: (line) => `Uwaga do linii ${line}`,
    placeholder: 'Co tu zmienić? (Cmd/Ctrl+Enter zapisuje)',
    outdated: 'nieaktualna',
    outdatedTitle: 'Te linie zmieniły się od napisania uwagi.',
    oldSide: 'stara wersja',
    stale: 'Przegląd zmienił się w innym oknie. Wczytałem go ponownie: spróbuj jeszcze raz.',
    accepted: (at) => `Przyjęte ${at}`,
    sentBack: (at) => `Odesłane ${at}`,
    delivery: { not_sent: 'agent jeszcze o tym nie wie', sending: 'przekazuję agentowi…', input: 'agent to dostał', reopen: 'agent ruszył z tym ponownie', failed: 'nie dostarczone' },
    resend: 'Wyślij ponownie',
    resendAnyway: 'Wyślij mimo to',
    resendAnywayTitle: 'Uruchomi agenta, choć ten folder zajmuje inna misja.',
    copy: 'Kopiuj polecenie',
    copied: 'Skopiowane',
    closedToo: 'Przyjęte, misja zamknięta.',
    notClosed: (why) => `Przyjęte, ale misja może nadal działać: ${why}`,
    closeUnknown: 'Przyjęte. Hub nie odpowiedział, czy misja została zamknięta: sprawdź jej stan.',
  },
};

export function reviewText(lang = typeof document !== 'undefined' ? document.documentElement?.lang : 'en') {
  return lang === 'pl' ? STR.pl : STR.en;
}

/* ---- what is said about a review ---- */

export function openComments(data) {
  return data?.open?.comments ?? [];
}

/** How many comments of the open review each file has. */
export function commentCounts(data) {
  const out = new Map();
  for (const c of openComments(data)) out.set(c.path, (out.get(c.path) ?? 0) + 1);
  return out;
}

const range = (start, end) => (end > start ? `L${start}–${end}` : `L${start}`);

function when(iso, lang) {
  const at = new Date(iso);
  return Number.isNaN(at.getTime()) ? '' : at.toLocaleString(lang, { dateStyle: 'short', timeStyle: 'short' });
}

/** The last finished review in words, and what the owner can do about one that
    the agent has not heard of; null before the first. */
export function lastReview(data, lang) {
  const rev = data?.finished?.[0];
  if (!rev) return null;
  const t = reviewText(lang);
  const at = when(rev.finished_at, lang);
  if (rev.verdict === 'accept') return { id: rev.review_id, text: t.accepted(at), resend: false, held: false, command: '' };
  const how = rev.delivery === 'sent' ? rev.delivered_by || 'input' : rev.delivery || 'not_sent';
  const waits = how === 'failed' || how === 'not_sent';
  return {
    id: rev.review_id,
    text: [t.sentBack(at), t.delivery[how] ?? how, waits && line(rev.delivery_reason)].filter(Boolean).join(' · '),
    resend: waits,
    held: waits && Boolean(rev.delivery_held_by),
    command: waits ? `agentink-cli review show ${rev.review_id}` : '',
  };
}

function errorText(err, t = reviewText()) {
  return err?.status === 409 ? t.stale : String(err?.message || err);
}

/* ---- the store ---- */

const CROCKFORD = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';

/** A ULID: the hub knows a comment by the id that the page gives it, so a write
    sent twice is one comment. */
export function newCommentId(now = Date.now(), random = crypto.getRandomValues(new Uint8Array(16))) {
  let id = '';
  for (let i = 0, ms = now; i < 10; i += 1, ms = Math.floor(ms / 32)) id = CROCKFORD[ms % 32] + id;
  for (const byte of random) id += CROCKFORD[byte % 32];
  return id;
}

/** The first commented lines, by which the hub finds them again. */
export function quoteOf(lines, start, end) {
  return [...lines.slice(start - 1, end).join('\n')].slice(0, MAX_QUOTE_CHARS).join('');
}

export function createReviewStore(missionId, { request = apiRequest, onChange = () => {} } = {}) {
  const base = `/v1/missions/${encodeURIComponent(missionId)}`;
  let data = null;
  let error = '';
  let seq = 0;
  let writes = Promise.resolve();

  function set(next) {
    seq += 1; // an answer still on its way is older than this one
    data = next;
    error = '';
    onChange();
  }

  /** Gives back what this read got, also when a newer one has overtaken it. */
  async function load() {
    seq += 1;
    const asked = seq;
    try {
      const next = await request(`${base}/reviews`);
      if (asked === seq) set(next);
      return next;
    } catch (err) {
      if (asked !== seq) return;
      error = String(err?.message || err);
      onChange();
    }
  }

  /** Writes wait for one another: each needs the revision that the last one left.
      landed(now) says from the review, read again, whether a write whose answer
      was lost is in it; a newer read may show it when this one does not. */
  function write(send, landed) {
    const run = writes.then(async () => {
      if (!data) await load();
      if (!data) throw new Error(error);
      const before = data;
      try {
        return await send(data.revision);
      } catch (err) {
        if (err?.status && err.status !== 409) throw err;
        const now = await load();
        const done = !err?.status && ((now && landed(now)) || (data !== before && landed(data)));
        if (done) return done;
        throw err;
      }
    });
    writes = run.catch(() => {});
    return run;
  }

  const comment = (id) => `${base}/review/comments/${encodeURIComponent(id)}`;
  const written = (id, now) => openComments(now).find((c) => c.comment_id === id);

  return {
    missionId,
    load,
    data: () => data,
    error: () => error,
    put: ({ comment_id: id, path, side, start_line, end_line, sha256, quote, text }) =>
      write(
        async (revision) => set(await request(comment(id), { method: 'PUT', body: { revision, path, side, start_line, end_line, sha256, quote, text } })),
        (now) => written(id, now)?.text === text,
      ),
    remove: (id) =>
      write(
        async (revision) => set(await request(`${comment(id)}?revision=${revision}`, { method: 'DELETE' })),
        (now) => !written(id, now),
      ),
    /** The answer says whether an accepted mission was closed too, or that nobody
        knows (close_unknown). */
    finish({ verdict, note = '', close: wanted = false }) {
      const close = verdict === 'accept' && wanted;
      let before;
      return write(
        async (revision) => {
          before = data.finished?.[0]?.review_id;
          // Stopping an agent takes the hub longer than a write does.
          const resp = await request(`${base}/review/finish`, { method: 'POST', body: { revision, verdict, note, close }, timeoutMs: 60_000 });
          await load();
          return resp;
        },
        (now) => {
          const last = now.finished?.[0];
          return last && last.review_id !== before && last.verdict === verdict && (last.note ?? '') === note && { review: last, close_unknown: close };
        },
      );
    },
    async deliver(reviewId, body = {}) {
      try {
        await request(`/v1/reviews/${encodeURIComponent(reviewId)}/deliver`, { method: 'POST', body });
      } finally {
        await load();
      }
    },
  };
}

/* One store per mission for all that show it: the card, the zen view, the window. */
const watched = new Map();

/** Follows a mission's reviews until stop(). */
export function watchReviews(missionId, onChange, options = {}) {
  let entry = watched.get(missionId);
  if (!entry) {
    const listeners = new Set();
    entry = { listeners, store: createReviewStore(missionId, { ...options, onChange: () => listeners.forEach((fn) => fn()) }) };
    watched.set(missionId, entry);
  }
  entry.listeners.add(onChange);
  void entry.store.load();
  return {
    store: entry.store,
    stop() {
      entry.listeners.delete(onChange);
      if (!entry.listeners.size && watched.get(missionId) === entry) watched.delete(missionId);
    },
  };
}

/** All that show the mission by now draw again what they say of it. */
function redraw(missionId) {
  watched.get(missionId)?.listeners.forEach((fn) => fn());
}

/** A review changed somewhere. Its event does not say of which mission. */
export function refreshReviews() {
  for (const { store } of watched.values()) void store.load();
}

/* ---- the comments on one file ---- */

/** Where a comment stands in the file that the hub sent; null when that answer is
    older than the comment. */
export function placeOf(c, file) {
  const sha = c.side === 'old' ? file?.original_sha256 : file?.sha256;
  if (c.sha256 === sha) return { start_line: c.start_line, end_line: c.end_line };
  return file?.comments?.[c.comment_id] ?? null;
}

export function sameVersions(a, b) {
  return a?.sha256 === b?.sha256 && a?.original_sha256 === b?.original_sha256;
}

/** The board's comments from a mission's store, on the file that content() is. */
export function missionComments(store, path, content) {
  const mine = () => openComments(store.data()).filter((c) => c.path === path);
  const unplaced = () => mine().some((c) => !placeOf(c, content()));
  let asked = null;
  return {
    list: () =>
      mine().flatMap((c) => {
        const at = placeOf(c, content());
        return at ? [{ id: c.comment_id, side: c.side, start: at.start_line, end: at.end_line, text: c.text, quote: c.quote, outdated: Boolean(at.outdated), stored: c }] : [];
      }),
    /** Reads the file again when what is shown does not say where some comment
        stands: once for each state of the review. Null when there is no need. */
    async place(read) {
      const revision = store.data()?.revision;
      if (asked === revision || !unplaced()) return null;
      asked = revision;
      try {
        return await read();
      } catch (err) {
        asked = null;
        throw err;
      }
    },
    version: (side) => (side === 'old' ? content()?.original_sha256 : content()?.sha256) ?? '',
    // New words leave a comment on the lines and the version it was written on.
    save: (d) =>
      store.put(
        d.stored
          ? { ...d.stored, text: d.text }
          : { comment_id: d.newId, path, side: d.side, start_line: d.start, end_line: d.end, sha256: d.version, quote: d.quote, text: d.text },
      ),
    remove: (id) => store.remove(id),
  };
}

/** The board's comments from a list in this page: those on code that belongs to no
    mission. set(next) takes the changed list. */
export function localComments({ list, set, file }) {
  const key = (c) => c.path || c.title || 'snippet';
  return {
    list: () => list().filter((c) => key(c) === key(file)).map((c) => ({ id: c.id, side: 'new', start: c.startLine, end: c.endLine || c.startLine, text: c.text })),
    save(d) {
      set(d.id ? list().map((c) => (c.id === d.id ? { ...c, text: d.text } : c)) : [...list(), { id: d.newId, ...file, startLine: d.start, endLine: d.end, text: d.text }]);
    },
    remove(id) {
      set(list().filter((c) => c.id !== id));
    },
  };
}

const splitLines = (text) => String(text ?? '').split(/\r\n?|\n/);

/** Where a line of the old version lies in a one-column diff: below the block
    that shows it deleted, or below the same line of the new version. */
export function oldLineSpot(chunks, doc, oldLines, line) {
  let from = 0;
  for (let i = 0; i < Math.min(line, oldLines.length) - 1; i += 1) from += oldLines[i].length + 1;
  let shift = 0;
  for (const c of chunks) {
    if (from < c.fromA) break;
    if (from < c.toA) {
      const pos = Math.min(c.fromB, doc.length);
      return { pos, side: pos === doc.lineAt(pos).from ? 0 : 1 };
    }
    shift = c.toB - c.toA;
  }
  return { pos: doc.lineAt(Math.max(0, Math.min(from + shift, doc.length))).to, side: 1 };
}

/** The lines a new comment is about: the selection, when it holds the line. */
export function linesAt(state, line = 0) {
  const sel = state.selection.main;
  const start = state.doc.lineAt(sel.from).number;
  const last = state.doc.lineAt(sel.to);
  const end = !sel.empty && last.from === sel.to && last.number > start ? last.number - 1 : last.number;
  if (!line || (!sel.empty && line >= start && line <= end)) return [start, end];
  return [line, line];
}

/** Whether a fold of unchanged lines covers this place. */
function isFolded(cm, state, pos) {
  let hit = false;
  for (const set of state.facet(cm.EditorView.decorations)) {
    if (typeof set === 'function') continue;
    set.between(pos, pos, (from, to, deco) => {
      hit ||= to > from && Boolean(deco.spec.block);
    });
  }
  return hit;
}

let ids = 0;

/**
 * The comments on one file and the one that is being written.
 * @param {{ list: Function, save: Function, remove: Function, version?: Function }} first
 * @param {{ onClose?: Function }} [options] onClose: a comment is no longer being written
 */
export function createCommentBoard(first, { onClose = () => {} } = {}) {
  const layers = new Set();
  let active = null; // the editor that was in focus last
  let source = first;
  let draft = null;

  const redraw = () => layers.forEach((l) => l.redraw());
  const isDirty = () => Boolean(draft) && draft.text.trim() !== draft.was;
  const focus = () => requestAnimationFrame(() => draft?.area?.focus());

  /** Begins a comment. One with words in it is not thrown away for the next. */
  function begin(next) {
    if (!isDirty()) {
      // The id is the draft's, so that saving it twice makes one comment.
      draft = { was: next.text, error: '', busy: false, area: null, newId: newCommentId(), ...next };
      redraw();
    }
    focus();
  }

  function end() {
    draft = null;
    redraw();
    onClose();
  }

  async function save(d) {
    if (d.busy) return;
    d.busy = true;
    d.error = '';
    d.show();
    try {
      await source.save({ ...d, text: d.text.trim() });
      if (draft === d) end();
    } catch (err) {
      d.busy = false;
      d.error = errorText(err);
      d.show();
    }
  }

  function composer(d, view) {
    const t = reviewText();
    ids += 1;
    const id = `review-comment-${ids}`;
    const area = h('textarea', {
      id,
      class: 'cm-review-widget-input',
      rows: 3,
      maxlength: MAX_COMMENT_CHARS,
      required: true,
      placeholder: t.placeholder,
      'aria-describedby': `${id}-error`,
      value: d.text,
      onInput: () => {
        d.text = area.value;
        view.requestMeasure();
      },
    });
    const error = h('p', { id: `${id}-error`, class: 'cm-review-widget-error', role: 'alert' });
    const cancel = h('button', { type: 'button', class: 'cm-review-btn', onClick: end }, t.cancel);
    const submit = h('button', { type: 'submit', class: 'cm-review-btn is-primary' }, t.save);
    const form = h(
      'form',
      {
        class: 'cm-review-widget',
        onSubmit: (e) => {
          e.preventDefault();
          if (d.text.trim()) void save(d);
          else area.focus();
        },
        onKeydown: (e) => {
          e.stopPropagation(); // the panel's keys are letters
          if (e.isComposing) return;
          if (e.key === 'Escape') {
            e.preventDefault(); // or it closes the window around it
            if (isDirty()) cancel.focus();
            else end();
          } else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            form.requestSubmit();
          }
        },
      },
      h('label', { class: 'cm-review-widget-meta', for: id }, [t.commentOn(range(d.start, d.end)), d.side === 'old' && t.oldSide].filter(Boolean).join(' · ')),
      area,
      error,
      h('div', { class: 'cm-review-widget-actions' }, cancel, submit),
    );
    d.area = area;
    d.show = () => {
      error.textContent = d.error;
      submit.disabled = d.busy;
      view.requestMeasure();
    };
    error.textContent = d.error;
    submit.disabled = d.busy;
    return form;
  }

  function note(c, view) {
    const t = reviewText();
    const error = h('p', { class: 'cm-review-widget-error', role: 'alert' });
    const del = removeButton(async () => {
      try {
        await source.remove(c.id);
        redraw();
      } catch (err) {
        error.textContent = errorText(err);
        view.requestMeasure();
      }
    }, 'cm-review-btn is-danger');
    return h(
      'div',
      { class: `cm-review-widget${c.outdated ? ' is-outdated' : ''}` },
      h(
        'div',
        { class: 'cm-review-widget-head' },
        h('span', { class: 'cm-review-widget-meta' }, [t.commentOn(range(c.start, c.end)), c.side === 'old' && t.oldSide].filter(Boolean).join(' · ')),
        c.outdated && h('span', { class: 'cm-review-outdated', title: t.outdatedTitle }, t.outdated),
        h('span', { class: 'cm-review-widget-actions' }, h('button', { type: 'button', class: 'cm-review-btn', onClick: () => begin(c) }, t.edit), del),
      ),
      c.outdated && c.quote && h('pre', { class: 'cm-review-widget-quote' }, clean(c.quote)),
      h('p', { class: 'cm-review-widget-body' }, clean(c.text)),
      error,
    );
  }

  /**
   * What an editor needs to show the comments. In a diff of one column the
   * editor holds the new version, and oldText is the other one.
   */
  function extensions(cm, { side = 'new', oldText = null } = {}) {
    const changed = cm.StateEffect.define();
    const oldLines = oldText === null ? null : splitLines(oldText);
    const isMine = (c) => c.side === side || (oldLines !== null && c.side === 'old');

    class Marker extends cm.GutterMarker {
      constructor(line, has) {
        super();
        Object.assign(this, { line, has });
      }
      eq(other) {
        return other.line === this.line && other.has === this.has;
      }
      toDOM(view) {
        const label = reviewText().addOn(this.line);
        return h(
          'button',
          {
            type: 'button',
            class: `cm-review-gutter-btn${this.has ? ' has-comment' : ''}`,
            title: label,
            'aria-label': label,
            tabindex: -1, // one for each line; the c key does the same
            onClick: (e) => {
              e.preventDefault();
              e.stopPropagation();
              writeAt(view, this.line);
            },
          },
          this.has ? '●' : '+',
        );
      }
    }

    class Note extends cm.WidgetType {
      constructor(c) {
        super();
        this.c = c;
      }
      eq({ c }) {
        const { id, text, start, end: last, outdated } = this.c;
        return c.id === id && c.text === text && c.start === start && c.end === last && c.outdated === outdated;
      }
      toDOM(view) {
        return h('div', { class: 'cm-review-spot' }, note(this.c, view));
      }
      ignoreEvent() {
        return true;
      }
    }

    class Composer extends cm.WidgetType {
      constructor(d) {
        super();
        this.d = d;
      }
      eq(other) {
        return other.d === this.d;
      }
      toDOM(view) {
        return h('div', { class: 'cm-review-spot' }, composer(this.d, view));
      }
      ignoreEvent() {
        return true;
      }
    }

    function writeAt(view, line = 0) {
      const [start, last] = linesAt(view.state, line);
      const lines = view.state.doc.toString().split('\n');
      begin({ side, start, end: last, text: '', quote: quoteOf(lines, start, last), version: source.version?.(side) ?? '' });
    }

    /** Where each comment stands in this editor, and what is drawn there. */
    function spots(state) {
      const { doc } = state;
      const at = (c) =>
        c.side === side
          ? { pos: doc.line(Math.max(1, Math.min(c.end, doc.lines))).to, side: 1 }
          : oldLineSpot(cm.getChunks(state)?.chunks ?? [], doc, oldLines, c.end);
      const notes = source.list().filter((c) => isMine(c) && c.id !== draft?.id);
      const out = notes.map((c) => ({ ...at(c), widget: new Note(c) }));
      if (draft && isMine(draft)) out.push({ ...at(draft), widget: new Composer(draft) });
      return out;
    }

    const draw = (state) => cm.Decoration.set(spots(state).map((s) => cm.Decoration.widget({ widget: s.widget, side: s.side, block: true }).range(s.pos)), true);
    const redrawn = (tr) => tr.effects.some((e) => e.is(changed));

    return [
      cm.StateField.define({
        create: draw,
        update: (drawn, tr) => (tr.docChanged || redrawn(tr) ? draw(tr.state) : drawn),
        provide: (field) => cm.EditorView.decorations.from(field),
      }),
      cm.gutter({
        class: 'cm-review-gutter',
        lineMarker(view, block) {
          const line = view.state.doc.lineAt(block.from).number;
          return new Marker(line, source.list().some((c) => c.side === side && line >= c.start && line <= c.end));
        },
        lineMarkerChange: (update) => update.transactions.some(redrawn),
      }),
      cm.ViewPlugin.define((view) => {
        const layer = {
          view,
          writeAt: () => writeAt(view),
          redraw: () => view.dispatch({ effects: changed.of(null) }),
          isFolded: () => spots(view.state).some((s) => isFolded(cm, view.state, s.pos)),
          reveal(is) {
            const spot = spots(view.state).find((s) => is(s.widget));
            if (spot) view.dispatch({ effects: cm.EditorView.scrollIntoView(spot.pos, { y: 'center' }) });
            return Boolean(spot);
          },
        };
        layers.add(layer);
        return {
          update(u) {
            if (u.focusChanged && view.hasFocus) active = layer;
          },
          destroy() {
            layers.delete(layer);
            if (active === layer) active = null;
          },
        };
      }),
    ];
  }

  return {
    extensions,
    /** The same file, read again. The comment that is being written stays. */
    setSource(next) {
      source = next;
      redraw();
    },
    redraw,
    isDirty,
    isWriting: () => Boolean(draft),
    /** Whether a comment lies in a fold of unchanged lines, out of sight. */
    isFolded: () => [...layers].some((l) => l.isFolded()),
    /** Begins a comment on the selected lines of the editor that was in focus last,
        or of this one. */
    writeAtSelection: (view) => (active ?? [...layers].find((l) => l.view === view))?.writeAt(),
    /** Scrolls to a comment; false when it is not drawn here. */
    reveal: (id) => [...layers].some((l) => l.reveal((w) => w.c?.id === id)),
    /** Goes back to the comment that is being written. */
    resume() {
      [...layers].some((l) => l.reveal((w) => Boolean(w.d)));
      focus();
    },
    /** Throws away the comment that is being written. */
    discard() {
      if (draft) end();
    },
  };
}

/** The boards of the files that were opened. One with a comment half written is
    kept, so that the words are there when the file is opened again. */
export function createBoardShelf() {
  const kept = new Map();
  return {
    take(key, make) {
      if (!kept.has(key)) kept.set(key, make());
      return kept.get(key);
    },
    leave(key) {
      if (!kept.get(key)?.isWriting()) kept.delete(key);
    },
  };
}

/** A button that deletes on the second press. It stays where it is and as it is,
    so the first press moves nothing under the pointer. */
function removeButton(onRemove, className) {
  const t = reviewText();
  let sure = false;
  const ask = (next) => {
    sure = next;
    button.textContent = sure ? t.removeSure : t.remove;
  };
  const button = h('button', { type: 'button', class: className, onBlur: () => ask(false), onClick: () => (sure ? void onRemove() : ask(true)) }, t.remove);
  return button;
}

/* ---- the bar ---- */

/* What the owner wrote about a whole mission and what came of the last press there,
   by mission: a bar shows one mission after another, and an answer comes late. */
const pages = new Map();

function pageOf(missionId = '') {
  if (!pages.has(missionId)) pages.set(missionId, { note: '', notice: '', busy: false });
  return pages.get(missionId);
}

/**
 * The bar over the list of changes: how many comments wait, "Finish review" with
 * its form, and what became of the last review.
 * @param {{ onShow?: Function }} [options] onShow(comment) opens it in its file
 */
export function createReviewBar({ onShow = () => {} } = {}) {
  let store = null;
  let context = { host: '', isLive: true, dirGone: false, paths: new Set() };
  let page = pageOf();
  let listed = '';
  ids += 1;
  const id = `review-form-${ids}`;
  const t0 = reviewText();

  const count = h('p', { class: 'mr-count', role: 'status' });
  const last = h('p', { class: 'mr-last mono-meta', role: 'status' });
  const resend = h('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void sendAgain() }, t0.resend);
  const anyway = h('button', { type: 'button', class: 'btn btn-quiet btn-xs', title: t0.resendAnywayTitle, onClick: () => void sendAgain({ share_folder: true }) }, t0.resendAnyway);
  const copy = h('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void copyCommand() }, t0.copy);
  const finish = h('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: open }, t0.finish);

  const accept = h('input', { type: 'radio', name: `${id}-verdict`, value: 'accept', id: `${id}-accept`, onChange: syncForm });
  const changes = h('input', { type: 'radio', name: `${id}-verdict`, value: 'changes', id: `${id}-changes`, 'aria-describedby': `${id}-changes-note`, onChange: syncForm });
  const changesNote = h('p', { class: 'mr-hint', id: `${id}-changes-note` });
  const close = h('input', { type: 'checkbox', id: `${id}-close`, checked: true });
  const closeRow = h('div', { class: 'mr-choice mr-close' }, close, h('label', { for: `${id}-close` }, t0.close));
  const note = h('textarea', { id: `${id}-note`, class: 'mr-note', rows: 3, maxlength: MAX_NOTE_CHARS, placeholder: t0.notePlaceholder, 'aria-describedby': `${id}-error`, onInput: () => { page.note = note.value; syncForm(); } });
  const listTitle = h('h3', { class: 'field-label' });
  const list = h('ul', { class: 'mr-comments' });
  const error = h('p', { class: 'form-error', id: `${id}-error`, role: 'alert' });
  const submit = h('button', { type: 'submit', class: 'btn btn-primary' }, t0.finish);
  const form = h(
    'form',
    { class: 'mr-form', onSubmit: (e) => { e.preventDefault(); void send(); } },
    h('h2', { class: 'sheet-title', id: `${id}-title` }, t0.finish),
    h(
      'fieldset',
      { class: 'mr-verdict' },
      h('legend', { class: 'field-label' }, t0.verdict),
      h('div', { class: 'mr-choice' }, accept, h('label', { for: `${id}-accept` }, t0.accept)),
      closeRow,
      h('div', { class: 'mr-choice' }, changes, h('label', { for: `${id}-changes` }, t0.changes)),
      changesNote,
    ),
    h('label', { class: 'field-label', for: `${id}-note` }, t0.note),
    note,
    listTitle,
    list,
    error,
    h('div', { class: 'mr-actions' }, h('button', { type: 'button', class: 'btn btn-quiet', onClick: () => dialog.close() }, t0.cancel), submit),
  );
  // Closing it loses nothing: the note stays for the next time.
  const dialog = h('dialog', { class: 'sheet-dialog mr-dialog', 'aria-labelledby': `${id}-title`, onKeydown: (e) => e.stopPropagation() }, form);
  const node = h('section', { class: 'mr-bar', 'aria-label': t0.region }, h('div', { class: 'mr-words' }, count, last), h('div', { class: 'mr-tools' }, resend, anyway, copy, finish), dialog);

  async function sendAgain(body) {
    const mine = page;
    const from = store; // drawing again can give this bar another one
    Object.assign(mine, { busy: true, notice: '' });
    redraw(from.missionId);
    try {
      await from.deliver(lastReview(from.data())?.id, body);
    } catch (err) {
      mine.notice = errorText(err);
    } finally {
      mine.busy = false;
      redraw(from.missionId);
    }
  }

  async function copyCommand() {
    const t = reviewText();
    await navigator.clipboard.writeText(lastReview(store.data())?.command ?? '');
    copy.textContent = t.copied;
    setTimeout(() => {
      copy.textContent = t.copy;
    }, 1800);
  }

  function open() {
    const back = openComments(store?.data()).length > 0 && !noWayBack();
    changes.checked = back;
    accept.checked = !back;
    note.value = page.note; // another view of the mission may have changed it
    error.textContent = '';
    syncForm();
    dialog.showModal();
    (back ? changes : accept).focus();
  }

  /** Why the review cannot go back to the mission's agent, if it cannot. */
  function noWayBack() {
    const t = reviewText();
    if (context.host) return t.hostNoChanges;
    return context.dirGone ? t.dirGone : '';
  }

  function syncForm() {
    const t = reviewText();
    const comments = openComments(store?.data());
    changes.disabled = Boolean(noWayBack());
    changesNote.textContent = noWayBack() || (context.isLive ? '' : t.reopens);
    changesNote.hidden = !changesNote.textContent;
    closeRow.hidden = !context.isLive;
    close.disabled = !accept.checked;
    note.setCustomValidity(changes.checked && !comments.length && !note.value.trim() ? t.needWords : '');
    listTitle.textContent = t.listed(comments.length);
    listTitle.hidden = !comments.length;
    submit.disabled = page.busy;
    // The same rows stay: one of their buttons may be in focus, or half pressed.
    const rows = JSON.stringify(comments.map((c) => [c, context.paths.has(c.path)]));
    if (rows === listed) return;
    listed = rows;
    setChildren(list, comments.map(commentRow));
  }

  function commentRow(c) {
    const t = reviewText();
    const where = [`${line(c.path)}:${range(c.start_line, c.end_line)}`, c.side === 'old' && t.oldSide].filter(Boolean).join(' · ');
    return h(
      'li',
      {},
      h('span', { class: 'mono-meta' }, where),
      h('span', { class: 'mr-words-of' }, clean(c.text)),
      // A comment on a file that does not open can be deleted only here.
      context.paths.has(c.path)
        ? h('button', { type: 'button', class: 'btn btn-quiet btn-xs', 'aria-label': `${t.show} ${where}`, onClick: () => { dialog.close(); onShow(c); } }, t.show)
        : removeButton(async () => {
          try {
            await store.remove(c.comment_id);
          } catch (err) {
            error.textContent = errorText(err);
          }
        }, 'btn btn-quiet btn-xs'),
    );
  }

  async function send() {
    const t = reviewText();
    const mine = page;
    const from = store;
    Object.assign(mine, { busy: true, notice: '' });
    error.textContent = '';
    redraw(from.missionId);
    try {
      const verdict = changes.checked ? 'changes' : 'accept';
      const resp = await from.finish({ verdict, note: note.value.trim(), close: verdict === 'accept' && context.isLive && close.checked });
      const closing = resp?.close_unknown ? t.closeUnknown : resp?.closed ? t.closedToo : '';
      Object.assign(mine, { note: '', notice: resp?.close_error ? t.notClosed(resp.close_error) : closing });
      if (mine === page) {
        note.value = '';
        dialog.close();
      }
    } catch (err) {
      if (mine === page && dialog.open) error.textContent = errorText(err);
      else mine.notice = errorText(err);
    } finally {
      mine.busy = false;
      redraw(from.missionId);
    }
  }

  /** Shows a store as it is now; next is what the page knows of the mission. */
  function update(nextStore = store, next = {}) {
    const nextPage = pageOf(nextStore?.missionId);
    if (nextPage !== page) {
      page.notice = '';
      page = nextPage;
      note.value = page.note;
      if (dialog.open) dialog.close();
    }
    store = nextStore;
    context = { ...context, ...next };
    const t = reviewText();
    const data = store?.data();
    const n = openComments(data).length;
    const say = (el, text) => {
      if (el.textContent !== text) el.textContent = text; // or it is read out again
    };
    say(count, store?.error() ? `${t.loadFailed}: ${store.error()}` : n || context.host ? t.comments(n) : `${t.comments(0)}. ${t.hint}`);
    const done = lastReview(data);
    say(last, [page.notice, done?.text].filter(Boolean).join(' · '));
    last.hidden = !last.textContent;
    resend.hidden = !done?.resend;
    resend.disabled = page.busy;
    anyway.hidden = !done?.held;
    anyway.disabled = page.busy;
    copy.hidden = !done?.command;
    finish.disabled = !data;
    if (dialog.open) syncForm();
  }

  return { node, update, open };
}
