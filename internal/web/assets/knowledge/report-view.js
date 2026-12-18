/* Business & Architecture Report renderer (Tab 2): unified 5-level scope
   selector sync, saved reports bar, loading state, Markdown export, and report sections. */

import { copyWithFeedback } from '/assets/markdown.js';
import { renderMermaidCard } from '/assets/mermaid-svg.js';
import { panelText } from '/assets/steward/i18n.js';

function isPolishUI() {
  return document.documentElement?.lang === 'pl';
}

function savedReportLabel(rep) {
  const lang = rep.language?.toUpperCase() || 'PL';
  const src = rep.source_filter ? `·${rep.source_filter}` : '';
  if (rep.mission_id) return `mission:${rep.mission_id.slice(0, 8)} (${lang})`;
  if (rep.scout_id) return `scout:${rep.scout_id.slice(0, 8)} (${lang})`;
  if (rep.spec_id) return `${rep.spec_id}${src} (${lang})`;
  if (rep.plan_id) return `plan:${rep.plan_id}${src} (${lang})`;
  return `${rep.project || 'all'}${src} (${lang})`;
}

function decisionSourcePill(kind) {
  if (kind === 'spec_doc') return 'spec doc';
  if (kind === 'mission_log') return 'mission log';
  if (kind === 'scout_doc') return 'scout finding';
  return '';
}

export function createKnowledgeReportView(ctx) {
  const {
    ui,
    el,
    setChildren,
    activeProjectSlug,
    populateTargetSelect,
    scopeAllowsSourceFilter,
    generateReport,
    openQuestionDialog,
  } = ctx;

  function syncReportSelectors() {
    const scopeSel = document.getElementById('kb-rep-scope');
    const targetSel = document.getElementById('kb-rep-target');
    const targetLabel = document.getElementById('kb-rep-target-label');
    const sourceWrap = document.getElementById('kb-rep-source-wrap');
    const sourceSel = document.getElementById('kb-rep-source');
    const fromEl = document.getElementById('kb-rep-from');
    const langEl = document.getElementById('kb-rep-lang');
    const provEl = document.getElementById('kb-rep-provider');
    const llmEl = document.getElementById('kb-rep-llm');

    const proj = ui.reportScope.project || activeProjectSlug();
    ui.reportScope.project = proj;
    if (ui.reportScope.scopeKind === 'project' && !ui.reportScope.scopeId && proj) {
      ui.reportScope.scopeId = proj;
    }

    if (scopeSel) scopeSel.value = ui.reportScope.scopeKind;
    ui.reportScope.scopeId = populateTargetSelect(
      targetSel,
      targetLabel,
      ui.reportScope.scopeKind,
      ui.reportScope.scopeId,
      proj,
    );

    const allowSource = scopeAllowsSourceFilter(ui.reportScope.scopeKind);
    if (sourceWrap) sourceWrap.hidden = !allowSource;
    if (sourceSel) sourceSel.value = allowSource ? ui.reportScope.sourceFilter : '';

    if (fromEl) fromEl.value = ui.reportScope.fromRef;
    if (langEl) langEl.value = ui.reportScope.language;
    if (provEl) provEl.value = ui.reportScope.providerId;
    if (llmEl) llmEl.checked = ui.reportScope.useLLM;
  }

  function renderSavedReportsBar() {
    const bar = document.getElementById('kb-saved-reports');
    if (!bar) return;

    if (!ui.savedReports.length) {
      bar.hidden = true;
      setChildren(bar);
      return;
    }

    const pl = isPolishUI();
    bar.hidden = false;
    setChildren(
      bar,
      el('span', { class: 'mono-meta' }, pl ? 'Zapisane raporty:' : 'Saved reports:'),
      ...ui.savedReports.slice(0, 10).map((rep) => {
        const active = ui.reportData?.report_id && ui.reportData.report_id === rep.report_id;
        const label = savedReportLabel(rep);
        const author = rep.author_model ? ` · ${rep.author_model}` : '';
        return el(
          'button',
          {
            type: 'button',
            class: `kb-chip${active ? ' is-active' : ''}`,
            'aria-pressed': String(Boolean(active)),
            onClick: () => {
              ui.reportData = rep;
              ui.reportError = '';
              ui.reportScope.scopeKind = rep.scope_kind || (rep.spec_id ? 'spec' : 'project');
              ui.reportScope.scopeId =
                rep.scout_id || rep.mission_id || rep.spec_id || rep.plan_id || rep.project || '';
              ui.reportScope.sourceFilter = rep.source_filter || '';
              if (rep.project) ui.reportScope.project = rep.project;
              syncReportSelectors();
              renderSavedReportsBar();
              renderReport();
            },
          },
          `${label}${author}`,
        );
      }),
    );
  }

  function renderReportLoading() {
    const out = document.getElementById('kb-report-output');
    if (!out) return;
    const pl = isPolishUI();
    const scope = ui.reportScope.scopeId
      ? `${ui.reportScope.scopeKind} ${ui.reportScope.scopeId}`
      : ui.reportScope.project || 'workspace';
    setChildren(
      out,
      el(
        'section',
        { class: 'kb-report-card kb-report-loading' },
        el(
          'h2',
          { class: 'kb-report-title' },
          pl ? `Generowanie raportu biznesowego dla ${scope}…` : `Generating Business Report for ${scope}…`,
        ),
        el(
          'p',
          { class: 'mono-meta' },
          ui.reportScope.useLLM
            ? (pl
                ? `Najtańszy agent (${ui.reportScope.providerId || ui.cheapestHint}) syntetyzuje decyzje, klastry i zmiany architektury z gita.`
                : `Cheapest agent (${ui.reportScope.providerId || ui.cheapestHint}) is synthesizing scope decisions, clusters, and git architecture changes.`)
            : (pl
                ? 'Budowanie deterministycznego raportu biznesowo-architektonicznego z grafu DuckPGQ i historii git.'
                : 'Building deterministic Business & Architecture Report from DuckPGQ graph and git history.'),
        ),
      ),
    );
  }

  function downloadReportMarkdown() {
    const r = ui.reportData;
    if (!r?.markdown) return;
    const blob = new Blob([r.markdown], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    const suffix = r.scope_id && r.scope_id !== r.project ? `-${r.scope_id.toLowerCase().slice(0, 20)}` : '';
    a.download = `${r.project || 'agentink'}${suffix}-business-report.md`;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  function buildExecutiveCard(r, ch) {
    const pl = isPolishUI();
    const tip = el('span', { class: 'copy-tip', role: 'status' });
    const copyMdBtn = el(
      'button',
      { type: 'button', class: 'btn btn-quiet btn-xs', onClick: (e) => copyWithFeedback(e.currentTarget, r.markdown || '', tip) },
      pl ? 'Kopiuj Markdown' : 'Copy Markdown',
    );
    const dlBtn = el(
      'button',
      { type: 'button', class: 'btn btn-quiet btn-xs', onClick: downloadReportMarkdown },
      pl ? 'Pobierz .md' : 'Download .md',
    );

    const authorLabel =
      r.author_mode === 'llm'
        ? `Agent: ${r.author_provider || 'llm'}${r.author_model ? ` · ${r.author_model}` : ''}`
        : (pl ? 'Autor: deterministyczny (offline)' : 'Author: deterministic (offline)');

    return el(
      'section',
      { class: 'kb-report-card' },
      el(
        'div',
        { class: 'kb-report-card-head' },
        el(
          'div',
          {},
          el('h2', { class: 'kb-report-title' }, r.title),
          el('p', { class: 'mono-meta' }, `${r.scope_label} · engine: ${r.engine}`),
        ),
        el('div', { class: 'kb-report-export-actions' }, el('span', { class: 'copy-wrap' }, copyMdBtn, tip), dlBtn),
      ),
      el(
        'div',
        { class: 'kb-kpi-strip' },
        el('span', { class: `pill ${r.author_mode === 'llm' ? 'pill-ok' : 'pill-muted'}` }, authorLabel),
        r.scope_kind ? el('span', { class: 'pill pill-rec' }, `Scope: ${r.scope_kind}${r.scope_id ? `:${r.scope_id.slice(0, 12)}` : ''}`) : null,
        r.source_filter ? el('span', { class: 'pill pill-ok' }, `Source: ${r.source_filter}`) : null,
        el('span', { class: 'pill pill-agent' }, `${ch.commit_count || 0} commits`),
        el('span', { class: 'pill pill-ok' }, `+${ch.added_modules?.length || 0} new modules`),
        el('span', { class: 'pill pill-muted' }, `~${ch.modified_modules?.length || 0} modified modules`),
        (r.clusters || []).length > 0 ? el('span', { class: 'pill pill-agent' }, `${r.clusters.length} clusters`) : null,
        el('span', { class: 'pill pill-rec' }, `${(r.decision_groups || []).reduce((acc, g) => acc + g.count, 0)} business decisions`),
        (r.open_questions || []).length > 0
          ? el('span', { class: 'pill pill-warn' }, `${r.open_questions.length} open questions`)
          : el('span', { class: 'pill pill-ok' }, '0 open questions'),
      ),
      r.fallback_reason ? el('p', { class: 'mono-meta' }, `Cheapest LLM fallback note: ${r.fallback_reason}`) : null,
      el('p', { class: 'kb-exec-summary' }, r.executive_summary),
      r.key_highlights?.length
        ? el(
            'div',
            { class: 'kb-highlights-box' },
            el('h3', { class: 'kb-inspector-sub' }, r.language === 'en' ? 'Key Highlights' : 'Kluczowe wnioski'),
            el('ul', { class: 'kb-simple-list', role: 'list' }, ...r.key_highlights.map((h) => el('li', { class: 'kb-highlight-item' }, h))),
          )
        : null,
      r.clusters?.length
        ? el(
            'div',
            { class: 'kb-report-clusters' },
            el('h3', { class: 'kb-inspector-sub' }, r.language === 'en' ? 'Decision Clusters' : 'Klastry decyzji'),
            el(
              'div',
              { class: 'kb-cluster-grid' },
              ...r.clusters.map((cl) =>
                el(
                  'div',
                  { class: 'kb-cluster-card' },
                  el(
                    'div',
                    { class: 'kb-cluster-card-head' },
                    el('strong', {}, cl.label),
                    el('span', { class: 'pill pill-agent' }, `${cl.count}`),
                  ),
                  cl.summary ? el('p', { class: 'mono-meta' }, cl.summary) : null,
                ),
              ),
            ),
          )
        : null,
    );
  }

  function buildArchitectureSection(r, ch) {
    const en = r.language === 'en';
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, en ? 'Architecture (Mermaid) — Before vs After' : 'Architektura Mermaid — Co było vs Co jest'),
      el(
        'div',
        { class: 'kb-mermaid-compare' },
        renderMermaidCard({ el, title: `${en ? 'Before' : 'Co było'} (${ch.from_ref || 'base'})`, source: r.mermaid_before }),
        renderMermaidCard({ el, title: `${en ? 'After' : 'Co jest'} (${ch.to_ref || 'HEAD'})`, source: r.mermaid_after }),
      ),
      renderMermaidCard({
        el,
        title: en ? 'Architectural Change Delta (Before → After)' : 'Delta zmian architektonicznych (Before → After)',
        source: r.mermaid_delta,
      }),
    );
  }

  function buildChangesSection(r, ch) {
    const en = r.language === 'en';
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, en ? 'Project Changes' : 'Zmiany projektowe / Project Changes'),
      el(
        'div',
        { class: 'kb-changes-grid' },
        el(
          'div',
          {},
          el('h4', { class: 'kb-inspector-sub' }, `${en ? 'Commits' : 'Commity'} (${(ch.recent_commits || []).length})`),
          (ch.recent_commits || []).length
            ? el(
                'ul',
                { class: 'kb-simple-list', role: 'list' },
                ...ch.recent_commits.slice(0, 12).map((c) =>
                  el('li', { class: 'mono-meta' }, el('strong', {}, c.hash), ` (${c.date}) — ${c.subject}`),
                ),
              )
            : el('p', { class: 'mono-meta' }, en ? 'No git commits in this range.' : 'Brak commitów git w tym zakresie.'),
        ),
        el(
          'div',
          {},
          el('h4', { class: 'kb-inspector-sub' }, en ? 'Modules & ADRs' : 'Moduły i ADR'),
          ch.added_modules?.length ? el('p', { class: 'mono-meta' }, `${en ? 'Added' : 'Dodane'}: ${ch.added_modules.join(', ')}`) : null,
          ch.modified_modules?.length ? el('p', { class: 'mono-meta' }, `${en ? 'Modified' : 'Zmienione'}: ${ch.modified_modules.join(', ')}`) : null,
          ch.added_adrs?.length ? el('p', { class: 'mono-meta' }, `${en ? 'New ADRs' : 'Nowe ADR'}: ${ch.added_adrs.join(', ')}`) : null,
          (ch.specs || []).length
            ? el(
                'ul',
                { class: 'kb-simple-list', role: 'list' },
                ...ch.specs.slice(0, 8).map((s) =>
                  el('li', { class: 'mono-meta' }, el('strong', {}, s.spec_id), ` · ${s.title} (${s.column}, ${s.tasks_done}/${s.tasks_total})`),
                ),
              )
            : null,
        ),
      ),
    );
  }

  function buildDecisionsSection(r) {
    const en = r.language === 'en';
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, en ? 'Business Decisions & Knowledge Graph' : 'Podjęte decyzje biznesowe i graf wiedzy'),
      renderMermaidCard({ el, title: en ? 'Business Decision Graph (DuckPGQ)' : 'Graf decyzji biznesowych (DuckPGQ)', source: r.mermaid_graph }),
      (r.decision_groups || []).length
        ? el(
            'div',
            { class: 'kb-decision-groups' },
            ...r.decision_groups.map((g) =>
              el(
                'div',
                { class: 'kb-decision-group' },
                el('h4', { class: 'kb-group-heading' }, `domain:${g.domain} (${g.count})`),
                el(
                  'ul',
                  { class: 'kb-decision-list', role: 'list' },
                  ...g.decisions.map((d) => {
                    const srcPill = decisionSourcePill(d.source_kind);
                    return el(
                      'li',
                      { class: 'kb-decision-row' },
                      el(
                        'div',
                        { class: 'kb-decision-row-top' },
                        d.cluster_label ? el('span', { class: 'pill pill-agent' }, d.cluster_label) : null,
                        el('span', { class: `pill ${d.impact === 'strategic' ? 'pill-rec' : 'pill-muted'}` }, d.impact),
                        el('span', { class: 'pill pill-muted' }, d.decision_kind),
                        d.choice ? el('span', { class: 'pill pill-ok' }, d.choice) : null,
                        !srcPill
                          ? el(
                              'button',
                              { type: 'button', class: 'btn btn-quiet btn-xs kb-decision-open-btn', onClick: () => void openQuestionDialog(d.question_id) },
                              en ? 'Inspect' : 'Podgląd',
                            )
                          : el('span', { class: 'pill pill-muted kb-decision-open-btn' }, srcPill),
                      ),
                      el('div', { class: 'kb-decision-title' }, d.title),
                      el('div', { class: 'kb-decision-answer' }, d.choice_label || d.owner_note || d.business_summary || ''),
                      d.group_tags?.length
                        ? el('div', { class: 'kb-tag-row' }, ...d.group_tags.map((t) => el('span', { class: 'pill pill-muted' }, t)))
                        : null,
                    );
                  }),
                ),
              ),
            ),
          )
        : el('p', { class: 'mono-meta' }, en ? 'No confirmed decisions in this scope.' : 'Brak potwierdzonych decyzji w tym zakresie.'),
    );
  }

  function buildOpenQuestionsSection(r) {
    const en = r.language === 'en';
    const openQs = r.open_questions || [];
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, en ? `Open Questions (${openQs.length})` : `Otwarte pytania do domknięcia (${openQs.length})`),
      openQs.length
        ? el(
            'ul',
            { class: 'resume-q-list', role: 'list' },
            ...openQs.map((q) =>
              el(
                'li',
                { class: 'resume-q-item is-pending' },
                el(
                  'button',
                  { type: 'button', class: 'resume-q-btn', onClick: () => void openQuestionDialog(q.question_id) },
                  el(
                    'div',
                    { class: 'resume-q-top' },
                    el('span', { class: `pill ${q.critical ? 'pill-danger' : 'pill-warn'}` }, q.critical ? 'Critical' : 'Open'),
                    el('span', { class: 'mono-meta' }, q.question_id),
                  ),
                  el('div', { class: 'resume-q-title' }, q.title),
                ),
              ),
            ),
          )
        : el(
            'p',
            { class: 'mono-meta' },
            en ? 'All questions in this scope have been resolved.' : 'Wszystkie pytania w tym zakresie zostały rozstrzygnięte.',
          ),
    );
  }

  function renderReport() {
    const out = document.getElementById('kb-report-output');
    if (!out) return;
    const pl = isPolishUI();
    const t = panelText(pl ? 'pl' : 'en');

    if (ui.reportError && !ui.reportData) {
      setChildren(
        out,
        el(
          'section',
          { class: 'kb-report-card' },
          el(
            'div',
            { class: 'form-error', role: 'alert' },
            pl ? `Nie udało się wygenerować raportu biznesowego: ${ui.reportError}` : `Could not generate Business Report: ${ui.reportError}`,
          ),
          el(
            'div',
            { class: 'kb-inspector-actions' },
            el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void generateReport(false) }, pl ? 'Ponów' : 'Retry'),
          ),
        ),
      );
      return;
    }

    const r = ui.reportData;
    if (!r) {
      setChildren(
        out,
        el(
          'p',
          { class: 'mono-meta' },
          pl
            ? `Kliknij „${t.kbGenReport}”, aby zbudować raport biznesowo-architektoniczny.`
            : `Click "${t.kbGenReport}" to build a Business & Architecture Report.`,
        ),
      );
      return;
    }

    const ch = r.changes || {};
    const rawMd = el(
      'details',
      { class: 'mermaid-source-details kb-raw-md' },
      el('summary', {}, pl ? 'Pełny raport Markdown' : 'Full Markdown Report'),
      el('pre', { class: 'timeline-pre' }, el('code', {}, r.markdown || '')),
    );

    setChildren(
      out,
      buildExecutiveCard(r, ch),
      buildArchitectureSection(r, ch),
      buildChangesSection(r, ch),
      buildDecisionsSection(r),
      buildOpenQuestionsSection(r),
      rawMd,
    );
  }

  return {
    syncReportSelectors,
    renderSavedReportsBar,
    renderReportLoading,
    renderReport,
  };
}
