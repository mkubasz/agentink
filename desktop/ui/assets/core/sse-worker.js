/**
 * SharedWorker holding a single EventSource('/v1/events') connection across
 * all open AgentInk browser tabs so multi-tab usage never exhausts the
 * browser's per-origin connection pool.
 * @module core/sse-worker
 */

const EVENT_TYPES = [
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

/** @type {Set<MessagePort>} */
const ports = new Set();

/** @type {EventSource | null} */
let es = null;
/** @type {'connecting' | 'live' | 'reconnecting'} */
let currentStatus = 'connecting';
let sseUrl = '/v1/events';

// After an answer other than 200 (a hub that is down, a session that ended) the browser gives up
// on the stream; the next one is opened here, each time after twice the wait. Same delays as in
// realtime.js.
const REOPEN_MS = 5000;
const REOPEN_MAX_MS = 60_000;
const CLOSED = 2; // EventSource.CLOSED
/** @type {ReturnType<typeof setTimeout> | null} */
let reopenTimer = null;
let reopenMs = REOPEN_MS;

/** @param {unknown} payload */
function broadcast(payload) {
  for (const port of ports) {
    try {
      port.postMessage(payload);
    } catch {
      ports.delete(port);
    }
  }
}

function setStatus(next) {
  if (currentStatus === next) return;
  currentStatus = next;
  broadcast({ kind: 'status', status: next });
}

function ensureSource(url) {
  if (url && url !== sseUrl && es) {
    es.close();
    es = null;
    currentStatus = 'connecting';
  }
  if (url) {
    sseUrl = url;
  }
  if (!es) openSource();
}

function openSource() {
  clearTimeout(reopenTimer);
  const source = new EventSource(sseUrl);
  es = source;
  source.onopen = () => {
    reopenMs = REOPEN_MS;
    setStatus('live');
  };
  source.onerror = () => {
    setStatus('reconnecting');
    if (source.readyState === CLOSED) {
      es = null;
      reopenTimer = setTimeout(openSource, reopenMs);
      reopenMs = Math.min(reopenMs * 2, REOPEN_MAX_MS);
    }
  };
  for (const type of EVENT_TYPES) {
    source.addEventListener(type, (event) => {
      broadcast({ kind: 'event', type, data: event.data ?? '' });
    });
  }
}

function maybeCloseSource() {
  if (ports.size === 0) {
    clearTimeout(reopenTimer);
    es?.close();
    es = null;
    currentStatus = 'connecting';
  }
}

self.onconnect = (connectEvent) => {
  const port = connectEvent.ports[0];
  if (!port) return;
  ports.add(port);

  port.onmessage = (msgEvent) => {
    const msg = msgEvent.data;
    if (!msg || typeof msg !== 'object') return;
    if (msg.kind === 'init') {
      ensureSource(typeof msg.url === 'string' ? msg.url : '/v1/events');
      port.postMessage({ kind: 'status', status: currentStatus });
    } else if (msg.kind === 'disconnect') {
      ports.delete(port);
      port.close();
      maybeCloseSource();
    }
  };

  port.start();
  ensureSource(sseUrl);
  port.postMessage({ kind: 'status', status: currentStatus });
};
