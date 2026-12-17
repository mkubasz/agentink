/* Scout Scholar Plan (read + edit) and Expedition Report (preview + edit + export) views. */

export const WP_STATUS_LABELS = {
  pending: 'Pending',
  active: 'In progress',
  done: 'Explored',
  blocked: 'Blocked',
};

export function wpPillClass(status) {
  switch (status) {
    case 'active':
      return 'pill-agent';
    case 'done':
      return 'pill-ok';
    case 'blocked':
      return 'pill-danger';
    default:
      return 'pill-muted';
  }
}

export function createScoutPlanReportViews(ctx) {
  const {
    scoutState,
    el,
    apiFetch,
    renderMarkdown,
    showBanner,
    getProjects,
    copyText,
    fmtTime,
    saveBoolPref,
    SCOUT_PLAN_COLLAPSED_KEY,
    SCOUT_REPORT_COLLAPSED_KEY,
    refreshData,
    render,
    openNewExpeditionDialog,
    handleWaypointStatus,
  } = ctx;

  function renderScholarPlan(exp) {
    const host = document.getElementById('scout-scholar-plan');
    if (!host) return;

    if (!exp) {
      host.replaceChildren(
        el('div', { class: 'empty-state' }, [
          el('p', { class: 'empty-title' }, 'Ready for deep research?'),
          el(
            'p',
            { class: 'mono-meta' },
            'Set a topic (e.g. “tokenizer from scratch”), equip the Scout with agent-browser and search tools, and the Scholar will chart a trail on the map.',
          ),
          el('button', { type: 'button', class: 'btn btn-primary', onClick: openNewExpeditionDialog }, '+ Plan first expedition'),
        ]),
      );
      return;
    }

    if (scoutState.editingPlan) {
      renderScholarPlanEditor(host, exp);
      return;
    }

    const waypoints = exp.waypoints || [];
    const doneCount = waypoints.filter((w) => w.status === 'done').length;
    const activeWp = waypoints.find((w) => w.status === 'active');
    const allStepsOpen = waypoints.length > 0 && waypoints.every((w) => scoutState.openWaypoints.has(w.id));

    const togglePlanBtn = el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        'aria-expanded': String(!scoutState.planCollapsed),
        onClick: () => {
          scoutState.planCollapsed = !scoutState.planCollapsed;
          saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, scoutState.planCollapsed);
          renderScholarPlan(exp);
        },
      },
      scoutState.planCollapsed ? 'Show plan' : 'Hide plan',
    );

    const toggleAllStepsBtn =
      !scoutState.planCollapsed && waypoints.length > 0
        ? el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              'aria-expanded': String(allStepsOpen),
              onClick: () => {
                if (allStepsOpen) {
                  scoutState.openWaypoints.clear();
                } else {
                  for (const wp of waypoints) {
                    scoutState.openWaypoints.add(wp.id);
                  }
                }
                renderScholarPlan(exp);
              },
            },
            allStepsOpen ? 'Collapse steps' : 'Expand steps',
          )
        : '';

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Scholar Plan (Supervisor)'),
        el('span', { class: 'pill pill-muted' }, `${doneCount}/${waypoints.length} waypoints`),
        activeWp ? el('span', { class: 'pill pill-agent' }, `Active: ${activeWp.title}`) : '',
      ]),
      el('div', { class: 'scout-wp-card-actions' }, [
        toggleAllStepsBtn,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              scoutState.planCollapsed = false;
              saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, false);
              scoutState.editingPlan = true;
              scoutState.planNoteDraft = exp.scholar_note || '';
              scoutState.planDraft = waypoints.map((w) => ({ ...w }));
              renderScholarPlan(exp);
            },
          },
          'Edit plan',
        ),
        togglePlanBtn,
      ]),
    ]);

    const objectiveBlock = exp.objective
      ? el('div', { class: 'scout-objective-box md-prose' }, [
          el('span', { class: 'scout-step-sublabel' }, 'Expedition objective'),
          ...renderMarkdown(exp.objective),
        ])
      : '';

    const brief = exp.scholar_note ? el('div', { class: 'scout-scholar-brief md-prose' }, renderMarkdown(exp.scholar_note)) : '';

    const list = el(
      'div',
      { class: 'scout-waypoint-list' },
      waypoints.map((wp, idx) => {
        const isSel = wp.id === scoutState.selectedWaypointId;
        const isOpen = scoutState.openWaypoints.has(wp.id);
        const detailsNode = el('details', { class: `scout-wp-details is-${wp.status} ${isSel ? 'is-selected' : ''}` }, [
          el('summary', { class: 'scout-wp-summary' }, [
            el('span', { class: 'scout-wp-summary-idx' }, `${idx + 1}.`),
            el('span', { class: 'scout-wp-summary-title' }, wp.title),
            el('span', { class: 'scout-wp-summary-meta' }, [
              el('span', { class: `pill ${wpPillClass(wp.status)}` }, WP_STATUS_LABELS[wp.status] || wp.status),
              el('code', { class: 'md-code' }, wp.id),
              wp.sources_count > 0 ? el('span', { class: 'mono-meta' }, `${wp.sources_count} sources`) : '',
              wp.note ? el('span', { class: 'pill pill-muted' }, 'note') : '',
            ]),
          ]),
          el('div', { class: 'scout-wp-body' }, [
            wp.goal
              ? el('div', { class: 'scout-wp-goal-md md-prose' }, [
                  el('span', { class: 'scout-step-sublabel' }, 'Waypoint goal'),
                  ...renderMarkdown(wp.goal),
                ])
              : '',
            wp.note
              ? el('div', { class: 'scout-wp-note-md md-prose' }, [
                  el('span', { class: 'scout-step-sublabel' }, 'Scout findings'),
                  ...renderMarkdown(wp.note),
                ])
              : el('p', { class: 'mono-meta' }, 'No notes for this waypoint yet.'),
            el('div', { class: 'scout-wp-body-foot' }, [
              wp.updated_at ? el('span', { class: 'mono-meta' }, `Updated: ${fmtTime(wp.updated_at)}`) : el('span', {}),
              el('div', { class: 'scout-wp-card-actions' }, [
                wp.status !== 'active'
                  ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void handleWaypointStatus(exp.id, wp.id, 'active') }, 'Start')
                  : '',
                wp.status !== 'done'
                  ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void handleWaypointStatus(exp.id, wp.id, 'done') }, 'Done')
                  : '',
                wp.status !== 'blocked'
                  ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void handleWaypointStatus(exp.id, wp.id, 'blocked') }, 'Blocked')
                  : '',
              ]),
            ]),
          ]),
        ]);
        detailsNode.open = isOpen;
        detailsNode.addEventListener('toggle', () => {
          if (detailsNode.open) {
            scoutState.openWaypoints.add(wp.id);
            scoutState.selectedWaypointId = wp.id;
          } else {
            scoutState.openWaypoints.delete(wp.id);
          }
          if (toggleAllStepsBtn) {
            const allNow = waypoints.every((w) => scoutState.openWaypoints.has(w.id));
            toggleAllStepsBtn.setAttribute('aria-expanded', String(allNow));
            toggleAllStepsBtn.textContent = allNow ? 'Collapse steps' : 'Expand steps';
          }
        });
        return detailsNode;
      }),
    );

    const bodyWrap = el('div', { class: 'scout-plan-body' }, [objectiveBlock, brief, list]);
    if (scoutState.planCollapsed) {
      bodyWrap.setAttribute('hidden', 'until-found');
    }
    bodyWrap.addEventListener('beforematch', () => {
      scoutState.planCollapsed = false;
      saveBoolPref(SCOUT_PLAN_COLLAPSED_KEY, false);
      renderScholarPlan(exp);
    });

    const collapsedHint = scoutState.planCollapsed
      ? el(
          'p',
          { class: 'mono-meta scout-collapsed-hint' },
          'Scholar plan is collapsed — click “Show plan” or select a waypoint on the map above to expand.',
        )
      : '';

    host.replaceChildren(head, collapsedHint, bodyWrap);
  }

  function renderScholarPlanEditor(host, exp) {
    const noteArea = el('textarea', {
      id: 'scout-edit-scholar-note',
      class: 'text-area',
      rows: '2',
      value: scoutState.planNoteDraft,
      onInput: (e) => {
        scoutState.planNoteDraft = e.target.value;
      },
    });
    noteArea.value = scoutState.planNoteDraft;

    const rows = scoutState.planDraft.map((wp, idx) => {
      const titleInput = el('input', {
        type: 'text',
        class: 'text-input',
        placeholder: 'Waypoint title',
        value: wp.title,
        onInput: (e) => {
          wp.title = e.target.value;
        },
      });
      const goalInput = el('input', {
        type: 'text',
        class: 'text-input',
        placeholder: 'Waypoint research goal',
        value: wp.goal || '',
        onInput: (e) => {
          wp.goal = e.target.value;
        },
      });

      return el('div', { class: 'scout-plan-edit-row' }, [
        el('span', { class: 'mono-meta' }, `${idx + 1}.`),
        titleInput,
        goalInput,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-label': `Remove waypoint ${idx + 1}`,
            onClick: () => {
              if (scoutState.planDraft.length <= 1) return;
              scoutState.planDraft.splice(idx, 1);
              renderScholarPlanEditor(host, exp);
            },
          },
          '✕',
        ),
      ]);
    });

    const form = el(
      'form',
      {
        class: 'scout-plan-editor',
        onSubmit: async (e) => {
          e.preventDefault();
          try {
            const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/plan`, {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                objective: exp.objective || '',
                scholar_note: scoutState.planNoteDraft,
                equipment_ids: exp.equipment_ids || [],
                waypoints: scoutState.planDraft,
              }),
            });
            scoutState.activeDetail = updated;
            scoutState.editingPlan = false;
            await refreshData();
            showBanner('Scholar plan updated.');
            render();
          } catch (err) {
            showBanner(`Failed to save plan: ${err.message}`, 'error');
          }
        },
      },
      [
        el('div', { class: 'scout-section-head' }, [
          el('h2', { class: 'section-heading' }, 'Edit Scholar Plan'),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                const n = scoutState.planDraft.length + 1;
                scoutState.planDraft.push({ id: `wp-${n}`, title: `Stage ${n}`, goal: '', status: 'pending' });
                renderScholarPlanEditor(host, exp);
              },
            },
            '+ Add waypoint',
          ),
        ]),
        el('label', { for: 'scout-edit-scholar-note', class: 'field-label' }, 'Scholar / Supervisor Guidance'),
        noteArea,
        el('div', { class: 'scout-plan-edit-list' }, rows),
        el('div', { class: 'scout-plan-edit-actions' }, [
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                scoutState.editingPlan = false;
                renderScholarPlan(exp);
              },
            },
            'Cancel',
          ),
          el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, 'Save plan'),
        ]),
      ],
    );

    host.replaceChildren(form);
  }

  function renderReportPanel(exp) {
    const host = document.getElementById('scout-report-panel');
    if (!host) return;

    if (!exp) {
      host.replaceChildren();
      return;
    }

    const projects = getProjects();
    const exportControls = [];
    if (exp.has_report && projects.length > 0) {
      const sel = el(
        'select',
        { id: 'scout-export-project', class: 'select-compact', 'aria-label': 'Target export project' },
        projects.map((p) => el('option', { value: p.slug, selected: p.slug === exp.project }, p.name || p.slug)),
      );
      exportControls.push(
        sel,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: async () => {
              try {
                const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/export`, {
                  method: 'POST',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({ project: sel.value }),
                });
                await refreshData();
                showBanner(`Report exported to ${res.project}/${res.path}`);
                render();
              } catch (err) {
                showBanner(`Export failed: ${err.message}`, 'error');
              }
            },
          },
          'Export to project',
        ),
      );
    }

    const head = el('div', { class: 'scout-section-head' }, [
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Expedition Report (Markdown)'),
        exp.has_report ? el('span', { class: 'pill pill-ok' }, 'Saved') : el('span', { class: 'pill pill-muted' }, 'Empty'),
        exp.exported_path ? el('span', { class: 'mono-meta' }, `Exported: ${exp.exported_path}`) : '',
      ]),
      el('div', { class: 'scout-report-actions' }, [
        ...exportControls,
        exp.report_markdown
          ? el(
              'button',
              { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void copyText(exp.report_markdown, 'Copied Markdown report.') },
              'Copy MD',
            )
          : '',
        exp.report_markdown && !scoutState.editingReport && !scoutState.reportCollapsed
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                'aria-pressed': String(scoutState.reportExpanded),
                onClick: () => {
                  scoutState.reportExpanded = !scoutState.reportExpanded;
                  renderReportPanel(exp);
                },
              },
              scoutState.reportExpanded ? 'Compact' : 'Full height',
            )
          : '',
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              scoutState.reportCollapsed = false;
              saveBoolPref(SCOUT_REPORT_COLLAPSED_KEY, false);
              scoutState.editingReport = !scoutState.editingReport;
              renderReportPanel(exp);
            },
          },
          scoutState.editingReport ? 'Preview' : exp.has_report ? 'Edit report' : 'Write / paste report',
        ),
        !scoutState.editingReport
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                'aria-expanded': String(!scoutState.reportCollapsed),
                onClick: () => {
                  scoutState.reportCollapsed = !scoutState.reportCollapsed;
                  saveBoolPref(SCOUT_REPORT_COLLAPSED_KEY, scoutState.reportCollapsed);
                  renderReportPanel(exp);
                },
              },
              scoutState.reportCollapsed ? 'Show report' : 'Hide report',
            )
          : '',
      ]),
    ]);

    if (scoutState.editingReport) {
      const textarea = el('textarea', {
        id: 'scout-report-input',
        class: 'text-area scout-report-editor',
        rows: '10',
        placeholder: '# Research Report\n\n## Summary\n...',
      });
      textarea.value = exp.report_markdown || '';
      const completeCb = el('input', { type: 'checkbox', id: 'scout-report-complete', checked: true });

      const form = el(
        'form',
        {
          class: 'scout-report-form',
          onSubmit: async (e) => {
            e.preventDefault();
            try {
              const updated = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(exp.id)}/report`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                  markdown: textarea.value,
                  complete: completeCb.checked,
                  summary: 'Saved from Scout panel',
                }),
              });
              scoutState.activeDetail = updated;
              scoutState.editingReport = false;
              await refreshData();
              showBanner('Expedition report saved.');
              render();
            } catch (err) {
              showBanner(`Failed to save report: ${err.message}`, 'error');
            }
          },
        },
        [
          el('label', { for: 'scout-report-input', class: 'sr-only' }, 'Markdown report content'),
          textarea,
          el('div', { class: 'scout-report-form-foot' }, [
            el('label', { class: 'checkbox-inline', for: 'scout-report-complete' }, [
              completeCb,
              el('span', {}, 'Mark expedition as completed'),
            ]),
            el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, 'Save report'),
          ]),
        ],
      );
      host.replaceChildren(head, form);
      return;
    }

    const body = exp.report_markdown
      ? el('div', { class: `scout-report-prose md-prose ${scoutState.reportExpanded ? 'is-expanded' : ''}` }, renderMarkdown(exp.report_markdown))
      : el(
          'p',
          { class: 'mono-meta' },
          `The report will appear here automatically once the Scout runs \`ink scout report ${exp.id} --file <report.md>\`, or you can paste it manually.`,
        );

    const wrap = el('div', { class: 'scout-report-body-wrap' }, [body]);
    if (scoutState.reportCollapsed) {
      wrap.setAttribute('hidden', 'until-found');
    }
    wrap.addEventListener('beforematch', () => {
      scoutState.reportCollapsed = false;
      saveBoolPref(SCOUT_REPORT_COLLAPSED_KEY, false);
      renderReportPanel(exp);
    });

    const collapsedHint = scoutState.reportCollapsed
      ? el('p', { class: 'mono-meta scout-collapsed-hint' }, 'Report is collapsed — click “Show report” to expand.')
      : '';

    host.replaceChildren(head, collapsedHint, wrap);
  }

  return {
    renderScholarPlan,
    renderReportPanel,
  };
}
