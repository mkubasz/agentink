import test from 'node:test';
import assert from 'node:assert/strict';

import {
  fileMeta,
  changeNotes,
  changesTabLabel,
  comparedWith,
  contentQuery,
  fileVersion,
  groupChanges,
  loadViewed,
  nextFilePath,
  relativeTo,
  toolWritePath,
  viewedState,
  writeViewed,
} from '../assets/mission-changes.js';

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

test('the head says what the list is compared with, also when the mission has no start', () => {
  const since = { base_commit: 'bbbbbbb2222', start_commit: 'aaaaaaa1111' };
  assert.equal(comparedWith(since, 'en'), 'this agent’s files since the mission started (aaaaaaa), the rest against HEAD bbbbbbb');
  assert.equal(comparedWith(since, 'pl'), 'pliki tego agenta od startu misji (aaaaaaa), reszta względem HEAD bbbbbbb');

  assert.equal(comparedWith({ base_commit: 'bbbbbbb2222' }, 'en'), 'against HEAD bbbbbbb: the branch has no commit from before the mission');
  assert.equal(comparedWith({ base_commit: 'bbbbbbb2222' }, 'pl'), 'względem HEAD bbbbbbb: na gałęzi nie ma commita sprzed misji');
  assert.equal(comparedWith({}, 'en'), '', 'a repository with no commit has nothing to name');
});

test('a file compared with the mission’s start asks for that version', () => {
  assert.equal(contentQuery('/repo/a b.go', { base: 'aaaaaaa1111' }).toString(), 'path=%2Frepo%2Fa+b.go&diff=1&base=aaaaaaa1111');
  assert.equal(contentQuery('/repo/a.go', {}).toString(), 'path=%2Frepo%2Fa.go&diff=1');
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
