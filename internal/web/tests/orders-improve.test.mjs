/* An improvement run as the panel shows it: what is asked for, what a proposal changes
   and what that touches. Runs have the shape of ImproveRun in internal/platform/api/orders.go. */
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

const { changeMap, layoutMap, wrap } = await import('../assets/app/orders-improve-map.js');
const { companiesOf, createImproveController, lineChange } = await import('../assets/app/orders-improve.js');
const { createImproveSettings } = await import('../assets/settings/improve.js');
const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');

const FENCE = '```';
const SPEC = `---
id: SHOP-7
---

# SHOP-7 — A door that opens

## Summary

Customers can open the door.

## Decisions

- D1 — The door opens inwards.
  It has one handle.
- D2 — The bell stays.

## Plan

**Built by:** one agent

- [x] 1. Hang the door — D1 · proved by \`just door\`
- [ ] 2. Hang the bell — D2 · proved by \`just bell\`, \`just door\`
- [ ] 3. Sweep the floor

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | The door opens | local | \`just door\` | — |
| G2 | The bell rings \\| twice | local | \`just bell\` | — |
| G3 | The floor is clean | browser | by hand | — |

${FENCE}
- [ ] 9. Not a task — D1 · proved by \`just door\`
${FENCE}

## Risks

The door is heavy.
`;

const proposal = (n, old_text, new_text, over = {}) => ({
  n, old_text, new_text, why: `because of ${n}`, cases: ['SHOP-1/Q1'], state: 'open', checks: [], ...over,
});
const ASK = { ref: 'SHOP-1/Q1', kind: 'other', spec_id: 'SHOP-1', title: 'One handle or two?', chosen: 'One', words: 'two are too many' };
const ANTHROPIC = (model) => ({ provider: 'claude-cli', model, company: 'Anthropic', available: true });
const GOOGLE = { provider: 'pi-cli', model: 'gemini-3.5-flash-lite', company: 'Google', available: true };
const score = (respected, not, other = {}) => ({ respected, not_respected: not, not_applying: 0, no_answer: 0, of: respected + not, ...other });
const run = (over = {}) => ({
  id: 'R1', kind: 'spec', project: 'shop', spec_id: 'SHOP-7', title: 'A door that opens', folder: '/work/shop', file: 'docs/specs/SHOP-7.md',
  strategy: 'claude_gemini', writer: ANTHROPIC('opus'), judge: GOOGLE, state: 'waiting', calls: 3, text: SPEC, hash: 'h1',
  cases: [ASK], left_out: 0, held_back: 2, rounds: { extra: [{ actor: 'architect', extra: 9 }, { actor: 'analyst', extra: 2 }], specs: 31 },
  before: score(7, 4), after: score(9, 2),
  proposals: [
    proposal(1, '1. Hang the door — D1', '1. Hang the door with one handle — D1'),
    proposal(2, 'The door is heavy.', 'The door is heavy: two people hang it.'),
  ],
  dropped: [proposal(3, 'x', 'y', { state: '', dropped: 'old_text is not in the text' })],
  created_at: '2026-12-24T10:00:00Z', updated_at: '2026-12-24T10:05:00Z', ...over,
});

const byId = (map) => Object.fromEntries(map.nodes.map((n) => [n.id, n]));
const settled = () => new Promise((done) => setImmediate(done));

/* ---- the map ---- */

test('a spec is a goal, its decisions, its tasks and its rows, linked by what the text says', () => {
  const map = changeMap(run({ proposals: [] }));
  assert.deepEqual(map.nodes.map((n) => `${n.kind} ${n.id}`), [
    'goal goal', 'decision D1', 'decision D2', 'task 1', 'task 2', 'task 3', 'row G1', 'row G2', 'row G3',
  ], 'and nothing from a code block');
  assert.deepEqual(new Set(map.links.map((l) => l.join('>'))), new Set([
    'D1>1', 'D2>2', '1>G1', '2>G2', '2>G1', 'goal>3', 'goal>G3',
  ]), 'what nothing links to hangs on the goal');
  const n = byId(map);
  assert.equal(n.goal.title, 'Customers can open the door.');
  assert.equal(n.D1.title, 'The door opens inwards. It has one handle.');
  assert.equal(n['1'].title, 'Hang the door');
  assert.equal(n.G2.title, 'The bell rings | twice');
  assert.equal(map.partial, false);
});

test('a changed node is told from what it affects, one link away and no further', () => {
  const map = changeMap(run());
  const n = byId(map);
  assert.deepEqual(n['1'].changes, [{ n: 1, how: 'changed' }]);
  assert.deepEqual(map.nodes.filter((x) => x.affected).map((x) => x.id), ['D1', 'G1']);
  assert.deepEqual(map.elsewhere, [{ n: 2, how: 'changed', title: 'Risks' }], 'a change in no node is told by its heading');
});

test('a change that the owner refused, or that cannot be made, affects nothing', () => {
  for (const state of ['rejected', 'cannot apply']) {
    const map = changeMap(run({ proposals: [proposal(1, 'Hang the door — D1', 'Hang it — D1', { state })] }));
    assert.equal(byId(map)['1'].changes.length, 1, 'it is still drawn');
    assert.ok(!map.nodes.some((n) => n.affected), state);
  }
});

test('a change is looked for where the hub writes it, past the frontmatter of a spec', () => {
  for (const nl of ['\n', '\r\n']) {
    const text = SPEC.replace('id: SHOP-7', 'id: SHOP-7\ntitle: Hang the door').replaceAll('\n', nl);
    const map = changeMap(run({ text, proposals: [proposal(1, 'Hang the door', 'Hang a door')] }));
    assert.deepEqual(byId(map)['1'].changes, [{ n: 1, how: 'changed' }]);
    assert.deepEqual(map.elsewhere, []);
  }
  const across = changeMap(run({ proposals: [proposal(1, '---\n\n# SHOP-7 — A door that opens\n\n## Summary\n\nCustomers can', '---\n\n# SHOP-7 — A door that opens\n\n## Summary\n\nEverybody can')] }));
  assert.deepEqual(byId(across).goal.changes, [{ n: 1, how: 'changed' }], 'a change that begins at its last line is written');
  const ruled = SPEC.replace('open the door.\n', 'open the door.\n\n---\n');
  for (const [old, fresh] of [['---\n', '***\n'], ['\n---\n', '\n***\n']]) {
    const map = changeMap(run({ text: ruled, proposals: [proposal(1, old, fresh)] }));
    assert.deepEqual([byId(map).goal.changes, map.elsewhere], [[{ n: 1, how: 'changed' }], []], 'the line that ends it is passed by, with its line break');
  }
  const prompt = changeMap(run({ kind: 'prompt', text: '---\nBe kind.\n---\n', proposals: [proposal(1, 'Be kind.', 'Be brief.')] }));
  assert.equal(prompt.nodes.filter((n) => n.changes.length).length, 1, 'a prompt has no frontmatter');
});

test('new and removed nodes are named so, and keep their links', () => {
  const row = '| G3 | The floor is clean | browser | by hand | — |';
  const map = changeMap(run({
    proposals: [
      proposal(1, row, `${row}\n| G4 | The mat lies flat | local | \`just mat\` | — |`),
      proposal(2, '- [ ] 3. Sweep the floor', '- [ ] 3. Sweep the floor\n- [ ] 4. Lay the mat — D2 · proved by `just mat`'),
      proposal(3, '- [ ] 2. Hang the bell — D2 · proved by `just bell`, `just door`\n', ''),
    ],
  }));
  const n = byId(map);
  assert.deepEqual(n.G4.changes, [{ n: 1, how: 'new' }]);
  assert.deepEqual(n['4'].changes, [{ n: 2, how: 'new' }]);
  assert.deepEqual(n['2'].changes, [{ n: 3, how: 'removed' }]);
  const links = map.links.map((l) => l.join('>'));
  assert.ok(links.includes('4>G4') && links.includes('D2>4'), 'also between two proposals');
  assert.deepEqual(map.elsewhere, []);
});

test('a proposal may change a node and a place beside it, and a $ in it is only a sign', () => {
  const map = changeMap(run({
    proposals: [proposal(1, '**Built by:** one agent\n\n- [x] 1. Hang the door', "**Built by:** two agents\n\n- [x] 1. Hang $& the door $' now")],
  }));
  assert.equal(byId(map)['1'].changes[0].how, 'changed');
  assert.deepEqual(map.elsewhere, [{ n: 1, how: 'changed', title: 'Plan' }]);
  assert.ok(!map.elsewhere.some((e) => e.title === 'Risks'));
});

test('of a big spec only what changes is drawn, with what it touches, and the view says so', async (t) => {
  const rows = Array.from({ length: 40 }, (_, i) => `| X${i} | Thing ${i} | local | \`just x${i}\` | — |`).join('\n');
  const big = SPEC.replace('| G3 |', `${rows}\n| G3 |`);
  const map = changeMap(run({ text: big }));
  assert.equal(map.partial, true);
  assert.deepEqual(map.nodes.map((n) => n.id), ['D1', '1', 'G1']);
  assert.ok(map.links.every((l) => l.every((id) => map.nodes.some((n) => n.id === id))));
  has((await open(t, { runs: [run({ text: big })] })).text(), 'The text is big: only what changes is drawn');
  lacks((await open(t)).text(), 'The text is big');
});

test('a prompt is its headed parts and the golden tests whose result changed', () => {
  const text = 'You judge.\n\n## Rules\n\nBe kind.\n\n## Rules\n\nBe short.\n';
  const out = (answer) => ({ output: 'x', answer });
  const map = changeMap(run({
    kind: 'prompt', spec_id: '', order_id: 'o1', title: 'Judge', text,
    proposals: [proposal(1, 'Be short.', 'Be brief.')],
    golden: [
      { id: 'gt-1', input: 'a door', expected: 'open', before: out('failed'), after: out('passed') },
      { id: 'gt-2', input: 'a bell', expected: 'rings', before: out('passed'), after: out('passed') },
      { id: 'gt-3', input: 'a mat', expected: 'flat', not_run: true },
    ],
  }));
  assert.deepEqual(map.nodes.map((n) => `${n.kind}: ${n.title}`), ['prompt: Judge', 'part: ', 'part: Rules', 'part: Rules (2)', 'golden: a door']);
  assert.deepEqual(map.nodes.filter((n) => n.changes.length).map((n) => n.title), ['Rules (2)']);
  assert.deepEqual(map.nodes.at(-1).result, { before: 'failed', after: 'passed' });
  assert.ok(map.links.every(([from]) => from === map.nodes[0].id), 'all of it hangs on the prompt');
});

test('the picture holds every box and lets none cover another', () => {
  const map = changeMap(run());
  const pic = layoutMap(map, (n) => [n.id, ...wrap(n.title, 20, 3)]);
  assert.equal(pic.boxes.length, map.nodes.length);
  assert.equal(pic.lines.length, map.links.length);
  for (const [i, a] of pic.boxes.entries()) {
    assert.ok(a.x >= 0 && a.y >= 0 && a.x + a.w <= pic.width && a.y + a.h <= pic.height, a.id);
    for (const b of pic.boxes.slice(i + 1)) {
      assert.ok(a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y, `${a.id} covers ${b.id}`);
    }
  }
});

test('a link crosses no box that it does not belong to, and four columns fit beside the collection', () => {
  const map = changeMap(run());
  const pic = layoutMap(map, (n) => [n.id, ...wrap(n.title, 20, 3)]);
  assert.ok(pic.width <= 862, `${pic.width} is wider than its place on a screen of 1360`);
  const far = pic.lines.filter((l) => pic.boxes.find((b) => b.id === l.to).x - pic.boxes.find((b) => b.id === l.from).x > 400);
  assert.ok(far.length, 'some links pass over a column');
  for (const l of pic.lines) {
    let [x, y] = l.points[0];
    for (const [toX, toY] of l.points.slice(1)) {
      for (const b of pic.boxes) {
        const over = Math.max(x, toX) > b.x && Math.min(x, toX) < b.x + b.w && Math.max(y, toY) > b.y && Math.min(y, toY) < b.y + b.h;
        assert.ok(!over, `${l.from} to ${l.to} runs behind ${b.id}`);
      }
      assert.ok(toY < pic.height, 'inside the picture');
      [x, y] = [toX, toY];
    }
  }
});

test('text in a box is wrapped by words, cut words included, and says that it goes on', () => {
  assert.deepEqual(wrap('one two three', 7, 3), ['one two', 'three']);
  assert.deepEqual(wrap('abcdefghij', 4, 3), ['abcd', 'efgh', 'ij']);
  assert.deepEqual(wrap('one two three four', 5, 2), ['one', 'two…']);
  assert.deepEqual(wrap('', 5, 2), []);
});

test('two rows of one name are one node, and a change of either is seen', () => {
  const row = '| G3 | The floor is clean | browser | by hand | — |';
  const map = changeMap(run({ text: SPEC.replace(row, `${row}\n${row.replace('clean', 'dry')}`), proposals: [proposal(1, 'The floor is clean', 'The floor shines')] }));
  assert.deepEqual(byId(map).G3.changes, [{ n: 1, how: 'changed' }]);
});

test('a change whose text is not there any more is told beside the map', () => {
  const map = changeMap(run({ proposals: [proposal(1, 'no such words', 'x', { state: 'cannot apply' })] }));
  assert.deepEqual(map.elsewhere, [{ n: 1, how: 'changed', title: '' }]);
});

test('a node that is changed itself is not called affected as well', () => {
  const map = changeMap(run({ proposals: [proposal(1, '1. Hang the door', '1. Hang a door'), proposal(2, 'The door opens inwards.', 'The door opens outwards.')] }));
  assert.deepEqual(byId(map).D1.changes, [{ n: 2, how: 'changed' }]);
  assert.equal(byId(map).D1.affected, false);
});

test('a column is in the order of what it is linked to', () => {
  const text = SPEC.replace('Hang the door — D1', 'Hang the door — D2').replace('Hang the bell — D2', 'Hang the bell — D1');
  const pic = layoutMap(changeMap(run({ text, proposals: [] })), (n) => [n.id]);
  const y = (id) => pic.boxes.find((b) => b.id === id).y;
  assert.ok(y('2') < y('1'), 'the task of the upper decision stands above');
});

test('the lines that both texts share stand once', () => {
  assert.deepEqual(lineChange('a\nb\nc\nd', 'a\nx\nd').map((l) => `${l.how}:${l.text}`), [':a', 'removed:b', 'removed:c', 'added:x', ':d']);
  assert.deepEqual(lineChange('a\na', 'a').map((l) => `${l.how}:${l.text}`), [':a', 'removed:a']);
});

test('a company that gets the text twice is named once', () => {
  assert.equal(companiesOf([ANTHROPIC('opus'), ANTHROPIC('sonnet')], ' and '), 'Anthropic');
  assert.equal(companiesOf([ANTHROPIC('opus'), GOOGLE, null], ' and '), 'Anthropic and Google');
});

/* ---- the run ---- */

const SETTINGS = {
  strategy: 'claude_gemini',
  strategies: [
    { id: 'claude_pair', writer: ANTHROPIC('opus'), judge: ANTHROPIC('sonnet') },
    { id: 'claude_gemini', writer: ANTHROPIC('opus'), judge: GOOGLE },
    { id: 'one_model', writer: ANTHROPIC('opus'), judge: ANTHROPIC('opus') },
  ],
  models: [ANTHROPIC('opus'), ANTHROPIC('sonnet'), GOOGLE],
};
const PREVIEW = {
  title: 'A door that opens', folder: '/work/tree', file: 'docs/specs/SHOP-7.md',
  folders: [
    { folder: '/work/tree', branch: 'door', step: 'developer', status: 'doing', newest: '2026-12-24', building: true },
    { folder: '/work/shop', branch: 'main', step: 'architect', status: 'doing', newest: '2026-12-20' },
  ],
  cases: 23, left_out: 4, held_back: 5, rounds: { extra: [{ actor: 'architect', extra: 9 }], specs: 31 },
  golden: 0, golden_left_out: 0, calls: 3, max_calls: 6,
};

async function open(t, { runs = [run()], lang = 'en', on = () => undefined, orders = [], settings = SETTINGS, preview = PREVIEW } = {}) {
  const get = installDocument(t, lang);
  const calls = [];
  const world = { runs };
  const waiting = [];
  const saved = [];
  const started = [];
  const ctrl = createImproveController({
    el,
    getProjects: () => [{ slug: 'shop' }, { slug: 'farm' }],
    getSpecs: () => [
      { project: 'shop', id: 'SHOP-7', title: 'A door that opens', status: 'doing' },
      { project: 'shop', id: 'SHOP-1', title: 'Old', status: 'done' },
      { project: 'farm', id: 'FARM-1', title: 'A cow', status: 'todo' },
    ],
    getOrders: () => orders,
    savePrompt: async (id) => { saved.push(id); },
    onRuns: (n) => waiting.push(n),
    showRuns: () => started.push(true),
    apiFetch: async (url, options = {}) => {
      const call = { url, method: options.method ?? 'GET', body: options.body ? JSON.parse(options.body) : undefined };
      calls.push(call);
      const own = on(call, world);
      if (own instanceof Error) throw own;
      if (own !== undefined) return own;
      if (url === '/v1/improve/runs' && call.method === 'GET') {
        return { runs: world.runs.map(({ text: _text, cases: _cases, golden: _golden, ...rest }) => rest) };
      }
      if (url === '/v1/improve/settings') return settings;
      if (url.startsWith('/v1/improve/preview')) return preview;
      if (url === '/v1/improve/runs') return { run: world.runs[0] };
      const id = url.split('/')[4];
      return { run: world.runs.find((r) => r.id === id) };
    },
  });
  await ctrl.load();
  const root = ctrl.view();
  return {
    ctrl, calls, root, world, waiting, saved, started, get,
    text: () => root.textContent,
    note: () => all(root, (n) => n.attributes.role === 'status')[0].textContent,
    proposal: (n) => all(root, (x) => x.dataset.proposal === String(n))[0],
    sent: () => calls.filter((c) => c.method === 'POST'),
    dialog: () => get('improve-dialog-body'),
  };
}
const failed = (status, message) => Object.assign(new Error(message), { status, body: { error: message } });
const has = (text, ...parts) => { for (const p of parts) assert.ok(text.includes(p), `${JSON.stringify(p)} is not in: ${text}`); };
const lacks = (text, ...parts) => { for (const p of parts) assert.ok(!text.includes(p), `${JSON.stringify(p)} is in: ${text}`); };

test('a run says who wrote, who judged, where the text went and what the counts are', async (t) => {
  const w = await open(t, { runs: [run({ left_out: 6 })] });
  has(w.text(), 'left out: 6', 'opus', 'gemini-3.5-flash-lite', 'Anthropic and Google', '/work/shop', 'docs/specs/SHOP-7.md',
    'Your decisions respected. Before: 7 of 11', 'after, with all the changes: 9 of 11', 'architect 9, analyst 2, in 31 specs', 'held back: 2');
  lacks(w.text(), '%');
  assert.deepEqual(w.waiting, [1], 'the tab learns that one run waits for the owner');
});

test('a case the judge skipped or found out of place is counted apart', async (t) => {
  const w = await open(t, { runs: [run({ before: score(7, 3, { of: 11, no_answer: 1, not_applying: 5 }) })] });
  has(w.text(), 'Before: 7 of 11', 'no answer: 1', 'does not apply: 5');
});

test('the map is there as a picture and as a list, and says in words what is changed and affected', async (t) => {
  const w = await open(t);
  const svg = all(w.root, (n) => n.tagName === 'SVG')[0];
  assert.equal(svg.attributes.role, 'img');
  assert.ok(svg.attributes['aria-label']);
  has(svg.textContent, 'Task 1', 'changed', 'change 1: open', 'affected');
  const list = all(w.root, (n) => n.dataset.list === 'map')[0];
  has(list.textContent, 'Task 1', 'changed', 'because of 1', 'D1', 'affected', 'G1');
  has(w.text(), 'In another place', 'Risks');
  const box = all(svg, (n) => n.dataset.node === '1')[0] ?? all(svg, (n) => n.attributes['data-node'] === '1')[0];
  box.listeners.click();
  const picked = all(w.root, (n) => n.dataset.list === 'picked')[0];
  has(picked.textContent, 'Task 1', 'because of 1');
});

test('a proposal shows the text, the reason, its decisions and its own small test', async (t) => {
  const small = [{ case: 'SHOP-1/Q1', before: { answer: 'not respected', why: 'two handles' }, after: { answer: 'respected', why: 'one now' } }];
  const w = await open(t, { runs: [run({ proposals: [proposal(1, '1. Hang the door — D1', '1. Hang \u202e the door — D1', { checks: small })] })] });
  has(w.proposal(1).textContent, 'because of 1', 'One handle or two?', 'not respected', 'respected', 'two handles', 'one now',
    '‹U+202E›', 'decided: One');
});

test('a dropped proposal is listed with why, and has no buttons', async (t) => {
  const w = await open(t);
  const dropped = all(w.root, (n) => n.dataset.list === 'dropped')[0];
  has(dropped.textContent, 'old_text is not in the text', 'because of 3');
  assert.equal(all(dropped, (n) => n.tagName === 'BUTTON').length, 0);
});

test('accept writes one change, and the answer is read again', async (t) => {
  const w = await open(t, {
    on: (call, world) => {
      if (!call.url.endsWith('/accept')) return undefined;
      world.runs = [run({ proposals: [proposal(1, '1. Hang the door — D1', 'x', { state: 'accepted' }), run().proposals[1]] })];
      return { run: world.runs[0] };
    },
  });
  await button(w.proposal(1), 'Accept').listeners.click();
  assert.deepEqual(w.sent().map((c) => c.url), ['/v1/improve/runs/R1/proposals/1/accept']);
  has(w.proposal(1).textContent, 'accepted');
  assert.equal(button(w.proposal(1), 'Accept'), undefined);
  assert.ok(button(w.proposal(2), 'Accept'));
  has(w.note(), 'Change 1 is written');
  assert.equal(globalThis.document.activeElement?.id || globalThis.document.activeElement?.attributes?.id, 'improve-change-1', 'the owner stays at the change');
});

test('a refusal of the hub is said, and nothing on the screen claims that it was written', async (t) => {
  const w = await open(t, { on: (c) => (c.url.endsWith('/accept') ? failed(409, 'the text has changed since this run') : undefined) });
  await button(w.proposal(1), 'Accept').listeners.click();
  has(w.note(), 'the text has changed since this run');
  assert.ok(button(w.proposal(1), 'Accept'), 'it can be tried again');
  has(w.proposal(1).textContent, 'the text has changed since this run');
  lacks(w.proposal(2).textContent, 'the text has changed since this run');
  await button(w.proposal(2), 'Accept').listeners.click();
  lacks(w.proposal(1).textContent, 'the text has changed since this run');
});

test('a refusal is said in the language of the panel, without the name of the error', async (t) => {
  const refusal = async (lang, words) => {
    const w = await open(t, { lang, on: (c) => (c.url.endsWith('/accept') ? failed(409, `orders: conflict: ${words}`) : undefined) });
    await button(w.proposal(1), lang === 'pl' ? 'Przyjmij' : 'Accept').listeners.click();
    return w.note();
  };
  assert.equal(await refusal('en', 'the text has changed since this run'), 'the text has changed since this run');
  for (const [words, pl] of [
    ['the text has changed since this run', 'Tekst zmienił się od tego przebiegu, więc nic nie zapisano. Uruchom nowy przebieg.'],
    ['an improvement run is going, of SHOP-7 A door', 'Trwa już przebieg ulepszania: SHOP-7 A door.'],
    ['the decisions of shop so far are kept to check the judge', 'Dotychczasowe decyzje w projekcie shop są odłożone do sprawdzenia sędziego.'],
    ['shop has no decision of yours to judge by yet', 'W projekcie shop nie ma jeszcze Twojej decyzji, według której można oceniać.'],
    ['SHOP-7 is closed, a run improves open specs', 'SHOP-7 jest zamknięty, a przebieg ulepsza tylko otwarte specy.'],
    ['change 2: accepted already', 'Zmiana 2 jest już rozstrzygnięta.'],
    ['the run is closed, nothing in it waits for you', 'Ten przebieg już się skończył.'],
    ['the run is closed already', 'Ten przebieg już się skończył.'],
    ['something else', 'something else'],
  ]) assert.equal(await refusal('pl', words), pl);
  const w = await open(t, { lang: 'pl', on: (c) => (c.url.endsWith('/accept') ? failed(500, 'the change is written, but not all of it is recorded: orders: order not found') : undefined) });
  await button(w.proposal(1), 'Przyjmij').listeners.click();
  assert.equal(w.note(), 'Zmiana jest zapisana, ale nie wszystko udało się odnotować: orders: order not found');
});

test('reject takes a reason and does not need one', async (t) => {
  const w = await open(t, { on: (c) => (c.url.endsWith('/reject') ? { run: run() } : undefined) });
  button(w.proposal(1), 'Reject…').listeners.click();
  const field = all(w.proposal(1), (n) => n.tagName === 'TEXTAREA')[0];
  assert.equal(globalThis.document.activeElement, field);
  assert.equal(field.attributes.maxlength, '2000');
  field.value = 'one handle is enough';
  field.listeners.input({ target: field });
  await all(w.proposal(1), (n) => n.tagName === 'FORM')[0].listeners.submit({ preventDefault() {} });
  assert.deepEqual(w.sent().at(-1), { url: '/v1/improve/runs/R1/proposals/1/reject', method: 'POST', body: { reason: 'one handle is enough' } });

  button(w.proposal(2), 'Reject…').listeners.click();
  await all(w.proposal(2), (n) => n.tagName === 'FORM')[0].listeners.submit({ preventDefault() {} });
  assert.deepEqual(w.sent().at(-1).body, { reason: '' });
});

test('a reason being written is not lost when something changes elsewhere', async (t) => {
  const w = await open(t);
  button(w.proposal(1), 'Reject…').listeners.click();
  const field = all(w.proposal(1), (n) => n.tagName === 'TEXTAREA')[0];
  const before = w.calls.length;
  w.ctrl.onHubEvent({ subject: 'improve/R1' });
  await settled();
  assert.equal(all(w.proposal(1), (n) => n.tagName === 'TEXTAREA')[0], field);
  assert.equal(w.calls.length, before);
  button(w.proposal(1), 'Cancel').listeners.click();
  await settled();
  assert.ok(w.calls.length > before, 'what was missed is read afterwards');
});

test('what changed while a reason was written is read when another run is chosen', async (t) => {
  const w = await open(t, { runs: [run(), run({ id: 'R2', title: 'Second' })] });
  button(w.proposal(1), 'Reject…').listeners.click();
  w.ctrl.onHubEvent({ subject: 'improve/R2' });
  await settled();
  const before = w.calls.length;
  await all(w.root, (n) => n.dataset.run === 'R2')[0].listeners.click();
  await settled();
  assert.deepEqual(w.calls.slice(before).map((c) => c.url), ['/v1/improve/runs', '/v1/improve/runs/R2']);
});

test('a reason stays in its field when the hub refuses it', async (t) => {
  const w = await open(t, { on: (c) => (c.url.endsWith('/reject') ? failed(500, 'the disk is full') : undefined) });
  button(w.proposal(1), 'Reject…').listeners.click();
  const area = () => all(w.proposal(1), (n) => n.tagName === 'TEXTAREA')[0];
  area().listeners.input({ target: { value: 'one handle is enough' } });
  await all(w.proposal(1), (n) => n.tagName === 'FORM')[0].listeners.submit({ preventDefault() {} });
  assert.equal(area().value, 'one handle is enough');
  assert.equal(button(w.proposal(1), 'Reject').disabled, false, 'it can be sent again');
  has(w.proposal(1).textContent, 'the disk is full');
});

test('stopping says what became of the run, and the focus stays with it', async (t) => {
  for (const [state, label, over, words] of [
    ['running', 'Stop', 'stopped', 'The run is stopped.'], ['waiting', 'Close without the rest', 'closed', 'The run is closed.'],
  ]) {
    const w = await open(t, {
      runs: [run({ state })],
      on: (c, world) => { if (c.url.endsWith('/stop')) world.runs = [run({ state: over })]; return undefined; },
    });
    button(w.root, label).focus();
    await button(w.root, label).listeners.click();
    assert.equal(w.note(), words);
    assert.equal(globalThis.document.activeElement?.dataset.run, 'R1', 'the button is gone, the run is not');
  }
  const w = await open(t, { on: (c) => (c.url.endsWith('/stop') ? failed(500, 'the disk is full') : undefined) });
  await button(w.root, 'Close without the rest').listeners.click();
  assert.equal(w.note(), 'the disk is full');
  assert.equal(globalThis.document.activeElement, button(w.root, 'Close without the rest'));
});

test('a reason for one change stays when another one is accepted', async (t) => {
  const w = await open(t, {
    on: (c) => (c.url.endsWith('/accept') ? { run: run({ proposals: [run().proposals[0], proposal(2, 'x', 'y', { state: 'accepted' })] }) } : undefined),
  });
  button(w.proposal(1), 'Reject…').listeners.click();
  const area = () => all(w.proposal(1), (n) => n.tagName === 'TEXTAREA')[0];
  area().listeners.input({ target: { value: 'one handle is enough' } });
  await button(w.proposal(2), 'Accept').listeners.click();
  assert.equal(area()?.value, 'one handle is enough');
  has(w.proposal(2).textContent, 'accepted');
  assert.equal(globalThis.document.activeElement?.attributes.id, 'improve-change-2');
});

test('a reason for a change that another one made impossible does not keep the panel from reading', async (t) => {
  for (const [state, written, words, became = 'cannot apply'] of [
    ['closed', 'one handle is enough', 'Change 2 is written. Change 1 cannot be made any more, so your reason for it was not sent.'],
    ['closed', '', 'Change 2 is written.'],
    ['waiting', 'one handle is enough', 'Change 2 is written. Change 1 cannot be made any more, so your reason for it was not sent.'],
    ['waiting', 'one handle is enough', 'Change 2 is written. Change 1 was decided meanwhile, so your reason for it was not sent.', 'accepted'],
  ]) {
    const w = await open(t, {
      on: (c, world) => {
        if (!c.url.endsWith('/accept')) return undefined;
        const [first, second] = run().proposals;
        world.runs = [run({ state, proposals: [{ ...first, state: became }, { ...second, state: 'accepted' }, proposal(3, 'a', 'b')] })];
        return { run: world.runs[0] };
      },
    });
    button(w.proposal(1), 'Reject…').listeners.click();
    all(w.proposal(1), (n) => n.tagName === 'TEXTAREA')[0].listeners.input({ target: { value: written } });
    const before = w.calls.length;
    await button(w.proposal(2), 'Accept').listeners.click();
    assert.equal(w.note(), words);
    assert.deepEqual(w.calls.slice(before + 1).map((c) => c.url), ['/v1/improve/runs', '/v1/improve/runs/R1']);
    assert.equal(w.waiting.at(-1), state === 'waiting' ? 1 : 0, 'the tab counts again');
    assert.equal(globalThis.document.activeElement?.attributes.id, 'improve-change-2');
  }
});

test('the map keeps its focus and its place when it is drawn again', async (t) => {
  const w = await open(t, { runs: [run(), run({ id: 'R2', title: 'Second' })] });
  const frame = () => all(w.root, (n) => n.attributes.class === 'improve-map-frame')[0];
  const before = frame();
  before.scrollLeft = 120;
  before.scrollTop = 40;
  before.focus();
  await w.ctrl.load();
  assert.notEqual(frame(), before);
  assert.equal(globalThis.document.activeElement, frame());
  assert.deepEqual([frame().scrollLeft, frame().scrollTop], [120, 40]);
  await all(w.root, (n) => n.dataset.run === 'R2')[0].listeners.click();
  assert.equal(frame().scrollLeft, undefined, 'another run starts at its beginning');
});

test('why a run failed is said in the language of the panel', async (t) => {
  for (const [error, pl] of [
    ['the judge, before: sonnet did not answer in 10m0s', 'Ocena przed zmianami: sonnet nie odpowiada od 10m0s'],
    ['the writer: opus gave no answer that can be read, twice: there is no JSON in it', 'Pisanie zmian: opus: dwa razy odpowiedź, której nie da się odczytać: there is no JSON in it'],
    ['the golden test "gt-1", after: opus answered with more than 256 KB', 'Złoty test "gt-1", po zmianach: opus: odpowiedź ma ponad 256 KB'],
    ['the judge, after: on the decisions kept from it: opus: claude exited: no credit', 'Ocena po zmianach: na odłożonych decyzjach: opus: claude exited: no credit'],
  ]) {
    has((await open(t, { lang: 'pl', runs: [run({ state: 'failed', error })] })).text(), pl);
    has((await open(t, { runs: [run({ state: 'failed', error })] })).text(), error);
  }
});

test('why a change was dropped or cannot be made is said in the language of the panel, and the owner\'s reason stays theirs', async (t) => {
  const once = 'the text it replaces is not there exactly once';
  for (const [lang, words, said] of [
    ['en', once, once],
    ['pl', once, 'Tekst, który ta zmiana zastępuje, nie występuje dokładnie raz.'],
    ['pl', 'it touches a protected part of the spec (the frontmatter, ## Decisions)', 'Zmiana dotyka chronionej części speca.'],
    ['pl', 'it changes nothing', 'Ta zmiana niczego nie zmienia.'],
    ['pl', 'it gives no reason', 'Ta zmiana nie ma uzasadnienia.'],
    ['pl', 'it names no case, so nothing can test it', 'Ta zmiana nie wskazuje żadnej decyzji, więc nie da się jej sprawdzić.'],
    ['pl', 'it names "C99", which is no case of this run', 'Ta zmiana wskazuje "C99", a takiej decyzji nie ma w tym przebiegu.'],
    ['pl', 'it does not go together with a change before it', 'Ta zmiana nie zgadza się z wcześniejszą zmianą.'],
    ['pl', 'a run keeps at most 10', 'Przebieg zachowuje najwyżej 10 zmian.'],
    ['pl', 'the text would be over 64 KB', 'Tekst miałby ponad 64 KB.'],
  ]) {
    const w = await open(t, { lang, runs: [run({
      proposals: [proposal(1, 'x', 'y', { state: 'cannot apply', reason: words }), proposal(2, 'x', 'y', { state: 'rejected', reason: once })],
      dropped: [proposal(3, 'x', 'y', { state: '', dropped: words })],
    })] });
    has(w.proposal(1).textContent, `: ${said}`);
    has(all(w.root, (n) => n.dataset.list === 'dropped')[0].textContent, said);
    has(w.proposal(2).textContent, once);
  }
});

test('only runs that wait for the owner are counted for the tab', async (t) => {
  const w = await open(t, { runs: [run(), run({ id: 'R2', state: 'closed' }), run({ id: 'R3', state: 'failed' })] });
  assert.deepEqual(w.waiting, [1]);
});

test('an older list does not replace a newer one', async (t) => {
  let hold;
  const w = await open(t, {
    on: (c) => (c.url === '/v1/improve/runs' && hold === null ? new Promise((done) => { hold = () => done({ runs: [] }); }) : undefined),
  });
  hold = null;
  const slow = w.ctrl.load();
  await w.ctrl.load();
  hold();
  await slow;
  lacks(w.text(), 'No run yet');
});

test('the focus and what is unfolded stay when the runs are read again', async (t) => {
  const w = await open(t);
  const list = () => all(w.root, (n) => n.dataset.list === 'map')[0];
  const before = list();
  before.open = true;
  before.listeners.toggle();
  button(w.proposal(2), 'Accept').focus();
  await w.ctrl.load();
  assert.notEqual(list(), before);
  assert.equal(list().open, true);
  assert.equal(globalThis.document.activeElement, button(w.proposal(2), 'Accept'));
});

test('a new row has no result to lose', async (t) => {
  const row = '| G3 | The floor is clean | browser | by hand | — |';
  const w = await open(t, { runs: [run({ proposals: [proposal(1, row, `${row}\n| G4 | The mat lies flat | local | \`just mat\` | — |`)] })] });
  lacks(w.proposal(1).textContent, 'no longer count');
});

test('a change of a row says that its result will no longer count', async (t) => {
  const w = await open(t, { runs: [run({ proposals: [proposal(1, 'The door opens |', 'The door opens at once |'), run().proposals[1]] })] });
  has(w.proposal(1).textContent, 'G1', 'no longer count');
  lacks(w.proposal(2).textContent, 'no longer count');
});

test('a text of which only a part was taken was not scored, and a new run is offered', async (t) => {
  const some = (a, b, state) => run({ state, proposals: [proposal(1, 'x', 'y', { state: a }), proposal(2, 'x', 'y', { state: b, reason: 'no' })] });
  const w = await open(t, { runs: [some('accepted', 'rejected', 'closed')] });
  has(w.text(), 'was not scored', 'Reason: no');
  assert.ok(button(w.root, 'New run on this text'));
  has((await open(t, { runs: [some('accepted', 'open', 'stopped')] })).text(), 'was not scored');
  for (const [a, b, state] of [['accepted', 'accepted', 'closed'], ['rejected', 'rejected', 'closed'], ['accepted', 'open', 'waiting'], ['open', 'open', 'stopped']]) {
    const other = await open(t, { runs: [some(a, b, state)] });
    lacks(other.text(), 'was not scored');
  }
});

test('each state of a run is told in words, and only a run that is not over can be stopped', async (t) => {
  for (const [state, step, words, stop] of [
    ['running', 'writing', 'writing the changes', 'Stop'],
    ['waiting', '', 'waiting for your decisions', 'Close without the rest'],
    ['failed', '', 'failed', ''],
    ['interrupted', '', 'interrupted', ''],
    ['stopped', '', 'stopped', ''],
    ['closed', '', 'closed', ''],
  ]) {
    const w = await open(t, { runs: [run({ state, step, error: state === 'failed' ? 'no valid JSON twice' : '' })] });
    has(w.text(), words);
    if (state === 'failed') has(w.text(), 'no valid JSON twice');
    assert.equal(Boolean(button(w.root, 'Stop') ?? button(w.root, 'Close without the rest')), Boolean(stop), state);
    if (stop) {
      await button(w.root, stop).listeners.click();
      assert.equal(w.sent().at(-1).url, '/v1/improve/runs/R1/stop');
    }
  }
});

test('changes of a run that is over can no longer be taken', async (t) => {
  const w = await open(t, { runs: [run({ state: 'stopped' })] });
  assert.equal(button(w.proposal(1), 'Accept'), undefined);
});

test('a judge weaker than "always the recommended" is called so', async (t) => {
  const check = (before, after) => run({ kind: 'prompt', order_id: 'ord-improve-judge', text: 'x', held_back_check: { of: 12, rule: 9, before, after, left_out: 1 } });
  const weak = await open(t, { runs: [check(7, 8)] });
  has(weak.text(), '7 of 12', '8 of 12', '9 of 12', 'weaker than the rule');
  const good = await open(t, { runs: [check(7, 9)] });
  lacks(good.text(), 'weaker than the rule');
});

test('golden tests show both results, and the ones that did not run', async (t) => {
  const out = (answer, output) => ({ output, answer, why: `why ${answer}` });
  const w = await open(t, {
    runs: [run({
      kind: 'prompt', text: 'x',
      golden: [
        { id: 'gt-1', input: 'a door', expected: 'open', before: out('failed', 'shut'), after: out('passed', 'open now') },
        { id: 'gt-2', input: 'a mat', expected: 'flat', not_run: true },
      ],
    })],
  });
  const list = all(w.root, (n) => n.dataset.list === 'golden')[0];
  has(list.textContent, 'a door', 'failed', 'passed', 'shut', 'open now', 'a mat', 'not run');
});

test('with no runs the tab says what a run is, and a list that cannot be read says why', async (t) => {
  const w = await open(t, { runs: [] });
  has(w.text(), 'No run yet');
  const broken = await open(t, { on: (c) => (c.url === '/v1/improve/runs' ? failed(500, 'the disk is full') : undefined) });
  has(broken.text(), 'the disk is full');
});

test('an older answer does not replace a newer one', async (t) => {
  let hold;
  const two = [run(), run({ id: 'R2', title: 'Second', created_at: '2026-12-23T10:00:00Z' })];
  const w = await open(t, {
    runs: two,
    on: (c) => (c.url === '/v1/improve/runs/R2' && !hold ? new Promise((done) => { hold = () => done({ run: two[1] }); }) : undefined),
  });
  const pick = (title) => all(w.root, (n) => n.dataset.run && n.textContent.includes(title))[0];
  const slow = pick('Second').listeners.click();
  await settled();
  await pick('A door').listeners.click();
  hold();
  await slow;
  assert.equal(all(w.root, (n) => n.tagName === 'ARTICLE')[0].children[0].children[0].children[0].textContent, 'A door that opens');
});

/* ---- the start dialog ---- */

const field = (w, id) => all(w.dialog(), (n) => n.attributes.id === id)[0];
const change = async (node, value) => { node.value = value; node.listeners.change({ target: node }); await settled(); await settled(); };
const submit = async (w) => { await all(w.dialog(), (n) => n.tagName === 'FORM')[0].listeners.submit({ preventDefault() {} }); };

test('the dialog names models, companies, calls, money, decisions, folder and extra rounds', async (t) => {
  const w = await open(t);
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  assert.equal(w.get('improve-dialog').open, true);
  has(w.dialog().textContent, 'opus', 'gemini-3.5-flash-lite', 'Anthropic and Google', '3, at most 6', 'charged', '23', 'left out: 4',
    'held back: 5', 'architect 9, in 31 specs', '/work/tree', 'docs/specs/SHOP-7.md');
  has(w.dialog().textContent, 'becomes “not run”');
  const spec = field(w, 'improve-spec');
  assert.deepEqual(spec.children.map((o) => o.attributes.value), ['SHOP-7'], 'only specs that are open, of this project');
  assert.equal(field(w, 'improve-folder').value, '/work/tree', 'it opens on the checkout worked on last');
});

test('the file that is sent for reading beside the spec is named, in the dialog and in the run', async (t) => {
  const extra_file = 'docs/specs/SHOP-7.contract.md';
  for (const [lang, label] of [['en', 'Also sent, for reading only'], ['pl', 'Wysyłany też, tylko do czytania']]) {
    const w = await open(t, { lang, runs: [run({ extra_file })], preview: { ...PREVIEW, extra_file } });
    has(w.text(), label, extra_file);
    await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
    has(w.dialog().textContent, label, extra_file);
    const none = await open(t, { lang });
    await none.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
    lacks(none.text() + none.dialog().textContent, label);
  }
});

test('what there is none of is not counted in the dialog', async (t) => {
  const w = await open(t, { preview: { ...PREVIEW, cases: 3, left_out: 0, held_back: 0 } });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  const facts = all(w.dialog(), (n) => n.tagName === 'DD').map((n) => n.textContent);
  assert.ok(facts.includes('3'), facts.join(' | '));
  lacks(w.dialog().textContent, ' · 0');
});

test('the pair can be another one for this run, and the companies follow', async (t) => {
  const w = await open(t);
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await change(field(w, 'improve-judge'), 'claude-cli/sonnet');
  has(w.dialog().textContent, 'Anthropic');
  lacks(all(w.dialog(), (n) => n.dataset.fact === 'companies')[0].textContent, 'Google');
  await submit(w);
  assert.deepEqual(w.sent().at(-1).body, {
    kind: 'spec', project: 'shop', spec_id: 'SHOP-7', folder: '/work/tree',
    writer: { provider: 'claude-cli', model: 'opus' }, judge: { provider: 'claude-cli', model: 'sonnet' },
  });
  assert.ok(!w.calls.some((c) => c.method === 'PUT'), 'the choice in Settings stays');
  assert.equal(w.get('improve-dialog').open, false);
});

test('another checkout is asked about before anything starts', async (t) => {
  const w = await open(t);
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await change(field(w, 'improve-folder'), '/work/shop');
  assert.ok(w.calls.at(-1).url.includes(`folder=${encodeURIComponent('/work/shop')}`));
});

test('a started run is the one on the screen, and is started once', async (t) => {
  const fresh = run({ id: 'R9', title: 'The new one', state: 'running', proposals: [], created_at: '2026-12-25T10:00:00Z' });
  const w = await open(t, {
    on: (c, world) => {
      if (c.method !== 'POST') return undefined;
      world.runs = [run(), fresh];
      return { run: fresh };
    },
  });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await Promise.all([submit(w), submit(w)]);
  assert.equal(w.sent().length, 1);
  assert.equal(w.started.length, 1, 'the tab with the runs is shown');
  assert.equal(all(w.root, (n) => n.tagName === 'ARTICLE')[0].children[0].children[0].children[0].textContent, 'The new one');
});

test('an older preview does not replace a newer one, and the focus stays in its field', async (t) => {
  let hold;
  const w = await open(t, {
    on: (c) => (c.url.includes('folder=%2Fwork%2Fshop') ? new Promise((done) => { hold = () => done({ ...PREVIEW, folder: '/work/shop', cases: 99 }); }) : undefined),
  });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await change(field(w, 'improve-folder'), '/work/shop');
  globalThis.document.activeElement = { id: 'improve-folder' };
  await change(field(w, 'improve-folder'), '/work/tree');
  assert.equal(globalThis.document.activeElement, w.get('improve-folder'));
  hold();
  await settled();
  assert.equal(field(w, 'improve-folder').value, '/work/tree');
  lacks(w.dialog().textContent, '99');
});

test('a refused start keeps the dialog and says why', async (t) => {
  const w = await open(t, { on: (c) => (c.method === 'POST' ? failed(409, 'another run is going') : undefined) });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await submit(w);
  assert.equal(w.get('improve-dialog').open, true);
  has(w.dialog().textContent, 'another run is going');
});

test('a start that fails after its dialog was closed is said in the view', async (t) => {
  let fail;
  const w = await open(t, { on: (c) => (c.method === 'POST' ? new Promise((_, no) => { fail = () => no(failed(409, 'another run is going')); }) : undefined) });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  const sent = submit(w);
  await new Promise(setImmediate);
  w.get('improve-dialog').close();
  fail();
  await sent;
  has(w.note(), 'The run did not start: another run is going');
  assert.equal(w.started.length, 1, 'the tab with the runs is shown, where it is said');
});

test('what stops the text chosen after Start is not said of the run that started', async (t) => {
  let answer;
  const w = await open(t, {
    on: (c) => {
      if (c.method === 'POST') return new Promise((yes) => { answer = () => yes({ run: run() }); });
      return c.url.includes('folder=%2Fwork%2Fshop') ? failed(400, 'there is no text to improve') : undefined;
    },
  });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  const sent = submit(w);
  await new Promise(setImmediate);
  await change(field(w, 'improve-folder'), '/work/shop');
  has(w.dialog().textContent, 'there is no text to improve');
  answer();
  await sent;
  assert.equal(w.note(), '');
  assert.equal(w.started.length, 1);
});

test('why a start failed stays in the dialog when a later preview answers, until the next choice', async (t) => {
  let fail;
  let show;
  const w = await open(t, {
    on: (c) => {
      if (c.method === 'POST') return new Promise((_, no) => { fail = () => no(failed(409, 'another run is going')); });
      return c.url.includes('folder=%2Fwork%2Fshop') ? new Promise((yes) => { show = () => yes({ ...PREVIEW, folder: '/work/shop', problem: 'there is no text to improve' }); }) : undefined;
    },
  });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  const sent = submit(w);
  await new Promise(setImmediate);
  const chosen = change(field(w, 'improve-folder'), '/work/shop');
  await new Promise(setImmediate);
  fail();
  await sent;
  has(w.dialog().textContent, 'another run is going');
  await submit(w);
  has(w.dialog().textContent, 'another run is going. Not started: the hub has not said yet what would be sent.');
  lacks(w.dialog().textContent, 'sent..');
  show();
  await chosen;
  has(w.dialog().textContent, 'another run is going. This run cannot start: there is no text to improve');
  assert.equal(w.started.length, 0);
  await change(field(w, 'improve-folder'), '/work/tree');
  lacks(w.dialog().textContent, 'another run is going');
});

test('a start refused and then accepted is not said to have failed', async (t) => {
  let refused = false;
  const w = await open(t, {
    on: (c) => {
      if (c.method !== 'POST' || refused) return undefined;
      refused = true;
      return failed(409, 'another run is going');
    },
  });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await submit(w);
  has(w.dialog().textContent, 'another run is going');
  await submit(w);
  assert.equal(w.get('improve-dialog').open, false);
  assert.equal(w.note(), '');
  assert.equal(w.started.length, 1);
});

test('a run that starts does not close a dialog opened after it', async (t) => {
  let answer;
  const w = await open(t, { on: (c) => (c.method === 'POST' ? new Promise((yes) => { answer = () => yes({ run: run() }); }) : undefined) });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  const sent = submit(w);
  await new Promise(setImmediate);
  w.get('improve-dialog').close();
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  answer();
  await sent;
  assert.equal(w.get('improve-dialog').open, true);
});

test('what would stop the run is said before it is started', async (t) => {
  const w = await open(t, { preview: { ...PREVIEW, problem: 'the spec is closed' } });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  has(w.dialog().textContent, 'the spec is closed');
  lacks(w.dialog().textContent, '3, at most 6');
});

test('what would stop the run is said in the language of the panel, and nothing is sent', async (t) => {
  for (const [lang, problem, words] of [
    ['pl', 'a spec in a run is at most 64 KB, this one has 80', 'Spec w przebiegu może mieć najwyżej 64 KB, ten ma 80.'],
    ['pl', "a spec's extra file in a run is at most 64 KB, this one has 80", 'Dodatkowy plik speca w przebiegu może mieć najwyżej 64 KB, ten ma 80.'],
    ['pl', 'there is no text to improve', 'Nie ma tekstu do ulepszenia.'],
    ['pl', 'SHOP-7 is closed, a run improves open specs', 'SHOP-7 jest zamknięty, a przebieg ulepsza tylko otwarte specy.'],
    ['pl', 'shop has no decision of yours to judge by yet', 'W projekcie shop nie ma jeszcze Twojej decyzji'],
    ['pl', 'specflow: spec not found', 'Nie ma już tego speca.'],
    ['pl', 'specflow: the folder is not a checkout of the project', 'Ten folder nie jest kopią roboczą projektu.'],
    ['en', 'specflow: spec not found', 'This run cannot start: spec not found'],
  ]) {
    const w = await open(t, { lang, preview: { ...PREVIEW, problem } });
    await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
    has(w.dialog().textContent, words);
    assert.equal(field(w, 'improve-start').disabled, false, 'the button says why, it is not dead');
    await submit(w);
    assert.deepEqual(w.sent(), []);
    has(w.dialog().textContent, words);
  }
});

test('nothing is sent while it is not known what it would be', async (t) => {
  let hold;
  const w = await open(t, { on: (c) => (c.url.startsWith('/v1/improve/preview') ? new Promise((done) => { hold = () => done(PREVIEW); }) : undefined) });
  const opened = w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await settled();
  await submit(w);
  assert.deepEqual(w.sent(), []);
  has(w.dialog().textContent, 'Not started');
  hold();
  await opened;
  lacks(w.dialog().textContent, 'Not started');
  await submit(w);
  assert.equal(w.sent().length, 1);
});

test('models that cannot be read stay said, and nothing is started without them', async (t) => {
  const w = await open(t, { on: (c) => (c.url === '/v1/improve/settings' ? failed(500, 'the disk is full') : undefined) });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  has(w.dialog().textContent, 'The models could not be read (the disk is full)', '23');
  await submit(w);
  assert.deepEqual(w.sent(), []);
  has(w.dialog().textContent, 'The models could not be read');
});

test('the folders of one spec are not offered for another, and stay when one of them cannot be read', async (t) => {
  let hold;
  const w = await open(t, {
    on: (c) => {
      if (c.url.includes('spec_id=FARM-1')) return new Promise((done) => { hold = () => done({ ...PREVIEW, folder: '/work/farm', folders: [{ folder: '/work/farm' }] }); });
      return c.url.includes('folder=%2Fwork%2Fshop') ? failed(500, 'the disk is full') : undefined;
    },
  });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  await change(field(w, 'improve-folder'), '/work/shop');
  has(w.dialog().textContent, 'the disk is full');
  assert.equal(field(w, 'improve-folder').value, '/work/shop', 'another folder can still be chosen');
  await change(field(w, 'improve-project'), 'farm');
  assert.equal(field(w, 'improve-folder'), undefined);
  lacks(w.dialog().textContent, 'the disk is full');
  hold();
  await settled();
  assert.deepEqual(field(w, 'improve-folder').children.map((o) => o.attributes.value), ['/work/farm']);
  field(w, 'improve-spec').listeners.change({ target: { value: 'FARM-1' } });
  assert.equal(field(w, 'improve-folder'), undefined);
});

test('a new run on a spec that was closed since says that it opened another one', async (t) => {
  const w = await open(t);
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-1' });
  has(w.dialog().textContent, 'SHOP-1 is not open any more. This is SHOP-7.');
  await change(field(w, 'improve-spec'), 'SHOP-7');
  lacks(w.dialog().textContent, 'SHOP-1 is not open');
  for (const [id, value] of [['improve-project', 'farm'], ['improve-kind-prompt', 'prompt']]) {
    await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-1' });
    has(w.dialog().textContent, 'SHOP-1 is not open any more');
    await change(field(w, id), value);
    lacks(w.dialog().textContent, 'SHOP-1 is not open');
  }
  await w.ctrl.openDialog({ project: 'shop' });
  lacks(w.dialog().textContent, 'not open any more');
});

test('a prompt is saved before a run on it, and its golden tests are counted', async (t) => {
  const w = await open(t, {
    orders: [{ id: 'o1', name: 'Judge' }, { id: 'o2', name: 'Writer' }],
    preview: { ...PREVIEW, folders: [], folder: '', file: '', golden: 5, golden_left_out: 2, calls: 13, max_calls: 16 },
  });
  await w.ctrl.openDialog({ kind: 'prompt', project: 'shop', orderId: 'o2' });
  assert.deepEqual(w.saved, ['o2']);
  w.saved.length = 0;
  has(w.dialog().textContent, '13, at most 16', 'not run: 2');
  assert.equal(field(w, 'improve-prompt').value, 'o2');
  await submit(w);
  assert.deepEqual(w.saved, ['o2'], 'what was typed since is in the run too');
  assert.deepEqual(w.sent().at(-1).body, { kind: 'prompt', project: 'shop', order_id: 'o2',
    writer: { provider: 'claude-cli', model: 'opus' }, judge: { provider: 'pi-cli', model: 'gemini-3.5-flash-lite' } });
});

test('a model that cannot be used is there with why, and cannot be chosen', async (t) => {
  const off = { ...GOOGLE, available: false, hint: 'pi is not installed' };
  const w = await open(t, { settings: { ...SETTINGS, models: [ANTHROPIC('opus'), ANTHROPIC('sonnet'), off] } });
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  const option = field(w, 'improve-judge').children.find((o) => o.attributes.value === 'pi-cli/gemini-3.5-flash-lite');
  has(option.textContent, 'pi is not installed');
  assert.equal(option.disabled, true);
});

test('the same in Polish', async (t) => {
  const w = await open(t, { lang: 'pl' });
  has(w.text(), 'Twoje decyzje uszanowane. Przed: 7 z 11', 'po wszystkich zmianach: 9 z 11', 'zmienione', 'dotknięte');
  await w.ctrl.openDialog({ project: 'shop', specId: 'SHOP-7' });
  has(w.dialog().textContent, 'Anthropic i Google', '3, najwyżej 6');
});

/* ---- Settings ---- */

test('the strategy is read from the hub, saved by a button and named with its companies', async (t) => {
  const get = installDocument(t, 'en');
  const calls = [];
  const view = createImproveSettings({
    el,
    apiFetch: async (url, options = {}) => {
      calls.push({ url, method: options.method ?? 'GET', body: options.body ? JSON.parse(options.body) : undefined });
      return { ...SETTINGS, strategy: options.body ? JSON.parse(options.body).strategy : SETTINGS.strategy };
    },
  });
  await view.show();
  const root = get('settings-body-improve');
  const radios = all(root, (n) => n.tagName === 'INPUT');
  assert.deepEqual(radios.map((r) => [r.attributes.value, r.checked]), [['claude_pair', false], ['claude_gemini', true], ['one_model', false]]);
  has(root.textContent, 'Claude writes, Gemini judges', 'Anthropic and Google', 'gemini-3.5-flash-lite');
  radios[0].checked = true;
  radios[0].listeners.change({ target: radios[0] });
  assert.equal(calls.length, 1, 'a choice alone changes nothing in the hub');
  await all(root, (n) => n.tagName === 'FORM')[0].listeners.submit({ preventDefault() {} });
  assert.deepEqual(calls.at(-1), { url: '/v1/improve/settings', method: 'PUT', body: { strategy: 'claude_pair' } });
  has(all(root, (n) => n.attributes.role === 'status')[0].textContent, 'Saved');
});

test('settings that cannot be read or saved say why', async (t) => {
  const get = installDocument(t, 'en');
  let broken = true;
  const view = createImproveSettings({ el, apiFetch: async (_url, o = {}) => { if (broken || o.method) throw failed(500, 'the disk is full'); return SETTINGS; } });
  await view.show();
  has(get('settings-body-improve').textContent, 'the disk is full');
  broken = false;
  await view.show();
  await all(get('settings-body-improve'), (n) => n.tagName === 'FORM')[0].listeners.submit({ preventDefault() {} });
  has(get('settings-body-improve').textContent, 'the disk is full');
  lacks(get('settings-body-improve').textContent, 'Saved');
});

test('a choice not saved yet stays when Settings are shown again, and is sent once', async (t) => {
  const get = installDocument(t, 'en');
  const calls = [];
  const off = { ...GOOGLE, available: false, hint: 'pi is not installed' };
  const view = createImproveSettings({
    el,
    apiFetch: async (_url, o = {}) => {
      calls.push(o.method ?? 'GET');
      return { ...SETTINGS, models: [ANTHROPIC('opus'), ANTHROPIC('sonnet'), off] };
    },
  });
  await view.show();
  const root = get('settings-body-improve');
  const radio = (id) => all(root, (n) => n.tagName === 'INPUT' && n.attributes.value === id)[0];
  has(root.textContent, 'Cannot be used now: pi is not installed');
  radio('one_model').listeners.change();
  await view.show();
  assert.equal(radio('one_model').checked, true);
  const form = all(root, (n) => n.tagName === 'FORM')[0];
  await Promise.all([form.listeners.submit({ preventDefault() {} }), form.listeners.submit({ preventDefault() {} })]);
  assert.equal(calls.filter((m) => m === 'PUT').length, 1);
});

/* ---- wiring ---- */

test('a change of a run reaches the panel through both lists of events', () => {
  assert.ok(DEFAULT_HUB_EVENTS.includes('improve_changed'));
  assert.ok(readFileSync(path.join(ASSETS_DIR, 'core/sse-worker.js'), 'utf8').includes("'improve_changed'"));
  assert.ok(readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8').includes("'improve_changed'"));
});
