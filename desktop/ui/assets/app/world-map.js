/* World Map view & Add City CLI generator / native folder installer dialog. */

import { panelText } from '/assets/steward/i18n.js';
import { worldMapSlots, worlds } from '/assets/app/worlds.js';
import { getEmpireMap, localized } from '/assets/app/campaigns.js';
import { placeOptionValue, resolvePlaceId } from '/assets/app/place-picker.js';

/* Q6: 6 non-overlapping clearings on the world map image (the active world's `worldMapSlots` win; these are the fallback);
   original: /assets/img/world-map.jpg (4 primary + 2 open hillside slots). */
export const WORLD_SLOTS = [
  { x: 50, y: 21, name: 'North Meadow' },
  { x: 23, y: 51, name: 'West Forest Glade' },
  { x: 76, y: 44, name: 'East Coastal Peninsula' },
  { x: 47, y: 77, name: 'South River Valley' },
  { x: 19, y: 23, name: 'Northwest Valley' },
  { x: 74, y: 74, name: 'Southeast Bluff' },
];

function activeSlots() {
  return worldMapSlots(worlds.activeWorld(), document.documentElement.lang) ?? WORLD_SLOTS;
}

export function slugifyCityName(raw) {
  return String(raw ?? '')
    .trim()
    .toLowerCase()
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

export function createWorldMapController(ctx) {
  const {
    state,
    el,
    apiFetch,
    showBanner,
    shellQuote,
    projectTaskTotals,
    getVillageLayout,
    getBlueprint,
    enterProjectVillage,
    updateMissionPreview,
    refreshAll,
    switchView,
    isActiveMission,
  } = ctx;

  function cliToken(value) {
    const str = String(value ?? '');
    if (/^[A-Za-z0-9._/@:-]+$/.test(str)) return str;
    if (str.startsWith('~/')) {
      const rest = str.slice(2);
      if (/^[A-Za-z0-9._/@:-]+$/.test(rest)) return str;
      return `~/${shellQuote(rest)}`;
    }
    return shellQuote(str);
  }

  function mapPlaces() {
    return getEmpireMap(worlds.getActive())?.places ?? [];
  }

  function chosenPlaceId() {
    return resolvePlaceId(document.getElementById('ac-place')?.value, mapPlaces(), isPolish() ? 'pl' : 'en');
  }

  /** Fills the place list for the active world and shows the field only when the world has an empire map. */
  function syncPlaceField(presetId) {
    const field = document.getElementById('ac-place-field');
    const input = document.getElementById('ac-place');
    const list = document.getElementById('ac-place-list');
    if (!field || !input || !list) return;
    const places = mapPlaces();
    field.hidden = places.length === 0;
    const lang = isPolish() ? 'pl' : 'en';
    const taken = new Set((state.projects ?? []).map((p) => p.place).filter(Boolean));
    list.replaceChildren(...places
      .slice()
      .sort((a, b) => localized(a.name, lang).localeCompare(localized(b.name, lang), lang))
      .map((p) => el('option', { value: placeOptionValue(p, lang), label: taken.has(p.id) ? '●' : '' })));
    const preset = places.find((p) => p.id === presetId);
    input.value = preset ? placeOptionValue(preset, lang) : '';
  }

  function buildAddCityCommand() {
    const name = document.getElementById('ac-name')?.value.trim() ?? '';
    const pathVal = document.getElementById('ac-path')?.value.trim() || '.';
    const rawSlug = document.getElementById('ac-slug')?.value.trim() ?? '';
    const typeVal = document.getElementById('ac-type')?.value.trim() ?? '';
    const orchVal = document.getElementById('ac-orchestrator')?.value.trim() ?? '';
    const specsDirVal = document.getElementById('ac-specs-dir')?.value.trim() ?? '';
    const placeVal = chosenPlaceId();

    const derivedSlug = rawSlug || slugifyCityName(name);
    const parts = ['ink', 'project', 'add', cliToken(pathVal)];

    if (name) parts.push('--name', cliToken(name));
    if (derivedSlug) parts.push('--slug', cliToken(derivedSlug));
    if (typeVal) parts.push('--type', cliToken(typeVal));
    if (orchVal) parts.push('--orchestrator', cliToken(orchVal));
    if (specsDirVal) parts.push('--specs-dir', cliToken(specsDirVal));
    if (placeVal) parts.push('--place', cliToken(placeVal));
    return parts.join(' ');
  }

  function updateAddCityPreview() {
    const out = document.getElementById('ac-output');
    const statusEl = document.getElementById('ac-copy-status');
    if (out) out.value = buildAddCityCommand();
    if (statusEl) statusEl.textContent = '';
  }

  function openAddCityDialog(presetPlaceId = '') {
    const dialog = document.getElementById('add-city-dialog');
    if (!dialog) return;
    syncPlaceField(typeof presetPlaceId === 'string' ? presetPlaceId : '');
    const errEl = document.getElementById('ac-form-error');
    if (errEl) errEl.hidden = true;
    updateAddCityPreview();
    if (!dialog.open) dialog.showModal();
    const browseBtn = document.getElementById('ac-browse-btn');
    if (browseBtn) browseBtn.focus();
  }

  function isPolish() {
    return document.documentElement.lang === 'pl';
  }

  function formatTaskMeta(t) {
    if (isPolish()) {
      if (t.total > 0 && t.remaining === 0) return `✓ ${t.done}/${t.total} gotowe`;
      if (t.total > 0) return `${t.done}/${t.total} · ${t.remaining} pozostało`;
      return '0/0 · Brak zadań';
    }
    if (t.total > 0 && t.remaining === 0) return `✓ ${t.done}/${t.total} done`;
    if (t.total > 0) return `${t.done}/${t.total} · ${t.remaining} left`;
    return '0/0 · No tasks yet';
  }

  function renderWorldMap() {
    const tr = panelText(document.documentElement.lang);
    const pl = isPolish();
    const emptyBox = document.getElementById('world-empty');
    const mapFrame = document.getElementById('world-map-frame');
    const directorySec = document.getElementById('world-directory');
    const statsRoot = document.getElementById('world-stats');
    const nodesRoot = document.getElementById('world-nodes');
    const dirList = document.getElementById('world-directory-list');
    const dirCount = document.getElementById('world-directory-count');

    const missionIsActive = (m) =>
      typeof isActiveMission === 'function' ? isActiveMission(m) : m.status === 'running' || m.status === 'queued';

    let totalDone = 0;
    let totalTasks = 0;
    let totalRemaining = 0;
    let totalOpenQ = 0;
    let totalCrit = 0;
    const projectSummaries = state.projects.map((p) => {
      const totals = projectTaskTotals(p.slug);
      const activeMissions = (state.missions ?? []).filter((m) => m.project === p.slug && missionIsActive(m)).length;
      totalDone += totals.done;
      totalTasks += totals.total;
      totalRemaining += totals.remaining;
      totalOpenQ += totals.openQCount;
      totalCrit += totals.critical;
      return { project: p, totals, activeMissions };
    });

    const activeMissionsCount = (state.missions ?? []).filter(missionIsActive).length;
    const openSpecsCount = (state.worldSpecs ?? []).filter((s) => !s.archived && s.status !== 'done').length;
    const estatePct = totalTasks > 0 ? Math.min(100, Math.round((totalDone / totalTasks) * 100)) : 0;
    const scoutBadgeEl = document.getElementById('nav-scout-count');
    const scoutActiveCount =
      scoutBadgeEl && !scoutBadgeEl.hidden ? Number.parseInt(scoutBadgeEl.textContent || '0', 10) || 0 : 0;

    const chronicleRoot = document.getElementById('world-chronicle');
    if (chronicleRoot) {
      let headline;
      if (pl) {
        headline =
          totalCrit > 0
            ? `${totalCrit} krytycznych decyzji czeka na Twój podpis w Inboxie.`
            : totalOpenQ > 0
              ? `${totalOpenQ} otwartych pytań czeka w osadach.`
              : activeMissionsCount > 0
                ? `${activeMissionsCount} aktywnych misji agentów pracuje we włościach.`
                : panelText('pl').worldQuiet;
      } else {
        headline =
          totalCrit > 0
            ? `${totalCrit} critical decision${totalCrit === 1 ? '' : 's'} await your seal in Inbox.`
            : totalOpenQ > 0
              ? `${totalOpenQ} open question${totalOpenQ === 1 ? '' : 's'} waiting across your settlements.`
              : activeMissionsCount > 0
                ? `${activeMissionsCount} agent mission${activeMissionsCount === 1 ? '' : 's'} actively marching across the realm.`
                : panelText('en').worldQuiet;
      }

      const counterBtn = (val, label, targetView, tone = '') =>
        el(
          'button',
          {
            type: 'button',
            class: `chronicle-counter${tone ? ` is-${tone}` : ''}`,
            onClick: () => {
              if (typeof switchView === 'function') switchView(targetView);
            },
          },
          el('strong', { class: 'chronicle-val' }, String(val)),
          el('span', { class: 'chronicle-lbl' }, label),
        );

      const inboxLabel =
        totalCrit > 0
          ? `${tr.statInbox || 'Posthouse (Inbox)'} (${totalCrit} ${pl ? 'kryt.' : 'crit'})`
          : tr.statInbox || 'Posthouse (Inbox)';
      const progressVal = totalTasks > 0 ? `${totalDone}/${totalTasks} (${estatePct}%)` : String(openSpecsCount);
      const progressLabel = totalTasks > 0 ? tr.statProgress || 'Estate Progress' : pl ? 'Otwarte spece' : 'Open specs';

      chronicleRoot.replaceChildren(
        el(
          'div',
          { class: 'chronicle-scribe' },
          el('span', { class: 'pill pill-agent' }, tr.chronicleKicker || 'Estate Chronicle · Now'),
          el('span', { class: 'chronicle-text' }, headline),
        ),
        el(
          'div',
          { class: 'chronicle-counters' },
          counterBtn(
            activeMissionsCount,
            tr.statGarrison || 'Garrison (Missions)',
            'missions',
            activeMissionsCount > 0 ? 'sage' : '',
          ),
          counterBtn(totalOpenQ, inboxLabel, 'inbox', totalOpenQ > 0 ? 'alert' : ''),
          counterBtn(progressVal, progressLabel, 'kanban'),
          counterBtn(scoutActiveCount, tr.statScout || 'Scout', 'scout', scoutActiveCount > 0 ? 'sage' : ''),
        ),
      );
    }

    if (statsRoot) {
      const settlementWord = pl
        ? state.projects.length === 1
          ? 'osada'
          : state.projects.length >= 2 && state.projects.length <= 4
            ? 'osady'
            : 'osad'
        : state.projects.length === 1
          ? 'settlement'
          : 'settlements';
      const remainingWord = pl ? 'zadań pozostało' : 'tasks remaining';
      const waitingWord =
        totalCrit > 0
          ? pl
            ? `czeka (${totalCrit} kryt.)`
            : `waiting (${totalCrit} critical)`
          : pl
            ? 'czeka w Inbox'
            : 'waiting questions';

      statsRoot.replaceChildren(
        el('div', { class: 'stat-badge' }, el('strong', {}, String(state.projects.length)), el('span', {}, settlementWord)),
        el('div', { class: 'stat-badge' }, el('strong', {}, String(totalRemaining)), el('span', {}, remainingWord)),
        el(
          'div',
          { class: `stat-badge${totalCrit > 0 || totalOpenQ > 0 ? ' is-alert' : ''}` },
          el('strong', {}, String(totalOpenQ)),
          el('span', {}, waitingWord),
        ),
      );
    }

    const addCityTitle = String(tr.addCity || '+ Add City').replace(/^\+\s*/, '');

    if (state.projects.length === 0) {
      if (emptyBox) emptyBox.hidden = false;
      if (mapFrame) mapFrame.hidden = false;
      if (directorySec) directorySec.hidden = true;
      const firstSlot = activeSlots()[0];
      if (nodesRoot) {
        nodesRoot.replaceChildren(
          el(
            'button',
            {
              type: 'button',
              class: 'world-add-pin',
              id: 'world-map-add-city-pin',
              style: { left: `${firstSlot.x}%`, top: `${firstSlot.y}%` },
              'aria-label': `${addCityTitle} at ${firstSlot.name}`,
              onClick: () => openAddCityDialog(),
            },
            el('span', { class: 'world-add-plus', 'aria-hidden': 'true' }, '+'),
            el(
              'span',
              { class: 'world-add-label' },
              el('span', { class: 'world-add-title' }, addCityTitle),
              el('span', { class: 'world-add-sub' }, firstSlot.name),
            ),
          ),
        );
      }
      if (dirList) dirList.replaceChildren();
      return;
    }

    if (emptyBox) emptyBox.hidden = true;
    if (mapFrame) mapFrame.hidden = false;
    if (directorySec) directorySec.hidden = false;

    const slots = activeSlots();
    const pinned = projectSummaries.slice(0, slots.length);
    const pins = pinned.map(({ project: p, totals: t, activeMissions }, idx) => {
      const slot = slots[idx];
      const layout = getVillageLayout(p.slug);
      const isAlert = t.critical > 0 || t.blocked > 0;
      const fillClass = isAlert ? 'settlers-bar-fill is-blocked' : 'settlers-bar-fill';
      const leadType = layout.buildings.find((b) => b.type === 'forge')?.type || layout.buildings[0]?.type || 'posthouse';
      const leadSprite = getBlueprint(leadType).sprite;
      const taskMeta = formatTaskMeta(t);
      const allDone = t.total > 0 && t.remaining === 0;

      const statusPill =
        t.openQCount > 0
          ? el('span', { class: `pill${t.critical > 0 ? ' pill-critical' : ' pill-blocked'}` }, `${t.openQCount} Q`)
          : activeMissions > 0
            ? el('span', { class: 'pill pill-rec' }, pl ? `● ${activeMissions} akt.` : `● ${activeMissions} live`)
            : allDone
              ? el('span', { class: 'pill pill-rec' }, pl ? '✓ gotowe' : '✓ done')
              : el('span', { class: 'pill pill-rec' }, pl ? `${t.activeCount} akt.` : `${t.activeCount} active`);

      return el(
        'button',
        {
          type: 'button',
          class: `world-settlement${isAlert ? ' is-alert' : ''}`,
          dataset: { settlement: p.slug },
          title: `${p.name} — ${taskMeta}`,
          style: { left: `${slot.x}%`, top: `${slot.y}%` },
          'aria-label': `Enter ${p.name} Village (${taskMeta})`,
          onClick: () => enterProjectVillage(p.slug),
        },
        el(
          'div',
          { class: 'world-settlement-top' },
          el('img', { class: 'world-mini-sprite', src: leadSprite, alt: '' }),
          el('div', {}, el('div', { class: 'world-settlement-name' }, p.name), el('div', { class: 'world-settlement-sub' }, p.type || p.slug)),
        ),
        el('div', { class: 'settlers-bar', 'aria-hidden': 'true' }, el('div', { class: fillClass, style: { width: `${t.pct}%` } })),
        el('div', { class: 'world-settlement-meta' }, el('span', { class: 'mono-meta' }, taskMeta), statusPill),
        isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
      );
    });

    const nextSlot = slots[pinned.length];
    const addPin = el(
      'button',
      {
        type: 'button',
        class: nextSlot ? 'world-add-pin' : 'world-add-pin is-corner',
        id: 'world-map-add-city-pin',
        style: nextSlot ? { left: `${nextSlot.x}%`, top: `${nextSlot.y}%` } : {},
        'aria-label': nextSlot ? `${addCityTitle} at ${nextSlot.name}` : addCityTitle,
        onClick: () => openAddCityDialog(),
      },
      el('span', { class: 'world-add-plus', 'aria-hidden': 'true' }, '+'),
      el(
        'span',
        { class: 'world-add-label' },
        el('span', { class: 'world-add-title' }, addCityTitle),
        el('span', { class: 'world-add-sub' }, nextSlot ? nextSlot.name : 'Generate agentink-cli CLI'),
      ),
    );
    if (nodesRoot) nodesRoot.replaceChildren(...pins, addPin);

    if (dirCount) {
      dirCount.textContent =
        state.projects.length > slots.length
          ? pl
            ? `${slots.length} / ${state.projects.length} na mapie · wszystkie poniżej`
            : `${slots.length} / ${state.projects.length} pinned on map · all listed below`
          : `${pinned.length} / ${state.projects.length}`;
    }

    const dirCards = projectSummaries.map(({ project: p, totals: t, activeMissions }) => {
      const isAlert = t.critical > 0 || t.blocked > 0;
      const fillClass = isAlert ? 'settlers-bar-fill is-blocked' : 'settlers-bar-fill';
      const taskMeta = formatTaskMeta(t);
      const allDone = t.total > 0 && t.remaining === 0;

      const topBadge =
        t.openQCount > 0
          ? el('span', { class: `pill${t.critical > 0 ? ' pill-critical' : ' pill-blocked'}` }, `${t.openQCount} Q`)
          : allDone
            ? el('span', { class: 'pill pill-rec' }, pl ? '✓ gotowe' : '✓ done')
            : el('span', { class: 'pill' }, p.slug);

      return el(
        'button',
        {
          type: 'button',
          class: `world-dir-card${isAlert ? ' is-alert' : ''}`,
          dataset: { openSettlement: p.slug },
          onClick: () => enterProjectVillage(p.slug),
        },
        el('div', { class: 'world-dir-top' }, el('span', { class: 'world-dir-name' }, p.name), topBadge),
        el('div', { class: 'settlers-bar', 'aria-hidden': 'true' }, el('div', { class: fillClass, style: { width: `${t.pct}%` } })),
        el(
          'div',
          { class: 'world-settlement-meta' },
          el('span', { class: 'mono-meta' }, taskMeta),
          t.blocked > 0
            ? el('span', { class: 'pill pill-blocked' }, `${t.blocked} ${pl ? 'zabl.' : 'blocked'}`)
            : activeMissions > 0
              ? el('span', { class: 'pill pill-rec' }, pl ? `● ${activeMissions} akt.` : `● ${activeMissions} live`)
              : null,
        ),
        isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
      );
    });
    if (dirList) dirList.replaceChildren(...dirCards);
  }

  async function pickFolderIntoAddCity() {
    const browseBtn = document.getElementById('ac-browse-btn');
    const statusEl = document.getElementById('ac-copy-status');
    const errEl = document.getElementById('ac-form-error');
    const metaEl = document.getElementById('ac-detect-meta');
    if (errEl) errEl.hidden = true;
    if (browseBtn) browseBtn.disabled = true;
    if (statusEl) statusEl.textContent = 'Opening native folder picker…';

    try {
      const res = await apiFetch('/v1/system/pick-folder', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
      if (res.cancelled || !res.path) {
        if (statusEl) statusEl.textContent = '';
        return;
      }
      const pathEl = document.getElementById('ac-path');
      const nameEl = document.getElementById('ac-name');
      const slugEl = document.getElementById('ac-slug');
      const typeEl = document.getElementById('ac-type');
      const specsEl = document.getElementById('ac-specs-dir');
      if (pathEl) pathEl.value = res.path;
      if (nameEl && res.name) nameEl.value = res.name;
      if (slugEl && res.slug) slugEl.value = res.slug;
      if (typeEl && res.type) typeEl.value = res.type;
      if (specsEl && res.specs_dir) specsEl.value = res.specs_dir;
      if (metaEl) {
        const pills = [
          res.is_git ? el('span', { class: 'pill pill-rec' }, 'git repo') : null,
          res.type ? el('span', { class: 'pill pill-agent' }, res.type) : null,
          res.specs_dir ? el('span', { class: 'pill pill-muted' }, res.specs_dir) : null,
        ].filter(Boolean);
        metaEl.hidden = pills.length === 0;
        metaEl.replaceChildren(...pills);
      }
      updateAddCityPreview();
      if (statusEl) statusEl.textContent = `Selected ${res.path}`;
    } catch (err) {
      if (errEl) {
        errEl.textContent = err?.message || 'Could not open folder picker — paste the path manually.';
        errEl.hidden = false;
      }
      if (statusEl) statusEl.textContent = '';
    } finally {
      if (browseBtn) browseBtn.disabled = false;
    }
  }

  async function pickFolderIntoMissionCwd() {
    const btn = document.getElementById('m-cwd-browse-btn');
    const cwdEl = document.getElementById('m-cwd');
    if (btn) btn.disabled = true;
    try {
      const res = await apiFetch('/v1/system/pick-folder', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
      if (!res.cancelled && res.path && cwdEl) {
        cwdEl.value = res.path;
        updateMissionPreview(true);
      }
    } catch (err) {
      showBanner(`Folder picker failed: ${err.message}`, 'error');
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  async function submitAddCityAndInstall(e) {
    e.preventDefault();
    const pathVal = document.getElementById('ac-path')?.value.trim() ?? '';
    const nameVal = document.getElementById('ac-name')?.value.trim() ?? '';
    const rawSlug = document.getElementById('ac-slug')?.value.trim() ?? '';
    const typeVal = document.getElementById('ac-type')?.value.trim() ?? '';
    const orchVal = document.getElementById('ac-orchestrator')?.value.trim() ?? '';
    const specsDirVal = document.getElementById('ac-specs-dir')?.value.trim() ?? '';
    const runInstaller = Boolean(document.getElementById('ac-install-skills')?.checked);
    const placeId = chosenPlaceId();
    const placeRaw = document.getElementById('ac-place')?.value.trim() ?? '';
    const errEl = document.getElementById('ac-form-error');
    const statusEl = document.getElementById('ac-copy-status');
    const addBtn = document.getElementById('ac-add-btn');

    if (!pathVal || pathVal === '.') {
      if (errEl) {
        errEl.textContent = 'Pick a folder with Browse… or enter the absolute path to your repository.';
        errEl.hidden = false;
      }
      document.getElementById('ac-path')?.focus();
      return;
    }

    if (placeRaw && !placeId) {
      if (errEl) {
        errEl.textContent = 'Pick a place from the list, or clear the field.';
        errEl.hidden = false;
      }
      document.getElementById('ac-place')?.focus();
      return;
    }

    const slug = rawSlug || slugifyCityName(nameVal || pathVal.split('/').pop() || 'project');
    if (errEl) errEl.hidden = true;
    if (addBtn) addBtn.disabled = true;
    if (statusEl) statusEl.textContent = 'Registering project…';

    try {
      const proj = await apiFetch('/v1/projects', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          slug,
          name: nameVal || slug,
          path: pathVal,
          specs_dir: specsDirVal || undefined,
          orchestrator: orchVal || undefined,
          type: typeVal || undefined,
          place: placeId || undefined,
        }),
      });

      let installSummary = '';
      if (runInstaller) {
        if (statusEl) statusEl.textContent = 'Installing AgentInk skills…';
        const inst = await apiFetch(`/v1/projects/${encodeURIComponent(proj.slug)}/install`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ sync_skills: true, create_specs_dir: true }),
        });
        installSummary = ` · installer synced ${inst.skills_changed} skill files (${(inst.targets ?? []).join(', ') || 'agents'})`;
      }

      await refreshAll();
      showBanner(`Added project ${proj.name} (${proj.slug})${installSummary}.`);
      document.getElementById('add-city-dialog')?.close();
    } catch (err) {
      if (errEl) {
        errEl.textContent = err?.message || 'Failed to register project.';
        errEl.hidden = false;
      }
      if (statusEl) statusEl.textContent = '';
    } finally {
      if (addBtn) addBtn.disabled = false;
    }
  }

  async function copyAddCityCommand(e) {
    e.preventDefault();
    const out = document.getElementById('ac-output');
    const statusEl = document.getElementById('ac-copy-status');
    const cmd = buildAddCityCommand();
    if (out) out.value = cmd;

    let copied = false;
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        await navigator.clipboard.writeText(cmd);
        copied = true;
      }
    } catch {
      copied = false;
    }

    if (!copied && out) {
      out.focus();
      out.select();
      try {
        copied = document.execCommand('copy');
      } catch {
        copied = false;
      }
    }

    if (statusEl) {
      statusEl.textContent = copied ? 'Copied CLI command to clipboard.' : 'Selected above — press Cmd/Ctrl+C to copy.';
    }
  }

  return {
    renderWorldMap,
    buildAddCityCommand,
    updateAddCityPreview,
    openAddCityDialog,
    pickFolderIntoAddCity,
    pickFolderIntoMissionCwd,
    submitAddCityAndInstall,
    copyAddCityCommand,
  };
}
