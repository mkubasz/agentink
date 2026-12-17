/* World Map view & Add City CLI generator / native folder installer dialog. */

/* Q6: 6 non-overlapping clearings on /assets/img/world-map.jpg (4 primary + 2 open hillside slots). */
export const WORLD_SLOTS = [
  { x: 50, y: 21, name: 'North Meadow' },
  { x: 23, y: 51, name: 'West Forest Glade' },
  { x: 76, y: 44, name: 'East Coastal Peninsula' },
  { x: 47, y: 77, name: 'South River Valley' },
  { x: 19, y: 23, name: 'Northwest Valley' },
  { x: 74, y: 74, name: 'Southeast Bluff' },
];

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

  function buildAddCityCommand() {
    const name = document.getElementById('ac-name')?.value.trim() ?? '';
    const pathVal = document.getElementById('ac-path')?.value.trim() || '.';
    const rawSlug = document.getElementById('ac-slug')?.value.trim() ?? '';
    const typeVal = document.getElementById('ac-type')?.value.trim() ?? '';
    const orchVal = document.getElementById('ac-orchestrator')?.value.trim() ?? '';
    const specsDirVal = document.getElementById('ac-specs-dir')?.value.trim() ?? '';

    const derivedSlug = rawSlug || slugifyCityName(name);
    const parts = ['ink', 'project', 'add', cliToken(pathVal)];

    if (name) parts.push('--name', cliToken(name));
    if (derivedSlug) parts.push('--slug', cliToken(derivedSlug));
    if (typeVal) parts.push('--type', cliToken(typeVal));
    if (orchVal) parts.push('--orchestrator', cliToken(orchVal));
    if (specsDirVal) parts.push('--specs-dir', cliToken(specsDirVal));
    return parts.join(' ');
  }

  function updateAddCityPreview() {
    const out = document.getElementById('ac-output');
    const statusEl = document.getElementById('ac-copy-status');
    if (out) out.value = buildAddCityCommand();
    if (statusEl) statusEl.textContent = '';
  }

  function openAddCityDialog() {
    const dialog = document.getElementById('add-city-dialog');
    if (!dialog) return;
    const errEl = document.getElementById('ac-form-error');
    if (errEl) errEl.hidden = true;
    updateAddCityPreview();
    if (!dialog.open) dialog.showModal();
    const browseBtn = document.getElementById('ac-browse-btn');
    if (browseBtn) browseBtn.focus();
  }

  function renderWorldMap() {
    const emptyBox = document.getElementById('world-empty');
    const mapFrame = document.getElementById('world-map-frame');
    const directorySec = document.getElementById('world-directory');
    const statsRoot = document.getElementById('world-stats');
    const nodesRoot = document.getElementById('world-nodes');
    const dirList = document.getElementById('world-directory-list');
    const dirCount = document.getElementById('world-directory-count');

    let totalRemaining = 0;
    let totalOpenQ = 0;
    let totalCrit = 0;
    const projectSummaries = state.projects.map((p) => {
      const totals = projectTaskTotals(p.slug);
      totalRemaining += totals.remaining;
      totalOpenQ += totals.openQCount;
      totalCrit += totals.critical;
      return { project: p, totals };
    });

    statsRoot.replaceChildren(
      el('div', { class: 'stat-badge' }, el('strong', {}, String(state.projects.length)), el('span', {}, 'project villages')),
      el('div', { class: 'stat-badge' }, el('strong', {}, String(totalRemaining)), el('span', {}, 'tasks remaining')),
      el(
        'div',
        { class: `stat-badge${totalCrit > 0 ? ' is-alert' : ''}` },
        el('strong', {}, String(totalOpenQ)),
        el('span', {}, totalCrit > 0 ? `waiting (${totalCrit} critical)` : 'waiting questions'),
      ),
    );

    if (state.projects.length === 0) {
      emptyBox.hidden = false;
      mapFrame.hidden = false;
      directorySec.hidden = true;
      const firstSlot = WORLD_SLOTS[0];
      nodesRoot.replaceChildren(
        el(
          'button',
          {
            type: 'button',
            class: 'world-add-pin',
            id: 'world-map-add-city-pin',
            style: { left: `${firstSlot.x}%`, top: `${firstSlot.y}%` },
            'aria-label': `Add a new city at ${firstSlot.name}`,
            onClick: () => openAddCityDialog(),
          },
          el('span', { class: 'world-add-plus', 'aria-hidden': 'true' }, '+'),
          el(
            'span',
            { class: 'world-add-label' },
            el('span', { class: 'world-add-title' }, 'Add City'),
            el('span', { class: 'world-add-sub' }, firstSlot.name),
          ),
        ),
      );
      dirList.replaceChildren();
      return;
    }

    emptyBox.hidden = true;
    mapFrame.hidden = false;
    directorySec.hidden = false;

    const pinned = projectSummaries.slice(0, WORLD_SLOTS.length);
    const pins = pinned.map(({ project: p, totals: t }, idx) => {
      const slot = WORLD_SLOTS[idx];
      const layout = getVillageLayout(p.slug);
      const isAlert = t.critical > 0 || t.blocked > 0;
      const fillClass = isAlert ? 'settlers-bar-fill is-blocked' : 'settlers-bar-fill';
      const leadType = layout.buildings.find((b) => b.type === 'forge')?.type || layout.buildings[0]?.type || 'posthouse';
      const leadSprite = getBlueprint(leadType).sprite;
      const taskMeta = t.total > 0 ? `${t.done}/${t.total} · ${t.remaining} left` : '0/0 · No tasks yet';

      return el(
        'button',
        {
          type: 'button',
          class: `world-settlement${isAlert ? ' is-alert' : ''}`,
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
        el(
          'div',
          { class: 'world-settlement-meta' },
          el('span', { class: 'mono-meta' }, taskMeta),
          t.openQCount > 0
            ? el('span', { class: `pill${t.critical > 0 ? ' pill-critical' : ''}` }, `${t.openQCount} Q`)
            : el('span', { class: 'pill pill-rec' }, `${t.activeCount} active`),
        ),
        isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
      );
    });

    const nextSlot = WORLD_SLOTS[pinned.length];
    const addPin = el(
      'button',
      {
        type: 'button',
        class: nextSlot ? 'world-add-pin' : 'world-add-pin is-corner',
        id: 'world-map-add-city-pin',
        style: nextSlot ? { left: `${nextSlot.x}%`, top: `${nextSlot.y}%` } : {},
        'aria-label': nextSlot ? `Add a new city at ${nextSlot.name}` : 'Add a new city',
        onClick: () => openAddCityDialog(),
      },
      el('span', { class: 'world-add-plus', 'aria-hidden': 'true' }, '+'),
      el(
        'span',
        { class: 'world-add-label' },
        el('span', { class: 'world-add-title' }, 'Add City'),
        el('span', { class: 'world-add-sub' }, nextSlot ? nextSlot.name : 'Generate ink CLI'),
      ),
    );
    nodesRoot.replaceChildren(...pins, addPin);

    dirCount.textContent =
      state.projects.length > WORLD_SLOTS.length
        ? `${WORLD_SLOTS.length} pinned on map · all ${state.projects.length} listed below`
        : `${state.projects.length} settlement${state.projects.length === 1 ? '' : 's'}`;

    const dirCards = projectSummaries.map(({ project: p, totals: t }) => {
      const isAlert = t.critical > 0 || t.blocked > 0;
      const fillClass = isAlert ? 'settlers-bar-fill is-blocked' : 'settlers-bar-fill';
      const taskMeta = t.total > 0 ? `${t.done}/${t.total} · ${t.remaining} left` : '0/0 · No tasks yet';

      return el(
        'button',
        {
          type: 'button',
          class: `world-dir-card${isAlert ? ' is-alert' : ''}`,
          onClick: () => enterProjectVillage(p.slug),
        },
        el(
          'div',
          { class: 'world-dir-top' },
          el('span', { class: 'world-dir-name' }, p.name),
          t.openQCount > 0 ? el('span', { class: `pill${t.critical > 0 ? ' pill-critical' : ''}` }, `${t.openQCount} Q`) : el('span', { class: 'pill' }, p.slug),
        ),
        el('div', { class: 'settlers-bar', 'aria-hidden': 'true' }, el('div', { class: fillClass, style: { width: `${t.pct}%` } })),
        el(
          'div',
          { class: 'world-settlement-meta' },
          el('span', { class: 'mono-meta' }, taskMeta),
          t.blocked > 0 ? el('span', { class: 'pill pill-blocked' }, `${t.blocked} blocked`) : null,
        ),
        isAlert ? el('span', { class: 'beacon-pip', 'aria-hidden': 'true' }) : null,
      );
    });
    dirList.replaceChildren(...dirCards);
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
