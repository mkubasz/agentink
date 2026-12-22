/* What the panel shows of text that an agent, a repository or a machine wrote. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { clean, line, pieces, SPECIAL_CHARS, unpackJSON } from '../assets/core/plain-text.js';

// The hub and `ink` clean by the same table.
const cases = JSON.parse(readFileSync(new URL('../../platform/plaintext/testdata/cases.json', import.meta.url), 'utf8'));

test('core/plain-text: the panel cleans as the hub does', () => {
  assert.ok(cases.length > 40);
  for (const c of cases) {
    assert.equal(clean(c.in), c.clean, c.name);
    assert.equal(clean(c.clean), c.clean, `${c.name}, again`);
    assert.equal(line(c.in), c.line, `${c.name}, on one line`);
  }
});

test('core/plain-text: a value that is no text is shown as nothing or as its words', () => {
  assert.equal(clean(undefined), '');
  assert.equal(clean(null), '');
  assert.equal(line(7), '7');
});

test('core/plain-text: many unfinished sequences take no longer than their length', () => {
  for (const piece of ['\u009d', '\u001b]', '\u0090a', '\u001b[1;', '\u200d', '👩\u200d', '\n', ' \t']) {
    const start = performance.now();
    line(piece.repeat(100_000));
    const took = performance.now() - start;
    assert.ok(took < 2000, `${JSON.stringify(piece)}: ${took} ms`);
  }
});

test('core/plain-text: code keeps every character, and each one that hides is named', () => {
  assert.deepEqual(pieces(['if (a\u202e) \u2068\u001b[31m']), [[
    { text: 'if (a' }, { mark: '‹U+202E›', code: 0x202e }, { text: ') ' }, { mark: '‹U+2068›', code: 0x2068 },
    { mark: '␛', code: 0x1b }, { text: '[31m' },
  ]]);
  assert.deepEqual(pieces(['ok\u{E0068}']), [[{ text: 'ok' }, { mark: '‹U+E0068›', code: 0xe0068 }]]);
  assert.deepEqual(pieces(['\t👩\u200d👧 ❤\ufe0f']), [[{ text: '\t👩\u200d👧 ❤\ufe0f' }]]);
  assert.deepEqual(pieces([]), []);
});

test('core/plain-text: a line that is drawn in parts is read as one', () => {
  // The joiner is seen: its two emoji stand in other parts. The last one is not.
  assert.deepEqual(pieces(['a👩', '\u200d', '', '👧\u200d', 'b\u202e', 'c']), [
    [{ text: 'a👩' }], [{ text: '\u200d' }], [], [{ text: '👧' }, { mark: '‹U+200D›', code: 0x200d }],
    [{ text: 'b' }, { mark: '‹U+202E›', code: 0x202e }], [{ text: 'c' }],
  ]);
  assert.deepEqual(pieces(['a', '\u202eb']), [[{ text: 'a' }], [{ mark: '‹U+202E›', code: 0x202e }, { text: 'b' }]]);
  // Half of a character in each: one name, nothing twice.
  assert.deepEqual(pieces(['x\udb40', '\udc68y']), [[{ text: 'x' }, { mark: '‹U+E0068›', code: 0xe0068 }], [{ text: 'y' }]]);
});

test('core/plain-text: what JSON unpacks is clean, too', () => {
  const packed = '{"command":"echo \\u001b[31mred\\u202e","list":["a\\u0007b",7,null],"\\u202ename":true}';
  assert.deepEqual(unpackJSON(packed), { command: 'echo red‹U+202E›', list: ['ab', 7, null], '‹U+202E›name': true });
  assert.equal(unpackJSON('"\\u001b[1mx"'), 'x');
  assert.throws(() => unpackJSON('{'), SyntaxError);
});

test('core/plain-text: the editor marks each character that the hub writes out', () => {
  for (const c of cases) {
    const marked = [...c.in.matchAll(SPECIAL_CHARS)].map(([char]) => char.codePointAt(0)).filter((code) => code > 0x9f || code === 0xad);
    const written = [...c.clean.matchAll(/‹U\+([0-9A-F]+)›/g)].map((m) => Number.parseInt(m[1], 16));
    if (c.in.includes('‹')) continue;
    // A sequence that is dropped whole may stand between an emoji and its joiner.
    if (c.name === 'a joiner that an escape stood beside') continue;
    assert.deepEqual(marked, written, c.name);
  }
});
