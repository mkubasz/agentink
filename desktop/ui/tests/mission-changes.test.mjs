import test from 'node:test';
import assert from 'node:assert/strict';

import {
  fileMeta,
  changeNotes,
  changesTabLabel,
  commentable,
  comparedWith,
  contentQuery,
  fileVersion,
  groupChanges,
  listNotes,
  commentablePaths,
  createMissionChanges,
  listSummary,
  loadViewed,
  nextFilePath,
  relativeTo,
  reviewContext,
  shownPath,
  toolWritePath,
  viewedState,
  writeViewed,
} from '../assets/mission-changes.js';
import { all, button, el, installDocument, node } from './small-document.mjs';

function memoryStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(String(k), String(v)),
  };
}

const files = [
  { path: 'internal/a.go', status: 'modified', additions: 5, deletions: 1, by_agent: true, last_seq: 40 },
  { path: 'internal/b_test.go', status: 'added', additions: 30, deletions: 0, by_agent: true, last_seq: 41 },
  { path: 'README.md', status: 'modified', additions: 2, deletions: 0 },
];

test('groupChanges keeps the agent files first and the rest apart', () => {
  const g = groupChanges(files);
  assert.deepEqual(g.agent.map((f) => f.path), ['internal/a.go', 'internal/b_test.go']);
  assert.deepEqual(g.other.map((f) => f.path), ['README.md']);
  assert.deepEqual(g.order, ['internal/a.go', 'internal/b_test.go', 'README.md']);
});

test('a file viewed at one version shows changed once its version moves', () => {
  const storage = memoryStorage();
  const viewed = loadViewed(storage, 'M1');
  writeViewed(storage, 'M1', viewed, files[0], true);

  assert.equal(viewedState(loadViewed(storage, 'M1'), files[0]), 'viewed');
  assert.equal(viewedState(loadViewed(storage, 'M1'), files[1]), 'new');

  const rewritten = { ...files[0], additions: 9, last_seq: 52 };
  assert.notEqual(fileVersion(rewritten), fileVersion(files[0]));
  assert.equal(viewedState(loadViewed(storage, 'M1'), rewritten), 'changed');

  writeViewed(storage, 'M1', loadViewed(storage, 'M1'), rewritten, false);
  assert.equal(viewedState(loadViewed(storage, 'M1'), rewritten), 'new');
  assert.equal(viewedState(loadViewed(storage, 'M2'), files[0]), 'new', 'viewed state is per mission');
});

test('nextFilePath walks the visible order and stops at the ends', () => {
  const order = ['a', 'b', 'c'];
  assert.equal(nextFilePath(order, 'a', 1), 'b');
  assert.equal(nextFilePath(order, 'c', 1), 'c');
  assert.equal(nextFilePath(order, 'a', -1), 'a');
  assert.equal(nextFilePath(order, 'missing', 1), 'a');
});

test('changesTabLabel counts files and lines', () => {
  assert.equal(changesTabLabel({ files, additions: 37, deletions: 1 }), '3 · +37 −1');
  assert.equal(changesTabLabel({ files: [] }), '0');
  assert.equal(changesTabLabel(null), '');
  assert.equal(changesTabLabel({ files: [], notes: ['not_started'] }), '', 'there is nothing to count yet');
});

test('the head says that a mission that has not started has changed nothing', () => {
  const head = { base_commit: 'bbbbbbb2222', files: [], additions: 0, deletions: 0 };
  assert.equal(listSummary({ ...head, notes: ['not_started'] }, 'en'), 'the mission did not start, so it has changed nothing');
  assert.equal(listSummary({ ...head, notes: ['not_started'] }, 'pl'), 'misja nie ruszyła, więc nic nie zmieniła');
  assert.equal(listSummary(head, 'en'), 'No changes since the mission started.');
  assert.match(listSummary({ ...head, notes: ['no_start'] }, 'en'), /^No changes: this agent’s files/);
  assert.match(listSummary({ ...head, host: 'mini' }, 'en'), /mini/, 'it says which machine the list comes from');
  assert.match(listSummary({ ...head, files, additions: 37, deletions: 1 }, 'en'), /^3 files · \+37 −1 · since the mission started/);
});

test('only a file with lines to show can be commented on', () => {
  const some = [files[0], { ...files[0], path: 'gone.go', status: 'deleted' }, { ...files[0], path: 'logo.png', binary: true }];
  assert.deepEqual(some.map(commentable), [true, false, false]);
  assert.deepEqual([...commentablePaths({ files: some })], [files[0].path]);
  assert.equal(commentablePaths(null).size, 0);
  assert.deepEqual(reviewContext({ files: some, notes: ['dir_gone'] }, false), { host: '', isLive: false, dirGone: true, paths: new Set([files[0].path]) });
  assert.deepEqual(reviewContext({ files: some, host: 'studio' }, true), { host: 'studio', isLive: true, dirGone: false, paths: new Set([files[0].path]) });
  assert.deepEqual(reviewContext(null, true), { host: '', isLive: true, dirGone: false, paths: new Set() });
});

test('a comment on a file that was deleted meanwhile can only be deleted in the pane', async (t) => {
  installDocument(t, 'en');
  const pane = node();
  const open = { review_id: 'R1', status: 'open', comments: [{ comment_id: 'C1', path: 'gone.go', side: 'new', start_line: 1, end_line: 1, text: 'why?' }] };
  t.mock.method(globalThis, 'fetch', async (url) => Response.json(
    String(url).endsWith('/reviews')
      ? { mission_id: 'M7', revision: 1, open, finished: [] }
      : { mission_id: 'M7', root: '/shop', files: [{ ...files[0], path: 'gone.go', status: 'deleted' }], deletions: 1 },
  ));
  const changes = createMissionChanges({ el, paneEl: pane, storage: memoryStorage(), isLive: () => false });
  await changes.show('M7');
  await new Promise(setImmediate);
  button(pane, 'Finish review').listeners.click();
  const [row] = all(pane, (n) => n.tagName === 'LI' && n.textContent.includes('gone.go:L1'));
  assert.ok(button(row, 'Delete'));
  assert.equal(button(row, 'Show'), undefined);
  changes.hide();
});

test('toolWritePath reads the written path from a clipped Write/Edit input', () => {
  const rec = (kind, tool, text) => ({ kind, tool, input: { text } });
  assert.equal(toolWritePath(rec('tool_end', 'Edit', '{"file_path":"/repo/a \\"b\\".go","old_string":"x…[clipped')), '/repo/a "b".go');
  assert.equal(toolWritePath(rec('tool_end', 'write', '{"path":"cmd/x.go"}')), 'cmd/x.go');
  assert.equal(toolWritePath(rec('tool_end', 'Read', '{"file_path":"/repo/a.go"}')), '');
  assert.equal(toolWritePath(rec('tool_failed', 'Write', '{"file_path":"/repo/a.go"}')), '');
  assert.equal(toolWritePath(null), '');
});

test('toolWritePath reads the path agy puts after the content', () => {
  const rec = (tool, text) => ({ kind: 'tool_end', tool, input: { text } });
  assert.equal(toolWritePath(rec('write_file', '{"Content":"{\\"Path\\":\\"/repo/not-this.go\\"…[clipped]…}","Path":"/repo/new.go"}')), '/repo/new.go');
  assert.equal(toolWritePath(rec('edit_file', '{"Edits":[{"Target":"a"}],"Path":"cmd/x.go"}')), 'cmd/x.go');
  assert.equal(toolWritePath(rec('read_file', '{"Path":"/repo/a.go"}')), '');
});

test('relativeTo keeps paths inside the repository root only', () => {
  assert.equal(relativeTo('/repo', '/repo/internal/a.go'), 'internal/a.go');
  assert.equal(relativeTo('/private/tmp/r', '/tmp/r/x.md'), 'x.md');
  assert.equal(relativeTo('/repo', '/repo2/a.go'), '');
  assert.equal(relativeTo('/repo', './cmd/x.go'), 'cmd/x.go');
});

test('the head says what the list is compared with', () => {
  const recorded = { base_commit: 'bbbbbbb2222', start_commit: 'aaaaaaa1111' };
  assert.equal(comparedWith(recorded, 'en'), 'since the mission started (aaaaaaa)');
  assert.equal(comparedWith(recorded, 'pl'), 'od startu misji (aaaaaaa)');
  assert.equal(comparedWith({ base_commit: 'bbbbbbb2222' }, 'pl'), 'od startu misji', 'the repository had no commit at the start');
  assert.equal(comparedWith({ ...recorded, notes: ['base_gone'] }, 'en'), 'against HEAD bbbbbbb');
  assert.equal(comparedWith({}, 'en'), '', 'a repository with no commit has nothing to name');
});

test('a machine’s mission and one with no recorded start keep the older comparison', () => {
  const since = { base_commit: 'bbbbbbb2222', start_commit: 'aaaaaaa1111' };
  for (const older of [{ notes: ['no_start'] }, { host: 'vps-1' }]) {
    assert.equal(comparedWith({ ...since, ...older }, 'en'), 'this agent’s files since the mission started (aaaaaaa), the rest against HEAD bbbbbbb');
    assert.equal(comparedWith({ ...since, ...older }, 'pl'), 'pliki tego agenta od startu misji (aaaaaaa), reszta względem HEAD bbbbbbb');
    assert.equal(comparedWith({ base_commit: 'bbbbbbb2222', ...older }, 'en'), 'against HEAD bbbbbbb: the branch has no commit from before the mission');
    assert.equal(comparedWith({ base_commit: 'bbbbbbb2222', ...older }, 'pl'), 'względem HEAD bbbbbbb: na gałęzi nie ma commita sprzed misji');
  }
});

test('the head says in words what the list lacks', () => {
  assert.deepEqual(listNotes({ notes: ['base_gone', 'incomplete'] }, 'en'), [
    'the commit it started from is no longer in the repository: only uncommitted files are here',
    'a look at the folder failed: some files may be missing or without an author',
  ]);
  assert.deepEqual(listNotes({ notes: ['no_start'], truncated: true }, 'pl'), [
    'misja jest starsza niż zapis stanu folderu, więc pliki z poleceń powłoki są wśród innych',
    'lista jest ucięta',
  ]);
  assert.deepEqual(listNotes({ notes: ['dir_gone', 'later_note'] }, 'en'), ['its directory is gone: the files come from its commits', 'later_note']);
  assert.deepEqual(listNotes({}, 'en'), []);
  assert.deepEqual(listNotes(null, 'en'), []);
});

test('a file asks for the two versions the list compares', () => {
  assert.equal(contentQuery('/repo/a b.go', { status: 'modified', base: 'aaaaaaa1111' }, 'M1').toString(), 'path=%2Frepo%2Fa+b.go&diff=1&mission=M1&base=aaaaaaa1111');
  assert.equal(contentQuery('/repo/a.go', { status: 'modified' }, 'M1').toString(), 'path=%2Frepo%2Fa.go&diff=1&mission=M1');
  assert.equal(
    contentQuery('/repo/a.go', { status: 'modified', base: 'aaaaaaa1111', at: 'ccccccc3333' }, 'M1').toString(),
    'path=%2Frepo%2Fa.go&diff=1&mission=M1&base=aaaaaaa1111&at=ccccccc3333',
    'the hub places the comments of that mission, and gives out a commit only as part of its list',
  );
  assert.equal(contentQuery('/repo/new.go', { status: 'added' }, 'M1').toString(), 'path=%2Frepo%2Fnew.go&diff=0&mission=M1', 'a new file has no old side to ask for');
});

test('files from before the mission close the list, even of a critical module', () => {
  const g = groupChanges([
    { path: 'core/old.go', group: 'before', critical: true },
    { path: 'theirs.go', group: 'other', why: 'unknown' },
    { path: 'core/new.go', group: 'other', critical: true },
    { path: 'mine.go', group: 'mission', by_agent: true },
  ]);
  assert.deepEqual(g.first.map((f) => f.path), ['core/new.go']);
  assert.deepEqual(g.before.map((f) => f.path), ['core/old.go']);
  assert.deepEqual(g.order, ['core/new.go', 'mine.go', 'theirs.go', 'core/old.go']);
});

test('a file that is not this agent’s says why', () => {
  const other = { path: 'a.go', group: 'other' };
  assert.deepEqual(changeNotes({ ...other, why: 'unknown' }, 'en'), ['author unknown']);
  assert.deepEqual(changeNotes({ ...other, why: 'commit_outside' }, 'en'), ['came with a commit made elsewhere']);
  assert.deepEqual(changeNotes({ ...other, why: 'mission:01MAEXPTCEW8VQENTWPM2P8PA0' }, 'pl'), ['zmieniła misja …2P8PA0']);
  assert.deepEqual(changeNotes({ ...other, why: 'commit_outside', critical: true, module: 'Core' }, 'en'), ['Critical module: Core', 'came with a commit made elsewhere']);
  assert.deepEqual(changeNotes({ path: 'a.go', group: 'before' }, 'en'), [], 'its group already says it');
  assert.deepEqual(changeNotes({ path: 'a.go', group: 'before', critical: true, module: 'Core' }, 'en'), ['Critical module: Core'], 'nobody is asked for');
});

test('a file says when others touched it, where it lies and that it moved after the end', () => {
  const mine = { path: 'a.go', group: 'mission', by_agent: true };
  assert.deepEqual(changeNotes(mine, 'en'), []);
  assert.deepEqual(changeNotes({ ...mine, shared: true }, 'en'), ['somebody else changed it too']);
  assert.deepEqual(changeNotes({ ...mine, branch: 'feat/x', changed_after_end: true }, 'pl'), ['na gałęzi feat/x, nie w tym folderze', 'zmienione po końcu misji']);
});

test('a path and a branch that hide something say so, on one line', () => {
  assert.deepEqual(shownPath('docs/a\u202egpj.exe'), ['docs/', 'a‹U+202E›gpj.exe']);
  assert.deepEqual(shownPath('a\nb\u001b[31m.go'), ['', 'a b.go']);
  const f = { path: 'a\u2068.go', status: 'modified', additions: 1, deletions: 0, group: 'mission', by_agent: true, critical: true, branch: 'x\u202ey' };
  assert.deepEqual(changeNotes(f, 'en').filter((n) => /[\u2068\u202e]/.test(n)), []);
  assert.ok(changeNotes(f, 'en').some((n) => n.includes('a‹U+2068›.go')));
  assert.ok(changeNotes(f, 'en').some((n) => n.includes('x‹U+202E›y')));
});

test('the bar over a file shows what tells that it is this agent’s', () => {
  const f = { path: 'a.go', status: 'modified', additions: 1, deletions: 0, group: 'mission', by_agent: true, evidence: ['hook', 'commit'], shared: true };
  assert.deepEqual(
    fileMeta(f, '', 'en').map((m) => m.text),
    ['modified', '+1', '−0', 'written with a file tool, committed by its command · somebody else changed it too'],
  );
  assert.ok(fileMeta({ ...f, evidence: ['mtime'] }, '', 'pl').some((m) => m.text.startsWith('zapisane w czasie polecenia agenta · ')));
  assert.ok(fileMeta({ ...f, evidence: ['directory'] }, '', 'pl').some((m) => m.text.startsWith('we własnym katalogu misji · ')));
});

test('a viewed file stays viewed when only its commit or its lines’ count moves', () => {
  const seen = { path: 'a.go', status: 'modified', additions: 2, deletions: 0, last_seq: 4, sha256: 'aa' };
  assert.equal(fileVersion({ ...seen, additions: 5, last_seq: 9, at: 'ccccccc3333' }), fileVersion(seen), 'the same content');
  assert.notEqual(fileVersion({ ...seen, sha256: 'bb' }), fileVersion(seen));
  assert.notEqual(fileVersion({ ...seen, status: 'deleted', sha256: undefined }), fileVersion(seen));
});

test('critical modules open the list, whoever wrote them', () => {
  const files = [
    { path: 'core/log.go', critical: true, by_agent: true },
    { path: 'core/new.go', critical: true },
    { path: 'a.go', by_agent: true },
    { path: 'b.txt' },
  ];
  const g = groupChanges(files);
  assert.deepEqual(g.first.map((f) => f.path), ['core/log.go', 'core/new.go']);
  assert.deepEqual(g.agent.map((f) => f.path), ['a.go']);
  assert.deepEqual(g.other.map((f) => f.path), ['b.txt']);
  assert.deepEqual(g.order, ['core/log.go', 'core/new.go', 'a.go', 'b.txt']);
});

test('a file of a critical module says so, with its author', () => {
  const mine = { path: 'core/log.go', critical: true, module: 'Event log', by_agent: true };
  assert.deepEqual(changeNotes(mine, 'en'), ['Critical module: Event log', 'by this agent']);
  assert.deepEqual(changeNotes(mine, 'pl'), ['Kluczowy moduł: Event log', 'zapisał ten agent']);
  assert.deepEqual(changeNotes({ ...mine, by_agent: false }, 'en'), ['Critical module: Event log', 'author unknown']);
  assert.deepEqual(changeNotes({ ...mine, by_agent: undefined }, 'pl'), ['Kluczowy moduł: Event log', 'autor nieznany']);
  assert.deepEqual(changeNotes({ path: 'a.go', by_agent: true }, 'en'), []);
});

test('a file other projects depend on is checked first too and names them', () => {
  const contract = { path: 'api/answer.json', used_by: ['reader', 'archive'] };
  assert.deepEqual(changeNotes(contract, 'en'), ['Used by: reader, archive', 'author unknown']);
  assert.deepEqual(changeNotes({ ...contract, by_agent: true }, 'pl'), ['Korzysta: reader, archive', 'zapisał ten agent']);
  assert.deepEqual(changeNotes({ ...contract, critical: true, module: 'API' }, 'en'), ['Critical module: API', 'Used by: reader, archive', 'author unknown']);

  const g = groupChanges([contract, { path: 'a.go', by_agent: true }, { path: 'b.go', used_by: [] }]);
  assert.deepEqual([g.first, g.agent, g.other].map((list) => list.map((f) => f.path)), [['api/answer.json'], ['a.go'], ['b.go']]);
});

test('the bar over a file names every reason on its own', () => {
  const f = { path: 'core/a.go', status: 'modified', additions: 2, deletions: 1, critical: true, module: 'Core', used_by: ['shop'] };
  assert.deepEqual(
    fileMeta(f, 'changed', 'en').map((m) => m.text),
    ['modified', 'Critical module: Core', 'Used by: shop', '+2', '−1', 'changed since viewed'],
  );
  assert.deepEqual(fileMeta({ path: 'logo.png', status: 'added', binary: true }, '', 'pl').map((m) => m.text), ['nowy']);
});
