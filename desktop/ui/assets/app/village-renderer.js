/* PixiJS v8 modular isometric village terrain & nature renderer (img2pixi2d scene architecture).
   Uses vendored CSP-safe PixiJS v8 (/assets/vendor/pixi.min.js) with real illustrated RGBA WebP
   modular terrain tiles & nature props for both Forest Herbarium and Old Japan (Edo) biomes
   across dynamic 8x8..14x14 islands, plus subtle ticker-driven ambient particles. */

import { Application, Container, Graphics, Sprite, Texture } from '../vendor/pixi.min.js';
import { propSpec, textureUrls, worlds } from './worlds.js';
import {
  computeIsoProjection,
  indexTerrainTiles,
  normalizeTheme,
  resolveGridSize,
  synthesizeFallbackTerrain,
  validateBuildingPlacement,
} from './village-rules.js';

const TILE_EQUATOR_Y = 104;
const TILE_TEX_H = 260;
const TILE_DIAMOND_W = 232;

/* Ground and prop textures come from the active world pack (assets/worlds/<id>/world.json, ADR 0029). */
function packFor(theme) {
  return worlds.get(theme) ?? worlds.get('forest');
}

const TEXTURE_CACHE = new Map();
let preloadPromises = new Map();

function tileHash(gx, gy) {
  let h = (gx * 374761393 + gy * 668265263) ^ 0x5bf03635;
  h = Math.imul(h ^ (h >>> 13), 1274126177);
  return ((h ^ (h >>> 16)) >>> 0) / 4294967296;
}

async function loadImageTexture(url) {
  const img = new Image();
  img.decoding = 'async';
  img.src = url;
  await img.decode();
  const offscreen = document.createElement('canvas');
  offscreen.width = img.naturalWidth || img.width;
  offscreen.height = img.naturalHeight || img.height;
  const ctx = offscreen.getContext('2d');
  if (!ctx) return null;
  ctx.drawImage(img, 0, 0);
  return Texture.from(offscreen);
}

async function loadThemeTextures(theme) {
  const pack = packFor(theme);
  const key = pack?.id ?? 'forest';
  if (preloadPromises.has(key)) {
    return preloadPromises.get(key);
  }
  const urls = textureUrls(pack);
  const p = Promise.all(
    urls.map(async (url) => {
      if (TEXTURE_CACHE.has(url)) return;
      const tex = await loadImageTexture(url);
      if (tex) TEXTURE_CACHE.set(url, tex);
    }),
  ).catch(() => {
    preloadPromises.delete(key);
  });
  preloadPromises.set(key, p);
  return p;
}

function getTex(url) {
  return TEXTURE_CACHE.get(url) || null;
}

function prefersReducedMotion() {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/**
 * Creates a reusable host-owned PixiJS v8 village stage renderer with clean scene ownership:
 * sceneRoot -> terrainLayer, buildOverlayLayer, propLayer, particleLayer.
 */
export function createPixiVillageStage() {
  let app = null;
  let initPromise = null;
  let destroyed = false;
  let paused = false;
  let sceneRoot = null;
  let terrainLayer = null;
  let buildOverlayLayer = null;
  let propLayer = null;
  let particleLayer = null;
  let particles = [];
  let activeTheme = 'forest';
  let activeDark = null;
  let lastRenderSignature = '';
  let lastRenderToken = 0;

  function setPaused(nextPaused) {
    paused = Boolean(nextPaused);
    if (!app?.ticker) return;
    if (paused) app.ticker.stop();
    else app.ticker.start();
  }

  async function ensureInit() {
    if (destroyed) return null;
    if (app) return app;
    if (initPromise) return initPromise;
    if (typeof window === 'undefined' || typeof document === 'undefined') return null;

    initPromise = (async () => {
      try {
        const instance = new Application();
        await instance.init({
          width: 1600,
          height: 900,
          backgroundAlpha: 0,
          antialias: true,
          autoDensity: false,
          resolution: 1,
        });
        if (destroyed) {
          instance.destroy(true);
          return null;
        }
        instance.canvas.classList.add('iso-terrain-canvas', 'iso-pixi-canvas');
        instance.canvas.setAttribute('role', 'img');

        sceneRoot = new Container();
        sceneRoot.label = 'village-scene-root';

        terrainLayer = new Container();
        terrainLayer.label = 'terrain-tiles';
        terrainLayer.sortableChildren = true;

        buildOverlayLayer = new Container();
        buildOverlayLayer.label = 'build-mode-overlays';

        propLayer = new Container();
        propLayer.label = 'nature-props';
        propLayer.sortableChildren = true;

        particleLayer = new Container();
        particleLayer.label = 'ambient-particles';

        sceneRoot.addChild(terrainLayer, buildOverlayLayer, propLayer, particleLayer);
        instance.stage.addChild(sceneRoot);

        // Single host ticker drives subtle drifting sakura petals / forest sunlit motes
        instance.ticker.add((ticker) => {
          if (destroyed || prefersReducedMotion() || !particles.length) return;
          const dt = Math.min(2, ticker.deltaTime || 1);
          for (const p of particles) {
            p.t += 0.018 * dt;
            p.node.x += (p.vx + Math.sin(p.t) * p.sway) * dt;
            p.node.y += p.vy * dt;
            p.node.rotation += p.spin * dt;
            if (p.node.y > 820 || p.node.x > 1520 || p.node.x < 80) {
              p.node.x = 260 + Math.random() * 1080;
              p.node.y = 80 + Math.random() * 180;
            }
          }
        });

        app = instance;
        if (paused) {
          instance.ticker.stop();
        }
        return app;
      } catch {
        return null;
      }
    })();

    return initPromise;
  }

  function rebuildParticles(theme, isDark) {
    if (!particleLayer) return;
    for (const child of particleLayer.removeChildren()) {
      child.destroy();
    }
    particles = [];
    if (prefersReducedMotion()) return;

    const ambient = packFor(theme)?.theme?.ambient ?? 'motes';
    const isPetals = ambient === 'sakura';
    const isDust = ambient === 'dust';
    const count = isPetals ? 20 : isDust ? 14 : 12;
    for (let i = 0; i < count; i += 1) {
      const g = new Graphics();
      if (isPetals) {
        g.ellipse(0, 0, 4.2, 2.3).fill({ color: i % 3 === 0 ? 0xffeef4 : 0xf9b8ce, alpha: isDark ? 0.72 : 0.82 });
      } else if (isDust) {
        g.circle(0, 0, 1.9).fill({ color: isDark ? 0xe3c48a : 0xcaa56a, alpha: isDark ? 0.55 : 0.4 });
      } else {
        g.circle(0, 0, 2.4).fill({ color: isDark ? 0xf7df86 : 0xfff7c8, alpha: isDark ? 0.65 : 0.45 });
      }
      g.x = 260 + ((i * 197) % 1080);
      g.y = 120 + ((i * 131) % 620);
      particleLayer.addChild(g);
      particles.push({
        node: g,
        vx: isPetals ? 0.35 + (i % 4) * 0.12 : isDust ? 0.22 + (i % 3) * 0.06 : 0.12 - (i % 3) * 0.08,
        vy: isPetals ? 0.42 + (i % 3) * 0.16 : isDust ? -0.04 - (i % 2) * 0.03 : -0.14 - (i % 2) * 0.08,
        sway: isPetals ? 0.45 : 0.25,
        spin: isPetals ? 0.025 : 0,
        t: i * 0.7,
      });
    }
  }

  function clearLayers() {
    for (const layer of [terrainLayer, buildOverlayLayer, propLayer]) {
      if (!layer) continue;
      for (const child of layer.removeChildren()) {
        child.destroy();
      }
    }
  }

  function computeRenderSignature(effectiveLayout, opts) {
    const roadsKey = (effectiveLayout.roads || []).join(';');
    const buildingsKey = (effectiveLayout.buildings || [])
      .map((b) => `${b.id}:${b.type}:${b.gx},${b.gy}`)
      .join(';');
    const tilesKey = (effectiveLayout.tiles || [])
      .map((t) => `${t.gx},${t.gy}:${t.kind}:${t.elevation || 0}:${t.prop || ''}`)
      .join(';');
    return [
      effectiveLayout.gridSize,
      effectiveLayout.theme,
      opts.isDark ? 'dark' : 'light',
      opts.buildMode ? '1' : '0',
      opts.buildTool || 'place',
      opts.movingBuildingId || '',
      roadsKey,
      buildingsKey,
      tilesKey,
    ].join('|');
  }

  function chooseDirectionFlip(kind, gx, gy, tileMap, connectedSet) {
    if (kind === 'water') {
      const hasWaterX =
        tileMap.get(`${gx - 1},${gy}`)?.kind === 'water' ||
        tileMap.get(`${gx + 1},${gy}`)?.kind === 'water' ||
        tileMap.get(`${gx - 1},${gy}`)?.kind === 'bridge' ||
        tileMap.get(`${gx + 1},${gy}`)?.kind === 'bridge';
      const hasWaterY =
        tileMap.get(`${gx},${gy - 1}`)?.kind === 'water' ||
        tileMap.get(`${gx},${gy + 1}`)?.kind === 'water' ||
        tileMap.get(`${gx},${gy - 1}`)?.kind === 'bridge' ||
        tileMap.get(`${gx},${gy + 1}`)?.kind === 'bridge';
      // Source water tile flows NW->SE (along gx); flip horizontally when flowing NE->SW (along gy)
      return hasWaterY && !hasWaterX;
    }

    if (kind === 'bridge') {
      const roadX = connectedSet.has(`${gx - 1},${gy}`) || connectedSet.has(`${gx + 1},${gy}`);
      const roadY = connectedSet.has(`${gx},${gy - 1}`) || connectedSet.has(`${gx},${gy + 1}`);
      // Source bridge spans SW->NE (along gy); flip when spanning NW->SE (along gx)
      return roadX && !roadY;
    }

    if (kind === 'dirt') {
      const roadX = connectedSet.has(`${gx - 1},${gy}`) || connectedSet.has(`${gx + 1},${gy}`);
      const roadY = connectedSet.has(`${gx},${gy - 1}`) || connectedSet.has(`${gx},${gy + 1}`);
      // Source dirt road runs SW->NE (along gy); flip when running NW->SE (along gx)
      return roadX && !roadY;
    }

    return false;
  }

  async function render(hostContainer, layout, options = {}) {
    const token = ++lastRenderToken;
    const instance = await ensureInit();
    if (!instance || destroyed || token !== lastRenderToken) return false;

    const size = resolveGridSize(layout);
    const theme = normalizeTheme(layout?.theme);
    const pack = packFor(theme);
    if (!pack) return false;
    const isDark = Boolean(options.isDark);

    // Mount persistent Pixi canvas into hostContainer if not already attached
    if (hostContainer && instance.canvas.parentNode !== hostContainer) {
      hostContainer.prepend(instance.canvas);
    }
    instance.canvas.setAttribute(
      'aria-label',
      `PixiJS ${size}×${size} ${pack.name.en} isometric island for ${options.projectName || 'Project'} Village`,
    );

    await loadThemeTextures(theme);
    if (destroyed || token !== lastRenderToken) return false;

    const effectiveTiles =
      Array.isArray(layout?.tiles) && layout.tiles.length > 0
        ? layout.tiles
        : synthesizeFallbackTerrain(layout, layout?.seed || 'village');
    const effectiveLayout = { ...layout, gridSize: size, theme, tiles: effectiveTiles };
    const buildMode = Boolean(options.buildMode);
    const buildTool = options.buildTool || 'place';
    const movingId = options.movingBuildingId || '';

    const signature = computeRenderSignature(effectiveLayout, {
      isDark,
      buildMode,
      buildTool,
      movingBuildingId: movingId,
    });
    if (signature === lastRenderSignature) {
      return true;
    }

    const tileMap = indexTerrainTiles(effectiveLayout);

    const roadSet = new Set(effectiveLayout.roads || []);
    const connectedSet = new Set(roadSet);
    for (const b of effectiveLayout.buildings || []) {
      connectedSet.add(`${b.gx},${b.gy}`);
    }
    for (const [k, t] of tileMap.entries()) {
      if (t.kind === 'plaza' || t.kind === 'bridge') {
        connectedSet.add(k);
      }
    }

    const proj = computeIsoProjection(size, 1600, 900);
    const { tw, th, toScreen } = proj;
    const tileScale = (tw * 1.045) / TILE_DIAMOND_W;
    const assets = pack.map.ground;

    clearLayers();

    const tint = isDark ? (pack.map.darkTint ?? 0xa3b39c) : 0xffffff;
    terrainLayer.tint = tint;
    propLayer.tint = tint;

    const showBuildRuleHints = buildMode && (buildTool === 'place' || (buildTool === 'move' && Boolean(movingId)));
    const overlayGfx = showBuildRuleHints ? new Graphics() : null;

    // Back-to-front painter's order rendering of all illustrated 3D isometric blocks & nature props
    for (let diag = 0; diag <= (size - 1) * 2; diag += 1) {
      for (let gx = 0; gx < size; gx += 1) {
        const gy = diag - gx;
        if (gy < 0 || gy >= size) continue;

        const key = `${gx},${gy}`;
        const tile = tileMap.get(key) || { gx, gy, kind: 'grass', elevation: 0, prop: '' };
        const elev = tile.elevation || 0;
        const pt = toScreen(gx, gy, elev);
        const hVal = tileHash(gx, gy);

        const isRoad = roadSet.has(key) && tile.kind !== 'water' && tile.kind !== 'bridge' && tile.kind !== 'plaza';
        let tileUrl = assets.grass;
        let dirKind = tile.kind;

        if (tile.kind === 'water') {
          tileUrl = assets.water;
        } else if (tile.kind === 'bridge') {
          tileUrl = assets.bridge;
        } else if (tile.kind === 'plaza') {
          tileUrl = assets.plaza;
        } else if (isRoad) {
          tileUrl = assets.dirt;
          dirKind = 'dirt';
        } else if (tile.kind === 'garden' && assets.garden) {
          tileUrl = assets.garden;
        } else if (assets.grassAlt && hVal > 0.52) {
          tileUrl = assets.grassAlt;
        }

        const tex = getTex(tileUrl);
        if (tex) {
          const sp = new Sprite(tex);
          sp.anchor.set(0.5, TILE_EQUATOR_Y / TILE_TEX_H);
          const flipX = chooseDirectionFlip(dirKind, gx, gy, tileMap, connectedSet);
          sp.scale.set(flipX ? -tileScale : tileScale, tileScale);
          sp.x = Math.round(pt.x);
          sp.y = Math.round(pt.y);
          sp.zIndex = diag * 10 + elev * 2;
          terrainLayer.addChild(sp);
        }

        // Build Mode valid/blocked diamond rule overlay
        if (overlayGfx) {
          const verdict = validateBuildingPlacement(effectiveLayout, gx, gy, buildTool === 'move' ? movingId : '');
          const hw = tw * 0.45;
          const hh = th * 0.45;
          const pts = [pt.x, pt.y - hh, pt.x + hw, pt.y, pt.x, pt.y + hh, pt.x - hw, pt.y];
          if (verdict.ok) {
            overlayGfx.poly(pts).fill({ color: 0xb3c888, alpha: 0.28 }).stroke({ color: 0x3d5c2b, width: 1.8, alpha: 0.85 });
          } else if (verdict.code === 'too_close' || verdict.code === 'water' || verdict.code === 'bridge' || verdict.code === 'cliff') {
            overlayGfx.poly(pts).fill({ color: 0x96311f, alpha: 0.22 }).stroke({ color: 0x96311f, width: 1.3, alpha: 0.55 });
          }
        }

        // Real illustrated nature & cultural prop sprites
        if (tile.prop) {
          const spec = propSpec(pack, tile.prop, hVal);
          const propUrl = spec ? spec.url : null;
          const propScaleMul = spec ? spec.scale : 0.72;
          const anchorY = spec ? spec.anchor : 0.88;

          const propTex = propUrl ? getTex(propUrl) : null;
          if (propTex) {
            const psp = new Sprite(propTex);
            psp.anchor.set(0.5, anchorY);
            const pScale = (tw * propScaleMul) / Math.max(1, propTex.width);
            psp.scale.set(hVal > 0.5 ? -pScale : pScale, pScale);
            psp.x = Math.round(pt.x);
            psp.y = Math.round(pt.y + th * 0.14);
            psp.zIndex = diag * 10 + elev * 2 + 5;
            propLayer.addChild(psp);
          }
        }
      }
    }

    if (overlayGfx) {
      buildOverlayLayer.addChild(overlayGfx);
    }

    if (activeTheme !== theme || activeDark !== isDark || particles.length === 0) {
      activeTheme = theme;
      activeDark = isDark;
      rebuildParticles(theme, isDark);
    }

    lastRenderSignature = signature;
    return true;
  }

  function dispose() {
    destroyed = true;
    lastRenderSignature = '';
    activeDark = null;
    particles = [];
    if (app) {
      try {
        app.destroy(true);
      } catch {
        // Ignore teardown errors during unmount.
      }
      app = null;
    }
    initPromise = null;
    sceneRoot = null;
    terrainLayer = null;
    buildOverlayLayer = null;
    propLayer = null;
    particleLayer = null;
  }

  return {
    render,
    dispose,
    setPaused,
    getCanvas: () => app?.canvas || null,
  };
}
