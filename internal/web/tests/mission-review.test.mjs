/* INK-27: the owner's review of a mission's changes in the panel (ADR 0034).
   The answers have the shapes of internal/platform/api/types.go. */
import test from 'node:test';
import assert from 'node:assert/strict';

import { ApiError } from '../assets/core/http.js';
import {
  commentCounts,
  createBoardShelf,
  createCommentBoard,
  createReviewBar,
  createReviewStore,
  lastReview,
  linesAt,
  localComments,
  missionComments,
  newCommentId,
  oldLineSpot,
  placeOf,
  quoteOf,
  refreshReviews,
  watchReviews,
} from '../assets/app/mission-review.js';
import * as cm from '../assets/vendor/codemirror.min.js';

const SHA = { now: 'a'.repeat(64), old: 'b'.repeat(64), before: 'c'.repeat(64) };

const comment = (over = {}) => ({
  comment_id: '01MAEXPTCEW8VQENTWPM2P8PA0',
  path: 'a.go',
  side: 'new',
  start_line: 2,
  end_line: 2,
  sha256: SHA.now,
  quote: 'two',
  text: 'why?',
  created_at: '2026-12-22T10:00:00Z',
  updated_at: '2026-12-22T10:00:00Z',
  ...over,
});

const reviews = (revision, comments = [], finished = []) => ({
  mission_id: 'M1',
  revision,
  open: comments.length ? { review_id: 'R1', mission_id: 'M1', project: 'p', status: 'open', comments, opened_at: '2026-12-22T10:00:00Z' } : null,
  finished,
});

const sentBack = (over = {}) => ({
  review_id: 'R0',
  mission_id: 'M1',
  project: 'p',
  status: 'finished',
  verdict: 'changes',
  comments: [],
  opened_at: '2026-12-22T09:00:00Z',
  finished_at: '2026-12-22T09:30:00Z',
  ...over,
});

/** A hub that answers from a list, and what it was asked. */
function hub(...answers) {
  const asked = [];
  const request = async (url, options = {}) => {
    asked.push({ url, method: options.method ?? 'GET', body: options.body });
    const next = answers.shift();
    const answer = typeof next === 'function' ? await next() : next;
    if (answer instanceof Error) throw answer;
    return answer;
  };
  return { asked, request };
}

const stale = () => new ApiError('the review has changed', { status: 409 });

/* ---- comments ---- */

test('newCommentId is a ULID that the hub takes', () => {
  assert.match(newCommentId(), /^[0-9A-HJKMNP-TV-Z]{26}$/);
  assert.notEqual(newCommentId(5), newCommentId(5));
  assert.equal(newCommentId(1469918176385, new Uint8Array(16)), '01ARYZ6S410000000000000000');
});

test('quoteOf keeps the commented lines, at most 400 characters and no half of one', () => {
  assert.equal(quoteOf(['one', 'two', 'three', 'four'], 2, 3), 'two\nthree');
  const long = quoteOf(['🌿'.repeat(500)], 1, 1);
  assert.equal([...long].length, 400);
  assert.equal(long, '🌿'.repeat(400));
});

test('commentCounts counts the open review by file', () => {
  const data = reviews(3, [comment(), comment({ comment_id: 'C2' }), comment({ comment_id: 'C3', path: 'b.go' })]);
  assert.deepEqual([...commentCounts(data)], [['a.go', 2], ['b.go', 1]]);
  assert.equal(commentCounts(null).size, 0);
});

test('a comment stands on its own lines in its own version, else where the hub says', () => {
  const file = { sha256: SHA.now, original_sha256: SHA.old, comments: { C2: { start_line: 7, end_line: 8, outdated: true } } };
  assert.deepEqual(placeOf(comment(), file), { start_line: 2, end_line: 2 });
  assert.deepEqual(placeOf(comment({ side: 'old', sha256: SHA.old }), file), { start_line: 2, end_line: 2 });
  assert.deepEqual(placeOf(comment({ comment_id: 'C2', sha256: SHA.before }), file), { start_line: 7, end_line: 8, outdated: true });
  assert.equal(placeOf(comment({ side: 'old' }), file), null, 'the new version is not the old one');
  assert.equal(placeOf(comment({ comment_id: 'C9', sha256: SHA.before }), file), null, 'the hub was asked before the comment came');
});

test('missionComments saves a new comment on the version shown, and new words on the version it was written on', async () => {
  const put = [];
  const written = comment({ sha256: SHA.before, start_line: 40, end_line: 41 });
  const store = { data: () => reviews(1, [written, comment({ comment_id: 'C2', path: 'b.go' })]), put: async (c) => put.push(c), remove: async () => {} };
  const source = missionComments(store, 'a.go', () => ({ sha256: SHA.now, original_sha256: SHA.old, comments: { [written.comment_id]: { start_line: 3, end_line: 4 } } }));

  const [shown, ...rest] = source.list();
  assert.equal(rest.length, 0, 'a comment on another file is not shown here');
  assert.deepEqual([shown.start, shown.end, shown.outdated], [3, 4, false]);
  assert.equal(source.version('new'), SHA.now);
  assert.equal(source.version('old'), SHA.old);

  await source.save({ ...shown, text: 'because' });
  assert.deepEqual(put[0], { ...written, text: 'because' });

  await source.save({ newId: 'C7', side: 'old', start: 1, end: 2, version: SHA.old, quote: 'x\ny', text: 'no' });
  assert.deepEqual(put[1], { comment_id: 'C7', path: 'a.go', side: 'old', start_line: 1, end_line: 2, sha256: SHA.old, quote: 'x\ny', text: 'no' });
});

test('missionComments asks for the file again when it does not know where a comment stands', async () => {
  let revision = 1;
  const store = { data: () => reviews(revision, [comment({ sha256: SHA.before })]) };
  let content = { sha256: SHA.now, original_sha256: SHA.old };
  const source = missionComments(store, 'a.go', () => content);
  let reads = 0;
  const read = async () => {
    reads += 1;
    return 'read';
  };
  assert.deepEqual(source.list(), []);
  await assert.rejects(source.place(async () => { throw new Error('offline'); }), /offline/);
  assert.equal(await source.place(read), 'read', 'a read that failed is tried again');
  assert.equal(await source.place(read), null, 'the hub has said what it knows of this review');
  revision = 2;
  assert.equal(await source.place(read), 'read');
  content = { ...content, comments: { [comment().comment_id]: { start_line: 2, end_line: 2, outdated: true } } };
  revision = 3;
  assert.equal(await source.place(read), null, 'every comment has its place');
  assert.equal(reads, 2);
  assert.equal(source.list()[0].outdated, true);
});

test('comments on code of no mission stay in the page, each on its own file', () => {
  let kept = [];
  const of = (file) => localComments({ list: () => kept, set: (next) => { kept = next; }, file });
  const a = of({ path: '/r/a.go', relPath: 'a.go', title: 'a.go' });
  const snippet = of({ path: '', relPath: '', title: 'snippet 1' });
  a.save({ newId: 'C1', start: 2, end: 3, text: 'why?' });
  snippet.save({ newId: 'C2', start: 1, end: 1, text: 'no' });
  assert.deepEqual(a.list(), [{ id: 'C1', side: 'new', start: 2, end: 3, text: 'why?' }]);
  a.save({ ...a.list()[0], text: 'because' });
  assert.deepEqual(kept.map((c) => [c.relPath || c.title, c.startLine, c.endLine, c.text]), [['a.go', 2, 3, 'because'], ['snippet 1', 1, 1, 'no']]);
  a.remove(kept[0].id);
  assert.deepEqual([a.list().length, snippet.list().length], [0, 1]);
});

/* ---- the store ---- */

test('writes go one after another, each with the revision the last one left', async () => {
  const { asked, request } = hub(reviews(4), reviews(5, [comment()]), reviews(6));
  const store = createReviewStore('M1', { request });
  await Promise.all([store.put(comment()), store.remove(comment().comment_id)]);
  assert.deepEqual(asked.map((a) => `${a.method} ${a.url}`), [
    'GET /v1/missions/M1/reviews',
    `PUT /v1/missions/M1/review/comments/${comment().comment_id}`,
    `DELETE /v1/missions/M1/review/comments/${comment().comment_id}?revision=5`,
  ]);
  assert.deepEqual(asked[1].body, { revision: 4, path: 'a.go', side: 'new', start_line: 2, end_line: 2, sha256: SHA.now, quote: 'two', text: 'why?' });
  assert.equal(store.data().revision, 6);
});

test('a write against an older review reads it again, and the next one goes through', async () => {
  const { asked, request } = hub(reviews(1), stale(), reviews(7), reviews(8, [comment()]));
  const store = createReviewStore('M1', { request });
  await assert.rejects(store.put(comment()), { status: 409 });
  assert.equal(store.data().revision, 7);
  await store.put(comment());
  assert.equal(asked.at(-1).body.revision, 7);
  assert.equal(store.data().revision, 8);
});

test('an answer that a write has overtaken is dropped', async () => {
  let answer;
  const slow = new Promise((resolve) => {
    answer = resolve;
  });
  const { request } = hub(reviews(1), () => slow, reviews(2, [comment()]));
  const store = createReviewStore('M1', { request });
  await store.load();
  const late = store.load();
  await store.put(comment());
  answer(reviews(1));
  await late;
  assert.equal(store.data().revision, 2);
});

test('only an accepted mission is asked to close, and its answer is given back', async () => {
  const done = { review: sentBack({ verdict: 'accept' }), closed: true };
  const { asked, request } = hub(reviews(1), done, reviews(2), done, reviews(3));
  const store = createReviewStore('M1', { request });
  assert.equal((await store.finish({ verdict: 'accept', note: 'good', close: true })).closed, true);
  assert.deepEqual(asked[1], { url: '/v1/missions/M1/review/finish', method: 'POST', body: { revision: 1, verdict: 'accept', note: 'good', close: true } });
  await store.finish({ verdict: 'changes', note: 'redo', close: true });
  assert.equal(asked[3].body.close, false);
});

const lost = () => new Error('the request timed out');

test('a write that the hub took is done, though its answer was lost', async () => {
  const id = comment().comment_id;
  const earlier = sentBack({ verdict: 'accept', note: 'good' });
  const { asked, request } = hub(
    reviews(1, [], [earlier]),
    lost(), reviews(2, [comment()], [earlier]),
    lost(), reviews(3, [], [earlier]),
    lost(), reviews(4, [], [sentBack({ review_id: 'R2', verdict: 'accept', note: 'good' }), earlier]),
  );
  const store = createReviewStore('M1', { request });
  await store.put(comment());
  await store.remove(id);
  assert.equal((await store.finish({ verdict: 'accept', note: 'good' })).review.review_id, 'R2');
  assert.equal(asked.length, 7);
});

test('a write that the hub did not take fails, and the review is read again', async () => {
  const earlier = sentBack({ verdict: 'accept', note: 'good' });
  const next = (over) => reviews(2, [], [sentBack({ review_id: 'R2', verdict: 'accept', note: 'good', ...over }), earlier]);
  for (const [work, after] of [
    [(s) => s.put(comment({ text: 'new words' })), reviews(1, [comment()])],
    [(s) => s.remove(comment().comment_id), reviews(1, [comment()])],
    [(s) => s.finish({ verdict: 'accept', note: 'good' }), reviews(1, [], [earlier])],
    [(s) => s.finish({ verdict: 'accept', note: 'good' }), next({ verdict: 'changes' })],
    [(s) => s.finish({ verdict: 'accept', note: 'good' }), next({ note: 'from another window' })],
    [(s) => s.finish({ verdict: 'accept', note: 'good' }), lost()],
  ]) {
    const { asked, request } = hub(reviews(1, [comment()], [earlier]), lost(), after);
    await assert.rejects(work(createReviewStore('M1', { request })), /timed out/);
    assert.equal(asked.length, 3);
  }
  const { asked, request } = hub(reviews(1), new ApiError('too long', { status: 400 }));
  await assert.rejects(createReviewStore('M1', { request }).put(comment()), { status: 400 });
  assert.equal(asked.length, 2, 'a refusal is an answer');
  const other = hub(reviews(1), stale(), reviews(2, [], [sentBack({ review_id: 'R2', verdict: 'accept', note: '' })]));
  await assert.rejects(createReviewStore('M1', { request: other.request }).finish({ verdict: 'accept', close: true }), { status: 409 }, 'another window accepted it, and closed nothing');
});

test('a write that a newer read shows is done, though its own read failed or is older', async () => {
  for (const own of [(read) => read.reject(lost()), (read) => read.resolve(reviews(1))]) {
    const reads = [];
    const request = async (url, { method = 'GET' } = {}) => {
      if (method !== 'GET') throw lost();
      reads.push(Promise.withResolvers());
      return reads.at(-1).promise;
    };
    const store = createReviewStore('M1', { request });
    const finish = store.finish({ verdict: 'accept', note: 'good' });
    await new Promise(setImmediate);
    reads[0].resolve(reviews(1));
    await new Promise(setImmediate);
    void store.load();
    reads[2].resolve(reviews(2, [], [sentBack({ review_id: 'R2', verdict: 'accept', note: 'good' })]));
    await new Promise(setImmediate);
    own(reads[1]);
    assert.equal((await finish).review.review_id, 'R2');
  }
});

test('a write is not done because the review said so before it', async () => {
  const { request } = hub(reviews(1, [comment({ text: 'A' })]), lost(), lost(), lost(), lost());
  const store = createReviewStore('M1', { request });
  await assert.rejects(store.put(comment({ text: 'B' })), /timed out/);
  await assert.rejects(store.put(comment({ text: 'A' })), /timed out/, 'the hub may hold B by now');
});

test('a mission whose close got no answer is not said to be closed', async () => {
  const landed = reviews(2, [], [sentBack({ review_id: 'R2', verdict: 'accept', note: '' })]);
  for (const [close, unknown] of [[true, true], [false, false]]) {
    const { request } = hub(reviews(1), lost(), landed);
    const { closed, close_unknown } = await createReviewStore('M1', { request }).finish({ verdict: 'accept', close });
    assert.deepEqual([closed, close_unknown], [undefined, unknown]);
  }
  const { request } = hub(reviews(1), lost(), reviews(2, [], [sentBack({ review_id: 'R2', note: 'redo' })]));
  assert.equal((await createReviewStore('M1', { request }).finish({ verdict: 'changes', note: 'redo', close: true })).close_unknown, false, 'it was not asked to close');
});

test('a write that the hub took is done, though a newer read overtook the one that shows it', async () => {
  const reads = [];
  let writes = 0;
  const request = async (url, { method = 'GET' } = {}) => {
    if (method !== 'GET') {
      writes += 1;
      throw lost();
    }
    const read = Promise.withResolvers();
    reads.push(read);
    return read.promise;
  };
  const store = createReviewStore('M1', { request });
  const put = store.put(comment());
  await new Promise(setImmediate);
  reads[0].resolve(reviews(1));
  await new Promise(setImmediate);
  const newer = store.load();
  reads[1].resolve(reviews(2, [comment()]));
  await put;
  assert.equal(store.data().revision, 1, 'the newer read says what is shown');
  reads[2].resolve(reviews(3, [comment()]));
  await newer;
  assert.deepEqual([store.data().revision, writes], [3, 1]);
});

test('a failed read says why, and a failed delivery still reads the review again', async () => {
  const { asked, request } = hub(new Error('offline'), new ApiError('no pane', { status: 409 }), reviews(3), {}, reviews(4));
  const store = createReviewStore('M1', { request });
  await store.load();
  assert.equal(store.error(), 'offline');
  await assert.rejects(store.deliver('R0'), /no pane/);
  assert.deepEqual(asked.slice(1).map((a) => a.url), ['/v1/reviews/R0/deliver', '/v1/missions/M1/reviews']);
  assert.equal(store.error(), '');
  await store.deliver('R0', { share_folder: true });
  assert.deepEqual(asked[3], { url: '/v1/reviews/R0/deliver', method: 'POST', body: { share_folder: true } });
});

test('all that show a mission share one store until the last of them stops', async () => {
  const { asked, request } = hub(reviews(1), reviews(1), reviews(2), reviews(3));
  const heard = [];
  const a = watchReviews('M9', () => heard.push('a'), { request });
  const b = watchReviews('M9', () => heard.push('b'), { request });
  assert.equal(a.store, b.store);
  await new Promise(setImmediate);
  a.stop();
  heard.length = 0;
  refreshReviews();
  await new Promise(setImmediate);
  assert.deepEqual(heard, ['b']);
  b.stop();
  refreshReviews();
  await new Promise(setImmediate);
  assert.equal(asked.length, 3, 'nobody shows the mission any more');
});

/* ---- where a comment is drawn ---- */

const diffState = (original, doc, extensions = []) =>
  cm.EditorState.create({ doc, extensions: [cm.unifiedMergeView({ original, mergeControls: false }), ...extensions] });

function oldSpot(original, doc, line) {
  const state = diffState(original, doc);
  const spot = oldLineSpot(cm.getChunks(state).chunks, state.doc, original.split('\n'), line);
  const at = state.doc.lineAt(spot.pos);
  return `${spot.side ? 'below' : 'above'} ${at.text}`;
}

test('a comment on the old side stands below the block that shows its line deleted', () => {
  assert.equal(oldSpot('a\nb\nc\nd', 'a\nB\nc\nd', 2), 'above B');
  assert.equal(oldSpot('a\nb\nc\nd', 'a\nd', 2), 'above d');
  assert.equal(oldSpot('a\nb\nc\nd', 'a\nd', 3), 'above d');
});

test('a comment on an old line that is still there stands below it', () => {
  assert.equal(oldSpot('a\nb\nc\nd', 'a\nB\nB2\nc\nd', 3), 'below c');
  assert.equal(oldSpot('a\nb\nc\nd', 'a\nd', 4), 'below d');
  assert.equal(oldSpot('a\nb\nc\nd', 'new\na\nb\nc\nd', 1), 'below a');
  assert.equal(oldSpot('a\nb', 'a\nb', 9), 'below b', 'a line that the file does not have');
});

test('linesAt is the selection when it holds the line, else the line', () => {
  const doc = 'one\ntwo\nthree\nfour';
  const at = (anchor, head) => cm.EditorState.create({ doc, selection: { anchor, head } });
  assert.deepEqual(linesAt(at(0, 0)), [1, 1]);
  assert.deepEqual(linesAt(at(5, 9)), [2, 3]);
  assert.deepEqual(linesAt(at(4, 8)), [2, 2], 'a selection that ends before the first letter of a line does not hold it');
  assert.deepEqual(linesAt(at(5, 9), 3), [2, 3]);
  assert.deepEqual(linesAt(at(5, 9), 4), [4, 4]);
});

const local = (list) => ({ list: () => list, save: async () => {}, remove: async () => {} });
const shown = (over) => ({ id: 'C1', side: 'new', start: 1, end: 1, text: 't', quote: '', outdated: false, ...over });

/** The lines below or above which a board draws in this state. */
function drawn(state) {
  const out = [];
  for (const set of state.facet(cm.EditorView.decorations)) {
    if (typeof set === 'function') continue;
    set.between(0, state.doc.length, (from, to, deco) => {
      if (deco.spec.widget?.c) out.push(`${deco.spec.widget.c.id} ${state.doc.lineAt(from).number}`);
    });
  }
  return out;
}

test('one column shows the comments of both sides, two columns each side its own', () => {
  const board = createCommentBoard(local([shown({ end: 2 }), shown({ id: 'C2', side: 'old', end: 2 }), shown({ id: 'C3', end: 99 })]));
  const original = 'a\nb\nc';
  assert.deepEqual(drawn(diffState(original, 'a\nB\nc', board.extensions(cm, { oldText: original }))), ['C2 2', 'C1 2', 'C3 3']);
  assert.deepEqual(drawn(cm.EditorState.create({ doc: 'a\nB\nc', extensions: board.extensions(cm) })), ['C1 2', 'C3 3']);
  assert.deepEqual(drawn(cm.EditorState.create({ doc: original, extensions: board.extensions(cm, { side: 'old' }) })), ['C2 2']);
});

test('a board shows the comments of the file as it was read last', () => {
  const board = createCommentBoard(local([shown({ end: 2 })]));
  board.setSource(local([shown({ id: 'C2', end: 3 })]));
  assert.deepEqual(drawn(cm.EditorState.create({ doc: 'a\nb\nc', extensions: board.extensions(cm) })), ['C2 3']);
});

test('a half-written comment is there when its file is opened again', () => {
  const shelf = createBoardShelf();
  const board = (writing) => ({ isWriting: () => writing });
  const half = shelf.take('a', () => board(true));
  const empty = shelf.take('b', () => board(false));
  shelf.leave('a');
  shelf.leave('b');
  assert.equal(shelf.take('a', () => board(false)), half);
  assert.notEqual(shelf.take('b', () => board(false)), empty);
});

/* ---- the bar ---- */

/* As much of a document as h() and the bar use. */
class FakeNode {
  constructor(tag) {
    Object.assign(this, { nodeType: 1, tagName: tag.toUpperCase(), ownerDocument: fakeDocument, children: [], attributes: {}, listeners: {}, dataset: {}, style: {}, text: '', hidden: false, disabled: false, checked: false, open: false, value: '', validity: '' });
  }
  appendChild(node) {
    this.children.push(node);
    return node;
  }
  replaceChildren(...nodes) {
    this.children = nodes;
  }
  setAttribute(k, v) {
    this.attributes[k] = v;
  }
  addEventListener(type, fn) {
    this.listeners[type] = fn;
  }
  get textContent() {
    return this.text + this.children.map((c) => c.textContent).join('');
  }
  set textContent(v) {
    this.children = [];
    this.text = v;
  }
  setCustomValidity(v) {
    this.validity = v;
  }
  showModal() {
    this.open = true;
  }
  close() {
    this.open = false;
  }
  focus() {
    fakeDocument.activeElement = this;
  }
}
const fakeDocument = { documentElement: { lang: 'en' }, createElement: (tag) => new FakeNode(tag), createTextNode: (text) => ({ nodeType: 3, textContent: text }) };

function all(node, want, out = []) {
  if (node.nodeType !== 1) return out;
  if (want(node)) out.push(node);
  for (const c of node.children) all(c, want, out);
  return out;
}

let missions = 0;
function barStore(calls, data, answer = {}) {
  missions += 1;
  return {
    missionId: `bar-${missions}`,
    data: () => data,
    error: () => '',
    finish: async (f) => { calls.push(f); return answer; },
    remove: async (id) => calls.push(id),
    deliver: async (id, body) => { calls.push(body ? [id, body] : id); if (answer instanceof Error) throw answer; },
  };
}

/** A page that shows the mission and draws its bar when told to. */
function shownIn(t, store, bar) {
  const { stop } = watchReviews(store.missionId, () => bar.update(), { request: () => new Promise(() => {}) });
  t.after(stop);
  return stop;
}

function openBar(t, data, context = {}, over = {}) {
  globalThis.document = fakeDocument;
  t.after(() => delete globalThis.document);
  const calls = [];
  const store = barStore(calls, data, over.answer);
  const shows = [];
  const bar = createReviewBar({ onShow: (c) => shows.push(c) });
  bar.update(store, { host: '', isLive: true, paths: new Set(['a.go']), ...context });
  const leave = shownIn(t, store, bar);
  const one = (want) => all(bar.node, want)[0];
  const button = (text, root = bar.node) => all(root, (n) => n.tagName === 'BUTTON' && n.textContent === text)[0];
  const input = (suffix) => one((n) => /^review-form-\d+(.*)$/.exec(n.attributes.id ?? '')?.[1] === suffix);
  const send = async () => {
    one((n) => n.tagName === 'FORM').listeners.submit({ preventDefault() {} });
    await new Promise(setImmediate);
  };
  return { bar, store, leave, calls, shows, one, button, input, send, dialog: one((n) => n.tagName === 'DIALOG') };
}

test('a review with no comments accepts the work and closes the mission unless told otherwise', async (t) => {
  const { bar, calls, input, send, dialog } = openBar(t, reviews(1));
  bar.open();
  assert.equal(input('-accept').checked, true);
  assert.equal(input('-close').checked, true);
  await send();
  assert.deepEqual(calls, [{ verdict: 'accept', note: '', close: true }]);
  assert.equal(dialog.open, false);
});

test('a review with comments sends them back and leaves the mission alone', async (t) => {
  const { bar, calls, input, send } = openBar(t, reviews(1, [comment()]));
  bar.open();
  assert.equal(input('-changes').checked, true);
  assert.equal(input('-close').disabled, true, 'only an accepted mission is closed');
  assert.equal(input('-note').validity, '', 'the comments say what to change');
  await send();
  assert.deepEqual(calls, [{ verdict: 'changes', note: '', close: false }]);
});

test('sending back nothing but silence is stopped in the form', (t) => {
  const { bar, input } = openBar(t, reviews(1));
  bar.open();
  Object.assign(input('-accept'), { checked: false });
  Object.assign(input('-changes'), { checked: true });
  input('-changes').listeners.change();
  assert.match(input('-note').validity, /what to change/);
  input('-note').value = 'redo it';
  input('-note').listeners.input();
  assert.equal(input('-note').validity, '');
});

test('a mission of another machine can be accepted, not sent back', (t) => {
  const { bar, input } = openBar(t, reviews(1), { host: 'studio' });
  bar.open();
  assert.equal(input('-changes').disabled, true);
  assert.match(input('-changes-note').textContent, /another machine/);
  assert.equal(input('-accept').checked, true);
});

test('a mission whose directory is gone can be accepted, not sent back', (t) => {
  const { bar, input } = openBar(t, reviews(1, [comment()]), { isLive: false, dirGone: true });
  bar.open();
  assert.deepEqual([input('-changes').disabled, input('-changes').checked, input('-accept').checked], [true, false, true]);
  assert.match(input('-changes-note').textContent, /directory is gone/);
});

test('an ended mission is not closed again, and the form says that sending back starts it', async (t) => {
  const { bar, calls, one, input, send } = openBar(t, reviews(1), { isLive: false });
  bar.open();
  assert.equal(one((n) => String(n.className).includes('mr-close')).hidden, true);
  assert.match(input('-changes-note').textContent, /starts its agent again/);
  await send();
  assert.equal(calls[0].close, false);
});

test('a comment on a file that left the list can still be deleted, on the second press', async (t) => {
  const { bar, calls, shows, button, dialog } = openBar(t, reviews(1, [comment(), comment({ comment_id: 'C2', path: 'gone.go', side: 'old' })]));
  bar.open();
  const [here, gone] = all(dialog, (n) => n.tagName === 'LI');
  assert.match(gone.textContent, /gone\.go:L2 · old version/);
  const del = button('Delete', gone);
  del.listeners.click();
  assert.deepEqual(calls, []);
  del.listeners.click();
  assert.deepEqual(calls, ['C2']);
  button('Show', here).listeners.click();
  assert.deepEqual(shows.map((c) => c.path), ['a.go']);
  assert.equal(dialog.open, false);
});

test('the form shows what hides in a path and in the words, and sends neither changed', async (t) => {
  const { bar, calls, dialog, button } = openBar(t, reviews(1, [comment({ comment_id: 'C1', path: 'x\u202ey.go', text: 'see\u001b[8m this\u2068' })]));
  bar.open();
  const [row] = all(dialog, (n) => n.tagName === 'LI');
  assert.match(row.textContent, /x‹U\+202E›y\.go/);
  assert.match(row.textContent, /see this‹U\+2068›/);
  assert.doesNotMatch(row.textContent, /[\u001b\u202e\u2068]/);
  const del = button('Delete', row);
  del.listeners.click();
  del.listeners.click();
  assert.deepEqual(calls, ['C1']);
});

test('an outdated comment shows what hides in the lines it quotes', (t) => {
  globalThis.document = fakeDocument;
  t.after(() => delete globalThis.document);
  const board = createCommentBoard(local([shown({ outdated: true, quote: 'if a {\n\treturn\u202e\u001b[8m', text: 'why\u2068' })]));
  const state = cm.EditorState.create({ doc: 'a', extensions: board.extensions(cm) });
  const seen = [];
  for (const set of state.facet(cm.EditorView.decorations)) {
    if (typeof set !== 'function') set.between(0, 1, (from, to, deco) => { if (deco.spec.widget?.c) seen.push(deco.spec.widget.toDOM(null)); });
  }
  const of = (name) => all(seen[0], (n) => n.attributes.class === name || n.className === name)[0]?.textContent;
  assert.equal(of('cm-review-widget-quote'), 'if a {\n\treturn‹U+202E›');
  assert.equal(of('cm-review-widget-body'), 'why‹U+2068›');
});

const words = (one) => one((n) => String(n.className).startsWith('mr-last')).textContent;

test('the words about a whole mission wait for it while another one is shown', (t) => {
  const { bar, store, calls, input, dialog } = openBar(t, reviews(1));
  bar.open();
  input('-note').value = 'redo it';
  input('-note').listeners.input();
  bar.update(store);
  assert.deepEqual([input('-note').value, dialog.open], ['redo it', true]);
  bar.update(barStore(calls, reviews(1)));
  assert.deepEqual([input('-note').value, dialog.open], ['', false]);
  bar.update(null);
  bar.update({ ...store });
  assert.equal(input('-note').value, 'redo it');
});

test('two views of a mission show the same words about it', (t) => {
  const a = openBar(t, reviews(1));
  const b = createReviewBar();
  b.update(a.store);
  a.input('-note').value = 'redo it';
  a.input('-note').listeners.input();
  b.open();
  assert.equal(all(b.node, (n) => n.tagName === 'TEXTAREA')[0].value, 'redo it');
});

test('two views of a mission are busy together, and ready together', async (t) => {
  const failed = reviews(2, [], [sentBack({ delivery: 'failed' })]);
  const a = openBar(t, failed, {}, { answer: new Error('too many wait') });
  const b = createReviewBar();
  b.update(a.store);
  shownIn(t, a.store, b);
  const again = [a.bar, b].map((bar) => a.button('Send again', bar.node));
  const submit = [a.bar, b].map((bar) => all(bar.node, (n) => n.tagName === 'BUTTON' && n.attributes.type === 'submit')[0]);
  const off = () => again.map((n) => n.disabled);
  again[0].listeners.click();
  assert.deepEqual(off(), [true, true]);
  await new Promise(setImmediate);
  assert.deepEqual(off(), [false, false]);
  assert.match(words((want) => all(b.node, want)[0]), /too many wait/);

  const answer = Promise.withResolvers();
  a.store.finish = () => answer.promise;
  b.open();
  a.bar.open();
  await a.send();
  assert.deepEqual([...off(), ...submit.map((n) => n.disabled)], [true, true, true, true]);
  answer.resolve({});
  await new Promise(setImmediate);
  assert.deepEqual([...off(), submit[1].disabled], [false, false, false]);
});

test('an answer is told to the page that shows the mission by then', async (t) => {
  const failed = reviews(2, [], [sentBack({ delivery: 'failed' })]);
  for (const [ask, end, says] of [
    [(a) => a.button('Send again').listeners.click(), (d) => d.reject(new Error('too many wait')), /too many wait/],
    [(a) => { a.bar.open(); void a.send(); }, (d) => d.resolve({ close_error: 'rex is not running' }), /may still run: rex is not running/],
  ]) {
    const a = openBar(t, failed);
    const answer = Promise.withResolvers();
    a.store.deliver = a.store.finish = () => answer.promise;
    ask(a);
    a.leave();
    shownIn(t, a.store, a.bar);
    a.bar.update();
    assert.equal(a.button('Send again').disabled, true);
    end(answer);
    await new Promise(setImmediate);
    assert.equal(a.button('Send again').disabled, false);
    assert.match(words(a.one), says);
  }
});

test('a press is about the review that was shown, though the page reads the reviews anew', async (t) => {
  for (const [press, want] of [
    [(a) => a.button('Send again').listeners.click(), '/v1/reviews/R0/deliver'],
    [(a) => { a.bar.open(); void a.send(); }, '/v1/missions/M8/review/finish'],
  ]) {
    const a = openBar(t, null);
    const posted = [];
    const request = async (url, { method = 'GET' } = {}) => {
      if (method !== 'GET') posted.push(url);
      return reviews(2, [], [sentBack({ delivery: 'failed' })]);
    };
    const show = (read) => {
      const watch = watchReviews('M8', () => a.bar.update(watch.store), { request: read });
      return watch;
    };
    const first = show(request);
    await new Promise(setImmediate);
    first.stop();
    const again = show(() => new Promise(() => {})); // it has not been read yet
    press(a);
    await new Promise(setImmediate);
    again.stop();
    assert.deepEqual(posted, [want]);
  }
});

test('a late answer is about the mission that it was asked for', async (t) => {
  for (const [end, note, says] of [[(d) => d.resolve({ closed: true }), '', /mission is closed/], [(d) => d.reject(lost()), 'good', /timed out/]]) {
    const { bar, store, calls, one, input, send, dialog } = openBar(t, reviews(1));
    const answer = Promise.withResolvers();
    store.finish = () => answer.promise;
    const submit = one((n) => n.attributes.type === 'submit' || n.type === 'submit');
    const other = barStore(calls, reviews(1));
    bar.open();
    input('-note').value = 'good';
    input('-note').listeners.input();
    await send();
    assert.equal(submit.disabled, true);

    bar.update(other);
    bar.open();
    input('-note').value = 'mine';
    input('-note').listeners.input();
    assert.equal(submit.disabled, false, 'the other mission can be finished');
    end(answer);
    await new Promise(setImmediate);
    assert.deepEqual([input('-note').value, dialog.open, words(one)], ['mine', true, '']);

    bar.update(store);
    assert.match(words(one), says);
    assert.equal(input('-note').value, note);
    bar.open();
    assert.equal(submit.disabled, false);
    bar.update(other);
    bar.update(store);
    assert.equal(words(one), '', 'it was read');
  }
});

test('a finish that fails says so in the form', async (t) => {
  const { bar, store, input, one, send, dialog } = openBar(t, reviews(1));
  store.finish = async () => { throw lost(); };
  bar.open();
  await send();
  assert.deepEqual([dialog.open, input('-error').textContent, words(one)], [true, 'the request timed out', '']);

  const answer = Promise.withResolvers();
  store.finish = () => answer.promise;
  await send();
  dialog.close();
  answer.reject(lost());
  await new Promise(setImmediate);
  assert.match(words(one), /timed out/, 'the form is closed: the bar says it');
});

test('the comments in the form are drawn again only when one of them changed', (t) => {
  let data = reviews(1, [comment({ path: 'gone.go' })]);
  const { bar, store, button, dialog } = openBar(t, data);
  store.data = () => data;
  bar.open();
  const del = button('Delete');
  del.listeners.click();
  data = reviews(2, [comment({ path: 'gone.go' })]);
  bar.update(store);
  assert.equal(button('Delete it?', dialog), del);
  data = reviews(3, [comment({ path: 'gone.go', text: 'other words' })]);
  bar.update(store);
  assert.match(all(dialog, (n) => n.tagName === 'LI')[0].textContent, /other words/);
  bar.update(store, { paths: new Set(['gone.go']) });
  assert.ok(button('Show', dialog));
});

test('"Send again" is there for a review that the agent has not heard of', async (t) => {
  const { bar, store, calls, one, button } = openBar(t, reviews(1, [], [sentBack({ delivery: 'sent', delivered_by: 'input' })]), {}, { answer: new Error('no pane') });
  const again = button('Send again');
  assert.equal(again.hidden, true);
  store.data = () => reviews(2, [], [sentBack({ delivery: 'failed' })]);
  bar.update(store);
  assert.equal(again.hidden, false);
  again.listeners.click();
  assert.equal(again.disabled, true);
  await new Promise(setImmediate);
  assert.deepEqual([calls, again.disabled], [['R0'], false]);
  assert.match(words(one), /no pane/);
});

test('the bar says when nobody knows whether the accepted mission was closed', async (t) => {
  const { bar, one, send, dialog } = openBar(t, reviews(1), {}, { answer: { review: sentBack({ verdict: 'accept' }), close_unknown: true } });
  bar.open();
  await send();
  assert.equal(dialog.open, false);
  assert.match(words(one), /did not say whether the mission was closed/);
});

test('a review that another mission\u2019s folder stopped can be sent anyway', async (t) => {
  const { bar, store, calls, button } = openBar(t, reviews(1, [], [sentBack({ delivery: 'failed', delivery_reason: 'the pane is gone' })]));
  assert.equal(button('Send anyway').hidden, true, 'nobody holds the folder');
  store.data = () => reviews(2, [], [sentBack({ delivery: 'failed', delivery_reason: 'mission M7 works in this folder', delivery_held_by: 'M7' })]);
  bar.update(store);
  assert.deepEqual([button('Send anyway').hidden, button('Send again').hidden], [false, false], 'the other one may have ended');
  button('Send anyway').listeners.click();
  assert.equal(button('Send anyway').disabled, true);
  await new Promise(setImmediate);
  assert.deepEqual(calls, [['R0', { share_folder: true }]]);
  assert.equal(lastReview(reviews(3, [], [sentBack({ delivery: 'sent', delivered_by: 'reopen', delivery_held_by: 'M7' })]), 'en').held, false);
});

test('the bar says why an accepted mission may still run', async (t) => {
  const { bar, one, send } = openBar(t, reviews(1), {}, { answer: { review: sentBack({ verdict: 'accept' }), close_error: 'rex is not running' } });
  bar.open();
  await send();
  assert.match(one((n) => String(n.className).startsWith('mr-last')).textContent, /may still run: rex is not running/);
});

test('lastReview offers to send again only a review that the agent has not heard of', () => {
  assert.equal(lastReview(reviews(1), 'en'), null);
  const last = (over) => lastReview(reviews(1, [], [sentBack(over), sentBack({ review_id: 'older' })]), 'en');
  assert.equal(last({ delivery: 'sent', delivered_by: 'input' }).resend, false);
  assert.match(last({ delivery: 'sent', delivered_by: 'reopen' }).text, /started again/);
  assert.equal(last({ delivery: 'sending' }).resend, false);
  const failed = last({ delivery: 'failed', delivery_reason: 'the pane is gone' });
  assert.match(failed.text, /not delivered · the pane is gone/);
  assert.deepEqual([failed.resend, failed.command], [true, 'agentink-cli review show R0']);
  assert.match(last({ delivery: 'failed', delivery_reason: 'gone\u001b[2J\nnow' }).text, / · gone now$/);
  assert.equal(last({ delivery: 'not_sent' }).resend, true);
  assert.deepEqual([last({ verdict: 'accept' }).resend, last({ verdict: 'accept' }).command], [false, '']);
});
