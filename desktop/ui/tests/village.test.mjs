import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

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
