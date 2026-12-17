/* Knowledge Base view controller:
   Orchestrates state, API actions, tab routing, and event wiring while
   delegating Tab 1 (DuckPGQ Decision Graph) to knowledge/graph-view.js
   and Tab 2 (Business & Architecture Report) to knowledge/report-view.js. */

import { createKnowledgeGraphView } from '/assets/knowledge/graph-view.js';
import { createKnowledgeReportView } from '/assets/knowledge/report-view.js';

const JSON_HEADERS = { 'Content-Type': 'application/json' };
const LLM_TIMEOUT_MS = 120_000;

/**
 * Safely replaces children of a DOM element while dropping null/undefined/false
 * placeholders (native Element.replaceChildren turns null into literal "null").
 */
function setChildren(node, ...children) {
  if (!node) return;
  const flat = children.flat(Infinity).filter((c) => c !== null && c !== undefined && c !== false);
  node.replaceChildren(...flat);
}

function clipLabel(s, max = 30) {
  const t = String(s || '').replace(/\s+/g, ' ').trim();
  return t.length > max ? `${t.slice(0, max - 1)}…` : t;
}

export function createKnowledgeController(deps) {
  const {
    el,
    apiFetch,
    showBanner,
    getProjects,
    getProjectFilter,
    getMissions,
    getSpecs,
    openQuestionDialog,
    openMissionRun,
  } = deps;

  const ui = {
    visible: false,
    activeTab: 'graph', // 'graph' | 'report'
    specId: '', // selected spec_id (per-spec default)
    specUserChoseAll: false,
    clusterFilter: '',
    domainFilter: '',
    impactFilter: '',
    componentFilter: '',
    selectedNodeId: '',
    graphData: null,
    providers: [],
    cheapestHint: 'auto',
    savedReports: [],
    reportData: null,
    reportError: '',
    loadingGraph: false,
    enriching: false,
    installingPGQ: false,
    generatingReport: false,
    reportScope: {
      project: '',
      missionId: '',
      specId: '',
      fromRef: 'HEAD~5',
      language: 'pl',
      providerId: '',
      useLLM: true,
    },
  };

  function activeProjectSlug() {
    const projects = getProjects() || [];
    return ui.reportScope.project || getProjectFilter() || projects[0]?.slug || '';
  }

  function specsForProject(projSlug) {
    const all = getSpecs() || [];
    if (!projSlug) return all;
    return all.filter((s) => s.project === projSlug);
  }

  function ensureDefaultSpecSelected() {
    const proj = activeProjectSlug();
    const specs = specsForProject(proj);
    if (!specs.length) return;

    const exists = (id) => Boolean(id && specs.some((s) => s.id === id));
    if (!ui.specUserChoseAll && !exists(ui.specId)) {
      ui.specId = specs[0].id;
    }
    if (ui.specId && !ui.reportScope.specId && !ui.specUserChoseAll) {
      ui.reportScope.specId = ui.specId;
    }
  }

  function syncGraphSpecSelector() {
    ensureDefaultSpecSelected();
    const sel = document.getElementById('kb-graph-spec');
    if (!sel) return;

    const specs = specsForProject(activeProjectSlug());
    setChildren(
      sel,
      el('option', { value: '' }, 'All specs (global)'),
      ...specs.map((s) => el('option', { value: s.id }, `${s.id} · ${clipLabel(s.title, 40)}`)),
    );
    sel.value = ui.specId || '';
  }

  const graphView = createKnowledgeGraphView({
    ui,
    el,
    setChildren,
    clipLabel,
    apiFetch,
    activeProjectSlug,
    specsForProject,
    loadGraph,
    runBatchEnrich,
    openQuestionDialog,
    openMissionRun,
  });

  const reportView = createKnowledgeReportView({
    ui,
    el,
    setChildren,
    clipLabel,
    getProjects,
    getProjectFilter,
    getMissions,
    specsForProject,
    ensureDefaultSpecSelected,
    syncGraphSpecSelector,
    generateReport,
    openQuestionDialog,
  });

  function getTabs() {
    return [...document.querySelectorAll('#kb-tablist [role="tab"]')];
  }

  function getPanels() {
    return [...document.querySelectorAll('#view-knowledge [role="tabpanel"]')];
  }

  function activateTab(tabName, moveFocus = false) {
    ui.activeTab = tabName === 'report' ? 'report' : 'graph';
    const tabs = getTabs();
    const panels = getPanels();

    for (const tab of tabs) {
      const selected = tab.dataset.kbTab === ui.activeTab;
      tab.setAttribute('aria-selected', String(selected));
      tab.tabIndex = selected ? 0 : -1;
      tab.classList.toggle('is-selected', selected);
      if (selected && moveFocus) tab.focus();
    }

    for (const panel of panels) {
      const active = panel.dataset.kbPanel === ui.activeTab;
      if (active) {
        panel.removeAttribute('hidden');
        panel.tabIndex = 0;
      } else {
        panel.setAttribute('hidden', 'until-found');
        panel.removeAttribute('tabindex');
      }
    }

    if (ui.activeTab === 'report') {
      if (ui.specId && !ui.reportScope.specId && !ui.specUserChoseAll) {
        ui.reportScope.specId = ui.specId;
      }
      reportView.syncReportSelectors();
      void ensureReportVisible();
    }
  }

  async function loadProviders() {
    try {
      const cfg = await apiFetch('/v1/steward/config');
      ui.providers = (cfg?.providers || []).filter((p) => p.enabled);
      const ready = ui.providers.filter((p) => p.available);
      const firstCheap = ready[0] || ui.providers[0];
      ui.cheapestHint = firstCheap ? `${firstCheap.id} · ${firstCheap.model}` : cfg?.active_provider || 'auto';

      const populate = (selId) => {
        const sel = document.getElementById(selId);
        if (!sel) return;
        const prev = sel.value;
        setChildren(
          sel,
          el('option', { value: '' }, `Cheapest available (${ui.cheapestHint})`),
          ...ui.providers.map((p) =>
            el('option', { value: p.id }, `${p.label} · ${p.model}${p.available ? '' : ' (unavailable)'}`),
          ),
        );
        if (prev && [...sel.options].some((o) => o.value === prev)) sel.value = prev;
      };

      populate('kb-provider-select');
      populate('kb-rep-provider');
    } catch {
      // Optional; heuristic fallback always works.
    }
  }

  async function loadGraph() {
    if (ui.loadingGraph) return;
    syncGraphSpecSelector();
    ui.loadingGraph = true;
    graphView.renderGraphHeader();
    try {
      const params = new URLSearchParams();
      const proj = activeProjectSlug();
      if (proj) params.set('project', proj);
      if (ui.specId) params.set('spec_id', ui.specId);
      if (ui.clusterFilter) params.set('cluster', ui.clusterFilter);
      if (ui.domainFilter) params.set('domain', ui.domainFilter);
      if (ui.impactFilter) params.set('impact', ui.impactFilter);
      if (ui.componentFilter) params.set('component', ui.componentFilter);

      ui.graphData = await apiFetch(`/v1/knowledge/graph?${params.toString()}`);
      graphView.renderGraph();
    } catch (err) {
      showBanner(`Could not load Decision Knowledge Graph: ${err.message}`, 'error');
    } finally {
      ui.loadingGraph = false;
      graphView.renderGraphHeader();
    }
  }

  async function runBatchEnrich(modeOverride = '') {
    if (ui.enriching) return;
    ui.enriching = true;
    graphView.renderGraphHeader();

    const modeSel = document.getElementById('kb-enrich-mode');
    const provSel = document.getElementById('kb-provider-select');
    const forceEl = document.getElementById('kb-enrich-force');

    const mode = modeOverride || modeSel?.value || 'auto';
    const providerId = provSel?.value || '';
    const force = Boolean(forceEl?.checked);

    try {
      const res = await apiFetch('/v1/knowledge/enrich', {
        method: 'POST',
        headers: JSON_HEADERS,
        timeoutMs: LLM_TIMEOUT_MS,
        body: JSON.stringify({
          project: activeProjectSlug(),
          spec_id: ui.specId || '',
          mode,
          provider_id: providerId,
          force,
          limit: 80,
        }),
      });
      const note = res.fallback_used ? ` (fallback: ${res.fallback_reason})` : '';
      const specTag = res.spec_id ? `[${res.spec_id}] ` : '';
      showBanner(
        `${specTag}Built graph: ${res.processed} decision(s), ${res.clusters_created || 0} cluster(s), ${res.edges_added} edge(s), skipped ${res.skipped} [${res.mode}${res.model ? ` · ${res.model}` : ''}]${note}.`,
      );
      await loadGraph();
    } catch (err) {
      showBanner(`Spec graph build failed: ${err.message}`, 'error');
    } finally {
      ui.enriching = false;
      graphView.renderGraphHeader();
    }
  }

  async function installDuckPGQ() {
    if (ui.installingPGQ) return;
    ui.installingPGQ = true;
    graphView.renderGraphHeader();
    try {
      const res = await apiFetch('/v1/knowledge/duckpgq/install', {
        method: 'POST',
        headers: JSON_HEADERS,
        timeoutMs: LLM_TIMEOUT_MS,
        body: JSON.stringify({}),
      });
      showBanner(res.message || `DuckPGQ engine: ${res.engine}`);
      await loadGraph();
    } catch (err) {
      showBanner(`DuckPGQ install failed (SQL CTE fallback remains active): ${err.message}`, 'error');
    } finally {
      ui.installingPGQ = false;
      graphView.renderGraphHeader();
    }
  }

  async function loadSavedReports() {
    try {
      const params = new URLSearchParams();
      const proj = ui.reportScope.project || activeProjectSlug();
      if (proj) params.set('project', proj);
      const res = await apiFetch(`/v1/knowledge/reports?${params.toString()}`);
      ui.savedReports = res?.reports || [];
      reportView.renderSavedReportsBar();
    } catch {
      ui.savedReports = [];
      reportView.renderSavedReportsBar();
    }
  }

  async function ensureReportVisible() {
    await loadSavedReports();
    const targetSpec = ui.reportScope.specId || '';
    const match = ui.savedReports.find(
      (r) => (!ui.reportScope.project || r.project === ui.reportScope.project) && (r.spec_id || '') === targetSpec,
    );
    if (match) {
      ui.reportData = match;
      ui.reportError = '';
      reportView.renderSavedReportsBar();
      reportView.renderReport();
      return;
    }
    if (!ui.generatingReport) {
      await generateReport(false);
    }
  }

  async function generateReport(saveToDocs = false) {
    if (ui.generatingReport) return;
    ui.generatingReport = true;
    ui.reportError = '';

    const genBtn = document.getElementById('kb-rep-generate-btn');
    const saveBtn = document.getElementById('kb-rep-save-btn');
    if (genBtn) {
      genBtn.disabled = true;
      genBtn.textContent = 'Generating…';
    }
    if (saveBtn) saveBtn.disabled = true;

    const projSel = document.getElementById('kb-rep-project');
    const misSel = document.getElementById('kb-rep-mission');
    const specSel = document.getElementById('kb-rep-spec');
    const fromEl = document.getElementById('kb-rep-from');
    const langEl = document.getElementById('kb-rep-lang');
    const provEl = document.getElementById('kb-rep-provider');
    const llmEl = document.getElementById('kb-rep-llm');

    ui.reportScope = {
      project: projSel?.value ?? ui.reportScope.project,
      missionId: misSel?.value ?? ui.reportScope.missionId,
      specId: specSel?.value ?? ui.reportScope.specId,
      fromRef: fromEl?.value.trim() || 'HEAD~5',
      language: langEl?.value || 'pl',
      providerId: provEl?.value ?? ui.reportScope.providerId,
      useLLM: llmEl ? Boolean(llmEl.checked) : ui.reportScope.useLLM,
    };

    reportView.renderReportLoading();

    try {
      const data = await apiFetch('/v1/knowledge/report', {
        method: 'POST',
        headers: JSON_HEADERS,
        timeoutMs: LLM_TIMEOUT_MS,
        body: JSON.stringify({
          project: ui.reportScope.project,
          mission_id: ui.reportScope.missionId,
          spec_id: ui.reportScope.specId,
          from_ref: ui.reportScope.fromRef,
          language: ui.reportScope.language,
          provider_id: ui.reportScope.providerId,
          use_llm: ui.reportScope.useLLM,
          save_to_docs: saveToDocs,
        }),
      });
      ui.reportData = data;
      ui.reportError = '';
      reportView.renderReport();
      void loadSavedReports();
      if (saveToDocs && data.saved_path) {
        showBanner(`Saved business report to ${data.saved_path}`);
      } else if (data.author_mode === 'llm') {
        showBanner(`Business Report generated by cheapest agent (${data.author_provider} · ${data.author_model}).`);
      }
    } catch (err) {
      ui.reportError = err.message || 'Unknown error';
      reportView.renderReport();
      showBanner(`Could not generate Business Report: ${err.message}`, 'error');
    } finally {
      ui.generatingReport = false;
      if (genBtn) {
        genBtn.disabled = false;
        genBtn.textContent = 'Generate Report';
      }
      if (saveBtn) saveBtn.disabled = false;
    }
  }

  function bindEvents() {
    const tablist = document.getElementById('kb-tablist');
    const tabs = getTabs();

    for (const tab of tabs) {
      tab.addEventListener('click', () => activateTab(tab.dataset.kbTab || 'graph'));
    }

    tablist?.addEventListener('keydown', (e) => {
      const idx = tabs.indexOf(document.activeElement);
      if (idx < 0) return;
      let nextIdx = -1;
      if (e.key === 'ArrowRight') nextIdx = (idx + 1) % tabs.length;
      else if (e.key === 'ArrowLeft') nextIdx = (idx - 1 + tabs.length) % tabs.length;
      else if (e.key === 'Home') nextIdx = 0;
      else if (e.key === 'End') nextIdx = tabs.length - 1;
      if (nextIdx >= 0) {
        e.preventDefault();
        activateTab(tabs[nextIdx].dataset.kbTab || 'graph', true);
      }
    });

    // Synchronize tab selection if browser Find-in-Page matches inside hidden="until-found" panel.
    for (const panel of getPanels()) {
      panel.addEventListener('beforematch', () => {
        activateTab(panel.dataset.kbPanel || 'graph');
      });
    }

    document.getElementById('kb-graph-spec')?.addEventListener('change', (e) => {
      const val = e.currentTarget.value;
      ui.specId = val;
      ui.specUserChoseAll = val === '';
      ui.reportScope.specId = val;
      ui.clusterFilter = '';
      ui.selectedNodeId = '';
      reportView.syncReportSelectors();
      void loadGraph();
    });

    document.getElementById('kb-enrich-btn')?.addEventListener('click', () => void runBatchEnrich());
    document.getElementById('kb-enrich-heuristic-btn')?.addEventListener('click', () => void runBatchEnrich('heuristic'));
    document.getElementById('kb-open-report-btn')?.addEventListener('click', () => {
      openReportFor({ project: activeProjectSlug(), specId: ui.specId });
    });
    document.getElementById('kb-install-pgq-btn')?.addEventListener('click', () => void installDuckPGQ());
    document.getElementById('kb-sql-run-btn')?.addEventListener('click', () => void graphView.runSQLQuery());

    document.getElementById('kb-rep-project')?.addEventListener('change', (e) => {
      ui.reportScope.project = e.currentTarget.value;
      ui.reportScope.missionId = '';
      ui.reportScope.specId = '';
      ui.specId = '';
      ui.specUserChoseAll = false;
      reportView.syncReportSelectors();
      syncGraphSpecSelector();
      void loadSavedReports();
    });
    document.getElementById('kb-rep-spec')?.addEventListener('change', (e) => {
      const val = e.currentTarget.value;
      ui.reportScope.specId = val;
      ui.specId = val;
      ui.specUserChoseAll = val === '';
      syncGraphSpecSelector();
      void ensureReportVisible();
    });
    document.getElementById('kb-rep-generate-btn')?.addEventListener('click', () => void generateReport(false));
    document.getElementById('kb-rep-save-btn')?.addEventListener('click', () => void generateReport(true));
  }

  function setVisible(visible) {
    ui.visible = Boolean(visible);
    if (ui.visible) {
      void loadProviders();
      syncGraphSpecSelector();
      void loadGraph();
      if (ui.activeTab === 'report') {
        reportView.syncReportSelectors();
        void ensureReportVisible();
      }
    }
  }

  function openReportFor({ project = '', missionId = '', specId = '' } = {}) {
    ui.reportScope.project = project || activeProjectSlug();
    ui.reportScope.missionId = missionId || '';
    ui.reportScope.specId = specId || '';
    if (specId) {
      ui.specId = specId;
      ui.specUserChoseAll = false;
    }
    ui.reportData = null;
    ui.reportError = '';
    activateTab('report');
    reportView.syncReportSelectors();
    void generateReport(false);
  }

  return {
    bindEvents,
    setVisible,
    loadGraph,
    openReportFor,
  };
}
