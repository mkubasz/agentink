/* What the hub knows about a spec's gate rows, as the spec's window shows it. The
   answers have the shapes of SpecChecks and CheckRefusal in internal/platform/api/types.go. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

import { all, button, el, installDocument } from './small-document.mjs';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const { createSpecChecksController, refusalLine, refusalView } = await import('../assets/app/spec-checks.js');
const { createSpecDialogController } = await import('../assets/app/spec-dialog.js');
const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');

const FOLDER = '/work/shop';
const AT = '2026-12-24T10:00:00Z';
const row = (id, over = {}) => ({
  id, behaviour: `The shop shows ${id}`, where: 'local', place: 'local', command: `\`just ${id}\``, run: `just ${id}`,
  runnable: true, identity: `words-of-${id}`, state: 'not run', ...over,
});
const result = (over = {}) => ({ basis: 'ran', result_id: 'R1', folder: FOLDER, at: AT, ...over });
const ROWS = [
  row('G1', result({ state: 'confirmed', tail: 'ok  shop  0.1s' })),
  row('G2', result({ state: 'failed', exit_code: 1, tail: 'FAIL: the door is shut' })),
  row('G3', result({ state: 'stale', last: 'confirmed', changed_files: ['app.txt'] })),
  row('G4'),
];
const checks = (over = {}) => ({
  project: 'shop', spec_id: 'INK-7', folder: FOLDER, fingerprint: 'aaa', ignore: ['docs/specs/'], rows: ROWS,
  settings: { gate_command: 'just gate', owner_places: ['paid'] }, accepted_at: AT, ...over,
});

const settled = () => new Promise((done) => setImmediate(done));

/* A window on a spec whose hub gives `answers` in turn, the last one again and again. */
async function open(t, answers, { lang = 'en', post, report } = {}) {
  const byId = installDocument(t, lang);
  const calls = [];
  const asked = [];
  const list = [answers].flat();
  const ctrl = createSpecChecksController({
    el,
    renderInlineMarkdown: (text) => [String(text)],
    openQuestionDialog: (id) => asked.push(id),
    apiFetch: async (url, options = {}) => {
      calls.push({ url, method: options.method ?? 'GET', body: options.body ? JSON.parse(options.body) : undefined });
      if (options.method === 'POST') return post(calls.at(-1));
      if (url.endsWith('/review-report')) {
        if (report instanceof Error) throw report;
        return report;
      }
      const next = list.length > 1 ? list.shift() : list[0];
      if (next instanceof Error) throw next;
      return next;
    },
  });
  byId('spec-dialog').open = true;
  await ctrl.show('shop', 'INK-7', Boolean(report));
  const root = byId('s-checks');
  return {
    ctrl, calls, asked, root,
    note: () => byId('s-checks-note').textContent,
    text: () => root.textContent,
    row: (id) => all(root, (n) => n.dataset.row === id)[0],
    posts: () => calls.filter((c) => c.method === 'POST'),
    reads: () => calls.filter((c) => c.method === 'GET').length,
  };
}

const input = (root) => all(root, (n) => n.tagName === 'INPUT')[0];
const form = (root) => all(root, (n) => n.tagName === 'FORM')[0];

/* Opens the row's form, writes the reason and sends it with one of its buttons. */
async function pass(w, id, reason, outcome = 'confirmed') {
  if (!form(w.row(id))) button(w.row(id), 'Give my own result').listeners.click();
  const f = form(w.row(id));
  const field = input(f);
  field.value = reason;
  field.listeners.input?.({ target: field });
  await button(f, outcome === 'failed' ? 'It does not work' : 'It works').listeners.click();
  await settled();
}

const refused = (status, error) => Object.assign(new Error(error), { status, body: { error } });

/* ---- what a row says ---- */

test('every row says its state in words, what it rests on and the folder', async (t) => {
  const w = await open(t, checks());
  assert.equal(w.calls[0].url, '/v1/projects/shop/specs/INK-7/checks');
  for (const [id, state] of [['G1', /confirmed/], ['G2', /failed/], ['G3', /stale.*last: confirmed/], ['G4', /not run/]]) {
    assert.match(w.row(id).textContent, state, id);
    assert.match(w.row(id).textContent, new RegExp(`The shop shows ${id}`));
  }
  for (const id of ['G1', 'G2', 'G3']) {
    assert.match(w.row(id).textContent, /its command ran/);
    assert.ok(w.row(id).textContent.includes(FOLDER), id);
  }
  assert.doesNotMatch(w.row('G4').textContent, /its command ran/);
  assert.match(w.row('G2').textContent, /exit code 1/);
  assert.match(w.row('G2').textContent, /the door is shut/);
});

test('the same in Polish', async (t) => {
  const w = await open(t, checks(), { lang: 'pl' });
  for (const [id, state] of [['G1', /potwierdzone/], ['G2', /nie przeszło/], ['G3', /nieaktualne.*ostatnio: potwierdzone/], ['G4', /nieuruchomione/]]) {
    assert.match(w.row(id).textContent, state, id);
  }
  assert.match(w.row('G1').textContent, /komenda uruchomiona/);
});

test('what somebody saw and what the owner said are not called a run', async (t) => {
  const w = await open(t, checks({ rows: [
    row('G1', result({ state: 'confirmed', basis: 'seen', tail: 'the sign is lit', evidence: [{ path: '.agentink/evidence/INK-7/sign.png', size: 2048, sha256: 'ab' }] })),
    row('G2', result({ state: 'confirmed', basis: 'owner', tail: 'I bought bread' })),
  ] }));
  assert.match(w.row('G1').textContent, /seen, with evidence.*the sign is lit/);
  assert.match(w.row('G1').textContent, /\.agentink\/evidence\/INK-7\/sign\.png \(2 KB\)/);
  assert.match(w.row('G2').textContent, /the owner’s word.*I bought bread/);
  for (const id of ['G1', 'G2']) assert.doesNotMatch(w.row(id).textContent, /command ran|exit code/);
});

test('a confirmed row claims no more than its command passing on this code', async (t) => {
  const w = await open(t, checks());
  const pill = all(w.row('G1'), (n) => n.dataset.state === 'confirmed')[0];
  assert.equal(pill.getAttribute('title'), 'Its command passed on this code');
});

test('a stale row names the files that changed, how many more, or that nobody knows', async (t) => {
  const stale = (over) => row('G1', result({ state: 'stale', last: 'failed', ...over }));
  let w = await open(t, checks({ rows: [stale({ changed_files: ['a.go', 'b.go'], changed_more: 7 })] }));
  assert.match(w.row('G1').textContent, /last: failed/);
  assert.match(w.row('G1').textContent, /changed since: a\.go, b\.go and 7 more/);
  w = await open(t, checks({ rows: [stale({ changed_unknown: true })] }));
  assert.match(w.row('G1').textContent, /which files changed is no longer known/);
});

test('history stands beside the state and does not replace it', async (t) => {
  const w = await open(t, checks({ rows: [
    row('G1', result({ state: 'confirmed', caught: true })),
    row('G2', result({ state: 'failed', unsteady: true })),
    row('G3', { edited: true }),
    row('G4', result({ state: 'confirmed' })),
  ] }));
  assert.match(w.row('G1').textContent, /confirmed.*caught: it failed before it was confirmed/);
  assert.match(w.row('G2').textContent, /failed.*unsteady: it passed and failed on the same code/);
  assert.match(w.row('G3').textContent, /not run.*edited after the plan was accepted/);
  assert.doesNotMatch(w.row('G4').textContent, /caught|unsteady|edited/);
});

test('the plan says when it was accepted and which rows went', async (t) => {
  let w = await open(t, checks({ dropped: ['G8', 'G9'] }));
  assert.match(w.text(), /Plan accepted/);
  assert.match(w.text(), /no longer in the plan: G8, G9/);
  w = await open(t, checks({ accepted_at: undefined }));
  assert.match(w.text(), /No accepted plan/);
  assert.doesNotMatch(w.text(), /no longer in the plan/);
  w = await open(t, checks({ accepted_at: undefined, plan_waiver: { row: 'plan', question_id: 'q1', state: 'waived', answered_at: AT } }));
  assert.match(w.text(), /The owner lets this spec go on without a plan/);
});

test('a waiver says where the question stands, and one that waits opens it', async (t) => {
  const waiver = (state, over = {}) => ({ row: 'G1', question_id: `q-${state}`, state, why: 'no printer here', asked_at: AT, ...over });
  const w = await open(t, checks({ rows: [
    row('G1', { waiver: waiver('waiting') }),
    row('G2', { state: 'waived', last: 'failed', at: AT, changed_files: ['app.txt'], waiver: waiver('waived', { answered_at: AT }) }),
    row('G3', { waiver: waiver('refused', { answered_at: AT }) }),
  ] }));
  assert.match(w.row('G1').textContent, /not run.*no printer here/);
  button(w.row('G1'), 'Answer the question').listeners.click();
  assert.deepEqual(w.asked, ['q-waiting']);
  assert.match(w.row('G2').textContent, /waived by the owner/);
  assert.match(w.row('G2').textContent, /last: failed/);
  assert.match(w.row('G2').textContent, /changed since: app\.txt/);
  assert.match(w.row('G3').textContent, /the owner wants it checked/);
  assert.equal(button(w.row('G3'), 'Answer the question'), undefined);
});

test('a closed spec shows what it was closed with, and takes no result', async (t) => {
  const w = await open(t, checks({ closed: true, rows: [row('G1', { state: 'confirmed', basis: 'ran', at: AT })] }));
  assert.match(w.text(), /as they stood when the spec was closed/);
  assert.match(w.row('G1').textContent, /confirmed/);
  assert.equal(button(w.row('G1'), 'Give my own result'), undefined);
});

test('a spec with no rows and a hub that cannot read them are said, not left empty', async (t) => {
  let w = await open(t, checks({ rows: [], accepted_at: undefined }));
  assert.match(w.text(), /has no gate rows/);
  w = await open(t, refused(400, 'specflow: not a checkout'));
  assert.match(w.text(), /could not be read: specflow: not a checkout/);
});

/* ---- the owner's own result ---- */

test('a result of the owner needs a reason', async (t) => {
  const w = await open(t, checks(), { post: () => assert.fail('sent') });
  await pass(w, 'G3', '   ');
  assert.equal(w.posts().length, 0);
  assert.match(w.row('G3').textContent, /Say why/);
  assert.equal(input(w.row('G3')).getAttribute('aria-invalid'), 'true');
  assert.equal(input(w.row('G3')).getAttribute('maxlength'), '500');
});

test('it is sent for the row and the code on the screen, and read back', async (t) => {
  const after = checks({ rows: ROWS.map((r) => (r.id === 'G3' ? row('G3', result({ state: 'confirmed', basis: 'owner', tail: 'I looked' })) : r)) });
  const w = await open(t, [checks(), after], { post: () => after.rows[2] });
  await pass(w, 'G3', ' I looked ');
  assert.deepEqual(w.posts(), [{
    url: '/v1/projects/shop/specs/INK-7/checks/G3/pass', method: 'POST',
    body: { folder: FOLDER, fingerprint: 'aaa', identity: 'words-of-G3', outcome: 'confirmed', reason: 'I looked' },
  }]);
  assert.match(w.row('G3').textContent, /confirmed.*the owner’s word.*I looked/);
  assert.equal(form(w.row('G3')), undefined);
  assert.match(w.note(), /G3/);
});

test('Enter in the reason says nothing about the outcome, so nothing is sent', async (t) => {
  const w = await open(t, checks(), { post: () => assert.fail('sent') });
  button(w.row('G1'), 'Give my own result').listeners.click();
  const field = input(w.row('G1'));
  field.value = 'the door is shut';
  field.listeners.input({ target: field });
  let kept = false;
  await form(w.row('G1')).listeners.submit({ preventDefault() { kept = true; }, submitter: null });
  await settled();
  assert.ok(kept, 'the page is not left');
  assert.equal(w.posts().length, 0);
  assert.match(w.row('G1').textContent, /Choose “It works” or “It does not work”/);
  assert.equal(input(w.row('G1')).value, 'the door is shut');
  assert.equal(input(w.row('G1')).getAttribute('aria-invalid'), 'false', 'the reason itself is fine');
  assert.equal(all(w.row('G1'), (n) => n.getAttribute?.('type') === 'submit').length, 0);
});

test('the owner can also say that it does not work', async (t) => {
  const w = await open(t, checks(), { post: () => ROWS[1] });
  await pass(w, 'G1', 'the door is shut', 'failed');
  assert.equal(w.posts()[0].body.outcome, 'failed');
});

test('when the code changed under the window the rows are read again and the reason is kept', async (t) => {
  let answer = () => { throw refused(409, 'recordcheck: the code changed since it was looked at: look again'); };
  const w = await open(t, [checks(), checks({ fingerprint: 'bbb' })], { post: () => answer() });
  await pass(w, 'G4', 'I looked');
  assert.equal(w.reads(), 2);
  assert.match(w.row('G4').textContent, /changed in the meantime.*look again/i);
  assert.equal(input(w.row('G4')).value, 'I looked');
  answer = () => ROWS[0];
  await pass(w, 'G4', 'I looked again');
  assert.equal(w.posts()[1].body.fingerprint, 'bbb');
});

test('any other refusal is shown and nothing is read again', async (t) => {
  const w = await open(t, checks(), { post: () => { throw refused(403, 'only on this machine'); } });
  await pass(w, 'G4', 'I looked');
  assert.match(w.row('G4').textContent, /only on this machine/);
  assert.equal(input(w.row('G4')).value, 'I looked');
  assert.equal(w.reads(), 1);
});

test('two clicks send one result', async (t) => {
  let done;
  const w = await open(t, checks(), { post: () => new Promise((ok) => { done = () => ok(ROWS[0]); }) });
  button(w.row('G4'), 'Give my own result').listeners.click();
  const f = form(w.row('G4'));
  input(f).value = 'I looked';
  const send = () => button(f, 'It works').listeners.click();
  const both = [send(), send()];
  await settled();
  done();
  await Promise.all(both);
  assert.equal(w.posts().length, 1);
});

test('a spec that was closed under the open form says that nothing was kept', async (t) => {
  const closed = checks({ closed: true });
  let w = await open(t, [checks(), closed]);
  button(w.row('G4'), 'Give my own result').listeners.click();
  document.activeElement = null; // as when the field that held it is gone
  await w.ctrl.refresh(true);
  assert.equal(all(w.root, (n) => n.tagName === 'FORM').length, 0);
  assert.match(w.note(), /closed.*nothing was kept/);
  assert.equal(document.activeElement?.dataset.place, 'details G4');
  w.ctrl.onHubEvent({ project: 'shop', subject: 'spec/INK-7' });
  await settled();
  assert.equal(w.reads(), 5, 'the rows once, then the rows and the report twice: no form holds a read back');

  w = await open(t, [checks(), closed]);
  button(w.row('G4'), 'Give my own result').listeners.click();
  const elsewhere = el('button');
  elsewhere.focus();
  await w.ctrl.refresh(true);
  assert.equal(document.activeElement, elsewhere, 'the focus is not taken from where the owner is');

  w = await open(t, [checks(), closed], { post: () => { throw refused(409, 'recordcheck: the spec is closed'); } });
  await pass(w, 'G4', 'I looked');
  assert.equal(all(w.root, (n) => n.tagName === 'FORM').length, 0);
  assert.match(w.note(), /closed.*nothing was kept/);
});

test('a result on its way when the spec closes ends in what became of it', async (t) => {
  for (const [answer, says] of [
    [(ok) => ok(ROWS[3]), /Your result for G4 is kept/],
    [(_, no) => no(refused(500, 'disk full')), /disk full.*closed/],
  ]) {
    let end;
    const w = await open(t, [checks(), checks({ closed: true })], { post: () => new Promise((ok, no) => { end = () => answer(ok, no); }) });
    const sent = pass(w, 'G4', 'I looked');
    await settled();
    await w.ctrl.refresh(true);
    end();
    await sent;
    await settled();
    assert.equal(all(w.root, (n) => n.tagName === 'FORM').length, 0);
    assert.match(w.note(), says);
  }
});

/* ---- staying current ---- */

test('a result from elsewhere is read, for this spec and while the window is open', async (t) => {
  const w = await open(t, checks());
  const hear = async (msg) => { w.ctrl.onHubEvent(msg); await settled(); };
  await hear({ project: 'shop', subject: 'spec/INK-7' });
  assert.equal(w.reads(), 2);
  await hear({ project: 'shop', subject: 'question/q1' });
  assert.equal(w.reads(), 3);
  await hear({ project: 'shop', subject: 'spec/INK-8' });
  await hear({ project: 'bakery', subject: 'spec/INK-7' });
  document.getElementById('spec-dialog').open = false;
  await hear({ project: 'shop', subject: 'spec/INK-7' });
  assert.equal(w.reads(), 3);
});

test('many results at once are read once more, not once each', async (t) => {
  const w = await open(t, checks());
  for (let i = 0; i < 9; i++) w.ctrl.onHubEvent({ project: 'shop', subject: 'spec/INK-7' });
  await settled();
  await settled();
  assert.equal(w.reads(), 3);
});

test('a form the owner is writing in is not redrawn under their hands', async (t) => {
  const w = await open(t, [checks(), checks({ fingerprint: 'bbb' })]);
  button(w.row('G4'), 'Give my own result').listeners.click();
  const field = input(w.row('G4'));
  w.ctrl.onHubEvent({ project: 'shop', subject: 'spec/INK-7' });
  await settled();
  assert.equal(input(w.row('G4')), field);
  assert.match(w.note(), /changed/);
  button(w.row('G4'), 'Cancel').listeners.click();
  await settled();
  assert.equal(form(w.row('G4')), undefined);
  assert.equal(w.reads(), 2);
});

test('a slow answer about one spec is not drawn over another', async (t) => {
  const byId = installDocument(t, 'en');
  const waiting = [];
  const ctrl = createSpecChecksController({
    el, renderInlineMarkdown: (s) => [String(s)], openQuestionDialog() {},
    apiFetch: (url) => new Promise((ok) => waiting.push([url, ok])),
  });
  byId('spec-dialog').open = true;
  const first = ctrl.show('shop', 'INK-7');
  const second = ctrl.show('shop', 'INK-8');
  assert.deepEqual(waiting.map(([url]) => url), ['/v1/projects/shop/specs/INK-7/checks', '/v1/projects/shop/specs/INK-8/checks']);
  waiting[1][1](checks({ spec_id: 'INK-8', rows: [row('H1')] }));
  waiting[0][1](checks());
  await Promise.all([first, second]);
  assert.match(byId('s-checks').textContent, /H1/);
  assert.doesNotMatch(byId('s-checks').textContent, /G1/);
});

/* app.js runs only as a whole page, so its listeners are read as text. */
test('the panel hears that rows changed, and that a question about one was answered', () => {
  const app = readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  const listened = /for \(const evt of \[([^\]]*'spec_checks_changed'[^\]]*)\]\)/.exec(app)?.[1] ?? '';
  for (const type of ['spec_checks_changed', 'SpecChanged', 'AnswerConfirmed', 'QuestionWithdrawn']) {
    assert.ok(DEFAULT_HUB_EVENTS.includes(type), type);
    assert.ok(listened.includes(`'${type}'`), `app.js listens to ${type}`);
  }
});

/* ---- the report on the reviews ---- */

const REPORT = {
  project: 'shop', spec_id: 'INK-7',
  rounds: [
    { round: 1, scope: 'full', model: 'opus', at: AT, blocks: 1, should: 4, notes: 0 },
    { round: 2, scope: 'delta', model: 'sonnet', at: AT, blocks: 0, should: 0, notes: 3 },
  ],
  blocks: 1, should: 4, notes: 3, right: 5, wrong: 2, open: 1, clean_at: AT, missed: ['G2', 'G6'],
};
const closed = () => checks({ closed: true });

test('a closed spec says what its reviews found, how much was right and what they missed', async (t) => {
  const w = await open(t, closed(), { report: REPORT });
  assert.deepEqual(w.calls.map((c) => c.url), ['/v1/projects/shop/specs/INK-7/checks', '/v1/projects/shop/specs/INK-7/review-report']);
  assert.match(w.text(), /What the reviews were worth/);
  assert.match(w.text(), /Round 1: 1 blocks, 4 should, 0 notes.*full · opus/);
  assert.match(w.text(), /Round 2: 0 blocks, 0 should, 3 notes.*delta · sonnet/);
  assert.match(w.text(), /right 5 · wrong 2 · still open 1/);
  assert.match(w.text(), /Failed after a clean round: G2, G6/);
});

test('the same in Polish, and other words when nothing was missed or no round was clean', async (t) => {
  let w = await open(t, closed(), { report: REPORT, lang: 'pl' });
  assert.match(w.text(), /Runda 1: blokujących 1, do poprawy 4, uwag 0.*pełna · opus/);
  assert.match(w.text(), /trafnych 5 · nietrafnych 2 · otwartych 1/);
  assert.match(w.text(), /Nie przeszło po czystej rundzie: G2, G6/);
  w = await open(t, closed(), { report: { ...REPORT, missed: undefined } });
  assert.match(w.text(), /Nothing failed after a clean round/);
  w = await open(t, closed(), { report: { ...REPORT, missed: undefined, clean_at: undefined } });
  assert.match(w.text(), /No round ended clean/);
  assert.doesNotMatch(w.text(), /Nothing failed/);
});

test('with no round handed over it says so and counts nothing', async (t) => {
  const w = await open(t, closed(), { report: { project: 'shop', spec_id: 'INK-7', rounds: [], blocks: 0, should: 0, notes: 0, right: 0, wrong: 0, open: 0 } });
  assert.match(w.text(), /No review round was handed over/);
  assert.doesNotMatch(w.text(), /right|blocks|clean round/);
});

test('a report that cannot be read leaves the rows, and rows that cannot be read leave the report', async (t) => {
  let w = await open(t, closed(), { report: refused(500, 'the disk is full') });
  assert.match(w.row('G1').textContent, /confirmed/);
  assert.match(w.text(), /reviews could not be read: the disk is full/);
  w = await open(t, refused(400, 'not a checkout'), { report: REPORT });
  assert.match(w.text(), /rows could not be read: not a checkout/);
  assert.match(w.text(), /right 5/);
});

test('the report on one spec is gone as soon as another is opened', async (t) => {
  const w = await open(t, closed(), { report: REPORT });
  const next = w.ctrl.show('shop', 'INK-8', false);
  assert.doesNotMatch(w.text(), /right 5/);
  await next;
  assert.doesNotMatch(w.text(), /right 5/);
});

test('a spec that is still being built is not asked for its report', async (t) => {
  const w = await open(t, checks());
  assert.equal(w.reads(), 1);
  assert.doesNotMatch(w.text(), /review/i);
});

/* ---- a refused move ---- */

const REFUSAL = {
  error: 'INK-7 -> QA needs 1 plan correction and 1 more result', guard: 'require_current_checks',
  missing: [
    { row: 'plan', why: 'line 9: task 2 is not ticked' },
    { row: 'gate', state: 'stale', last: 'confirmed', at: AT, changed_files: ['app.txt', 'justfile'], changed_more: 3 },
  ],
  fix: ['finish task 2 and tick it', 'ink check run INK-7 gate'],
};

test('a refused move names what is missing and how to get it', (t) => {
  installDocument(t, 'en');
  const view = el('div', {}, ...refusalView(el, REFUSAL));
  assert.match(view.textContent, /needs 1 plan correction and 1 more result/);
  assert.match(view.textContent, /plan: line 9: task 2 is not ticked/);
  assert.match(view.textContent, /gate: stale, last: confirmed.*changed since: app\.txt, justfile and 3 more/);
  assert.match(view.textContent, /ink check run INK-7 gate/);
  assert.equal(refusalView(el, { error: 'the spec changed' }), null);
  assert.equal(refusalView(el, null), null);
});

test('where there is one line, a long refusal is cut and says so', (t) => {
  installDocument(t, 'en');
  const line = (missing) => refusalLine({ message: 'refused', body: { missing } });
  const row = (id, files, more) => ({ row: id, state: 'stale', changed_files: files, changed_more: more });

  assert.equal(line([row('G1', ['a', 'b'], 1), row('G2'), row('G3')]), 'refused (G1: stale, changed since: a, b and 1 more; G2: stale; G3: stale)');
  assert.equal(line([row('G1', ['a', 'b', 'c', 'd'], 1), row('G2'), row('G3'), row('G4'), row('G5')]),
    'refused (G1: stale, changed since: a, b and 3 more; G2: stale; G3: stale and 2 more)');
  assert.equal(refusalLine({ message: 'offline' }), 'offline');
});

test('a spec closed from its open window shows its report at once', async (t) => {
  installDocument(t, 'en');
  const again = [];
  let stage = { id: 'qa', label: 'QA', allowed_statuses: ['doing'] };
  const ctrl = createSpecDialogController({
    state: {}, el, showBanner: assert.fail, refreshAll: async () => {},
    workflowForProject: () => ({ stages: [stage] }), findWorkflowStage: () => stage, stageAllowedStatuses: () => ['doing'],
    visibleSpecTags: () => [], renderInlineMarkdown: (s) => [String(s)], renderMarkdown: (s) => [String(s)],
    openQuestionDialog() {}, openCodeInCodeMirror() {},
    specChecks: { show: async () => {}, refresh: async (...done) => { again.push(done); } },
    apiFetch: async (_url, options) => {
      if (options?.method === 'POST') assert.equal(options.timeoutMs, 30_000);
      if (options?.method === 'POST') stage = { id: 'done', label: 'Done', allowed_statuses: ['done'], terminal: true };
      return { project: 'shop', id: 'INK-7', title: 'A shop', step: stage.id, column: stage.label, status: 'doing', spec_hash: 'h', path: 'docs/specs/INK-7.md' };
    },
  });
  await ctrl.openSpecDialog('shop', 'INK-7');
  await ctrl.submitSpecMove({ preventDefault() {} });
  assert.deepEqual(again, [[true]]);
});

test('rows read again after the close bring the report with them', async (t) => {
  const w = await open(t, checks());
  await w.ctrl.refresh(true);
  assert.ok(w.calls.some((c) => c.url.endsWith('/review-report')));
});

test('the window of the spec shows that refusal, and reads its rows when it opens', async (t) => {
  const byId = installDocument(t, 'en');
  const shown = [];
  let stage = { id: 'developer', label: 'Developer', allowed_statuses: ['doing'] };
  let status = 'doing';
  const wf = { stages: [stage] };
  const ctrl = createSpecDialogController({
    state: {}, el, showBanner: assert.fail, refreshAll: async () => {},
    workflowForProject: () => wf, findWorkflowStage: () => stage, stageAllowedStatuses: () => ['doing'],
    visibleSpecTags: () => [], renderInlineMarkdown: (s) => [String(s)], renderMarkdown: (s) => [String(s)],
    openQuestionDialog() {}, openCodeInCodeMirror() {},
    specChecks: { show: async (...spec) => { shown.push(spec); } },
    apiFetch: async (_url, options) => {
      if (options?.method === 'POST') throw Object.assign(new Error(REFUSAL.error), { status: 409, body: REFUSAL });
      return { project: 'shop', id: 'INK-7', title: 'A shop', step: 'developer', column: 'Developer', status, spec_hash: 'h', path: 'docs/specs/INK-7.md' };
    },
  });
  await ctrl.openSpecDialog('shop', 'INK-7');
  assert.deepEqual(shown, [['shop', 'INK-7', false]]);
  stage = { id: 'over', label: 'Over', allowed_statuses: ['doing'], terminal: true };
  await ctrl.openSpecDialog('shop', 'INK-7');
  assert.deepEqual(shown.at(-1), ['shop', 'INK-7', true], 'the report belongs to a spec at its last stage');
  stage = wf.stages[0];
  status = 'done';
  await ctrl.openSpecDialog('shop', 'INK-7');
  assert.deepEqual(shown.at(-1), ['shop', 'INK-7', true], 'or to one that says it is done');
  status = 'doing';
  await ctrl.submitSpecMove({ preventDefault() {} });
  assert.equal(byId('s-action-error').hidden, false);
  assert.match(byId('s-action-error').textContent, /ink check run INK-7 gate/);
});
