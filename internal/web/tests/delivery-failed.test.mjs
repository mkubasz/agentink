import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

const ASSETS_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../assets');

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('/assets/')) {
      return { shortCircuit: true, url: pathToFileURL(path.join(ASSETS_DIR, specifier.slice('/assets/'.length))).href };
    }
    return nextResolve(specifier, context);
  },
});

const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');
const { createInboxView } = await import('../assets/app/inbox.js');
const { createMissionsController } = await import('../assets/missions.js');

function createNode(tag = 'div', ns = '') {
  const classes = new Set();
  const node = {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    namespaceURI: ns || 'http://www.w3.org/1999/xhtml',
    attributes: {},
    children: [],
    childNodes: [],
    dataset: {},
    style: {},
    options: [],
    value: '',
    textContent: '',
    hidden: false,
    disabled: false,
    open: false,
    tabIndex: 0,
    get className() {
      return [...classes].join(' ');
    },
    set className(val) {
      classes.clear();
      for (const c of String(val ?? '').split(/\s+/).filter(Boolean)) classes.add(c);
    },
    classList: {
      add: (...c) => c.forEach((x) => classes.add(x)),
      remove: (...c) => c.forEach((x) => classes.delete(x)),
      contains: (c) => classes.has(c),
      toggle: (c, force) => {
        const on = force === undefined ? !classes.has(c) : Boolean(force);
        if (on) classes.add(c);
        else classes.delete(c);
        return on;
      },
    },
    setAttribute(k, v) {
      this.attributes[k] = String(v);
      if (k === 'class') this.className = String(v);
      if (k === 'title') this.title = String(v);
    },
    getAttribute(k) {
      return this.attributes[k] ?? null;
    },
    removeAttribute(k) {
      delete this.attributes[k];
    },
    append(...nodes) {
      for (const n of nodes) {
        if (n === null || n === undefined || n === false) continue;
        this.children.push(typeof n === 'string' ? { nodeType: 3, textContent: n } : n);
      }
      this.childNodes = this.children;
    },
    replaceChildren(...nodes) {
      this.children = [];
      this.append(...nodes);
    },
    listeners: {},
    addEventListener(type, fn) {
      this.listeners[type] = fn;
    },
    querySelector(sel) {
      return findFirst(this, sel);
    },
    querySelectorAll(sel) {
      return findAll(this, sel);
    },
    contains: () => false,
    focus() {},
    scrollIntoView() {},
  };
  return node;
}

function matchesSelector(node, sel) {
  if (!node || node.nodeType !== 1) return false;
  if (sel.startsWith('#')) return node.attributes.id === sel.slice(1);
  if (sel.startsWith('.')) return sel.slice(1).split('.').every((c) => node.classList.contains(c));
  if (sel.includes('.')) {
    const [tag, ...cls] = sel.split('.');
    if (tag && node.tagName !== tag.toUpperCase()) return false;
    return cls.every((c) => node.classList.contains(c));
  }
  return node.tagName === sel.toUpperCase();
}

function findAll(root, sel, out = []) {
  for (const child of root?.children ?? []) {
    if (child.nodeType !== 1) continue;
    if (matchesSelector(child, sel)) out.push(child);
    findAll(child, sel, out);
  }
  return out;
}

function findFirst(root, sel) {
  return findAll(root, sel)[0] ?? null;
}

function textOf(node) {
  if (!node) return '';
  if (node.nodeType === 3) return node.textContent || '';
  if (node.children?.length) return node.children.map(textOf).join('');
  return node.textContent || '';
}

function el(tag, attrs = {}, ...children) {
  const node = createNode(tag);
  for (const [k, v] of Object.entries(attrs ?? {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') node.className = v;
    else if (k === 'dataset') Object.assign(node.dataset, v);
    else if (k === 'open') node.open = Boolean(v);
    else if (k === 'disabled') node.disabled = Boolean(v);
    else if (k.startsWith('on') && typeof v === 'function') node.addEventListener(k.slice(2).toLowerCase(), v);
    else node.setAttribute(k, v);
  }
  node.append(...children.flat());
  return node;
}

function installDOM(t, ids, lang = 'pl') {
  const byId = new Map(ids.map((id) => {
    const n = createNode(id.includes('tab-') ? 'button' : 'div');
    n.setAttribute('id', id);
    return [id, n];
  }));
  const tabBtns = ['mission-tab-activity', 'mission-tab-changes', 'mission-tab-resume']
    .filter((id) => byId.has(id))
    .map((id) => {
      const n = byId.get(id);
      n.dataset.missionTab = id.replace('mission-tab-', '');
      return n;
    });

  const prevDoc = globalThis.document;
  globalThis.document = {
    documentElement: { lang },
    activeElement: null,
    createElement: (tag) => createNode(tag),
    createElementNS: (ns, tag) => createNode(tag, ns),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => byId.get(id) ?? null,
    querySelector: () => null,
    querySelectorAll: (sel) => {
      if (sel === '[data-mission-tab]') return tabBtns;
      return [];
    },
    addEventListener() {},
  };
  t.after(() => {
    globalThis.document = prevDoc;
  });
  return (id) => byId.get(id);
}

test('INK-20 T9: sse-worker.js and realtime.js both subscribe to DeliveryFailed and MissionRuntimeUpdated', () => {
  assert.ok(DEFAULT_HUB_EVENTS.includes('DeliveryFailed'), 'realtime.js must include DeliveryFailed');
  assert.ok(DEFAULT_HUB_EVENTS.includes('MissionRuntimeUpdated'), 'realtime.js must include MissionRuntimeUpdated');

  const workerSrc = fs.readFileSync(path.join(ASSETS_DIR, 'core/sse-worker.js'), 'utf8');
  assert.ok(workerSrc.includes("'DeliveryFailed'"), 'sse-worker.js must include DeliveryFailed');
  assert.ok(workerSrc.includes("'MissionRuntimeUpdated'"), 'sse-worker.js must include MissionRuntimeUpdated');

  const appSrc = fs.readFileSync(path.join(ASSETS_DIR, 'app.js'), 'utf8');
  assert.match(appSrc, /addEventListener\(\s*['"]DeliveryFailed['"]/, 'app.js must handle live SSE DeliveryFailed events');
});

test('INK-20 T9: Inbox Answered/All renders persistent DeliveryFailed badge, redacted reason, and Retry wake button without inflating Open or triggering startup banner', async (t) => {
  const $ = installDOM(t, ['inbox-sections', 'inbox-cnt-open', 'inbox-cnt-answered', 'inbox-split', 'inbox-detail-pane', 'inbox-group-select'], 'pl');
  const banners = [];
  const retryCalls = [];
  let resolveRetry;
  const state = {
    view: 'inbox',
    project: '',
    inboxStatus: 'answered',
    groupBy: 'flat',
    worldPendingInbox: [],
    inbox: [
      {
        question_id: '01QFAIL0000000000000000001',
        project: 'agentink',
        title: 'Choose caching strategy',
        kind: 'choice',
        status: 'confirmed',
        delivery_error: 'rex block target not found',
        delivery_failed_at: '2026-12-20T11:00:00Z',
        can_retry_delivery: true,
      },
      {
        question_id: '01QOK000000000000000000002',
        project: 'agentink',
        title: 'Already delivered',
        kind: 'choice',
        status: 'delivered',
      },
    ],
  };

  const inboxView = createInboxView({
    state,
    el,
    apiFetch: async (url, opts) => {
      retryCalls.push({ url, opts });
      return new Promise((resolve) => {
        resolveRetry = () => resolve({ queued: true, question_id: '01QFAIL0000000000000000001' });
      });
    },
    showBanner: (msg, kind) => banners.push({ msg, kind }),
    refreshAll: async () => {},
    groupItems: (items) => ({ All: items }),
    renderInlineMarkdown: (s) => [s],
    waitingMissions: () => [],
    missionActivityLabel: () => '',
    openQuestionDialog: () => {},
    focusMission: () => {},
    sendMissionInput: () => {},
    openMissionTimeline: () => {},
    getMissionsController: () => null,
    switchView: () => {},
  });

  inboxView.renderInbox();

  // Historical DeliveryFailed rows MUST NOT fire startup banners or inflate Open count.
  assert.equal(banners.length, 0, 'initial render of historical DeliveryFailed rows must never trigger banner');
  assert.equal($('inbox-cnt-open').textContent, '0', 'Open counter must remain 0');

  const badges = findAll($('inbox-sections'), '.delivery-failed-badge');
  assert.equal(badges.length, 1, 'only confirmed row with delivery_error renders badge');
  assert.match(textOf(badges[0]), /Błąd wybudzenia/);

  const reasons = findAll($('inbox-sections'), '.inbox-delivery-error');
  assert.equal(reasons.length, 1);
  assert.match(textOf(reasons[0]), /rex block target not found/);

  const retryBtns = findAll($('inbox-sections'), '.delivery-retry-btn');
  assert.equal(retryBtns.length, 1);
  assert.match(textOf(retryBtns[0]), /Ponów wybudzenie/);

  // Click Retry -> optimistic "Ponawianie…" + POST /v1/questions/{id}/retry-delivery.
  const clickPromise = retryBtns[0].listeners.click({ stopPropagation() {} });
  const retryingBtn = findFirst($('inbox-sections'), '.delivery-retry-btn');
  assert.equal(retryingBtn.disabled, true);
  assert.match(textOf(retryingBtn), /Ponawianie…/);

  assert.equal(retryCalls.length, 1);
  assert.equal(retryCalls[0].url, '/v1/questions/01QFAIL0000000000000000001/retry-delivery');
  assert.equal(retryCalls[0].opts.method, 'POST');

  resolveRetry();
  await clickPromise;
  assert.ok(banners.some((b) => b.kind !== 'error'), '202 Accepted should report queued status');
});

test('INK-20 T9: Retry wake surfaces 409/429/503 errors cleanly and re-enables button', async (t) => {
  for (const [status, expectedPattern] of [
    [409, /already in flight|conflict/i],
    [429, /queue|full/i],
    [503, /unavailable/i],
  ]) {
    const $ = installDOM(t, ['inbox-sections', 'inbox-cnt-open', 'inbox-cnt-answered', 'inbox-split', 'inbox-detail-pane', 'inbox-group-select'], 'en');
    const banners = [];
    const state = {
      view: 'inbox',
      project: '',
      inboxStatus: 'answered',
      groupBy: 'flat',
      worldPendingInbox: [],
      inbox: [
        {
          question_id: '01QFAIL0000000000000000009',
          project: 'agentink',
          title: 'Retry edge case',
          kind: 'choice',
          status: 'confirmed',
          delivery_error: 'rex timeout',
          can_retry_delivery: true,
        },
      ],
    };

    const inboxView = createInboxView({
      state,
      el,
      apiFetch: async () => {
        const err = new Error(status === 409 ? 'retry already in flight' : `HTTP ${status}`);
        err.status = status;
        throw err;
      },
      showBanner: (msg, kind) => banners.push({ msg, kind }),
      refreshAll: async () => {},
      groupItems: (items) => ({ All: items }),
      renderInlineMarkdown: (s) => [s],
      waitingMissions: () => [],
      missionActivityLabel: () => '',
      openQuestionDialog: () => {},
      focusMission: () => {},
      sendMissionInput: () => {},
      openMissionTimeline: () => {},
      getMissionsController: () => null,
      switchView: () => {},
    });

    inboxView.renderInbox();
    const btn = findFirst($('inbox-sections'), '.delivery-retry-btn');
    await btn.listeners.click({ stopPropagation() {} });

    assert.ok(banners.some((b) => b.kind === 'error' && expectedPattern.test(b.msg)), `status ${status}: got ${JSON.stringify(banners)}`);
    const btnAfter = findFirst($('inbox-sections'), '.delivery-retry-btn');
    assert.equal(btnAfter.disabled, false, `button must re-enable after HTTP ${status}`);
  }
});

test('INK-20 T9: Mission Activity shows compact 1-line DeliveryFailed alert, Resume tab badge, and per-question Retry inside Resume', async (t) => {
  const $ = installDOM(t, [
    'missions-workspace', 'missions-detail-empty', 'missions-detail-card', 'missions-detail-head',
    'mission-view-tabs', 'mission-tab-activity', 'mission-tab-changes', 'mission-tab-changes-count',
    'mission-tab-resume', 'mission-tab-resume-badge',
    'mission-activity-pane', 'mission-changes-pane', 'missions-resume-panel', 'missions-delivery-alert',
    'missions-dsl-toggle', 'missions-dsl-card', 'mtl-search', 'mtl-dsl-chips', 'mtl-dsl-clear', 'mtl-dsl-hint',
    'mtl-list', 'mtl-state', 'mtl-live', 'mission-activity-tools', 'mtl-match-count',
    'missions-prompt-slot', 'missions-chat-form', 'missions-chat-input', 'missions-chat-send',
    'missions-chat-quick', 'missions-chat-hint', 'missions-feed', 'missions-list-meta',
    'missions-profile-filter', 'missions-header-stats', 'missions-panel-toggle',
  ], 'pl');

  const retried = [];
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    where_left_off: { resume_headline: 'Waiting', turns: 4, tool_calls: 6 },
    pending_questions: [],
    answered_questions: [
      {
        question_id: '01QMISFAIL0000000000000001',
        title: 'Approve migration',
        answer_choice: 'A',
        delivery_error: 'rex pane closed',
        delivery_failed_at: '2026-12-20T11:30:00Z',
        can_retry_delivery: true,
      },
    ],
  }));

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => [{ mission_id: 'mis-1', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Migrate' }],
    getExpeditions: () => [],
    getProjects: () => [],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    isActiveMission: () => true,
    isWaitingMission: () => false,
    openTimelineModal: () => {},
    retryQuestionDelivery: async (qid) => {
      retried.push(qid);
      return true;
    },
  });

  ctrl.bindEvents();
  ctrl.selectRun('mis-1');
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));

  // Compact 1-line alert in Activity must be visible with reason + Retry button.
  const alertEl = $('missions-delivery-alert');
  assert.equal(alertEl.hidden, false, 'Activity delivery alert must be visible when a linked question failed delivery');
  assert.match(textOf(alertEl), /rex pane closed/);
  const activityRetry = findFirst(alertEl, '.delivery-retry-btn');
  assert.ok(activityRetry, 'Activity alert must include direct Retry button');
  assert.match(textOf(activityRetry), /Ponów wybudzenie/);

  // Resume tab badge must show count 1.
  const badge = $('mission-tab-resume-badge');
  assert.equal(badge.hidden, false);
  assert.equal(badge.textContent, '1');

  // Inside Resume tab, per-question Retry button must exist and invoke retryQuestionDelivery.
  const resumeRetry = findFirst($('missions-resume-panel'), '.delivery-retry-btn');
  assert.ok(resumeRetry, 'Resume tab must include per-question Retry button');
  await resumeRetry.listeners.click({ stopPropagation() {} });
  assert.deepEqual(retried, ['01QMISFAIL0000000000000001']);
});

test('Switching to a loading, failing, or empty mission immediately clears stale DeliveryFailed alert and Resume badge', async (t) => {
  const $ = installDOM(t, [
    'missions-workspace', 'missions-detail-empty', 'missions-detail-card', 'missions-detail-head',
    'mission-view-tabs', 'mission-tab-activity', 'mission-tab-changes', 'mission-tab-changes-count',
    'mission-tab-resume', 'mission-tab-resume-badge',
    'mission-activity-pane', 'mission-changes-pane', 'missions-resume-panel', 'missions-delivery-alert',
    'missions-dsl-toggle', 'missions-dsl-card', 'mtl-search', 'mtl-dsl-chips', 'mtl-dsl-clear', 'mtl-dsl-hint',
    'mtl-list', 'mtl-state', 'mtl-live', 'mission-activity-tools', 'mtl-match-count',
    'missions-prompt-slot', 'missions-chat-form', 'missions-chat-input', 'missions-chat-send',
    'missions-chat-quick', 'missions-chat-hint', 'missions-feed', 'missions-list-meta',
    'missions-profile-filter', 'missions-header-stats', 'missions-panel-toggle',
  ], 'en');

  let resolvePendingFetch;
  let missions = [
    { mission_id: 'mis-fail', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Has delivery error' },
    { mission_id: 'mis-loading', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Slow resume' },
    { mission_id: 'mis-error', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Failing resume' },
  ];

  t.mock.method(globalThis, 'fetch', async (url) => {
    const u = String(url);
    if (u.includes('/mis-fail/resume')) {
      return Response.json({
        where_left_off: { resume_headline: 'Waiting', turns: 2, tool_calls: 3 },
        pending_questions: [],
        answered_questions: [
          {
            question_id: '01QSTALE00000000000000001',
            title: 'Stale failure',
            answer_choice: 'A',
            delivery_error: 'rex block vanished',
            can_retry_delivery: true,
          },
        ],
      });
    }
    if (u.includes('/mis-loading/resume')) {
      return new Promise((resolve) => {
        resolvePendingFetch = () => resolve(Response.json({
          where_left_off: { resume_headline: 'Clean', turns: 1, tool_calls: 1 },
          pending_questions: [],
          answered_questions: [],
        }));
      });
    }
    if (u.includes('/mis-error/resume')) {
      return new Response('boom', { status: 500 });
    }
    return new Response('not found', { status: 404 });
  });

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => missions,
    getExpeditions: () => [],
    getProjects: () => [],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    isActiveMission: () => true,
    isWaitingMission: () => false,
    openTimelineModal: () => {},
    retryQuestionDelivery: async () => true,
  });

  ctrl.bindEvents();
  ctrl.selectRun('mis-fail');
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));

  assert.equal($('missions-delivery-alert').hidden, false, 'precondition: mis-fail shows delivery alert');
  assert.equal($('mission-tab-resume-badge').hidden, false, 'precondition: mis-fail shows resume badge');
  assert.equal($('mission-tab-resume-badge').textContent, '1');

  // 1. Switching to a mission whose /resume request is still in flight must immediately clear stale UI.
  ctrl.selectRun('mis-loading');
  assert.equal($('missions-delivery-alert').hidden, true, 'loading mission must immediately hide previous delivery alert');
  assert.equal($('missions-delivery-alert').children.length, 0, 'loading mission must immediately clear alert children');
  assert.equal($('mission-tab-resume-badge').hidden, true, 'loading mission must immediately hide previous resume badge');
  assert.equal($('mission-tab-resume-badge').textContent, '', 'loading mission must clear badge text');

  resolvePendingFetch();
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));

  // Re-select mis-fail (cached) so stale UI is visible again before switching to a failing /resume fetch.
  ctrl.selectRun('mis-fail');
  assert.equal($('missions-delivery-alert').hidden, false);
  assert.equal($('mission-tab-resume-badge').hidden, false);

  // 2. Switching to a mission whose /resume fetch rejects must clear stale UI immediately and after rejection.
  ctrl.selectRun('mis-error');
  assert.equal($('missions-delivery-alert').hidden, true, 'failing mission must immediately hide previous delivery alert');
  assert.equal($('mission-tab-resume-badge').hidden, true, 'failing mission must immediately hide previous resume badge');
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.equal($('missions-delivery-alert').hidden, true, 'rejected /resume must keep delivery alert hidden');
  assert.equal($('mission-tab-resume-badge').hidden, true, 'rejected /resume must keep resume badge hidden');

  // 3. Re-select mis-fail, then empty the mission list -> stale UI must clear on empty selection.
  ctrl.selectRun('mis-fail');
  assert.equal($('missions-delivery-alert').hidden, false);
  assert.equal($('mission-tab-resume-badge').hidden, false);
  missions = [];
  ctrl.render();
  assert.equal($('missions-delivery-alert').hidden, true, 'empty selection must hide delivery alert');
  assert.equal($('mission-tab-resume-badge').hidden, true, 'empty selection must hide resume badge');
});
