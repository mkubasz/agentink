/* Project Village view: dynamic 8x8..14x14 procedural isometric pixel-art island,
   Forest Herbarium & Old Japan (Edo) themes, rule-based Build Mode, Settlers HUD,
   zoom/pan controls, non-overlapping labels, and Building Inspector. */

import { panelText } from '../steward/i18n.js';
import { showDirectoriesLeft } from './mission-worktree.js';
import { EDO_BUILDING_META, getEdoBuildingSpriteUrl } from './village-edo-sprites.js';
import { roleInfo, worldName, worlds } from './worlds.js';
import { createPixiVillageStage } from './village-renderer.js';
import {
  MAX_BUILDINGS_PER_VILLAGE,
  MIN_GRID_SIZE,
  THEME_EDO,
  THEME_FOREST,
  clampGridCoord,
  computeIsoProjection,
  expandLayoutIfNeeded,
  indexTerrainTiles,
  normalizeTheme,
  resolveGridSize,
  resolveLabelCollisions,
  synthesizeFallbackTerrain,
  validateBuildingPlacement,
} from './village-rules.js';

export const GRID_SIZE = MIN_GRID_SIZE;
export { MAX_BUILDINGS_PER_VILLAGE, clampGridCoord };

/* Retained as a graceful fallback URL when 2D canvas context is absent in headless tests. */
export const CLASSIC_ISLAND_FALLBACK_IMG = '/assets/img/pixel-island-empty.jpg';

/* 9 modular pixel-art building blueprints embedded under /assets/sprites/ (forest)
   paired with programmatic pixel-art Japanese sprites in village-edo-sprites.js (edo). */
export const BUILDING_CATALOG = [
  {
    type: 'posthouse',
    name: 'Post House',
    role: 'Inbox & Letters',
    sprite: '/assets/sprites/posthouse.png',
    kind: 'inbox',
    stages: [],
    desc: 'Collects waiting agent questions and critical owner decisions.',
    smoke: false,
  },
  {
    type: 'guildboard',
    name: 'Guild Board',
    role: 'Backlog',
    sprite: '/assets/sprites/guildboard.png',
    kind: 'stage',
    stages: ['Backlog'],
    stageRoles: ['backlog'],
    desc: 'Queued specs waiting to enter active workflow stages.',
    smoke: false,
  },
  {
    type: 'watchtower',
    name: 'Watchtower',
    role: 'Analyst & Research',
    sprite: '/assets/sprites/watchtower.png',
    kind: 'stage',
    stages: ['Analyst', 'Researcher'],
    stageRoles: ['analysis', 'research'],
    desc: 'Problem framing, Clarify rounds, and codebase reconnaissance.',
    smoke: false,
  },
  {
    type: 'windmill',
    name: 'Architect Study',
    role: 'Architect',
    sprite: '/assets/sprites/windmill.png',
    kind: 'stage',
    stages: ['Architect'],
    stageRoles: ['architecture'],
    desc: 'Decision briefs, ADRs, implementation plans, and gates.',
    smoke: false,
  },
  {
    type: 'forge',
    name: 'Blacksmith Forge',
    role: 'Developer',
    sprite: '/assets/sprites/forge.png',
    kind: 'stage',
    stages: ['Developer'],
    stageRoles: ['development'],
    desc: 'Active implementation, task proofs, reviews, and commits.',
    smoke: true,
  },
  {
    type: 'gate',
    name: 'Stone Gate',
    role: 'QA Verification',
    sprite: '/assets/sprites/gate.png',
    kind: 'stage',
    stages: ['QA'],
    stageRoles: ['qa'],
    desc: 'Live verification gates, browser checks, and release readiness.',
    smoke: false,
  },
  {
    type: 'oak',
    name: 'Oak Archive',
    role: 'Done & Archive',
    sprite: '/assets/sprites/oak.png',
    kind: 'archive',
    stages: ['Done'],
    stageRoles: ['done'],
    desc: 'Completed and archived specs, accepted ADRs, and milestones.',
    smoke: false,
  },
  {
    type: 'garrison',
    name: 'Garrison',
    role: 'Mission Dispatch',
    sprite: '/assets/sprites/garrison.png',
    kind: 'garrison',
    stages: [],
    desc: 'Dispatch a standalone agent mission with custom prompt, model, effort, workflow, and tags.',
    smoke: false,
  },
  {
    type: 'library',
    name: 'Herbarium Study',
    role: 'Custom Area / Tag',
    sprite: '/assets/sprites/library.png',
    kind: 'area',
    stages: [],
    desc: 'Custom building bound to any area or #tag in this project.',
    smoke: true,
  },
];

const DEFAULT_VILLAGE_STYLE = 'crossroads';

export function defaultVillageLayout() {
  return {
    gridSize: 10,
    theme: THEME_FOREST,
    style: DEFAULT_VILLAGE_STYLE,
    seed: 'default-herbarium',
    buildings: [
      { id: 'b-watchtower', type: 'watchtower', label: 'Watchtower', gx: 1, gy: 1, filterArea: '' },
      { id: 'b-oak', type: 'oak', label: 'Oak Archive', gx: 4, gy: 1, filterArea: '' },
      { id: 'b-windmill', type: 'windmill', label: 'Architect Study', gx: 7, gy: 1, filterArea: '' },
      { id: 'b-posthouse', type: 'posthouse', label: 'Post House', gx: 1, gy: 4, filterArea: '' },
      { id: 'b-forge', type: 'forge', label: 'Blacksmith Forge', gx: 8, gy: 4, filterArea: '' },
      { id: 'b-garrison', type: 'garrison', label: 'Garrison', gx: 2, gy: 7, filterArea: '' },
      { id: 'b-guildboard', type: 'guildboard', label: 'Guild Board', gx: 6, gy: 6, filterArea: '' },
      { id: 'b-library', type: 'library', label: 'Herbarium Study', gx: 5, gy: 9, filterArea: '' },
      { id: 'b-gate', type: 'gate', label: 'Stone Gate', gx: 8, gy: 8, filterArea: '' },
    ],
    roads: ['2,4', '3,4', '4,4', '5,4', '6,4', '7,4', '4,2', '4,3', '5,5', '5,6', '5,7', '5,8', '3,7', '4,7', '7,8'],
    tiles: [
      { gx: 4, gy: 4, kind: 'plaza', elevation: 0, prop: '' },
      { gx: 5, gy: 4, kind: 'plaza', elevation: 0, prop: '' },
      { gx: 4, gy: 5, kind: 'plaza', elevation: 0, prop: '' },
      { gx: 5, gy: 5, kind: 'plaza', elevation: 0, prop: '' },
      { gx: 0, gy: 8, kind: 'water', elevation: 0, prop: '' },
      { gx: 1, gy: 8, kind: 'water', elevation: 0, prop: '' },
      { gx: 2, gy: 8, kind: 'water', elevation: 0, prop: '' },
      { gx: 3, gy: 8, kind: 'water', elevation: 0, prop: '' },
      { gx: 4, gy: 8, kind: 'water', elevation: 0, prop: '' },
      { gx: 5, gy: 8, kind: 'bridge', elevation: 0, prop: '' },
      { gx: 6, gy: 8, kind: 'water', elevation: 0, prop: '' },
      { gx: 7, gy: 9, kind: 'water', elevation: 0, prop: '' },
      { gx: 0, gy: 0, kind: 'grass', elevation: 1, prop: 'pine' },
      { gx: 1, gy: 0, kind: 'grass', elevation: 1, prop: 'pine' },
      { gx: 2, gy: 0, kind: 'grass', elevation: 1, prop: 'oak' },
      { gx: 1, gy: 1, kind: 'grass', elevation: 1, prop: '' },
      { gx: 2, gy: 1, kind: 'grass', elevation: 1, prop: '' },
      { gx: 0, gy: 1, kind: 'grass', elevation: 1, prop: 'pine' },
      { gx: 8, gy: 0, kind: 'grass', elevation: 0, prop: 'pine' },
      { gx: 9, gy: 0, kind: 'grass', elevation: 0, prop: 'oak' },
      { gx: 9, gy: 1, kind: 'grass', elevation: 0, prop: 'pine' },
      { gx: 9, gy: 6, kind: 'grass', elevation: 0, prop: 'oak' },
      { gx: 0, gy: 6, kind: 'grass', elevation: 0, prop: 'flowers' },
    ],
  };
}

export function getBlueprint(type) {
  return BUILDING_CATALOG.find((b) => b.type === type) || BUILDING_CATALOG[0];
}

export function getBlueprintSprite(type, theme = THEME_FOREST) {
  const bp = getBlueprint(type);
  const world = worlds.size() > 0 ? worlds.get(theme) : null;
  const fromWorld = world ? roleInfo(world, bp.type, 'en') : null;
  if (fromWorld) return fromWorld.sprite;
  if (normalizeTheme(theme) === THEME_EDO) {
    const edoUrl = getEdoBuildingSpriteUrl(bp.type);
    if (edoUrl) return edoUrl;
  }
  return bp.sprite;
}

export function getBlueprintDisplayName(bp, theme = THEME_FOREST, pl = false) {
  const world = worlds.size() > 0 ? worlds.get(theme) : null;
  const fromWorld = world ? roleInfo(world, bp.type, pl ? 'pl' : 'en') : null;
  if (fromWorld) return fromWorld.name;
  if (normalizeTheme(theme) === THEME_EDO && EDO_BUILDING_META[bp.type]) {
    return pl ? EDO_BUILDING_META[bp.type].namePl : EDO_BUILDING_META[bp.type].name;
  }
  return bp.name;
}

/** Name shown for a building: an unedited default name follows the active world; a name the owner typed stays. */
export function buildingDisplayLabel(bld, theme = worlds.getActive(), pl = document.documentElement.lang === 'pl') {
  const raw = String(bld?.label ?? '');
  const bp = getBlueprint(bld?.type);
  const defaults = new Set([bp.name.toLowerCase()]);
  for (const w of worlds.list()) {
    for (const lang of ['en', 'pl']) {
      const n = roleInfo(w, bp.type, lang)?.name;
      if (n) defaults.add(n.toLowerCase());
    }
  }
  return defaults.has(raw.toLowerCase()) ? getBlueprintDisplayName(bp, theme, pl) : raw;
}

export function findBuildingInLayout(layout, idOrKind) {
  const buildings = Array.isArray(layout?.buildings) ? layout.buildings : [];
  const needle = String(idOrKind ?? '').trim();
  if (!needle || !buildings.length) return null;
  const lower = needle.toLowerCase();

  return (
    buildings.find((b) => b.id === needle) ||
    buildings.find((b) => String(b.id || '').toLowerCase() === lower) ||
    buildings.find((b) => String(b.type || '').toLowerCase() === lower) ||
    buildings.find((b) => String(b.kind || getBlueprint(b.type).kind || '').toLowerCase() === lower) ||
    buildings.find((b) => String(b.label || '').toLowerCase() === lower) ||
    null
  );
}

export function createVillageController(ctx) {
  const {
    state,
    el,
    svgEl,
    showBanner,
    getActiveVillageProject,
    getVillageLayout,
    saveVillageLayout,
    projectTaskTotals,
    getBuildingMetrics,
    isWaitingMission,
    missionActivityLabel,
    renderInlineMarkdown,
    renderMissionRow,
    openMissionDialog,
    openQuestionDialog,
    openSpecDialog,
    selectProjectFilter,
    refreshAll,
    switchView,
  } = ctx;

  /* Host-owned persistent PixiJS v8 village renderer (reused across view updates). */
  const pixiStage = createPixiVillageStage();
  let explicitlyHidden = false;
  let labelNudgeFrame = 0;

  function setVisible(visible) {
    const show = Boolean(visible);
    explicitlyHidden = !show;
    pixiStage.setPaused(!show);
  }

  function scheduleLabelNudge(boardWrap) {
    if (!boardWrap || typeof requestAnimationFrame !== 'function') return;
    if (labelNudgeFrame && typeof cancelAnimationFrame === 'function') {
      cancelAnimationFrame(labelNudgeFrame);
    }
    labelNudgeFrame = requestAnimationFrame(() => {
      labelNudgeFrame = 0;
      nudgeRenderedLabels(boardWrap);
    });
  }

  /* Per-session viewport camera state (zoom & pan inside #village-stage). */
  const camera = {
    project: '',
    zoom: 1,
    panX: 0,
    panY: 0,
  };

  function resetCamera(projSlug = '') {
    camera.project = projSlug;
    camera.zoom = 1;
    camera.panX = 0;
    camera.panY = 0;
  }

  function applyCameraTransform(viewportNode, zoomLabelNode) {
    if (!viewportNode) return;
    const z = Math.max(0.85, Math.min(2.2, camera.zoom));
    camera.zoom = z;
    if (z <= 1.01) {
      camera.panX = 0;
      camera.panY = 0;
    } else {
      const maxPanX = (z - 1) * 42;
      const maxPanY = (z - 1) * 34;
      camera.panX = Math.max(-maxPanX, Math.min(maxPanX, camera.panX));
      camera.panY = Math.max(-maxPanY, Math.min(maxPanY, camera.panY));
    }
    viewportNode.style.transform = `translate(${camera.panX.toFixed(2)}%, ${camera.panY.toFixed(2)}%) scale(${z.toFixed(3)})`;
    if (zoomLabelNode) {
      zoomLabelNode.textContent = `${Math.round(z * 100)}%`;
    }
  }

  function isDarkThemeActive() {
    return document.documentElement.dataset.theme === 'dark';
  }

  function renderBuildPalette(layout) {
    const theme = worlds.getActive();
    const pl = document.documentElement.lang === 'pl';

    for (const btn of document.querySelectorAll('[data-tool]')) {
      const active = btn.dataset.tool === state.buildTool;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }

    const themeSelect = document.getElementById('village-theme-select');
    if (themeSelect && themeSelect.value !== theme) {
      themeSelect.value = theme;
    }

    const inst = document.getElementById('build-instruction');
    if (inst) {
      inst.textContent = '';
      inst.hidden = true;
    }

    const strip = document.getElementById('blueprint-strip');
    if (!strip) return;
    strip.hidden = state.buildTool !== 'place';
    strip.replaceChildren(
      ...BUILDING_CATALOG.map((bp) => {
        const picked = state.selectedBlueprint === bp.type;
        const displayName = getBlueprintDisplayName(bp, theme, pl);
        return el(
          'button',
          {
            type: 'button',
            role: 'option',
            class: `blueprint-card${picked ? ' is-picked is-selected' : ''}`,
            dataset: { blueprint: bp.type },
            'aria-selected': String(picked),
            onClick: () => {
              state.selectedBlueprint = bp.type;
              state.buildTool = 'place';
              renderVillageView();
            },
          },
          el('img', { class: 'blueprint-thumb', src: getBlueprintSprite(bp.type, theme), alt: '' }),
          el(
            'span',
            { class: 'blueprint-meta' },
            el('span', { class: 'blueprint-name' }, displayName),
            el('span', { class: 'blueprint-role' }, bp.role),
          ),
        );
      }),
    );
  }

  function onBuildingClick(proj, layout, bld) {
    if (!state.buildMode) {
      state.selectedBuildingId = bld.id;
      renderVillageView();
      if (bld.type === 'garrison') {
        openMissionDialog(proj);
      }
      return;
    }

    if (state.buildTool === 'remove') {
      layout.buildings = layout.buildings.filter((b) => b.id !== bld.id);
      if (state.selectedBuildingId === bld.id) {
        state.selectedBuildingId = layout.buildings[0]?.id || null;
      }
      if (state.movingBuildingId === bld.id) {
        state.movingBuildingId = null;
      }
      saveVillageLayout(proj.slug, layout);
      showBanner(`Demolished "${bld.label}" in ${proj.name} Village.`);
      renderVillageView();
      return;
    }

    if (state.buildTool === 'move') {
      state.movingBuildingId = state.movingBuildingId === bld.id ? null : bld.id;
      state.selectedBuildingId = bld.id;
      renderVillageView();
      return;
    }

    state.selectedBuildingId = bld.id;
    renderVillageView();
  }

  function clearPropOnTile(layout, gx, gy) {
    if (!Array.isArray(layout.tiles)) return;
    for (const t of layout.tiles) {
      if (t.gx === gx && t.gy === gy && t.prop) {
        t.prop = '';
      }
    }
  }

  function onIsoTileClick(proj, layout, gx, gy) {
    const size = resolveGridSize(layout);
    const cx = clampGridCoord(gx, size);
    const cy = clampGridCoord(gy, size);
    const key = `${cx},${cy}`;
    const occupiedBy = layout.buildings.find((b) => b.gx === cx && b.gy === cy);

    if (state.buildTool === 'road') {
      if (occupiedBy) {
        showBanner(`Tile (${cx}, ${cy}) is occupied by "${occupiedBy.label}".`);
        return;
      }
      const idx = layout.roads.indexOf(key);
      if (idx >= 0) {
        layout.roads.splice(idx, 1);
        if (Array.isArray(layout.tiles)) {
          const bridgeTile = layout.tiles.find((t) => t.gx === cx && t.gy === cy && t.kind === 'bridge');
          if (bridgeTile) bridgeTile.kind = 'water';
        }
      } else {
        layout.roads.push(key);
        if (Array.isArray(layout.tiles)) {
          const waterTile = layout.tiles.find((t) => t.gx === cx && t.gy === cy && t.kind === 'water');
          if (waterTile) {
            waterTile.kind = 'bridge';
            waterTile.prop = '';
          } else {
            clearPropOnTile(layout, cx, cy);
          }
        }
      }
      saveVillageLayout(proj.slug, layout);
      renderVillageView();
      return;
    }

    if (state.buildTool === 'move' && state.movingBuildingId) {
      const bld = layout.buildings.find((b) => b.id === state.movingBuildingId);
      if (!bld) return;
      if (bld.gx === cx && bld.gy === cy) {
        state.movingBuildingId = null;
        renderVillageView();
        return;
      }
      const verdict = validateBuildingPlacement(layout, cx, cy, bld.id);
      if (!verdict.ok) {
        showBanner(verdict.reason, 'error');
        return;
      }
      bld.gx = cx;
      bld.gy = cy;
      clearPropOnTile(layout, cx, cy);
      state.movingBuildingId = null;
      saveVillageLayout(proj.slug, layout);
      showBanner(`Moved "${bld.label}" to tile (${cx}, ${cy}).`);
      renderVillageView();
      return;
    }

    if (state.buildTool === 'place') {
      const verdict = validateBuildingPlacement(layout, cx, cy);
      if (!verdict.ok) {
        showBanner(verdict.reason, 'error');
        return;
      }
      if (layout.buildings.length >= MAX_BUILDINGS_PER_VILLAGE) {
        showBanner(`Village limit reached (${MAX_BUILDINGS_PER_VILLAGE} buildings). Demolish one before placing more.`);
        return;
      }

      const theme = worlds.getActive();
      const bp = getBlueprint(state.selectedBlueprint);
      const pl = document.documentElement.lang === 'pl';
      const newBld = {
        id: `b-${bp.type}-${Date.now().toString(36)}`,
        type: bp.type,
        label: getBlueprintDisplayName(bp, theme, pl),
        gx: cx,
        gy: cy,
        filterArea: '',
      };

      layout.buildings.push(newBld);
      clearPropOnTile(layout, cx, cy);

      // Automatically grow island grid size when crossing a building-count tier!
      const expanded = expandLayoutIfNeeded(layout, layout.buildings.length);
      if (expanded.expanded) {
        layout.gridSize = expanded.gridSize;
        layout.buildings = expanded.buildings;
        layout.roads = expanded.roads;
        layout.tiles = expanded.tiles;
      }

      state.selectedBuildingId = newBld.id;
      saveVillageLayout(proj.slug, layout);
      showBanner(
        expanded.expanded
          ? `Constructed "${newBld.label}" — island expanded to ${layout.gridSize}×${layout.gridSize} tiles!`
          : `Constructed "${newBld.label}" at tile (${cx}, ${cy}). Customize it in the inspector.`,
      );
      renderVillageView();
    }
  }

  function buildBuildingNode(proj, layout, bld, leftPct, topPct, zIndex, labelOffset, compactLabels) {
    const theme = worlds.getActive();
    const bp = getBlueprint(bld.type);
    const m = getBuildingMetrics(proj, bld);
    const isSelected = state.selectedBuildingId === bld.id;
    const isMoving = state.movingBuildingId === bld.id;
    const isAlert = m.blocked;

    const statClass = isAlert
      ? 'overhead-stat is-alert'
      : m.queued
        ? 'overhead-stat is-todo'
        : m.count === 0 && m.kind !== 'garrison'
          ? 'overhead-stat is-empty'
          : 'overhead-stat';
    const barFillClass = isAlert ? 'settlers-bar-fill is-blocked' : m.queued ? 'settlers-bar-fill is-gold' : 'settlers-bar-fill';

    const overheadStyle =
      labelOffset && (labelOffset.dx !== 0 || labelOffset.dy !== 0)
        ? { transform: `translate(${labelOffset.dx}px, ${labelOffset.dy}px)` }
        : undefined;

    return el(
      'button',
      {
        type: 'button',
        class: `iso-building${isSelected ? ' is-selected' : ''}${isMoving ? ' is-moving' : ''}${isAlert ? ' is-alert' : ''}${compactLabels ? ' is-compact' : ''}`,
        dataset: { buildingId: bld.id, buildingType: bld.type, buildingKind: bld.kind || bp.kind || bld.type },
        style: { left: `${leftPct}%`, top: `${topPct}%`, zIndex: String(zIndex) },
        'aria-label': `${buildingDisplayLabel(bld)} (${bp.role}) — ${m.badgeText}`,
        onClick: (e) => {
          e.stopPropagation();
          onBuildingClick(proj, layout, bld);
        },
      },
      isSelected ? el('span', { class: 'game-select-chevron', 'aria-hidden': 'true' }, '▼') : null,
      m.working && bp.smoke ? el('span', { class: 'work-smoke', 'aria-hidden': 'true' }) : null,
      m.working && bp.smoke ? el('span', { class: 'work-smoke s2', 'aria-hidden': 'true' }) : null,
      m.activeMissions?.length
        ? el(
            'div',
            { class: 'village-agent-avatars', 'aria-label': `${m.activeMissions.length} active agent mission(s)` },
            ...m.activeMissions.slice(0, 3).map((ms) =>
              el(
                'span',
                {
                  class: `agent-avatar-badge is-${ms.status}${isWaitingMission(ms) ? ' is-waiting' : ''}`,
                  title: `${ms.profile} (${missionActivityLabel(ms) || ms.status})${ms.spec_id ? ` · ${ms.spec_id}` : ''}`,
                },
                el('span', { class: 'agent-avatar-dot', 'aria-hidden': 'true' }),
                el('span', {}, ms.spec_id ? `${ms.profile}:${ms.spec_id}` : ms.profile),
              ),
            ),
          )
        : null,
      isSelected ? el('span', { class: 'game-select-ring', 'aria-hidden': 'true' }) : null,
      el('img', { class: 'building-sprite', src: getBlueprintSprite(bld.type, theme), alt: '' }),
      el(
        'div',
        { class: 'settlers-overhead', style: overheadStyle },
        el('div', { class: 'overhead-top' }, el('span', { class: 'overhead-name' }, buildingDisplayLabel(bld)), el('span', { class: statClass }, m.badgeText)),
        m.total > 0 || m.kind === 'inbox' || (m.kind === 'garrison' && m.working)
          ? el(
              'div',
              { class: 'settlers-bar', 'aria-hidden': 'true' },
              el('div', { class: barFillClass, style: { width: `${m.kind === 'garrison' ? 100 : m.pct}%` } }),
            )
          : m.queued
            ? el('span', { class: 'scaffolding-tag' }, 'Queued')
            : null,
        isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
      ),
    );
  }

  function renderIsoPixelVillage(proj, layout) {
    const stage = document.getElementById('village-stage');
    if (camera.project !== proj.slug) {
      resetCamera(proj.slug);
    }

    const size = resolveGridSize(layout);
    const theme = worlds.getActive();
    const effectiveTiles =
      Array.isArray(layout?.tiles) && layout.tiles.length > 0
        ? layout.tiles
        : synthesizeFallbackTerrain(layout, layout?.seed || proj.slug);
    const effectiveLayout = { ...layout, gridSize: size, theme, tiles: effectiveTiles };
    const tileMap = indexTerrainTiles(effectiveLayout);

    const projGeo = computeIsoProjection(size, 1600, 900);
    const { tw, th, toScreen } = projGeo;

    const occupied = new Map();
    for (const b of effectiveLayout.buildings) {
      occupied.set(`${b.gx},${b.gy}`, b);
    }

    const svg = svgEl('svg', {
      class: 'iso-grid-svg',
      viewBox: '0 0 1600 900',
      preserveAspectRatio: 'xMidYMid meet',
      'aria-hidden': String(!state.buildMode),
    });

    if (state.buildMode) {
      for (let gy = 0; gy < size; gy += 1) {
        for (let gx = 0; gx < size; gx += 1) {
          const key = `${gx},${gy}`;
          const tile = tileMap.get(key);
          const elev = tile?.elevation || 0;
          const c = toScreen(gx, gy, elev);
          const top = `${c.x},${c.y - th / 2}`;
          const right = `${c.x + tw / 2},${c.y}`;
          const bot = `${c.x},${c.y + th / 2}`;
          const left = `${c.x - tw / 2},${c.y}`;
          const isOcc = occupied.has(key);

          const isPlaceOrMove = state.buildTool === 'place' || (state.buildTool === 'move' && Boolean(state.movingBuildingId));
          const isRoadTool = state.buildTool === 'road' && !isOcc;

          if (isRoadTool) {
            const poly = svgEl('polygon', {
              points: `${top} ${right} ${bot} ${left}`,
              class: 'iso-tile is-clickable',
              'data-tile': key,
              tabindex: '0',
              role: 'button',
              'aria-label': tile?.kind === 'water' ? `Build bridge on water tile ${gx},${gy}` : `Toggle road on tile ${gx},${gy}`,
            });
            poly.addEventListener('click', () => onIsoTileClick(proj, layout, gx, gy));
            poly.addEventListener('keydown', (e) => {
              if (e.key === 'Enter') onIsoTileClick(proj, layout, gx, gy);
              if (e.key === ' ') e.preventDefault();
            });
            poly.addEventListener('keyup', (e) => {
              if (e.key === ' ') onIsoTileClick(proj, layout, gx, gy);
            });
            svg.append(poly);
          } else if (isPlaceOrMove && !isOcc) {
            const verdict = validateBuildingPlacement(effectiveLayout, gx, gy, state.buildTool === 'move' ? state.movingBuildingId : '');
            const poly = svgEl('polygon', {
              points: `${top} ${right} ${bot} ${left}`,
              class: verdict.ok ? 'iso-tile is-clickable' : 'iso-tile is-blocked',
              'data-tile': key,
              'data-rule-state': verdict.ok ? 'valid' : verdict.code || 'blocked',
              tabindex: verdict.ok ? '0' : '-1',
              role: 'button',
              'aria-label': verdict.ok
                ? state.buildTool === 'move'
                  ? `Move building to tile ${gx},${gy}`
                  : `Place building on tile ${gx},${gy}`
                : verdict.reason,
            });
            const titleEl = svgEl('title', {});
            titleEl.textContent = verdict.ok ? `Tile (${gx}, ${gy})` : verdict.reason;
            poly.append(titleEl);
            poly.addEventListener('click', () => onIsoTileClick(proj, layout, gx, gy));
            poly.addEventListener('keydown', (e) => {
              if (e.key === 'Enter') onIsoTileClick(proj, layout, gx, gy);
              if (e.key === ' ') e.preventDefault();
            });
            poly.addEventListener('keyup', (e) => {
              if (e.key === ' ') onIsoTileClick(proj, layout, gx, gy);
            });
            svg.append(poly);
          }
        }
      }
    }

    // Compute screen positions & resolve potential label overlaps deterministically.
    const compactLabels = size >= 12 || effectiveLayout.buildings.length >= 12;
    const labelScaleFactor = size >= 14 ? 0.8 : size >= 12 ? 0.88 : 1;
    const placedBuildings = effectiveLayout.buildings.map((b) => {
      const tile = tileMap.get(`${b.gx},${b.gy}`);
      const elev = tile?.elevation || 0;
      const pt = toScreen(b.gx, b.gy, elev);
      const m = getBuildingMetrics(proj, b);
      const approxW = Math.max(108, Math.min(200, (buildingDisplayLabel(b).length * 7.2 + String(m.badgeText || '').length * 7 + 34) * labelScaleFactor));
      const approxH = (m.total > 0 || m.queued || m.kind === 'inbox' ? 38 : 26) * labelScaleFactor;
      return { b, pt, approxW, approxH };
    });

    const rawLabelOffsets = resolveLabelCollisions(
      placedBuildings.map(({ b, pt, approxW, approxH }) => ({
        id: b.id,
        x: pt.x,
        y: pt.y + 22,
        w: approxW,
        h: approxH,
      })),
      { width: 1600, height: 900 },
    );

    const buildingNodes = placedBuildings.map(({ b, pt }) => {
      const leftPct = (pt.x / 1600) * 100;
      const topPct = ((pt.y + 8) / 900) * 100;
      const off = rawLabelOffsets.get(b.id) || { dx: 0, dy: 0 };
      // Scale virtual 1600x900 offsets gently to CSS px (~0.62x at typical 1000px stage width).
      const cssOff = { dx: Math.round(off.dx * 0.62), dy: Math.round(off.dy * 0.62) };
      return buildBuildingNode(proj, effectiveLayout, b, leftPct, topPct, b.gx + b.gy + 12, cssOff, compactLabels);
    });

    const mobileChips = effectiveLayout.buildings.map((b) => {
      const bp = getBlueprint(b.type);
      const bm = getBuildingMetrics(proj, b);
      const active = state.selectedBuildingId === b.id;
      return el(
        'button',
        {
          type: 'button',
          class: `btn btn-xs ${active ? 'btn-primary ' : 'btn-quiet '}village-mobile-chip${active ? ' is-selected' : ''}${bm.blocked ? ' is-alert' : ''}`,
          dataset: { buildingId: b.id, buildingType: b.type, buildingKind: b.kind || bp.kind || b.type },
          'aria-pressed': active ? 'true' : 'false',
          onClick: () => onBuildingClick(proj, layout, b),
        },
        el('span', { class: 'village-mobile-chip-name' }, buildingDisplayLabel(b)),
        el('span', { class: 'village-mobile-chip-stat' }, bm.badgeText),
      );
    });

    const hasBrowserPixi = typeof window !== 'undefined' && typeof WebGLRenderingContext !== 'undefined';
    const gridLabelText = `${size}×${size} · ${worldName(worlds.get(theme), 'en') || (theme === THEME_EDO ? 'Edo' : 'Forest')}`;
    const mobileHost = document.getElementById('village-mobile-buildings');

    const existingWrap = hasBrowserPixi ? stage?.querySelector('.iso-board-wrap') : null;
    const existingPixiHost = existingWrap?.querySelector('.iso-pixi-host') ?? null;
    const existingViewport = existingWrap?.querySelector('.iso-viewport') ?? null;
    const existingBoard = existingWrap?.querySelector('.iso-board') ?? null;

    if (hasBrowserPixi && existingWrap && existingPixiHost && existingViewport && existingBoard) {
      existingWrap.dataset.gridSize = String(size);
      existingWrap.dataset.villageTheme = theme;
      existingBoard.replaceChildren(svg, ...buildingNodes);
      const existingBadge = existingWrap.querySelector('.village-map-badge');
      if (existingBadge) {
        existingBadge.textContent = gridLabelText;
        existingBadge.setAttribute('aria-label', `Island size ${size} by ${size}`);
      }
      const existingZoomLabel = document.getElementById('village-zoom-label');
      applyCameraTransform(existingViewport, existingZoomLabel);

      if (mobileHost) {
        mobileHost.replaceChildren(...mobileChips);
      } else {
        const inlineMobile = stage?.querySelector('.village-mobile-buildings');
        if (inlineMobile) inlineMobile.replaceChildren(...mobileChips);
      }

      void pixiStage.render(existingPixiHost, effectiveLayout, {
        buildMode: state.buildMode,
        buildTool: state.buildTool,
        movingBuildingId: state.movingBuildingId,
        isDark: isDarkThemeActive(),
        projectName: proj.name,
      });

      scheduleLabelNudge(existingWrap);
      return;
    }

    const pixiHost = el('div', { class: 'iso-pixi-host' });
    const existingCanvas = pixiStage.getCanvas();
    if (existingCanvas) {
      pixiHost.append(existingCanvas);
    }

    const terrainNode = hasBrowserPixi
      ? pixiHost
      : el('img', {
          class: 'iso-island-img',
          src: CLASSIC_ISLAND_FALLBACK_IMG,
          alt: `Isometric floating island for ${proj.name} Village`,
        });

    const zoomLabel = el('span', { class: 'village-zoom-val mono-meta', id: 'village-zoom-label' }, `${Math.round(camera.zoom * 100)}%`);
    const viewport = el('div', { class: 'iso-viewport' }, terrainNode, el('div', { class: 'iso-board' }, svg, ...buildingNodes));

    if (hasBrowserPixi) {
      void pixiStage.render(pixiHost, effectiveLayout, {
        buildMode: state.buildMode,
        buildTool: state.buildTool,
        movingBuildingId: state.movingBuildingId,
        isDark: isDarkThemeActive(),
        projectName: proj.name,
      });
    }

    applyCameraTransform(viewport, zoomLabel);

    const zoomControls = el(
      'div',
      { class: 'village-zoom-controls', role: 'group', 'aria-label': 'Map zoom controls' },
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs village-zoom-btn',
          id: 'village-zoom-out-btn',
          title: 'Zoom out',
          'aria-label': 'Zoom out',
          onClick: () => {
            camera.zoom = Math.max(0.85, camera.zoom - 0.15);
            applyCameraTransform(viewport, zoomLabel);
          },
        },
        '−',
      ),
      zoomLabel,
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs village-zoom-btn',
          id: 'village-zoom-in-btn',
          title: 'Zoom in',
          'aria-label': 'Zoom in',
          onClick: () => {
            camera.zoom = Math.min(2.2, camera.zoom + 0.15);
            applyCameraTransform(viewport, zoomLabel);
          },
        },
        '+',
      ),
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs village-zoom-btn',
          id: 'village-zoom-fit-btn',
          title: 'Reset zoom',
          onClick: () => {
            resetCamera(camera.project);
            applyCameraTransform(viewport, zoomLabel);
          },
        },
        'Fit',
      ),
    );

    const gridPill = el(
      'div',
      { class: 'village-map-badge mono-meta', 'aria-label': `Island size ${size} by ${size}` },
      gridLabelText,
    );

    const boardWrap = el(
      'div',
      {
        class: 'iso-board-wrap',
        dataset: { gridSize: String(size), villageTheme: theme },
      },
      viewport,
      gridPill,
      zoomControls,
    );

    // Wheel zoom & drag-pan when zoomed in.
    boardWrap.addEventListener(
      'wheel',
      (e) => {
        if (!e.ctrlKey && !e.metaKey && Math.abs(e.deltaY) < 4) return;
        e.preventDefault();
        const delta = e.deltaY < 0 ? 0.12 : -0.12;
        camera.zoom = Math.max(0.85, Math.min(2.2, camera.zoom + delta));
        applyCameraTransform(viewport, zoomLabel);
      },
      { passive: false },
    );

    let dragStart = null;
    boardWrap.addEventListener('pointerdown', (e) => {
      if (camera.zoom <= 1.01) return;
      if (e.target.closest('button, polygon')) return;
      dragStart = { x: e.clientX, y: e.clientY, panX: camera.panX, panY: camera.panY };
      boardWrap.classList.add('is-panning');
    });
    boardWrap.addEventListener('pointermove', (e) => {
      if (!dragStart) return;
      const rect = boardWrap.getBoundingClientRect();
      if (!rect.width || !rect.height) return;
      camera.panX = dragStart.panX + ((e.clientX - dragStart.x) / rect.width) * 100;
      camera.panY = dragStart.panY + ((e.clientY - dragStart.y) / rect.height) * 100;
      applyCameraTransform(viewport, zoomLabel);
    });
    const endPan = () => {
      dragStart = null;
      boardWrap.classList.remove('is-panning');
    };
    boardWrap.addEventListener('pointerup', endPan);
    boardWrap.addEventListener('pointerleave', endPan);

    if (mobileHost) {
      if (stage) stage.replaceChildren(boardWrap);
      mobileHost.replaceChildren(...mobileChips);
    } else if (stage) {
      stage.replaceChildren(
        boardWrap,
        el('div', { class: 'village-mobile-buildings', role: 'group', 'aria-label': 'Village buildings' }, ...mobileChips),
      );
    }

    // Schedule post-layout DOM anti-overlap pass once in rAF to avoid forced sync reflow.
    scheduleLabelNudge(boardWrap);
  }

  function nudgeRenderedLabels(boardWrap) {
    if (!boardWrap || typeof boardWrap.getBoundingClientRect !== 'function') return;
    const wrapRect = boardWrap.getBoundingClientRect();
    if (!wrapRect.width || !wrapRect.height) return;

    const nodes = [...boardWrap.querySelectorAll('.iso-building .settlers-overhead')];
    if (nodes.length < 2) return;

    const firstRect = nodes[0].getBoundingClientRect();
    if (!firstRect.width || !firstRect.height) return;

    for (const n of nodes) {
      n.style.transform = '';
    }

    const boxes = nodes.map((n, idx) => {
      const r = n.getBoundingClientRect();
      return {
        id: String(idx),
        node: n,
        x: r.left - wrapRect.left + r.width / 2,
        y: r.top - wrapRect.top + r.height / 2,
        w: r.width + 6,
        h: r.height + 6,
      };
    });

    const offsets = resolveLabelCollisions(boxes, { width: wrapRect.width, height: wrapRect.height });
    for (const box of boxes) {
      const off = offsets.get(box.id);
      if (off && (off.dx !== 0 || off.dy !== 0)) {
        box.node.style.transform = `translate(${off.dx}px, ${off.dy}px)`;
      }
    }
  }

  function renderBuildingInspector(proj, layout) {
    const root = document.getElementById('building-inspector');
    if (!root) return;
    const tr = panelText(document.documentElement.lang);
    const theme = worlds.getActive();
    const bld = layout.buildings.find((b) => b.id === state.selectedBuildingId) || layout.buildings[0];
    if (!bld) {
      root.replaceChildren(
        el('div', { class: 'empty-state' }, 'No buildings placed yet. Turn on Build Village to construct your settlement.'),
      );
      return;
    }

    const bp = getBlueprint(bld.type);
    const m = getBuildingMetrics(proj, bld);

    const renameInput = el('input', {
      id: 'inspector-rename-input',
      type: 'text',
      class: 'text-input',
      value: bld.label,
      maxlength: '48',
    });
    const areaInput =
      bp.kind === 'area'
        ? el('input', {
            id: 'inspector-area-input',
            type: 'text',
            class: 'text-input',
            value: bld.filterArea || '',
            placeholder: 'Area or #tag (e.g. web, ocr)',
            maxlength: '64',
          })
        : null;
    const stagesInput =
      bp.kind === 'stage'
        ? el('input', {
            id: 'inspector-stages-input',
            type: 'text',
            class: 'text-input',
            value: (bld.boundStages ?? []).join(', '),
            placeholder: 'Optional custom stages (e.g. triage, investigate)',
            maxlength: '160',
          })
        : null;

    const saveEdit = () => {
      const val = renameInput.value.trim();
      if (val) bld.label = val;
      if (areaInput) bld.filterArea = areaInput.value.trim();
      if (stagesInput) {
        bld.boundStages = stagesInput.value
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
          .slice(0, 12);
      }
      saveVillageLayout(proj.slug, layout);
      showBanner(`Updated "${bld.label}" in ${proj.name} Village.`);
      renderVillageView();
    };

    const editBox = el(
      'form',
      {
        class: 'inspector-edit-box',
        onSubmit: (e) => {
          e.preventDefault();
          saveEdit();
        },
      },
      el('label', { for: 'inspector-rename-input', class: 'field-label' }, tr.buildingName || 'Building Name'),
      el(
        'div',
        { class: 'inspector-edit-row' },
        renameInput,
        el('button', { type: 'submit', id: 'inspector-save-btn', class: 'btn btn-quiet btn-xs' }, tr.save || 'Save'),
      ),
      areaInput ? el('label', { for: 'inspector-area-input', class: 'field-label' }, tr.boundArea || 'Bound Area / Tag') : null,
      areaInput ? el('div', { class: 'inspector-edit-row' }, areaInput) : null,
      stagesInput ? el('label', { for: 'inspector-stages-input', class: 'field-label' }, tr.boundStages || 'Bound Workflow Stages') : null,
      stagesInput ? el('div', { class: 'inspector-edit-row' }, stagesInput) : null,
      el('span', { class: 'mono-meta' }, `Tile (${bld.gx}, ${bld.gy}) · ${bp.role}`),
    );

    const statusBadgeClass = m.blocked ? 'pill pill-critical' : m.working ? 'pill pill-rec' : 'pill pill-muted';
    const stageTags =
      bp.kind === 'stage' || bp.kind === 'archive'
        ? bld.boundStages?.length
          ? bld.boundStages
          : bp.stages
        : bp.kind === 'area' && bld.filterArea
          ? [bld.filterArea]
          : [];
    const metaChips = el(
      'div',
      { class: 'meta-row' },
      el('span', { class: statusBadgeClass }, m.badgeText),
      ...stageTags.map((st) => el('span', { class: 'chip-outline' }, st)),
    );

    const items = [];
    if (m.kind === 'garrison') {
      items.push(
        el(
          'button',
          { type: 'button', class: 'btn btn-primary', onClick: () => openMissionDialog(proj) },
          tr.dispatchMission || 'Dispatch Mission',
        ),
      );
      for (const ms of (m.missions ?? []).slice(0, 6)) {
        items.push(renderMissionRow(ms));
      }
    } else if (m.kind === 'inbox') {
      if (!m.questions.length) {
        items.push(el('div', { class: 'empty-state' }, 'No open owner questions in this village.'));
      } else {
        for (const q of m.questions) {
          items.push(
            el(
              'button',
              {
                type: 'button',
                class: `inspector-item${q.critical ? ' is-critical' : ''}`,
                onClick: () => openQuestionDialog(q.question_id),
              },
              el(
                'div',
                { class: 'inspector-item-top' },
                el('span', { class: 'pill' }, q.kind),
                q.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : el('span', { class: 'pill' }, 'Answer'),
              ),
              el('div', { class: 'inspector-item-title' }, ...renderInlineMarkdown(q.title)),
              q.spec_id ? el('span', { class: 'mono-meta' }, `Spec ${q.spec_id}`) : null,
            ),
          );
        }
      }
    } else if (!m.specs.length) {
      items.push(el('div', { class: 'empty-state' }, 'No specs currently assigned to this building.'));
    } else {
      for (const sp of m.specs) {
        const taskLabel = sp.tasks_total > 0 ? `${sp.tasks_done}/${sp.tasks_total}` : '0/0';
        items.push(
          el(
            'button',
            {
              type: 'button',
              class: `inspector-item${sp.status === 'blocked' ? ' is-critical' : ''}`,
              onClick: () => openSpecDialog(sp.project, sp.id),
            },
            el(
              'div',
              { class: 'inspector-item-top' },
              el('span', { class: 'spec-card-id' }, sp.id),
              sp.archived
                ? el('span', { class: 'pill pill-rec' }, 'archived')
                : el('span', { class: `pill${sp.status === 'blocked' ? ' pill-blocked' : ''}` }, `${sp.column} · ${taskLabel}`),
            ),
            el('div', { class: 'inspector-item-title' }, ...renderInlineMarkdown(sp.title)),
          ),
        );
      }
    }

    const actions = el(
      'div',
      { class: 'inspector-actions' },
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          onClick: () => {
            selectProjectFilter(proj.slug);
            void refreshAll().then(() => switchView('kanban'));
          },
        },
        tr.openQuestBoard || 'Open Quest Board',
      ),
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          onClick: () => {
            selectProjectFilter(proj.slug);
            void refreshAll().then(() => switchView('inbox'));
          },
        },
        tr.openInbox || 'Open Inbox',
      ),
    );

    root.replaceChildren(
      ...[
        el(
          'div',
          { class: 'inspector-head' },
          el('div', {}, el('h2', { class: 'inspector-title' }, buildingDisplayLabel(bld)), el('span', { class: 'inspector-role-meta mono-meta' }, bp.role)),
          el('img', { class: 'inspector-sprite-preview', src: getBlueprintSprite(bld.type, theme), alt: '' }),
        ),
        metaChips,
        el('p', { class: 'inspector-desc' }, bp.desc),
        state.buildMode ? editBox : null,
        el('div', { class: 'inspector-list' }, ...items),
        actions,
      ].filter(Boolean),
    );
  }

  function renderVillageView() {
    if (explicitlyHidden || Boolean(document.getElementById('view-village')?.hidden)) {
      return;
    }
    const tr = panelText(document.documentElement.lang);
    const pl = document.documentElement.lang === 'pl';
    const proj = getActiveVillageProject();
    const emptyBox = document.getElementById('village-empty');
    const workspace = document.getElementById('village-workspace');
    const paletteBar = document.getElementById('build-palette-bar');
    const buildBtn = document.getElementById('toggle-build-btn');
    const buildLabel = document.getElementById('toggle-build-label');
    const garrisonBtn = document.getElementById('open-garrison-btn');
    const heading = document.getElementById('village-heading');
    const typePill = document.getElementById('hud-project-type');
    const fill = document.getElementById('hud-progress-fill');
    const progressText = document.getElementById('hud-progress-text');

    showDirectoriesLeft(document.getElementById('hud-directories'), state.missions, proj?.slug);

    if (!proj) {
      if (heading) heading.textContent = tr.hVillage || 'Project Village';
      if (typePill) typePill.hidden = true;
      if (fill) fill.style.width = '0%';
      if (progressText) progressText.textContent = pl ? '0/0 · Brak zadań' : '0/0 · No tasks yet';
      if (emptyBox) emptyBox.hidden = false;
      if (workspace) workspace.hidden = true;
      if (paletteBar) paletteBar.hidden = true;
      if (buildBtn) buildBtn.disabled = true;
      if (garrisonBtn) garrisonBtn.disabled = false;
      document.getElementById('village-mobile-buildings')?.replaceChildren();
      return;
    }

    if (emptyBox) emptyBox.hidden = true;
    if (workspace) workspace.hidden = false;
    if (buildBtn) buildBtn.disabled = false;
    if (garrisonBtn) garrisonBtn.disabled = false;

    const layout = getVillageLayout(proj.slug);
    const gridSize = resolveGridSize(layout);
    const theme = worlds.getActive();
    const totals = projectTaskTotals(proj.slug);

    if (heading) heading.textContent = pl ? `Wioska ${proj.name}` : `${proj.name} Village`;
    if (typePill) {
      if (proj.type) {
        typePill.textContent = proj.type;
        typePill.hidden = false;
      } else {
        typePill.hidden = true;
      }
    }

    // Sync HUD quick-theme buttons & Build Mode theme selector.
    for (const btn of document.querySelectorAll('[data-village-theme-btn]')) {
      const active = btn.dataset.villageThemeBtn === theme;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }
    const themeSelect = document.getElementById('village-theme-select');
    if (themeSelect && themeSelect.value !== theme) {
      themeSelect.value = theme;
    }

    if (fill) {
      fill.style.width = `${totals.pct}%`;
      fill.className = `settlers-bar-fill${totals.blocked > 0 || totals.critical > 0 ? ' is-blocked' : ''}`;
    }
    if (progressText) {
      if (pl) {
        progressText.textContent =
          totals.total > 0
            ? `${totals.done}/${totals.total} zadań gotowe · ${totals.remaining} pozostało (${layout.buildings.length} budynków · ${gridSize}×${gridSize})`
            : `0/0 · Brak zadań (${layout.buildings.length} budynków · ${gridSize}×${gridSize})`;
      } else {
        progressText.textContent =
          totals.total > 0
            ? `${totals.done}/${totals.total} tasks done · ${totals.remaining} remaining (${layout.buildings.length} buildings · ${gridSize}×${gridSize})`
            : `0/0 · No tasks yet (${layout.buildings.length} buildings · ${gridSize}×${gridSize})`;
      }
    }

    if (buildBtn) {
      buildBtn.classList.toggle('btn-build-on', state.buildMode);
      buildBtn.setAttribute('aria-pressed', String(state.buildMode));
    }
    if (buildLabel) {
      buildLabel.textContent = state.buildMode
        ? tr.buildVillageActive || 'Done Building'
        : tr.buildVillage || 'Build Village';
    }

    if (paletteBar) paletteBar.hidden = !state.buildMode;
    if (state.buildMode) {
      renderBuildPalette(layout);
    }

    renderIsoPixelVillage(proj, layout);
    renderBuildingInspector(proj, layout);
  }

  function focusBuilding(idOrKind) {
    const proj = getActiveVillageProject();
    if (!proj) return null;
    const layout = getVillageLayout(proj.slug);
    const bld = findBuildingInLayout(layout, idOrKind);
    if (!bld) return null;

    state.selectedBuildingId = bld.id;
    renderVillageView();

    const esc =
      typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
        ? CSS.escape(bld.id)
        : String(bld.id).replace(/["\\]/g, '\\$&');
    const desktopEl = document.querySelector(`.iso-building[data-building-id="${esc}"]`);
    const mobileEl = document.querySelector(`.village-mobile-chip[data-building-id="${esc}"]`);
    const hasBox = (node) => Boolean(node && typeof node.getClientRects === 'function' && node.getClientRects().length > 0);
    if (hasBox(desktopEl)) return desktopEl;
    if (hasBox(mobileEl)) return mobileEl;
    return desktopEl || mobileEl || null;
  }

  return {
    renderVillageView,
    setVisible,
    focusBuilding,
    selectBuilding: focusBuilding,
  };
}
