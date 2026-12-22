/* AgentInk — Full Estate API Tool Definitions & Context Snapshot Builder
 * for Estate Steward.
 * Read tools run automatically; write tools are gated by StewardPermissions.
 */

const MAX_RESULT_CHARS = 12000;

export const SPOTLIGHT_TARGET_TYPES = Object.freeze([
  'building',
  'spec',
  'mission',
  'question',
  'decision',
  'plan',
  'order',
  'view',
]);

export const PANEL_VIEWS = Object.freeze([
  'world',
  'village',
  'kanban',
  'missions',
  'inbox',
  'plans',
  'orders',
  'scout',
  'knowledge',
]);

export const STEWARD_BASE_SYSTEM_PROMPT = [
  'You are Estate Steward, the built-in AI assistant inside AgentInk.',
  'AgentInk manages repositories as forest villages, spec-flow Quest Board cards, Inbox owner questions, Base Plans, live Agent Missions, Prompt Orders, and Scout Research Expeditions.',
  'Be concise, grounded in real tool output, and never invent IDs, statuses, or file contents.',
  'Use read tools freely to inspect projects, specs, inbox, missions, plans, or files before answering.',
  'Use spotlight_in_panel to visually reveal, scroll to, and pulse a specific building, spec card, mission, question/decision, plan, order, or panel view for the owner.',
  'For questions about past owner decisions, recurring themes, decision frequency, or searching decision history (e.g. "Which decisions do I make most often?"), use analyze_decisions first (DuckDB text analytics: BM25/lexical search, top areas/tags/terms/bigrams, Jaccard recurring clusters), and optionally query_decisions_sql for custom read-only DuckDB SQL over questions/specs/plans/missions/events.',
  'Before mutating state (moving specs, answering/withdrawing questions, launching or stopping missions/scouts), call the matching write tool — the UI automatically asks the owner for confirmation when in Ask mode.',
  'Never attempt to confirm a critical:true question on the owner behalf; instead navigate the owner to the Inbox so they can stamp it explicitly.',
].join('\n');

export function buildStewardSystemPrompt(language = 'en') {
  const langLine = language === 'pl'
    ? 'Preferred language: Polish (Polski). Reply in Polish by default, unless the owner writes to you in another language.'
    : 'Preferred language: English. Reply in English by default, unless the owner writes to you in another language.';
  return `${STEWARD_BASE_SYSTEM_PROMPT}\n${langLine}`;
}

const WRITE_TOOL_NAMES = new Set([
  'refresh_workspace',
  'move_spec',
  'log_spec',
  'set_spec_level',
  'answer_question',
  'withdraw_question',
  'dispatch_mission',
  'send_mission_input',
  'focus_mission',
  'stop_mission',
  'create_scout_expedition',
  'launch_scout_expedition',
  'stop_scout_expedition',
  'enrich_decision_graph',
]);

export function isStewardWriteTool(name) {
  return WRITE_TOOL_NAMES.has(name);
}

export function describeStewardTool(name, args = {}) {
  switch (name) {
    case 'get_hub_status': return 'Check hub status';
    case 'list_projects': return 'List registered projects';
    case 'get_village': return `Inspect village "${args.project || ''}"`;
    case 'list_workflows': return 'List project workflows';
    case 'list_specs': return args.project ? `List specs in ${args.project}` : 'List all specs';
    case 'get_spec': return `Read spec ${args.spec_id || ''} (${args.project || ''})`;
    case 'list_inbox': return `List inbox (${args.status || 'pending'})`;
    case 'get_question': return `Read question ${args.question_id || ''}`;
    case 'list_plans': return 'List base plans';
    case 'list_missions': return 'List agent missions';
    case 'get_mission_activity': return `Inspect timeline for mission ${args.mission_id || ''}`;
    case 'get_mission_resume': return `Summarize session resume for mission ${args.mission_id || ''}`;
    case 'get_decision_graph': return 'Inspect DuckPGQ Decision Knowledge Graph';
    case 'enrich_decision_graph': return 'Run batch semantic tagging into Decision Knowledge Graph';
    case 'generate_business_report': return `Generate Business Report (${args.project || 'workspace'})`;
    case 'list_scout_expeditions': return 'List Scout expeditions';
    case 'get_scout_expedition': return `Read Scout expedition ${args.expedition_id || ''}`;
    case 'list_scout_equipment': return 'List Scout equipment vault';
    case 'search_project_files': return `Search files in ${args.project || 'project'} ("${args.query || ''}")`;
    case 'read_project_file': return `Read file ${args.path || ''}`;
    case 'analyze_decisions': return args.query ? `Analyze decisions matching "${args.query}" (DuckDB)` : 'Analyze owner decision history (DuckDB text analytics)';
    case 'query_decisions_sql': return 'Run read-only DuckDB analytical SQL query';
    case 'navigate_to_view': return `Open ${args.view || 'view'}${args.project ? ` (${args.project})` : ''}`;
    case 'spotlight_in_panel': {
      const targetType = args.target_type || 'item';
      const ref = args.label || args.id || args.view || '';
      return `Spotlight ${targetType}${ref ? ` ${ref}` : ''}${args.project ? ` (${args.project})` : ''}`;
    }
    case 'refresh_workspace': return 'Refresh workspace specs & plans from disk';
    case 'move_spec': return `Move spec ${args.spec_id || ''} (${args.project || ''}) -> ${args.column || args.step || ''} (${args.status || 'default'})`;
    case 'log_spec': return `Append log entry to ${args.spec_id || ''} (${args.project || ''})`;
    case 'set_spec_level': return `Set level of ${args.spec_id || ''} to ${args.level || ''}`;
    case 'answer_question': return `Answer question ${args.question_id || ''}`;
    case 'withdraw_question': return `Withdraw question ${args.question_id || ''}`;
    case 'dispatch_mission': return `Dispatch ${args.profile || 'default'} mission${args.project ? ` in ${args.project}` : ''}`;
    case 'send_mission_input': return `Send input to mission ${args.mission_id || ''}`;
    case 'focus_mission': return `Focus terminal for mission ${args.mission_id || ''}`;
    case 'stop_mission': return `Stop mission ${args.mission_id || ''}`;
    case 'create_scout_expedition': return `Create Scout expedition "${args.topic || ''}"`;
    case 'launch_scout_expedition': return `Launch Scout expedition ${args.expedition_id || ''}`;
    case 'stop_scout_expedition': return `Stop Scout expedition ${args.expedition_id || ''}`;
    default: return `Run ${name}`;
  }
}

function clipPayload(data) {
  const str = typeof data === 'string' ? data : JSON.stringify(data);
  if (!str || str.length <= MAX_RESULT_CHARS) return data;
  return {
    truncated: true,
    original_chars: str.length,
    preview: str.slice(0, MAX_RESULT_CHARS) + '…',
  };
}

function qs(params) {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params || {})) {
    if (v !== undefined && v !== null && v !== '') sp.set(k, String(v));
  }
  const q = sp.toString();
  return q ? `?${q}` : '';
}

/**
 * Builds a compact estate context message (minimal tokens for cheap models).
 */
export function buildEstateContextSnapshot(host) {
  const snap = host.getEstateSnapshot ? host.getEstateSnapshot() : {};
  const lines = [
    '[Estate Context Snapshot]',
    `Current UI view: ${snap.zenMode ? 'zen' : (snap.activeView || 'unknown')} | Selected project filter: ${snap.projectFilter || 'all'}`,
    `Projects (${(snap.projects || []).length}): ${(snap.projects || []).map((p) => p.slug).join(', ') || 'none'}`,
    `Open inbox questions: ${snap.openQuestions ?? 0} | Active specs: ${snap.specsCount ?? 0} | Active missions: ${snap.activeMissions ?? 0} | Scout expeditions: ${snap.expeditionsCount ?? 0}`,
  ];
  if (snap.zenMode) {
    const zm = snap.activeZenMission;
    if (zm) {
      const pendingCount = Array.isArray(zm.pending_decisions) ? zm.pending_decisions.length : 0;
      lines.push(
        `Zen Mode: active | Focused mission: ${zm.mission_id} (${zm.profile || 'agent'} · ${zm.project || 'global'}) | State: ${zm.state || zm.status || 'active'}${zm.latest_command ? ` | Latest command: ${zm.latest_command}` : ''} | Pending decisions: ${pendingCount}`,
      );
    } else {
      lines.push('Zen Mode: active | Focused mission: none');
    }
  }
  return lines.join('\n');
}

/**
 * Returns the full AgentInk Steward tool catalog bound to the live hub API + UI host.
 */
export function createStewardTools(host) {
  const api = host.apiFetch;
  const refresh = async (kind = 'all') => {
    try {
      if (kind === 'missions' && host.refreshMissions) await host.refreshMissions();
      else if (host.refreshAll) await host.refreshAll();
    } catch {
      // Non-fatal UI refresh error.
    }
  };

  async function resolveSpecHash(project, specId, givenHash) {
    if (givenHash) return givenHash;
    const detail = await api(`/v1/projects/${encodeURIComponent(project)}/specs/${encodeURIComponent(specId)}`);
    return detail.spec_hash || '';
  }

  return [
    {
      name: 'get_hub_status',
      description: 'Get AgentInk hub status, version, open question count, agent launch status, and CLI profiles.',
      parameters: { type: 'object', properties: {} },
      execute: async () => ({ success: true, data: await api('/v1/status') }),
    },
    {
      name: 'list_projects',
      description: 'List all registered repositories / project villages.',
      parameters: { type: 'object', properties: {} },
      execute: async () => ({ success: true, data: await api('/v1/projects') }),
    },
    {
      name: 'get_village',
      description: 'Get the village building layout for one project slug.',
      parameters: {
        type: 'object',
        properties: { project: { type: 'string', description: 'Project slug' } },
        required: ['project'],
      },
      execute: async (a) => ({ success: true, data: await api(`/v1/projects/${encodeURIComponent(a.project)}/village`) }),
    },
    {
      name: 'list_workflows',
      description: 'List workflow definitions (stages and transitions) for registered projects.',
      parameters: { type: 'object', properties: {} },
      execute: async () => ({ success: true, data: await api('/v1/workflows') }),
    },
    {
      name: 'list_specs',
      description: 'List spec cards across projects, optionally filtered by project, plan_id, area, or archived.',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          plan_id: { type: 'string' },
          area: { type: 'string' },
          include_archived: { type: 'boolean' },
        },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/specs${qs({
          project: a.project,
          plan_id: a.plan_id,
          area: a.area,
          include_archived: a.include_archived ? '1' : '',
        })}`)),
      }),
    },
    {
      name: 'get_spec',
      description: 'Read full detail of one spec (summary, tasks checklist, open questions, spec_hash, log).',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          spec_id: { type: 'string' },
        },
        required: ['project', 'spec_id'],
      },
      execute: async (a) => {
        const d = await api(`/v1/projects/${encodeURIComponent(a.project)}/specs/${encodeURIComponent(a.spec_id)}`);
        // Omit raw_markdown bulk if huge so cheap models stay within context budget.
        const slim = {
          ...d,
          agent_context: d.agent_context
            ? {
                path: d.agent_context.path,
                spec_hash: d.agent_context.spec_hash,
                log_lines: (d.agent_context.log_lines || []).slice(-12),
              }
            : undefined,
        };
        return { success: true, data: clipPayload(slim) };
      },
    },
    {
      name: 'list_inbox',
      description: 'List Inbox owner questions (pending, answered, or all), optionally filtered by project/spec/round.',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          status: { type: 'string', enum: ['pending', 'answered', 'all'] },
          spec_id: { type: 'string' },
          round_id: { type: 'string' },
          area: { type: 'string' },
        },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/inbox${qs({
          project: a.project,
          status: a.status || 'pending',
          spec_id: a.spec_id,
          round_id: a.round_id,
          area: a.area,
        })}`)),
      }),
    },
    {
      name: 'get_question',
      description: 'Read full question body, options, revision, and confirmed answer (if any).',
      parameters: {
        type: 'object',
        properties: { question_id: { type: 'string' } },
        required: ['question_id'],
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/questions/${encodeURIComponent(a.question_id)}`)),
      }),
    },
    {
      name: 'list_plans',
      description: 'List base plans and their ordered spec queue progress.',
      parameters: {
        type: 'object',
        properties: { project: { type: 'string' } },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/plans${qs({ project: a.project })}`)),
      }),
    },
    {
      name: 'list_missions',
      description: 'List tracked agent missions (running, waiting, ended), optionally filtered by project.',
      parameters: {
        type: 'object',
        properties: { project: { type: 'string' } },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/missions${qs({ project: a.project })}`)),
      }),
    },
    {
      name: 'get_mission_activity',
      description: 'Inspect recent live activity timeline records for a mission or Scout expedition.',
      parameters: {
        type: 'object',
        properties: {
          mission_id: { type: 'string' },
          limit: { type: 'number', description: 'Max recent records (default 25)' },
        },
        required: ['mission_id'],
      },
      execute: async (a) => {
        const page = await api(`/v1/missions/${encodeURIComponent(a.mission_id)}/activity`);
        const lim = Math.max(1, Math.min(80, Number(a.limit) || 25));
        const recs = Array.isArray(page.records) ? page.records.slice(-lim) : [];
        return { success: true, data: clipPayload({ state: page.state, since: page.since, count: recs.length, records: recs }) };
      },
    },
    {
      name: 'list_scout_expeditions',
      description: 'List Scout research expeditions and their statuses.',
      parameters: {
        type: 'object',
        properties: { project: { type: 'string' } },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/scout/expeditions${qs({ project: a.project })}`)),
      }),
    },
    {
      name: 'get_scout_expedition',
      description: 'Read one Scout expedition plan, waypoints, notes, and report status.',
      parameters: {
        type: 'object',
        properties: { expedition_id: { type: 'string' } },
        required: ['expedition_id'],
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/scout/expeditions/${encodeURIComponent(a.expedition_id)}`)),
      }),
    },
    {
      name: 'list_scout_equipment',
      description: 'List configured Scout equipment tools (tokens masked).',
      parameters: { type: 'object', properties: {} },
      execute: async () => ({ success: true, data: await api('/v1/scout/equipment') }),
    },
    {
      name: 'search_project_files',
      description: 'Search files inside a registered project repository by substring.',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          query: { type: 'string' },
          limit: { type: 'number' },
        },
        required: ['project'],
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/files/search${qs({
          project: a.project,
          q: a.query || '',
          limit: a.limit || 30,
        })}`)),
      }),
    },
    {
      name: 'read_project_file',
      description: 'Read a file inside a registered project (returns trimmed content).',
      parameters: {
        type: 'object',
        properties: {
          path: { type: 'string', description: 'Absolute file path returned by search_project_files or spec' },
        },
        required: ['path'],
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api(`/v1/files/content${qs({ path: a.path })}`)),
      }),
    },
    {
      name: 'analyze_decisions',
      description: 'Run DuckDB text analytics over owner decisions (confirmed or all): top areas, tags, recurring keywords & bigrams, Jaccard similarity clusters of repeated decisions, recommended-choice rate, and BM25/lexical search.',
      parameters: {
        type: 'object',
        properties: {
          query: { type: 'string', description: 'Optional text query to search/rank decisions via DuckDB FTS BM25 / lexical similarity' },
          project: { type: 'string', description: 'Optional project slug filter' },
          area: { type: 'string', description: 'Optional functional area filter (e.g. ui, security, api)' },
          status: { type: 'string', enum: ['confirmed', 'all', 'pending'], description: 'Default: confirmed (decisions already made by owner)' },
          limit: { type: 'number', description: 'Max items per section (default 15, max 50)' },
        },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api('/v1/decisions/analytics', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            query: a.query || '',
            project: a.project || '',
            area: a.area || '',
            status: a.status || 'confirmed',
            limit: a.limit || 15,
          }),
        })),
      }),
    },
    {
      name: 'query_decisions_sql',
      description: 'Run a read-only DuckDB SQL query (SELECT/WITH) over hub.duckdb tables: questions (question_id, project, kind, title, body, area, tags_json, status, critical, answer_choice, answer_label, answer_recommended, answer_words, answer_actor, search_text, asked_at, answered_at), specs, plans, plan_items, missions, projects, events. Supports DuckDB text functions like strip_accents, jaccard, jaro_winkler_similarity, regexp_split_to_array, unnest, from_json.',
      parameters: {
        type: 'object',
        properties: {
          sql: { type: 'string', description: 'Single read-only SELECT or WITH DuckDB SQL query' },
          limit: { type: 'number', description: 'Row cap (default 50, max 100)' },
        },
        required: ['sql'],
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api('/v1/decisions/query', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ sql: a.sql, limit: a.limit || 50 }),
        })),
      }),
    },
    {
      name: 'navigate_to_view',
      description: 'Navigate the AgentInk UI to a view (world, village, kanban, missions, inbox, plans, orders, scout, knowledge) and optionally open a spec or question.',
      parameters: {
        type: 'object',
        properties: {
          view: { type: 'string', enum: [...PANEL_VIEWS] },
          project: { type: 'string' },
          spec_id: { type: 'string' },
          question_id: { type: 'string' },
        },
        required: ['view'],
      },
      execute: async (a) => {
        if (host.navigate) {
          await host.navigate(a);
        }
        return { success: true, data: { navigated: a.view, project: a.project || '' } };
      },
    },
    {
      name: 'spotlight_in_panel',
      description: 'Switch to the relevant panel view, clear blocking filters or collapsed columns if needed, scroll a specific entity (building, spec, mission, question/decision, plan, order) or view into view, and pulse it with the Steward Spotlight ring. Non-mutating UI highlight tool.',
      parameters: {
        type: 'object',
        properties: {
          target_type: {
            type: 'string',
            enum: [...SPOTLIGHT_TARGET_TYPES],
            description: 'Entity kind to highlight in the panel (or "view" to pulse a view panel)',
          },
          id: {
            type: 'string',
            description: 'Entity ID (building_id/kind, spec_id, mission_id, question_id, plan_id, order_id, or view name)',
          },
          project: {
            type: 'string',
            description: 'Optional project slug to select or enter',
          },
          view: {
            type: 'string',
            enum: [...PANEL_VIEWS],
            description: 'Optional target view name (required or matched via id when target_type is "view")',
          },
          label: {
            type: 'string',
            description: 'Optional human-readable label for the spotlighted entity',
          },
        },
        required: ['target_type'],
      },
      execute: async (a = {}) => {
        const targetType = typeof a?.target_type === 'string' ? a.target_type.trim() : '';
        if (!SPOTLIGHT_TARGET_TYPES.includes(targetType)) {
          return {
            success: false,
            error: `Invalid target_type "${targetType}". Expected one of: ${SPOTLIGHT_TARGET_TYPES.join(', ')}`,
          };
        }

        const rawId = typeof a?.id === 'string' ? a.id.trim() : '';
        const rawView = typeof a?.view === 'string' ? a.view.trim() : '';
        const project = typeof a?.project === 'string' ? a.project.trim() : '';
        const label = typeof a?.label === 'string' ? a.label.trim() : '';

        let payload;
        if (targetType === 'view') {
          const resolvedView = rawView || rawId;
          if (!resolvedView || !PANEL_VIEWS.includes(resolvedView)) {
            return {
              success: false,
              error: `Invalid view "${resolvedView}". Expected one of: ${PANEL_VIEWS.join(', ')}`,
            };
          }
          payload = {
            target_type: 'view',
            targetType: 'view',
            id: resolvedView,
            view: resolvedView,
            ...(project ? { project } : {}),
            ...(label ? { label } : {}),
          };
        } else {
          if (!rawId) {
            return {
              success: false,
              error: `Missing required "id" for spotlight target_type "${targetType}"`,
            };
          }
          payload = {
            target_type: targetType,
            targetType,
            id: rawId,
            ...(project ? { project } : {}),
            ...(rawView && PANEL_VIEWS.includes(rawView) ? { view: rawView } : {}),
            ...(label ? { label } : {}),
          };
        }

        if (typeof host?.spotlight !== 'function') {
          return { success: false, error: 'Spotlight host hook is unavailable.' };
        }

        let res;
        try {
          res = await host.spotlight(payload);
        } catch (err) {
          return {
            success: false,
            error: err instanceof Error ? err.message : String(err),
          };
        }

        if (!res || res.success !== true) {
          return {
            success: false,
            error: res?.error || `Spotlight target not found: ${targetType} ${payload.id || payload.view || ''}`.trim(),
          };
        }

        const detail = res.data && typeof res.data === 'object' ? res.data : res;
        const outType = detail.target_type || detail.targetType || targetType;
        const outId = detail.id || payload.id || payload.view || '';
        const outView = detail.view || payload.view || '';
        const outSelector = detail.selector || res.selector || '';

        return {
          success: true,
          target_type: outType,
          id: outId,
          view: outView,
          ...(outSelector ? { selector: outSelector } : {}),
          data: {
            view: outView,
            target_type: outType,
            id: outId,
            ...(project ? { project } : {}),
            ...(outSelector ? { selector: outSelector } : {}),
          },
        };
      },
    },
    /* --- WRITE / MUTATING TOOLS (gated in Ask mode) --- */
    {
      name: 'refresh_workspace',
      description: 'Rescan all registered projects from disk to refresh specs and base plans.',
      parameters: { type: 'object', properties: {} },
      execute: async () => {
        const res = await api('/v1/workspace/refresh', { method: 'POST' });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'move_spec',
      description: 'Move a spec card to a workflow column/stage and status.',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          spec_id: { type: 'string' },
          column: { type: 'string', description: 'Target workflow column (e.g. Backlog, Analyst, Researcher, Architect, Developer, QA, Done)' },
          status: { type: 'string', enum: ['todo', 'doing', 'blocked', 'done'] },
          note: { type: 'string' },
          spec_hash: { type: 'string', description: 'Optional current spec_hash (auto-fetched if omitted)' },
        },
        required: ['project', 'spec_id', 'column'],
      },
      execute: async (a) => {
        const hash = await resolveSpecHash(a.project, a.spec_id, a.spec_hash);
        const res = await api(`/v1/projects/${encodeURIComponent(a.project)}/specs/${encodeURIComponent(a.spec_id)}/move`, {
          method: 'POST',
          body: JSON.stringify({ spec_hash: hash, column: a.column, status: a.status || '', note: a.note || '' }),
        });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'log_spec',
      description: 'Append a single-line log note to a spec file.',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          spec_id: { type: 'string' },
          message: { type: 'string' },
          spec_hash: { type: 'string' },
        },
        required: ['project', 'spec_id', 'message'],
      },
      execute: async (a) => {
        const hash = await resolveSpecHash(a.project, a.spec_id, a.spec_hash);
        const res = await api(`/v1/projects/${encodeURIComponent(a.project)}/specs/${encodeURIComponent(a.spec_id)}/log`, {
          method: 'POST',
          body: JSON.stringify({ spec_hash: hash, message: a.message }),
        });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'set_spec_level',
      description: 'Change a spec level (light, medium, high) with an explanatory note.',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          spec_id: { type: 'string' },
          level: { type: 'string', enum: ['light', 'medium', 'high'] },
          note: { type: 'string' },
          spec_hash: { type: 'string' },
        },
        required: ['project', 'spec_id', 'level', 'note'],
      },
      execute: async (a) => {
        const hash = await resolveSpecHash(a.project, a.spec_id, a.spec_hash);
        const res = await api(`/v1/projects/${encodeURIComponent(a.project)}/specs/${encodeURIComponent(a.spec_id)}/level`, {
          method: 'POST',
          body: JSON.stringify({ spec_hash: hash, level: a.level, note: a.note }),
        });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'answer_question',
      description: 'Confirm an owner answer for a non-critical Inbox question.',
      parameters: {
        type: 'object',
        properties: {
          question_id: { type: 'string' },
          choice: { type: 'string', description: 'Option key A-D for decision questions' },
          note: { type: 'string', description: 'Answer words or rationale' },
        },
        required: ['question_id', 'note'],
      },
      execute: async (a) => {
        const q = await api(`/v1/questions/${encodeURIComponent(a.question_id)}`);
        if (q.critical) {
          return {
            success: false,
            error: 'Refused: critical questions require an explicit owner stamp directly in the Inbox dialog.',
          };
        }
        const fields = {};
        if (a.choice) {
          fields.choice = { kind: 'choice', value: String(a.choice).toUpperCase(), confidence: 1, confirmed: true };
        }
        if (a.note) {
          fields.note = { kind: 'text', value: a.note, confidence: 1, confirmed: true };
        }
        const words = a.choice ? `${String(a.choice).toUpperCase()} — ${a.note}` : a.note;
        const res = await api(`/v1/questions/${encodeURIComponent(a.question_id)}/answer`, {
          method: 'POST',
          body: JSON.stringify({
            question_rev: q.rev || 1,
            fields,
            words,
            actor: 'owner-via-steward',
          }),
        });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'withdraw_question',
      description: 'Withdraw a stale pending question from the Inbox.',
      parameters: {
        type: 'object',
        properties: {
          question_id: { type: 'string' },
          reason: { type: 'string' },
        },
        required: ['question_id'],
      },
      execute: async (a) => {
        const res = await api(`/v1/questions/${encodeURIComponent(a.question_id)}/withdraw`, {
          method: 'POST',
          body: JSON.stringify({ reason: a.reason || 'withdrawn via Steward', actor: 'owner-via-steward' }),
        });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'dispatch_mission',
      description: 'Dispatch a new live agent mission in Rex (optionally bound to a project, spec, profile, model, effort).',
      parameters: {
        type: 'object',
        properties: {
          prompt: { type: 'string', description: 'Clear mission prompt' },
          project: { type: 'string', description: 'Optional project slug' },
          profile: { type: 'string', description: 'CLI profile id (e.g. agy, claude)' },
          model: { type: 'string' },
          effort: { type: 'string' },
          workflow: { type: 'string' },
          spec_id: { type: 'string' },
          tags: { type: 'array', items: { type: 'string' } },
        },
        required: ['prompt'],
      },
      execute: async (a) => {
        const endpoint = a.project
          ? `/v1/projects/${encodeURIComponent(a.project)}/missions`
          : '/v1/missions';
        const res = await api(endpoint, {
          method: 'POST',
          body: JSON.stringify({
            project: a.project || '',
            prompt: a.prompt,
            profile: a.profile || '',
            model: a.model || '',
            effort: a.effort || '',
            workflow: a.workflow || '',
            spec_id: a.spec_id || '',
            tags: Array.isArray(a.tags) ? a.tags : undefined,
          }),
        });
        await refresh('missions');
        return { success: true, data: res };
      },
    },
    {
      name: 'send_mission_input',
      description: 'Send a text reply or terminal key press to a running mission.',
      parameters: {
        type: 'object',
        properties: {
          mission_id: { type: 'string' },
          text: { type: 'string' },
          key: { type: 'string', description: 'Optional single key (e.g. 1, 2, 3, escape)' },
        },
        required: ['mission_id'],
      },
      execute: async (a) => {
        const res = await api(`/v1/missions/${encodeURIComponent(a.mission_id)}/input`, {
          method: 'POST',
          body: JSON.stringify({ text: a.text || '', key: a.key || '' }),
        });
        await refresh('missions');
        return { success: true, data: res };
      },
    },
    {
      name: 'focus_mission',
      description: 'Focus the Rex terminal block of an active mission.',
      parameters: {
        type: 'object',
        properties: { mission_id: { type: 'string' } },
        required: ['mission_id'],
      },
      execute: async (a) => ({
        success: true,
        data: await api(`/v1/missions/${encodeURIComponent(a.mission_id)}/focus`, { method: 'POST' }),
      }),
    },
    {
      name: 'stop_mission',
      description: 'Stop a running agent mission.',
      parameters: {
        type: 'object',
        properties: { mission_id: { type: 'string' } },
        required: ['mission_id'],
      },
      execute: async (a) => {
        const res = await api(`/v1/missions/${encodeURIComponent(a.mission_id)}/stop`, { method: 'POST' });
        await refresh('missions');
        return { success: true, data: res };
      },
    },
    {
      name: 'create_scout_expedition',
      description: 'Create a new Scout research expedition with Scholar plan.',
      parameters: {
        type: 'object',
        properties: {
          topic: { type: 'string' },
          objective: { type: 'string' },
          project: { type: 'string' },
          profile: { type: 'string' },
          model: { type: 'string' },
          auto_start: { type: 'boolean' },
        },
        required: ['topic'],
      },
      execute: async (a) => {
        const res = await api('/v1/scout/expeditions', {
          method: 'POST',
          body: JSON.stringify({
            topic: a.topic,
            objective: a.objective || '',
            project: a.project || '',
            profile: a.profile || 'agy',
            model: a.model || '',
            auto_start: Boolean(a.auto_start),
          }),
        });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'launch_scout_expedition',
      description: 'Launch an already created Scout expedition.',
      parameters: {
        type: 'object',
        properties: { expedition_id: { type: 'string' } },
        required: ['expedition_id'],
      },
      execute: async (a) => {
        const res = await api(`/v1/scout/expeditions/${encodeURIComponent(a.expedition_id)}/launch`, { method: 'POST' });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'stop_scout_expedition',
      description: 'Stop a running Scout expedition.',
      parameters: {
        type: 'object',
        properties: { expedition_id: { type: 'string' } },
        required: ['expedition_id'],
      },
      execute: async (a) => {
        const res = await api(`/v1/scout/expeditions/${encodeURIComponent(a.expedition_id)}/stop`, { method: 'POST' });
        await refresh('all');
        return { success: true, data: res };
      },
    },
    {
      name: 'get_mission_resume',
      description: 'Get Session Resume for a mission: where it left off, last reply, linked spec, and answered vs pending questions.',
      parameters: {
        type: 'object',
        properties: { mission_id: { type: 'string', description: 'Mission ULID' } },
        required: ['mission_id'],
      },
      execute: async (a) => ({ success: true, data: clipPayload(await api(`/v1/missions/${encodeURIComponent(a.mission_id)}/resume`)) }),
    },
    {
      name: 'get_decision_graph',
      description: 'Inspect the DuckDB / DuckPGQ Decision Knowledge Graph per spec (clusters, 4-axis group tags, components, semantic edges).',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          spec_id: { type: 'string' },
          cluster: { type: 'string' },
          domain: { type: 'string' },
          impact: { type: 'string' },
          component: { type: 'string' },
        },
      },
      execute: async (a) => ({ success: true, data: clipPayload(await api(`/v1/knowledge/graph${qs(a)}`)) }),
    },
    {
      name: 'enrich_decision_graph',
      description: 'Run cheap-LLM per-spec clustering and graph tagging (decisions + spec context -> clusters, 4-axis group tags, semantic edges).',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          spec_id: { type: 'string' },
          mode: { type: 'string', description: 'auto | llm | heuristic' },
          force: { type: 'boolean' },
        },
      },
      execute: async (a) => ({
        success: true,
        data: await api('/v1/knowledge/enrich', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(a || {}),
          timeoutMs: 120_000,
        }),
      }),
    },
    {
      name: 'generate_business_report',
      description: 'Generate a Business & Architecture Report using the cheapest agent (project changes, Mermaid before vs after, per-spec decision clusters & DuckPGQ graph, open questions).',
      parameters: {
        type: 'object',
        properties: {
          project: { type: 'string' },
          mission_id: { type: 'string' },
          spec_id: { type: 'string' },
          from_ref: { type: 'string' },
          language: { type: 'string', description: 'pl | en' },
          use_llm: { type: 'boolean' },
          save_to_docs: { type: 'boolean' },
        },
      },
      execute: async (a) => ({
        success: true,
        data: clipPayload(await api('/v1/knowledge/report', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ use_llm: true, ...(a || {}) }),
          timeoutMs: 120_000,
        })),
      }),
    },
  ];
}
