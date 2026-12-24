/* INK-2: a spec's gate rows in its window, as the hub judges them on the code in a
   checkout (ADR 0035): what each rests on, what changed since, and the owner's own
   result, which is given for the row and the code on the screen.

   - The hub decides every state; this file only puts it into words, and none of
     them says more than that a command passed, somebody looked or the owner said so.
   - A form the owner is writing in is not redrawn by an event from elsewhere. */

import { setChildren } from '../core/dom.js';

const READ_TIMEOUT_MS = 20_000; // the hub looks at the whole checkout
/** A guarded move looks at it too, and then at what changed for every row. */
export const MOVE_TIMEOUT_MS = 30_000;
const MAX_REASON_CHARS = 500;
const CONFLICT = 409;

const STR = {
  en: {
    states: { 'not run': 'not run', confirmed: 'confirmed', failed: 'failed', stale: 'stale', waived: 'waived by the owner' },
    means: {
      'not run': 'Nothing is known about it yet',
      failed: 'It did not pass on this code',
      stale: 'The code changed after the last result',
      waived: 'The owner lets the spec go on without it',
    },
    passed: { ran: 'Its command passed on this code', seen: 'Somebody saw it on this code', owner: 'The owner says it works on this code' },
    basis: { ran: 'its command ran', seen: 'seen, with evidence', owner: 'the owner’s word' },
    last: (state) => `last: ${state}`,
    exit: (code) => `exit code ${code}`,
    changed: (files) => `changed since: ${files}`,
    more: (n) => ` and ${n} more`,
    changedUnknown: 'which files changed is no longer known',
    caught: 'caught: it failed before it was confirmed',
    unsteady: 'unsteady: it passed and failed on the same code',
    edited: 'edited after the plan was accepted',
    ownerStarts: 'the owner starts it',
    waiting: (why) => `Asked to go on without it: ${why}`,
    refused: 'Asked to go on without it, the owner wants it checked',
    answer: 'Answer the question',
    folder: (folder) => `Judged on the code in ${folder}`,
    accepted: (at) => `Plan accepted ${at}`,
    noPlan: 'No accepted plan',
    planWaived: 'The owner lets this spec go on without a plan',
    planWaiting: (why) => `Asked to go on without a plan: ${why}`,
    dropped: (rows) => `no longer in the plan: ${rows}`,
    nested: (folders) => `Not looked at, another repository: ${folders}`,
    closed: 'The rows as they stood when the spec was closed',
    none: 'This spec has no gate rows.',
    reading: 'Reading the rows…',
    unread: (why) => `The rows could not be read: ${why}`,
    again: 'Read again',
    details: 'Command and output',
    steps: 'How it is checked',
    evidence: 'Evidence',
    own: 'Give my own result',
    reason: 'What did you see, or why do you say so?',
    needReason: 'Say why: the reason is kept with the result.',
    needOutcome: 'Choose “It works” or “It does not work”.',
    works: 'It works',
    broken: 'It does not work',
    cancel: 'Cancel',
    moved: (id) => `${id} or the code changed in the meantime. The rows are read again: look again, then send it once more.`,
    gone: (id) => `${id} is no longer in the plan, so nothing was kept.`,
    kept: (id) => `Your result for ${id} is kept.`,
    over: 'The spec was closed in the meantime.',
    unkept: 'The spec was closed in the meantime, so nothing was kept.',
    heard: 'Something changed while you were writing. Read again to see it.',
    reviews: 'What the reviews were worth',
    noRounds: 'No review round was handed over, so there is nothing to count.',
    round: (r) => `Round ${r.round}: ${r.blocks} blocks, ${r.should} should, ${r.notes} notes`,
    scopes: { full: 'full', delta: 'delta' },
    worth: (r) => `Findings: right ${r.right} · wrong ${r.wrong} · still open ${r.open}`,
    missed: (rows) => `Failed after a clean round: ${rows}`,
    nothingMissed: 'Nothing failed after a clean round.',
    noClean: 'No round ended clean, so nothing can be said about what they missed.',
    reviewsUnread: (why) => `The reviews could not be read: ${why}`,
  },
  pl: {
    states: { 'not run': 'nieuruchomione', confirmed: 'potwierdzone', failed: 'nie przeszło', stale: 'nieaktualne', waived: 'odpuszczone przez właściciela' },
    means: {
      'not run': 'Jeszcze nic o tym nie wiadomo',
      failed: 'Nie przeszło na tym kodzie',
      stale: 'Kod zmienił się po ostatnim wyniku',
      waived: 'Właściciel pozwala iść dalej bez tego',
    },
    passed: { ran: 'Komenda przeszła na tym kodzie', seen: 'Ktoś to widział na tym kodzie', owner: 'Właściciel mówi, że działa na tym kodzie' },
    basis: { ran: 'komenda uruchomiona', seen: 'widziane, z dowodem', owner: 'słowo właściciela' },
    last: (state) => `ostatnio: ${state}`,
    exit: (code) => `kod wyjścia ${code}`,
    changed: (files) => `zmienione od tego czasu: ${files}`,
    more: (n) => ` i jeszcze ${n}`,
    changedUnknown: 'nie da się już ustalić, które pliki się zmieniły',
    caught: 'złapane: nie przeszło, zanim zostało potwierdzone',
    unsteady: 'chwiejne: raz przeszło, raz nie, na tym samym kodzie',
    edited: 'zmienione po zaakceptowaniu planu',
    ownerStarts: 'uruchamia właściciel',
    waiting: (why) => `Prośba, żeby iść dalej bez tego: ${why}`,
    refused: 'Była prośba, żeby iść dalej bez tego; właściciel chce sprawdzenia',
    answer: 'Odpowiedz na pytanie',
    folder: (folder) => `Ocenione na kodzie w ${folder}`,
    accepted: (at) => `Plan zaakceptowany ${at}`,
    noPlan: 'Brak zaakceptowanego planu',
    planWaived: 'Właściciel pozwala iść dalej bez planu',
    planWaiting: (why) => `Prośba, żeby iść dalej bez planu: ${why}`,
    dropped: (rows) => `nie ma już w planie: ${rows}`,
    nested: (folders) => `Niesprawdzane, inne repozytorium: ${folders}`,
    closed: 'Wiersze z chwili zamknięcia speca',
    none: 'Ten spec nie ma wierszy bramki.',
    reading: 'Czytam wiersze…',
    unread: (why) => `Nie udało się odczytać wierszy: ${why}`,
    again: 'Odczytaj ponownie',
    details: 'Komenda i wynik',
    steps: 'Jak się to sprawdza',
    evidence: 'Dowody',
    own: 'Podaj własny wynik',
    reason: 'Co widzisz albo skąd to wiesz?',
    needReason: 'Napisz dlaczego: powód zostaje przy wyniku.',
    needOutcome: 'Wybierz „Działa” albo „Nie działa”.',
    works: 'Działa',
    broken: 'Nie działa',
    cancel: 'Anuluj',
    moved: (id) => `${id} albo kod zmieniły się w międzyczasie. Wiersze są odczytane ponownie: spójrz jeszcze raz i wyślij znowu.`,
    gone: (id) => `${id} nie ma już w planie, więc nic nie zapisano.`,
    kept: (id) => `Twój wynik dla ${id} jest zapisany.`,
    over: 'Spec został w międzyczasie zamknięty.',
    unkept: 'Spec został w międzyczasie zamknięty, więc nic nie zapisano.',
    heard: 'Coś się zmieniło w trakcie pisania. Odczytaj ponownie, żeby to zobaczyć.',
    reviews: 'Co dały recenzje',
    noRounds: 'Nie przekazano żadnej rundy recenzji, więc nie ma czego liczyć.',
    round: (r) => `Runda ${r.round}: blokujących ${r.blocks}, do poprawy ${r.should}, uwag ${r.notes}`,
    scopes: { full: 'pełna', delta: 'zmiany od poprzedniej' },
    worth: (r) => `Znalezione: trafnych ${r.right} · nietrafnych ${r.wrong} · otwartych ${r.open}`,
    missed: (rows) => `Nie przeszło po czystej rundzie: ${rows}`,
    nothingMissed: 'Po czystej rundzie wszystko przeszło.',
    noClean: 'Żadna runda nie skończyła się czysto, więc nie wiadomo, co umknęło.',
    reviewsUnread: (why) => `Nie udało się odczytać recenzji: ${why}`,
  },
};

const PILLS = { confirmed: 'pill-ok', failed: 'pill-danger', stale: 'pill-warn', waived: 'pill-agent' };

const language = () => (document.documentElement.lang === 'pl' ? 'pl' : 'en');

function when(iso) {
  const at = new Date(iso ?? '');
  return Number.isNaN(at.getTime()) ? '' : at.toLocaleString(language(), { dateStyle: 'short', timeStyle: 'short' });
}

const size = (bytes) => (bytes < 1024 ? `${bytes} B` : `${Math.round(bytes / 1024)} KB`);

/* What a stale row or a waiver no longer matches. */
function changes(t, row) {
  if (row.changed_unknown) return t.changedUnknown;
  if (!row.changed_files?.length) return '';
  return t.changed(row.changed_files.join(', ') + (row.changed_more ? t.more(row.changed_more) : ''));
}

const lastOf = (t, row) => (row.last && row.last !== row.state ? t.last(t.states[row.last] ?? row.last) : '');

/* What each missing row lacks, a line a row; empty for any other error. */
function missingRows(body) {
  const t = STR[language()];
  return (body?.missing ?? []).map((m) => {
    const said = [m.state && (t.states[m.state] ?? m.state), lastOf(t, m), when(m.at), m.why, changes(t, m)].filter(Boolean);
    return `${m.row}: ${said.join(', ')}`;
  });
}

const LINE_ROWS = 3;
const LINE_FILES = 2;

/** Why the hub refused a move, where there is room for one line only. */
export function refusalLine(err) {
  const missing = err.body?.missing ?? [];
  if (!missing.length) return err.message;
  const rows = missingRows({
    missing: missing.slice(0, LINE_ROWS).map((m) => {
      const over = (m.changed_files?.length ?? 0) - LINE_FILES;
      return over > 0 ? { ...m, changed_files: m.changed_files.slice(0, LINE_FILES), changed_more: (m.changed_more ?? 0) + over } : m;
    }),
  });
  const rest = missing.length - rows.length;
  return `${err.message} (${rows.join('; ')}${rest > 0 ? STR[language()].more(rest) : ''})`;
}

/** Why the hub refused a move and what to do about it; null for any other error. */
export function refusalView(el, body) {
  if (!body?.missing?.length) return null;
  return [
    el('p', {}, body.error),
    el('ul', {}, ...missingRows(body).map((words) => el('li', {}, words))),
    ...(body.fix?.length ? [el('ul', { class: 'check-fixes' }, ...body.fix.map((f) => el('li', {}, el('code', { class: 'md-code' }, f))))] : []),
  ];
}

export function createSpecChecksController({ el, apiFetch, renderInlineMarkdown, openQuestionDialog }) {
  let spec = null; // the spec in the window: project, id, whether it is done
  let data = null; // SpecChecks as last read
  let report = null; // ReviewReport as last read, for a spec that is done, or the error
  let failure = ''; // why it could not be read
  let form = null; // the owner's result being written: row, reason, error, sending, input
  let seq = 0; // the newest read; an older answer is dropped
  let reading = false;
  let missed = false; // something changed since the read began, or while a form is open
  let places = new Map(); // what can hold the focus, by a name that outlives a redraw
  const unfolded = new Set(); // rows whose details are open

  const text = () => STR[language()];
  const url = (rest) => `/v1/projects/${encodeURIComponent(spec.project)}/specs/${encodeURIComponent(spec.id)}/${rest}`;
  const say = (words) => { document.getElementById('s-checks-note').textContent = words; };

  function place(name, node) {
    node.dataset.place = name;
    places.set(name, node);
    return node;
  }

  /* ---- drawing ---- */

  function draw() {
    const root = document.getElementById('s-checks');
    const held = document.activeElement?.dataset?.place;
    const caret = held === 'reason' ? document.activeElement.selectionStart : null;
    places = new Map();
    const t = text();
    setChildren(root, ...head(t), data && !data.rows?.length ? el('p', { class: 'mono-meta' }, t.none) : null,
      data?.rows?.length ? el('ul', { class: 'check-list' }, ...data.rows.map((r) => rowView(t, r))) : null,
      ...reportView(t));
    if (!held || !places.has(held)) return;
    places.get(held).focus();
    if (caret !== null) places.get(held).setSelectionRange?.(caret, caret);
  }

  function head(t) {
    const again = place('again', el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => { say(''); return load(); } }, t.again));
    if (!data) {
      return [el('div', { class: 'check-head' }, el('span', { class: failure ? 'form-error' : 'mono-meta' }, failure ? t.unread(failure) : t.reading), again)];
    }
    const lines = data.closed ? [t.closed] : [t.folder(data.folder), planLine(t)];
    if (data.dropped?.length) lines.push(t.dropped(data.dropped.join(', ')));
    if (data.nested?.length) lines.push(t.nested(data.nested.join(', ')));
    return [
      el('div', { class: 'check-head' }, ...lines.map((words) => el('span', { class: 'mono-meta' }, words)), questionButton(t, 'plan', data.plan_waiver), again),
    ];
  }

  /* No round handed over is not a review that found nothing, so nothing is counted then. */
  function reportView(t) {
    if (!report) return [];
    const heading = el('h3', { class: 'field-label' }, t.reviews);
    if (report instanceof Error) return [heading, el('p', { class: 'form-error' }, t.reviewsUnread(report.message))];
    if (!report.rounds?.length) return [heading, el('p', { class: 'mono-meta' }, t.noRounds)];
    const missed = report.missed?.length ? t.missed(report.missed.join(', ')) : t.nothingMissed;
    return [
      heading,
      el('ul', { class: 'check-list' }, ...report.rounds.map((r) => el('li', {},
        t.round(r), ' ', el('span', { class: 'mono-meta' }, [t.scopes[r.scope] ?? r.scope, r.model, when(r.at)].filter(Boolean).join(' · '))))),
      el('div', {}, t.worth(report)),
      el('div', { class: 'check-note' }, report.clean_at ? missed : t.noClean),
    ];
  }

  function planLine(t) {
    const waiver = data.plan_waiver;
    if (waiver?.state === 'waived') return t.planWaived;
    if (waiver?.state === 'waiting') return t.planWaiting(waiver.why);
    return data.accepted_at ? t.accepted(when(data.accepted_at)) : t.noPlan;
  }

  function questionButton(t, id, waiver) {
    if (waiver?.state !== 'waiting') return null;
    return place(`answer ${id}`, el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void openQuestionDialog(waiver.question_id) }, t.answer));
  }

  function rowView(t, row) {
    const means = row.state === 'confirmed' ? t.passed[row.basis] : t.means[row.state];
    const known = [
      lastOf(t, row), t.basis[row.basis], row.exit_code ? t.exit(row.exit_code) : '', when(row.at), row.folder,
    ].filter(Boolean).join(' · ');
    const notes = [
      changes(t, row), row.caught && t.caught, row.unsteady && t.unsteady, row.edited && t.edited,
      row.waiver?.state === 'waiting' && t.waiting(row.waiver.why), row.waiver?.state === 'refused' && t.refused,
    ].filter(Boolean);
    const byHand = row.basis === 'seen' || row.basis === 'owner';
    return el('li', { class: 'check-row', dataset: { row: row.id } },
      el('div', { class: 'check-title' },
        el('span', { class: `pill ${PILLS[row.state] ?? 'pill-muted'}`, title: means, dataset: { state: row.state } }, t.states[row.state] ?? row.state),
        el('span', { class: 'mono-meta' }, row.id),
        el('span', { class: 'check-behaviour' }, ...renderInlineMarkdown(row.behaviour)),
        el('span', { class: 'chip-outline' }, row.where || row.place)),
      known ? el('div', { class: 'mono-meta' }, known) : null,
      byHand && row.tail ? el('p', { class: 'check-words' }, row.tail) : null,
      ...notes.map((words) => el('div', { class: 'check-note' }, words)),
      el('div', { class: 'check-foot' }, details(t, row, byHand), form?.row === row.id || data.closed ? null : actions(t, row)),
      form?.row === row.id && !data.closed ? formView(t, row) : null);
  }

  function details(t, row, byHand) {
    const fold = el('details', { class: 'check-details' },
      place(`details ${row.id}`, el('summary', {}, row.run && !byHand ? t.details : t.steps)),
      el('p', {}, ...renderInlineMarkdown(row.command)),
      !byHand && row.tail ? el('pre', { class: 'agent-pre' }, row.tail) : null,
      row.evidence?.length
        ? el('div', {}, `${t.evidence}: `, row.evidence.map((e) => `${e.path} (${size(e.size)})`).join(', '))
        : null);
    fold.open = unfolded.has(row.id);
    fold.addEventListener('toggle', () => (fold.open ? unfolded.add(row.id) : unfolded.delete(row.id)));
    return fold;
  }

  function actions(t, row) {
    const own = place(`own ${row.id}`, el('button', { type: 'button', class: 'btn btn-quiet btn-xs', disabled: Boolean(form?.sending), onClick: () => openForm(row.id) }, t.own));
    const starts = data.settings?.owner_places?.includes(row.place) ? el('span', { class: 'mono-meta' }, t.ownerStarts) : null;
    return el('div', { class: 'check-actions' }, starts, questionButton(t, row.id, row.waiver), own);
  }

  /* ---- the owner's own result ---- */

  function formView(t, row) {
    const blank = form.error === t.needReason;
    form.input = place('reason', el('input', {
      type: 'text', id: 's-check-reason', class: 'text-input', maxlength: MAX_REASON_CHARS, required: true, autocomplete: 'off',
      'aria-invalid': String(blank), 'aria-describedby': form.error ? 's-check-error' : null,
      onInput: (e) => { form.reason = e.target.value; },
    }));
    form.input.value = form.reason;
    const send = (outcome, words, kind) => place(outcome, el('button', { type: 'button', class: `btn ${kind}`, disabled: form.sending, onClick: () => give(row, outcome) }, words));
    return el('form', { class: 'check-form', novalidate: '', onSubmit: entered },
      el('label', { for: 's-check-reason', class: 'field-label' }, `${row.id}: ${t.reason}`),
      form.input,
      form.error ? el('div', { id: 's-check-error', class: 'form-error', role: 'alert' }, form.error) : null,
      el('div', { class: 'check-actions' },
        send('confirmed', t.works, 'btn-primary'), send('failed', t.broken, 'btn-quiet'),
        place('cancel', el('button', { type: 'button', class: 'btn btn-quiet', disabled: form.sending, onClick: () => closeForm(row.id) }, t.cancel))));
  }

  function openForm(id) {
    form = { row: id, reason: '', error: '', sending: false, input: null };
    say('');
    draw();
    form.input?.focus();
  }

  function closeForm(id) {
    form = null;
    say('');
    draw();
    places.get(`own ${id}`)?.focus();
    if (missed) void load();
  }

  /* A closed spec takes no result, so its form is not drawn any more: it ends, and
     the owner is told. One that is being sent waits for its answer. */
  function endForm(words) {
    if (!form || form.sending || !data?.closed) return false;
    const row = `details ${form.row}`;
    form = null;
    say(words);
    const now = document.activeElement;
    if (!now || now === document.body) places.get(places.has(row) ? row : 'again')?.focus();
    return true;
  }

  function refuse(words) {
    form.error = words;
    form.sending = false;
    if (endForm(`${words} ${text().over}`)) return;
    draw();
    form.input?.focus();
  }

  /* Enter in the reason does not say which of the two results it is. */
  function entered(event) {
    event.preventDefault();
    if (!form || form.sending) return;
    form.reason = form.input.value;
    refuse(form.reason.trim() ? text().needOutcome : text().needReason);
  }

  /* The folder, the code and the wording are the ones on the screen, so the hub
     can refuse a result given to anything else. */
  async function give(row, outcome) {
    if (!form || form.sending) return;
    const mine = form;
    const t = text();
    mine.reason = mine.input.value;
    const reason = mine.reason.trim();
    if (!reason) {
      refuse(t.needReason);
      return;
    }
    mine.error = '';
    mine.sending = true;
    const body = { folder: data.folder, fingerprint: data.fingerprint, identity: row.identity, outcome, reason };
    const path = url(`checks/${encodeURIComponent(row.id)}/pass`);
    draw();
    try {
      await apiFetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), timeoutMs: READ_TIMEOUT_MS });
    } catch (err) {
      if (form !== mine) return;
      if (err.status !== CONFLICT) {
        refuse(err.message);
        return;
      }
      mine.sending = false;
      mine.error = t.moved(row.id);
      await load();
      if (form !== mine) return;
      if (data && !data.rows.some((r) => r.id === row.id)) {
        form = null;
        say(t.gone(row.id));
        return;
      }
      mine.input?.focus();
      return;
    }
    if (form !== mine) return;
    form = null;
    say(t.kept(row.id));
    await load();
    places.get(`own ${row.id}`)?.focus();
  }

  /* ---- reading ---- */

  async function load() {
    const mine = ++seq;
    reading = true;
    missed = false;
    const read = (rest) => apiFetch(url(rest), { timeoutMs: READ_TIMEOUT_MS }).catch((err) => err);
    const [rows, reviews] = await Promise.all([read('checks'), spec.done ? read('review-report') : null]);
    if (mine !== seq) return;
    reading = false;
    data = rows instanceof Error ? null : rows;
    failure = rows instanceof Error ? rows.message : '';
    report = reviews;
    draw();
    endForm(text().unkept);
    if (missed && !form) await load();
  }

  return {
    /** Draws the rows of a spec that was just opened, and what its reviews were worth once it is done. */
    show(project, id, done = false) {
      spec = { project, id, done };
      data = null;
      report = null;
      failure = '';
      form = null;
      unfolded.clear();
      say('');
      draw();
      return load();
    },
    /** Reads the rows again after a move and keeps what the owner is writing. */
    refresh(done) {
      if (!spec) return undefined;
      spec.done = done;
      return load();
    },
    /** A question's event does not name its spec, so any of the project's counts. */
    onHubEvent(msg) {
      if (!spec || !document.getElementById('spec-dialog')?.open || msg?.project !== spec.project) return;
      if (msg.subject?.startsWith('spec/') && msg.subject !== `spec/${spec.id}`) return;
      if (form) {
        missed = true;
        if (!form.sending) say(text().heard);
        return;
      }
      if (reading) {
        missed = true;
        return;
      }
      void load();
    },
  };
}
