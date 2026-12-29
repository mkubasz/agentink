/* Improvement runs (INK-2, D13–D21): a writer proposes changes to a spec or a prompt, a judge
   holds them against the owner's own decisions, and the owner takes or refuses each one.

   - Numbers are counts of the owner's decisions, never percentages, and what was not
     scored is said to be not scored.
   - Accept writes at once. What the hub refuses is shown beside the change.
   - A reason the owner is writing is not redrawn by an event from elsewhere. */

import { setChildren } from '../core/dom.js';
import { formatHubError } from '../core/hub-errors.js';
import { clean, spell } from '../core/plain-text.js';
import { changeMap, layoutMap, wrap } from './orders-improve-map.js';

const PREVIEW_TIMEOUT_MS = 30_000; // the hub looks at every checkout
const MAX_REASON_CHARS = 2000;
const TITLE_CHARS = 25;
const SVG_NS = 'http://www.w3.org/2000/svg';

const STR = {
  en: {
    runs: 'Runs',
    none: 'No run yet. A run has one model write changes to a spec or a prompt, and another one hold them against your own decisions. You take or refuse each change.',
    reading: 'Reading the runs…',
    unread: (why) => `The runs could not be read: ${why}`,
    again: 'Read again',
    kinds: { spec: 'spec', prompt: 'prompt' },
    states: {
      running: 'running', waiting: 'waiting for your decisions', closed: 'closed', failed: 'failed', stopped: 'stopped',
      interrupted: 'interrupted: the hub ended during the run',
    },
    steps: { before: 'the judge reads the text as it is', writing: 'writing the changes', after: 'the judge reads the text with the changes' },
    writes: 'Writes', judges: 'Judges', goesTo: 'The text goes to', file: 'File', extraFile: 'Also sent, for reading only', folder: 'Folder', calls: 'Calls to a model',
    and: ' and ',
    before: (s) => `Before: ${s}`,
    after: (s) => `after, with all the changes: ${s}`,
    score: (s) => `${s.respected} of ${s.of}`,
    respected: 'Your decisions respected.',
    noAnswer: (n) => `no answer: ${n}`,
    notApplying: (n) => `does not apply: ${n}`,
    sent: (n) => `Your decisions sent: ${n}`,
    leftOut: (n) => `left out: ${n}, too many for one run`,
    heldBack: (n) => `held back: ${n}, kept to check the judge`,
    rounds: (list, specs) => `Extra rounds of questions: ${list}, in ${specs} specs`,
    noRounds: (specs) => `Extra rounds of questions: none, in ${specs} specs`,
    unknownActor: 'unknown step',
    stop: 'Stop',
    close: 'Close without the rest',
    partly: 'You took only some of the changes. This text was not scored: the count “after” is of the text with all of them.',
    rerun: 'New run on this text',
    noProposals: 'No change was proposed that could be kept.',
    map: 'What the changes touch',
    mapLabel: (n, m) => `Map of the text: ${n} places, ${m} of them changed. The same is in the list below.`,
    asList: 'The same as a list',
    partial: 'The text is big: only what changes is drawn, with what is one link away.',
    nothingDrawn: 'No change is in a decision, a task or a row.',
    elsewhere: 'In another place',
    beginning: 'the beginning of the text',
    notFound: 'the text it is about is not there',
    nodes: { goal: 'Goal', decision: '', task: 'Task ', row: '', prompt: 'Prompt', part: 'Part', golden: 'Golden test' },
    how: { changed: 'changed', new: 'new', removed: 'removed' },
    affected: 'affected',
    linked: (list) => `linked to: ${list}`,
    change: (n) => `Change ${n}`,
    changeIs: (n, state) => `change ${n}: ${state}`,
    changes: 'Changes',
    proposal: { open: 'open', accepted: 'accepted', rejected: 'rejected', 'cannot apply': 'cannot be made any more: a change taken before it is in the way' },
    why: 'Why',
    rests: 'Your decisions it rests on, with only this change',
    decided: (what) => `decided: ${what}`,
    answers: { respected: 'respected', 'not respected': 'not respected', 'does not apply': 'does not apply', 'no answer': 'no answer' },
    reason: 'Reason',
    rowEdited: (rows) => `It changes ${rows}: the result so far will no longer count, and the row has to be checked again.`,
    accept: 'Accept',
    reject: 'Reject…',
    rejectNow: 'Reject',
    rejectWhy: 'Why not? You can leave it empty. A reason is sent to the writer of the next run.',
    cancel: 'Cancel',
    accepted: (n) => `Change ${n} is written.`,
    notSent: (n, decided) => `Change ${n} ${decided ? 'was decided meanwhile' : 'cannot be made any more'}, so your reason for it was not sent.`,
    rejected: (n) => `Change ${n} is refused.`,
    writesTo: (file) => `Accept writes the change to ${file} at once.`,
    writesPrompt: 'Accept saves the change as a new version of the prompt at once.',
    dropped: 'Dropped by the hub',
    golden: 'Golden tests',
    notRun: 'not run',
    goldenAnswers: { passed: 'passed', failed: 'failed' },
    expected: (what) => `expected: ${what}`,
    outBefore: 'Before', outAfter: 'After',
    cases: 'Your decisions in this run',
    heldCheck: 'The judge on decisions it was not shown',
    held: (before, after, rule) => `Right before: ${before} · after: ${after} · always the recommended answer: ${rule}`,
    notCounted: 'not counted',
    weak: 'The judge is weaker than the rule “always the recommended”. Do not trust its counts.',
    heldLeft: (n) => `left out: ${n}`,
    // The dialog
    title: 'New improvement run',
    what: 'What should be improved?',
    aSpec: 'A spec', aPrompt: 'A prompt',
    project: 'Project', projectHint: 'The run is held against the decisions you made in this project.',
    spec: 'Spec', prompt: 'Prompt', noSpecs: 'This project has no open spec.', noOrders: 'There is no prompt yet.',
    checkout: 'Folder with the spec',
    writer: 'Who writes, in this run', judge: 'Who judges, in this run',
    pairHint: 'Only for this run. The usual pair is in Settings.',
    notAvailable: (why) => `cannot be used: ${why || 'not set up'}`,
    atMost: (calls, most) => (most > calls ? `${calls}, at most ${most} when an answer cannot be read` : String(calls)),
    money: 'Money',
    moneyIs: 'Every call is charged to the account, or counted against the plan, that these programs are signed in with on this computer.',
    decisions: 'Your decisions sent',
    extra: 'Extra rounds',
    goldenSent: (n, left) => `${n} run before and after${left ? `, not run: ${left}` : ''}`,
    building: 'This spec is being built. When you accept a change to a gate row, that row becomes “not run”.',
    looking: 'Looking at what would be sent…',
    problem: (why) => `This run cannot start: ${why}`,
    start: 'Start the run',
    starting: 'Starting…',
    startFailed: (why) => `The run did not start: ${why}`,
    choose: 'Choose what should be improved.',
    settingsUnread: (why) => `The models could not be read (${why}). Close this window and open it again.`,
    wait: 'Not started: the hub has not said yet what would be sent.',
    otherSpec: (was, now) => `${was} is not open any more. ${now ? `This is ${now}.` : 'Choose another one.'}`,
    stopped: 'The run is stopped.', closed: 'The run is closed.',
  },
  pl: {
    runs: 'Przebiegi',
    none: 'Nie było jeszcze przebiegu. Jeden model pisze zmiany do speca albo promptu, drugi sprawdza je na Twoich własnych decyzjach. Każdą zmianę przyjmujesz albo odrzucasz.',
    reading: 'Czytam przebiegi…',
    unread: (why) => `Nie udało się odczytać przebiegów: ${why}`,
    again: 'Odczytaj ponownie',
    kinds: { spec: 'spec', prompt: 'prompt' },
    states: {
      running: 'w toku', waiting: 'czeka na Twoje decyzje', closed: 'zamknięty', failed: 'nieudany', stopped: 'zatrzymany',
      interrupted: 'przerwany: hub zakończył pracę w trakcie',
    },
    steps: { before: 'sędzia czyta tekst taki, jaki jest', writing: 'powstają zmiany', after: 'sędzia czyta tekst ze zmianami' },
    writes: 'Pisze', judges: 'Ocenia', goesTo: 'Tekst trafia do', file: 'Plik', extraFile: 'Wysyłany też, tylko do czytania', folder: 'Folder', calls: 'Wywołania modelu',
    and: ' i ',
    before: (s) => `Przed: ${s}`,
    after: (s) => `po wszystkich zmianach: ${s}`,
    score: (s) => `${s.respected} z ${s.of}`,
    respected: 'Twoje decyzje uszanowane.',
    noAnswer: (n) => `bez odpowiedzi: ${n}`,
    notApplying: (n) => `nie dotyczy: ${n}`,
    sent: (n) => `Wysłane Twoje decyzje: ${n}`,
    leftOut: (n) => `pominięte: ${n}, za dużo na jeden przebieg`,
    heldBack: (n) => `odłożone: ${n}, do sprawdzenia sędziego`,
    rounds: (list, specs) => `Dodatkowe rundy pytań: ${list}, w ${specs} specach`,
    noRounds: (specs) => `Dodatkowe rundy pytań: brak, w ${specs} specach`,
    unknownActor: 'nieznany krok',
    stop: 'Zatrzymaj',
    close: 'Zamknij bez reszty',
    partly: 'Przyjęto tylko część zmian. Ten tekst nie był oceniany: liczba „po” dotyczy tekstu ze wszystkimi.',
    rerun: 'Nowy przebieg na tym tekście',
    noProposals: 'Nie powstała żadna zmiana, którą można zachować.',
    map: 'Czego dotykają zmiany',
    mapLabel: (n, m) => `Mapa tekstu: miejsc ${n}, zmienionych ${m}. To samo jest na liście poniżej.`,
    asList: 'To samo jako lista',
    partial: 'Tekst jest duży: widać tylko to, co się zmienia, i to, co jest o jedno połączenie dalej.',
    nothingDrawn: 'Żadna zmiana nie dotyczy decyzji, zadania ani wiersza.',
    elsewhere: 'W innym miejscu',
    beginning: 'początek tekstu',
    notFound: 'tekstu, którego dotyczy, tam nie ma',
    nodes: { goal: 'Cel', decision: '', task: 'Zadanie ', row: '', prompt: 'Prompt', part: 'Część', golden: 'Złoty test' },
    how: { changed: 'zmienione', new: 'nowe', removed: 'usunięte' },
    affected: 'dotknięte',
    linked: (list) => `połączone z: ${list}`,
    change: (n) => `Zmiana ${n}`,
    changeIs: (n, state) => `zmiana ${n}: ${state}`,
    changes: 'Zmiany',
    proposal: { open: 'otwarta', accepted: 'przyjęta', rejected: 'odrzucona', 'cannot apply': 'nie da się już wprowadzić: stoi jej na drodze zmiana przyjęta wcześniej' },
    why: 'Dlaczego',
    rests: 'Twoje decyzje, na których się opiera, tylko z tą zmianą',
    decided: (what) => `decyzja: ${what}`,
    answers: { respected: 'uszanowana', 'not respected': 'nieuszanowana', 'does not apply': 'nie dotyczy', 'no answer': 'bez odpowiedzi' },
    reason: 'Powód',
    rowEdited: (rows) => `Zmienia ${rows}: dotychczasowy wynik przestanie się liczyć i trzeba to sprawdzić od nowa.`,
    accept: 'Przyjmij',
    reject: 'Odrzuć…',
    rejectNow: 'Odrzuć',
    rejectWhy: 'Dlaczego nie? Możesz zostawić puste. Powód dostanie model piszący w następnym przebiegu.',
    cancel: 'Anuluj',
    accepted: (n) => `Zmiana ${n} jest zapisana.`,
    notSent: (n, decided) => `${decided ? `Zmiana ${n} jest już rozstrzygnięta` : `Zmiany ${n} nie da się już wprowadzić`}, więc Twoje uzasadnienie nie zostało wysłane.`,
    rejected: (n) => `Zmiana ${n} jest odrzucona.`,
    writesTo: (file) => `Przyjęcie od razu zapisuje zmianę w ${file}.`,
    writesPrompt: 'Przyjęcie od razu zapisuje zmianę jako nową wersję promptu.',
    dropped: 'Odrzucone przez hub',
    golden: 'Złote testy',
    notRun: 'nieuruchomiony',
    goldenAnswers: { passed: 'przeszedł', failed: 'nie przeszedł' },
    expected: (what) => `oczekiwane: ${what}`,
    outBefore: 'Przed', outAfter: 'Po',
    cases: 'Twoje decyzje w tym przebiegu',
    heldCheck: 'Sędzia na decyzjach, których mu nie pokazano',
    held: (before, after, rule) => `Trafne przed: ${before} · po: ${after} · zawsze odpowiedź rekomendowana: ${rule}`,
    notCounted: 'nie policzono',
    weak: 'Sędzia jest słabszy niż reguła „zawsze rekomendowana”. Nie ufaj jego liczbom.',
    heldLeft: (n) => `pominięte: ${n}`,
    title: 'Nowy przebieg ulepszania',
    what: 'Co ulepszyć?',
    aSpec: 'Spec', aPrompt: 'Prompt',
    project: 'Projekt', projectHint: 'Przebieg jest sprawdzany na decyzjach podjętych w tym projekcie.',
    spec: 'Spec', prompt: 'Prompt', noSpecs: 'Ten projekt nie ma otwartego speca.', noOrders: 'Nie ma jeszcze żadnego promptu.',
    checkout: 'Folder ze specem',
    writer: 'Kto pisze w tym przebiegu', judge: 'Kto ocenia w tym przebiegu',
    pairHint: 'Tylko dla tego przebiegu. Zwykła para jest w Ustawieniach.',
    notAvailable: (why) => `nie da się użyć: ${why || 'nieskonfigurowany'}`,
    atMost: (calls, most) => (most > calls ? `${calls}, najwyżej ${most}, gdy odpowiedzi nie da się odczytać` : String(calls)),
    money: 'Pieniądze',
    moneyIs: 'Każde wywołanie obciąża konto albo liczy się do planu, na który te programy są zalogowane na tym komputerze.',
    decisions: 'Wysyłane Twoje decyzje',
    extra: 'Dodatkowe rundy',
    goldenSent: (n, left) => `${n} uruchamianych przed i po${left ? `, nieuruchomione: ${left}` : ''}`,
    building: 'Ten spec jest w budowie. Gdy przyjmiesz zmianę wiersza bramki, ten wiersz stanie się „nieuruchomiony”.',
    looking: 'Sprawdzam, co byłoby wysłane…',
    problem: (why) => `Ten przebieg nie może ruszyć: ${why}`,
    start: 'Uruchom przebieg',
    starting: 'Uruchamiam…',
    startFailed: (why) => `Przebieg nie ruszył: ${why}`,
    choose: 'Wybierz, co ulepszyć.',
    settingsUnread: (why) => `Nie udało się odczytać modeli (${why}). Zamknij to okno i otwórz je ponownie.`,
    wait: 'Nie uruchomiono: hub jeszcze nie powiedział, co byłoby wysłane.',
    otherSpec: (was, now) => `${was} nie jest już otwarty. ${now ? `To jest ${now}.` : 'Wybierz inny.'}`,
    stopped: 'Przebieg jest zatrzymany.', closed: 'Przebieg jest zamknięty.',
  },
};

const language = () => (document.documentElement.lang === 'pl' ? 'pl' : 'en');
const STATE_PILLS = { waiting: 'pill-attention', running: 'pill-agent', failed: 'pill-danger', interrupted: 'pill-danger' };
const PROPOSAL_PILLS = { accepted: 'pill-ok', rejected: 'pill-muted', 'cannot apply': 'pill-danger' };

function when(iso) {
  const at = new Date(iso ?? '');
  return Number.isNaN(at.getTime()) ? '' : at.toLocaleString(language(), { dateStyle: 'short', timeStyle: 'short' });
}

/** The companies that get the text, each once. */
export function companiesOf(models, and) {
  return [...new Set(models.map((m) => m?.company).filter(Boolean))].join(and);
}

const nameOfModel = (m) => (m ? `${m.model} (${m.provider})` : '');
/* What the hub refused, without the name of its error. */
const hubWords = (err) => clean(formatHubError(err)).replace(/^orders: (?:conflict: |validation error: )?(?:specflow: )?/, '');
/* The same for words the hub gives without that name. */
const hubSays = (words) => hubWords(new Error(`orders: ${words}`));
const keyOf = (m) => (m ? `${m.provider}/${m.model}` : '');

function roundsLine(t, rounds) {
  const list = (rounds?.extra ?? []).filter((r) => r.extra > 0)
    .map((r) => `${r.actor && r.actor !== 'unknown' ? clean(r.actor) : t.unknownActor} ${r.extra}`).join(', ');
  return list ? t.rounds(list, rounds.specs) : t.noRounds(rounds?.specs ?? 0);
}

function scoreWords(t, s) {
  return [t.score(s), s.no_answer && t.noAnswer(s.no_answer), s.not_applying && t.notApplying(s.not_applying)].filter(Boolean).join(', ');
}

/* The lines of both texts: what both start and end with stands once. */
export function lineChange(before, after) {
  const a = before.split('\n');
  const b = after.split('\n');
  let head = 0;
  while (head < a.length && head < b.length && a[head] === b[head]) head += 1;
  let tail = 0;
  while (tail < a.length - head && tail < b.length - head && a.at(-1 - tail) === b.at(-1 - tail)) tail += 1;
  const same = (text) => ({ how: '', text });
  return [
    ...a.slice(0, head).map(same),
    ...a.slice(head, a.length - tail).map((text) => ({ how: 'removed', text })),
    ...b.slice(head, b.length - tail).map((text) => ({ how: 'added', text })),
    ...a.slice(a.length - tail).map(same),
  ];
}

export function createImproveController({ el, apiFetch, getProjects, getActiveProject, getSpecs, getOrders, savePrompt, onRuns, showRuns }) {
  const root = el('div', { class: 'improve' });
  const said = el('p', { class: 'improve-note', role: 'status' });
  let runs = null; // as last listed, the newest first
  let failure = '';
  let chosen = ''; // the run on the screen
  let run = null; // the same with its text and cases
  let form = null; // a reason being written: n, reason
  let refused = null; // the last decision the hub refused: n, words
  let picked = ''; // the node of the map that was clicked
  let busy = false; // an answer of the owner is on its way
  let seq = 0; // the newest read of a run; an older answer is dropped
  let listSeq = 0; // the same for the list
  let missed = false; // something changed while a reason was being written
  let places = new Map();
  let start = null; // what the dialog holds
  let factsNode = null; // the part of the dialog that follows the choices
  const unfolded = new Set();

  const text = () => STR[language()];
  const say = (words) => { said.textContent = words; };
  const post = (url, body) => apiFetch(url, { method: 'POST', ...(body ? { body: JSON.stringify(body) } : {}) });

  function place(name, node) {
    node.dataset.place = name;
    places.set(name, node);
    return node;
  }

  const press = (name, words, kind, onClick, attrs = {}) => place(name, el('button', { type: 'button', class: `btn ${kind} btn-xs`, onClick, ...attrs }, words));

  /* A part that can be folded and stays as the owner left it over a redraw. */
  function fold(name, title, attrs, ...children) {
    const node = el('details', { class: 'order-disclosure', ...attrs }, place(`fold ${name}`, el('summary', {}, title)), ...children);
    node.open = unfolded.has(name);
    node.addEventListener('toggle', () => (node.open ? unfolded.add(name) : unfolded.delete(name)));
    return node;
  }

  /* ---- reading ---- */

  async function load() {
    if (form) {
      missed = true;
      return;
    }
    missed = false;
    const mine = ++listSeq;
    try {
      const got = await apiFetch('/v1/improve/runs');
      if (mine !== listSeq) return;
      runs = [...(got?.runs ?? [])].sort((a, b) => String(b.created_at).localeCompare(String(a.created_at)));
      failure = '';
    } catch (err) {
      if (mine !== listSeq) return;
      failure = hubWords(err);
      if (!form) draw();
      return;
    }
    onRuns?.(runs.filter((r) => r.state === 'waiting').length);
    if (!runs.some((r) => r.id === chosen)) chosen = (runs.find((r) => r.state === 'running' || r.state === 'waiting') ?? runs[0])?.id ?? '';
    await read();
  }

  async function read() {
    const mine = ++seq;
    const id = chosen;
    if (!id) {
      run = null;
      draw();
      return;
    }
    try {
      const got = await apiFetch(`/v1/improve/runs/${encodeURIComponent(id)}`);
      if (mine !== seq) return;
      if (form) {
        missed = true;
        return;
      }
      run = got.run;
      failure = '';
    } catch (err) {
      if (mine !== seq) return;
      failure = hubWords(err);
    }
    draw();
  }

  async function choose(id) {
    if (id === chosen && run?.id === id) return;
    chosen = id;
    form = null;
    refused = null;
    picked = '';
    say('');
    await (missed ? load() : read());
  }

  function onHubEvent() {
    return load();
  }

  /* ---- drawing ---- */

  function draw() {
    const held = document.activeElement?.dataset?.place;
    const frame = places.get('map');
    const seen = frame && frame.dataset.of === run?.id ? [frame.scrollLeft, frame.scrollTop] : null;
    places = new Map();
    const t = text();
    setChildren(root, said, failure ? el('div', { class: 'check-head' }, el('span', { class: 'form-error' }, t.unread(failure)), press('again', t.again, 'btn-quiet', () => load())) : null,
      ...body(t));
    if (seen && places.has('map')) [places.get('map').scrollLeft, places.get('map').scrollTop] = seen;
    if (held && places.has(held)) places.get(held).focus({ preventScroll: true });
  }

  function body(t) {
    if (!runs) return failure ? [] : [el('p', { class: 'mono-meta' }, t.reading)];
    if (!runs.length) return [el('div', { class: 'empty-state' }, t.none)];
    return [
      el('h2', { class: 'section-heading' }, t.runs),
      el('ul', { class: 'improve-runs' }, ...runs.map((r) => el('li', {}, runButton(t, r)))),
      run && run.id === chosen ? runView(t) : null,
    ];
  }

  function runButton(t, r) {
    const now = r.id === chosen;
    return place(`run ${r.id}`, el('button', {
      type: 'button', class: `order-list-item improve-run${now ? ' is-selected' : ''}`, dataset: { run: r.id }, 'aria-current': now ? 'true' : undefined,
      onClick: () => choose(r.id),
    },
    el('span', { class: 'order-item-name' }, clean(r.title || r.spec_id || r.order_id)),
    el('span', { class: 'meta-row' }, statePill(t, r), el('span', { class: 'mono-meta' }, [t.kinds[r.kind], r.spec_id, when(r.created_at)].filter(Boolean).join(' · ')))));
  }

  const statePill = (t, r) => el('span', { class: `pill ${STATE_PILLS[r.state] ?? 'pill-muted'}` }, t.states[r.state] ?? r.state);

  function runView(t) {
    const models = [run.writer, run.judge];
    const facts = [
      [t.writes, nameOfModel(run.writer)], [t.judges, nameOfModel(run.judge)], [t.goesTo, companiesOf(models, t.and)],
      [t.folder, run.folder], [t.file, run.file], [t.extraFile, run.extra_file], [t.calls, run.calls ? String(run.calls) : ''],
    ].filter(([, value]) => value);
    const end = { running: t.stop, waiting: t.close }[run.state];
    const map = run.text ? changeMap(run) : null;
    return el('article', { class: 'order-detail-card' },
      el('div', { class: 'order-detail-head' },
        el('div', {}, el('h2', { class: 'missions-detail-title' }, clean(run.title)),
          el('div', { class: 'meta-row' }, statePill(t, run),
            run.state === 'running' && t.steps[run.step] ? el('span', { class: 'mono-meta' }, t.steps[run.step]) : null)),
        end ? press('stop', end, 'btn-quiet', stop, { disabled: busy }) : null),
      run.error ? el('p', { class: 'form-error' }, hubSays(run.error)) : null,
      factList(facts),
      counts(t),
      partlyTaken() ? el('div', { class: 'check-note' }, el('p', {}, t.partly), press('rerun', t.rerun, 'btn-quiet', () => openDialog(sameAgain()))) : null,
      heldBackView(t),
      map ? mapView(t, map) : null,
      proposalsView(t, map),
      droppedView(t), goldenView(t), casesView(t));
  }

  const factList = (facts) => el('dl', { class: 'improve-facts' },
    ...facts.map(([name, value, fact]) => el('div', { dataset: fact ? { fact } : {} }, el('dt', {}, name), el('dd', {}, clean(value)))));

  function counts(t) {
    const score = run.before
      ? `${t.respected} ${[t.before(scoreWords(t, run.before)), run.after && t.after(scoreWords(t, run.after))].filter(Boolean).join(' · ')}`
      : '';
    const sent = [
      run.cases?.length ? t.sent(run.cases.length) : '', run.left_out ? t.leftOut(run.left_out) : '', run.held_back ? t.heldBack(run.held_back) : '',
    ].filter(Boolean).join(' · ');
    return el('div', { class: 'improve-counts' },
      score ? el('p', { class: 'improve-score' }, score) : null,
      sent ? el('p', { class: 'mono-meta' }, sent) : null,
      el('p', { class: 'mono-meta' }, roundsLine(t, run.rounds)));
  }

  /* The count "after" is of the text with every change; with only some of them nobody scored it. */
  function partlyTaken() {
    const states = (run.proposals ?? []).map((p) => p.state);
    const over = run.state !== 'waiting' && run.state !== 'running';
    return states.includes('accepted') && states.some((s) => s === 'rejected' || s === 'cannot apply' || (over && s === 'open'));
  }

  const sameAgain = () => ({ kind: run.kind, project: run.project, specId: run.spec_id, orderId: run.order_id, folder: run.folder });

  function heldBackView(t) {
    const h = run.held_back_check;
    if (!h) return null;
    const hits = (n) => (Number.isInteger(n) ? t.score({ respected: n, of: h.of }) : t.notCounted);
    const last = h.after ?? h.before;
    return el('section', {},
      el('h3', { class: 'section-heading' }, t.heldCheck),
      el('p', {}, t.held(hits(h.before), hits(h.after), hits(h.rule)), h.left_out ? ` · ${t.heldLeft(h.left_out)}` : ''),
      Number.isInteger(last) && last < h.rule ? el('p', { class: 'check-note' }, t.weak) : null);
  }

  /* ---- the map ---- */

  const labelOf = (t, n) => {
    if (n.kind === 'goal' || n.kind === 'prompt') return t.nodes[n.kind];
    if (n.kind === 'part') return `${t.nodes.part}: ${n.title || t.beginning}`;
    if (n.kind === 'golden') return `${t.nodes.golden}: ${n.title}`;
    return `${t.nodes[n.kind]}${n.id}`;
  };
  const stateOf = (n) => run.proposals.find((p) => p.n === n)?.state || 'open';
  const shortState = (t, n) => (stateOf(n) === 'cannot apply' ? '—' : t.proposal[stateOf(n)]);

  function marks(t, n) {
    return [
      ...new Set(n.changes.map((c) => t.how[c.how])), n.affected ? t.affected : '',
      n.result ? `${t.goldenAnswers[n.result.before] ?? n.result.before} → ${t.goldenAnswers[n.result.after] ?? n.result.after}` : '',
    ].filter(Boolean);
  }

  const svg = (tag, attrs, ...children) => {
    const node = document.createElementNS(SVG_NS, tag);
    for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, String(v));
    node.append(...children);
    return node;
  };

  function picture(t, map) {
    const own = (n) => (n.kind === 'part' || n.kind === 'golden' ? t.nodes[n.kind] : labelOf(t, n));
    const pic = layoutMap(map, (n) => [
      ...wrap([own(n), ...marks(t, n)].join(' · '), TITLE_CHARS, 2), ...n.changes.map((c) => t.changeIs(c.n, shortState(t, c.n))),
      ...wrap(clean(n.title || (n.kind === 'part' ? t.beginning : '')), TITLE_CHARS, 3),
    ]);
    const changed = map.nodes.filter((n) => n.changes.length).length;
    const out = svg('svg', { class: 'improve-map', role: 'img', 'aria-label': t.mapLabel(map.nodes.length, changed), viewBox: `0 0 ${pic.width} ${pic.height}`, width: pic.width, height: pic.height },
      ...pic.lines.map((l) => svg('path', { class: 'improve-link', d: l.d })),
      ...pic.boxes.map((b) => {
        const kind = b.node.changes.length ? ' is-changed' : b.node.affected ? ' is-affected' : '';
        const g = svg('g', { class: `improve-node${kind}`, 'data-node': b.id },
          svg('rect', { x: b.x, y: b.y, width: b.w, height: b.h, rx: 8 }),
          ...b.lines.map((words, i) => svg('text', { x: b.x + pic.pad, y: b.y + pic.pad + pic.lineHeight * (i + 0.75), class: i ? 'improve-node-text' : 'improve-node-head' }, words)));
        g.addEventListener('click', () => { picked = b.id; draw(); });
        return g;
      }));
    return place('map', el('div', { class: 'improve-map-frame', tabindex: '0', role: 'group', 'aria-label': t.map, dataset: { of: run.id } }, out));
  }

  function nodeEntry(t, map, n) {
    const links = map.links.filter((l) => l.includes(n.id)).map(([a, b]) => map.nodes.find((x) => x.id === (a === n.id ? b : a)));
    return el('li', {},
      el('strong', {}, labelOf(t, n)), marks(t, n).length ? ` · ${marks(t, n).join(' · ')}` : '',
      n.kind === 'part' || n.kind === 'golden' || !n.title ? null : el('div', {}, clean(n.title)),
      ...n.changes.map((c) => el('div', {}, `${t.changeIs(c.n, t.proposal[stateOf(c.n)])}. ${t.why}: ${clean(run.proposals.find((p) => p.n === c.n).why)}`)),
      links.length ? el('div', { class: 'mono-meta' }, t.linked(links.map((x) => labelOf(t, x)).join(', '))) : null);
  }

  function mapView(t, map) {
    if (!run.proposals?.length) return null;
    const node = map.nodes.find((n) => n.id === picked);
    return el('section', {},
      el('h3', { class: 'section-heading' }, t.map),
      map.partial && map.nodes.length ? el('p', { class: 'mono-meta' }, t.partial) : null,
      map.nodes.length ? picture(t, map) : el('p', {}, t.nothingDrawn),
      node ? el('ul', { class: 'improve-picked', dataset: { list: 'picked' } }, nodeEntry(t, map, node)) : null,
      map.elsewhere.length
        ? el('div', {}, el('strong', {}, t.elsewhere), el('ul', {}, ...map.elsewhere.map((e) => el('li', {}, elsewhereWords(t, e)))))
        : null,
      map.nodes.length ? fold('map', t.asList, { dataset: { list: 'map' } }, el('ul', { class: 'improve-list' }, ...map.nodes.map((n) => nodeEntry(t, map, n)))) : null);
  }

  function elsewhereWords(t, e) {
    const known = stateOf(e.n) === 'cannot apply' ? t.notFound : t.beginning;
    return `${clean(e.title) || known} · ${t.how[e.how]} · ${t.changeIs(e.n, t.proposal[stateOf(e.n)])}`;
  }

  /* ---- the changes ---- */

  const caseOf = (ref) => run.cases?.find((c) => c.ref === ref);
  const answer = (t, a) => [t.answers[a?.answer] ?? a?.answer ?? t.answers['no answer'], a?.why && clean(a.why)].filter(Boolean).join(': ');

  function decisionLine(t, ref) {
    const c = caseOf(ref);
    if (!c) return clean(ref);
    return [clean(c.title), c.spec_id, c.chosen && t.decided(clean(c.chosen)), c.words && `“${clean(c.words)}”`].filter(Boolean).join(' · ');
  }

  const beforeAfter = (t, before, after) => el('div', { class: 'mono-meta' }, `${t.outBefore}: ${before} → ${t.outAfter}: ${after}`);

  function diff(p) {
    return el('div', { class: 'improve-diff' }, ...lineChange(p.old_text ?? '', p.new_text ?? '').map(({ how, text: words }) => el('div', {
      class: how ? `diff-line is-${how}` : 'diff-line',
    }, `${{ removed: '−', added: '+' }[how] ?? ' '} ${spell(words)}`)));
  }

  function proposalsView(t, map) {
    if (!run.proposals?.length) return run.state === 'closed' ? el('p', {}, t.noProposals) : null;
    const open = run.state === 'waiting' && run.proposals.some((p) => (p.state || 'open') === 'open');
    return el('section', {},
      el('h3', { class: 'section-heading' }, t.changes),
      open ? el('p', { class: 'mono-meta' }, run.kind === 'spec' ? t.writesTo(`${run.folder}/${run.file}`) : t.writesPrompt) : null,
      el('ul', { class: 'improve-proposals' }, ...run.proposals.map((p) => proposalView(t, map, p))));
  }

  function proposalView(t, map, p) {
    const state = p.state || 'open';
    const rows = (map?.nodes ?? []).filter((n) => n.kind === 'row' && n.changes.some((c) => c.n === p.n && c.how !== 'new')).map((n) => n.id);
    const id = `improve-change-${p.n}`;
    const canDecide = state === 'open' && run.state === 'waiting';
    return el('li', { class: 'improve-proposal', dataset: { proposal: String(p.n) }, 'aria-labelledby': id },
      el('div', { class: 'meta-row' }, place(`change ${p.n}`, el('h4', { id, class: 'improve-change-title', tabindex: '-1' }, t.change(p.n))),
        el('span', { class: `pill ${PROPOSAL_PILLS[state] ?? 'pill-honey'}` }, t.proposal[state] ?? state)),
      el('p', {}, el('strong', {}, `${t.why}: `), clean(p.why)),
      diff(p),
      p.cases?.length ? el('div', {}, el('strong', {}, t.rests), el('ul', { class: 'improve-list' }, ...p.cases.map((ref) => {
        const check = p.checks?.find((c) => c.case === ref);
        return el('li', {}, el('div', {}, decisionLine(t, ref)), check ? beforeAfter(t, answer(t, check.before), answer(t, check.after)) : null);
      }))) : null,
      p.reason ? el('p', { class: 'mono-meta' }, `${t.reason}: ${state === 'cannot apply' ? hubSays(p.reason) : clean(p.reason)}`) : null,
      canDecide && rows.length ? el('p', { class: 'check-note' }, t.rowEdited(rows.join(', '))) : null,
      refused?.n === p.n ? el('p', { class: 'form-error' }, refused.words) : null,
      canDecide ? (form?.n === p.n ? reasonForm(t, p) : actions(t, p)) : null);
  }

  function actions(t, p) {
    const name = { 'aria-describedby': `improve-change-${p.n}`, disabled: busy };
    return el('div', { class: 'order-editor-actions' },
      press(`accept ${p.n}`, t.accept, 'btn-primary', () => decide(p.n, 'accept', undefined, t.accepted(p.n)), name),
      press(`reject ${p.n}`, t.reject, 'btn-quiet', () => {
        form = { n: p.n, reason: '' };
        draw();
        places.get('reason')?.focus();
      }, name));
  }

  function reasonForm(t, p) {
    const field = place('reason', el('textarea', {
      id: 'improve-reason', class: 'text-area', rows: '2', maxlength: String(MAX_REASON_CHARS),
      onInput: (e) => { form.reason = e.target.value; },
    }));
    field.value = form.reason;
    return el('form', { class: 'check-form', onSubmit: (e) => { e.preventDefault(); return decide(p.n, 'reject', { reason: form.reason.trim() }, t.rejected(p.n)); } },
      el('label', { for: 'improve-reason', class: 'field-label' }, t.rejectWhy), field,
      el('div', { class: 'order-editor-actions' },
        el('button', { type: 'submit', class: 'btn btn-primary btn-xs', disabled: busy }, t.rejectNow),
        press('cancel', t.cancel, 'btn-quiet', () => {
          form = null;
          draw();
          places.get(`reject ${p.n}`)?.focus();
          return missed ? load() : undefined;
        })));
  }

  async function decide(n, what, reply, done) {
    if (busy) return;
    const id = run.id;
    busy = true;
    refused = null;
    draw();
    let words = done;
    try {
      const got = await post(`/v1/improve/runs/${encodeURIComponent(id)}/proposals/${n}/${what}`, reply);
      if (form?.n === n) form = null; // a reason for another change stays
      if (chosen === id && got?.run) run = { ...run, ...got.run };
      const about = form && run.proposals.find((p) => p.n === form.n)?.state;
      if (form && about && about !== 'open') {
        if (form.reason.trim()) words += ` ${text().notSent(form.n, about !== 'cannot apply')}`; // its field is gone
        form = null;
      }
    } catch (err) {
      words = hubWords(err);
      refused = { n, words };
    }
    busy = false;
    say(words);
    if (form) draw(); // a reason being written stays
    else await load();
    if (form?.n !== n) (places.get(`accept ${n}`) ?? places.get(`change ${n}`) ?? places.get(`run ${id}`))?.focus();
  }

  async function stop() {
    if (busy) return;
    const { id, state } = run;
    let words = state === 'running' ? text().stopped : text().closed;
    busy = true;
    form = null;
    say('');
    try {
      await post(`/v1/improve/runs/${encodeURIComponent(id)}/stop`);
    } catch (err) {
      words = hubWords(err);
    }
    busy = false;
    say(words);
    await load();
    (places.get('stop') ?? places.get(`run ${id}`))?.focus();
  }

  function droppedView(t) {
    if (!run.dropped?.length) return null;
    return fold('dropped', `${t.dropped} (${run.dropped.length})`, { dataset: { list: 'dropped' } },
      el('ul', { class: 'improve-list' }, ...run.dropped.map((p) => el('li', {},
        el('div', {}, hubSays(p.dropped)), p.why ? el('div', { class: 'mono-meta' }, `${t.why}: ${clean(p.why)}`) : null, diff(p)))));
  }

  function goldenView(t) {
    if (!run.golden?.length) return null;
    const side = (title, o) => (o ? el('div', {}, el('strong', {}, `${title}: ${t.goldenAnswers[o.answer] ?? o.answer}`), o.why ? ` · ${clean(o.why)}` : '', el('pre', { class: 'agent-pre' }, clean(o.output))) : null);
    return fold('golden', `${t.golden} (${run.golden.length})`, { dataset: { list: 'golden' } },
      el('ul', { class: 'improve-list' }, ...run.golden.map((g) => el('li', {},
        el('div', {}, clean(g.input) || g.id, g.not_run ? ` · ${t.notRun}` : ''), el('div', { class: 'mono-meta' }, t.expected(clean(g.expected))),
        side(t.outBefore, g.before), side(t.outAfter, g.after)))));
  }

  function casesView(t) {
    if (!run.cases?.length) return null;
    return fold('cases', `${t.cases} (${run.cases.length})`, { dataset: { list: 'cases' } },
      el('ul', { class: 'improve-list' }, ...run.cases.map((c) => el('li', {}, el('div', {}, decisionLine(t, c.ref)),
        c.before ? beforeAfter(t, answer(t, c.before), c.after ? answer(t, c.after) : '—') : null))));
  }

  /* ---- the start dialog ---- */

  const byId = (id) => document.getElementById(id);
  const openSpecs = (project) => (getSpecs?.() ?? []).filter((s) => s.project === project && s.status !== 'done' && !s.archived);

  /** The dialog is filled first and then opened, so that the focus goes to its first field. */
  async function openDialog({ kind = 'spec', project = getActiveProject?.() ?? '', specId = '', orderId = '', folder = '' } = {}) {
    const projects = (getProjects?.() ?? []).map((p) => p.slug);
    start = {
      kind, project: projects.includes(project) ? project : projects[0] ?? '', specId, orderId, folder,
      settings: null, writer: null, judge: null, preview: null, folders: [], looking: true, error: '', settingsError: '', moved: '', sending: false, seq: 0,
    };
    const mine = start;
    if (kind === 'prompt') start.orderId = orderId || getOrders?.()?.[0]?.id || '';
    fixTarget();
    if (kind === 'spec' && specId && start.specId !== specId) start.moved = text().otherSpec(specId, start.specId);
    drawDialog();
    byId('improve-dialog').showModal();
    try {
      mine.settings = await apiFetch('/v1/improve/settings');
      const pair = mine.settings.strategies.find((s) => s.id === mine.settings.strategy);
      mine.writer = pair?.writer ?? null;
      mine.judge = pair?.judge ?? null;
    } catch (err) {
      mine.settingsError = text().settingsUnread(hubWords(err));
    }
    if (mine !== start) return;
    drawDialog();
    await look();
  }

  function fixTarget() {
    const specs = openSpecs(start.project);
    if (!specs.some((s) => s.id === start.specId)) {
      start.specId = specs[0]?.id ?? '';
      start.folder = '';
      start.folders = [];
    }
  }

  /* Asks the hub what this run would do. */
  async function look() {
    const mine = start;
    const turn = ++mine.seq;
    const target = mine.kind === 'spec' ? mine.specId : mine.orderId;
    mine.preview = null;
    mine.error = '';
    mine.notStarted = '';
    mine.looking = Boolean(mine.project && target);
    drawFacts();
    if (!mine.looking) return;
    let preview = null;
    let error = '';
    try {
      if (mine.kind === 'prompt') await savePrompt?.(mine.orderId);
      const q = new URLSearchParams({ kind: mine.kind, project: mine.project, [mine.kind === 'spec' ? 'spec_id' : 'order_id']: target });
      if (mine.kind === 'spec' && mine.folder) q.set('folder', mine.folder);
      preview = await apiFetch(`/v1/improve/preview?${q}`, { timeoutMs: PREVIEW_TIMEOUT_MS });
    } catch (err) {
      error = text().problem(hubWords(err));
    }
    if (mine !== start || turn !== mine.seq) return;
    mine.preview = preview;
    mine.looking = false;
    mine.error = error;
    if (mine.kind === 'spec' && preview) {
      mine.folder = preview.folder || mine.folder;
      mine.folders = preview.folders ?? [];
    }
    drawDialog();
  }

  const option = (value, words, attrs = {}) => el('option', { value, ...attrs }, words);

  function select(id, label, value, options, onChange, hint) {
    const node = el('select', { id, class: 'text-input', 'aria-describedby': hint ? `${id}-hint` : undefined, onChange: (e) => onChange(e.target.value) }, ...options);
    node.value = value;
    return el('div', { class: 'mission-field' }, el('label', { for: id, class: 'field-label' }, label), node, hint ? el('span', { id: `${id}-hint`, class: 'mono-meta' }, hint) : null);
  }

  const kindRadio = (value, words) => {
    const node = el('input', {
      type: 'radio', name: 'improve-kind', id: `improve-kind-${value}`, value, autofocus: start.kind === value ? '' : undefined,
      onChange: () => {
        start.kind = value;
        start.folder = '';
        start.folders = [];
        start.moved = '';
        if (value === 'prompt' && !start.orderId) start.orderId = getOrders?.()?.[0]?.id ?? '';
        drawDialog();
        return look();
      },
    });
    node.checked = start.kind === value;
    return el('label', { class: 'improve-radio', for: `improve-kind-${value}` }, node, ` ${words}`);
  };

  function drawDialog() {
    const t = text();
    byId('improve-dialog-title').textContent = t.title;
    const held = document.activeElement?.id;
    factsNode = el('div', { class: 'improve-dialog-facts' });
    setChildren(byId('improve-dialog-body'), el('form', { class: 'answer-form', onSubmit: begin },
      el('fieldset', { class: 'improve-fieldset' }, el('legend', { class: 'field-label' }, t.what), kindRadio('spec', t.aSpec), kindRadio('prompt', t.aPrompt)),
      select('improve-project', t.project, start.project, (getProjects?.() ?? []).map((p) => option(p.slug, p.name || p.slug)), (value) => {
        start.project = value;
        start.moved = '';
        fixTarget();
        drawDialog();
        return look();
      }, t.projectHint),
      ...(start.kind === 'spec' ? specFields(t) : promptFields(t)),
      ...pairFields(t),
      factsNode,
      el('div', { class: 'order-editor-actions' },
        el('button', { type: 'submit', id: 'improve-start', class: 'btn btn-primary', disabled: start.sending }, start.sending ? t.starting : t.start),
        el('button', { type: 'button', id: 'improve-cancel', class: 'btn btn-quiet', onClick: () => byId('improve-dialog').close() }, t.cancel))));
    drawFacts();
    if (held?.startsWith('improve-')) byId(held)?.focus();
  }

  function specFields(t) {
    const specs = openSpecs(start.project);
    if (!specs.length) return [el('p', { class: 'check-note' }, t.noSpecs)];
    const { folders } = start;
    return [
      select('improve-spec', t.spec, start.specId, specs.map((s) => option(s.id, `${s.id} · ${clean(s.title)}`)), (value) => {
        start.specId = value;
        start.folder = '';
        start.folders = [];
        start.moved = '';
        drawDialog();
        return look();
      }),
      folders.length ? select('improve-folder', t.checkout, start.folder,
        folders.map((f) => option(f.folder, [f.folder, f.branch, f.step, f.newest].filter(Boolean).map(clean).join(' · '))), (value) => {
          start.folder = value;
          return look();
        }) : null,
    ];
  }

  function promptFields(t) {
    const orders = getOrders?.() ?? [];
    if (!orders.length) return [el('p', { class: 'check-note' }, t.noOrders)];
    return [select('improve-prompt', t.prompt, start.orderId, orders.map((o) => option(o.id, clean(o.name))), (value) => {
      start.orderId = value;
      return look();
    })];
  }

  function pairFields(t) {
    if (!start.settings) return [];
    const options = () => start.settings.models.map((m) => option(keyOf(m),
      `${nameOfModel(m)} · ${m.company}${m.available ? '' : ` · ${t.notAvailable(m.hint)}`}`, { disabled: !m.available }));
    const pick = (who) => (value) => {
      start[who] = start.settings.models.find((m) => keyOf(m) === value) ?? start[who];
      drawFacts();
    };
    return [
      select('improve-writer', t.writer, keyOf(start.writer), options(), pick('writer')),
      select('improve-judge', t.judge, keyOf(start.judge), options(), pick('judge'), t.pairHint),
    ];
  }

  function drawFacts() {
    const t = text();
    const p = start.preview;
    const models = [start.writer, start.judge];
    const ready = p && !p.problem;
    const facts = [
      [t.writes, nameOfModel(start.writer)], [t.judges, nameOfModel(start.judge)], [t.goesTo, companiesOf(models, t.and), 'companies'],
      ...(ready ? [
        [t.calls, t.atMost(p.calls, p.max_calls)], [t.money, t.moneyIs],
        [t.decisions, [String(p.cases), p.left_out && t.leftOut(p.left_out), p.held_back && t.heldBack(p.held_back)].filter(Boolean).join(' · ')],
        [t.extra, roundsLine(t, p.rounds)],
        [t.golden, start.kind === 'prompt' ? t.goldenSent(p.golden, p.golden_left_out) : ''],
        [t.folder, p.folder], [t.file, p.file], [t.extraFile, p.extra_file],
      ] : []),
    ].filter(([, value]) => value);
    const problem = [start.settingsError, start.notStarted, start.error || (p?.problem ? t.problem(hubSays(p.problem)) : '')]
      .filter(Boolean).map((said) => (/[.!?…]$/.test(said) ? said : `${said}.`)).join(' ');
    const building = ready && p.folders?.find((f) => f.folder === p.folder)?.building;
    setChildren(factsNode, start.moved ? el('p', { class: 'check-note' }, start.moved) : null, factList(facts), building ? el('p', { class: 'check-note' }, t.building) : null,
      el('p', { class: problem ? 'form-error' : 'mono-meta', role: 'status' }, problem || (start.looking ? t.looking : '')));
  }

  async function begin(e) {
    e.preventDefault();
    const mine = start;
    if (mine.sending) return;
    const target = mine.kind === 'spec' ? mine.specId : mine.orderId;
    if (!mine.project || !target) {
      mine.error = text().choose;
      drawFacts();
      return;
    }
    // Nothing is sent before the owner could read what it is.
    if (!mine.settings || !mine.preview || mine.preview.problem) {
      if (mine.settings && !mine.error && !mine.preview?.problem) mine.error = text().wait;
      drawFacts();
      return;
    }
    const model = (m) => (m ? { provider: m.provider, model: m.model } : undefined);
    mine.sending = true;
    mine.error = '';
    mine.notStarted = '';
    drawDialog();
    try {
      if (mine.kind === 'prompt') await savePrompt?.(target);
      const got = await post('/v1/improve/runs', {
        kind: mine.kind, project: mine.project, [mine.kind === 'spec' ? 'spec_id' : 'order_id']: target,
        folder: mine.kind === 'spec' && mine.folder ? mine.folder : undefined, writer: model(mine.writer), judge: model(mine.judge),
      });
      if (mine === start) byId('improve-dialog').close();
      form = null;
      picked = '';
      chosen = got.run.id;
      say('');
      showRuns();
      await load();
    } catch (err) {
      mine.notStarted = text().startFailed(hubWords(err)); // apart from what a preview says
    }
    mine.sending = false;
    if (mine === start && byId('improve-dialog').open) drawDialog();
    else if (mine.notStarted) {
      say(mine.notStarted);
      showRuns();
    }
  }

  return {
    /** The one node the runs are drawn into; it stays the same over every redraw. */
    view: () => root,
    draw,
    load,
    onHubEvent,
    openDialog,
    isLoaded: () => runs !== null,
  };
}
