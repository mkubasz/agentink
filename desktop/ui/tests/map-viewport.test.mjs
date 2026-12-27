import test from 'node:test';
import assert from 'node:assert/strict';
import {
  centerOn, clampState, fitScale, initialState, maxScale, panBy, pinch, project, visibleTier, zoomAt, zoomRatio,
} from '../assets/app/map-viewport.js';

const img = { w: 4096, h: 2304 };
const view = { w: 1280, h: 720 };

test('the map starts 20% below the fitted scale and is centred with a margin', () => {
  const s = initialState(view, img);
  assert.ok(Math.abs(s.scale - (1280 / 4096) * 0.8) < 1e-12);
  assert.ok(Math.abs(s.x - (view.w - img.w * s.scale) / 2) < 1e-9);
  assert.ok(Math.abs(s.y - (view.h - img.h * s.scale) / 2) < 1e-9);
  assert.ok(Math.abs(zoomRatio(s, view, img) - 0.8) < 1e-12);
});

test('a tall viewport is fitted by height', () => {
  const tall = { w: 800, h: 900 };
  assert.equal(fitScale(tall, img), 900 / 2304);
  const s = clampState({ scale: 0.1, x: 50, y: 50 }, tall, img);
  assert.ok(Math.abs(s.scale - (900 / 2304) * 0.8) < 1e-12);
});

test('zooming keeps the point under the cursor fixed', () => {
  const s0 = initialState(view, img);
  const cx = 600; const cy = 300;
  const p = { x: (cx - s0.x) / s0.scale, y: (cy - s0.y) / s0.scale };
  const s1 = zoomAt(s0, 2, cx, cy, view, img);
  assert.ok(s1.scale > s0.scale);
  assert.ok(Math.abs(s1.x + p.x * s1.scale - cx) < 1e-6 || s1.x === 0);
  assert.ok(Math.abs(s1.y + p.y * s1.scale - cy) < 1e-6 || s1.y === 0);
});

test('zoom is limited between the initial view and the maximum', () => {
  const s0 = initialState(view, img);
  assert.equal(zoomAt(s0, 0.1, 10, 10, view, img).scale, s0.scale);
  let s = s0;
  for (let i = 0; i < 30; i += 1) s = zoomAt(s, 2, 640, 360, view, img);
  assert.equal(s.scale, maxScale(view, img));
  assert.ok(zoomRatio(s, view, img) <= 6 + 1e-9 || s.scale === 1);
});

test('panning cannot leave the image', () => {
  const s = zoomAt(initialState(view, img), 3, 0, 0, view, img);
  const far = panBy(s, 1e6, 1e6, view, img);
  assert.deepEqual([far.x, far.y], [0, 0]);
  const away = panBy(s, -1e6, -1e6, view, img);
  assert.equal(away.x, view.w - img.w * s.scale);
  assert.equal(away.y, view.h - img.h * s.scale);
});

test('centring on a place puts it in the middle of the window when there is room', () => {
  const s = centerOn({ x: 2000, y: 1100 }, 0.8, view, img);
  assert.ok(Math.abs(s.x + 2000 * s.scale - view.w / 2) < 1e-6);
});

test('place tiers appear with zoom', () => {
  assert.equal(visibleTier(1), 1);
  assert.equal(visibleTier(1.6), 2);
  assert.equal(visibleTier(2.9), 2);
  assert.equal(visibleTier(3), 3);
});

test('projection maps the extent corners to the image corners', () => {
  const ex = { west: -12, east: 48, south: 27, north: 60 };
  assert.deepEqual(project(-12, 60, ex, img), { x: 0, y: 0 });
  assert.deepEqual(project(48, 27, ex, img), { x: 4096, y: 2304 });
  const rome = project(12.5, 41.9, ex, img);
  assert.ok(rome.x > 1600 && rome.x < 1800 && rome.y > 1000 && rome.y < 1300);
});

test('pinch reports distance and midpoint', () => {
  assert.deepEqual(pinch({ x: 0, y: 0 }, { x: 6, y: 8 }), { dist: 10, cx: 3, cy: 4 });
});

test('declutter keeps the higher priority label and drops the overlapping one', async () => {
  const { declutter } = await import('../assets/app/map-viewport.js');
  const st = { x: 0, y: 0, scale: 1 };
  const items = [
    { id: 'rome', x: 100, y: 100, region: false, labelLength: 4, priority: 0 },
    { id: 'ostia', x: 104, y: 104, region: false, labelLength: 5, priority: 30 },
    { id: 'far', x: 400, y: 400, region: false, labelLength: 5, priority: 30 },
  ];
  assert.deepEqual([...declutter(items, st)].sort(), ['far', 'rome']);
  assert.deepEqual([...declutter(items, st, { pinned: ['ostia'] })].sort(), ['far', 'ostia']);
});
