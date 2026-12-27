/* Pure village layout rules, dynamic grid scaling, terrain fallback synthesis,
   isometric projection math, and screen-space label collision resolver.
   Shared between the browser panel and Node unit tests (zero DOM dependencies). */

export const MIN_GRID_SIZE = 8;
export const MAX_GRID_SIZE = 14;
export const MIN_BUILDING_SPACING = 2;
export const MAX_BUILDINGS_PER_VILLAGE = 24;

export const THEME_FOREST = 'forest';
export const THEME_EDO = 'edo';
export const THEME_ROME = 'rome';

export const VILLAGE_THEMES = [
  { id: THEME_FOREST, label: 'Forest Herbarium', labelPl: 'Leśny zielnik' },
  { id: THEME_EDO, label: 'Old Japan (Edo)', labelPl: 'Dawna Japonia (Edo)' },
  { id: THEME_ROME, label: 'Ancient Rome', labelPl: 'Starożytny Rzym' },
];

export const UNBUILDABLE_KINDS = new Set(['water', 'bridge', 'cliff']);

export function normalizeTheme(raw) {
  const s = String(raw ?? '').trim().toLowerCase();
  if (s === THEME_EDO || s === 'japan' || s === 'feudal-japan' || s === 'sengoku' || s === 'kyoto') {
    return THEME_EDO;
  }
  if (s === THEME_ROME || s === 'roman' || s === 'ancient-rome' || s === 'rzym') {
    return THEME_ROME;
  }
  return THEME_FOREST;
}

export function gridSizeForBuildingCount(count) {
  const n = Number(count) || 0;
  if (n <= 6) return 8;
  if (n <= 10) return 10;
  if (n <= 16) return 12;
  return MAX_GRID_SIZE;
}

export function resolveGridSize(layout) {
  const explicit = Number.parseInt(layout?.gridSize, 10);
  if (!Number.isNaN(explicit) && explicit >= MIN_GRID_SIZE && explicit <= MAX_GRID_SIZE) {
    return explicit;
  }

  const buildings = Array.isArray(layout?.buildings) ? layout.buildings : [];
  let size = gridSizeForBuildingCount(buildings.length);
  for (const b of buildings) {
    const gx = Number.parseInt(b?.gx, 10) || 0;
    const gy = Number.parseInt(b?.gy, 10) || 0;
    while (size < MAX_GRID_SIZE && (gx >= size || gy >= size)) {
      size += 2;
    }
  }
  return Math.max(MIN_GRID_SIZE, Math.min(MAX_GRID_SIZE, size));
}

export function clampGridCoord(n, gridSize = MIN_GRID_SIZE) {
  const maxIdx = Math.max(MIN_GRID_SIZE, Math.min(MAX_GRID_SIZE, Number(gridSize) || MIN_GRID_SIZE)) - 1;
  const num = Number.parseInt(n, 10);
  if (Number.isNaN(num)) return 0;
  return Math.max(0, Math.min(maxIdx, num));
}

export function chebyshevDist(ax, ay, bx, by) {
  return Math.max(Math.abs(ax - bx), Math.abs(ay - by));
}

export function isUnbuildableKind(kind) {
  return UNBUILDABLE_KINDS.has(String(kind ?? '').trim().toLowerCase());
}

export function indexTerrainTiles(layout) {
  const map = new Map();
  const tiles = Array.isArray(layout?.tiles) ? layout.tiles : [];
  for (const t of tiles) {
    if (!t || typeof t !== 'object') continue;
    const gx = Number.parseInt(t.gx, 10);
    const gy = Number.parseInt(t.gy, 10);
    if (Number.isNaN(gx) || Number.isNaN(gy)) continue;
    map.set(`${gx},${gy}`, {
      gx,
      gy,
      kind: String(t.kind || 'grass').toLowerCase(),
      elevation: Number(t.elevation) > 0 ? 1 : 0,
      prop: String(t.prop || '').toLowerCase(),
    });
  }
  return map;
}

export function validateBuildingPlacement(layout, gx, gy, ignoreBuildingId = '') {
  const size = resolveGridSize(layout);
  if (gx < 0 || gx >= size || gy < 0 || gy >= size) {
    return {
      ok: false,
      code: 'bounds',
      reason: `Tile (${gx}, ${gy}) is outside the ${size}×${size} island.`,
    };
  }

  const tileMap = indexTerrainTiles(layout);
  const tile = tileMap.get(`${gx},${gy}`);
  if (tile && isUnbuildableKind(tile.kind)) {
    return {
      ok: false,
      code: tile.kind,
      reason: `Cannot build on ${tile.kind} at (${gx}, ${gy}).`,
    };
  }

  const buildings = Array.isArray(layout?.buildings) ? layout.buildings : [];
  for (const b of buildings) {
    if (ignoreBuildingId && b.id === ignoreBuildingId) continue;
    if (b.gx === gx && b.gy === gy) {
      return {
        ok: false,
        code: 'occupied',
        blockingBuilding: b,
        reason: `Tile (${gx}, ${gy}) is occupied by "${b.label}".`,
      };
    }
    if (chebyshevDist(gx, gy, b.gx, b.gy) < MIN_BUILDING_SPACING) {
      return {
        ok: false,
        code: 'too_close',
        blockingBuilding: b,
        reason: `Too close to "${b.label}" — keep at least 1 empty tile between buildings.`,
      };
    }
  }

  return { ok: true };
}

export function expandLayoutIfNeeded(layout, targetBuildingCount = null) {
  const buildings = Array.isArray(layout?.buildings) ? layout.buildings : [];
  const count = targetBuildingCount === null ? buildings.length : targetBuildingCount;
  const oldSize = resolveGridSize(layout);
  const wantSize = Math.min(MAX_GRID_SIZE, Math.max(oldSize, gridSizeForBuildingCount(count)));

  if (wantSize <= oldSize) {
    return { ...layout, gridSize: oldSize, expanded: false, shift: 0 };
  }

  const shift = Math.floor((wantSize - oldSize) / 2);
  const shiftedBuildings = buildings.map((b) => ({
    ...b,
    gx: b.gx + shift,
    gy: b.gy + shift,
  }));

  const shiftedRoads = (Array.isArray(layout?.roads) ? layout.roads : [])
    .map((r) => {
      const parts = String(r).split(',');
      if (parts.length !== 2) return null;
      const rx = Number.parseInt(parts[0], 10);
      const ry = Number.parseInt(parts[1], 10);
      if (Number.isNaN(rx) || Number.isNaN(ry)) return null;
      return `${rx + shift},${ry + shift}`;
    })
    .filter(Boolean);

  const shiftedTiles = (Array.isArray(layout?.tiles) ? layout.tiles : [])
    .map((t) => ({
      ...t,
      gx: t.gx + shift,
      gy: t.gy + shift,
    }))
    .filter((t) => t.gx >= 0 && t.gx < wantSize && t.gy >= 0 && t.gy < wantSize);

  // Extend river endpoints on the old perimeter outward to the new island rim.
  const tileKeys = new Set(shiftedTiles.map((t) => `${t.gx},${t.gy}`));
  const addRimWater = (gx, gy) => {
    const k = `${gx},${gy}`;
    if (gx >= 0 && gx < wantSize && gy >= 0 && gy < wantSize && !tileKeys.has(k)) {
      tileKeys.add(k);
      shiftedTiles.push({ gx, gy, kind: 'water', elevation: 0, prop: '' });
    }
  };
  for (const t of [...shiftedTiles]) {
    if (t.kind !== 'water' && t.kind !== 'bridge') continue;
    if (t.gx === shift) for (let nx = 0; nx < shift; nx += 1) addRimWater(nx, t.gy);
    if (t.gx === shift + oldSize - 1) for (let nx = shift + oldSize; nx < wantSize; nx += 1) addRimWater(nx, t.gy);
    if (t.gy === shift) for (let ny = 0; ny < shift; ny += 1) addRimWater(t.gx, ny);
    if (t.gy === shift + oldSize - 1) for (let ny = shift + oldSize; ny < wantSize; ny += 1) addRimWater(t.gx, ny);
  }

  return {
    ...layout,
    gridSize: wantSize,
    buildings: shiftedBuildings,
    roads: shiftedRoads,
    tiles: shiftedTiles,
    expanded: true,
    shift,
  };
}

function hashString(str) {
  let h = 2166136261 >>> 0;
  for (let i = 0; i < str.length; i += 1) {
    h ^= str.charCodeAt(i);
    h = Math.imul(h, 16777619) >>> 0;
  }
  return h || 1;
}

function nextRand(state) {
  state.v = (Math.imul(state.v, 1664525) + 1013904223) >>> 0;
  return state.v / 4294967296;
}

/* Edge and inner decoration per world; the ids are the prop names of each world pack (ADR 0029). */
function pickEdgeProp(theme, r) {
  if (theme === THEME_EDO) return r < 0.42 ? 'sakura' : r < 0.68 ? 'bamboo' : r < 0.8 ? 'rock' : '';
  if (theme === THEME_ROME) return r < 0.34 ? 'cypress' : r < 0.6 ? 'umbrella-pine' : r < 0.76 ? 'olive' : r < 0.84 ? 'rock' : '';
  return r < 0.48 ? 'pine' : r < 0.72 ? 'oak' : r < 0.82 ? 'bush' : '';
}

function pickInnerProp(theme, r) {
  if (theme === THEME_EDO) return r < 0.07 ? 'flowers' : 'lantern';
  if (theme === THEME_ROME) return r < 0.07 ? 'column-ruin' : 'statue';
  return 'flowers';
}

export function synthesizeFallbackTerrain(layout, seed = 'herbarium') {
  if (Array.isArray(layout?.tiles) && layout.tiles.length > 0) {
    return layout.tiles;
  }

  const size = resolveGridSize(layout);
  const theme = normalizeTheme(layout?.theme);
  const rng = { v: hashString(`${seed}|${size}|${theme}`) };
  const occ = new Set((layout?.buildings || []).map((b) => `${b.gx},${b.gy}`));
  const roads = new Set(layout?.roads || []);
  const fronts = new Set();
  for (const b of layout?.buildings || []) {
    fronts.add(`${b.gx + 1},${b.gy}`);
    fronts.add(`${b.gx},${b.gy + 1}`);
  }

  const tiles = [];
  const mid = Math.floor(size / 2);

  for (let gy = 0; gy < size; gy += 1) {
    for (let gx = 0; gx < size; gx += 1) {
      const key = `${gx},${gy}`;
      if (occ.has(key) || roads.has(key)) continue;

      if (gx >= mid - 1 && gx <= mid && gy >= mid - 1 && gy <= mid) {
        tiles.push({ gx, gy, kind: 'plaza', elevation: 0, prop: '' });
        continue;
      }

      const edge = gx === 0 || gy === 0 || gx === size - 1 || gy === size - 1;
      const r = nextRand(rng);
      if (edge && !fronts.has(key)) {
        const prop = pickEdgeProp(theme, r);
        if (prop) tiles.push({ gx, gy, kind: 'grass', elevation: gy <= 1 ? 1 : 0, prop });
      } else if (!fronts.has(key) && r < 0.14) {
        tiles.push({ gx, gy, kind: 'grass', elevation: 0, prop: pickInnerProp(theme, r) });
      }
    }
  }

  return tiles;
}

export function computeIsoProjection(gridSize, canvasW = 1600, canvasH = 900) {
  const n = Math.max(MIN_GRID_SIZE, Math.min(MAX_GRID_SIZE, Number(gridSize) || MIN_GRID_SIZE));
  // Reserve headroom for tall pagoda/watchtower sprites at top and floating cliff underside at bottom.
  const usableW = canvasW * 0.84;
  const usableH = canvasH * 0.68;
  const twFromW = usableW / n;
  const twFromH = (usableH * 2) / n;
  const tw = Math.floor(Math.min(twFromW, twFromH, 132));
  const th = Math.floor(tw * 0.5);
  const elevStep = Math.max(10, Math.round(th * 0.34));
  const cliffDepth = Math.max(28, Math.round(th * 0.95));

  const diamondH = n * th;
  const originX = canvasW / 2;
  const originY = Math.round((canvasH - diamondH - cliffDepth * 0.45) / 2 + th * 0.55);

  const toScreen = (gx, gy, elev = 0) => ({
    x: originX + (gx - gy) * (tw / 2),
    y: originY + (gx + gy) * (th / 2) - elev * elevStep,
  });

  return { gridSize: n, tw, th, elevStep, cliffDepth, originX, originY, toScreen };
}

/**
 * Resolves overlapping screen-space label boxes with deterministic bounded nudging.
 * Input: [{ id, x, y, w, h }] where (x, y) is center of the label box.
 * Returns Map<id, { dx, dy }>.
 */
export function resolveLabelCollisions(boxes, bounds = { width: 1600, height: 900 }) {
  const padX = 8;
  const padY = 6;
  const items = boxes.map((b) => ({
    id: b.id,
    origX: b.x,
    origY: b.y,
    x: b.x,
    y: b.y,
    w: Math.max(40, b.w || 130),
    h: Math.max(20, b.h || 34),
  }));

  // Sort top-to-bottom, left-to-right for deterministic separation.
  items.sort((a, b) => a.origY - b.origY || a.origX - b.origX);

  const maxIter = 24;
  for (let iter = 0; iter < maxIter; iter += 1) {
    let moved = false;
    for (let i = 0; i < items.length; i += 1) {
      for (let j = i + 1; j < items.length; j += 1) {
        const a = items[i];
        const b = items[j];
        const overlapX = (a.w + b.w) / 2 + padX - Math.abs(a.x - b.x);
        const overlapY = (a.h + b.h) / 2 + padY - Math.abs(a.y - b.y);
        if (overlapX > 0 && overlapY > 0) {
          moved = true;
          if (overlapY <= overlapX * 0.85) {
            const push = overlapY / 2 + 1;
            const dir = a.y <= b.y ? -1 : 1;
            a.y += dir * push;
            b.y -= dir * push;
          } else {
            const push = overlapX / 2 + 1;
            const dir = a.x <= b.x ? -1 : 1;
            a.x += dir * push;
            b.x -= dir * push;
          }
        }
      }
    }

    for (const item of items) {
      const halfW = item.w / 2 + 8;
      const halfH = item.h / 2 + 8;
      item.x = Math.max(halfW, Math.min(bounds.width - halfW, item.x));
      item.y = Math.max(halfH, Math.min(bounds.height - halfH, item.y));
    }

    if (!moved) break;
  }

  const offsets = new Map();
  for (const item of items) {
    offsets.set(item.id, {
      dx: Math.round(item.x - item.origX),
      dy: Math.round(item.y - item.origY),
    });
  }
  return offsets;
}
