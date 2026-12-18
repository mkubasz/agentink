import test from 'node:test';
import assert from 'node:assert/strict';

import {
  changesTabLabel,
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

test('relativeTo keeps paths inside the repository root only', () => {
  assert.equal(relativeTo('/repo', '/repo/internal/a.go'), 'internal/a.go');
  assert.equal(relativeTo('/private/tmp/r', '/tmp/r/x.md'), 'x.md');
  assert.equal(relativeTo('/repo', '/repo2/a.go'), '');
  assert.equal(relativeTo('/repo', './cmd/x.go'), 'cmd/x.go');
});
