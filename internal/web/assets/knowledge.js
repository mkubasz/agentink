/* Knowledge Base view controller:
   Orchestrates state, API actions, tab routing, and event wiring across the
   5 graph/report scopes (project, plan, spec, mission, scout) and source
   isolation filters, delegating Tab 1 (DuckPGQ Decision Graph) to
   knowledge/graph-view.js and Tab 2 (Business Report) to knowledge/report-view.js. */

import { createKnowledgeGraphView } from '/assets/knowledge/graph-view.js';
import { createKnowledgeReportView } from '/assets/knowledge/report-view.js';
import { panelText } from '/assets/steward/i18n.js';

const JSON_HEADERS = { 'Content-Type': 'application/json' };
const LLM_TIMEOUT_MS = 120_000;

const SCOPE_LABELS = {
  project: 'Project',
  plan: 'Plan',
  spec: 'Spec',
  mission: 'Mission',
  scout: 'Scout',
};

const SCOPE_LABELS_PL = {
  project: 'Projekt',
  plan: 'Plan',
  spec: 'Spec',
  mission: 'Misja',
  scout: 'Zwiad',
};

function isPolish() {
  return document.documentElement?.lang === 'pl';
}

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

function normalizeScopeKind(raw) {
  const s = String(raw || '').trim().toLowerCase();
  return s in SCOPE_LABELS ? s : 'project';
}

function scopeAllowsSourceFilter(scopeKind) {
  return scopeKind !== 'mission' && scopeKind !== 'scout';
}

export function createKnowledgeController(deps) {
  const {
    el,
    apiFetch,
    showBanner,
    getProjects,
    getProjectFilter,
    getPlans,
    getMissions,
    getSpecs,
    getExpeditions,
    openQuestionDialog,
    openMissionRun,
    openScoutExpedition,
  } = deps;

  const ui = {
    visible: false,
    activeTab: 'graph', // 'graph' | 'report'
    scopeKind: 'project', // 'project' | 'plan' | 'spec' | 'mission' | 'scout'
    scopeId: '',
    sourceFilter: '', // '' | 'missions' | 'questions' | 'spec_docs'
    projectSlug: '',
    clusterFilter: '',
    domainFilter: '',
    impactFilter: '',
    componentFilter: '',
    selectedNodeId: '',
    graphData: null,
    providers: [],
    cheapestHint: 'auto',
    autoEnrich: false,
    savedReports: [],
    reportData: null,
    reportError: '',
    loadingGraph: false,
    enriching: false,
    installingPGQ: false,
    generatingReport: false,
    reportScope: {
      scopeKind: 'project',
      scopeId: '',
      sourceFilter: '',
      project: '',
      fromRef: 'HEAD~5',
      language: 'pl',
      providerId: '',
      useLLM: true,
    },
  };

  function announceStatus(msg) {
    const live = document.getElementById('kb-status-live');
    if (live) live.textContent = msg;
  }

  function activeProjectSlug() {
    const projects = getProjects() || [];
    if (ui.scopeKind === 'project' && ui.scopeId) return ui.scopeId;
    return ui.projectSlug || getProjectFilter() || projects[0]?.slug || '';
  }

  function plansForProject(projSlug) {
    const all = typeof getPlans === 'function' ? getPlans() || [] : [];
    if (!projSlug) return all;
    return all.filter((p) => !p.project || p.project === projSlug);
  }

  function specsForProject(projSlug) {
    const all = typeof getSpecs === 'function' ? getSpecs() || [] : [];
    if (!projSlug) return all;
    return all.filter((s) => !s.project || s.project === projSlug);
  }

  function missionsForProject(projSlug) {
    const all = typeof getMissions === 'function' ? getMissions() || [] : [];
    if (!projSlug) return all;
    return all.filter((m) => !m.project || m.project === projSlug);
  }

  function expeditionsForProject(projSlug) {
    const all = typeof getExpeditions === 'function' ? getExpeditions() || [] : [];
    if (!projSlug) return all;
    return all.filter((e) => !e.project || e.project === projSlug || e.project === 'scout');
  }

  function buildScopePayload(scopeKind, scopeId, sourceFilter, fallbackProject) {
    const kind = normalizeScopeKind(scopeKind);
    const id = String(scopeId || '').trim();
    const proj = kind === 'project' ? id || fallbackProject : fallbackProject;
    const sf = scopeAllowsSourceFilter(kind) ? String(sourceFilter || '').trim() : '';

    return {
      scope_kind: kind,
      project: proj,
      plan_id: kind === 'plan' ? id : '',
      spec_id: kind === 'spec' ? id : '',
      mission_id: kind === 'mission' ? id : '',
      scout_id: kind === 'scout' ? id : '',
      source_filter: sf,
    };
  }

  function populateTargetSelect(selEl, labelEl, scopeKind, currentId, projSlug) {
    if (!selEl) return currentId;
    const kind = normalizeScopeKind(scopeKind);
    const pl = isPolish();
    if (labelEl) labelEl.textContent = (pl ? SCOPE_LABELS_PL[kind] : SCOPE_LABELS[kind]) || (pl ? 'Cel' : 'Target');

    let options = [];
    if (kind === 'project') {
      const projects = getProjects() || [];
      options = [
        el('option', { value: '' }, pl ? 'Wszystkie projekty (workspace)' : 'All projects (workspace)'),
        ...projects.map((p) => el('option', { value: p.slug }, p.name || p.slug)),
      ];
    } else if (kind === 'plan') {
      const plans = plansForProject(projSlug);
      options = [
        el('option', { value: '' }, pl ? 'Wszystkie plany' : 'All plans'),
        ...plans.map((plItem) => el('option', { value: plItem.id }, `${plItem.id} · ${clipLabel(plItem.title || plItem.id, 38)}`)),
      ];
    } else if (kind === 'spec') {
      const specs = specsForProject(projSlug);
      options = [
        el('option', { value: '' }, pl ? 'Wszystkie specyfikacje' : 'All specs'),
        ...specs.map((s) => el('option', { value: s.id }, `${s.id} · ${clipLabel(s.title, 40)}`)),
      ];
    } else if (kind === 'mission') {
      const missions = missionsForProject(projSlug);
      options = [
        el('option', { value: '' }, pl ? 'Wszystkie misje (tylko misje)' : 'All missions (missions only)'),
        ...missions.slice(0, 40).map((m) =>
          el(
            'option',
            { value: m.mission_id },
            `${m.mission_id.slice(0, 10)}… · ${clipLabel(m.prompt || m.spec_id || m.status, 42)}`,
          ),
        ),
      ];
    } else if (kind === 'scout') {
      const scouts = expeditionsForProject(projSlug);
      options = [
        el('option', { value: '' }, pl ? 'Wszystkie wyprawy (tylko zwiad)' : 'All scouts (scouts only)'),
        ...scouts.slice(0, 40).map((e) =>
          el('option', { value: e.id }, `${e.id.slice(0, 10)}… · ${clipLabel(e.topic || e.status, 42)}`),
        ),
      ];
    }

    setChildren(selEl, ...options);
    const valid = [...selEl.options].some((o) => o.value === currentId);
    const resolved = valid ? currentId : '';
    selEl.value = resolved;
    return resolved;
  }

  function syncGraphScopeControls() {
    const scopeSel = document.getElementById('kb-graph-scope');
    const targetSel = document.getElementById('kb-graph-target');
    const targetLabel = document.getElementById('kb-graph-target-label');
    const sourceWrap = document.getElementById('kb-graph-source-wrap');
    const sourceSel = document.getElementById('kb-graph-source');

    const proj = activeProjectSlug();
    if (ui.scopeKind === 'project' && !ui.scopeId && proj) {
      ui.scopeId = proj;
    }

    if (scopeSel) scopeSel.value = ui.scopeKind;
    ui.scopeId = populateTargetSelect(targetSel, targetLabel, ui.scopeKind, ui.scopeId, proj);

    const allowSource = scopeAllowsSourceFilter(ui.scopeKind);
    if (sourceWrap) sourceWrap.hidden = !allowSource;
    if (sourceSel) sourceSel.value = allowSource ? ui.sourceFilter : '';
  }

  const graphView = createKnowledgeGraphView({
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
  });

  const reportView = createKnowledgeReportView({
    ui,
    el,
    setChildren,
    clipLabel,
    activeProjectSlug,
    populateTargetSelect,
    scopeAllowsSourceFilter,
    syncGraphScopeControls,
    generateReport,
    openQuestionDialog,
  });

  function getTabs() {
    return [...document.querySelectorAll('#kb-tablist [role="tab"]')];
  }

  function getPanels() {
    return [...document.querySelectorAll('#view-knowledge [role="tabpanel"]')];
  }

  function syncChromeI18n() {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const graphOptSummary = document.querySelector('#kb-panel-graph .kb-options-disclosure > summary');
    if (graphOptSummary) graphOptSummary.textContent = t.kbOptionsTitle;
    const sqlSummary = document.querySelector('#kb-panel-graph .kb-sql-disclosure > summary');
    if (sqlSummary) sqlSummary.textContent = t.kbQueryTitle;
    const genBtn = document.getElementById('kb-rep-generate-btn');
    if (genBtn && !ui.generatingReport) genBtn.textContent = t.kbGenReport;
    const saveBtn = document.getElementById('kb-rep-save-btn');
    if (saveBtn) saveBtn.textContent = t.kbSaveDocs;
    syncAutoEnrichUI();
    graphView.renderGraphHeader();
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
      tab.classList.toggle('is-active', selected);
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

    graphView.renderGraphHeader();

    if (ui.activeTab === 'report') {
      reportView.syncReportSelectors();
      void ensureReportVisible();
    }
  }

  function syncAutoEnrichUI() {
    const pl = isPolish();
    const toggle = document.getElementById('kb-auto-enrich-toggle');
    const desc = document.getElementById('kb-mode-desc');
    if (toggle) toggle.checked = Boolean(ui.autoEnrich);
    if (desc) {
      desc.textContent = ui.autoEnrich
        ? (pl
            ? 'Auto-aktualizacja WŁĄCZONA — graf aktualizuje się automatycznie po zakończeniu misji lub zamknięciu specyfikacji (używa najtańszego modelu). Możesz też kliknąć Aktualizuj graf ręcznie.'
            : 'Auto-update ON — automatically updates when missions finish or specs move to Done (uses cheapest model). You can also click Update Graph anytime.')
        : (pl
            ? 'Na żądanie — kliknij Aktualizuj graf, aby połączyć nowe decyzje z Inboxu, misje i specyfikacje (najtańszy model), albo włącz Auto-aktualizację.'
            : 'On-demand — click Update Graph whenever you want to synthesize new Inbox decisions, missions, and specs (uses cheapest model), or turn on auto-update.');
    }
  }

  async function setAutoEnrich(enabled) {
    const pl = isPolish();
    const toggle = document.getElementById('kb-auto-enrich-toggle');
    const prev = ui.autoEnrich;
    ui.autoEnrich = Boolean(enabled);
    syncAutoEnrichUI();
    if (toggle) toggle.disabled = true;
    try {
      const updated = await apiFetch('/v1/steward/config', {
        method: 'PUT',
        headers: JSON_HEADERS,
        body: JSON.stringify({ knowledge_auto_enrich: ui.autoEnrich }),
      });
      ui.autoEnrich = Boolean(updated?.knowledge_auto_enrich);
      syncAutoEnrichUI();
      showBanner(
        ui.autoEnrich
          ? (pl
              ? 'Włączono auto-aktualizację Wiedzy: zakończone misje i specyfikacje będą wzbogacać graf automatycznie.'
              : 'Knowledge auto-update enabled: finished missions and completed specs will enrich the graph automatically.')
          : (pl
              ? 'Wyłączono auto-aktualizację Wiedzy: graf aktualizuje się wyłącznie na żądanie.'
              : 'Knowledge auto-update turned off: graph updates on demand only.'),
      );
    } catch (err) {
      ui.autoEnrich = prev;
      syncAutoEnrichUI();
      showBanner(
        pl
          ? `Nie udało się zapisać ustawienia auto-aktualizacji Wiedzy: ${err.message}`
          : `Could not save Knowledge auto-update setting: ${err.message}`,
        'error',
      );
    } finally {
      if (toggle) toggle.disabled = false;
    }
  }

  async function loadProviders() {
    try {
      const cfg = await apiFetch('/v1/steward/config');
      ui.autoEnrich = Boolean(cfg?.knowledge_auto_enrich);
      syncAutoEnrichUI();
      ui.providers = (cfg?.providers || []).filter((p) => p.enabled);
      const ready = ui.providers.filter((p) => p.available);
      const firstCheap = ready[0] || ui.providers[0];
      ui.cheapestHint = firstCheap ? `${firstCheap.id} · ${firstCheap.model}` : cfg?.active_provider || 'auto';

      const pl = isPolish();
      const populate = (selId) => {
        const sel = document.getElementById(selId);
        if (!sel) return;
        const prev = sel.value;
        setChildren(
          sel,
          el('option', { value: '' }, `${pl ? 'Najtańszy dostępny' : 'Cheapest available'} (${ui.cheapestHint})`),
          ...ui.providers.map((p) =>
            el('option', { value: p.id }, `${p.label} · ${p.model}${p.available ? '' : (pl ? ' (niedostępny)' : ' (unavailable)')}`),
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
    syncGraphScopeControls();
    ui.loadingGraph = true;
    graphView.renderGraphHeader();
    try {
      const scope = buildScopePayload(ui.scopeKind, ui.scopeId, ui.sourceFilter, activeProjectSlug());
      const params = new URLSearchParams();
      if (scope.project) params.set('project', scope.project);
      if (scope.scope_kind) params.set('scope_kind', scope.scope_kind);
      if (scope.plan_id) params.set('plan_id', scope.plan_id);
      if (scope.spec_id) params.set('spec_id', scope.spec_id);
      if (scope.mission_id) params.set('mission_id', scope.mission_id);
      if (scope.scout_id) params.set('scout_id', scope.scout_id);
      if (scope.source_filter) params.set('source_filter', scope.source_filter);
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
    const scope = buildScopePayload(ui.scopeKind, ui.scopeId, ui.sourceFilter, activeProjectSlug());

    try {
      const res = await apiFetch('/v1/knowledge/enrich', {
        method: 'POST',
        headers: JSON_HEADERS,
        timeoutMs: LLM_TIMEOUT_MS,
        body: JSON.stringify({
          ...scope,
          mode,
          provider_id: providerId,
          force,
          limit: 80,
        }),
      });
      const note = res.fallback_used ? ` (fallback: ${res.fallback_reason})` : '';
      const scopeTag = res.scope_kind ? `[${res.scope_kind}${res.scope_id ? `:${res.scope_id}` : ''}] ` : '';
      const msg = `${scopeTag}Built graph: ${res.processed} item(s), ${res.clusters_created || 0} cluster(s), ${res.edges_added} edge(s), skipped ${res.skipped} [${res.mode}${res.model ? ` · ${res.model}` : ''}]${note}.`;
      showBanner(msg);
      announceStatus(msg);
      await loadGraph();
    } catch (err) {
      showBanner(`Graph build failed: ${err.message}`, 'error');
      announceStatus(`Graph build failed: ${err.message}`);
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
      const msg = res.message || `DuckPGQ engine: ${res.engine}`;
      showBanner(msg);
      announceStatus(msg);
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
    const scope = buildScopePayload(
      ui.reportScope.scopeKind,
      ui.reportScope.scopeId,
      ui.reportScope.sourceFilter,
      ui.reportScope.project || activeProjectSlug(),
    );
    const match = ui.savedReports.find(
      (r) =>
        (!scope.project || r.project === scope.project) &&
        (r.scope_kind || (r.spec_id ? 'spec' : 'project')) === scope.scope_kind &&
        (r.plan_id || '') === scope.plan_id &&
        (r.spec_id || '') === scope.spec_id &&
        (r.mission_id || '') === scope.mission_id &&
        (r.scout_id || '') === scope.scout_id &&
        (r.source_filter || '') === scope.source_filter,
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

    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const genBtn = document.getElementById('kb-rep-generate-btn');
    const saveBtn = document.getElementById('kb-rep-save-btn');
    if (genBtn) {
      genBtn.disabled = true;
      genBtn.textContent = pl ? 'Generowanie…' : 'Generating…';
    }
    if (saveBtn) saveBtn.disabled = true;
    graphView.renderGraphHeader();

    const scopeSel = document.getElementById('kb-rep-scope');
    const targetSel = document.getElementById('kb-rep-target');
    const sourceSel = document.getElementById('kb-rep-source');
    const fromEl = document.getElementById('kb-rep-from');
    const langEl = document.getElementById('kb-rep-lang');
    const provEl = document.getElementById('kb-rep-provider');
    const llmEl = document.getElementById('kb-rep-llm');

    const scopeKind = normalizeScopeKind(scopeSel?.value ?? ui.reportScope.scopeKind);
    const scopeId = targetSel?.value ?? ui.reportScope.scopeId;
    const sourceFilter = scopeAllowsSourceFilter(scopeKind) ? (sourceSel?.value ?? ui.reportScope.sourceFilter) : '';

    ui.reportScope = {
      scopeKind,
      scopeId,
      sourceFilter,
      project: scopeKind === 'project' ? scopeId : ui.reportScope.project || activeProjectSlug(),
      fromRef: fromEl?.value.trim() || 'HEAD~5',
      language: langEl?.value || 'pl',
      providerId: provEl?.value ?? ui.reportScope.providerId,
      useLLM: llmEl ? Boolean(llmEl.checked) : ui.reportScope.useLLM,
    };

    const scopePayload = buildScopePayload(
      ui.reportScope.scopeKind,
      ui.reportScope.scopeId,
      ui.reportScope.sourceFilter,
      ui.reportScope.project,
    );

    reportView.renderReportLoading();

    try {
      const data = await apiFetch('/v1/knowledge/report', {
        method: 'POST',
        headers: JSON_HEADERS,
        timeoutMs: LLM_TIMEOUT_MS,
        body: JSON.stringify({
          ...scopePayload,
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
        genBtn.textContent = t.kbGenReport;
      }
      if (saveBtn) saveBtn.disabled = false;
      graphView.renderGraphHeader();
    }
  }

  function applyScopeToState(targetObj, { project = '', scopeKind = '', planId = '', specId = '', missionId = '', scoutId = '', sourceFilter = '' } = {}) {
    let kind = scopeKind ? normalizeScopeKind(scopeKind) : '';
    let id = '';
    if (!kind) {
      if (scoutId) kind = 'scout';
      else if (missionId) kind = 'mission';
      else if (specId) kind = 'spec';
      else if (planId) kind = 'plan';
      else kind = 'project';
    }

    if (kind === 'scout') id = scoutId || '';
    else if (kind === 'mission') id = missionId || '';
    else if (kind === 'spec') id = specId || '';
    else if (kind === 'plan') id = planId || '';
    else id = project || activeProjectSlug();

    targetObj.scopeKind = kind;
    targetObj.scopeId = id;
    targetObj.sourceFilter = scopeAllowsSourceFilter(kind) ? String(sourceFilter || '') : '';
    if (project) targetObj.project = project;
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

    for (const panel of getPanels()) {
      panel.addEventListener('beforematch', () => {
        activateTab(panel.dataset.kbPanel || 'graph');
      });
    }

    document.getElementById('kb-graph-scope')?.addEventListener('change', (e) => {
      ui.scopeKind = normalizeScopeKind(e.currentTarget.value);
      ui.scopeId = ui.scopeKind === 'project' ? activeProjectSlug() : '';
      if (!scopeAllowsSourceFilter(ui.scopeKind)) ui.sourceFilter = '';
      ui.clusterFilter = '';
      ui.selectedNodeId = '';
      syncGraphScopeControls();
      void loadGraph();
    });

    document.getElementById('kb-graph-target')?.addEventListener('change', (e) => {
      ui.scopeId = e.currentTarget.value;
      if (ui.scopeKind === 'project') ui.projectSlug = ui.scopeId;
      ui.clusterFilter = '';
      ui.selectedNodeId = '';
      void loadGraph();
    });

    document.getElementById('kb-graph-source')?.addEventListener('change', (e) => {
      ui.sourceFilter = e.currentTarget.value;
      ui.clusterFilter = '';
      ui.selectedNodeId = '';
      void loadGraph();
    });

    document.getElementById('kb-auto-enrich-toggle')?.addEventListener('change', (e) => {
      void setAutoEnrich(e.currentTarget.checked);
    });

    document.getElementById('kb-enrich-btn')?.addEventListener('click', () => {
      if (ui.activeTab === 'report') {
        void generateReport(false);
      } else {
        void runBatchEnrich();
      }
    });
    document.getElementById('kb-enrich-heuristic-btn')?.addEventListener('click', () => void runBatchEnrich('heuristic'));
    document.getElementById('kb-install-pgq-btn')?.addEventListener('click', () => void installDuckPGQ());
    document.getElementById('kb-sql-run-btn')?.addEventListener('click', () => void graphView.runSQLQuery());

    document.getElementById('kb-rep-scope')?.addEventListener('change', (e) => {
      ui.reportScope.scopeKind = normalizeScopeKind(e.currentTarget.value);
      ui.reportScope.scopeId = ui.reportScope.scopeKind === 'project' ? ui.reportScope.project || activeProjectSlug() : '';
      if (!scopeAllowsSourceFilter(ui.reportScope.scopeKind)) ui.reportScope.sourceFilter = '';
      reportView.syncReportSelectors();
      void ensureReportVisible();
    });

    document.getElementById('kb-rep-target')?.addEventListener('change', (e) => {
      ui.reportScope.scopeId = e.currentTarget.value;
      if (ui.reportScope.scopeKind === 'project') {
        ui.reportScope.project = ui.reportScope.scopeId;
      }
      void ensureReportVisible();
    });

    document.getElementById('kb-rep-source')?.addEventListener('change', (e) => {
      ui.reportScope.sourceFilter = e.currentTarget.value;
      void ensureReportVisible();
    });

    document.getElementById('kb-rep-generate-btn')?.addEventListener('click', () => void generateReport(false));
    document.getElementById('kb-rep-save-btn')?.addEventListener('click', () => void generateReport(true));

    if (typeof MutationObserver !== 'undefined' && document.documentElement) {
      const langObserver = new MutationObserver(() => {
        syncChromeI18n();
        if (ui.visible) {
          syncGraphScopeControls();
          if (ui.graphData) graphView.renderGraph();
          if (ui.activeTab === 'report') {
            reportView.syncReportSelectors();
            reportView.renderSavedReportsBar();
            if (!ui.generatingReport) reportView.renderReport();
          }
        }
      });
      langObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
    }
  }

  function setVisible(visible) {
    ui.visible = Boolean(visible);
    if (ui.visible) {
      syncChromeI18n();
      void loadProviders();
      syncGraphScopeControls();
      void loadGraph();
      if (ui.activeTab === 'report') {
        reportView.syncReportSelectors();
        void ensureReportVisible();
      }
    }
  }

  function openGraphFor(opts = {}) {
    applyScopeToState(ui, opts);
    if (opts.project) ui.projectSlug = opts.project;
    ui.clusterFilter = '';
    ui.selectedNodeId = '';
    activateTab('graph');
    syncGraphScopeControls();
    void loadGraph();
  }

  function openReportFor(opts = {}) {
    applyScopeToState(ui.reportScope, opts);
    if (opts.project) ui.reportScope.project = opts.project;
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
    isVisible: () => ui.visible,
    openGraphFor,
    openReportFor,
  };
}
