/* Pan and zoom maths for the big world maps (INK-21). Pure: no DOM, so node --test covers it.
   State is { scale, x, y }: the stage (the image at its own pixel size) is drawn with
   translate(x, y) scale(scale), so a stage point p appears at x + p * scale. */

export const MAX_ZOOM_RATIO = 6;

/** Smallest scale that covers the viewport, i.e. the image fills the window width (and height). */
export function fitScale(view, img) {
  return Math.max(view.w / img.w, view.h / img.h);
}

export function maxScale(view, img) {
  return Math.max(fitScale(view, img) * MAX_ZOOM_RATIO, 1);
}

/** Keeps the image covering the viewport: no empty margin on any side. */
export function clampState(state, view, img) {
  const lo = fitScale(view, img);
  const scale = Math.min(maxScale(view, img), Math.max(lo, state.scale));
  const w = img.w * scale;
  const h = img.h * scale;
  return {
    scale,
    x: Math.min(0, Math.max(view.w - w, state.x)),
    y: Math.min(0, Math.max(view.h - h, state.y)),
  };
}

export function initialState(view, img) {
  return clampState({ scale: fitScale(view, img), x: 0, y: 0 }, view, img);
}

/** Zooms by `factor` around a viewport point, keeping the stage point under it fixed. */
export function zoomAt(state, factor, cx, cy, view, img) {
  const scale = Math.min(maxScale(view, img), Math.max(fitScale(view, img), state.scale * factor));
  const k = scale / state.scale;
  return clampState({ scale, x: cx - (cx - state.x) * k, y: cy - (cy - state.y) * k }, view, img);
}

export function panBy(state, dx, dy, view, img) {
  return clampState({ ...state, x: state.x + dx, y: state.y + dy }, view, img);
}

/** Centres a stage point in the viewport at the given scale. */
export function centerOn(point, scale, view, img) {
  return clampState({ scale, x: view.w / 2 - point.x * scale, y: view.h / 2 - point.y * scale }, view, img);
}

/** Zoom relative to the fitted view; 1 means the whole map width is on screen. */
export function zoomRatio(state, view, img) {
  return state.scale / fitScale(view, img);
}

/** Which place tiers show at a zoom ratio: tier 1 always, 2 from 1.6x, 3 from 3x. */
export function visibleTier(ratio) {
  if (ratio >= 3) return 3;
  if (ratio >= 1.6) return 2;
  return 1;
}

/** Stage position of a place from its lon/lat, for places without a baked pixel position. */
export function project(lon, lat, extent, img) {
  return {
    x: ((lon - extent.west) / (extent.east - extent.west)) * img.w,
    y: ((extent.north - lat) / (extent.north - extent.south)) * img.h,
  };
}

/** Distance between two pointers, and their midpoint, for pinch zoom. */
export function pinch(a, b) {
  return { dist: Math.hypot(a.x - b.x, a.y - b.y), cx: (a.x + b.x) / 2, cy: (a.y + b.y) / 2 };
}

/**
 * Greedy label declutter in screen space. `items` carry the map-pixel position, the label length and a
 * priority (lower wins). Regions centre their label on the point, other places put it to the right of the dot.
 * Returns the set of ids that may be shown; `pinned` ids always win and are placed first.
 */
export function declutter(items, state, { pinned = [], charPx = 6.8, padX = 16, height = 18 } = {}) {
  const order = [...items].sort((a, b) => (pinned.includes(b.id) - pinned.includes(a.id)) || a.priority - b.priority);
  const placed = [];
  const shown = new Set();
  for (const it of order) {
    const sx = it.x * state.scale + state.x;
    const sy = it.y * state.scale + state.y;
    const w = it.labelLength * charPx + padX;
    const box = it.region
      ? { l: sx - w / 2, r: sx + w / 2, t: sy - height / 2, b: sy + height / 2 }
      : { l: sx - 8, r: sx + w, t: sy - height / 2, b: sy + height / 2 };
    const clash = placed.some((p) => box.l < p.r && box.r > p.l && box.t < p.b && box.b > p.t);
    if (clash && !pinned.includes(it.id)) continue;
    placed.push(box);
    shown.add(it.id);
  }
  return shown;
}
