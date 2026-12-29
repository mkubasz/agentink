/* What an improvement run changes and what that touches (INK-2, D21): a spec as its goal,
   decisions, tasks and gate rows, a prompt as its headed parts. Pure, no DOM. The lines of
   a plan are read as the hub reads them (internal/platform/specguard). */

const TASK = /^- \[[ xX]\] (?:(\d+)\. |fix: ([^\s:]+) — )?(.*)$/;
const PROVED = /\bproved by\b/gi;
const DECISION = /\bD\d+\b/g;
const DECIDED = /^[-*#|\s]*(D\d+)\b[\s:|—–-]*(.*)$/;
const HEADING = /^(#{1,6})\s+(.+?)\s*#*$/;
const COLUMNS = ['goal', 'decision', 'task', 'row', 'prompt', 'part', 'golden'];

/** More nodes than this are too many to look at: only what changes is drawn then. */
const BIG = 30;

const plain = (text) => text.replace(/`|\*\*/g, '').replace(/\s+/g, ' ').trim();
const squeezed = (lines) => lines.map((l) => l.trim()).filter(Boolean).join('\n');

function linesOf(text) {
  let fenced = false;
  return String(text ?? '').split('\n').map((raw) => {
    const line = raw.replace(/\r$/, '');
    const fence = line.trim().startsWith('```');
    if (fence) fenced = !fenced;
    return { line, code: fence || fenced };
  });
}

/* The lines under `## name`, up to the next heading of that level. */
function under(lines, name) {
  const from = lines.findIndex((l) => !l.code && l.line.trim() === `## ${name}`) + 1;
  if (!from) return [0, 0];
  const next = lines.findIndex((l, i) => i >= from && !l.code && l.line.startsWith('## '));
  return [from, next < 0 ? lines.length : next];
}

const cellsOf = (line) => line.trim().replace(/^\|/, '').replace(/(?<!\\)\|$/, '').split(/(?<!\\)\|/)
  .map((c) => c.trim().replaceAll('\\|', '|'));

/* The nodes of a spec by their key, and the lines that no node holds. */
function readSpec(text) {
  const lines = linesOf(text);
  const nodes = new Map();
  const held = new Set();
  const add = (kind, id, title, from, to, refs = {}) => {
    const key = `${kind} ${id}`;
    const body = squeezed(lines.slice(from, to).map((l) => l.line));
    for (let i = from; i < to; i++) held.add(i);
    const same = nodes.get(key);
    if (same) same.body += `\n${body}`;
    else nodes.set(key, { key, kind, id, title: plain(title), body, decisions: refs.decisions ?? [], runs: refs.runs ?? [] });
  };

  let [from, to] = under(lines, 'Summary');
  add('goal', 'goal', lines.slice(from, to).map((l) => l.line).join(' '), from, to);

  [from, to] = under(lines, 'Decisions');
  for (let i = from; i < to; i++) {
    const m = lines[i].code ? null : DECIDED.exec(lines[i].line);
    if (!m) continue;
    const end = until(lines, i + 1, to, (l) => !l.line.trim() || l.code || DECIDED.test(l.line) || HEADING.test(l.line));
    add('decision', m[1], [m[2], ...lines.slice(i + 1, end).map((l) => l.line)].join(' ').replace(/\|/g, ' '), i, end);
    i = end - 1;
  }

  [from, to] = under(lines, 'Plan');
  let table = false;
  for (let i = from; i < to; i++) {
    const { line, code } = lines[i];
    if (code) continue;
    const m = TASK.exec(line);
    if (m) {
      const end = until(lines, i + 1, to, (l) => l.code || !l.line.startsWith('  ') || !l.line.trim());
      const task = readTask([m[3], ...lines.slice(i + 1, end).map((l) => l.line.trim())].join(' '));
      add('task', m[1] ?? (m[2] ? `fix ${m[2]}` : task.title), task.title, i, end, task);
      i = end - 1;
      continue;
    }
    if (!line.trim().startsWith('|')) {
      table = false;
      continue;
    }
    const cells = cellsOf(line);
    if (cells[0] === '#' && cells[1]?.toLowerCase() === 'behaviour') table = true;
    else if (table && !cells.every((c) => /^:?-+:?$/.test(c))) {
      const run = /^`([^`]+)`$/.exec(cells[3] ?? '')?.[1];
      add('row', cells[0], cells[1] ?? '', i, i + 1, { runs: run ? [run] : [] });
    }
  }
  return { nodes, rest: lines.map((l, i) => (held.has(i) ? { line: '', code: l.code } : l)) };
}

function until(lines, from, to, stop) {
  let i = from;
  while (i < to && !stop(lines[i])) i += 1;
  return i;
}

function readTask(text) {
  const last = [...text.matchAll(PROVED)].at(-1);
  const head = last ? text.slice(0, last.index) : text;
  const runs = last ? [...text.slice(last.index).matchAll(/`([^`]+)`/g)].map((m) => m[1]) : [];
  const dash = head.lastIndexOf('—');
  const decisions = dash < 0 ? [] : head.slice(dash).match(DECISION) ?? [];
  return { title: (decisions.length ? head.slice(0, dash) : head).replace(/[\s·—]+$/, ''), decisions, runs };
}

/* The headed parts of a text by a name of their own; '' is what stands before the first. */
function readParts(lines) {
  const parts = new Map();
  let title = '';
  let held = [];
  const close = () => {
    let name = title;
    for (let n = 2; parts.has(name); n++) name = `${title} (${n})`;
    parts.set(name, squeezed(held));
    held = [];
  };
  for (const { line, code } of lines) {
    const m = code ? null : HEADING.exec(line);
    if (!m) {
      held.push(line);
      continue;
    }
    close();
    title = plain(m[2]);
  }
  close();
  return parts;
}

/* Where the frontmatter of a spec ends, with its last line break. The hub passes by a match that lies wholly in it. */
function frontmatterEnd(text) {
  const lines = text.split('\n');
  if (lines[0].trim() !== '---') return 0;
  const end = lines.findIndex((l, i) => i > 0 && l.trim() === '---');
  return end < 0 ? 0 : text.length - lines.slice(end + 1).join('\n').length;
}

function withChange(text, head, { old_text: old, new_text: fresh }) {
  let at = old ? text.indexOf(old) : -1;
  while (at >= 0 && at + old.length <= head) at = text.indexOf(old, at + old.length);
  return at < 0 ? null : text.slice(0, at) + fresh + text.slice(at + old.length);
}

/* What is different between two maps, by key. */
function differences(before, after, bodyOf = (v) => v) {
  const out = [];
  for (const [key, was] of before) {
    if (!after.has(key)) out.push([key, 'removed']);
    else if (bodyOf(after.get(key)) !== bodyOf(was)) out.push([key, 'changed']);
  }
  for (const key of after.keys()) if (!before.has(key)) out.push([key, 'new']);
  return out;
}

const counts = (p) => p.state !== 'rejected' && p.state !== 'cannot apply';

/**
 * The nodes of a run's text with the changes proposed for each, the links between them, and
 * the changes that are in no node, by heading. Every change is held against the text the run read.
 */
export function changeMap(run) {
  const nodes = new Map();
  const elsewhere = [];
  const live = new Set(); // nodes with a change that was not refused
  const text = String(run.text ?? '');
  const isSpec = run.kind === 'spec';
  const head = isSpec ? frontmatterEnd(text) : 0;
  const note = (node, p, how) => {
    const known = nodes.get(node.key) ?? nodes.set(node.key, { ...node, changes: [] }).get(node.key);
    known.decisions = [...new Set([...known.decisions, ...node.decisions])];
    known.runs = [...new Set([...known.runs, ...node.runs])];
    known.changes.push({ n: p.n, how });
    if (counts(p)) live.add(node.key);
  };

  const parse = (t) => {
    if (isSpec) {
      const { nodes: found, rest } = readSpec(t);
      return { found, rest: readParts(rest) };
    }
    const found = new Map([...readParts(linesOf(t))].filter(([title, body]) => title || body)
      .map(([title, body]) => [title, { key: `part ${title}`, kind: 'part', id: title, title, body, decisions: [], runs: [] }]));
    return { found, rest: new Map() };
  };

  const before = parse(text);
  if (!isSpec) nodes.set('prompt', { key: 'prompt', kind: 'prompt', id: 'prompt', title: run.title ?? '', changes: [], decisions: [], runs: [] });
  for (const node of before.found.values()) nodes.set(node.key, { ...node, changes: [] });
  for (const p of run.proposals ?? []) {
    const changed = withChange(text, head, p);
    if (changed === null) {
      elsewhere.push({ n: p.n, how: 'changed', title: '' });
      continue;
    }
    const after = parse(changed);
    for (const [key, how] of differences(before.found, after.found, (n) => n.body)) {
      note(after.found.get(key) ?? before.found.get(key), p, how);
    }
    for (const [title, how] of differences(before.rest, after.rest)) elsewhere.push({ n: p.n, how, title });
  }
  for (const g of isSpec ? [] : run.golden ?? []) {
    if (!g.before || !g.after || g.before.answer === g.after.answer) continue;
    const result = { before: g.before.answer, after: g.after.answer };
    nodes.set(`golden ${g.id}`, { key: `golden ${g.id}`, kind: 'golden', id: g.id, title: plain(g.input), changes: [], decisions: [], runs: [], result });
  }

  const all = [...nodes.values()].sort((a, b) => COLUMNS.indexOf(a.kind) - COLUMNS.indexOf(b.kind));
  const links = isSpec ? specLinks(all) : all.slice(1).map((n) => ['prompt', n.key]);
  const near = new Set(links.flatMap(([a, b]) => [live.has(a) && b, live.has(b) && a]).filter(Boolean));
  const touched = (n) => n.changes.length > 0 || near.has(n.key) || Boolean(n.result);
  const partial = all.length > BIG;
  const shown = partial ? all.filter((n) => touched(n) || n.kind === 'prompt') : all;
  const ids = shown.map((n) => n.id);
  const idOf = new Map(shown.map((n) => [n.key, ids.indexOf(n.id) === ids.lastIndexOf(n.id) ? n.id : n.key]));
  return {
    nodes: shown.map(({ key, kind, title, changes, result }) => ({
      id: idOf.get(key), kind, title, changes, affected: near.has(key) && !changes.length, ...(result ? { result } : {}),
    })),
    links: links.filter(([a, b]) => idOf.has(a) && idOf.has(b)).map(([a, b]) => [idOf.get(a), idOf.get(b)]),
    elsewhere,
    partial,
  };
}

/* A task to each decision it names and to the row with its command; the rest to the goal. */
function specLinks(nodes) {
  const links = [];
  for (const task of nodes.filter((n) => n.kind === 'task')) {
    for (const n of nodes) {
      if (n.kind === 'decision' && task.decisions.includes(n.id)) links.push([n.key, task.key]);
      if (n.kind === 'row' && n.runs.some((r) => task.runs.includes(r))) links.push([task.key, n.key]);
    }
  }
  const linked = new Set(links.flat());
  const [goal, ...rest] = nodes;
  return [...links, ...rest.filter((n) => !linked.has(n.key)).map((n) => [goal.key, n.key])];
}

/** The text in lines of at most `width` characters; a last line that ends with … goes on. */
export function wrap(text, width, most) {
  const lines = [];
  for (const word of String(text ?? '').split(/\s+/).filter(Boolean)) {
    const last = lines.at(-1);
    if (last !== undefined && `${last} ${word}`.length <= width) {
      lines[lines.length - 1] = `${last} ${word}`;
      continue;
    }
    const chars = [...word];
    for (let i = 0; i < chars.length; i += width) lines.push(chars.slice(i, i + width).join(''));
  }
  if (lines.length <= most) return lines;
  const kept = lines.slice(0, most);
  kept[most - 1] = `${kept[most - 1].slice(0, width - 1)}…`;
  return kept;
}

const BOX_W = 180;
const LINE_H = 16;
const PAD = 10;
const GAP_X = 40;
const GAP_Y = 12;

/** Where each box and each link of the picture goes: a column for each kind of node. */
export function layoutMap(map, linesFor) {
  const columns = COLUMNS.map((kind) => map.nodes.filter((n) => n.kind === kind)).filter((c) => c.length);
  const place = new Map();
  const boxes = [];
  let height = 0;
  for (const [c, column] of columns.entries()) {
    let y = PAD;
    for (const node of inOrderOfLinks(column, map.links, place)) {
      const lines = linesFor(node);
      const box = { id: node.id, node, lines, x: PAD + c * (BOX_W + GAP_X), y, w: BOX_W, h: 2 * PAD + lines.length * LINE_H };
      place.set(node.id, box);
      boxes.push(box);
      y += box.h + GAP_Y;
    }
    height = Math.max(height, y - GAP_Y + PAD);
  }
  /* A link over a column goes under all the boxes: behind one it would look like a link of that box. */
  const lane = height;
  const lines = map.links.map(([from, to]) => {
    const a = place.get(from);
    const b = place.get(to);
    const [x1, y1, x2, y2] = [a.x + a.w, a.y + a.h / 2, b.x, b.y + b.h / 2];
    const bend = GAP_X / 2;
    if (x2 - x1 <= GAP_X) return { from, to, points: [[x1, y1], [x2, y2]], d: `M${x1} ${y1}C${x1 + bend} ${y1} ${x2 - bend} ${y2} ${x2} ${y2}` };
    height = lane + PAD;
    const points = [[x1, y1], [x1 + bend, y1], [x1 + bend, lane], [x2 - bend, lane], [x2 - bend, y2], [x2, y2]];
    return { from, to, points, d: `M${points.map((p) => p.join(' ')).join('L')}` };
  });
  return { width: 2 * PAD + columns.length * BOX_W + (columns.length - 1) * GAP_X, height, boxes, lines, lineHeight: LINE_H, pad: PAD };
}

/* Beside what a node is linked to, so that fewer lines cross. */
function inOrderOfLinks(column, links, place) {
  const at = (n) => {
    const ys = links.filter(([, to]) => to === n.id).map(([from]) => place.get(from)?.y).filter((y) => y !== undefined);
    return ys.length ? ys.reduce((a, b) => a + b, 0) / ys.length : 0;
  };
  const ranked = column.map((n) => [n, at(n)]);
  return ranked.sort((a, b) => a[1] - b[1]).map(([n]) => n);
}
