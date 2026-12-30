import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { registerHooks } from 'node:module';
import { fileURLToPath } from 'node:url';

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.endsWith('/pixi.min.js')) {
      return {
        shortCircuit: true,
        url: `data:text/javascript,
          export class Texture {
            constructor(id) { this.id = id; this.width = 232; this.height = 260; this.destroyed = false; }
            destroy() { this.destroyed = true; }
            static from(src) {
              const t = new Texture(src?.__url || 'tex');
              globalThis.__TEST_PIXI__?.textures?.push(t);
              return t;
            }
          }
          export class Container {
            constructor() { this.children = []; this.tint = 0xffffff; this.destroyed = false; }
            addChild(...nodes) { this.children.push(...nodes); }
            removeChildren() { const prev = this.children; this.children = []; return prev; }
            destroy() { this.destroyed = true; globalThis.__TEST_PIXI__?.destroyedNodes?.push(this); }
          }
          export class Sprite extends Container {
            constructor(tex) {
              super();
              this.texture = tex;
              this.anchor = { set() {} };
              this.scale = { set() {} };
              globalThis.__TEST_PIXI__?.spritesCreated?.push(this);
            }
          }
          export class Graphics extends Container {
            constructor() {
              super();
              globalThis.__TEST_PIXI__?.graphicsCreated?.push(this);
            }
            ellipse() { return this; }
            circle() { return this; }
            poly() { return this; }
            fill(opts) { this.lastFill = opts; return this; }
            stroke() { return this; }
          }
          export class Application {
            constructor() {
              this.stage = new Container();
              this.canvas = {
                parentNode: null,
                classList: { add() {} },
                setAttribute() {},
              };
              this.ticker = {
                started: true,
                stopCalls: 0,
                startCalls: 0,
                add() {},
                stop() { this.started = false; this.stopCalls += 1; },
                start() { this.started = true; this.startCalls += 1; },
              };
              globalThis.__TEST_PIXI__?.apps?.push(this);
            }
            async init() {
              if (globalThis.__TEST_PIXI__?.initGate) {
                await globalThis.__TEST_PIXI__.initGate;
              }
            }
            destroy() {}
          }
        `,
      };
    }
    return nextResolve(specifier, context);
  },
});

const { createPixiVillageStage } = await import('../assets/app/village-renderer.js');
const { createVillageController, defaultVillageLayout, getBlueprint } = await import('../assets/app/village.js');
const { worlds } = await import('../assets/app/worlds.js');

const FOREST_MANIFEST = JSON.parse(
  fs.readFileSync(path.join(path.dirname(fileURLToPath(import.meta.url)), '../assets/worlds/forest/world.json'), 'utf8'),
);
if (!worlds.has('forest')) {
  worlds.register(FOREST_MANIFEST);
}

import {
  EDO_BUILDING_META,
  getEdoBuildingSpriteUrl,
} from '../assets/app/village-edo-sprites.js';
import {
  THEME_EDO,
  THEME_FOREST,
  computeIsoProjection,
  expandLayoutIfNeeded,
  gridSizeForBuildingCount,
  normalizeTheme,
  resolveGridSize,
  resolveLabelCollisions,
  synthesizeFallbackTerrain,
  validateBuildingPlacement,
} from '../assets/app/village-rules.js';

test('dynamic grid size tiers scale monotonically with building count', () => {
  assert.equal(gridSizeForBuildingCount(0), 8);
  assert.equal(gridSizeForBuildingCount(6), 8);
  assert.equal(gridSizeForBuildingCount(7), 10);
  assert.equal(gridSizeForBuildingCount(9), 10);
  assert.equal(gridSizeForBuildingCount(10), 10);
  assert.equal(gridSizeForBuildingCount(11), 12);
  assert.equal(gridSizeForBuildingCount(16), 12);
  assert.equal(gridSizeForBuildingCount(17), 14);
  assert.equal(gridSizeForBuildingCount(24), 14);
});

test('validateBuildingPlacement enforces Chebyshev >= 2 spacing and terrain rules', () => {
  const layout = {
    gridSize: 10,
    theme: THEME_EDO,
    buildings: [{ id: 'b-forge', type: 'forge', label: 'Katana Forge', gx: 4, gy: 4 }],
    roads: ['4,5'],
    tiles: [
      { gx: 2, gy: 4, kind: 'water', elevation: 0, prop: '' },
      { gx: 2, gy: 5, kind: 'bridge', elevation: 0, prop: '' },
      { gx: 7, gy: 7, kind: 'grass', elevation: 1, prop: 'sakura' },
    ],
  };

  // Direct overlap, orthogonal adjacent, and diagonal adjacent are all rejected.
  assert.equal(validateBuildingPlacement(layout, 4, 4).code, 'occupied');
  assert.equal(validateBuildingPlacement(layout, 5, 4).code, 'too_close');
  assert.equal(validateBuildingPlacement(layout, 3, 3).code, 'too_close');
  assert.equal(validateBuildingPlacement(layout, 5, 5).code, 'too_close');

  // Moving the same building ignores its own old tile.
  assert.equal(validateBuildingPlacement(layout, 5, 4, 'b-forge').ok, true);

  // Water and bridge are unbuildable.
  assert.equal(validateBuildingPlacement(layout, 2, 4).code, 'water');
  assert.equal(validateBuildingPlacement(layout, 2, 5).code, 'bridge');

  // Out of bounds rejected.
  assert.equal(validateBuildingPlacement(layout, 10, 0).code, 'bounds');

  // Valid tile at distance >= 2 on elevated grass with prop is allowed.
  assert.equal(validateBuildingPlacement(layout, 7, 7).ok, true);
});

test('expandLayoutIfNeeded grows island and centers existing coordinates', () => {
  const layout = {
    gridSize: 8,
    theme: THEME_FOREST,
    buildings: [
      { id: 'b1', type: 'forge', label: 'Forge', gx: 1, gy: 1 },
      { id: 'b2', type: 'oak', label: 'Oak', gx: 3, gy: 1 },
      { id: 'b3', type: 'gate', label: 'Gate', gx: 5, gy: 1 },
      { id: 'b4', type: 'garrison', label: 'Garrison', gx: 1, gy: 3 },
      { id: 'b5', type: 'library', label: 'Library', gx: 3, gy: 3 },
      { id: 'b6', type: 'posthouse', label: 'Post', gx: 5, gy: 3 },
    ],
    roads: ['2,2'],
    tiles: [{ gx: 6, gy: 6, kind: 'water', elevation: 0, prop: '' }],
  };

  const next = expandLayoutIfNeeded(layout, 7);
  assert.equal(next.expanded, true);
  assert.equal(next.gridSize, 10);
  assert.equal(next.shift, 1);
  assert.deepEqual({ gx: next.buildings[0].gx, gy: next.buildings[0].gy }, { gx: 2, gy: 2 });
  assert.equal(next.roads[0], '3,3');
  assert.deepEqual({ gx: next.tiles[0].gx, gy: next.tiles[0].gy }, { gx: 7, gy: 7 });
});

test('synthesizeFallbackTerrain creates biome props without touching buildings or roads', () => {
  const layout = {
    gridSize: 10,
    theme: THEME_EDO,
    buildings: [{ id: 'b1', type: 'forge', label: 'Forge', gx: 0, gy: 0 }],
    roads: ['1,0'],
    tiles: [],
  };

  const tiles = synthesizeFallbackTerrain(layout, 'kyoto-fallback');
  assert.ok(tiles.length > 0);
  for (const t of tiles) {
    assert.notEqual(`${t.gx},${t.gy}`, '0,0');
    assert.notEqual(`${t.gx},${t.gy}`, '1,0');
  }
  assert.ok(tiles.some((t) => t.prop === 'sakura' || t.prop === 'bamboo' || t.kind === 'plaza'));
});

test('resolveLabelCollisions eliminates overlapping label boxes cleanly', () => {
  const boxes = [
    { id: 'a', x: 500, y: 400, w: 150, h: 36 },
    { id: 'b', x: 520, y: 406, w: 150, h: 36 },
    { id: 'c', x: 510, y: 412, w: 150, h: 36 },
  ];

  const offsets = resolveLabelCollisions(boxes, { width: 1600, height: 900 });
  const placed = boxes.map((b) => {
    const off = offsets.get(b.id);
    return { ...b, x: b.x + off.dx, y: b.y + off.dy };
  });

  for (let i = 0; i < placed.length; i += 1) {
    for (let j = i + 1; j < placed.length; j += 1) {
      const a = placed[i];
      const b = placed[j];
      const overlapX = (a.w + b.w) / 2 - Math.abs(a.x - b.x);
      const overlapY = (a.h + b.h) / 2 - Math.abs(a.y - b.y);
      assert.ok(!(overlapX > 0 && overlapY > 0), `labels ${a.id} and ${b.id} still overlap`);
    }
  }
});

test('computeIsoProjection keeps all corners inside 1600x900 for grid sizes 8..14', () => {
  for (const size of [8, 10, 12, 14]) {
    const proj = computeIsoProjection(size, 1600, 900);
    const corners = [
      proj.toScreen(0, 0, 1),
      proj.toScreen(size - 1, 0, 0),
      proj.toScreen(0, size - 1, 0),
      proj.toScreen(size - 1, size - 1, 0),
    ];
    for (const pt of corners) {
      assert.ok(pt.x > 40 && pt.x < 1560, `size=${size} x=${pt.x} out of bounds`);
      assert.ok(pt.y > 40 && pt.y < 860, `size=${size} y=${pt.y} out of bounds`);
    }
  }
  assert.equal(normalizeTheme('japan'), THEME_EDO);
  assert.equal(normalizeTheme(''), THEME_FOREST);
  assert.equal(resolveGridSize({ buildings: new Array(12).fill({ gx: 0, gy: 0 }) }), 12);
});

test('EDO_BUILDING_META covers all 9 building blueprints and sprite helper is headless-safe', () => {
  const types = ['posthouse', 'guildboard', 'watchtower', 'windmill', 'forge', 'gate', 'oak', 'garrison', 'library'];
  for (const t of types) {
    assert.ok(EDO_BUILDING_META[t]?.name, `missing EN name for ${t}`);
    assert.ok(EDO_BUILDING_META[t]?.namePl, `missing PL name for ${t}`);
    assert.equal(typeof getEdoBuildingSpriteUrl(t), 'string');
  }
});

test('INK-16 regression: app.js never clears state.layouts on VillageLayoutUpdated and guards refreshAll with villageMutationSeq', () => {
  const here = path.dirname(fileURLToPath(import.meta.url));
  const appSrc = fs.readFileSync(path.join(here, '..', 'assets', 'app.js'), 'utf8');
  assert.ok(appSrc.includes('villageMutationSeq'), 'app.js must track villageMutationSeq to avoid stale refreshAll overwrites');
  assert.ok(appSrc.includes('refreshProjectVillage'), 'app.js must atomically refresh single project village on VillageLayoutUpdated');
  const idx = appSrc.indexOf("evt === 'VillageLayoutUpdated'");
  assert.ok(idx > 0, 'expected VillageLayoutUpdated handler');
  const block = appSrc.slice(idx, idx + 360);
  assert.ok(!block.includes('state.layouts.delete('), 'VillageLayoutUpdated handler must NOT synchronously delete state.layouts');
  assert.ok(block.includes('refreshProjectVillage('), 'VillageLayoutUpdated handler must call refreshProjectVillage');
});

test('village-renderer destroys removed sprites/particles (preserving TEXTURE_CACHE), memoizes render signature, re-tints particles on dark mode, and handles async-safe setPaused', async (t) => {
  const pixiLog = { apps: [], spritesCreated: [], graphicsCreated: [], destroyedNodes: [], textures: [], initGate: null };
  let releaseInit;
  pixiLog.initGate = new Promise((r) => { releaseInit = r; });

  const prevPixi = globalThis.__TEST_PIXI__;
  const prevWin = globalThis.window;
  const prevDoc = globalThis.document;
  const prevImage = globalThis.Image;

  globalThis.__TEST_PIXI__ = pixiLog;
  globalThis.window = { matchMedia: () => ({ matches: false }) };
  globalThis.Image = class {
    constructor() { this.naturalWidth = 232; this.naturalHeight = 260; }
    async decode() {}
  };
  globalThis.document = {
    createElement: (tag) => ({
      tagName: tag.toUpperCase(),
      width: 0,
      height: 0,
      getContext: () => ({ drawImage() {} }),
    }),
  };

  t.after(() => {
    globalThis.__TEST_PIXI__ = prevPixi;
    globalThis.window = prevWin;
    globalThis.document = prevDoc;
    globalThis.Image = prevImage;
  });

  const stage = createPixiVillageStage();
  assert.equal(typeof stage.setPaused, 'function', 'createPixiVillageStage must expose setPaused()');

  const host = {
    children: [],
    prepend(node) {
      node.parentNode = this;
      this.children.unshift(node);
    },
  };
  const layout = defaultVillageLayout();

  // Start render while async init is pending, then pause before init completes.
  const firstRender = stage.render(host, layout, { isDark: false, projectName: 'AgentInk' });
  stage.setPaused(true);
  releaseInit();
  await firstRender;

  assert.equal(pixiLog.apps.length, 1);
  assert.equal(pixiLog.apps[0].ticker.stopCalls, 1, 'ticker must stop immediately after async init when paused=true');
  assert.equal(pixiLog.apps[0].ticker.started, false);

  stage.setPaused(false);
  assert.equal(pixiLog.apps[0].ticker.startCalls, 1);
  assert.equal(pixiLog.apps[0].ticker.started, true);

  // Second render with identical layout & options must skip rebuilding sprites/particles.
  const spritesAfterFirst = pixiLog.spritesCreated.length;
  const graphicsAfterFirst = pixiLog.graphicsCreated.length;
  const destroyedBeforeSecond = pixiLog.destroyedNodes.length;
  await stage.render(host, layout, { isDark: false, projectName: 'AgentInk' });
  assert.equal(pixiLog.spritesCreated.length, spritesAfterFirst, 'unchanged render signature must skip rebuilding sprites');
  assert.equal(pixiLog.graphicsCreated.length, graphicsAfterFirst, 'unchanged render signature must skip rebuilding particles');
  assert.equal(pixiLog.destroyedNodes.length, destroyedBeforeSecond);

  // Switching to dark mode must rebuild, destroy old sprites & old particles, re-tint particles, and preserve TEXTURE_CACHE.
  await stage.render(host, layout, { isDark: true, projectName: 'AgentInk' });
  assert.ok(pixiLog.graphicsCreated.length > graphicsAfterFirst, 'dark mode switch must rebuild and re-tint particles');
  assert.ok(pixiLog.destroyedNodes.length > destroyedBeforeSecond, 'removed sprites and particles must be destroyed on rebuild');
  assert.equal(pixiLog.textures.some((tex) => tex.destroyed), false, 'shared TEXTURE_CACHE textures must never be destroyed');

  stage.dispose();
});

test('village controller guards hidden renders, exposes setVisible, reuses mounted Pixi host, and runs single rAF nudgeRenderedLabels', async (t) => {
  const prevWin = globalThis.window;
  const prevDoc = globalThis.document;
  const prevRAF = globalThis.requestAnimationFrame;
  const prevWebGL = globalThis.WebGLRenderingContext;

  const makeNode = (tag) => {
    const classes = new Set();
    const node = {
      nodeType: 1,
      tagName: tag.toUpperCase(),
      attributes: {},
      children: [],
      childNodes: [],
      parentNode: null,
      dataset: {},
      style: {},
      hidden: false,
      disabled: false,
      get className() { return [...classes].join(' '); },
      set className(v) { classes.clear(); for (const c of String(v ?? '').split(/\s+/).filter(Boolean)) classes.add(c); },
      classList: {
        add: (...c) => c.forEach((x) => classes.add(x)),
        remove: (...c) => c.forEach((x) => classes.delete(x)),
        contains: (c) => classes.has(c),
        toggle: (c, f) => { const on = f === undefined ? !classes.has(c) : Boolean(f); if (on) classes.add(c); else classes.delete(c); return on; },
      },
      setAttribute(k, v) { this.attributes[k] = String(v); if (k === 'class') this.className = String(v); },
      getAttribute(k) { return this.attributes[k] ?? null; },
      append(...nodes) {
        for (const n of nodes) {
          if (n === null || n === undefined || n === false) continue;
          const child = typeof n === 'string' ? { nodeType: 3, textContent: n, parentNode: this } : n;
          child.parentNode = this;
          this.children.push(child);
        }
        this.childNodes = this.children;
      },
      prepend(...nodes) {
        const items = [];
        for (const n of nodes) {
          if (!n) continue;
          n.parentNode = this;
          items.push(n);
        }
        this.children.unshift(...items);
        this.childNodes = this.children;
      },
      replaceChildren(...nodes) {
        for (const c of this.children) c.parentNode = null;
        this.children = [];
        this.append(...nodes);
      },
      addEventListener() {},
      getBoundingClientRect() {
        bcrCalls += 1;
        return { left: 0, top: 0, width: 1000, height: 600 };
      },
      querySelector(sel) {
        return this.querySelectorAll(sel)[0] ?? null;
      },
      querySelectorAll(sel) {
        const out = [];
        const walk = (n) => {
          for (const c of n.children ?? []) {
            if (c.nodeType !== 1) continue;
            if (sel === '.iso-pixi-host' && c.classList.contains('iso-pixi-host')) out.push(c);
            else if (sel === '.iso-board-wrap' && c.classList.contains('iso-board-wrap')) out.push(c);
            else if (sel === '.iso-viewport' && c.classList.contains('iso-viewport')) out.push(c);
            else if (sel === '.iso-board' && c.classList.contains('iso-board')) out.push(c);
            else if (sel === '.iso-building .settlers-overhead' && c.classList.contains('settlers-overhead')) out.push(c);
            walk(c);
          }
        };
        walk(this);
        return out;
      },
    };
    return node;
  };

  let bcrCalls = 0;
  const rafQueue = [];
  const viewVillage = makeNode('section');
  viewVillage.hidden = true;
  const stageEl = makeNode('div');
  const mobileEl = makeNode('div');
  const inspectorEl = makeNode('div');
  const byId = new Map([
    ['view-village', viewVillage],
    ['village-stage', stageEl],
    ['village-mobile-buildings', mobileEl],
    ['building-inspector', inspectorEl],
  ]);

  globalThis.window = { matchMedia: () => ({ matches: false }) };
  globalThis.WebGLRenderingContext = function WebGLRenderingContext() {};
  globalThis.requestAnimationFrame = (fn) => {
    rafQueue.push(fn);
    return rafQueue.length;
  };
  globalThis.document = {
    documentElement: { lang: 'en', dataset: { theme: 'light' } },
    createElement: (tag) => makeNode(tag),
    createElementNS: (_ns, tag) => makeNode(tag),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => byId.get(id) ?? null,
    querySelector: () => null,
    querySelectorAll: () => [],
  };

  t.after(() => {
    globalThis.window = prevWin;
    globalThis.document = prevDoc;
    globalThis.requestAnimationFrame = prevRAF;
    globalThis.WebGLRenderingContext = prevWebGL;
  });

  const el = (tag, attrs = {}, ...children) => {
    const n = makeNode(tag);
    for (const [k, v] of Object.entries(attrs ?? {})) {
      if (v === undefined || v === null || v === false) continue;
      if (k === 'class') n.className = v;
      else if (k === 'dataset') Object.assign(n.dataset, v);
      else if (k === 'style') Object.assign(n.style, v);
      else if (k.startsWith('on') && typeof v === 'function') n.addEventListener(k.slice(2).toLowerCase(), v);
      else n.setAttribute(k, String(v));
    }
    n.append(...children.flat());
    return n;
  };

  const layout = defaultVillageLayout();
  const state = { selectedBuildingId: 'b-forge', movingBuildingId: null, buildMode: false, buildTool: 'place', selectedBlueprint: 'library', missions: [] };
  const proj = { slug: 'agentink', name: 'AgentInk', type: 'go' };

  const ctrl = createVillageController({
    state,
    el,
    svgEl: (tag, attrs = {}, ...children) => el(tag, attrs, ...children),
    showBanner: () => {},
    getActiveVillageProject: () => proj,
    getVillageLayout: () => layout,
    saveVillageLayout: () => {},
    projectTaskTotals: () => ({ done: 1, total: 2, remaining: 1, pct: 50, blocked: 0, critical: 0 }),
    getBuildingMetrics: (_p, bld) => ({
      kind: getBlueprint(bld.type).kind,
      count: 0, total: 0, pct: 0, badgeText: '0', blocked: false, working: false, queued: false,
      specs: [], questions: [], missions: [], activeMissions: [],
    }),
    isWaitingMission: () => false,
    missionActivityLabel: () => '',
    renderInlineMarkdown: (s) => [s],
    renderMissionRow: () => makeNode('div'),
    openMissionDialog: () => {},
    openQuestionDialog: () => {},
    openSpecDialog: () => {},
    selectProjectFilter: () => {},
    refreshAll: async () => {},
    switchView: () => {},
  });

  assert.equal(typeof ctrl.setVisible, 'function', 'village controller must expose setVisible()');

  // When #view-village is hidden, renderVillageView() must bail out early.
  ctrl.renderVillageView();
  assert.equal(stageEl.children.length, 0, 'hidden #view-village must skip stage render');

  // Reveal #view-village and render.
  viewVillage.hidden = false;
  ctrl.setVisible(true);
  ctrl.renderVillageView();
  const firstPixiHost = stageEl.querySelector('.iso-pixi-host');
  assert.ok(firstPixiHost, 'visible village must mount .iso-pixi-host');
  assert.equal(bcrCalls, 0, 'nudgeRenderedLabels must not force synchronous layout reflow before rAF');
  assert.equal(rafQueue.length, 1, 'nudgeRenderedLabels must be scheduled once via requestAnimationFrame');

  // Re-rendering while mounted must preserve the exact .iso-pixi-host node (no canvas detach/re-parent).
  ctrl.renderVillageView();
  const secondPixiHost = stageEl.querySelector('.iso-pixi-host');
  assert.equal(secondPixiHost, firstPixiHost, 'must reuse existing .iso-pixi-host across renders');

  // Explicitly hiding via setVisible(false) skips renders even if DOM hidden wasn't toggled yet.
  ctrl.setVisible(false);
  const rafBeforeHidden = rafQueue.length;
  ctrl.renderVillageView();
  assert.equal(rafQueue.length, rafBeforeHidden, 'setVisible(false) must guard renderVillageView()');
  await new Promise((r) => setImmediate(r));
});
