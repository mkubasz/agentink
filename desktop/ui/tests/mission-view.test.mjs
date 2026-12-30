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

const { createMissionsController } = await import('../assets/missions.js');
const { DEFAULT_HUB_EVENTS } = await import('../assets/core/realtime.js');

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
    get ownerDocument() {
      return globalThis.document;
    },
    append(...nodes) {
      for (const n of nodes) {
        if (n === null || n === undefined || n === false) continue;
        this.children.push(typeof n === 'string' ? { nodeType: 3, textContent: n } : n);
      }
      this.childNodes = this.children;
    },
    appendChild(n) {
      this.append(n);
      return n;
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
  if (sel.startsWith('.')) {
    return sel.slice(1).split('.').every((c) => node.classList.contains(c));
  }
  if (sel === 'svg') return node.tagName === 'SVG';
  if (sel === 'details') return node.tagName === 'DETAILS';
  if (sel === 'summary') return node.tagName === 'SUMMARY';
  if (sel === 'button') return node.tagName === 'BUTTON';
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

function installMissionDOM(t, lang = 'en') {
  const ids = [
    'missions-workspace', 'missions-detail-empty', 'missions-detail-card', 'missions-detail-head',
    'mission-view-tabs', 'mission-tab-activity', 'mission-tab-changes', 'mission-tab-changes-count',
    'mission-tab-resume', 'mission-tab-resume-badge',
    'mission-activity-pane', 'mission-changes-pane', 'missions-resume-panel',
    'missions-dsl-toggle', 'missions-dsl-card', 'mtl-search', 'mtl-dsl-chips', 'mtl-dsl-clear', 'mtl-dsl-hint',
    'mtl-list', 'mtl-state', 'mtl-live', 'mission-activity-tools', 'mtl-match-count',
    'missions-prompt-slot', 'missions-chat-form', 'missions-chat-input', 'missions-chat-send',
    'missions-chat-quick', 'missions-chat-hint', 'missions-feed', 'missions-list-meta',
    'missions-profile-filter', 'missions-header-stats', 'missions-panel-toggle',
  ];
  const byId = new Map(ids.map((id) => {
    const n = createNode(id.includes('tab-') ? 'button' : 'div');
    n.setAttribute('id', id);
    return [id, n];
  }));

  byId.get('mission-tab-activity').dataset.missionTab = 'activity';
  byId.get('mission-tab-changes').dataset.missionTab = 'changes';
  byId.get('mission-tab-resume').dataset.missionTab = 'resume';
  const tabBtns = [byId.get('mission-tab-activity'), byId.get('mission-tab-changes'), byId.get('mission-tab-resume')];

  const prevDoc = globalThis.document;
  globalThis.document = {
    documentElement: { lang },
    activeElement: null,
    createElement: (tag) => createNode(tag),
    createElementNS: (ns, tag) => createNode(tag, ns),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => byId.get(id) ?? null,
    querySelector: (sel) => {
      if (sel === '#missions-prompt-slot .missions-prompt-details') return findFirst(byId.get('missions-prompt-slot'), 'details');
      return null;
    },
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

test('INK-20 T8: active telemetry strip shows only active items and collapsed finished history (hidden when ended)', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [] }));
  for (const lang of ['en', 'pl']) {
    const $ = installMissionDOM(t, lang);
    const activeMission = {
      mission_id: 'mis-1',
      project: 'agentink',
      profile: 'claude',
      status: 'running',
      prompt: 'Fix telemetry',
      created_at: '2026-12-20T10:00:00Z',
      subagent_count: 1,
      has_subagents: true,
      subagents: [{ id: 'sub-live', role: 'Researcher', agent_type: 'research' }],
      finished_subagent_count: 3,
      finished_subagents: [
        { id: 'sub-done-1', role: 'Analyst', finished_at: '2026-12-20T10:05:00Z' },
        { id: 'sub-done-2', role: 'Critic', finished_at: '2026-12-20T10:06:00Z' },
      ],
      shell_count: 0,
      has_shells: false,
      shells: [],
      finished_shell_count: 5,
      finished_shells: [
        { id: 'sh-done-1', name: 'go test', command: 'go test ./...', finished_at: '2026-12-20T10:07:00Z' },
      ],
    };

    const ctrl = createMissionsController({
      el,
      showBanner: () => {},
      getMissions: () => [activeMission],
      getExpeditions: () => [],
      getProjects: () => [{ slug: 'agentink', name: 'AgentInk' }],
      getProjectFilter: () => '',
      getPendingInbox: () => [],
      getHubStatus: () => ({ agent_launch_enabled: true }),
      isActiveMission: (m) => m.status === 'running',
      isWaitingMission: () => false,
      openTimelineModal: () => {},
    });

    ctrl.selectRun('mis-1');
    const head = $('missions-detail-head');
    const strip = findFirst(head, '.missions-runtime-strip');
    assert.ok(strip, 'active mission must render runtime strip');

    // Active subagents list must only include active subagent, not finished ones.
    const activeSubChips = findAll(strip, '.missions-runtime-chip.is-subagent');
    assert.equal(activeSubChips.length, 1);
    assert.match(textOf(activeSubChips[0]), /Researcher/);

    // Finished subagents and shells must be in collapsed <details class="missions-runtime-finished">.
    const finishedDetails = findAll(strip, 'details.missions-runtime-finished');
    assert.equal(finishedDetails.length, 2, 'must render collapsed finished history toggles for both subagents and shells');
    for (const d of finishedDetails) {
      assert.equal(d.open, false, 'finished history must be collapsed by default');
    }
    const summaries = finishedDetails.map((d) => textOf(findFirst(d, 'summary')));
    if (lang === 'en') {
      assert.ok(summaries.some((s) => s.includes('Finished (3)')), `expected Finished (3), got ${JSON.stringify(summaries)}`);
      assert.ok(summaries.some((s) => s.includes('Finished (5)')), `expected Finished (5), got ${JSON.stringify(summaries)}`);
    } else {
      assert.ok(summaries.some((s) => s.includes('Zakończone (3)')), `expected Zakończone (3), got ${JSON.stringify(summaries)}`);
      assert.ok(summaries.some((s) => s.includes('Zakończone (5)')), `expected Zakończone (5), got ${JSON.stringify(summaries)}`);
    }

    // Ended mission must hide telemetry strip completely.
    activeMission.status = 'finished';
    ctrl.render();
    assert.equal(findFirst($('missions-detail-head'), '.missions-runtime-strip'), null, 'ended mission must hide telemetry strip');
    await new Promise((r) => setImmediate(r));
  }
});

test('INK-20 T8: pop-out trigger is a CSP-safe createElementNS SVG icon with localized aria-label/title and zero literal Pop-out modal in missions.js', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [] }));
  const src = fs.readFileSync(path.join(ASSETS_DIR, 'missions.js'), 'utf8');
  assert.equal(src.includes("'Pop-out modal'"), false, 'missions.js must not contain hardcoded Pop-out modal text label');

  for (const [lang, expectedLabel] of [['en', 'Pop-out modal'], ['pl', 'Otwórz w oknie']]) {
    const $ = installMissionDOM(t, lang);
    const ctrl = createMissionsController({
      el,
      showBanner: () => {},
      getMissions: () => [{ mission_id: 'mis-1', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Hello' }],
      getExpeditions: () => [],
      getProjects: () => [],
      getProjectFilter: () => '',
      getPendingInbox: () => [],
      getHubStatus: () => ({}),
      isActiveMission: () => true,
      isWaitingMission: () => false,
      openTimelineModal: () => {},
    });
    ctrl.selectRun('mis-1');
    const head = $('missions-detail-head');
    const iconBtns = findAll(head, 'button.btn-icon');
    assert.ok(iconBtns.length >= 1, 'must render a button.btn-icon in #missions-detail-head');
    const popBtn = iconBtns.find((b) => findFirst(b, 'svg'));
    assert.ok(popBtn, 'pop-out button must contain an <svg> element');
    const svg = findFirst(popBtn, 'svg');
    assert.equal(svg.namespaceURI, 'http://www.w3.org/2000/svg');
    assert.equal(popBtn.getAttribute('aria-label'), expectedLabel);
    assert.equal(popBtn.getAttribute('title'), expectedLabel);
    // Must not have any text node children.
    const textChildren = popBtn.children.filter((c) => c.nodeType === 3 && c.textContent.trim());
    assert.equal(textChildren.length, 0, 'pop-out icon button must have no visible text label');
    await new Promise((r) => setImmediate(r));
  }
});

test('INK-20 T8: 3rd Resume tab switches cleanly and DSL filters default collapsed until toggled or queried', async (t) => {
  const $ = installMissionDOM(t, 'en');
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    where_left_off: { resume_headline: 'Working', turns: 2, tool_calls: 3 },
    pending_questions: [],
    answered_questions: [],
  }));

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => [{ mission_id: 'mis-1', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Work' }],
    getExpeditions: () => [],
    getProjects: () => [],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({}),
    isActiveMission: () => true,
    isWaitingMission: () => false,
    openTimelineModal: () => {},
  });
  ctrl.bindEvents();
  ctrl.selectRun('mis-1');

  // Default tab is Activity: activity pane visible, changes & resume hidden, detail card marked is-tab-activity.
  assert.equal($('mission-activity-pane').hidden, false);
  assert.equal($('mission-changes-pane').hidden, true);
  assert.equal($('missions-resume-panel').hidden, true);
  assert.equal($('missions-detail-card').classList.contains('is-tab-activity'), true);

  // DSL filters collapsed by default.
  assert.equal($('missions-dsl-card').hidden, true);
  assert.equal($('missions-dsl-toggle').getAttribute('aria-expanded'), 'false');

  // Clicking DSL toggle expands DSL card.
  $('missions-dsl-toggle').listeners.click();
  assert.equal($('missions-dsl-card').hidden, false);
  assert.equal($('missions-dsl-toggle').getAttribute('aria-expanded'), 'true');

  // Clicking Resume tab activates Resume pane and hides Activity pane.
  $('mission-tab-resume').listeners.click();
  assert.equal($('mission-activity-pane').hidden, true);
  assert.equal($('mission-changes-pane').hidden, true);
  assert.equal($('missions-resume-panel').hidden, false);
  assert.equal($('mission-tab-resume').getAttribute('aria-selected'), 'true');
  assert.equal($('missions-detail-card').classList.contains('is-tab-activity'), false);
  await new Promise((r) => setImmediate(r));
});

test('INK-20 T8: index.html and CSS structure support 3 tabs, viewport-fitted Activity layout, and SSE MissionRuntimeUpdated', () => {
  const html = fs.readFileSync(path.join(ASSETS_DIR, 'index.html'), 'utf8');
  assert.match(html, /id="mission-tab-resume"/);
  assert.match(html, /id="missions-dsl-toggle"/);
  assert.match(html, /id="missions-dsl-card"/);
  assert.match(html, /id="timeline-dialog"/);

  // #missions-resume-panel must have role="tabpanel" linked to #mission-tab-resume.
  assert.match(html, /id="missions-resume-panel"[^>]*role="tabpanel"/);

  const css = fs.readFileSync(path.join(ASSETS_DIR, 'styles/04-missions-inbox.css'), 'utf8');
  assert.match(css, /\.missions-detail-card\.is-tab-activity/);
  assert.match(css, /min-block-size:\s*0/);

  // MissionRuntimeUpdated must be subscribed in both realtime.js and sse-worker.js.
  assert.ok(DEFAULT_HUB_EVENTS.includes('MissionRuntimeUpdated'), 'realtime.js must subscribe to MissionRuntimeUpdated');
  const workerSrc = fs.readFileSync(path.join(ASSETS_DIR, 'core/sse-worker.js'), 'utf8');
  assert.ok(workerSrc.includes("'MissionRuntimeUpdated'"), 'sse-worker.js must subscribe to MissionRuntimeUpdated');
});

test('mission header: one status line, details collapsed and remembered, secondary actions in the More menu', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [] }));
  const store = new Map();
  const prevStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, String(v)) },
  });
  t.after(() => {
    if (prevStorage) Object.defineProperty(globalThis, 'localStorage', prevStorage);
    else delete globalThis.localStorage;
  });

  const $ = installMissionDOM(t, 'en');
  const graphScopes = [];
  const make = () => createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => [{
      mission_id: 'mis-1', project: 'agentink', profile: 'claude', model: 'opus', status: 'running', prompt: 'Work',
      cwd: '/work/agentink', created_at: '2026-12-20T10:00:00Z',
      shell_count: 1, has_shells: true, shells: [{ id: 'sh-1', name: 'sh', pid: 33506, command: 'just gate' }],
    }],
    getExpeditions: () => [],
    getProjects: () => [{ slug: 'agentink', name: 'AgentInk' }],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({}),
    isActiveMission: () => true,
    isWaitingMission: () => false,
    openTimelineModal: () => {},
    openKnowledgeGraph: (scope) => graphScopes.push(scope),
    openBusinessReport: () => {},
  });
  const ctrl = make();
  ctrl.bindEvents();
  ctrl.selectRun('mis-1');
  const head = $('missions-detail-head');

  const status = textOf(findFirst(head, '.missions-detail-status'));
  for (const want of ['running', 'claude · opus', 'AgentInk', '1 shell']) assert.ok(status.includes(want), `status line misses ${want}: ${status}`);
  assert.equal(status.includes('subagent'), false, 'zero subagents stay out of the status line');
  assert.equal(status.includes('/work/agentink'), false);

  const info = findFirst(head, 'details.missions-detail-info');
  assert.equal(info.open, false);
  const body = textOf(findFirst(info, '.missions-detail-info-body'));
  for (const want of ['/work/agentink', 'mis-1', 'PID 33506', 'just gate', 'None (0)']) assert.ok(body.includes(want), `details miss ${want}: ${body}`);

  // Opening the details survives a live re-render and a new page load.
  info.open = true;
  info.listeners.toggle({ currentTarget: info });
  ctrl.render();
  assert.equal(findFirst(head, 'details.missions-detail-info').open, true);
  const next = make();
  next.selectRun('mis-1');
  assert.equal(findFirst(head, 'details.missions-detail-info').open, true);

  const items = findAll(findFirst(head, '.missions-more-pop'), 'button');
  assert.deepEqual(items.map(textOf), ['Mission Graph', 'Business Report', 'Delete history']);
  items[0].listeners.click();
  assert.deepEqual(graphScopes, [{ project: 'agentink', scopeKind: 'mission', missionId: 'mis-1' }]);

  // The filters belong to the Activity tab only.
  assert.equal($('mission-activity-tools').hidden, false);
  $('mission-tab-resume').listeners.click();
  assert.equal($('mission-activity-tools').hidden, true);
  await new Promise((r) => setImmediate(r));
});

test('hidden #view-missions skips feed/detail/resume work in render() while updating #nav-missions-count', async (t) => {
  const $ = installMissionDOM(t, 'en');
  const panel = createNode('section');
  panel.setAttribute('id', 'view-missions');
  panel.hidden = true;
  const navBadge = createNode('span');
  navBadge.setAttribute('id', 'nav-missions-count');
  const origGetById = globalThis.document.getElementById;
  globalThis.document.getElementById = (id) => {
    if (id === 'view-missions') return panel;
    if (id === 'nav-missions-count') return navBadge;
    return origGetById(id);
  };
  const prevES = globalThis.EventSource;
  globalThis.EventSource = class {
    addEventListener() {}
    close() {}
  };
  t.after(() => {
    globalThis.EventSource = prevES;
  });

  let fetchCalls = 0;
  t.mock.method(globalThis, 'fetch', async () => {
    fetchCalls += 1;
    return Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [], records: [] });
  });

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => [
      { mission_id: 'mis-1', project: 'agentink', profile: 'claude', status: 'running', activity_state: 'awaiting_permission', prompt: 'One' },
      { mission_id: 'mis-2', project: 'agentink', profile: 'agy', status: 'running', prompt: 'Two' },
    ],
    getExpeditions: () => [],
    getProjects: () => [{ slug: 'agentink', name: 'AgentInk' }],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    isActiveMission: (m) => m.status === 'running',
    isWaitingMission: () => false,
    openTimelineModal: () => {},
  });

  // Hidden panel: render() must update #nav-missions-count but skip DOM rebuild & /resume fetch.
  ctrl.render();
  assert.equal(navBadge.textContent, '2');
  assert.equal(navBadge.hidden, false);
  assert.equal(navBadge.classList.contains('has-critical'), true);
  assert.equal($('missions-feed').children.length, 0, 'hidden #view-missions must skip feed rebuild');
  assert.equal(fetchCalls, 0, 'hidden #view-missions must not fetch /resume');

  // updateNavBadge() is exposed directly for background badge sync.
  assert.equal(typeof ctrl.updateNavBadge, 'function');
  navBadge.textContent = '0';
  ctrl.updateNavBadge();
  assert.equal(navBadge.textContent, '2');

  // Becoming visible with { render: false } avoids duplicate render until caller triggers render().
  panel.hidden = false;
  ctrl.setVisible(true, { render: false });
  assert.equal($('missions-feed').children.length, 0, 'setVisible(true, { render: false }) must not render twice');

  ctrl.render();
  assert.ok($('missions-feed').children.length > 0, 'visible #view-missions renders feed on demand');
  await new Promise((r) => setImmediate(r));
});

test('setVisible(false) detaches timeline, empties #mtl-list, and resets changes visibility', async (t) => {
  const $ = installMissionDOM(t, 'en');
  const panel = createNode('section');
  panel.setAttribute('id', 'view-missions');
  panel.hidden = false;
  const origGetById = globalThis.document.getElementById;
  globalThis.document.getElementById = (id) => (id === 'view-missions' ? panel : origGetById(id));

  const streams = [];
  const prevES = globalThis.EventSource;
  globalThis.EventSource = class {
    constructor(url) {
      this.url = url;
      this.closed = false;
      streams.push(this);
    }
    addEventListener() {}
    close() {
      this.closed = true;
    }
  };
  t.after(() => {
    globalThis.EventSource = prevES;
  });

  let changesReads = 0;
  t.mock.method(globalThis, 'fetch', async (url) => {
    const u = String(url);
    if (u.includes('/activity')) {
      return Response.json({
        state: 'working',
        next_after: 1,
        has_more_before: false,
        records: [{ seq: 1, kind: 'assistant_message', at: '2026-12-21T12:00:00Z', text: { text: 'Hello' } }],
      });
    }
    if (u.includes('/changes')) {
      changesReads += 1;
      return Response.json({ mission_id: 'mis-1', root: '/repo', files: [], notes: [], revision: 1, open: null, finished: [] });
    }
    return Response.json({ where_left_off: {}, pending_questions: [], answered_questions: [] });
  });

  const ctrl = createMissionsController({
    el,
    showBanner: () => {},
    getMissions: () => [{ mission_id: 'mis-1', project: 'agentink', profile: 'claude', status: 'running', prompt: 'Hello' }],
    getExpeditions: () => [],
    getProjects: () => [{ slug: 'agentink', name: 'AgentInk' }],
    getProjectFilter: () => '',
    getPendingInbox: () => [],
    getHubStatus: () => ({ agent_launch_enabled: true }),
    isActiveMission: () => true,
    isWaitingMission: () => false,
    openTimelineModal: () => {},
  });

  ctrl.bindEvents();
  ctrl.setVisible(true);
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));

  assert.ok($('mtl-list').children.length > 0, 'visible mission renders timeline rows');
  assert.equal(streams.length, 1);
  assert.equal(streams[0].closed, false);

  // Switch to Changes tab, then leave Missions.
  $('mission-tab-changes').listeners.click();
  await new Promise((r) => setImmediate(r));
  const readsBeforeHide = changesReads;

  ctrl.setVisible(false);
  assert.equal($('mtl-list').children.length, 0, 'setVisible(false) must empty #mtl-list');
  assert.equal(streams[0].closed, true, 'setVisible(false) must close activity EventSource');

  // Re-entering Missions re-activates the Changes tab cleanly because ui.changesFor was reset.
  ctrl.setVisible(true);
  await new Promise((r) => setImmediate(r));
  assert.ok(changesReads > readsBeforeHide, 're-entering Missions must re-show Changes tab after reset');
  ctrl.setVisible(false);
});
