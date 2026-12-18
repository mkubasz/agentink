/* Project Village view: 8x8 isometric pixel-art island, Settlers HUD,
   Build Mode palette/tools, building catalog, and Building Inspector. */

import { panelText } from '../steward/i18n.js';

export const GRID_SIZE = 8;
export const MAX_BUILDINGS_PER_VILLAGE = 24;

/* 9 modular pixel-art building blueprints embedded under /assets/sprites/. */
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

export function defaultVillageLayout() {
  return {
    buildings: [
      { id: 'b-watchtower', type: 'watchtower', label: 'Watchtower', gx: 0, gy: 2, filterArea: '' },
      { id: 'b-oak', type: 'oak', label: 'Oak Archive', gx: 2, gy: 0, filterArea: '' },
      { id: 'b-posthouse', type: 'posthouse', label: 'Post House', gx: 0, gy: 5, filterArea: '' },
      { id: 'b-forge', type: 'forge', label: 'Blacksmith Forge', gx: 3, gy: 3, filterArea: '' },
      { id: 'b-windmill', type: 'windmill', label: 'Architect Study', gx: 5, gy: 0, filterArea: '' },
      { id: 'b-library', type: 'library', label: 'Herbarium Study', gx: 2, gy: 7, filterArea: '' },
      { id: 'b-garrison', type: 'garrison', label: 'Garrison', gx: 5, gy: 5, filterArea: '' },
      { id: 'b-guildboard', type: 'guildboard', label: 'Guild Board', gx: 7, gy: 2, filterArea: '' },
      { id: 'b-gate', type: 'gate', label: 'Stone Gate', gx: 6, gy: 7, filterArea: '' },
    ],
    roads: ['1,5', '2,5', '3,5', '4,5', '3,4', '4,4', '5,4', '5,6'],
  };
}

export function getBlueprint(type) {
  return BUILDING_CATALOG.find((b) => b.type === type) || BUILDING_CATALOG[0];
}

export function clampGridCoord(n) {
  const num = Number.parseInt(n, 10);
  if (Number.isNaN(num)) return 0;
  return Math.max(0, Math.min(GRID_SIZE - 1, num));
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

  function renderBuildPalette() {
    for (const btn of document.querySelectorAll('[data-tool]')) {
      const active = btn.dataset.tool === state.buildTool;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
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
          el('img', { class: 'blueprint-thumb', src: bp.sprite, alt: '' }),
          el(
            'span',
            { class: 'blueprint-meta' },
            el('span', { class: 'blueprint-name' }, bp.name),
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

  function onIsoTileClick(proj, layout, gx, gy) {
    const cx = clampGridCoord(gx);
    const cy = clampGridCoord(gy);
    const key = `${cx},${cy}`;
    const occupiedBy = layout.buildings.find((b) => b.gx === cx && b.gy === cy);

    if (state.buildTool === 'road') {
      if (occupiedBy) {
        showBanner(`Tile (${cx}, ${cy}) is occupied by "${occupiedBy.label}".`);
        return;
      }
      const idx = layout.roads.indexOf(key);
      if (idx >= 0) layout.roads.splice(idx, 1);
      else layout.roads.push(key);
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
      if (occupiedBy) {
        showBanner(`Tile (${cx}, ${cy}) is already occupied by "${occupiedBy.label}".`);
        return;
      }
      bld.gx = cx;
      bld.gy = cy;
      state.movingBuildingId = null;
      saveVillageLayout(proj.slug, layout);
      showBanner(`Moved "${bld.label}" to tile (${cx}, ${cy}).`);
      renderVillageView();
      return;
    }

    if (state.buildTool === 'place') {
      if (occupiedBy) {
        showBanner(`Tile (${cx}, ${cy}) is already occupied by "${occupiedBy.label}".`);
        return;
      }
      if (layout.buildings.length >= MAX_BUILDINGS_PER_VILLAGE) {
        showBanner(`Village limit reached (${MAX_BUILDINGS_PER_VILLAGE} buildings). Demolish one before placing more.`);
        return;
      }
      const bp = getBlueprint(state.selectedBlueprint);
      const newBld = {
        id: `b-${bp.type}-${Date.now().toString(36)}`,
        type: bp.type,
        label: bp.name,
        gx: cx,
        gy: cy,
        filterArea: '',
      };
      layout.buildings.push(newBld);
      state.selectedBuildingId = newBld.id;
      saveVillageLayout(proj.slug, layout);
      showBanner(`Constructed "${newBld.label}" at tile (${cx}, ${cy}). Customize it in the inspector.`);
      renderVillageView();
    }
  }

  function buildBuildingNode(proj, layout, bld, leftPct, topPct, zIndex) {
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

    return el(
      'button',
      {
        type: 'button',
        class: `iso-building${isSelected ? ' is-selected' : ''}${isMoving ? ' is-moving' : ''}${isAlert ? ' is-alert' : ''}`,
        dataset: { buildingId: bld.id, buildingType: bld.type, buildingKind: bld.kind || bp.kind || bld.type },
        style: { left: `${leftPct}%`, top: `${topPct}%`, zIndex: String(zIndex) },
        'aria-label': `${bld.label} (${bp.role}) — ${m.badgeText}`,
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
      el('img', { class: 'building-sprite', src: bp.sprite, alt: '' }),
      el(
        'div',
        { class: 'settlers-overhead' },
        el('div', { class: 'overhead-top' }, el('span', { class: 'overhead-name' }, bld.label), el('span', { class: statClass }, m.badgeText)),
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
    const tw = 124;
    const th = 58;
    const originX = 800;
    const originY = 228;

    const toScreen = (gx, gy) => ({
      x: originX + (gx - gy) * (tw / 2),
      y: originY + (gx + gy) * (th / 2),
    });

    const occupied = new Map();
    for (const b of layout.buildings) {
      occupied.set(`${b.gx},${b.gy}`, b);
    }
    const roadSet = new Set(layout.roads || []);

    const svg = svgEl('svg', {
      class: 'iso-grid-svg',
      viewBox: '0 0 1600 900',
      preserveAspectRatio: 'xMidYMid slice',
      'aria-hidden': String(!state.buildMode),
    });

    for (let gy = 0; gy < GRID_SIZE; gy += 1) {
      for (let gx = 0; gx < GRID_SIZE; gx += 1) {
        const key = `${gx},${gy}`;
        const c = toScreen(gx, gy);
        const top = `${c.x},${c.y - th / 2}`;
        const right = `${c.x + tw / 2},${c.y}`;
        const bot = `${c.x},${c.y + th / 2}`;
        const left = `${c.x - tw / 2},${c.y}`;
        const isOcc = occupied.has(key);

        if (roadSet.has(key)) {
          const inset = `${c.x},${c.y - th * 0.42} ${c.x + tw * 0.42},${c.y} ${c.x},${c.y + th * 0.42} ${c.x - tw * 0.42},${c.y}`;
          svg.append(svgEl('polygon', { points: inset, class: 'iso-tile-road-decal', 'pointer-events': 'none' }));
        }

        const canPlaceHere =
          state.buildMode &&
          (state.buildTool === 'place' || (state.buildTool === 'move' && Boolean(state.movingBuildingId))) &&
          !isOcc;
        const canRoadHere = state.buildMode && state.buildTool === 'road' && !isOcc;

        if (canPlaceHere || canRoadHere) {
          const poly = svgEl('polygon', {
            points: `${top} ${right} ${bot} ${left}`,
            class: 'iso-tile is-clickable',
            'data-tile': key,
            tabindex: '0',
            role: 'button',
            'aria-label':
              state.buildTool === 'road'
                ? `Toggle road on tile ${gx},${gy}`
                : state.buildTool === 'move'
                  ? `Move building to tile ${gx},${gy}`
                  : `Place building on tile ${gx},${gy}`,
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
        }
      }
    }

    const buildingNodes = layout.buildings.map((b) => {
      const pt = toScreen(b.gx, b.gy);
      const leftPct = (pt.x / 1600) * 100;
      const topPct = ((pt.y + 10) / 900) * 100;
      return buildBuildingNode(proj, layout, b, leftPct, topPct, b.gx + b.gy + 12);
    });

    const mobileChips = layout.buildings.map((b) => {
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
        el('span', { class: 'village-mobile-chip-name' }, b.label),
        el('span', { class: 'village-mobile-chip-stat' }, bm.badgeText),
      );
    });

    const boardWrap = el(
      'div',
      { class: 'iso-board-wrap' },
      el('img', {
        class: 'iso-island-img',
        src: '/assets/img/pixel-island-empty.jpg',
        alt: `Isometric pixel-art floating island for ${proj.name} Village`,
      }),
      el('div', { class: 'iso-board' }, svg, ...buildingNodes),
    );

    const mobileHost = document.getElementById('village-mobile-buildings');
    if (mobileHost) {
      if (stage) stage.replaceChildren(boardWrap);
      mobileHost.replaceChildren(...mobileChips);
    } else if (stage) {
      stage.replaceChildren(
        boardWrap,
        el('div', { class: 'village-mobile-buildings', role: 'group', 'aria-label': 'Village buildings' }, ...mobileChips),
      );
    }
  }

  function renderBuildingInspector(proj, layout) {
    const root = document.getElementById('building-inspector');
    if (!root) return;
    const tr = panelText(document.documentElement.lang);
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
          el('div', {}, el('h2', { class: 'inspector-title' }, bld.label), el('span', { class: 'inspector-role-meta mono-meta' }, bp.role)),
          el('img', { class: 'inspector-sprite-preview', src: bp.sprite, alt: '' }),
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

    if (fill) {
      fill.style.width = `${totals.pct}%`;
      fill.className = `settlers-bar-fill${totals.blocked > 0 || totals.critical > 0 ? ' is-blocked' : ''}`;
    }
    if (progressText) {
      if (pl) {
        progressText.textContent =
          totals.total > 0
            ? `${totals.done}/${totals.total} zadań gotowe · ${totals.remaining} pozostało (${layout.buildings.length} budynków)`
            : `0/0 · Brak zadań (${layout.buildings.length} budynków)`;
      } else {
        progressText.textContent =
          totals.total > 0
            ? `${totals.done}/${totals.total} tasks done · ${totals.remaining} remaining (${layout.buildings.length} buildings)`
            : `0/0 · No tasks yet (${layout.buildings.length} buildings)`;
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
      renderBuildPalette();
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
    focusBuilding,
    selectBuilding: focusBuilding,
  };
}
