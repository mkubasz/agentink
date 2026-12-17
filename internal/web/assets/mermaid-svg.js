/* Zero-dependency, strict-CSP-safe pure-DOM SVG renderer for Mermaid flowcharts
   ("Co było" vs "Co jest", architecture delta, and DuckPGQ decision graphs).
   Uses only createElementNS + CSS classes in styles.css (no raw HTML parsing,
   no inline style attributes). */

import { copyWithFeedback } from '/assets/markdown.js';

const SVG_NS = 'http://www.w3.org/2000/svg';

function svgEl(tag, attrs = {}, ...children) {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    node.setAttribute(k, String(v));
  }
  for (const ch of children.flat()) {
    if (ch === null || ch === undefined || ch === false) continue;
    node.append(typeof ch === 'string' ? document.createTextNode(ch) : ch);
  }
  return node;
}

function parseNodeDecl(raw) {
  const s = raw.trim();
  let cls = '';
  let body = s;
  const clsMatch = body.match(/:::([A-Za-z0-9_-]+)\s*$/);
  if (clsMatch) {
    cls = clsMatch[1];
    body = body.slice(0, clsMatch.index).trim();
  }

  const patterns = [
    { re: /^([A-Za-z0-9_]+)\s*\(\[\s*"?([^"\]]+)"?\s*\]\)$/, shape: 'pill' },
    { re: /^([A-Za-z0-9_]+)\s*\{\{\s*"?([^"\}]+)"?\s*\}\}$/, shape: 'hex' },
    { re: /^([A-Za-z0-9_]+)\s*\[\s*"?([^"\]]+)"?\s*\]$/, shape: 'rect' },
    { re: /^([A-Za-z0-9_]+)\s*\(\s*"?([^"\)]+)"?\s*\)$/, shape: 'pill' },
  ];

  for (const p of patterns) {
    const m = body.match(p.re);
    if (m) {
      return {
        id: m[1],
        label: m[2].replace(/\\n/g, '\n').trim(),
        shape: p.shape,
        cls,
      };
    }
  }

  const bare = body.match(/^([A-Za-z0-9_]+)$/);
  if (bare) {
    return { id: bare[1], label: bare[1], shape: 'rect', cls };
  }
  return null;
}

export function parseMermaidFlowchart(src) {
  const lines = String(src || '').split(/\r?\n/);
  const nodes = new Map();
  const edges = [];
  const subgraphs = [];
  let activeSub = null;
  let direction = 'LR';

  const ensureNode = (decl, subId) => {
    if (!decl || !decl.id) return null;
    const prev = nodes.get(decl.id);
    if (prev) {
      if (decl.label && decl.label !== decl.id && prev.label === prev.id) prev.label = decl.label;
      if (decl.cls && !prev.cls) prev.cls = decl.cls;
      if (decl.shape && prev.shape === 'rect') prev.shape = decl.shape;
      if (subId && !prev.subgraph) prev.subgraph = subId;
      return prev;
    }
    const created = {
      id: decl.id,
      label: decl.label || decl.id,
      shape: decl.shape || 'rect',
      cls: decl.cls || '',
      subgraph: subId || '',
    };
    nodes.set(created.id, created);
    return created;
  };

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line || line.startsWith('%%')) continue;

    const head = line.match(/^(?:flowchart|graph)\s+(LR|RL|TD|TB|BT)\b/i);
    if (head) {
      direction = head[1].toUpperCase();
      continue;
    }

    const sub = line.match(/^subgraph\s+([A-Za-z0-9_]+)(?:\s*\[\s*"?([^"\]]+)"?\s*\])?/i);
    if (sub) {
      activeSub = { id: sub[1], title: (sub[2] || sub[1]).trim() };
      subgraphs.push(activeSub);
      continue;
    }

    if (line === 'end') {
      activeSub = null;
      continue;
    }

    // Directed edge: A -->|label| B  or  A --> B  or  A -.-> B
    const edgeMatch = line.match(/^(.+?)\s*(?:-->|-\.->|==>)\s*(?:\|([^|]+)\|\s*)?(.+)$/);
    if (edgeMatch) {
      const left = parseNodeDecl(edgeMatch[1]);
      const right = parseNodeDecl(edgeMatch[3]);
      if (left && right) {
        ensureNode(left, activeSub?.id || '');
        ensureNode(right, activeSub?.id || '');
        edges.push({
          from: left.id,
          to: right.id,
          label: (edgeMatch[2] || '').trim(),
        });
        continue;
      }
    }

    const nodeDecl = parseNodeDecl(line);
    if (nodeDecl) {
      ensureNode(nodeDecl, activeSub?.id || '');
    }
  }

  return {
    direction,
    nodes: [...nodes.values()],
    edges,
    subgraphs,
  };
}

function assignColumns(parsed) {
  const { nodes, edges, subgraphs } = parsed;
  if (subgraphs.length >= 2) {
    const subOrder = new Map(subgraphs.map((s, i) => [s.id, i]));
    const cols = new Map();
    for (const n of nodes) {
      const c = subOrder.has(n.subgraph) ? subOrder.get(n.subgraph) : subgraphs.length;
      if (!cols.has(c)) cols.set(c, []);
      cols.get(c).push(n);
    }
    return {
      columns: [...cols.entries()].sort((a, b) => a[0] - b[0]).map(([, list]) => list),
      columnTitles: subgraphs.map((s) => s.title),
    };
  }

  // Topological rank assignment for non-subgraph diagrams (Delta & Decision Graph).
  const indeg = new Map();
  const adj = new Map();
  for (const n of nodes) {
    indeg.set(n.id, 0);
    adj.set(n.id, []);
  }
  for (const e of edges) {
    if (!adj.has(e.from) || !indeg.has(e.to)) continue;
    adj.get(e.from).push(e.to);
    indeg.set(e.to, indeg.get(e.to) + 1);
  }

  const rank = new Map();
  const queue = [];
  for (const n of nodes) {
    if ((indeg.get(n.id) || 0) === 0) {
      rank.set(n.id, 0);
      queue.push(n.id);
    }
  }
  while (queue.length) {
    const cur = queue.shift();
    const curRank = rank.get(cur) || 0;
    for (const nxt of adj.get(cur) || []) {
      const nextRank = Math.max(rank.get(nxt) || 0, curRank + 1);
      rank.set(nxt, Math.min(nextRank, 4));
      indeg.set(nxt, (indeg.get(nxt) || 1) - 1);
      if (indeg.get(nxt) <= 0) queue.push(nxt);
    }
  }
  for (const n of nodes) {
    if (!rank.has(n.id)) rank.set(n.id, 1);
  }

  const cols = new Map();
  for (const n of nodes) {
    const c = rank.get(n.id) || 0;
    if (!cols.has(c)) cols.set(c, []);
    cols.get(c).push(n);
  }

  return {
    columns: [...cols.entries()].sort((a, b) => a[0] - b[0]).map(([, list]) => list),
    columnTitles: [],
  };
}

function truncateSVGLabel(text, maxChars = 26) {
  const first = String(text || '').split('\n')[0].trim();
  return first.length > maxChars ? `${first.slice(0, maxChars - 1)}…` : first;
}

export function renderMermaidCard({ el, title, source, emptyLabel = 'No Mermaid diagram data.' }) {
  const src = String(source || '').trim();
  if (!src) {
    return el('div', { class: 'mermaid-card' }, el('p', { class: 'mono-meta' }, emptyLabel));
  }

  const parsed = parseMermaidFlowchart(src);
  const { columns, columnTitles } = assignColumns(parsed);

  const nodeW = 176;
  const nodeH = 42;
  const colGap = 86;
  const rowGap = 16;
  const padX = 24;
  const padY = columnTitles.length ? 46 : 22;

  const maxRows = Math.max(1, ...columns.map((c) => c.length));
  const totalCols = Math.max(1, columns.length);
  const width = Math.max(360, padX * 2 + totalCols * nodeW + (totalCols - 1) * colGap);
  const height = Math.max(150, padY + maxRows * (nodeH + rowGap) + 22);

  const pos = new Map();
  columns.forEach((colNodes, ci) => {
    const x = padX + ci * (nodeW + colGap);
    const colHeight = colNodes.length * nodeH + Math.max(0, colNodes.length - 1) * rowGap;
    const startY = padY + Math.max(0, ((maxRows * (nodeH + rowGap) - rowGap) - colHeight) / 2);
    colNodes.forEach((n, ri) => {
      pos.set(n.id, { x, y: startY + ri * (nodeH + rowGap), node: n });
    });
  });

  const markerId = `mmd-arrow-${Math.random().toString(36).slice(2, 8)}`;
  const defs = svgEl(
    'defs',
    {},
    svgEl(
      'marker',
      { id: markerId, viewBox: '0 0 10 10', refX: 9, refY: 5, markerWidth: 6, markerHeight: 6, orient: 'auto-start-reverse' },
      svgEl('path', { d: 'M 0 1 L 10 5 L 0 9 z', class: 'mmd-arrowhead' }),
    ),
  );

  const layerGroup = svgEl('g', { class: 'mmd-layers' });
  if (columnTitles.length) {
    columns.forEach((colNodes, ci) => {
      const subTitle = columnTitles[ci];
      if (!subTitle) return;
      const x = padX + ci * (nodeW + colGap) - 10;
      const boxH = height - 24;
      layerGroup.append(
        svgEl('rect', { x, y: 12, width: nodeW + 20, height: boxH, rx: 10, class: 'mmd-subgraph-box' }),
        svgEl('text', { x: x + 12, y: 30, class: 'mmd-subgraph-title' }, subTitle),
      );
    });
  }

  const edgeGroup = svgEl('g', { class: 'mmd-edges' });
  for (const e of parsed.edges) {
    const a = pos.get(e.from);
    const b = pos.get(e.to);
    if (!a || !b) continue;
    const sameCol = Math.abs(a.x - b.x) < 1;
    let dPath = '';
    let lx = 0;
    let ly = 0;

    if (sameCol) {
      const x1 = a.x + nodeW;
      const y1 = a.y + nodeH / 2;
      const x2 = b.x + nodeW;
      const y2 = b.y + nodeH / 2;
      const bulge = 28;
      dPath = `M ${x1} ${y1} C ${x1 + bulge} ${y1}, ${x2 + bulge} ${y2}, ${x2} ${y2}`;
      lx = x1 + bulge + 4;
      ly = (y1 + y2) / 2;
    } else if (a.x < b.x) {
      const x1 = a.x + nodeW;
      const y1 = a.y + nodeH / 2;
      const x2 = b.x;
      const y2 = b.y + nodeH / 2;
      const dx = Math.max(24, (x2 - x1) * 0.45);
      dPath = `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`;
      lx = (x1 + x2) / 2;
      ly = (y1 + y2) / 2 - 5;
    } else {
      const x1 = a.x;
      const y1 = a.y + nodeH / 2;
      const x2 = b.x + nodeW;
      const y2 = b.y + nodeH / 2;
      const dx = Math.max(24, (x1 - x2) * 0.45);
      dPath = `M ${x1} ${y1} C ${x1 - dx} ${y1}, ${x2 + dx} ${y2}, ${x2} ${y2}`;
      lx = (x1 + x2) / 2;
      ly = (y1 + y2) / 2 - 5;
    }

    edgeGroup.append(svgEl('path', { d: dPath, class: 'mmd-edge-path', 'marker-end': `url(#${markerId})` }));
    if (e.label) {
      edgeGroup.append(
        svgEl('text', { x: lx, y: ly, class: 'mmd-edge-label', 'text-anchor': 'middle' }, truncateSVGLabel(e.label, 18)),
      );
    }
  }

  const nodeGroup = svgEl('g', { class: 'mmd-nodes' });
  for (const { x, y, node } of pos.values()) {
    const clsName = `mmd-node${node.cls ? ` is-${node.cls}` : ''}`;
    const rx = node.shape === 'pill' ? 20 : node.shape === 'hex' ? 4 : 8;
    const lines = node.label.split('\n');
    const g = svgEl(
      'g',
      { class: clsName },
      svgEl('title', {}, node.label),
      svgEl('rect', { x, y, width: nodeW, height: nodeH, rx, class: 'mmd-node-rect' }),
      lines.length > 1
        ? [
            svgEl('text', { x: x + nodeW / 2, y: y + 17, class: 'mmd-node-label', 'text-anchor': 'middle' }, truncateSVGLabel(lines[0], 24)),
            svgEl('text', { x: x + nodeW / 2, y: y + 32, class: 'mmd-node-sublabel', 'text-anchor': 'middle' }, truncateSVGLabel(lines[1], 26)),
          ]
        : svgEl('text', { x: x + nodeW / 2, y: y + nodeH / 2 + 4, class: 'mmd-node-label', 'text-anchor': 'middle' }, truncateSVGLabel(lines[0], 24)),
    );
    nodeGroup.append(g);
  }

  const svg = svgEl(
    'svg',
    {
      class: 'mmd-svg',
      viewBox: `0 0 ${width} ${height}`,
      role: 'img',
      'aria-label': title || 'Mermaid architecture diagram',
    },
    defs,
    layerGroup,
    edgeGroup,
    nodeGroup,
  );

  const tip = el('span', { class: 'copy-tip', role: 'status' });
  const copyBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs',
      onClick: (e) => copyWithFeedback(e.currentTarget, src, tip),
    },
    'Copy Mermaid',
  );

  return el(
    'div',
    { class: 'mermaid-card' },
    el(
      'div',
      { class: 'mermaid-card-head' },
      el('h3', { class: 'mermaid-card-title' }, title || 'Mermaid Diagram'),
      el('span', { class: 'copy-wrap' }, copyBtn, tip),
    ),
    el('div', { class: 'mermaid-svg-wrap' }, svg),
    el(
      'details',
      { class: 'mermaid-source-details' },
      el('summary', {}, 'Mermaid source'),
      el('pre', { class: 'timeline-pre' }, el('code', {}, src)),
    ),
  );
}
