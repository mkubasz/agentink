/* AgentInk — Provider-Agnostic Estate Steward Agent Loop, Attempt Ledger,
 * Tool-Arg Salvage, and Ask/Autonomous Permission Controller.
 * Modeled after OTee's UI agent loop + permissions service, adapted for
 * AgentInk's SSE proxy (/v1/steward/chat) and zero-build strict CSP.
 */

const MAX_ITERATIONS_DEFAULT = 15;
const NO_PROGRESS_LIMIT = 3;
const REFUSAL_BLOCK_THRESHOLD = 2;

export const DECLINED_TOOL_ERROR =
  'The owner declined this action. Do not retry it and do not attempt the same change another way — tell the owner what you would have done instead.';

/**
 * Tracks repeated refused calls and no-progress loops so lightweight/cheap
 * models never spin endlessly on bad arguments.
 */
export class AttemptLedger {
  constructor() {
    this.refusals = new Map();
    this.completed = new Set();
    this.lastProgressIteration = 0;
  }

  keyOf(name, args) {
    let serialized = '';
    try {
      serialized = JSON.stringify(args ?? {});
    } catch {
      serialized = String(args);
    }
    return `${name}::${serialized}`;
  }

  blocked(name, args) {
    const rec = this.refusals.get(this.keyOf(name, args));
    if (rec && rec.count >= REFUSAL_BLOCK_THRESHOLD) {
      return rec;
    }
    return null;
  }

  recordRefusal(name, args, error) {
    const k = this.keyOf(name, args);
    const prev = this.refusals.get(k);
    if (prev) {
      prev.count += 1;
      prev.error = error;
    } else {
      this.refusals.set(k, { count: 1, error });
    }
  }

  noteCallCompleted(name, args) {
    const k = this.keyOf(name, args);
    const first = !this.completed.has(k);
    this.completed.add(k);
    return first;
  }

  noteProgress(iteration) {
    this.lastProgressIteration = iteration;
  }

  iterationsWithoutProgress(iteration) {
    return iteration - this.lastProgressIteration;
  }
}

/**
 * Rescues the first balanced JSON object from a truncated or noisy tool-argument string.
 */
export function salvageFirstJsonObject(raw) {
  if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
    return { ok: true, value: raw };
  }
  const str = String(raw ?? '').trim();
  if (!str) return { ok: true, value: {} };
  try {
    const parsed = JSON.parse(str);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return { ok: true, value: parsed };
    }
  } catch {
    // Fall through to balanced-brace salvage.
  }

  const start = str.indexOf('{');
  if (start < 0) return { ok: false, value: {} };

  let depth = 0;
  let inString = false;
  let escaped = false;
  for (let i = start; i < str.length; i += 1) {
    const ch = str[i];
    if (escaped) {
      escaped = false;
      continue;
    }
    if (ch === '\\' && inString) {
      escaped = true;
      continue;
    }
    if (ch === '"') {
      inString = !inString;
      continue;
    }
    if (inString) continue;
    if (ch === '{') depth += 1;
    else if (ch === '}') {
      depth -= 1;
      if (depth === 0) {
        try {
          const parsed = JSON.parse(str.slice(start, i + 1));
          if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
            return { ok: true, value: parsed };
          }
        } catch {
          return { ok: false, value: {} };
        }
      }
    }
  }
  return { ok: false, value: {} };
}

/**
 * Permission gate for mutating AgentInk API tools ("ask" vs "autonomous").
 */
export class StewardPermissions {
  constructor(initialMode = 'ask', onChange = null) {
    this.mode = initialMode === 'autonomous' ? 'autonomous' : 'ask';
    this.onChange = onChange;
    this.resolvers = new Map();
    this.records = new Map();
    this.conversationGrants = new Set();
    this.runDenials = new Set();
  }

  setMode(mode) {
    this.mode = mode === 'autonomous' ? 'autonomous' : 'ask';
    if (this.mode === 'autonomous') this.runDenials.clear();
    if (this.onChange) this.onChange();
  }

  beginRun() {
    this.runDenials.clear();
  }

  recordFor(callId) {
    return this.records.get(callId) || null;
  }

  requestApproval(callId, toolName, summary) {
    if (this.runDenials.has(toolName)) {
      this.records.set(callId, { callId, toolName, summary, outcome: 'denied' });
      if (this.onChange) this.onChange();
      return Promise.resolve(false);
    }
    if (this.mode === 'autonomous') {
      this.records.set(callId, { callId, toolName, summary, outcome: 'auto' });
      if (this.onChange) this.onChange();
      return Promise.resolve(true);
    }
    if (this.conversationGrants.has(toolName)) {
      this.records.set(callId, { callId, toolName, summary, outcome: 'granted' });
      if (this.onChange) this.onChange();
      return Promise.resolve(true);
    }

    this.records.set(callId, { callId, toolName, summary, outcome: null });
    if (this.onChange) this.onChange();

    return new Promise((resolve) => {
      this.resolvers.set(callId, (outcome) => {
        const rec = this.records.get(callId);
        if (rec) rec.outcome = outcome;
        this.resolvers.delete(callId);
        if (this.onChange) this.onChange();
        resolve(outcome !== 'denied');
      });
    });
  }

  approve(callId) {
    const fn = this.resolvers.get(callId);
    if (fn) fn('approved');
  }

  deny(callId) {
    const rec = this.records.get(callId);
    if (rec) this.runDenials.add(rec.toolName);
    const fn = this.resolvers.get(callId);
    if (fn) fn('denied');
  }

  allowForConversation(callId) {
    const rec = this.records.get(callId);
    if (rec) {
      this.conversationGrants.add(rec.toolName);
      this.runDenials.delete(rec.toolName);
    }
    const fn = this.resolvers.get(callId);
    if (fn) fn('granted');
  }

  cancelPending() {
    for (const [id, resolve] of Array.from(this.resolvers.entries())) {
      resolve('denied');
      this.resolvers.delete(id);
    }
    this.runDenials.clear();
  }

  resetConversation() {
    this.cancelPending();
    this.conversationGrants.clear();
    this.records.clear();
    if (this.onChange) this.onChange();
  }
}

/**
 * Calls POST /v1/steward/chat and streams normalized StewardStreamChunk events.
 */
export async function streamStewardInference({
  sessionId,
  providerId,
  model,
  effort,
  temperature,
  systemPrompt,
  messages,
  deltaMessages,
  tools,
  signal,
  onChunk,
}) {
  const payload = {
    provider_id: providerId || '',
    model: model || '',
    effort: effort || '',
    temperature,
    system_prompt: systemPrompt || '',
    messages,
    tools,
  };
  if (sessionId) {
    payload.session_id = sessionId;
  }
  if (Array.isArray(deltaMessages) && deltaMessages.length > 0) {
    payload.delta_messages = deltaMessages;
  }

  const res = await fetch('/v1/steward/chat', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    signal,
    body: JSON.stringify(payload),
  });

  if (!res.ok) {
    let errText = `HTTP ${res.status}`;
    try {
      const parsed = await res.json();
      if (parsed && parsed.error) errText = parsed.error;
    } catch {
      const raw = await res.text().catch(() => '');
      if (raw) errText = raw.slice(0, 300);
    }
    const err = new Error(errText);
    err.status = res.status;
    throw err;
  }

  if (!res.body) {
    throw new Error('Steward response stream is empty.');
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';

  const processLine = (rawLine) => {
    const line = rawLine.trim();
    if (!line.startsWith('data:')) return;
    const payload = line.slice(5).trim();
    if (!payload || payload === '[DONE]') return;
    let chunk;
    try {
      chunk = JSON.parse(payload);
    } catch {
      return;
    }
    onChunk(chunk);
    if (chunk.type === 'error') {
      throw new Error(chunk.error || 'Inference error');
    }
  };

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split('\n');
      buffer = lines.pop() ?? '';

      for (const rawLine of lines) {
        processLine(rawLine);
      }
    }
    buffer += decoder.decode();
    if (buffer.trim()) {
      for (const rawLine of buffer.split('\n')) {
        processLine(rawLine);
      }
    }
  } finally {
    reader.releaseLock();
  }
}

/**
 * Runs a full multi-step ReAct Steward turn with tool batching, permission
 * gating, write-failure halt, attempt ledger, and no-progress stopping.
 */
export async function runStewardTurn({
  sessionId = '',
  bootstrapped = false,
  onBootstrapped = null,
  task,
  history,
  systemPrompt,
  contextSnapshot,
  tools,
  providerId,
  model,
  effort,
  temperature,
  maxIterations = MAX_ITERATIONS_DEFAULT,
  permissions,
  executeTool,
  isWriteTool,
  describeTool,
  signal,
  onEvent,
}) {
  const ledger = new AttemptLedger();
  permissions.beginRun();

  const toolSchemas = tools.map((t) => ({
    name: t.name,
    description: t.description,
    parameters: t.parameters,
  }));

  const turnMessages = [];
  let finalText = '';
  let stopped = 'done';
  let isWarmBootstrapped = Boolean(bootstrapped);
  let pendingDelta = isWarmBootstrapped ? [{ role: 'user', content: task }] : null;

  for (let iteration = 0; iteration < maxIterations; iteration += 1) {
    if (signal?.aborted) {
      stopped = 'aborted';
      break;
    }

    const requestMessages = [
      ...(contextSnapshot ? [{ role: 'user', content: contextSnapshot }] : []),
      ...history,
      { role: 'user', content: task },
      ...turnMessages,
    ];

    let text = '';
    let sessionMode = '';
    const calls = [];
    try {
      await streamStewardInference({
        sessionId,
        providerId,
        model,
        effort,
        temperature,
        systemPrompt,
        messages: requestMessages,
        deltaMessages: sessionId && isWarmBootstrapped ? pendingDelta : undefined,
        tools: toolSchemas,
        signal,
        onChunk: (chunk) => {
          if (chunk.type === 'text_delta' && chunk.text) {
            text += chunk.text;
            onEvent({ type: 'text_delta', text: chunk.text });
          } else if (chunk.type === 'thinking_delta' && chunk.text) {
            onEvent({ type: 'thinking_delta', text: chunk.text });
          } else if (chunk.type === 'tool_use_start' && chunk.tool_call) {
            onEvent({ type: 'tool_use_start', call: chunk.tool_call });
          } else if (chunk.type === 'tool_use_end' && chunk.tool_call) {
            calls.push(chunk.tool_call);
          } else if (chunk.type === 'done' && typeof chunk.session_mode === 'string') {
            sessionMode = chunk.session_mode;
          }
        },
      });
    } catch (err) {
      if (signal?.aborted || err?.name === 'AbortError') {
        stopped = 'aborted';
        break;
      }
      const message = err instanceof Error ? err.message : String(err);
      onEvent({ type: 'error', error: message, status: err?.status || 0 });
      return { finalText: text || `Inference failed: ${message}`, stopped: 'error', turnMessages, bootstrapped: isWarmBootstrapped };
    }

    if (sessionId) {
      isWarmBootstrapped = sessionMode !== 'oneshot';
      if (typeof onBootstrapped === 'function') onBootstrapped(isWarmBootstrapped);
    }

    onEvent({ type: 'assistant_message', text, toolCalls: calls });
    turnMessages.push({
      role: 'assistant',
      content: text,
      tool_calls: calls.length ? calls : undefined,
    });

    if (!calls.length) {
      finalText = text;
      stopped = 'done';
      break;
    }

    const toolDeltaStart = turnMessages.length;
    let batchHalted = false;
    for (const rawCall of calls) {
      if (signal?.aborted) {
        stopped = 'aborted';
        break;
      }

      const callId = rawCall.id || `call_${iteration}_${Math.random().toString(36).slice(2, 7)}`;
      const salvaged = salvageFirstJsonObject(rawCall.arguments);
      const args = salvaged.value;
      const call = { id: callId, name: rawCall.name, arguments: args };
      const writeOp = isWriteTool(call.name);
      const summary = describeTool(call.name, args);

      if (batchHalted) {
        const skipped = { success: false, error: 'Skipped: an earlier write in this batch failed.' };
        turnMessages.push({ role: 'tool', tool_call_id: callId, content: JSON.stringify(skipped) });
        onEvent({ type: 'tool_result', call, summary, result: skipped });
        continue;
      }

      if (!salvaged.ok) {
        const badArgs = { success: false, error: 'Tool arguments were malformed JSON. Re-issue with valid JSON.' };
        turnMessages.push({ role: 'tool', tool_call_id: callId, content: JSON.stringify(badArgs) });
        onEvent({ type: 'tool_result', call, summary, result: badArgs });
        if (writeOp) batchHalted = true;
        continue;
      }

      const blockedBy = ledger.blocked(call.name, args);
      if (blockedBy) {
        const blockedRes = {
          success: false,
          error: `Blocked: this exact call already failed ${blockedBy.count} times (${blockedBy.error}). Change arguments or explain the issue.`,
        };
        turnMessages.push({ role: 'tool', tool_call_id: callId, content: JSON.stringify(blockedRes) });
        onEvent({ type: 'tool_result', call, summary, result: blockedRes });
        continue;
      }

      onEvent({ type: 'tool_start', call, summary, writeOp });

      if (writeOp) {
        const approved = await permissions.requestApproval(callId, call.name, summary);
        if (!approved) {
          const declined = { success: false, error: DECLINED_TOOL_ERROR, declined: true };
          turnMessages.push({ role: 'tool', tool_call_id: callId, content: JSON.stringify(declined) });
          onEvent({ type: 'tool_result', call, summary, result: declined });
          batchHalted = true;
          continue;
        }
      }

      let result;
      try {
        result = await executeTool(call);
      } catch (err) {
        result = { success: false, error: err instanceof Error ? err.message : String(err) };
      }

      turnMessages.push({ role: 'tool', tool_call_id: callId, content: JSON.stringify(result) });
      onEvent({ type: 'tool_result', call, summary, result });

      if (result.success) {
        const firstTime = ledger.noteCallCompleted(call.name, args);
        if (writeOp || firstTime) ledger.noteProgress(iteration + 1);
      } else {
        ledger.recordRefusal(call.name, args, result.error || 'failed');
        if (writeOp) batchHalted = true;
      }
    }

    if (stopped === 'aborted') break;

    pendingDelta = turnMessages.slice(toolDeltaStart);

    if (ledger.iterationsWithoutProgress(iteration + 1) >= NO_PROGRESS_LIMIT) {
      finalText = text;
      stopped = 'no-progress';
      break;
    }

    if (iteration === maxIterations - 1) {
      finalText = text;
      stopped = 'budget';
    }
  }

  return { finalText, stopped, turnMessages, bootstrapped: isWarmBootstrapped };
}
