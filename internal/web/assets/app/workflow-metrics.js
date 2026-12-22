/* Pure workflow definitions, stage matching, village building metrics,
   and URL hash routing helpers (zero DOM dependencies — unit-tested in Node). */

/* Workflow-agnostic stage definition (defaults to 7-stage spec-flow over /v1/specs). */
export const DEFAULT_WORKFLOW = {
  id: 'spec-flow',
  label: 'Spec Flow',
  stages: [
    { id: 'Backlog', label: 'Backlog', allowedStatuses: ['todo'], defaultStatus: 'todo' },
    { id: 'Analyst', label: 'Analyst', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Researcher', label: 'Researcher', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Architect', label: 'Architect', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Developer', label: 'Developer', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'QA', label: 'QA', allowedStatuses: ['doing', 'blocked'], defaultStatus: 'doing' },
    { id: 'Done', label: 'Done', allowedStatuses: ['done'], defaultStatus: 'done' },
  ],
  otherStage: {
    id: 'Other',
    label: 'Other',
    allowedStatuses: ['todo', 'doing', 'blocked', 'done'],
    defaultStatus: 'doing',
    synthetic: true,
  },
};

/* POSIX single-quote escaping: safe for apostrophes, newlines, $, backticks, spaces. */
export function shellQuote(value) {
  return `'${String(value ?? '').replaceAll("'", "'\\''")}'`;
}

export function normalizeTags(raw) {
  return String(raw ?? '')
    .split(/[\s,]+/)
    .map((t) => t.trim())
    .filter(Boolean)
    .map((t) => (t.startsWith('#') ? t : `#${t}`));
}

export function visibleSpecTags(tags) {
  return (tags ?? []).filter(
    (t) =>
      t &&
      !t.startsWith('spec/') &&
      !t.startsWith('step/') &&
      !t.startsWith('status/') &&
      !t.startsWith('branch/'),
  );
}

export function groupItems(items, keyFn) {
  if (typeof Object.groupBy === 'function') {
    return Object.groupBy(items, keyFn);
  }
  const acc = Object.create(null);
  for (const item of items) {
    const k = String(keyFn(item));
    (acc[k] ??= []).push(item);
  }
  return acc;
}

export function normalizeWorkflowDef(pw) {
  const def = pw?.definition;
  if (!def || !Array.isArray(def.stages) || def.stages.length === 0) {
    return { ...DEFAULT_WORKFLOW, error: pw?.error || '' };
  }
  return {
    id: def.id || 'spec-flow',
    label: def.label || def.id || 'Workflow',
    stages: def.stages.map((st) => ({
      id: st.id,
      label: st.label || st.id,
      allowedStatuses: Array.isArray(st.allowed_statuses) && st.allowed_statuses.length ? st.allowed_statuses : ['doing'],
      defaultStatus: st.default_status || (st.allowed_statuses?.[0] ?? 'doing'),
      terminal: Boolean(st.terminal),
      role: st.role || '',
    })),
    transitions: Array.isArray(def.transitions) ? def.transitions : [],
    otherStage: DEFAULT_WORKFLOW.otherStage,
    error: pw?.error || '',
  };
}

export function findWorkflowStage(workflow, colOrStep) {
  const target = String(colOrStep ?? '').trim().toLowerCase();
  if (!target) return null;
  return workflow.stages.find((s) => s.id.toLowerCase() === target || s.label.toLowerCase() === target) || null;
}

export function isSpecTerminalForWorkflow(sp, workflow) {
  const st = findWorkflowStage(workflow, sp.column) || findWorkflowStage(workflow, sp.step);
  if (st) return Boolean(st.terminal);
  return sp.status === 'done' || sp.column === 'Done';
}

export function workflowStagesForSpecs(workflow, specs) {
  const hasUnknown = (specs ?? []).some((sp) => !findWorkflowStage(workflow, sp.column || 'Backlog'));
  return hasUnknown ? [...workflow.stages, workflow.otherStage] : [...workflow.stages];
}

export function stageAllowedStatuses(workflow, stageId) {
  const stage = findWorkflowStage(workflow, stageId);
  return stage ? stage.allowedStatuses : workflow.otherStage.allowedStatuses;
}

export function isActiveMission(m) {
  return Boolean(m && (m.status === 'queued' || m.status === 'launching' || m.status === 'running'));
}

export function computeProjectTaskTotals(slug, worldSpecs, worldPendingInbox) {
  const activeSpecs = (worldSpecs ?? []).filter((s) => s.project === slug && !s.archived);
  const archivedCount = (worldSpecs ?? []).filter((s) => s.project === slug && s.archived).length;
  let done = 0;
  let total = 0;
  let blocked = 0;

  for (const sp of activeSpecs) {
    done += Number(sp.tasks_done ?? 0);
    total += Number(sp.tasks_total ?? 0);
    if (sp.status === 'blocked') blocked += 1;
  }

  const remaining = Math.max(0, total - done);
  const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
  const openQs = (worldPendingInbox ?? []).filter((q) => q.project === slug);
  const critical = openQs.filter((q) => q.critical).length;

  return {
    done,
    total,
    remaining,
    pct,
    activeCount: activeSpecs.length,
    archivedCount,
    blocked,
    openQCount: openQs.length,
    critical,
  };
}

export function matchStageBuildingSpecsForWorkflow(wf, bp, bld, activeProjSpecs) {
  const bound = (bld.boundStages ?? []).map((s) => s.toLowerCase());
  if (bound.length > 0) {
    return activeProjSpecs.filter(
      (s) => bound.includes((s.column || '').toLowerCase()) || bound.includes((s.step || '').toLowerCase()),
    );
  }

  if (wf.id && wf.id !== 'spec-flow') {
    const roles = new Set((bp.stageRoles ?? []).map((r) => r.toLowerCase()));
    if (bld.stageRole) roles.add(bld.stageRole.toLowerCase());
    if (roles.size > 0) {
      const stageIds = new Set(
        wf.stages.filter((st) => st.role && roles.has(st.role.toLowerCase())).map((st) => st.id.toLowerCase()),
      );
      const stageLabels = new Set(
        wf.stages.filter((st) => st.role && roles.has(st.role.toLowerCase())).map((st) => st.label.toLowerCase()),
      );
      return activeProjSpecs.filter(
        (s) => stageIds.has((s.step || '').toLowerCase()) || stageLabels.has((s.column || '').toLowerCase()),
      );
    }
  }

  return activeProjSpecs.filter((s) => bp.stages.includes(s.column));
}

export function computeBuildingStageKeys(wf, bp, bld) {
  const keys = new Set();
  if (bld.boundStages?.length > 0) {
    for (const st of bld.boundStages) keys.add(st.toLowerCase());
    return keys;
  }
  for (const st of bp.stages ?? []) keys.add(st.toLowerCase());
  const roles = new Set((bp.stageRoles ?? []).map((r) => r.toLowerCase()));
  if (bld.stageRole) roles.add(bld.stageRole.toLowerCase());
  if (roles.size > 0) {
    for (const st of wf.stages) {
      if (st.role && roles.has(st.role.toLowerCase())) {
        keys.add(st.id.toLowerCase());
        keys.add(st.label.toLowerCase());
      }
    }
  }
  return keys;
}

export function computeBuildingMetrics({ project, bld, bp, workflow, worldSpecs, worldPendingInbox, projMissions }) {
  const allProjSpecs = (worldSpecs ?? []).filter((s) => s.project === project.slug);
  const activeProjSpecs = allProjSpecs.filter((s) => !s.archived);
  const openQs = (worldPendingInbox ?? []).filter((q) => q.project === project.slug);
  const activeProjMissions = (projMissions ?? []).filter(isActiveMission);

  if (bp.kind === 'garrison') {
    return {
      kind: 'garrison',
      count: activeProjMissions.length,
      done: 0,
      total: 0,
      remaining: 0,
      pct: 0,
      working: activeProjMissions.length > 0,
      blocked: false,
      queued: false,
      specs: [],
      questions: [],
      missions: projMissions ?? [],
      activeMissions: activeProjMissions,
      badgeText: activeProjMissions.length > 0 ? `${activeProjMissions.length} live` : 'Ready',
    };
  }

  if (bp.kind === 'inbox') {
    const critical = openQs.some((q) => q.critical);
    return {
      kind: 'inbox',
      count: openQs.length,
      done: 0,
      total: openQs.length,
      remaining: openQs.length,
      pct: openQs.length === 0 ? 100 : 25,
      working: openQs.length > 0,
      blocked: critical,
      queued: false,
      specs: [],
      questions: openQs,
      missions: [],
      activeMissions: [],
      badgeText: openQs.length > 0 ? `${openQs.length} Q` : 'clear',
    };
  }

  let matchedSpecs = [];
  if (bp.kind === 'archive') {
    matchedSpecs = allProjSpecs.filter((s) => isSpecTerminalForWorkflow(s, workflow) || Boolean(s.archived));
  } else if (bp.kind === 'area') {
    const needle = (bld.filterArea || '').trim().replace(/^#/, '').toLowerCase();
    matchedSpecs = needle
      ? activeProjSpecs.filter(
          (s) =>
            (s.area || '').toLowerCase() === needle ||
            visibleSpecTags(s.tags).some((t) => t.toLowerCase() === needle),
        )
      : activeProjSpecs.filter((s) => !isSpecTerminalForWorkflow(s, workflow));
  } else {
    matchedSpecs = matchStageBuildingSpecsForWorkflow(workflow, bp, bld, activeProjSpecs);
  }

  let done = 0;
  let total = 0;
  for (const sp of matchedSpecs) {
    done += Number(sp.tasks_done ?? 0);
    total += Number(sp.tasks_total ?? 0);
  }

  const remaining = Math.max(0, total - done);
  const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
  const specIds = new Set(matchedSpecs.map((s) => s.id));
  const stageKeys = computeBuildingStageKeys(workflow, bp, bld);
  const stageActiveMissions = activeProjMissions.filter(
    (m) => (m.spec_id && specIds.has(m.spec_id)) || (m.stage && stageKeys.has(m.stage.toLowerCase())),
  );
  const hasCriticalQ = openQs.some((q) => q.critical && q.spec_id && specIds.has(q.spec_id));
  const blocked = matchedSpecs.some((s) => s.status === 'blocked') || hasCriticalQ;
  const working = matchedSpecs.some((s) => s.status === 'doing') || stageActiveMissions.length > 0;
  const queued = matchedSpecs.length > 0 && matchedSpecs.every((s) => s.status === 'todo');

  let badgeText = 'idle';
  if (total > 0) badgeText = `${done}/${total}`;
  else if (matchedSpecs.length > 0) badgeText = `${matchedSpecs.length} spec${matchedSpecs.length === 1 ? '' : 's'}`;

  return {
    kind: 'specs',
    count: matchedSpecs.length,
    done,
    total,
    remaining,
    pct,
    working,
    blocked,
    queued,
    specs: matchedSpecs,
    questions: [],
    missions: stageActiveMissions,
    activeMissions: stageActiveMissions,
    badgeText,
  };
}

export function hashToView(hash) {
  const clean = String(hash ?? '').replace(/^#/, '').trim().toLowerCase();
  if (clean === 'settings' || clean.startsWith('settings/')) return 'settings';
  switch (clean) {
    case 'world':
      return 'world';
    case 'campaigns':
      return 'campaigns';
    case 'village':
      return 'village';
    case 'board':
    case 'kanban':
      return 'kanban';
    case 'missions':
      return 'missions';
    case 'inbox':
      return 'inbox';
    case 'plans':
      return 'plans';
    case 'scout':
      return 'scout';
    case 'orders':
      return 'orders';
    case 'knowledge':
      return 'knowledge';
    case 'zen':
      return 'zen';
    default:
      return null;
  }
}

export function viewToHash(view) {
  return view === 'kanban' ? '#board' : `#${view}`;
}
