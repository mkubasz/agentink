/* PixiJS v8 modular isometric village terrain & nature renderer (img2pixi2d scene architecture).
   Uses vendored CSP-safe PixiJS v8 (/assets/vendor/pixi.min.js) with real illustrated RGBA WebP
   modular terrain tiles & nature props for both Forest Herbarium and Old Japan (Edo) biomes
   across dynamic 8x8..14x14 islands, plus subtle ticker-driven ambient particles. */

import { Application, Container, Graphics, Sprite, Texture } from '../vendor/pixi.min.js';
import {
  THEME_EDO,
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

const TILE_ASSETS = {
  forest: {
    grass: '/assets/tiles/forest/grass.webp',
    grassAlt: '/assets/tiles/forest/grass-alt.webp',
    plaza: '/assets/tiles/forest/plaza.webp',
    dirt: '/assets/tiles/forest/dirt.webp',
    water: '/assets/tiles/forest/water.webp',
    bridge: '/assets/tiles/forest/bridge.webp',
    pine: '/assets/tiles/forest/pine.webp',
    oak: '/assets/tiles/forest/oak.webp',
    bush: '/assets/tiles/forest/bush.webp',
    rock: '/assets/tiles/forest/rock.webp',
  },
  edo: {
    grass: '/assets/tiles/edo/grass.webp',
    garden: '/assets/tiles/edo/garden.webp',
    plaza: '/assets/tiles/edo/plaza.webp',
    dirt: '/assets/tiles/edo/dirt.webp',
    water: '/assets/tiles/edo/water.webp',
    bridge: '/assets/tiles/edo/bridge.webp',
    sakura: '/assets/tiles/edo/sakura.webp',
    bamboo: '/assets/tiles/edo/bamboo.webp',
    torii: '/assets/tiles/edo/torii.webp',
    rock: '/assets/tiles/forest/rock.webp',
  },
};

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
  const key = theme === THEME_EDO ? 'edo' : 'forest';
  if (preloadPromises.has(key)) {
    return preloadPromises.get(key);
  }
  const urls = Object.values(TILE_ASSETS[key]);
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
  let sceneRoot = null;
  let terrainLayer = null;
  let buildOverlayLayer = null;
  let propLayer = null;
  let particleLayer = null;
  let particles = [];
  let activeTheme = 'forest';
  let lastRenderToken = 0;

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
        return app;
      } catch {
        return null;
      }
    })();

    return initPromise;
  }

  function rebuildParticles(theme, isDark) {
    if (!particleLayer) return;
    particleLayer.removeChildren();
    particles = [];
    if (prefersReducedMotion()) return;

    const isEdo = theme === THEME_EDO;
    const count = isEdo ? 20 : 12;
    for (let i = 0; i < count; i += 1) {
      const g = new Graphics();
      if (isEdo) {
        g.ellipse(0, 0, 4.2, 2.3).fill({ color: i % 3 === 0 ? 0xffeef4 : 0xf9b8ce, alpha: isDark ? 0.72 : 0.82 });
      } else {
        g.circle(0, 0, 2.4).fill({ color: isDark ? 0xf7df86 : 0xfff7c8, alpha: isDark ? 0.65 : 0.45 });
      }
      g.x = 260 + ((i * 197) % 1080);
      g.y = 120 + ((i * 131) % 620);
      particleLayer.addChild(g);
      particles.push({
        node: g,
        vx: isEdo ? 0.35 + (i % 4) * 0.12 : 0.12 - (i % 3) * 0.08,
        vy: isEdo ? 0.42 + (i % 3) * 0.16 : -0.14 - (i % 2) * 0.08,
        sway: isEdo ? 0.45 : 0.25,
        spin: isEdo ? 0.025 : 0,
        t: i * 0.7,
      });
    }
  }

  function clearLayers() {
    terrainLayer?.removeChildren();
    buildOverlayLayer?.removeChildren();
    propLayer?.removeChildren();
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
    const isEdo = theme === THEME_EDO;
    const isDark = Boolean(options.isDark);

    // Mount persistent Pixi canvas into hostContainer if not already attached
    if (hostContainer && instance.canvas.parentNode !== hostContainer) {
      hostContainer.prepend(instance.canvas);
    }
    instance.canvas.setAttribute(
      'aria-label',
      `PixiJS ${size}×${size} ${isEdo ? 'Old Japan (Edo)' : 'Forest Herbarium'} isometric island for ${options.projectName || 'Project'} Village`,
    );

    await loadThemeTextures(theme);
    if (destroyed || token !== lastRenderToken) return false;

    const effectiveTiles =
      Array.isArray(layout?.tiles) && layout.tiles.length > 0
        ? layout.tiles
        : synthesizeFallbackTerrain(layout, layout?.seed || 'village');
    const effectiveLayout = { ...layout, gridSize: size, theme, tiles: effectiveTiles };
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
    const assets = TILE_ASSETS[isEdo ? 'edo' : 'forest'];

    clearLayers();

    const tint = isDark ? (isEdo ? 0x9eb0c2 : 0xa3b39c) : 0xffffff;
    terrainLayer.tint = tint;
    propLayer.tint = tint;

    const buildMode = Boolean(options.buildMode);
    const buildTool = options.buildTool || 'place';
    const movingId = options.movingBuildingId || '';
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
        } else if (!isEdo && hVal > 0.52) {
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
          let propUrl = null;
          let propScaleMul = 0.72;
          let anchorY = 0.88;

          if (isEdo) {
            switch (tile.prop) {
              case 'sakura':
                propUrl = assets.sakura;
                propScaleMul = 0.86;
                anchorY = 0.86;
                break;
              case 'bamboo':
                propUrl = assets.bamboo;
                propScaleMul = 0.78;
                anchorY = 0.86;
                break;
              case 'torii':
              case 'lantern':
                propUrl = assets.torii;
                propScaleMul = tile.prop === 'torii' ? 0.78 : 0.56;
                anchorY = 0.86;
                break;
              case 'rock':
                propUrl = assets.rock;
                propScaleMul = 0.46;
                anchorY = 0.82;
                break;
              default:
                break;
            }
          } else {
            switch (tile.prop) {
              case 'pine':
                propUrl = assets.pine;
                propScaleMul = 0.82;
                anchorY = 0.88;
                break;
              case 'oak':
                propUrl = assets.oak;
                propScaleMul = 0.84;
                anchorY = 0.88;
                break;
              case 'bush':
              case 'flowers':
                propUrl = assets.bush;
                propScaleMul = tile.prop === 'flowers' ? 0.46 : 0.56;
                anchorY = 0.82;
                break;
              case 'rock':
                propUrl = assets.rock;
                propScaleMul = 0.48;
                anchorY = 0.82;
                break;
              default:
                break;
            }
          }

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

    if (activeTheme !== theme || particles.length === 0) {
      activeTheme = theme;
      rebuildParticles(theme, isDark);
    }

    return true;
  }

  function dispose() {
    destroyed = true;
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
    getCanvas: () => app?.canvas || null,
  };
}
