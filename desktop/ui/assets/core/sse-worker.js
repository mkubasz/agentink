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
  }
  if (url) {
    sseUrl = url;
  }
  if (es) return;

  currentStatus = 'connecting';
  es = new EventSource(sseUrl);
  es.onopen = () => {
    setStatus('live');
  };
  es.onerror = () => {
    setStatus('reconnecting');
  };
  for (const type of EVENT_TYPES) {
    es.addEventListener(type, (event) => {
      broadcast({ kind: 'event', type, data: event.data ?? '' });
    });
  }
}

function maybeCloseSource() {
  if (ports.size === 0 && es) {
    es.close();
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
