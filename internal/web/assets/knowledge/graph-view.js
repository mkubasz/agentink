/* Knowledge Graph view renderer (Tab 1): SVG layout, 5-level scope context,
   cluster/axis filters, node inspector, and DuckDB SQL/PGQ query workbench. */

const SVG_NS = 'http://www.w3.org/2000/svg';
const JSON_HEADERS = { 'Content-Type': 'application/json' };

const SCOPE_NOUNS = {
  project: 'Project',
  plan: 'Plan',
  spec: 'Spec',
  mission: 'Mission',
  scout: 'Scout',
};

const SOURCE_LABELS = {
  missions: 'Missions only',
  questions: 'Questions only',
  spec_docs: 'Spec docs only',
  scout: 'Scout only',
};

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

function sourceBadgeLabel(kind) {
  switch (kind) {
    case 'spec_doc':
      return 'spec doc';
    case 'mission_log':
      return 'mission log';
    case 'scout_doc':
      return 'scout finding';
    default:
      return '';
  }
}

export function createKnowledgeGraphView(ctx) {
  const {
    ui,
    el,
    setChildren,
    clipLabel,
    apiFetch,
    activeProjectSlug,
    plansForProject,
    specsForProject,
    missionsForProject,
    expeditionsForProject,
    loadGraph,
    runBatchEnrich,
    openQuestionDialog,
    openMissionRun,
    openScoutExpedition,
  } = ctx;

  function buildButtonLabel(building) {
    const noun = SCOPE_NOUNS[ui.scopeKind] || 'Graph';
    const shortId = ui.scopeId ? (ui.scopeId.length > 14 ? `${ui.scopeId.slice(0, 10)}…` : ui.scopeId) : '';
    const srcTag = ui.sourceFilter === 'missions' && ui.scopeKind !== 'mission' ? ' (Missions only)' : '';
    if (building) {
      return shortId ? `Building ${noun} ${shortId}…` : `Building ${noun} graph…`;
    }
    return shortId ? `Build ${noun} Graph${srcTag}` : `Build ${noun} Graph${srcTag}`;
  }

  function renderGraphHeader() {
    const badgesEl = document.getElementById('kb-engine-badges');
    const enrichBtn = document.getElementById('kb-enrich-btn');
    const installBtn = document.getElementById('kb-install-pgq-btn');
    const sum = ui.graphData?.summary;

    if (enrichBtn) {
      enrichBtn.disabled = ui.enriching;
      enrichBtn.textContent = buildButtonLabel(ui.enriching);
    }
    if (installBtn) {
      installBtn.disabled = ui.installingPGQ;
      installBtn.hidden = Boolean(sum?.duckpgq_available);
      installBtn.textContent = ui.installingPGQ ? 'Installing DuckPGQ…' : 'Enable DuckPGQ (SQL/PGQ)';
    }

    if (!badgesEl) return;
    if (!sum) {
      setChildren(badgesEl, el('span', { class: 'pill pill-muted' }, ui.loadingGraph ? 'Loading graph…' : 'Ready'));
      return;
    }

    const scopeNoun = SCOPE_NOUNS[sum.scope_kind || ui.scopeKind] || 'Project';
    const scopeChip = sum.scope_id
      ? `${scopeNoun}: ${clipLabel(sum.scope_id, 18)}`
      : `${scopeNoun}: All`;

    const isolationPill =
      (sum.scope_kind || ui.scopeKind) === 'mission'
        ? el('span', { class: 'pill pill-ok' }, 'Missions only · no specs')
        : (sum.scope_kind || ui.scopeKind) === 'scout'
          ? el('span', { class: 'pill pill-ok' }, 'Scout only · no specs')
          : sum.source_filter
            ? el('span', { class: 'pill pill-ok' }, SOURCE_LABELS[sum.source_filter] || sum.source_filter)
            : null;

    setChildren(
      badgesEl,
      el(
        'span',
        { class: `pill ${sum.duckpgq_available ? 'pill-ok' : 'pill-agent'}` },
        sum.duckpgq_available ? 'DuckPGQ SQL/PGQ active' : 'DuckDB SQL CTE fallback',
      ),
      el('span', { class: 'pill pill-rec' }, scopeChip),
      isolationPill,
      el('span', { class: 'pill pill-muted' }, `${sum.enriched_decisions}/${sum.total_decisions} tagged`),
      sum.cluster_count > 0 ? el('span', { class: 'pill pill-agent' }, `${sum.cluster_count} clusters`) : null,
      el('span', { class: 'pill pill-muted' }, `${sum.node_count} nodes · ${sum.edge_count} edges`),
      sum.pending_decisions > 0 ? el('span', { class: 'pill pill-warn' }, `${sum.pending_decisions} open`) : null,
    );
  }

  function describeCurrentScopeStrip() {
    const proj = activeProjectSlug();
    const kind = ui.scopeKind;
    const id = ui.scopeId;

    if (kind === 'spec' && id) {
      const spec = specsForProject(proj).find((s) => s.id === id);
      return {
        title: spec ? `${spec.id} — ${spec.title}` : id,
        meta: spec
          ? `${spec.column || spec.step || ''} (${spec.status || 'active'}) · tasks ${spec.tasks_done || 0}/${spec.tasks_total || 0}`
          : 'Spec scope',
        summary: spec?.summary || '',
        hint: 'Click "Build Spec Graph" to parse spec decisions + cluster with cheapest LLM.',
      };
    }

    if (kind === 'plan') {
      const plan = id ? plansForProject(proj).find((p) => p.id === id) : null;
      return {
        title: plan ? `Plan: ${plan.id} — ${plan.title || plan.id}` : 'All Plans',
        meta: plan
          ? `${plan.done_count || 0}/${plan.total_count || 0} items done${ui.sourceFilter ? ` · ${SOURCE_LABELS[ui.sourceFilter] || ui.sourceFilter}` : ''}`
          : `Plan scope${ui.sourceFilter ? ` · ${SOURCE_LABELS[ui.sourceFilter] || ui.sourceFilter}` : ''}`,
        summary: ui.sourceFilter === 'missions' ? 'Strictly mission-derived decisions for this plan (spec docs excluded).' : '',
        hint: 'Click "Build Plan Graph" to cluster decisions across this plan.',
      };
    }

    if (kind === 'mission') {
      const m = id ? missionsForProject(proj).find((item) => item.mission_id === id) : null;
      return {
        title: m ? `Mission ${m.mission_id.slice(0, 10)}… — ${clipLabel(m.prompt || m.status, 90)}` : 'All Missions (isolated from specs)',
        meta: m
          ? `${m.profile || 'agent'} · ${m.status || 'active'} · 100% isolated from spec docs`
          : 'Mission-only graph across project · 100% isolated from spec docs',
        summary: m?.prompt ? clipLabel(m.prompt, 220) : '',
        hint: 'Click "Build Mission Graph" to extract & cluster decisions from mission questions and activity timeline only (no spec files).',
      };
    }

    if (kind === 'scout') {
      const exp = id ? expeditionsForProject(proj).find((item) => item.id === id) : null;
      return {
        title: exp ? `Scout: ${exp.topic || exp.id}` : 'All Scout Expeditions (isolated from specs)',
        meta: exp
          ? `${exp.status || 'planned'} · ${(exp.waypoints || []).length} waypoints · ${exp.has_report ? 'report ready' : 'in progress'} · isolated from spec docs`
          : 'Scout-only graph · 100% isolated from spec docs',
        summary: exp?.objective ? clipLabel(exp.objective, 220) : '',
        hint: 'Click "Build Scout Graph" to cluster research findings, waypoints, report sections, and scout questions.',
      };
    }

    if (ui.sourceFilter) {
      return {
        title: `Project: ${proj || 'Workspace'} · ${SOURCE_LABELS[ui.sourceFilter] || ui.sourceFilter}`,
        meta:
          ui.sourceFilter === 'missions'
            ? 'Project graph built strictly from missions (spec markdown docs excluded)'
            : `Filtered source: ${SOURCE_LABELS[ui.sourceFilter] || ui.sourceFilter}`,
        summary: '',
        hint: 'Click "Build Project Graph" to cluster items matching this source filter.',
      };
    }

    return null;
  }

  function renderScopeStrip() {
    const strip = document.getElementById('kb-spec-strip');
    if (!strip) return;

    const info = describeCurrentScopeStrip();
    if (!info) {
      strip.hidden = true;
      setChildren(strip);
      return;
    }

    const sum = ui.graphData?.summary;
    strip.hidden = false;
    setChildren(
      strip,
      el(
        'div',
        { class: 'kb-spec-strip-main' },
        el('strong', {}, info.title),
        info.meta ? el('span', { class: 'mono-meta' }, info.meta) : null,
        info.summary ? el('p', { class: 'kb-spec-strip-summary' }, clipLabel(info.summary, 220)) : null,
      ),
      el(
        'div',
        { class: 'kb-spec-strip-meta' },
        sum && sum.total_decisions === 0 ? el('span', { class: 'pill pill-warn' }, info.hint) : null,
      ),
    );
  }

  function renderClusterStrip() {
    const strip = document.getElementById('kb-cluster-strip');
    if (!strip) return;

    const clusters = ui.graphData?.clusters || [];
    if (!clusters.length) {
      setChildren(strip);
      return;
    }

    setChildren(
      strip,
      el('span', { class: 'mono-meta kb-cluster-strip-label' }, `Clusters (${clusters.length}):`),
      el(
        'button',
        {
          type: 'button',
          class: `kb-chip${!ui.clusterFilter ? ' is-active' : ''}`,
          'aria-pressed': String(!ui.clusterFilter),
          onClick: () => {
            ui.clusterFilter = '';
            void loadGraph();
          },
        },
        'All clusters',
      ),
      ...clusters.map((cl) =>
        el(
          'button',
          {
            type: 'button',
            class: `kb-chip kb-chip-cluster${ui.clusterFilter === cl.id ? ' is-active' : ''}`,
            'aria-pressed': String(ui.clusterFilter === cl.id),
            title: cl.summary || cl.label,
            onClick: () => {
              ui.clusterFilter = ui.clusterFilter === cl.id ? '' : cl.id;
              void loadGraph();
            },
          },
          `${cl.label} (${cl.count})`,
        ),
      ),
    );
  }

  function renderAxisFilterGroup(label, items, currentValue, onSelect) {
    if (!items.length) return null;
    const makeChip = (text, active, onClick) =>
      el('button', { type: 'button', class: `kb-chip${active ? ' is-active' : ''}`, 'aria-pressed': String(active), onClick }, text);

    return el(
      'div',
      { class: 'kb-filter-group' },
      el('span', { class: 'mono-meta' }, `${label}:`),
      makeChip('All', !currentValue, () => onSelect('')),
      ...items.map((item) =>
        makeChip(`${item.key} (${item.count})`, currentValue === item.key, () => onSelect(currentValue === item.key ? '' : item.key)),
      ),
    );
  }

  function renderGraphFilters() {
    const wrap = document.getElementById('kb-axis-filters');
    if (!wrap || !ui.graphData) return;

    setChildren(
      wrap,
      renderAxisFilterGroup('Domain', ui.graphData.domain_counts || [], ui.domainFilter, (val) => {
        ui.domainFilter = val;
        void loadGraph();
      }),
      renderAxisFilterGroup('Impact', ui.graphData.impact_counts || [], ui.impactFilter, (val) => {
        ui.impactFilter = val;
        void loadGraph();
      }),
      renderAxisFilterGroup('Component', (ui.graphData.components || []).slice(0, 10), ui.componentFilter, (val) => {
        ui.componentFilter = val;
        void loadGraph();
      }),
    );
  }

  function computeGraphColumns(nodes) {
    const clusters = nodes.filter((n) => n.kind === 'cluster').slice(0, 14);
    const decisions = nodes.filter((n) => n.kind === 'decision').slice(0, 26);
    const tags = nodes.filter((n) => n.kind === 'group_tag').slice(0, 18);
    const comps = nodes.filter((n) => n.kind === 'component').slice(0, 16);

    decisions.sort((a, b) => String(a.cluster_id || 'zzz').localeCompare(String(b.cluster_id || 'zzz')));

    const hasClusters = clusters.length > 0;
    const cols = hasClusters
      ? [
          { title: `Clusters (${clusters.length})`, items: clusters, x: 24, w: 190 },
          { title: `Decisions (${decisions.length})`, items: decisions, x: 278, w: 245 },
          { title: `Group Tags (${tags.length})`, items: tags, x: 584, w: 190 },
          { title: `Components (${comps.length})`, items: comps, x: 824, w: 156 },
        ]
      : [
          { title: `Decisions (${decisions.length})`, items: decisions, x: 36, w: 245 },
          { title: `Group Tags (${tags.length})`, items: tags, x: 360, w: 210 },
          { title: `Components (${comps.length})`, items: comps, x: 650, w: 175 },
        ];

    return {
      cols,
      hasClusters,
      decisionSet: new Set(decisions.map((n) => n.id)),
      visibleSet: new Set([...clusters, ...decisions, ...tags, ...comps].map((n) => n.id)),
    };
  }

  function buildEdgePathD(a, b, nodeH, isDecisionToDecision) {
    const y1 = a.y + nodeH / 2;
    const y2 = b.y + nodeH / 2;
    if (isDecisionToDecision) {
      return `M ${a.x} ${y1} C ${a.x - 36} ${y1}, ${b.x - 36} ${y2}, ${b.x} ${y2}`;
    }
    const x1 = a.x <= b.x ? a.x + a.w : a.x;
    const x2 = a.x <= b.x ? b.x : b.x + b.w;
    const mid = (x1 + x2) / 2;
    return `M ${x1} ${y1} C ${mid} ${y1}, ${mid} ${y2}, ${x2} ${y2}`;
  }

  function renderGraphSVG() {
    const stage = document.getElementById('kb-graph-stage');
    if (!stage) return;

    const nodes = ui.graphData?.nodes || [];
    const edges = ui.graphData?.edges || [];

    if (!nodes.length) {
      const noun = SCOPE_NOUNS[ui.scopeKind] || 'Scope';
      const emptyHint =
        ui.scopeKind === 'mission'
          ? 'Click "Build Mission Graph" to extract decisions from this mission’s questions and activity timeline only (no spec files).'
          : ui.scopeKind === 'scout'
            ? 'Click "Build Scout Graph" to extract findings from this expedition’s waypoints, report, and questions (no spec files).'
            : `Click "${buildButtonLabel(false)}" to cluster items in this ${noun.toLowerCase()} scope and populate DuckPGQ edges.`;

      setChildren(
        stage,
        el(
          'div',
          { class: 'empty-state' },
          el(
            'p',
            { class: 'empty-title' },
            `No Decision Graph nodes for ${noun}${ui.scopeId ? ` ${clipLabel(ui.scopeId, 18)}` : ''} yet.`,
          ),
          el('p', { class: 'mono-meta' }, emptyHint),
          el(
            'button',
            { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void runBatchEnrich() },
            buildButtonLabel(false),
          ),
        ),
      );
      return;
    }

    const { cols, hasClusters, decisionSet, visibleSet } = computeGraphColumns(nodes);
    const visibleEdges = edges.filter((e) => visibleSet.has(e.source) && visibleSet.has(e.target));

    const nodeH = 40;
    const rowGap = 12;
    const maxRows = Math.max(1, ...cols.map((c) => c.items.length));
    const width = hasClusters ? 1004 : 860;
    const height = Math.max(260, 56 + maxRows * (nodeH + rowGap) + 24);

    const pos = new Map();
    for (const col of cols) {
      col.items.forEach((n, i) => {
        pos.set(n.id, { x: col.x, y: 48 + i * (nodeH + rowGap), w: col.w, node: n });
      });
    }

    const headGroup = svgEl(
      'g',
      { class: 'kb-svg-headers' },
      ...cols.map((col) => svgEl('text', { x: col.x, y: 26, class: 'mmd-subgraph-title' }, col.title)),
    );

    const edgeGroup = svgEl('g', { class: 'kb-svg-edges' });
    for (const e of visibleEdges) {
      const a = pos.get(e.source);
      const b = pos.get(e.target);
      if (!a || !b) continue;

      const isSelected = ui.selectedNodeId && (e.source === ui.selectedNodeId || e.target === ui.selectedNodeId);
      const cls = `kb-edge-path is-${String(e.relation || '').toLowerCase()}${isSelected ? ' is-highlight' : ''}`;
      const d = buildEdgePathD(a, b, nodeH, decisionSet.has(e.source) && decisionSet.has(e.target));
      edgeGroup.append(svgEl('path', { d, class: cls }, svgEl('title', {}, `${e.relation}${e.reason ? `: ${e.reason}` : ''}`)));
    }

    const nodeGroup = svgEl('g', { class: 'kb-svg-nodes' });
    for (const { x, y, w, node } of pos.values()) {
      const selected = node.id === ui.selectedNodeId;
      const roleClass =
        node.kind === 'cluster'
          ? 'is-cluster'
          : node.kind === 'decision'
            ? `is-decision${node.impact === 'strategic' ? ' is-strategic' : ''}${node.enriched ? '' : ' is-untagged'}`
            : node.kind === 'group_tag'
              ? 'is-tag'
              : 'is-component';

      const srcTag = sourceBadgeLabel(node.source_kind);
      const metaLine =
        node.kind === 'cluster'
          ? `${node.degree || 0} decision${node.degree === 1 ? '' : 's'}`
          : node.kind === 'decision'
            ? `${node.domain || 'untagged'} · ${srcTag || node.answer_choice || node.status || 'confirmed'}`
            : `${node.degree || 0} link${node.degree === 1 ? '' : 's'}`;

      const g = svgEl(
        'g',
        {
          class: `kb-node ${roleClass}${selected ? ' is-selected' : ''}`,
          tabindex: '0',
          role: 'button',
          'aria-label': `${node.kind}: ${node.label}`,
        },
        svgEl('title', {}, node.business_summary ? `${node.label} — ${node.business_summary}` : node.label),
        svgEl('rect', {
          x,
          y,
          width: w,
          height: nodeH,
          rx: node.kind === 'group_tag' ? 18 : node.kind === 'cluster' ? 12 : 8,
          class: 'kb-node-rect',
        }),
        svgEl('text', { x: x + 10, y: y + 17, class: 'kb-node-label' }, clipLabel(node.label, node.kind === 'decision' ? 32 : 24)),
        svgEl('text', { x: x + 10, y: y + 32, class: 'kb-node-meta' }, metaLine),
      );
      const selectNode = () => {
        ui.selectedNodeId = node.id;
        renderGraphSVG();
        renderNodeInspector();
      };
      g.addEventListener('click', selectNode);
      g.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter' || ev.key === ' ') {
          ev.preventDefault();
          selectNode();
        }
      });
      nodeGroup.append(g);
    }

    const svg = svgEl(
      'svg',
      {
        class: 'kb-graph-svg',
        viewBox: `0 0 ${width} ${height}`,
        role: 'img',
        'aria-label': `Decision Knowledge Graph (${ui.scopeKind})`,
      },
      headGroup,
      edgeGroup,
      nodeGroup,
    );

    setChildren(stage, svg);
  }

  function renderNodeInspector() {
    const panel = document.getElementById('kb-node-inspector');
    if (!panel) return;

    const nodes = ui.graphData?.nodes || [];
    const edges = ui.graphData?.edges || [];
    const node =
      nodes.find((n) => n.id === ui.selectedNodeId) ||
      nodes.find((n) => n.kind === 'cluster') ||
      nodes.find((n) => n.kind === 'decision') ||
      null;
    if (!node) {
      setChildren(panel, el('p', { class: 'mono-meta' }, 'Select any cluster, decision, or tag node to inspect its details and edges.'));
      return;
    }

    const connected = edges.filter((e) => e.source === node.id || e.target === node.id);
    const nodeMap = new Map(nodes.map((n) => [n.id, n]));

    const actions = [];
    if (node.kind === 'decision') {
      if (!node.source_kind || node.source_kind === 'question') {
        actions.push(
          el(
            'button',
            { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void openQuestionDialog(node.id) },
            'Open Question',
          ),
        );
      }
      if (node.mission_id && typeof openMissionRun === 'function' && node.source_kind !== 'scout_doc') {
        actions.push(
          el(
            'button',
            { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => openMissionRun(node.mission_id) },
            'Open Mission',
          ),
        );
      }
      if (node.scout_id && typeof openScoutExpedition === 'function') {
        actions.push(
          el(
            'button',
            { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => openScoutExpedition(node.scout_id) },
            'Open Scout',
          ),
        );
      }
    }

    const srcBadge = sourceBadgeLabel(node.source_kind);

    setChildren(
      panel,
      el(
        'div',
        { class: 'kb-inspector-head' },
        el('span', { class: 'pill pill-agent' }, node.kind),
        node.plan_id ? el('span', { class: 'pill pill-muted' }, `plan:${node.plan_id}`) : null,
        node.spec_id ? el('span', { class: 'pill pill-rec' }, node.spec_id) : null,
        node.mission_id ? el('span', { class: 'pill pill-muted' }, `mission:${node.mission_id.slice(0, 8)}`) : null,
        node.scout_id ? el('span', { class: 'pill pill-ok' }, `scout:${node.scout_id.slice(0, 8)}`) : null,
        srcBadge ? el('span', { class: 'pill pill-muted' }, srcBadge) : null,
        node.cluster_label && node.kind === 'decision' ? el('span', { class: 'pill pill-agent' }, node.cluster_label) : null,
        node.domain ? el('span', { class: 'pill pill-muted' }, `domain:${node.domain}`) : null,
        node.impact ? el('span', { class: `pill ${node.impact === 'strategic' ? 'pill-rec' : 'pill-muted'}` }, `impact:${node.impact}`) : null,
      ),
      el('h3', { class: 'kb-inspector-title' }, node.label),
      node.business_summary ? el('p', { class: 'kb-inspector-summary' }, node.business_summary) : null,
      node.answer_label || node.answer_words
        ? el('p', { class: 'mono-meta' }, `Decision: ${node.answer_choice ? `[${node.answer_choice}] ` : ''}${node.answer_label || node.answer_words}`)
        : null,
      node.group_tags?.length
        ? el('div', { class: 'kb-tag-row' }, ...node.group_tags.map((t) => el('span', { class: 'pill pill-muted' }, t)))
        : null,
      actions.length ? el('div', { class: 'kb-inspector-actions' }, ...actions) : null,
      el('h4', { class: 'kb-inspector-sub' }, `Connected edges (${connected.length})`),
      connected.length
        ? el(
            'ul',
            { class: 'kb-edge-list', role: 'list' },
            ...connected.slice(0, 16).map((e) => {
              const otherId = e.source === node.id ? e.target : e.source;
              const other = nodeMap.get(otherId);
              const dir = e.source === node.id ? '→' : '←';
              return el(
                'li',
                { class: 'kb-edge-item mono-meta' },
                el('span', { class: 'pill pill-muted' }, `${dir} ${e.relation}`),
                ' ',
                other ? other.label : otherId,
                e.reason ? ` (${e.reason})` : '',
              );
            }),
          )
        : el('p', { class: 'mono-meta' }, `No edges yet — click "${buildButtonLabel(false)}" to cluster and link nodes.`),
    );
  }

  function renderSampleQueries() {
    const bar = document.getElementById('kb-sql-samples');
    const sqlInput = document.getElementById('kb-sql-input');
    if (!bar || !ui.graphData?.sample_pgq) return;

    const labels = ['Decisions + Clusters', 'Scope Clusters', 'Decision Edges', 'DuckPGQ IN_CLUSTER', 'DuckPGQ RELATES'];
    setChildren(
      bar,
      ...ui.graphData.sample_pgq.map((q, i) =>
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              if (sqlInput) sqlInput.value = q;
              void runSQLQuery();
            },
          },
          labels[i] || `Query ${i + 1}`,
        ),
      ),
    );
  }

  async function runSQLQuery() {
    const sqlInput = document.getElementById('kb-sql-input');
    const outEl = document.getElementById('kb-sql-results');
    if (!sqlInput || !outEl) return;

    const sql = sqlInput.value.trim();
    if (!sql) return;

    setChildren(outEl, el('p', { class: 'mono-meta' }, 'Running DuckDB query…'));
    try {
      const res = await apiFetch('/v1/decisions/query', {
        method: 'POST',
        headers: JSON_HEADERS,
        body: JSON.stringify({ sql, limit: 50 }),
      });
      if (!res.rows?.length) {
        setChildren(outEl, el('p', { class: 'mono-meta' }, 'Query returned 0 rows.'));
        return;
      }

      const table = el(
        'table',
        { class: 'kb-sql-table' },
        el('thead', {}, el('tr', {}, ...res.columns.map((c) => el('th', {}, c)))),
        el(
          'tbody',
          {},
          ...res.rows.map((row) =>
            el('tr', {}, ...res.columns.map((c) => el('td', {}, row[c] === null || row[c] === undefined ? '' : String(row[c])))),
          ),
        ),
      );
      setChildren(
        outEl,
        el('div', { class: 'mono-meta kb-sql-meta' }, `${res.row_count} row(s)${res.truncated ? ' (truncated)' : ''}`),
        el('div', { class: 'md-table-wrap' }, table),
      );
    } catch (err) {
      setChildren(outEl, el('div', { class: 'form-error', role: 'alert' }, err.message));
    }
  }

  function renderGraph() {
    renderGraphHeader();
    renderScopeStrip();
    renderClusterStrip();
    renderGraphFilters();
    renderGraphSVG();
    renderNodeInspector();
    renderSampleQueries();
  }

  return {
    renderGraph,
    renderGraphHeader,
    runSQLQuery,
  };
}
