/**
 * Modern HTTP + SSE + BroadcastChannel transport helpers using
 * AbortSignal.any(), AbortSignal.timeout(), and structured errors.
 * @module core/http
 */

export class ApiError extends Error {
  /**
   * @param {string} message
   * @param {{ status: number, code?: string, details?: unknown }} meta
   */
  constructor(message, { status, code = '', details = null }) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

/**
 * Combine an optional caller AbortSignal with a timeout signal using AbortSignal.any().
 * @param {AbortSignal | undefined} userSignal
 * @param {number} timeoutMs
 * @returns {AbortSignal | undefined}
 */
export function buildRequestSignal(userSignal, timeoutMs) {
  const signals = [];
  if (userSignal) {
    signals.push(userSignal);
  }
  if (timeoutMs > 0 && typeof AbortSignal !== 'undefined' && typeof AbortSignal.timeout === 'function') {
    signals.push(AbortSignal.timeout(timeoutMs));
  }
  if (signals.length === 0) {
    return undefined;
  }
  if (signals.length === 1) {
    return signals[0];
  }
  if (typeof AbortSignal.any === 'function') {
    return AbortSignal.any(signals);
  }
  return signals[0];
}

/**
 * Fetch JSON from agentink-service with timeout, AbortSignal composition, and typed ApiError.
 * @template T
 * @param {string} url
 * @param {{
 *   method?: string,
 *   body?: unknown,
 *   headers?: Record<string, string>,
 *   signal?: AbortSignal,
 *   timeoutMs?: number,
 *   fetchImpl?: typeof fetch,
 * }} [options]
 * @returns {Promise<T>}
 */
export async function apiRequest(url, options = {}) {
  const {
    method = 'GET',
    body,
    headers = {},
    signal,
    timeoutMs = 15000,
    fetchImpl = fetch,
  } = options;

  const finalHeaders = { ...headers };
  let serializedBody;
  if (body !== undefined) {
    if (body instanceof FormData || typeof body === 'string') {
      serializedBody = body;
    } else {
      finalHeaders['Content-Type'] ??= 'application/json';
      serializedBody = JSON.stringify(body);
    }
  } else if (method !== 'GET') {
    finalHeaders['Content-Type'] ??= 'application/json'; // the hub refuses a write without it
  }

  const res = await fetchImpl(url, {
    method,
    headers: finalHeaders,
    body: serializedBody,
    signal: buildRequestSignal(signal, timeoutMs),
  });

  const text = await res.text();
  let parsed = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = null;
    }
  }

  if (!res.ok) {
    const msg = (parsed && typeof parsed === 'object' && (parsed.error || parsed.message))
      || text.trim()
      || `HTTP ${res.status}`;
    const code = (parsed && typeof parsed === 'object' && typeof parsed.code === 'string') ? parsed.code : '';
    throw new ApiError(String(msg), { status: res.status, code, details: parsed });
  }

  return /** @type {T} */ (parsed);
}

/**
 * Cross-tab synchronization over BroadcastChannel with AbortSignal teardown
 * and graceful no-op fallback when unavailable.
 *
 * @template T
 * @param {string} channelName
 * @param {(payload: T) => void} onMessage
 * @param {{ signal?: AbortSignal }} [options]
 */
export function createTabSync(channelName, onMessage, options = {}) {
  if (typeof BroadcastChannel === 'undefined') {
    return {
      /** @param {T} _payload */
      post(_payload) {},
      close() {},
    };
  }
  const channel = new BroadcastChannel(channelName);
  const { signal } = options;
  const handler = (/** @type {MessageEvent<T>} */ event) => onMessage(event.data);
  channel.addEventListener('message', handler, signal ? { signal } : undefined);
  signal?.addEventListener('abort', () => channel.close(), { once: true });

  return {
    /** @param {T} payload */
    post(payload) {
      try {
        channel.postMessage(payload);
      } catch {
        // Channel already closed.
      }
    },
    close() {
      channel.close();
    },
  };
}
