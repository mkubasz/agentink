/* Scout shows what an agent wrote with its hidden characters spelled out, and its
   editors work on the text as it is. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.endsWith('/pixi.min.js')) {
      return {
        shortCircuit: true,
        url: `data:text/javascript,
          export class Texture { static from() { return {}; } }
          export class TextStyle { constructor(opts) { this.opts = opts; } }
          export class Container {
            constructor() { this.children = []; this.scale = { set() {} }; }
            addChild(...nodes) { this.children.push(...nodes); }
            removeChild(node) { const i = this.children.indexOf(node); if (i >= 0) this.children.splice(i, 1); }
            removeChildren() { const prev = this.children; this.children = []; return prev; }
            on() {}
            destroy() {}
          }
          export class Graphics extends Container {
            rect() { return this; }
            roundRect() { return this; }
            ellipse() { return this; }
            circle() { return this; }
            poly() { return this; }
            moveTo() { return this; }
            lineTo() { return this; }
            quadraticCurveTo() { return this; }
            fill() { return this; }
            stroke() { return this; }
          }
          export class Sprite extends Container {
            constructor(tex) { super(); this.texture = tex || { width: 64, height: 64 }; this.anchor = { set() {} }; }
          }
          export class Text extends Container {
            constructor() { super(); this.width = 40; this.anchor = { set() {} }; }
          }
          export class Application {
            constructor() {
              this.stage = new Container();
              this.canvas = { setAttribute() {} };
              this.renderer = { resize() {} };
              this.ticker = {
                started: true,
                stopCalls: 0,
                startCalls: 0,
                add() {},
                stop() { this.started = false; this.stopCalls += 1; },
                start() { this.started = true; this.startCalls += 1; },
              };
              globalThis.__TEST_SCOUT_PIXI__?.apps?.push(this);
            }
            async init() {
              if (globalThis.__TEST_SCOUT_PIXI__?.initGate) {
                await globalThis.__TEST_SCOUT_PIXI__.initGate;
              }
            }
            destroy() {}
          }
        `,
      };
    }
    if (specifier.startsWith('/assets/')) return nextResolve(new URL(`..${specifier}`, import.meta.url).href, context);
    return nextResolve(specifier, context);
  },
});

const { createScoutController } = await import('../assets/scout.js');
const { ScoutPixiMap } = await import('../assets/scout-map.js');

class Node {
  constructor(tag, attrs = {}) {
    Object.assign(this, { tag, attrs, children: [], hidden: false, value: attrs.value ?? '', dataset: {}, classList: { toggle() {}, add() {}, remove() {}, contains: () => false } });
  }
  append(...nodes) {
    this.children.push(...nodes);
  }
  replaceChildren(...nodes) {
    this.children = nodes;
  }
  setAttribute(k, v) {
    this.attrs[k] = v;
  }
  addEventListener() {}
  querySelector() {
    return null;
  }
  querySelectorAll() {
    return [];
  }
  get text() {
    return this.children.map((c) => c?.text ?? String(c ?? '')).join('');
  }
  all(want) {
    return this.children.flatMap((c) => (c instanceof Node ? [...(want(c) ? [c] : []), ...c.all(want)] : []));
  }
}

const HIDDEN = /[\u001b\u202e]/;

function openScout(t, answers) {
  const ids = new Map(['view-scout', 'scout-scholar-plan', 'scout-report-panel'].map((id) => [id, new Node('section')]));
  globalThis.document = { documentElement: { lang: 'en' }, getElementById: (id) => ids.get(id) ?? null, querySelector: () => null, querySelectorAll: () => [], createElement: (tag) => new Node(tag) };
  t.after(() => delete globalThis.document);
  const sent = [];
  const said = [];
  const scout = createScoutController({
    apiFetch: async (url, options = {}) => {
      if (options.method) sent.push(JSON.parse(options.body));
      const answer = answers[url];
      if (answer instanceof Error) throw answer;
      return structuredClone(answer ?? []);
    },
    el: (tag, attrs, ...children) => {
      const node = new Node(tag, attrs);
      node.append(...children);
      return node;
    },
    renderMarkdown: (md) => [md],
    showBanner: (text) => said.push(text),
    getProjects: () => [],
    getHubStatus: () => ({}),
    copyText: (text) => sent.push(text),
  });
  const button = (host, text) => ids.get(host).all((n) => n.tag === 'button' && n.text === text)[0];
  return { scout, sent, said, plan: ids.get('scout-scholar-plan'), report: ids.get('scout-report-panel'), button };
}

const trip = {
  id: 'E1',
  topic: 'marks',
  status: 'planned',
  objective: 'read \u202eabc',
  scholar_note: 'mind \u202ethis\u001b[31m',
  equipment_ids: ['eq'],
  waypoints: [{ id: 'w1', title: 'one\u202e', goal: 'go\u202e', status: 'active' }],
  report_markdown: '# end\u202e',
  has_report: true,
};

test('a plan is shown with what hides in it, and saved as it was written', async (t) => {
  const { scout, sent, plan, button } = openScout(t, { '/v1/scout/expeditions': [{ id: 'E1', topic: 'marks' }], '/v1/scout/expeditions/E1': trip });
  await scout.refreshData();
  scout.render();
  assert.match(plan.text, /mind ‹U\+202E›this/);
  assert.doesNotMatch(plan.text, HIDDEN);

  button('scout-scholar-plan', 'Edit plan').attrs.onClick();
  await plan.all((n) => n.tag === 'form')[0].attrs.onSubmit({ preventDefault() {} });
  const { objective, scholar_note, equipment_ids, waypoints } = trip;
  assert.deepEqual(sent, [{ objective, scholar_note, equipment_ids, waypoints }]);
});

test('a report is edited and copied as it was written', async (t) => {
  const { scout, sent, report, button } = openScout(t, { '/v1/scout/expeditions': [{ id: 'E1' }], '/v1/scout/expeditions/E1': trip });
  await scout.refreshData();
  scout.setActiveTab('report');
  button('scout-report-panel', 'Copy MD').attrs.onClick();
  assert.deepEqual(sent, [trip.report_markdown]);
  button('scout-report-panel', 'Edit report').attrs.onClick();
  assert.equal(report.all((n) => n.tag === 'textarea')[0].value, trip.report_markdown);
});

test('an expedition that was not read is not edited', async (t) => {
  const { scout, button } = openScout(t, { '/v1/scout/expeditions': [{ ...trip, scholar_note: 'mind ‹U+202E›this' }], '/v1/scout/expeditions/E1': new Error('offline') });
  await scout.refreshData();
  scout.render();
  assert.equal(button('scout-scholar-plan', 'Edit plan').attrs.disabled, true);
  scout.setActiveTab('report');
  assert.equal(button('scout-report-panel', 'Edit report').attrs.disabled, true);
});

test('a report that cannot be read again closes its editor', async (t) => {
  const answers = { '/v1/scout/expeditions': [{ id: 'E1' }], '/v1/scout/expeditions/E1': trip };
  const { scout, report, button } = openScout(t, answers);
  await scout.refreshData();
  scout.setActiveTab('report');
  button('scout-report-panel', 'Edit report').attrs.onClick();
  const editors = () => report.all((n) => n.tag === 'textarea').length;
  assert.equal(editors(), 1);
  answers['/v1/scout/expeditions/E1'] = new Error('offline');
  await scout.refreshData();
  scout.render();
  assert.equal(editors(), 0);
});

test('ScoutPixiMap.setPaused stops ticker immediately after async init and resumes cleanly', async (t) => {
  const pixiLog = { apps: [], initGate: null };
  let releaseInit;
  pixiLog.initGate = new Promise((r) => { releaseInit = r; });

  const prevPixi = globalThis.__TEST_SCOUT_PIXI__;
  const prevWin = globalThis.window;
  const prevDoc = globalThis.document;
  globalThis.__TEST_SCOUT_PIXI__ = pixiLog;
  globalThis.window = { devicePixelRatio: 1, matchMedia: () => ({ matches: false }) };
  globalThis.document = { documentElement: { lang: 'en', dataset: { theme: 'light' } } };
  t.after(() => {
    globalThis.__TEST_SCOUT_PIXI__ = prevPixi;
    globalThis.window = prevWin;
    globalThis.document = prevDoc;
  });

  const host = new Node('div');
  host.getBoundingClientRect = () => ({ width: 760, height: 440 });
  const map = new ScoutPixiMap(host);
  assert.equal(typeof map.setPaused, 'function', 'ScoutPixiMap must expose setPaused()');

  const initRun = map.ensureInit();
  map.setPaused(true);
  releaseInit();
  await initRun;

  assert.equal(pixiLog.apps.length, 1);
  assert.equal(pixiLog.apps[0].ticker.stopCalls, 1, 'ticker must stop immediately after async init when paused=true');
  assert.equal(pixiLog.apps[0].ticker.started, false);

  map.setPaused(false);
  assert.equal(pixiLog.apps[0].ticker.startCalls, 1);
  assert.equal(pixiLog.apps[0].ticker.started, true);

  map.setPaused(true);
  assert.equal(pixiLog.apps[0].ticker.stopCalls, 2);
  assert.equal(pixiLog.apps[0].ticker.started, false);
  map.destroy();
});

test('scoutController.setVisible pauses and resumes Pixi ticker and exposes updateNavBadge', async (t) => {
  const pixiLog = { apps: [], initGate: null };
  const prevPixi = globalThis.__TEST_SCOUT_PIXI__;
  const prevWin = globalThis.window;
  globalThis.__TEST_SCOUT_PIXI__ = pixiLog;
  globalThis.window = { devicePixelRatio: 1, matchMedia: () => ({ matches: false }) };
  t.after(() => {
    globalThis.__TEST_SCOUT_PIXI__ = prevPixi;
    globalThis.window = prevWin;
  });

  const ids = new Map([
    ['view-scout', new Node('section')],
    ['scout-pixi-stage', Object.assign(new Node('div'), { getBoundingClientRect: () => ({ width: 760, height: 440 }) })],
    ['nav-scout-count', new Node('span')],
  ]);
  const prevDoc = globalThis.document;
  globalThis.document = {
    documentElement: { lang: 'en', dataset: { theme: 'light' } },
    getElementById: (id) => ids.get(id) ?? null,
    querySelector: () => null,
    querySelectorAll: () => [],
    createElement: (tag) => new Node(tag),
  };
  t.after(() => {
    globalThis.document = prevDoc;
  });

  const scout = createScoutController({
    apiFetch: async (url) => {
      if (url === '/v1/scout/expeditions') return [{ id: 'E1', topic: 'Test', status: 'running' }];
      if (url === '/v1/scout/expeditions/E1') return { ...trip, status: 'running' };
      return [];
    },
    el: (tag, attrs, ...children) => {
      const node = new Node(tag, attrs);
      node.append(...children);
      return node;
    },
    renderMarkdown: (md) => [md],
    showBanner: () => {},
    getProjects: () => [],
    getHubStatus: () => ({}),
    copyText: () => {},
  });

  assert.equal(typeof scout.setVisible, 'function', 'scoutController must expose setVisible()');
  assert.equal(typeof scout.updateNavBadge, 'function', 'scoutController must expose updateNavBadge()');

  await scout.refreshData();
  ids.get('view-scout').hidden = true;
  scout.updateNavBadge();
  assert.equal(ids.get('nav-scout-count').textContent, '1');
  assert.equal(ids.get('nav-scout-count').hidden, false);

  ids.get('view-scout').hidden = false;
  scout.render();
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.equal(pixiLog.apps.length, 1);

  scout.setVisible(false);
  assert.equal(pixiLog.apps[0].ticker.started, false, 'scoutController.setVisible(false) must pause Pixi ticker');

  scout.setVisible(true);
  assert.equal(pixiLog.apps[0].ticker.started, true, 'scoutController.setVisible(true) must resume Pixi ticker');
});
