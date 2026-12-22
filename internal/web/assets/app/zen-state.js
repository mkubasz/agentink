/* INK-23: Pure zero-DOM state engine for Zen Mode (ADR 0016, ADR 0023).
   All storage and clock dependencies are passed as optional parameters with
   safe defaults so every helper runs cleanly in both browser and node --test. */

import { clean } from '../core/plain-text.js';

export const ZEN_MODE_STORAGE_KEY = 'agentink-zen-mode:v1';
export const ZEN_SCOPE_STORAGE_KEY = 'agentink-zen-scope:v1';
export const ZEN_PINNED_TABS_KEY = 'agentink-zen-pinned-tabs:v1';
export const ZEN_DISMISSED_TABS_KEY = 'agentink-zen-dismissed-tabs:v1';
export const ZEN_TAB_ORDER_KEY = 'agentink-zen-tab-order:v1';

export const ZEN_RECENT_TERMINAL_WINDOW_MS = 2 * 60 * 60 * 1000;
export const ZEN_PINNED_TABS_LIMIT = 20;
export const ZEN_SILENCE_THRESHOLD_MS = 2 * 60 * 1000;
export const ZEN_STALE_RUNNING_THRESHOLD_MS = 3 * 60 * 1000;

const ZEN_DISMISSED_TABS_LIMIT = 100;
const ZEN_CHORD_TIMEOUT_MS = 1000;

const ACTIVE_MISSION_STATUSES = new Set(['queued', 'launching', 'running']);
const TERMINAL_MISSION_STATUSES = new Set(['finished', 'stopped', 'failed']);
const TOOL_GROUP_KINDS = new Set(['tool_start', 'tool_end', 'tool_failed', 'thinking']);
const SHELL_TOOL_NAMES = new Set(['run_command', 'bash', 'shell']);
const FILE_TOOL_NAMES = new Set([
  'read',
  'read_file',
  'view_file',
  'write',
  'write_file',
  'edit',
  'edit_file',
  'multiedit',
  'notebookedit',
  'glob',
  'grep',
  'grep_search',
  'find_by_name',
]);

const STATE_URGENCY = {
  decision: 0,
  waiting: 1,
  working: 2,
  finished: 3,
  stopped: 4,
};

const TEMPLATE_VAR_RE = /\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}/g;
const SHELL_CMD_CLIPPED_RE = /"(?:CommandLine|command|toolSummary)"\s*:\s*("(?:[^"\\]|\\.)*")/;

export const ZEN_SLASH_ACTIONS = Object.freeze([
  Object.freeze({
    id: 'slash-status',
    cmd: '/status',
    labelKey: 'zenSlashStatusLabel',
    descKey: 'zenSlashStatusDesc',
    description: Object.freeze({
      en: 'Ask for current progress, blockers, and next step',
      pl: 'Poproś o bieżący postęp, blokery i kolejny krok',
    }),
    template: Object.freeze({
      en: 'Give a brief status update: what is done, what is in progress, and any blockers?',
      pl: 'Podaj krótki status: co jest gotowe, co teraz robisz i czy coś Cię blokuje?',
    }),
  }),
  Object.freeze({
    id: 'slash-diff',
    cmd: '/diff',
    labelKey: 'zenSlashDiffLabel',
    descKey: 'zenSlashDiffDesc',
    description: Object.freeze({
      en: 'Summarize modified files, test status, and regression risks',
      pl: 'Podsumuj zmodyfikowane pliki, status testów i ryzyka regresji',
    }),
    template: Object.freeze({
      en: 'Summarize modified files in this mission, report current test status, and flag regression risks.',
      pl: 'Podsumuj zmodyfikowane pliki w tej misji, status testów i wskaż ewentualne ryzyka regresji.',
    }),
  }),
  Object.freeze({
    id: 'slash-test',
    cmd: '/test',
    labelKey: 'zenSlashTestLabel',
    descKey: 'zenSlashTestDesc',
    description: Object.freeze({
      en: 'Run targeted tests for changed files',
      pl: 'Uruchom testy celowane dla zmienionych plików',
    }),
    template: Object.freeze({
      en: 'Run targeted tests for the changed files and report the exact pass/fail output.',
      pl: 'Uruchom testy celowane dla zmienionych plików i podaj dokładny wynik.',
    }),
  }),
  Object.freeze({
    id: 'slash-pause',
    cmd: '/pause',
    labelKey: 'zenSlashPauseLabel',
    descKey: 'zenSlashPauseDesc',
    description: Object.freeze({
      en: 'Finish current step and wait for instructions',
      pl: 'Dokończ bieżący krok i poczekaj na instrukcje',
    }),
    template: Object.freeze({
      en: 'Finish the current step, make no further edits, and wait for my instructions.',
      pl: 'Dokończ bieżący krok, nie wprowadzaj nowych zmian i poczekaj na moje instrukcje.',
    }),
  }),
  Object.freeze({
    id: 'slash-summarize',
    cmd: '/summarize',
    labelKey: 'zenSlashSummarizeLabel',
    descKey: 'zenSlashSummarizeDesc',
    description: Object.freeze({
      en: 'Write a concise summary of work so far',
      pl: 'Zwięzłe podsumowanie dotychczasowej pracy',
    }),
    template: Object.freeze({
      en: 'Write a concise summary of work done so far ready for the spec log.',
      pl: 'Przygotuj zwięzłe podsumowanie wykonanej pracy gotowe do wpisu w logu specyfikacji.',
    }),
  }),
]);

function defaultStorage() {
  try {
    return typeof globalThis.localStorage !== 'undefined' ? globalThis.localStorage : null;
  } catch {
    return null;
  }
}

function parseTimestampMs(iso) {
  if (!iso) return null;
  const ms = Date.parse(String(iso));
  return Number.isFinite(ms) ? ms : null;
}

function isActiveStatus(status) {
  return ACTIVE_MISSION_STATUSES.has(String(status || '').toLowerCase());
}

export function isTerminalStatus(status) {
  return TERMINAL_MISSION_STATUSES.has(String(status || '').toLowerCase());
}

function dedupeStrings(items) {
  const seen = new Set();
  const out = [];
  for (const item of Array.isArray(items) ? items : []) {
    const id = String(item || '').trim();
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push(id);
  }
  return out;
}

function clipCommandText(raw, maxLen = 260) {
  const text = clean(raw).replace(/\s+/g, ' ').trim();
  if (text.length <= maxLen) return text;
  return `${text.slice(0, maxLen - 1).trimEnd()}…`;
}

function isShellToolName(tool) {
  return SHELL_TOOL_NAMES.has(String(tool || '').trim().toLowerCase());
}

function isFileToolName(tool) {
  return FILE_TOOL_NAMES.has(String(tool || '').trim().toLowerCase());
}

function parseCommandFromActivityRecord(rec) {
  const inputText = String(rec?.input?.text ?? '').trim();
  if (inputText) {
    try {
      const parsed = JSON.parse(inputText);
      if (parsed && typeof parsed === 'object') {
        for (const candidate of [parsed.CommandLine, parsed.command, parsed.toolSummary]) {
          const clipped = clipCommandText(candidate);
          if (clipped) return clipped;
        }
      }
    } catch {
      const match = SHELL_CMD_CLIPPED_RE.exec(inputText);
      if (match) {
        try {
          const clipped = clipCommandText(JSON.parse(match[1]));
          if (clipped) return clipped;
        } catch {
          // Fall through to plain text fallback.
        }
      }
    }
  }
  return clipCommandText(rec?.text?.text ?? '');
}

export function loadZenPreference(key, fallback, storage = defaultStorage()) {
  if (!storage || !key) return fallback;
  let raw;
  try {
    raw = storage.getItem(key);
  } catch {
    return fallback;
  }
  if (raw === null || raw === undefined) return fallback;
  if (typeof fallback === 'string') return String(raw);
  try {
    const parsed = JSON.parse(raw);
    if (Array.isArray(fallback) && !Array.isArray(parsed)) return fallback;
    if (fallback !== null && typeof fallback === 'object' && !Array.isArray(fallback)) {
      if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) return fallback;
    }
    return parsed;
  } catch {
    return fallback;
  }
}

export function saveZenPreference(key, value, storage = defaultStorage()) {
  if (!storage || !key) return false;
  try {
    const serialized = typeof value === 'string' ? value : JSON.stringify(value);
    storage.setItem(key, serialized);
    return true;
  } catch {
    return false;
  }
}

export function describeZenTabState(mission, matchedQuestions = [], linkedSpec = null, nowMs = Date.now()) {
  const m = mission || {};
  const status = String(m.status || '').toLowerCase();
  const actState = String(m.activity_state || '').toLowerCase();
  const questions = Array.isArray(matchedQuestions) ? matchedQuestions : [];
  const shellCount = Number(m.shell_count || 0) || (Array.isArray(m.shells) ? m.shells.length : 0);
  const subagentCount = Number(m.subagent_count || 0) || (Array.isArray(m.subagents) ? m.subagents.length : 0);
  const hasActiveWork = shellCount > 0 || subagentCount > 0;
  const specStatus = String(linkedSpec?.status || '').toLowerCase();

  const refIso = m.activity_since || m.last_item_at || m.updated_at || '';
  const refMs = parseTimestampMs(refIso);
  const silenceMs = refMs !== null ? Math.max(0, nowMs - refMs) : 0;

  if (status === 'finished') {
    return { state: 'finished', reasonKey: '', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false };
  }

  if (status === 'stopped' || status === 'failed') {
    return { state: 'stopped', reasonKey: '', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false };
  }

  if (actState === 'ended') {
    return {
      state: 'finished',
      reasonKey: status === 'running' ? 'zenReasonSessionEnded' : '',
      isIdleStale: false,
      specDoneWhileOpen: false,
      specBlocked: false,
    };
  }

  if (actState === 'awaiting_permission' || questions.length > 0) {
    return { state: 'decision', reasonKey: '', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false };
  }

  if (
    specStatus === 'done' &&
    !hasActiveWork &&
    (actState === 'awaiting_prompt' || (refMs !== null && silenceMs >= ZEN_SILENCE_THRESHOLD_MS))
  ) {
    return {
      state: 'finished',
      reasonKey: 'zenReasonSpecDone',
      isIdleStale: false,
      specDoneWhileOpen: true,
      specBlocked: false,
    };
  }

  if (specStatus === 'blocked' && !hasActiveWork) {
    return {
      state: 'waiting',
      reasonKey: 'zenReasonSpecBlocked',
      isIdleStale: false,
      specDoneWhileOpen: false,
      specBlocked: true,
    };
  }

  if (actState === 'awaiting_prompt') {
    return { state: 'waiting', reasonKey: '', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false };
  }

  if (status === 'running' && !hasActiveWork && refMs !== null && silenceMs >= ZEN_STALE_RUNNING_THRESHOLD_MS) {
    return {
      state: 'waiting',
      reasonKey: 'zenReasonIdleStale',
      isIdleStale: true,
      specDoneWhileOpen: false,
      specBlocked: false,
    };
  }

  return { state: 'working', reasonKey: '', isIdleStale: false, specDoneWhileOpen: false, specBlocked: false };
}

export function classifyZenTabState(mission, matchedQuestions = [], linkedSpec = null, nowMs = Date.now()) {
  return describeZenTabState(mission, matchedQuestions, linkedSpec, nowMs).state;
}

export function formatSilenceDuration(activitySinceIso, nowMs = Date.now(), lang = 'en') {
  const ts = parseTimestampMs(activitySinceIso);
  if (ts === null) return '';
  const diffMs = nowMs - ts;
  if (diffMs < ZEN_SILENCE_THRESHOLD_MS) return '';
  const totalMins = Math.floor(diffMs / 60_000);
  const pl = lang === 'pl';
  const prefix = pl ? 'cisza' : 'quiet';
  if (totalMins < 60) {
    return `${prefix} ${totalMins}m`;
  }
  const hours = Math.floor(totalMins / 60);
  const remMins = totalMins % 60;
  const hourUnit = pl ? 'g' : 'h';
  if (remMins === 0) {
    return `${prefix} ${hours}${hourUnit}`;
  }
  return `${prefix} ${hours}${hourUnit} ${remMins}m`;
}

export function extractCapturedCommands(mission, activityRecords = []) {
  const m = mission || {};
  const terminal = isTerminalStatus(m.status) || String(m.activity_state || '').toLowerCase() === 'ended';
  const rawEntries = [];

  if (!terminal) {
    for (const sh of Array.isArray(m.shells) ? m.shells : []) {
      const command = clipCommandText(sh?.command || sh?.name || '');
      if (!command) continue;
      rawEntries.push({
        command,
        status: 'running',
        pid: Number(sh?.pid || 0) || 0,
        source: String(sh?.source || 'telemetry'),
        startedAt: String(sh?.started_at || ''),
        finishedAt: '',
        priority: 0,
      });
    }
    for (const sh of Array.isArray(m.finished_shells) ? m.finished_shells : []) {
      const command = clipCommandText(sh?.command || sh?.name || '');
      if (!command) continue;
      rawEntries.push({
        command,
        status: 'done',
        pid: Number(sh?.pid || 0) || 0,
        source: String(sh?.source || 'telemetry'),
        startedAt: String(sh?.started_at || ''),
        finishedAt: String(sh?.finished_at || ''),
        priority: 0,
      });
    }
  }

  // Pair shell tool_start -> tool_end / tool_failed chronologically from activity records.
  const activityCmds = [];
  for (const rec of Array.isArray(activityRecords) ? activityRecords : []) {
    if (!rec) continue;
    const kind = String(rec.kind || '');
    if (kind !== 'tool_start' && kind !== 'tool_end' && kind !== 'tool_failed') continue;
    if (!isShellToolName(rec.tool)) continue;
    const toolNorm = String(rec.tool || '').trim().toLowerCase();
    const command = parseCommandFromActivityRecord(rec);
    const at = String(rec.at || '');

    if (kind === 'tool_start') {
      if (!command) continue;
      activityCmds.push({
        command,
        status: 'running',
        pid: 0,
        source: 'activity',
        startedAt: at,
        finishedAt: '',
        toolNorm,
        priority: 1,
      });
      continue;
    }

    const doneStatus = kind === 'tool_failed' ? 'failed' : 'done';
    let matched = null;
    for (let i = activityCmds.length - 1; i >= 0; i -= 1) {
      const cand = activityCmds[i];
      if (cand.status !== 'running') continue;
      if (command && cand.command === command) {
        matched = cand;
        break;
      }
      if (!command && cand.toolNorm === toolNorm) {
        matched = cand;
        break;
      }
    }
    if (matched) {
      matched.status = doneStatus;
      matched.finishedAt = at;
    } else if (command) {
      activityCmds.push({
        command,
        status: doneStatus,
        pid: 0,
        source: 'activity',
        startedAt: at,
        finishedAt: at,
        toolNorm,
        priority: 1,
      });
    }
  }

  for (const entry of activityCmds) {
    if (terminal && entry.status === 'running') {
      const st = String(m.status || '').toLowerCase();
      entry.status = st === 'failed' || st === 'stopped' ? 'failed' : 'done';
      entry.finishedAt = entry.finishedAt || String(m.finished_at || m.updated_at || entry.startedAt);
    }
    rawEntries.push(entry);
  }

  // Deduplicate by pid or (command, startedAt), preferring telemetry entries over activity duplicates.
  const deduped = [];
  const seenPids = new Set();
  const seenKey = new Set();

  for (const entry of rawEntries) {
    if (entry.pid > 0) {
      if (seenPids.has(entry.pid)) continue;
      seenPids.add(entry.pid);
    }
    const normCmd = entry.command.toLowerCase();
    const exactKey = `${normCmd}\0${entry.startedAt}`;
    if (seenKey.has(exactKey)) continue;

    // Also collapse an activity record that duplicates a telemetry command within a 5s start window.
    const entryStartMs = parseTimestampMs(entry.startedAt);
    const nearDup = deduped.some((existing) => {
      if (existing.command.toLowerCase() !== normCmd) return false;
      if (existing.status !== entry.status) return false;
      const exMs = parseTimestampMs(existing.startedAt);
      if (entryStartMs === null || exMs === null) return existing.startedAt === entry.startedAt;
      return Math.abs(entryStartMs - exMs) <= 5000;
    });
    if (nearDup) continue;

    seenKey.add(exactKey);
    deduped.push({
      command: entry.command,
      status: entry.status,
      pid: entry.pid,
      source: entry.source,
      startedAt: entry.startedAt,
      finishedAt: entry.finishedAt,
    });
  }

  const sortRecencyDesc = (a, b) => {
    const tb = parseTimestampMs(b.finishedAt || b.startedAt) ?? -1;
    const ta = parseTimestampMs(a.finishedAt || a.startedAt) ?? -1;
    return tb - ta;
  };

  const active = deduped.filter((c) => c.status === 'running').sort(sortRecencyDesc);
  const finished = deduped.filter((c) => c.status !== 'running').sort(sortRecencyDesc);
  const latest = active[0]?.command || finished[0]?.command || '';

  return { active, finished, latest };
}

export function matchQuestionsToMissions(missions = [], pendingInbox = []) {
  const missionList = Array.isArray(missions) ? missions.filter((m) => m && m.mission_id) : [];
  const inboxList = Array.isArray(pendingInbox) ? pendingInbox.filter(Boolean) : [];
  const byId = new Map(missionList.map((m) => [m.mission_id, m]));
  const byMissionId = new Map();
  const unattached = [];

  const attach = (missionId, row) => {
    const arr = byMissionId.get(missionId);
    if (arr) arr.push(row);
    else byMissionId.set(missionId, [row]);
  };

  const sortCandidates = (a, b) => {
    const aAct = isActiveStatus(a.status) ? 1 : 0;
    const bAct = isActiveStatus(b.status) ? 1 : 0;
    if (bAct !== aAct) return bAct - aAct;
    const tb = parseTimestampMs(b.updated_at || b.created_at) ?? 0;
    const ta = parseTimestampMs(a.updated_at || a.created_at) ?? 0;
    return tb - ta;
  };

  for (const q of inboxList) {
    const qMid = String(q.mission_id || '').trim();
    if (qMid) {
      if (byId.has(qMid)) {
        attach(qMid, q);
      } else {
        unattached.push(q);
      }
      continue;
    }

    const qSpec = String(q.spec_id || '').trim();
    const qProj = String(q.project || '').trim();
    if (qSpec) {
      const candidates = missionList
        .filter((m) => m.spec_id === qSpec && m.project === qProj)
        .sort(sortCandidates);
      if (candidates.length > 0) {
        attach(candidates[0].mission_id, q);
        continue;
      }
    }

    unattached.push(q);
  }

  return { byMissionId, unattached };
}

export function syncPinnedFinishedTabs({
  missions = [],
  storage = defaultStorage(),
  nowMs = Date.now(),
  prevActiveIds = new Set(),
  allowPrune = true,
} = {}) {
  const missionList = Array.isArray(missions) ? missions.filter((m) => m && m.mission_id) : [];
  const byId = new Map(missionList.map((m) => [m.mission_id, m]));
  const prevActive = prevActiveIds instanceof Set ? prevActiveIds : new Set(prevActiveIds || []);

  const rawPinned = loadZenPreference(ZEN_PINNED_TABS_KEY, [], storage);
  const rawDismissed = loadZenPreference(ZEN_DISMISSED_TABS_KEY, [], storage);

  const dismissedIds = dedupeStrings(rawDismissed)
    .filter((id) => !allowPrune || byId.has(id))
    .slice(0, ZEN_DISMISSED_TABS_LIMIT);
  const dismissedSet = new Set(dismissedIds);

  const existingPinned = dedupeStrings(rawPinned).filter((id) => {
    if (dismissedSet.has(id)) return false;
    const m = byId.get(id);
    if (!m) return !allowPrune;
    return isTerminalStatus(m.status);
  });
  const existingPinnedSet = new Set(existingPinned);

  const newlyPinnedMissions = [];
  const nextActiveIds = allowPrune || missionList.length > 0 ? new Set() : new Set(prevActive);

  for (const m of missionList) {
    if (isActiveStatus(m.status)) {
      nextActiveIds.add(m.mission_id);
      continue;
    }
    if (!isTerminalStatus(m.status)) continue;
    if (dismissedSet.has(m.mission_id) || existingPinnedSet.has(m.mission_id)) continue;

    const transitioned = prevActive.has(m.mission_id);
    const termTs = parseTimestampMs(m.finished_at || m.updated_at);
    const withinWindow = termTs !== null && nowMs - termTs <= ZEN_RECENT_TERMINAL_WINDOW_MS;
    if (transitioned || withinWindow) {
      newlyPinnedMissions.push(m);
    }
  }

  newlyPinnedMissions.sort((a, b) => {
    const tb = parseTimestampMs(b.finished_at || b.updated_at || b.created_at) ?? 0;
    const ta = parseTimestampMs(a.finished_at || a.updated_at || a.created_at) ?? 0;
    return tb - ta;
  });

  const pinnedIds = dedupeStrings([
    ...newlyPinnedMissions.map((m) => m.mission_id),
    ...existingPinned,
  ]).slice(0, ZEN_PINNED_TABS_LIMIT);

  saveZenPreference(ZEN_PINNED_TABS_KEY, pinnedIds, storage);
  saveZenPreference(ZEN_DISMISSED_TABS_KEY, dismissedIds, storage);

  return { pinnedIds, dismissedIds, nextActiveIds };
}

export function dismissPinnedTab(missionId, storage = defaultStorage()) {
  const id = String(missionId || '').trim();
  const prevPinned = dedupeStrings(loadZenPreference(ZEN_PINNED_TABS_KEY, [], storage));
  const prevDismissed = dedupeStrings(loadZenPreference(ZEN_DISMISSED_TABS_KEY, [], storage));

  const pinnedIds = id ? prevPinned.filter((x) => x !== id) : prevPinned;
  const dismissedIds = (id ? dedupeStrings([id, ...prevDismissed]) : prevDismissed).slice(0, ZEN_DISMISSED_TABS_LIMIT);

  saveZenPreference(ZEN_PINNED_TABS_KEY, pinnedIds, storage);
  saveZenPreference(ZEN_DISMISSED_TABS_KEY, dismissedIds, storage);

  return { pinnedIds, dismissedIds };
}

export function dismissAllFinishedTabs(missions = [], storage = defaultStorage()) {
  const missionList = Array.isArray(missions) ? missions.filter((m) => m && m.mission_id) : [];
  const prevPinned = dedupeStrings(loadZenPreference(ZEN_PINNED_TABS_KEY, [], storage));
  const prevDismissed = dedupeStrings(loadZenPreference(ZEN_DISMISSED_TABS_KEY, [], storage));

  const terminalIds = missionList
    .filter((m) => isTerminalStatus(m.status))
    .map((m) => m.mission_id);

  const pinnedIds = [];
  const dismissedIds = dedupeStrings([...prevPinned, ...terminalIds, ...prevDismissed]).slice(0, ZEN_DISMISSED_TABS_LIMIT);

  saveZenPreference(ZEN_PINNED_TABS_KEY, pinnedIds, storage);
  saveZenPreference(ZEN_DISMISSED_TABS_KEY, dismissedIds, storage);

  return { pinnedIds, dismissedIds };
}

function findLinkedSpec(mission, specs) {
  const specId = String(mission?.spec_id || '').trim();
  if (!specId || !Array.isArray(specs) || specs.length === 0) return null;
  let fallback = null;
  for (const s of specs) {
    if (!s) continue;
    const id = String(s.id || s.spec_id || '').trim();
    if (id !== specId) continue;
    if (mission.project && s.project && s.project === mission.project) return s;
    if (!fallback) fallback = s;
  }
  return fallback;
}

export function selectVisibleZenTabs({
  missions = [],
  pendingInbox = [],
  pinnedIds = [],
  specs = [],
  nowMs = Date.now(),
  scope = 'all',
  projectFilter = '',
  customOrder = [],
  lang = 'en',
  hubStatus = null,
} = {}) {
  const missionList = Array.isArray(missions) ? missions.filter((m) => m && m.mission_id) : [];
  const pinnedSet = new Set(Array.isArray(pinnedIds) ? pinnedIds : []);
  const launchEnabled = hubStatus ? Boolean(hubStatus.agent_launch_enabled) : true;

  let visibleMissions = missionList.filter((m) => isActiveStatus(m.status) || pinnedSet.has(m.mission_id));
  if (scope === 'project' && projectFilter) {
    visibleMissions = visibleMissions.filter((m) => m.project === projectFilter);
  }

  const { byMissionId, unattached } = matchQuestionsToMissions(visibleMissions, pendingInbox);

  const models = visibleMissions.map((mission) => {
    const questions = byMissionId.get(mission.mission_id) ?? [];
    const linkedSpec = findLinkedSpec(mission, specs);
    const desc = describeZenTabState(mission, questions, linkedSpec, nowMs);
    const terminal = isTerminalStatus(mission.status);
    const active = isActiveStatus(mission.status);
    const isRunning = String(mission.status || '').toLowerCase() === 'running';
    const actEnded = String(mission.activity_state || '').toLowerCase() === 'ended';
    const isExternal = mission.runtime_kind === 'external';
    const hasHost = Boolean(mission.host);

    const silenceRef = mission.activity_since || mission.last_item_at || mission.updated_at || '';
    const silenceLabel = terminal ? '' : formatSilenceDuration(silenceRef, nowMs, lang);
    const latestCommand = extractCapturedCommands(mission, []).latest;

    return {
      mission,
      id: mission.mission_id,
      state: desc.state,
      stateReasonKey: desc.reasonKey,
      isIdleStale: desc.isIdleStale,
      specDoneWhileOpen: desc.specDoneWhileOpen,
      specBlocked: desc.specBlocked,
      linkedSpec,
      questions,
      silenceLabel,
      latestCommand,
      isTerminal: terminal,
      canSend: isRunning && !actEnded && !isExternal && launchEnabled,
      canFocus: isRunning && !isExternal && !hasHost && launchEnabled,
      canStop: active && launchEnabled,
      canReopen: terminal && !hasHost && launchEnabled,
    };
  });

  const compareDefault = (a, b) => {
    const ra = STATE_URGENCY[a.state] ?? 9;
    const rb = STATE_URGENCY[b.state] ?? 9;
    if (ra !== rb) return ra - rb;
    const tb = parseTimestampMs(b.mission.updated_at || b.mission.created_at) ?? 0;
    const ta = parseTimestampMs(a.mission.updated_at || a.mission.created_at) ?? 0;
    if (tb !== ta) return tb - ta;
    return a.id.localeCompare(b.id);
  };

  const orderIndex = new Map();
  if (Array.isArray(customOrder) && customOrder.length > 0) {
    dedupeStrings(customOrder).forEach((id, idx) => orderIndex.set(id, idx));
  }

  let tabs;
  if (orderIndex.size > 0) {
    const ordered = [];
    const unordered = [];
    for (const tab of models) {
      if (orderIndex.has(tab.id)) ordered.push(tab);
      else unordered.push(tab);
    }
    ordered.sort((a, b) => orderIndex.get(a.id) - orderIndex.get(b.id));
    unordered.sort(compareDefault);
    tabs = [...ordered, ...unordered];
  } else {
    tabs = [...models].sort(compareDefault);
  }

  const finishedPinnedCount = tabs.filter((t) => t.isTerminal && pinnedSet.has(t.id)).length;

  return {
    tabs,
    unattachedQuestions: unattached,
    finishedPinnedCount,
  };
}

export function reorderZenTabs(currentIds = [], fromId, toId, position = 'before') {
  const list = dedupeStrings(currentIds);
  const from = String(fromId || '').trim();
  const to = String(toId || '').trim();
  if (!from || !to || from === to) return list;
  const fromIdx = list.indexOf(from);
  if (fromIdx < 0 || !list.includes(to)) return list;

  const next = list.filter((id) => id !== from);
  const toIdx = next.indexOf(to);
  const insertIdx = position === 'after' ? toIdx + 1 : toIdx;
  next.splice(insertIdx, 0, from);
  return next;
}

export function moveZenTabByDelta(currentIds = [], activeId, delta) {
  const list = dedupeStrings(currentIds);
  const id = String(activeId || '').trim();
  if (!id || !Number.isFinite(delta) || delta === 0) return list;
  const idx = list.indexOf(id);
  if (idx < 0) return list;
  const targetIdx = Math.max(0, Math.min(list.length - 1, idx + Math.trunc(delta)));
  if (targetIdx === idx) return list;

  const next = [...list];
  next.splice(idx, 1);
  next.splice(targetIdx, 0, id);
  return next;
}

export function createNeovimChordState() {
  return { count: '', pendingG: false, updatedAt: 0 };
}

export function stepNeovimChord(chordState, key, nowMs = Date.now()) {
  const fresh = createNeovimChordState();
  const k = String(key ?? '');
  let cur = chordState && typeof chordState === 'object' ? chordState : fresh;

  if ((cur.pendingG || cur.count) && cur.updatedAt > 0 && nowMs - cur.updatedAt > ZEN_CHORD_TIMEOUT_MS) {
    cur = fresh;
  }

  if (cur.pendingG) {
    if (k === 't') {
      if (cur.count) {
        const index = Number.parseInt(cur.count, 10);
        return { nextState: fresh, action: { type: 'goto_tab', index }, pendingLabel: '' };
      }
      return { nextState: fresh, action: { type: 'next_tab' }, pendingLabel: '' };
    }
    if (k === 'T') return { nextState: fresh, action: { type: 'prev_tab' }, pendingLabel: '' };
    if (k === '0') return { nextState: fresh, action: { type: 'first_tab' }, pendingLabel: '' };
    if (k === '$') return { nextState: fresh, action: { type: 'last_tab' }, pendingLabel: '' };
    if (k === '<' || k === 'Tab') return { nextState: fresh, action: { type: 'last_visited_tab' }, pendingLabel: '' };
    if (k === 'c') return { nextState: fresh, action: { type: 'subview', view: 'chat' }, pendingLabel: '' };
    if (k === 's') return { nextState: fresh, action: { type: 'subview', view: 'stream' }, pendingLabel: '' };
    if (k === 'd') return { nextState: fresh, action: { type: 'subview', view: 'diff' }, pendingLabel: '' };
    if (k === 'x') return { nextState: fresh, action: { type: 'dismiss_tab' }, pendingLabel: '' };
    return { nextState: fresh, action: null, pendingLabel: '' };
  }

  if (!cur.count && k === '<') {
    return { nextState: fresh, action: { type: 'move_tab', delta: -1 }, pendingLabel: '' };
  }
  if (!cur.count && k === '>') {
    return { nextState: fresh, action: { type: 'move_tab', delta: 1 }, pendingLabel: '' };
  }

  if (k === 'g') {
    const nextState = { count: cur.count, pendingG: true, updatedAt: nowMs };
    return { nextState, action: null, pendingLabel: `${cur.count}g…` };
  }

  if (/^[1-9]$/.test(k) && !cur.count) {
    const nextState = { count: k, pendingG: false, updatedAt: nowMs };
    return { nextState, action: null, pendingLabel: `${k}…` };
  }

  return { nextState: fresh, action: null, pendingLabel: '' };
}

export function isToolGroupKind(kind) {
  return TOOL_GROUP_KINDS.has(String(kind || ''));
}

export function summarizeToolGroup(records = []) {
  const openByTool = new Map();
  let toolCount = 0;
  let commandCount = 0;
  let fileCount = 0;

  const tallyTool = (toolNorm) => {
    toolCount += 1;
    if (isShellToolName(toolNorm)) commandCount += 1;
    else if (isFileToolName(toolNorm)) fileCount += 1;
  };

  for (const rec of Array.isArray(records) ? records : []) {
    if (!rec) continue;
    const kind = String(rec.kind || '');
    if (kind === 'thinking') continue;
    const toolNorm = String(rec.tool || '').trim().toLowerCase();

    if (kind === 'tool_start') {
      openByTool.set(toolNorm, (openByTool.get(toolNorm) || 0) + 1);
      tallyTool(toolNorm);
    } else if (kind === 'tool_end' || kind === 'tool_failed') {
      const openCount = openByTool.get(toolNorm) || 0;
      if (openCount > 0) {
        openByTool.set(toolNorm, openCount - 1);
      } else {
        tallyTool(toolNorm);
      }
    }
  }

  return { toolCount, commandCount, fileCount };
}

export function groupTimelineRecords(records = []) {
  const out = [];
  let buf = [];

  const flush = () => {
    if (!buf.length) return;
    const stats = summarizeToolGroup(buf);
    out.push({
      kind: 'tool_group',
      records: buf,
      toolCount: stats.toolCount,
      commandCount: stats.commandCount,
      fileCount: stats.fileCount,
    });
    buf = [];
  };

  for (const rec of Array.isArray(records) ? records : []) {
    if (!rec) continue;
    if (isToolGroupKind(rec.kind)) {
      buf.push(rec);
    } else {
      flush();
      out.push({ kind: 'record', record: rec });
    }
  }
  flush();

  return out;
}

function extractVars(text) {
  const found = new Set();
  const str = String(text ?? '');
  TEMPLATE_VAR_RE.lastIndex = 0;
  let m;
  while ((m = TEMPLATE_VAR_RE.exec(str)) !== null) {
    found.add(m[1]);
  }
  return [...found];
}

function findFirstVarRange(text) {
  const str = String(text ?? '');
  TEMPLATE_VAR_RE.lastIndex = 0;
  const m = TEMPLATE_VAR_RE.exec(str);
  if (!m) return null;
  return [m.index, m.index + m[0].length];
}

export function buildCommandPickerItems({ orders = [], query = '', lang = 'en' } = {}) {
  const pl = lang === 'pl';
  const rawQ = String(query ?? '').trim().toLowerCase();
  const strippedQ = rawQ.startsWith('/') ? rawQ.slice(1).trim() : rawQ;

  const slash = [];
  for (const act of ZEN_SLASH_ACTIONS) {
    const subtitle = pl ? act.description.pl : act.description.en;
    const insertText = pl ? act.template.pl : act.template.en;
    const haystack = `${act.cmd} ${subtitle} ${insertText}`.toLowerCase();
    const matches =
      !rawQ ||
      rawQ === '/' ||
      (rawQ.startsWith('/') ? act.cmd.toLowerCase().includes(rawQ) : haystack.includes(rawQ));
    if (!matches) continue;
    slash.push({
      id: act.id,
      group: 'slash',
      label: act.cmd,
      subtitle,
      insertText,
      firstVarRange: findFirstVarRange(insertText),
    });
  }

  const orderItems = [];
  for (const ord of Array.isArray(orders) ? orders : []) {
    if (!ord) continue;
    const id = String(ord.id || '').trim();
    const name = String(ord.name || id || 'Order').trim();
    const role = String(ord.role || '').trim();
    const tags = Array.isArray(ord.tags) ? ord.tags.map((t) => String(t).trim()).filter(Boolean) : [];
    const prompt = String(ord.prompt ?? '');
    const vars = extractVars(prompt);

    const haystack = `${name} ${role} ${tags.join(' ')} ${prompt}`.toLowerCase();
    const matches = !strippedQ || haystack.includes(strippedQ);
    if (!matches) continue;

    const metaParts = [];
    if (role) metaParts.push(role);
    for (const tag of tags) metaParts.push(`#${tag}`);
    if (vars.length) metaParts.push(vars.map((v) => `{{${v}}}`).join(' '));
    const subtitle =
      metaParts.length > 0
        ? metaParts.join(' · ')
        : clipCommandText(prompt.split('\n', 1)[0] || '', 80);

    orderItems.push({
      id: id || name,
      group: 'order',
      label: name,
      subtitle,
      insertText: prompt,
      firstVarRange: findFirstVarRange(prompt),
    });
  }

  return { slash, orders: orderItems };
}
