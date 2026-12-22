/* The code window: what a link points at, and the comments on code of no mission. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) return nextResolve(new URL(`..${specifier}`, import.meta.url).href, context);
    return nextResolve(specifier, context);
  },
});

const { formatReviewCommentsMarkdown, nameHiddenInDeleted, targetLines } = await import('../assets/code-review.js');
const { localComments } = await import('../assets/app/mission-review.js');
const cm = await import('../assets/vendor/codemirror.min.js');

function marked(start, end, change) {
  let state = cm.EditorState.create({ doc: 'a\nb\nc\nd', extensions: [targetLines(cm, start, end)] });
  if (change) state = state.update({ changes: change }).state;
  const out = [];
  for (const set of state.facet(cm.EditorView.decorations)) {
    set.between(0, state.doc.length, (from) => {
      out.push(state.doc.lineAt(from).text);
    });
  }
  return out.join('');
}

test('the lines that a link names are marked, and stay marked while the file is edited', () => {
  assert.equal(marked(2, 3), 'bc');
  assert.equal(marked(3), 'c');
  assert.equal(marked(3, 99), 'cd');
  assert.equal(marked(0, 0), '');
  assert.equal(marked(9, 9), '');
  assert.equal(marked(2, 3, { from: 0, insert: 'new\n' }), 'bc');
});

test('comments on code of no mission are put into a chat with their file and lines', () => {
  let kept = [];
  const source = localComments({ list: () => kept, set: (next) => { kept = next; }, file: { path: '/r/a.go', relPath: 'a.go', title: 'a.go' } });
  source.save({ newId: 'C1', start: 5, end: 7, text: 'second' });
  source.save({ newId: 'C2', start: 2, end: 2, text: 'first' });
  assert.equal(formatReviewCommentsMarkdown(kept), 'Code review comments:\n\n### a.go\n- **a.go:L2**: first\n- **a.go:L5-L7**: second');
});

// As much of a page as the drawn lines need.
const leaf = (data) => ({ nodeType: 3, data, childNodes: [] });
const box = (...childNodes) => {
  const node = { nodeType: 1, childNodes };
  for (const child of childNodes) {
    child.replaceWith = (...next) => {
      node.childNodes.splice(node.childNodes.indexOf(child), 1, ...next.map((n) => (typeof n === 'string' ? leaf(n) : n)));
    };
  }
  return node;
};
const words = (node) => (node.nodeType === 3 ? node.data : node.childNodes.map(words).join('|'));

test('a deleted line names the characters that hide in it, and keeps its colours', () => {
  const lines = [box(leaf('if '), box(leaf('a\u202e)')), leaf(' {')), box(leaf('👩'), box(leaf('\u200d')), leaf('👧'))];
  const [plain] = lines[1].childNodes;
  const drawn = { querySelectorAll: (query) => (query === '.cm-deletedLine' ? lines : []) };
  const seen = new WeakSet();
  const named = [];
  const draw = (mark, code) => {
    named.push(code);
    return leaf(mark);
  };

  nameHiddenInDeleted(drawn, seen, draw);
  assert.equal(words(lines[0]), 'if |a|‹U+202E›|)| {');
  assert.equal(words(lines[1]), '👩|\u200d|👧', 'a joiner between two emoji hides nothing');
  assert.equal(lines[1].childNodes[0], plain);

  lines.push(box(leaf('\u2068late')));
  nameHiddenInDeleted(drawn, seen, draw);
  assert.equal(words(lines[2]), '‹U+2068›|late');
  assert.deepEqual(named, [0x202e, 0x2068]);
});
