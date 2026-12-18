// agentink-managed-pi-hook
import { spawn } from "node:child_process";

const FALLBACK_INK_BIN = "__AGENTINK_FALLBACK_INK_BIN__";
const GUARD = Symbol.for("agentink.pi.hook.registered");
const MAX_QUEUE = 64;
const HOOK_KILL_MS = 1200;
const SHUTDOWN_FLUSH_MS = 500;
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
  if (pi.events && pi.events[GUARD]) {
    return;
  }
  if (pi.events) {
    pi.events[GUARD] = true;
  }

  const queue = [];
  let draining = false;
  let drainPromise = Promise.resolve();
  const toolArgs = new Map();
  let lastAssistantText = "";

  function drain() {
    if (draining) {
      return drainPromise;
    }
    draining = true;
    drainPromise = (async () => {
      while (queue.length > 0) {
        const next = queue.shift();
        try {
          await runHookOnce(next);
        } catch {}
      }
      draining = false;
    })();
    return drainPromise;
  }

  function enqueue(payload) {
    let encoded;
    try {
      encoded = JSON.stringify(payload);
    } catch {
      return;
    }
    if (queue.length >= MAX_QUEUE) {
      queue.shift();
    }
    queue.push(encoded);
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
      lastAssistantText = "";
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

  pi.on("turn_end", (event) => {
    try {
      if (event?.message?.role === "assistant") {
        const text = extractTextContent(event.message.content);
        if (text) {
          lastAssistantText = text;
        }
      }
    } catch {}
  });

  pi.on("message_end", (event) => {
    try {
      if (event?.message?.role === "assistant") {
        const text = extractTextContent(event.message.content);
        if (text) {
          lastAssistantText = text;
        }
      }
    } catch {}
  });

  pi.on("agent_settled", (event, ctx) => {
    try {
      const reply = lastAssistantText;
      lastAssistantText = "";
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
      if (pi.events) {
        delete pi.events[GUARD];
      }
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
