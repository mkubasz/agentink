/* AI Visualization Studio Modal (#steward-viz-dialog):
   Large & fullscreen interactive explorer for Knowledge Graph, Precedents Matrix,
   Impact Map, and AI Canvas — wired to live AgentInk workspace data. */

import { uiEl } from '../ui-primitives.js';

const SVG_NS = 'http://www.w3.org/2000/svg';

function cleanStr(val) {
  return typeof val === 'string' ? val.trim() : '';
}

function makeSpotlightTarget(targetType, id, project = '') {
  const target = {
    targetType,
    target_type: targetType,
    id,
  };
  if (targetType === 'view') target.view = id;
  if (project) target.project = project;
  return target;
}

/**
 * Pure helper mapping a selected Viz Studio node/entity + mode to a host.spotlight target.
 */
export function resolveVizSpotlightTarget(selectedNode, mode, activeView) {
  const fallbackView = cleanStr(activeView) || 'village';
  if (mode === 'canvas' || !selectedNode || typeof selectedNode !== 'object') {
    return makeSpotlightTarget('view', fallbackView);
  }

  const raw = selectedNode.raw && typeof selectedNode.raw === 'object' ? selectedNode.raw : selectedNode;
  const nodeId = cleanStr(selectedNode.id) || cleanStr(raw.id);
  const rawKind = cleanStr(raw.kind);
  const project = cleanStr(raw.project) || cleanStr(selectedNode.project);

  // 1. Explicit api.KnowledgeNode mappings
  if (rawKind === 'decision') {
    const sourceKind = cleanStr(raw.source_kind);
    if (!sourceKind || sourceKind === 'question') {
      const qid = cleanStr(raw.question_id) || cleanStr(raw.id) || (nodeId.startsWith('q:') ? nodeId.slice(2) : '');
      if (qid) return makeSpotlightTarget('decision', qid, project);
    } else if (cleanStr(raw.spec_id)) {
      return makeSpotlightTarget('spec', cleanStr(raw.spec_id), project);
    } else if (cleanStr(raw.mission_id)) {
      return makeSpotlightTarget('mission', cleanStr(raw.mission_id), project);
    } else if (cleanStr(raw.plan_id)) {
      return makeSpotlightTarget('plan', cleanStr(raw.plan_id), project);
    }
  } else if (rawKind === 'cluster' || rawKind === 'spec') {
    const specId = cleanStr(raw.spec_id) || cleanStr(raw.id);
    if (specId) return makeSpotlightTarget('spec', specId, project);
  } else if (rawKind === 'mission') {
    const missionId = cleanStr(raw.mission_id) || cleanStr(raw.id);
    if (missionId) return makeSpotlightTarget('mission', missionId, project);
  } else if (rawKind === 'plan') {
    const planId = cleanStr(raw.plan_id) || cleanStr(raw.id);
    if (planId) return makeSpotlightTarget('plan', planId, project);
  } else if (rawKind === 'building') {
    const buildingId = cleanStr(raw.building_id) || cleanStr(raw.id);
    if (buildingId) return makeSpotlightTarget('building', buildingId, project);
  } else if (rawKind === 'order') {
    const orderId = cleanStr(raw.order_id) || cleanStr(raw.id);
    if (orderId) return makeSpotlightTarget('order', orderId);
  }

  // 2. Fallback topology IDs & explicit entity fields
  if (nodeId.startsWith('q:') || cleanStr(raw.question_id)) {
    const qid = cleanStr(raw.question_id) || nodeId.slice(2);
    if (qid) return makeSpotlightTarget('decision', qid, project);
  }
  if (nodeId.startsWith('s:')) {
    const rest = nodeId.slice(2);
    const sep = rest.indexOf(':');
    const parsedProj = sep >= 0 ? rest.slice(0, sep) : '';
    const parsedSpec = sep >= 0 ? rest.slice(sep + 1) : rest;
    const specId = cleanStr(raw.spec_id) || cleanStr(parsedSpec);
    const resolvedProj = project || cleanStr(parsedProj);
    if (specId) return makeSpotlightTarget('spec', specId, resolvedProj);
  }
  if (nodeId.startsWith('m:')) {
    const mid = cleanStr(raw.mission_id) || nodeId.slice(2);
    if (mid) return makeSpotlightTarget('mission', mid, project);
  }
  if (nodeId.startsWith('p:')) {
    const rest = nodeId.slice(2);
    const sep = rest.indexOf(':');
    const parsedProj = sep >= 0 ? rest.slice(0, sep) : '';
    const parsedPlan = sep >= 0 ? rest.slice(sep + 1) : rest;
    const planId = cleanStr(raw.plan_id) || cleanStr(parsedPlan);
    const resolvedProj = project || cleanStr(parsedProj);
    if (planId) return makeSpotlightTarget('plan', planId, resolvedProj);
  }
  if (nodeId.startsWith('b:') || cleanStr(raw.building_id)) {
    const bid = cleanStr(raw.building_id) || nodeId.slice(2);
    if (bid) return makeSpotlightTarget('building', bid, project);
  }
  if (nodeId.startsWith('o:') || cleanStr(raw.order_id)) {
    const oid = cleanStr(raw.order_id) || nodeId.slice(2);
    if (oid) return makeSpotlightTarget('order', oid);
  }

  // 3. Remaining linked entity fields (e.g. component/group_tag carrying spec_id/mission_id/plan_id)
  if (cleanStr(raw.spec_id)) return makeSpotlightTarget('spec', cleanStr(raw.spec_id), project);
  if (cleanStr(raw.mission_id)) return makeSpotlightTarget('mission', cleanStr(raw.mission_id), project);
  if (cleanStr(raw.plan_id)) return makeSpotlightTarget('plan', cleanStr(raw.plan_id), project);

  return makeSpotlightTarget('view', fallbackView);
}

function svgNode(tag, attrs = {}, ...children) {
  const n = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v !== undefined && v !== null && v !== false) n.setAttribute(k, String(v));
  }
  for (const c of children) {
    if (c) n.append(typeof c === 'string' ? document.createTextNode(c) : c);
  }
  return n;
}

export function createStewardVizStudio({ host, appendRenderedMarkdown, onRefine, onAttachToChat }) {
  const ui = {
    mode: 'graph', // 'graph' | 'precedents' | 'impact' | 'canvas'
    fullscreen: false,
    zoom: 1,
    selectedNodeId: '',
    selectedEntity: null,
    search: '',
    focusTitle: '',
    customMarkdown: '',
    graphData: null,
    graphProject: '',
  };

  function getDialog() {
    return document.getElementById('steward-viz-dialog');
  }

  function snapshot() {
    return host.getEstateSnapshot ? host.getEstateSnapshot() : {};
  }

  function getSelectedSpotlightNode() {
    if (ui.mode === 'canvas') return null;
    if (ui.mode === 'graph') {
      const { nodes } = buildGraphNodesAndEdges();
      const found = nodes.find((n) => n.id === ui.selectedNodeId) || null;
      if (found) return found;
    }
    return ui.selectedEntity || null;
  }

  function buildGraphNodesAndEdges() {
    const snap = snapshot();
    const nodes = [];
    const edges = [];

    const specs = (snap.specs || []).slice(0, 8);
    const questions = (snap.pendingQuestions || []).slice(0, 6);
    const missions = (snap.missions || []).filter((m) => m.status === 'running' || m.status === 'queued').slice(0, 5);
    const apiGraph = ui.graphData;

    if (apiGraph && Array.isArray(apiGraph.nodes) && apiGraph.nodes.length > 0) {
      const limited = apiGraph.nodes.slice(0, 14);
      const count = limited.length;
      limited.forEach((n, idx) => {
        const angle = (idx / Math.max(count, 1)) * Math.PI * 2 - Math.PI / 2;
        const radius = n.kind === 'cluster' ? 140 : 250;
        nodes.push({
          id: n.id,
          label: String(n.label || n.title || n.id).slice(0, 28),
          fullTitle: n.title || n.label || n.id,
          kind: n.kind || 'decision',
          meta: n.spec_id || n.domain || n.project || '',
          x: 420 + Math.cos(angle) * radius,
          y: 260 + Math.sin(angle) * (radius * 0.72),
          raw: n,
        });
      });
      const nodeIds = new Set(nodes.map((n) => n.id));
      for (const e of apiGraph.edges || []) {
        if (nodeIds.has(e.source) && nodeIds.has(e.target)) {
          edges.push({ from: e.source, to: e.target, label: e.kind || e.label || '' });
        }
      }
      if (nodes.length > 0) return { nodes, edges };
    }

    // Fallback: synthesize live topology directly from active workspace state.
    questions.forEach((q, i) => {
      nodes.push({
        id: `q:${q.question_id}`,
        label: String(q.title || q.question_id).slice(0, 24),
        fullTitle: q.title || q.question_id,
        kind: q.critical ? 'critical' : 'decision',
        meta: `${q.project || 'global'}${q.spec_id ? ` · ${q.spec_id}` : ''}`,
        x: 150,
        y: 90 + i * 74,
        raw: q,
      });
    });

    specs.forEach((sp, i) => {
      nodes.push({
        id: `s:${sp.project}:${sp.id}`,
        label: `${sp.id} · ${String(sp.title || '').slice(0, 18)}`,
        fullTitle: `${sp.id}: ${sp.title}`,
        kind: sp.status === 'blocked' ? 'critical' : 'spec',
        meta: `${sp.column || 'Backlog'} · ${sp.status || 'todo'}`,
        x: 430,
        y: 80 + i * 58,
        raw: sp,
      });
    });

    missions.forEach((m, i) => {
      nodes.push({
        id: `m:${m.mission_id}`,
        label: `${m.profile || 'agent'}: ${String(m.prompt || m.mission_id).slice(0, 18)}`,
        fullTitle: m.prompt || m.mission_id,
        kind: 'mission',
        meta: `${m.status} · ${m.project || 'global'}`,
        x: 700,
        y: 110 + i * 80,
        raw: m,
      });
    });

    for (const q of questions) {
      if (q.spec_id) {
        const target = nodes.find((n) => n.id === `s:${q.project}:${q.spec_id}`);
        if (target) edges.push({ from: `q:${q.question_id}`, to: target.id, label: 'blocks' });
      }
    }
    for (const m of missions) {
      if (m.spec_id) {
        const target = nodes.find((n) => n.id === `s:${m.project}:${m.spec_id}`);
        if (target) edges.push({ from: target.id, to: `m:${m.mission_id}`, label: 'runs' });
      }
    }

    return { nodes, edges };
  }

  function renderGraphMode() {
    const { nodes, edges } = buildGraphNodesAndEdges();
    if (nodes.length > 0 && !nodes.some((n) => n.id === ui.selectedNodeId)) {
      ui.selectedNodeId = nodes[0].id;
    }
    const byId = new Map(nodes.map((n) => [n.id, n]));
    const selected = byId.get(ui.selectedNodeId) || null;
    ui.selectedEntity = selected;

    const svg = svgNode('svg', {
      class: 'viz-graph-svg',
      viewBox: '0 0 840 520',
      role: 'img',
      'aria-label': 'Interactive Workspace Knowledge Graph',
    });
    const gRoot = svgNode('g', {
      transform: `translate(${420 * (1 - ui.zoom)}, ${260 * (1 - ui.zoom)}) scale(${ui.zoom})`,
    });

    for (const e of edges) {
      const a = byId.get(e.from);
      const b = byId.get(e.to);
      if (!a || !b) continue;
      gRoot.append(
        svgNode('line', {
          x1: a.x,
          y1: a.y,
          x2: b.x,
          y2: b.y,
          class: 'viz-edge',
        }),
      );
    }

    for (const n of nodes) {
      const active = n.id === ui.selectedNodeId;
      const g = svgNode('g', {
        class: `viz-node is-${n.kind}${active ? ' is-selected' : ''}`,
        transform: `translate(${n.x}, ${n.y})`,
        tabindex: '0',
        role: 'button',
        'aria-label': `${n.kind}: ${n.fullTitle}`,
      });
      g.addEventListener('click', () => {
        ui.selectedNodeId = n.id;
        renderBody();
      });
      g.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') {
          ev.preventDefault();
          ui.selectedNodeId = n.id;
          renderBody();
        }
      });

      g.append(
        svgNode('rect', { x: -78, y: -22, width: 156, height: 44, rx: 10, class: 'viz-node-box' }),
        svgNode('text', { x: 0, y: -4, 'text-anchor': 'middle', class: 'viz-node-label' }, n.label),
        svgNode('text', { x: 0, y: 12, 'text-anchor': 'middle', class: 'viz-node-meta' }, n.meta.slice(0, 26)),
      );
      gRoot.append(g);
    }
    svg.append(gRoot);

    const zoomBar = uiEl(
      'div',
      { className: 'viz-zoom-bar' },
      uiEl('button', {
        type: 'button',
        className: 'btn btn-quiet btn-xs',
        textContent: '−',
        onClick: () => { ui.zoom = Math.max(0.6, +(ui.zoom - 0.15).toFixed(2)); renderBody(); },
      }),
      uiEl('span', { className: 'mono-meta', textContent: `${Math.round(ui.zoom * 100)}%` }),
      uiEl('button', {
        type: 'button',
        className: 'btn btn-quiet btn-xs',
        textContent: '+',
        onClick: () => { ui.zoom = Math.min(1.8, +(ui.zoom + 0.15).toFixed(2)); renderBody(); },
      }),
      uiEl('button', {
        type: 'button',
        className: 'btn btn-quiet btn-xs',
        textContent: 'Fit',
        onClick: () => { ui.zoom = 1; renderBody(); },
      }),
    );

    const inspector = selected
      ? uiEl(
          'aside',
          { className: 'viz-inspector' },
          uiEl('span', { className: 'pill pill-agent', textContent: selected.kind }),
          uiEl('h3', { className: 'viz-inspector-title', textContent: selected.fullTitle }),
          uiEl('p', { className: 'mono-meta', textContent: selected.meta || 'Workspace node' }),
          uiEl('div', { className: 'field-label', textContent: 'DuckPGQ Query' }),
          uiEl(
            'pre',
            { className: 'steward-tool-pre', textContent: `SELECT * FROM GRAPH_TABLE (decision_graph MATCH (n)-[e]->(m) WHERE n.id = '${selected.id}' COLUMNS (n.id, e.kind, m.id)) LIMIT 25;` },
          ),
          uiEl(
            'div',
            { className: 'viz-inspector-actions' },
            (selected.id.startsWith('q:') || selected.raw?.question_id) && host.navigate
              ? uiEl('button', {
                  type: 'button',
                  className: 'btn btn-primary btn-xs',
                  textContent: 'Open Question',
                  onClick: () => {
                    getDialog()?.close();
                    void host.navigate({ view: 'inbox', question_id: selected.raw.question_id || selected.id.replace(/^q:/, '') });
                  },
                })
              : null,
            (selected.id.startsWith('s:') || selected.raw?.spec_id) && host.navigate
              ? uiEl('button', {
                  type: 'button',
                  className: 'btn btn-primary btn-xs',
                  textContent: 'Open Spec',
                  onClick: () => {
                    getDialog()?.close();
                    const snapNow = snapshot();
                    const proj = selected.raw.project || snapNow.projectFilter || snapNow.projects?.[0]?.slug || '';
                    void host.navigate({ view: 'kanban', project: proj, spec_id: selected.raw.spec_id || selected.raw.id });
                  },
                })
              : null,
            (selected.id.startsWith('m:') || selected.raw?.mission_id) && host.navigate
              ? uiEl('button', {
                  type: 'button',
                  className: 'btn btn-primary btn-xs',
                  textContent: 'Open Mission',
                  onClick: () => {
                    getDialog()?.close();
                    void host.navigate({ view: 'missions' });
                  },
                })
              : null,
          ),
        )
      : uiEl('aside', { className: 'viz-inspector' }, uiEl('p', { className: 'mono-meta', textContent: 'Select a node to inspect relationships.' }));

    return uiEl(
      'div',
      { className: 'viz-graph-layout' },
      uiEl(
        'div',
        { className: 'viz-graph-canvas' },
        zoomBar,
        nodes.length ? svg : uiEl('div', { className: 'empty-state', textContent: 'No graph nodes available yet. Answer questions or create specs to populate the graph.' }),
      ),
      inspector,
    );
  }

  function renderPrecedentsMode() {
    const snap = snapshot();
    const allQs = [...(snap.pendingQuestions || []), ...(snap.inbox || [])];
    const seen = new Set();
    const unique = allQs.filter((q) => {
      if (!q?.question_id || seen.has(q.question_id)) return false;
      seen.add(q.question_id);
      return true;
    });

    const resultsWrap = uiEl('div', { className: 'viz-precedents-results' });

    const renderRows = () => {
      const qFilter = ui.search.trim().toLowerCase();
      const rows = unique.filter((q) => {
        if (!qFilter) return true;
        const hay = [q.title, q.project, q.spec_id, q.area, q.status, q.words].join(' ').toLowerCase();
        return hay.includes(qFilter);
      });
      if (!rows.length) {
        resultsWrap.replaceChildren(uiEl('div', { className: 'empty-state', textContent: 'No matching decisions found.' }));
        return;
      }
      resultsWrap.replaceChildren(
        uiEl(
          'div',
          { className: 'viz-table' },
          ...rows.map((q) => {
            const entityId = `q:${q.question_id}`;
            const isSelected = ui.selectedNodeId === entityId;
            const selectRow = () => {
              ui.selectedNodeId = entityId;
              ui.selectedEntity = {
                id: entityId,
                kind: q.critical ? 'critical' : 'decision',
                fullTitle: q.title || q.question_id,
                raw: q,
              };
              for (const rowEl of resultsWrap.querySelectorAll('.viz-table-row')) {
                const active = rowEl.dataset.vizEntityId === entityId;
                rowEl.classList.toggle('is-selected', active);
                rowEl.setAttribute('aria-selected', String(active));
              }
            };
            return uiEl(
              'div',
              {
                className: `viz-table-row${isSelected ? ' is-selected' : ''}`,
                dataset: { vizEntityId: entityId, questionId: q.question_id },
                tabindex: '0',
                role: 'option',
                'aria-selected': String(isSelected),
                onClick: selectRow,
                onKeydown: (ev) => {
                  if (ev.key === 'Enter' || ev.key === ' ') {
                    ev.preventDefault();
                    selectRow();
                  }
                },
              },
              uiEl(
                'div',
                { className: 'viz-table-main' },
                uiEl('strong', { textContent: q.title || q.question_id }),
                uiEl('div', { className: 'mono-meta', textContent: `${q.project || 'global'}${q.spec_id ? ` · ${q.spec_id}` : ''}${q.words ? ` · → ${q.words.slice(0, 90)}` : ''}` }),
              ),
              uiEl('span', { className: `pill ${q.status === 'confirmed' || q.status === 'delivered' ? 'pill-ok' : q.critical ? 'pill-danger' : 'pill-warn'}`, textContent: q.status }),
              uiEl('button', {
                type: 'button',
                className: 'btn btn-quiet btn-xs',
                textContent: 'Open',
                onClick: (ev) => {
                  ev.stopPropagation();
                  getDialog()?.close();
                  void host.navigate?.({ view: 'inbox', question_id: q.question_id });
                },
              }),
            );
          }),
        ),
      );
    };

    const searchInp = uiEl('input', {
      type: 'search',
      className: 'text-input',
      placeholder: 'Filter decisions & precedents by title, spec, project, status…',
      value: ui.search,
      onInput: (e) => {
        ui.search = e.currentTarget.value;
        renderRows();
      },
    });
    renderRows();

    return uiEl('div', { className: 'viz-precedents-wrap' }, searchInp, resultsWrap);
  }

  function renderImpactMode() {
    const snap = snapshot();
    const col = (title, items, emptyText) =>
      uiEl(
        'section',
        { className: 'viz-impact-col' },
        uiEl('h3', { className: 'section-heading', textContent: `${title} (${items.length})` }),
        ...(items.length ? items : [uiEl('p', { className: 'mono-meta', textContent: emptyText })]),
      );

    const makeImpactCard = (entity, titleText, metaText) => {
      const isSelected = ui.selectedNodeId === entity.id;
      const selectCard = () => {
        ui.selectedNodeId = entity.id;
        ui.selectedEntity = entity;
        const container = document.getElementById('viz-studio-body');
        if (container) {
          for (const cardEl of container.querySelectorAll('.viz-impact-card')) {
            const active = cardEl.dataset.vizEntityId === entity.id;
            cardEl.classList.toggle('is-selected', active);
            cardEl.setAttribute('aria-pressed', String(active));
          }
        }
      };
      return uiEl(
        'div',
        {
          className: `viz-impact-card${isSelected ? ' is-selected' : ''}`,
          dataset: { vizEntityId: entity.id },
          tabindex: '0',
          role: 'button',
          'aria-pressed': String(isSelected),
          onClick: selectCard,
          onKeydown: (ev) => {
            if (ev.key === 'Enter' || ev.key === ' ') {
              ev.preventDefault();
              selectCard();
            }
          },
        },
        uiEl('strong', { textContent: titleText }),
        uiEl('span', { className: 'mono-meta', textContent: metaText }),
      );
    };

    const qCards = (snap.pendingQuestions || []).slice(0, 8).map((q) =>
      makeImpactCard(
        { id: `q:${q.question_id}`, kind: q.critical ? 'critical' : 'decision', raw: q },
        q.title || q.question_id,
        q.spec_id || q.project || '',
      ),
    );
    const sCards = (snap.specs || []).slice(0, 8).map((s) =>
      makeImpactCard(
        { id: `s:${s.project || ''}:${s.id}`, kind: 'spec', raw: s },
        `${s.id} · ${s.title}`,
        `${s.column} · ${s.status}`,
      ),
    );
    const mCards = (snap.missions || []).filter((m) => m.status === 'running' || m.status === 'queued').slice(0, 8).map((m) =>
      makeImpactCard(
        { id: `m:${m.mission_id}`, kind: 'mission', raw: m },
        (m.prompt || m.mission_id).slice(0, 64),
        `${m.profile} · ${m.status}`,
      ),
    );
    const pCards = (snap.plans || []).slice(0, 8).map((p) =>
      makeImpactCard(
        { id: `p:${p.project || ''}:${p.id}`, kind: 'plan', raw: p },
        p.title || p.id,
        `${p.done_count}/${p.total_count} done`,
      ),
    );

    return uiEl(
      'div',
      { className: 'viz-impact-grid' },
      col('Open Questions', qCards, 'No open questions'),
      col('Active Specs', sCards, 'No active specs'),
      col('Live Missions', mCards, 'No active missions'),
      col('Base Plans', pCards, 'No base plans'),
    );
  }

  function renderCanvasMode() {
    const md = ui.customMarkdown.trim();
    const wrap = uiEl('div', { className: 'viz-canvas-doc md-prose' });
    if (md) {
      appendRenderedMarkdown(wrap, host.renderMarkdown(md));
    } else {
      wrap.append(
        uiEl('h3', { textContent: 'AI Canvas' }),
        uiEl('p', { className: 'mono-meta', textContent: 'Ask Estate Steward to compare options, draw a Mermaid diagram, or summarize a Knowledge Graph — its rich visual response appears here.' }),
      );
    }
    return wrap;
  }

  function renderBody() {
    const body = document.getElementById('viz-studio-body');
    const titleEl = document.getElementById('viz-dialog-title');
    const metaEl = document.getElementById('viz-dialog-meta');
    const dlg = getDialog();
    if (!body) return;

    if (dlg) dlg.classList.toggle('is-fullscreen', ui.fullscreen);
    const fsBtn = document.getElementById('viz-fullscreen-btn');
    if (fsBtn) {
      fsBtn.setAttribute('aria-pressed', String(ui.fullscreen));
      fsBtn.textContent = ui.fullscreen ? '⤡ Exit Fullscreen' : '⤢ Fullscreen';
    }

    for (const btn of document.querySelectorAll('[data-viz-mode]')) {
      const active = btn.dataset.vizMode === ui.mode;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-selected', String(active));
    }

    if (titleEl) titleEl.textContent = ui.focusTitle || 'AI Visualization Studio';
    if (metaEl) {
      const snap = snapshot();
      metaEl.replaceChildren(
        uiEl('span', { className: 'pill pill-agent', textContent: ui.mode }),
        uiEl('span', { className: 'mono-meta', textContent: `${snap.openQuestions || 0} open Q · ${snap.specsCount || 0} specs · ${snap.activeMissions || 0} active missions` }),
      );
    }

    if (ui.mode === 'precedents') body.replaceChildren(renderPrecedentsMode());
    else if (ui.mode === 'impact') body.replaceChildren(renderImpactMode());
    else if (ui.mode === 'canvas') body.replaceChildren(renderCanvasMode());
    else body.replaceChildren(renderGraphMode());
  }

  async function fetchLiveGraph() {
    try {
      const snap = snapshot();
      const proj = snap.projectFilter || snap.projects?.[0]?.slug || '';
      if (!proj) {
        ui.graphData = null;
        ui.graphProject = '';
        return;
      }
      if (ui.graphProject && ui.graphProject !== proj) {
        ui.graphData = null;
      }
      ui.graphProject = proj;
      const data = await host.apiFetch(`/v1/knowledge/graph?project=${encodeURIComponent(proj)}`);
      if (data && Array.isArray(data.nodes)) {
        ui.graphData = data;
        if (getDialog()?.open && ui.mode === 'graph') renderBody();
      }
    } catch {
      // Fall back cleanly to live workspace topology.
    }
  }

  function open(opts = {}) {
    if (opts.mode && opts.mode !== ui.mode) {
      ui.mode = opts.mode;
      ui.selectedEntity = null;
    } else if (opts.mode) {
      ui.mode = opts.mode;
    }
    if (opts.title) ui.focusTitle = opts.title;
    if (opts.markdown) ui.customMarkdown = opts.markdown;
    const dlg = getDialog();
    if (!dlg) return;
    renderBody();
    if (!dlg.open) dlg.showModal();
    if (ui.mode === 'graph') void fetchLiveGraph();
  }

  function bindEvents() {
    for (const btn of document.querySelectorAll('[data-viz-mode]')) {
      btn.addEventListener('click', () => {
        const nextMode = btn.dataset.vizMode || 'graph';
        if (nextMode !== ui.mode) {
          ui.mode = nextMode;
          ui.selectedEntity = null;
        }
        renderBody();
        if (ui.mode === 'graph' && !ui.graphData) void fetchLiveGraph();
      });
    }

    document.getElementById('viz-fullscreen-btn')?.addEventListener('click', () => {
      ui.fullscreen = !ui.fullscreen;
      renderBody();
    });

    document.getElementById('viz-refine-form')?.addEventListener('submit', (e) => {
      e.preventDefault();
      const inp = document.getElementById('viz-refine-input');
      const text = inp?.value.trim() || '';
      if (!text) return;
      inp.value = '';
      getDialog()?.close();
      if (typeof onRefine === 'function') onRefine(text, ui.mode);
    });

    document.getElementById('viz-attach-chat-btn')?.addEventListener('click', () => {
      if (typeof onAttachToChat === 'function') {
        onAttachToChat({
          id: `viz-${ui.mode}-${Date.now().toString(36)}`,
          kind: 'viz',
          label: `Viz: ${ui.mode}${ui.focusTitle ? ` · ${ui.focusTitle.slice(0, 24)}` : ''}`,
          content: `Current visualization mode: ${ui.mode}. Focus: ${ui.focusTitle || 'Workspace overview'}.`,
        });
      }
      getDialog()?.close();
    });

    document.getElementById('viz-spotlight-btn')?.addEventListener('click', () => {
      const snap = snapshot();
      const selected = getSelectedSpotlightNode();
      const target = resolveVizSpotlightTarget(selected, ui.mode, snap.activeView || 'village');
      getDialog()?.close();
      if (typeof host.spotlight === 'function') {
        void host.spotlight(target);
        return;
      }
      const viewEl =
        document.getElementById(`view-${target.view || snap.activeView || 'village'}`) ||
        document.getElementById('main-content');
      if (viewEl) {
        viewEl.classList.remove('is-steward-spotlight');
        void viewEl.offsetWidth;
        viewEl.classList.add('is-steward-spotlight');
        setTimeout(() => viewEl.classList.remove('is-steward-spotlight'), 1800);
      }
    });
  }

  return {
    open,
    bindEvents,
    setCanvasMarkdown(md, title = '') {
      ui.customMarkdown = String(md || '');
      if (title) ui.focusTitle = title;
      if (getDialog()?.open && ui.mode === 'canvas') renderBody();
    },
  };
}
