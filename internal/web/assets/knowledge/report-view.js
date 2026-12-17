/* Business & Architecture Report renderer (Tab 2): selector sync,
   saved reports bar, loading state, Markdown export, and report sections. */

import { copyWithFeedback } from '/assets/markdown.js';
import { renderMermaidCard } from '/assets/mermaid-svg.js';

export function createKnowledgeReportView(ctx) {
  const {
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
  } = ctx;

  function syncReportSelectors() {
    ensureDefaultSpecSelected();

    const projSel = document.getElementById('kb-rep-project');
    const misSel = document.getElementById('kb-rep-mission');
    const specSel = document.getElementById('kb-rep-spec');
    const fromEl = document.getElementById('kb-rep-from');
    const langEl = document.getElementById('kb-rep-lang');
    const provEl = document.getElementById('kb-rep-provider');
    const llmEl = document.getElementById('kb-rep-llm');

    const projects = getProjects() || [];
    const activeProj = ui.reportScope.project || getProjectFilter() || projects[0]?.slug || '';
    ui.reportScope.project = activeProj;

    if (projSel) {
      setChildren(
        projSel,
        el('option', { value: '' }, 'All / Auto'),
        ...projects.map((p) => el('option', { value: p.slug }, p.name || p.slug)),
      );
      projSel.value = activeProj;
    }

    if (misSel) {
      const missions = (getMissions() || []).filter((m) => !activeProj || m.project === activeProj);
      setChildren(
        misSel,
        el('option', { value: '' }, 'All missions'),
        ...missions.slice(0, 30).map((m) =>
          el('option', { value: m.mission_id }, `${m.mission_id.slice(0, 10)}… · ${clipLabel(m.prompt || m.spec_id || m.status, 42)}`),
        ),
      );
      misSel.value = ui.reportScope.missionId;
    }

    if (specSel) {
      const specs = specsForProject(activeProj);
      setChildren(
        specSel,
        el('option', { value: '' }, 'All specs'),
        ...specs.map((s) => el('option', { value: s.id }, `${s.id} · ${clipLabel(s.title, 38)}`)),
      );
      specSel.value = ui.reportScope.specId;
    }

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

    bar.hidden = false;
    setChildren(
      bar,
      el('span', { class: 'mono-meta' }, 'Saved reports:'),
      ...ui.savedReports.slice(0, 10).map((rep) => {
        const active = ui.reportData?.report_id && ui.reportData.report_id === rep.report_id;
        const label = rep.spec_id
          ? `${rep.spec_id} (${rep.language?.toUpperCase() || 'PL'})`
          : `${rep.project || 'all'} (${rep.language?.toUpperCase() || 'PL'})`;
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
              if (rep.spec_id) {
                ui.reportScope.specId = rep.spec_id;
                ui.specId = rep.spec_id;
                syncReportSelectors();
                syncGraphSpecSelector();
              }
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
    const scope = ui.reportScope.specId ? `spec ${ui.reportScope.specId}` : ui.reportScope.project || 'workspace';
    setChildren(
      out,
      el(
        'section',
        { class: 'kb-report-card kb-report-loading' },
        el('h2', { class: 'kb-report-title' }, `Generating Business Report for ${scope}…`),
        el(
          'p',
          { class: 'mono-meta' },
          ui.reportScope.useLLM
            ? `Cheapest agent (${ui.reportScope.providerId || ui.cheapestHint}) is synthesizing spec decisions, clusters, and git architecture changes.`
            : 'Building deterministic Business & Architecture Report from DuckPGQ graph and git history.',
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
    const suffix = r.spec_id ? `-${r.spec_id.toLowerCase()}` : '';
    a.download = `${r.project || 'agentink'}${suffix}-business-report.md`;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  function buildExecutiveCard(r, ch) {
    const tip = el('span', { class: 'copy-tip', role: 'status' });
    const copyMdBtn = el(
      'button',
      { type: 'button', class: 'btn btn-quiet btn-xs', onClick: (e) => copyWithFeedback(e.currentTarget, r.markdown || '', tip) },
      'Copy Markdown',
    );
    const dlBtn = el(
      'button',
      { type: 'button', class: 'btn btn-quiet btn-xs', onClick: downloadReportMarkdown },
      'Download .md',
    );

    const authorLabel =
      r.author_mode === 'llm'
        ? `Agent: ${r.author_provider || 'llm'}${r.author_model ? ` · ${r.author_model}` : ''}`
        : 'Author: deterministic (offline)';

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
        r.spec_id ? el('span', { class: 'pill pill-rec' }, `Spec: ${r.spec_id}`) : null,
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
            el('h3', { class: 'kb-inspector-sub' }, r.language === 'en' ? 'Per-Spec Decision Clusters' : 'Klastry decyzji (per spec)'),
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
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, 'Architektura Mermaid — Co było vs Co jest'),
      el(
        'div',
        { class: 'kb-mermaid-compare' },
        renderMermaidCard({ el, title: `Co było (${ch.from_ref || 'base'})`, source: r.mermaid_before }),
        renderMermaidCard({ el, title: `Co jest (${ch.to_ref || 'HEAD'})`, source: r.mermaid_after }),
      ),
      renderMermaidCard({ el, title: 'Delta zmian architektonicznych (Before → After)', source: r.mermaid_delta }),
    );
  }

  function buildChangesSection(ch) {
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, 'Zmiany projektowe / Project Changes'),
      el(
        'div',
        { class: 'kb-changes-grid' },
        el(
          'div',
          {},
          el('h4', { class: 'kb-inspector-sub' }, `Commity (${(ch.recent_commits || []).length})`),
          (ch.recent_commits || []).length
            ? el(
                'ul',
                { class: 'kb-simple-list', role: 'list' },
                ...ch.recent_commits.slice(0, 12).map((c) =>
                  el('li', { class: 'mono-meta' }, el('strong', {}, c.hash), ` (${c.date}) — ${c.subject}`),
                ),
              )
            : el('p', { class: 'mono-meta' }, 'No git commits in this range.'),
        ),
        el(
          'div',
          {},
          el('h4', { class: 'kb-inspector-sub' }, 'Moduły i ADR'),
          ch.added_modules?.length ? el('p', { class: 'mono-meta' }, `Dodane: ${ch.added_modules.join(', ')}`) : null,
          ch.modified_modules?.length ? el('p', { class: 'mono-meta' }, `Zmienione: ${ch.modified_modules.join(', ')}`) : null,
          ch.added_adrs?.length ? el('p', { class: 'mono-meta' }, `Nowe ADR: ${ch.added_adrs.join(', ')}`) : null,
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
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, 'Podjęte decyzje biznesowe i graf wiedzy'),
      renderMermaidCard({ el, title: 'Graf decyzji biznesowych (DuckPGQ)', source: r.mermaid_graph }),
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
                  ...g.decisions.map((d) =>
                    el(
                      'li',
                      { class: 'kb-decision-row' },
                      el(
                        'div',
                        { class: 'kb-decision-row-top' },
                        d.cluster_label ? el('span', { class: 'pill pill-agent' }, d.cluster_label) : null,
                        el('span', { class: `pill ${d.impact === 'strategic' ? 'pill-rec' : 'pill-muted'}` }, d.impact),
                        el('span', { class: 'pill pill-muted' }, d.decision_kind),
                        d.choice ? el('span', { class: 'pill pill-ok' }, d.choice) : null,
                        d.source_kind !== 'spec_doc'
                          ? el(
                              'button',
                              { type: 'button', class: 'btn btn-quiet btn-xs kb-decision-open-btn', onClick: () => void openQuestionDialog(d.question_id) },
                              'Inspect',
                            )
                          : el('span', { class: 'pill pill-muted kb-decision-open-btn' }, 'spec doc'),
                      ),
                      el('div', { class: 'kb-decision-title' }, d.title),
                      el('div', { class: 'kb-decision-answer' }, d.choice_label || d.owner_note || d.business_summary || ''),
                      d.group_tags?.length
                        ? el('div', { class: 'kb-tag-row' }, ...d.group_tags.map((t) => el('span', { class: 'pill pill-muted' }, t)))
                        : null,
                    ),
                  ),
                ),
              ),
            ),
          )
        : el('p', { class: 'mono-meta' }, 'Brak potwierdzonych decyzji w tym zakresie.'),
    );
  }

  function buildOpenQuestionsSection(r) {
    const openQs = r.open_questions || [];
    return el(
      'section',
      { class: 'kb-report-card' },
      el('h3', { class: 'section-heading' }, `Otwarte pytania do domknięcia (${openQs.length})`),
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
        : el('p', { class: 'mono-meta' }, 'Wszystkie pytania w tym zakresie zostały rozstrzygnięte.'),
    );
  }

  function renderReport() {
    const out = document.getElementById('kb-report-output');
    if (!out) return;

    if (ui.reportError && !ui.reportData) {
      setChildren(
        out,
        el(
          'section',
          { class: 'kb-report-card' },
          el('div', { class: 'form-error', role: 'alert' }, `Could not generate Business Report: ${ui.reportError}`),
          el(
            'div',
            { class: 'kb-inspector-actions' },
            el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void generateReport(false) }, 'Retry'),
          ),
        ),
      );
      return;
    }

    const r = ui.reportData;
    if (!r) {
      setChildren(out, el('p', { class: 'mono-meta' }, 'Click "Generate Report" to build a Business & Architecture Report.'));
      return;
    }

    const ch = r.changes || {};
    const rawMd = el(
      'details',
      { class: 'mermaid-source-details kb-raw-md' },
      el('summary', {}, 'Full Markdown Report'),
      el('pre', { class: 'timeline-pre' }, el('code', {}, r.markdown || '')),
    );

    setChildren(
      out,
      buildExecutiveCard(r, ch),
      buildArchitectureSection(r, ch),
      buildChangesSection(ch),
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
