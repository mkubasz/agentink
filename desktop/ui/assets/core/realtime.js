/**
 * Resilient, zero-dependency real-time SSE client with:
 * - SharedWorker multiplexing across tabs (with automatic direct EventSource fallback)
 * - Automatic resync on reconnect, tab visibility return, and network online
 * - Emergency fallback polling ONLY while disconnected (zero overhead when live)
 * @module core/realtime
 */

export const DEFAULT_HUB_EVENTS = [
  'QuestionAsked',
  'QuestionWithdrawn',
  'AnswerConfirmed',
  'AnswerBatchConfirmed',
  'AnswerDelivered',
  'DeliveryFailed',
  'InkReceived',
  'PagePublished',
  'SpecChanged',
  'SpecsRescanned',
  'spec_checks_changed',
  'ProjectRegistered',
  'ProjectModulesSet',
  'MissionQueued',
  'MissionLaunching',
  'MissionRunning',
  'MissionFinished',
  'MissionFailed',
  'MissionStopped',
  'MissionReopened',
  'MissionRequeued',
  'MissionEndConfirmed',
  'MissionWorktreeRemoved',
  'MissionPrepStarted',
  'MissionPrepFinished',
  'MissionPrepFailed',
  'MissionStateChanged',
  'MissionRuntimeUpdated',
  'MissionBranchChanged',
  'WorkflowUpdated',
  'ReviewCommentPut',
  'ReviewCommentRemoved',
  'ReviewFinished',
  'ReviewDelivered',
  'ReviewDeliveryFailed',
  'ScoutExpeditionCreated',
  'ScoutExpeditionLaunched',
  'ScoutExpeditionStopped',
  'ScoutWaypointUpdated',
  'VillageLayoutUpdated',
  'WorldSelected',
  'KnowledgeUpdated',
  'OrdersUpdated',
  'improve_changed',
];

// After an answer other than 200 (a hub that is down, a session that ended) the browser gives up
// on the stream; the client opens the next one, each time after twice the wait, so that a tab left
// signed out does not ask for ever at full speed. Same delays as in sse-worker.js.
const REOPEN_MS = 5000;
const REOPEN_MAX_MS = 60_000;
const CLOSED = 2; // EventSource.CLOSED

/**
 * Create a self-healing real-time hub event client.
 *
 * @param {{
 *   url?: string,
 *   workerUrl?: string,
 *   eventTypes?: string[],
 *   fallbackIntervalMs?: number,
 *   visibilityResyncCooldownMs?: number,
 *   onStatus?: (status: 'connecting' | 'live' | 'reconnecting') => void,
 *   onResync?: (reason: 'reconnect' | 'visibility' | 'online' | 'fallback') => void,
 *   signal?: AbortSignal,
 *   SharedWorkerImpl?: typeof SharedWorker | null,
 *   EventSourceImpl?: typeof EventSource | null,
 * }} [options]
 */
export function createRealtimeClient(options = {}) {
  const {
    url = '/v1/events',
    workerUrl = '/assets/core/sse-worker.js',
    eventTypes = DEFAULT_HUB_EVENTS,
    fallbackIntervalMs = 10000,
    visibilityResyncCooldownMs = 2000,
    onStatus = () => {},
    onResync = () => {},
    signal,
    SharedWorkerImpl = typeof SharedWorker !== 'undefined' ? SharedWorker : null,
    EventSourceImpl = typeof EventSource !== 'undefined' ? EventSource : null,
  } = options;

  const target = new EventTarget();
  const internalAC = new AbortController();
  const combinedSignal = signal && typeof AbortSignal.any === 'function'
    ? AbortSignal.any([signal, internalAC.signal])
    : (signal || internalAC.signal);

  /** @type {'connecting' | 'live' | 'reconnecting'} */
  let status = 'connecting';
  let lastVisibilityResync = 0;
  /** @type {ReturnType<typeof setInterval> | null} */
  let fallbackTimer = null;
  /** @type {EventSource | null} */
  let directSource = null;
  /** @type {ReturnType<typeof setTimeout> | null} */
  let reopenTimer = null;
  let reopenMs = REOPEN_MS;
  /** @type {MessagePort | null} */
  let workerPort = null;

  function stopFallbackPolling() {
    if (fallbackTimer !== null) {
      clearInterval(fallbackTimer);
      fallbackTimer = null;
    }
  }

  function startFallbackPolling() {
    if (fallbackTimer !== null || fallbackIntervalMs <= 0 || combinedSignal.aborted) {
      return;
    }
    fallbackTimer = setInterval(() => {
      if (combinedSignal.aborted) {
        stopFallbackPolling();
        return;
      }
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') {
        return;
      }
      onResync('fallback');
    }, fallbackIntervalMs);
  }

  /** @param {'connecting' | 'live' | 'reconnecting'} next */
  function handleStatus(next) {
    const prev = status;
    status = next;
    onStatus(next);

    if (next === 'live') {
      stopFallbackPolling();
      // The first stream too: a panel opened while the hub was down has loaded nothing yet.
      if (prev === 'reconnecting') {
        onResync('reconnect');
      }
    } else if (next === 'reconnecting') {
      startFallbackPolling();
    }
  }

  /**
   * @param {string} type
   * @param {string} data
   */
  function emitHubEvent(type, data) {
    const ev = new MessageEvent(type, { data });
    target.dispatchEvent(ev);
  }

  function connectDirect() {
    if (!EventSourceImpl || combinedSignal.aborted) {
      return;
    }
    const source = new EventSourceImpl(url);
    directSource = source;
    source.onopen = () => {
      reopenMs = REOPEN_MS;
      handleStatus('live');
    };
    source.onerror = () => {
      handleStatus('reconnecting');
      if (source.readyState === CLOSED && !combinedSignal.aborted) {
        directSource = null;
        reopenTimer = setTimeout(connectDirect, reopenMs);
        reopenMs = Math.min(reopenMs * 2, REOPEN_MAX_MS);
      }
    };
    for (const type of eventTypes) {
      source.addEventListener(type, (e) => {
        emitHubEvent(type, /** @type {MessageEvent} */ (e).data ?? '');
      });
    }
  }

  function connectWorker() {
    if (!SharedWorkerImpl || !workerUrl) {
      return false;
    }
    try {
      const worker = new SharedWorkerImpl(workerUrl, { type: 'module', name: 'agentink-sse' });
      const port = worker.port;
      workerPort = port;
      port.onmessage = (event) => {
        const msg = event.data;
        if (!msg || typeof msg !== 'object') return;
        if (msg.kind === 'status') {
          handleStatus(msg.status);
        } else if (msg.kind === 'event' && typeof msg.type === 'string') {
          emitHubEvent(msg.type, typeof msg.data === 'string' ? msg.data : '');
        }
      };
      worker.onerror = () => {
        // Fall back transparently to direct EventSource if SharedWorker fails.
        if (workerPort) {
          try {
            workerPort.close();
          } catch {
            // ignore
          }
          workerPort = null;
        }
        if (!directSource && !combinedSignal.aborted) {
          connectDirect();
        }
      };
      port.start();
      port.postMessage({ kind: 'init', url });
      return true;
    } catch {
      return false;
    }
  }

  if (!connectWorker()) {
    connectDirect();
  }

  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState !== 'visible') return;
      const now = Date.now();
      if (now - lastVisibilityResync < visibilityResyncCooldownMs) return;
      lastVisibilityResync = now;
      onResync('visibility');
    }, { signal: combinedSignal });
  }

  if (typeof window !== 'undefined') {
    window.addEventListener('online', () => {
      onResync('online');
    }, { signal: combinedSignal });

    window.addEventListener('pagehide', () => {
      close();
    }, { signal: combinedSignal });
  }

  function close() {
    stopFallbackPolling();
    clearTimeout(reopenTimer);
    if (workerPort) {
      try {
        workerPort.postMessage({ kind: 'disconnect' });
        workerPort.close();
      } catch {
        // ignore
      }
      workerPort = null;
    }
    if (directSource) {
      directSource.close();
      directSource = null;
    }
    if (!internalAC.signal.aborted) {
      internalAC.abort();
    }
  }

  if (signal) {
    signal.addEventListener('abort', close, { once: true });
  }

  return {
    /**
     * @param {string} type
     * @param {EventListenerOrEventListenerObject} listener
     * @param {boolean | AddEventListenerOptions} [opts]
     */
    addEventListener(type, listener, opts) {
      target.addEventListener(type, listener, opts);
    },
    /**
     * @param {string} type
     * @param {EventListenerOrEventListenerObject} listener
     * @param {boolean | EventListenerOptions} [opts]
     */
    removeEventListener(type, listener, opts) {
      target.removeEventListener(type, listener, opts);
    },
    getStatus() {
      return status;
    },
    close,
  };
}
