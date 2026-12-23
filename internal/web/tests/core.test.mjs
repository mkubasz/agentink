import test from 'node:test';
import assert from 'node:assert/strict';

import { createSignal, createStore, deferred, groupBy } from '../assets/core/store.js';
import { ApiError, apiRequest, buildRequestSignal, createTabSync } from '../assets/core/http.js';
import { formatCompactNumber, formatDuration, formatList, formatRelativeTime } from '../assets/core/format.js';
import { moveNode, setChildren, transitionView } from '../assets/core/dom.js';
import { createRealtimeClient, DEFAULT_HUB_EVENTS } from '../assets/core/realtime.js';

test('core/store: createSignal notifies on change and tears down via AbortSignal', () => {
  const count = createSignal(0);
  const seen = [];
  const ac = new AbortController();

  count.subscribe((val, prev) => seen.push([val, prev]), { signal: ac.signal, immediate: true });
  assert.deepEqual(seen, [[0, undefined]]);

  assert.equal(count.set(0), false);
  assert.equal(count.set((n) => n + 1), true);
  assert.equal(count.set(5), true);
  assert.deepEqual(seen, [[0, undefined], [1, 0], [5, 1]]);

  ac.abort();
  assert.equal(count.set(99), true);
  assert.equal(count.get(), 99);
  assert.equal(seen.length, 3);
});

test('core/store: createStore patches shallowly and memoizes slice selectors', () => {
  const store = createStore({ view: 'world', project: '', count: 0 });
  const views = [];
  const ac = new AbortController();

  store.select((s) => s.view, (v) => views.push(v), { signal: ac.signal, immediate: true });
  assert.deepEqual(views, ['world']);

  // Unrelated field change must not trigger view selector
  assert.equal(store.patch({ count: 1 }), true);
  assert.deepEqual(views, ['world']);

  // Identical patch is a no-op
  assert.equal(store.patch({ count: 1 }), false);

  // Target field change triggers selector
  assert.equal(store.patch({ view: 'kanban' }), true);
  assert.deepEqual(views, ['world', 'kanban']);

  ac.abort();
  store.patch({ view: 'inbox' });
  assert.deepEqual(views, ['world', 'kanban']);
});

test('core/store: groupBy and deferred work with ES2024 primitives', async () => {
  const grouped = groupBy(
    [
      { id: '1', stage: 'Backlog' },
      { id: '2', stage: 'QA' },
      { id: '3', stage: 'Backlog' },
    ],
    (x) => x.stage,
  );
  assert.equal(grouped.Backlog.length, 2);
  assert.equal(grouped.QA.length, 1);

  const d = deferred();
  queueMicrotask(() => d.resolve('ok'));
  assert.equal(await d.promise, 'ok');
});

test('core/http: a write says that it is JSON even with nothing to send, or the hub refuses it', async () => {
  const sent = async (options) => {
    let headers;
    await apiRequest('/v1/x', { ...options, fetchImpl: async (_, init) => { headers = init.headers; return new Response('{}'); } });
    return headers['Content-Type'];
  };
  assert.equal(await sent({ method: 'DELETE' }), 'application/json');
  assert.equal(await sent({ method: 'POST' }), 'application/json');
  assert.equal(await sent({ method: 'POST', body: 'a', headers: { 'Content-Type': 'text/plain' } }), 'text/plain');
  assert.equal(await sent({ method: 'POST', body: new FormData() }), undefined, 'the browser names the boundary of a form');
  assert.equal(await sent({}), undefined);
});

test('core/http: apiRequest parses JSON and throws typed ApiError on non-2xx', async () => {
  const ok = await apiRequest('/v1/status', {
    fetchImpl: async () => new Response(JSON.stringify({ ok: true }), { status: 200 }),
  });
  assert.deepEqual(ok, { ok: true });

  await assert.rejects(
    () => apiRequest('/v1/fail', {
      method: 'POST',
      body: { a: 1 },
      fetchImpl: async (_url, init) => {
        assert.equal(init.headers['Content-Type'], 'application/json');
        assert.equal(init.body, '{"a":1}');
        return new Response(JSON.stringify({ error: 'stale rev', code: 'conflict' }), { status: 409 });
      },
    }),
    (err) => err instanceof ApiError && err.status === 409 && err.code === 'conflict' && err.message === 'stale rev',
  );
});

test('core/http: buildRequestSignal composes caller AbortSignal with timeout', () => {
  const ac = new AbortController();
  const combined = buildRequestSignal(ac.signal, 5000);
  assert.ok(combined instanceof AbortSignal);
  assert.equal(combined.aborted, false);
  ac.abort('cancelled');
  assert.equal(combined.aborted, true);
});

test('core/http: createTabSync closes cleanly on AbortSignal', () => {
  const ac = new AbortController();
  const sync = createTabSync('agentink-test-channel', () => {}, { signal: ac.signal });
  assert.equal(typeof sync.post, 'function');
  assert.equal(typeof sync.close, 'function');
  ac.abort();
});

test('core/format: Intl relative time, lists, compact numbers, and durations', () => {
  const now = Date.UTC(2026, 11, 17, 12, 0, 0);
  assert.equal(formatRelativeTime(now - 2000, { now }), 'just now');
  assert.match(formatRelativeTime(now - 5 * 60 * 1000, { now }), /5 minutes ago/);
  assert.equal(formatRelativeTime('invalid', { now }), '');

  assert.equal(formatList(['Analyst', 'Architect', 'QA']), 'Analyst, Architect, and QA');
  assert.equal(formatList([]), '');

  assert.equal(formatCompactNumber(1250), '1.3K');
  assert.equal(formatCompactNumber(Number.NaN), '0');

  assert.equal(formatDuration(420), '420ms');
  assert.equal(formatDuration(12400), '12.4s');
  assert.equal(formatDuration(195000), '3m 15s');
  assert.equal(formatDuration(3840000), '1h 04m');
});

test('core/dom: moveNode prefers moveBefore and falls back to insertBefore', () => {
  const calls = [];
  const parentWithMoveBefore = {
    moveBefore(node, ref) {
      calls.push(['moveBefore', node, ref]);
    },
    insertBefore(node, ref) {
      calls.push(['insertBefore', node, ref]);
    },
  };
  moveNode(parentWithMoveBefore, 'A', 'B');
  assert.deepEqual(calls, [['moveBefore', 'A', 'B']]);

  const fallbackCalls = [];
  const parentFallback = {
    insertBefore(node, ref) {
      fallbackCalls.push(['insertBefore', node, ref]);
    },
  };
  moveNode(parentFallback, 'A', null);
  assert.deepEqual(fallbackCalls, [['insertBefore', 'A', null]]);
});

test('core/dom: setChildren drops null, undefined, and boolean placeholders', () => {
  let received = null;
  const fakeNode = {
    replaceChildren(...args) {
      received = args;
    },
  };
  setChildren(fakeNode, 'a', null, undefined, false, true, ['b', null, ['c']]);
  assert.deepEqual(received, ['a', 'b', 'c']);
  setChildren(null, 'ignored');
});

test('core/dom: only browsers snapshot view transitions', async (t) => {
  const previous = globalThis.document;
  t.after(() => {
    if (previous === undefined) delete globalThis.document;
    else globalThis.document = previous;
  });
  let snapshots = 0;
  let updates = 0;
  for (const shell of ['tauri', 'wails', 'gpui', undefined]) {
    globalThis.document = {
      documentElement: { dataset: { shell } },
      startViewTransition(update) {
        snapshots++;
        return { finished: Promise.resolve(update()) };
      },
    };
    await transitionView(() => { updates++; });
    assert.equal(snapshots, shell ? 0 : 1);
  }
  assert.equal(updates, 4);
});

test('core/dom: transitionView runs DOM update and routes focus to target heading', async () => {
  let updated = false;
  let focused = false;
  const attrs = new Map();
  const fakeHeading = {
    tabIndex: -1,
    hasAttribute: (k) => attrs.has(k),
    setAttribute: (k, v) => attrs.set(k, v),
    focus(opts) {
      focused = opts?.preventScroll === true;
    },
  };

  await transitionView(() => {
    updated = true;
  }, { focusTarget: fakeHeading });

  assert.equal(updated, true);
  assert.equal(focused, true);
  assert.equal(attrs.get('tabindex'), '-1');
});

test('core/realtime: direct EventSource forwards events, resyncs on reconnect, and stops fallback when live', async () => {
  const listeners = new Map();
  let lastSource = null;

  class FakeEventSource {
    constructor(url) {
      this.url = url;
      this.closed = false;
      this.onopen = null;
      this.onerror = null;
      lastSource = this;
    }
    addEventListener(type, fn) {
      listeners.set(type, fn);
    }
    close() {
      this.closed = true;
    }
  }

  const statuses = [];
  const resyncs = [];
  const received = [];

  const client = createRealtimeClient({
    url: '/v1/events',
    SharedWorkerImpl: null,
    EventSourceImpl: FakeEventSource,
    fallbackIntervalMs: 25,
    onStatus: (s) => statuses.push(s),
    onResync: (r) => resyncs.push(r),
  });

  client.addEventListener('QuestionAsked', (e) => received.push(e.data));

  // Initial connect must NOT trigger reconnect resync
  lastSource.onopen();
  assert.deepEqual(statuses, ['live']);
  assert.deepEqual(resyncs, []);

  // Hub event forwarded cleanly
  listeners.get('QuestionAsked')({ data: '{"id":"q1"}' });
  assert.deepEqual(received, ['{"id":"q1"}']);

  // Disconnect starts fallback polling
  lastSource.onerror();
  assert.equal(client.getStatus(), 'reconnecting');
  await new Promise((r) => setTimeout(r, 65));
  assert.ok(resyncs.includes('fallback'), `expected fallback resync, got ${JSON.stringify(resyncs)}`);

  // Reconnect stops fallback polling and triggers reconnect resync
  const countBeforeReconnect = resyncs.length;
  lastSource.onopen();
  assert.equal(client.getStatus(), 'live');
  assert.equal(resyncs[countBeforeReconnect], 'reconnect');

  const countAfterReconnect = resyncs.length;
  await new Promise((r) => setTimeout(r, 60));
  assert.equal(resyncs.length, countAfterReconnect, 'fallback polling must stop once live');

  client.close();
  assert.equal(lastSource.closed, true);
});

test('core/sse-worker: the shared connection hears every event the page does, a saved module map too', async (t) => {
  const heard = [];
  globalThis.self = globalThis;
  globalThis.EventSource = class {
    addEventListener(type) { heard.push(type); }
  };
  t.after(() => {
    delete globalThis.self;
    delete globalThis.EventSource;
    delete globalThis.onconnect;
  });

  await import('../assets/core/sse-worker.js');
  globalThis.onconnect({ ports: [{ start() {}, postMessage() {} }] });

  assert.ok(DEFAULT_HUB_EVENTS.includes('ProjectModulesSet'));
  assert.deepEqual(heard.toSorted(), DEFAULT_HUB_EVENTS.toSorted());
});

test('core/realtime: SharedWorker multiplexes events and disconnects cleanly on close', () => {
  const posted = [];
  let portRef = null;

  class FakeSharedWorker {
    constructor(scriptUrl, opts) {
      this.scriptUrl = scriptUrl;
      this.opts = opts;
      this.port = {
        started: false,
        closed: false,
        onmessage: null,
        start() { this.started = true; },
        postMessage(msg) { posted.push(msg); },
        close() { this.closed = true; },
      };
      portRef = this.port;
    }
  }

  const statuses = [];
  const received = [];
  const client = createRealtimeClient({
    url: '/v1/events',
    SharedWorkerImpl: FakeSharedWorker,
    EventSourceImpl: null,
    onStatus: (s) => statuses.push(s),
  });

  client.addEventListener('InkReceived', (e) => received.push(e.data));
  assert.equal(portRef.started, true);
  assert.deepEqual(posted[0], { kind: 'init', url: '/v1/events' });

  portRef.onmessage({ data: { kind: 'status', status: 'live' } });
  portRef.onmessage({ data: { kind: 'event', type: 'InkReceived', data: '{"page":"p1"}' } });
  assert.deepEqual(statuses, ['live']);
  assert.deepEqual(received, ['{"page":"p1"}']);

  client.close();
  assert.deepEqual(posted.at(-1), { kind: 'disconnect' });
  assert.equal(portRef.closed, true);
});
