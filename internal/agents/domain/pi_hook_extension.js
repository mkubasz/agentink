// agentink-managed-pi-hook
import { spawn } from "node:child_process";

const FALLBACK_INK_BIN = "__AGENTINK_FALLBACK_INK_BIN__";
const GUARD = Symbol.for("agentink.pi.hook.registered");
const QUEUE_STATE = Symbol.for("agentink.pi.hook.queue");
const MAX_QUEUE = 64;
const HOOK_KILL_MS = 1200;
const SHUTDOWN_FLUSH_MS = 4000;
const MAX_TEXT_CHARS = 300000;
const MAX_TOOL_ARGS = 256;

function resolveInkBin() {
  const fromEnv = (process.env.AGENTINK_BIN || "").trim();
  return fromEnv || FALLBACK_INK_BIN;
}

function clipText(text) {
  if (typeof text !== "string" || text.length <= MAX_TEXT_CHARS) {
    return text;
  }
  const half = Math.floor(MAX_TEXT_CHARS / 2);
  return text.slice(0, half) + "\n...[clipped]...\n" + text.slice(text.length - half);
}

function extractTextContent(content) {
  if (typeof content === "string") {
    return clipText(content.trim());
  }
  if (!Array.isArray(content)) {
    return "";
  }
  const parts = [];
  for (const block of content) {
    if (!block || typeof block !== "object") {
      continue;
    }
    if (block.type === "text" && typeof block.text === "string" && block.text.length > 0) {
      parts.push(block.text);
    } else if (block.type === "image") {
      parts.push("[image: " + (block.mimeType || "binary") + "]");
    }
  }
  return clipText(parts.join("\n").trim());
}

function extractThinking(content) {
  if (!Array.isArray(content)) {
    return "";
  }
  const parts = [];
  for (const block of content) {
    if (block && block.type === "thinking" && !block.redacted && typeof block.thinking === "string" && block.thinking.trim()) {
      parts.push(block.thinking.trim());
    }
  }
  return clipText(parts.join("\n\n"));
}

function hasToolCall(content) {
  return Array.isArray(content) && content.some((block) => block && block.type === "toolCall");
}

function sanitizeValue(val, depth = 0) {
  if (val == null || typeof val === "boolean" || typeof val === "number") {
    return val;
  }
  if (typeof val === "string") {
    return clipText(val);
  }
  if (depth >= 4) {
    return "[nested]";
  }
  if (Array.isArray(val)) {
    return val.slice(0, 64).map((item) => sanitizeValue(item, depth + 1));
  }
  if (typeof val === "object") {
    if (val.type === "image" && typeof val.data === "string") {
      return { type: "image", mimeType: val.mimeType || "binary" };
    }
    const out = {};
    let count = 0;
    for (const [k, v] of Object.entries(val)) {
      if (count >= 64) {
        break;
      }
      out[k] = sanitizeValue(v, depth + 1);
      count++;
    }
    return out;
  }
  return String(val);
}

function extractToolOutput(result) {
  if (result == null) {
    return "";
  }
  if (typeof result === "string") {
    return clipText(result);
  }
  if (typeof result === "object") {
    if (Array.isArray(result.content)) {
      const text = extractTextContent(result.content);
      if (text) {
        return text;
      }
      if (result.details !== undefined) {
        return sanitizeValue(result.details);
      }
      return "";
    }
    return sanitizeValue(result);
  }
  return clipText(String(result));
}

function buildMeta(ctx) {
  let sessionId = "";
  let cwd = "";
  let model = "";
  try {
    sessionId = ctx?.sessionManager?.getSessionId?.() || "";
  } catch {}
  try {
    cwd = ctx?.cwd || ctx?.sessionManager?.getCwd?.() || "";
  } catch {}
  try {
    if (ctx?.model) {
      model = ctx.model.provider && ctx.model.id
        ? ctx.model.provider + "/" + ctx.model.id
        : (ctx.model.id || "");
    }
  } catch {}
  return { session_id: sessionId, cwd, model };
}

function runHookOnce(payloadJson) {
  return new Promise((resolve) => {
    let settled = false;
    const finish = () => {
      if (!settled) {
        settled = true;
        resolve();
      }
    };
    let child;
    try {
      child = spawn(resolveInkBin(), ["hook", "pi"], {
        stdio: ["pipe", "ignore", "ignore"],
        windowsHide: true,
      });
    } catch {
      finish();
      return;
    }

    const timer = setTimeout(() => {
      try {
        child.kill("SIGKILL");
      } catch {}
      finish();
    }, HOOK_KILL_MS);
    if (typeof timer.unref === "function") {
      timer.unref();
    }

    const done = () => {
      clearTimeout(timer);
      finish();
    };

    child.once("error", done);
    child.once("close", done);

    try {
      if (child.stdin) {
        child.stdin.on("error", () => {});
        child.stdin.end(payloadJson);
      }
    } catch {
      done();
    }
  });
}

export default function (pi) {
  if (!pi || typeof pi.on !== "function") {
    return;
  }
  // pi gives each extension its own `pi.events` wrapper, so the guard sits on
  // globalThis: the hook installed globally and the one a managed launch
  // passes with --extension load in one process, and only the first reports
  // (INK-15: every event reached the hub twice).
  if (globalThis[GUARD]) {
    return;
  }
  globalThis[GUARD] = true;

  // Share one serialized FIFO delivery queue across reloads on globalThis so
  // a reloaded extension never spawns a parallel drain loop or reorders events.
  if (!globalThis[QUEUE_STATE]) {
    globalThis[QUEUE_STATE] = {
      queue: [],
      draining: false,
      drainPromise: Promise.resolve(),
    };
  }
  const qState = globalThis[QUEUE_STATE];
  const toolArgs = new Map();
  // pendingText is the text of the last assistant message without tool
  // calls, not yet sent: the turn's reply, sent on agent_settled as turn_end.
  // A message with tool calls is sent at once as assistant_message.
  let pendingText = "";
  let lastText = "";

  function drain() {
    if (qState.draining) {
      return qState.drainPromise;
    }
    qState.draining = true;
    qState.drainPromise = (async () => {
      try {
        while (qState.queue.length > 0) {
          const next = qState.queue.shift();
          try {
            await runHookOnce(next);
          } catch {}
        }
      } finally {
        qState.draining = false;
      }
    })();
    return qState.drainPromise;
  }

  function enqueue(payload) {
    let encoded;
    try {
      encoded = JSON.stringify(payload);
    } catch {
      return;
    }
    if (qState.queue.length >= MAX_QUEUE) {
      qState.queue.shift();
    }
    qState.queue.push(encoded);
    void drain();
  }

  function flush(timeoutMs) {
    return Promise.race([
      drain(),
      new Promise((resolve) => {
        const t = setTimeout(resolve, timeoutMs);
        if (typeof t.unref === "function") {
          t.unref();
        }
      }),
    ]);
  }

  pi.on("session_start", (event, ctx) => {
    try {
      enqueue({
        ...buildMeta(ctx),
        event: "session_start",
        reason: event?.reason || "startup",
      });
    } catch {}
  });

  pi.on("input", (event, ctx) => {
    try {
      if (event?.source === "extension") {
        return;
      }
      const text = typeof event?.text === "string" ? event.text.trim() : "";
      if (!text) {
        return;
      }
      pendingText = "";
      lastText = "";
      enqueue({
        ...buildMeta(ctx),
        event: "user_prompt",
        prompt: clipText(text),
      });
    } catch {}
  });

  pi.on("tool_execution_start", (event, ctx) => {
    try {
      const id = event?.toolCallId || "";
      const input = sanitizeValue(event?.args);
      if (id) {
        if (toolArgs.size >= MAX_TOOL_ARGS) {
          const oldest = toolArgs.keys().next().value;
          if (oldest !== undefined) {
            toolArgs.delete(oldest);
          }
        }
        toolArgs.set(id, input);
      }
      enqueue({
        ...buildMeta(ctx),
        event: "tool_start",
        tool_call_id: id,
        tool_name: event?.toolName || "",
        tool_input: input,
        parent_tool_call_id: event?.parentToolCallId || "",
      });
    } catch {}
  });

  pi.on("tool_execution_end", (event, ctx) => {
    try {
      const id = event?.toolCallId || "";
      const input = id ? toolArgs.get(id) : undefined;
      if (id) {
        toolArgs.delete(id);
      }
      enqueue({
        ...buildMeta(ctx),
        event: "tool_end",
        tool_call_id: id,
        tool_name: event?.toolName || "",
        tool_input: input,
        tool_output: extractToolOutput(event?.result),
        is_error: Boolean(event?.isError),
        parent_tool_call_id: event?.parentToolCallId || "",
      });
    } catch {}
  });

  pi.on("message_end", (event, ctx) => {
    try {
      const message = event?.message;
      if (message?.role !== "assistant") {
        return;
      }
      const meta = buildMeta(ctx);
      if (pendingText) {
        enqueue({ ...meta, event: "assistant_message", text: pendingText });
        pendingText = "";
      }
      const thinking = extractThinking(message.content);
      if (thinking) {
        enqueue({ ...meta, event: "thinking", text: thinking });
      }
      const text = extractTextContent(message.content);
      if (!text) {
        return;
      }
      lastText = text;
      if (hasToolCall(message.content)) {
        enqueue({ ...meta, event: "assistant_message", text });
      } else {
        pendingText = text;
      }
    } catch {}
  });

  pi.on("agent_settled", (event, ctx) => {
    try {
      const reply = pendingText || lastText;
      pendingText = "";
      lastText = "";
      enqueue({
        ...buildMeta(ctx),
        event: "agent_settled",
        last_assistant_message: reply,
        aborted: Boolean(event?.aborted),
      });
    } catch {}
  });

  pi.on("ui_prompt_start", (event, ctx) => {
    try {
      enqueue({
        ...buildMeta(ctx),
        event: "ui_prompt_start",
        prompt_kind: event?.kind || "prompt",
        title: typeof event?.title === "string" ? event.title : "",
      });
    } catch {}
  });

  pi.on("ui_prompt_end", (event, ctx) => {
    try {
      enqueue({
        ...buildMeta(ctx),
        event: "ui_prompt_end",
        prompt_kind: event?.kind || "prompt",
        title: typeof event?.title === "string" ? event.title : "",
      });
    } catch {}
  });

  pi.on("session_shutdown", async (event, ctx) => {
    try {
      toolArgs.clear();
      delete globalThis[GUARD];
      if (event?.reason !== "reload") {
        enqueue({
          ...buildMeta(ctx),
          event: "session_shutdown",
          reason: event?.reason || "quit",
        });
      }
      await flush(SHUTDOWN_FLUSH_MS);
    } catch {}
  });
}
