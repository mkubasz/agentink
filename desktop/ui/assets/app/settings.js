/* Settings view controller (INK-17, ADR 0026): anchor rail, search, scroll spy,
   status line, load-error block and the narrow-pane switch. Sections come from
   settings/registry.js; the Steward, Providers and Hub bodies are rendered by
   steward/profile-dialog.js into the containers this view owns. No HTML-string sinks and
   no inline style: geometry is classes, text is set through textContent. */

import { uiEl } from '/assets/ui-primitives.js';
import { STEWARD_I18N, normalizeStewardLanguage, panelText } from '/assets/steward/i18n.js';
import {
  DEFAULT_SETTINGS_SECTION,
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  currentSectionId,
  filterSections,
  parseSettingsHash,
  settingsHash,
} from '/assets/settings/registry.js';

const NARROW_PANE_PX = 720;
const SPY_OFFSET_PX = 12;

export function createSettingsView({ getLanguage, getHubStatus, onRetry, onShow }) {
  const byId = (id) => document.getElementById(id);
  let query = '';
  let active = DEFAULT_SETTINGS_SECTION;
  let spyFrame = 0;
  let spyLockedUntil = 0;

  const text = () => {
    const lang = normalizeStewardLanguage(getLanguage());
    return { ...STEWARD_I18N[lang], ...panelText(lang) };
  };
  const pane = () => byId('settings-pane');
  const sectionEl = (id) => document.querySelector(`[data-settings-section="${id}"]`);

  function visibleSections() {
    return filterSections(SETTINGS_SECTIONS, query, text());
  }

  function setActive(id) {
    active = id;
    for (const btn of byId('settings-rail')?.querySelectorAll('[data-settings-jump]') ?? []) {
      const on = btn.dataset.settingsJump === id;
      btn.classList.toggle('is-active', on);
      if (on) btn.setAttribute('aria-current', 'location');
      else btn.removeAttribute('aria-current');
    }
  }

  function renderRail() {
    const rail = byId('settings-rail');
    if (!rail) return;
    const t = text();
    rail.setAttribute('aria-label', t.setNavLabel);
    const nodes = [];
    let lastGroup = '';
    for (const sec of visibleSections()) {
      if (sec.group !== lastGroup) {
        lastGroup = sec.group;
        const group = SETTINGS_GROUPS.find((g) => g.id === sec.group);
        nodes.push(uiEl('span', { className: 'settings-rail-group', textContent: t[group.titleKey] }));
      }
      nodes.push(uiEl('button', {
        type: 'button',
        className: 'settings-anchor',
        textContent: t[sec.titleKey],
        'aria-label': t[sec.titleKey],
        dataset: { settingsJump: sec.id },
        onClick: () => jump(sec.id),
      }));
    }
    rail.replaceChildren(...nodes);
    setActive(active);
  }

  function applyFilter() {
    const shown = new Set(visibleSections().map((s) => s.id));
    for (const sec of SETTINGS_SECTIONS) {
      const el = sectionEl(sec.id);
      if (el) el.hidden = !shown.has(sec.id);
    }
    const empty = byId('settings-empty');
    if (empty) {
      empty.hidden = shown.size > 0;
      empty.textContent = shown.size > 0 ? '' : text().setNoMatch.replace('{q}', query.trim());
    }
    if (shown.size > 0 && !shown.has(active)) active = [...shown][0];
    renderRail();
  }

  function writeHash(id) {
    try {
      history.replaceState(null, '', settingsHash(id));
    } catch {
      // Restricted contexts may refuse history updates.
    }
  }

  /* Scroll by the difference of bounding rectangles: offsetTop is relative to the
     nearest positioned ancestor, which is not the scroller. */
  function scrollToSection(id) {
    const container = pane();
    const el = sectionEl(id);
    if (!container || !el || el.hidden) return;
    container.scrollTop += el.getBoundingClientRect().top - container.getBoundingClientRect().top - 4;
  }

  function jump(id, { focus = true } = {}) {
    if (query) {
      query = '';
      const input = byId('settings-search-input');
      if (input) input.value = '';
      applyFilter();
    }
    setActive(id);
    /* A short last section cannot reach the top; keep the clicked one current
       until the scroll it caused has settled. */
    spyLockedUntil = performance.now() + 500;
    scrollToSection(id);
    writeHash(id);
    if (focus) byId(`set-h-${id}`)?.focus({ preventScroll: true });
  }

  function onScroll() {
    if (spyFrame) return;
    spyFrame = requestAnimationFrame(() => {
      spyFrame = 0;
      const container = pane();
      if (!container || query || performance.now() < spyLockedUntil) return;
      const base = container.getBoundingClientRect().top - container.scrollTop;
      const tops = visibleSections()
        .map((s) => ({ id: s.id, el: sectionEl(s.id) }))
        .filter((s) => s.el && !s.el.hidden)
        .map((s) => ({ id: s.id, top: s.el.getBoundingClientRect().top - base }));
      const id = currentSectionId(tops, container.scrollTop + SPY_OFFSET_PX);
      if (id && id !== active) {
        setActive(id);
        writeHash(id);
      }
    });
  }

  /* Rows stack (label above control) below 720 px of the pane, not of the window. */
  function observeWidth() {
    const container = pane();
    const layout = container?.closest('.settings-layout');
    if (!container || !layout || typeof ResizeObserver === 'undefined') return;
    new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect?.width;
      if (typeof w === 'number') layout.classList.toggle('is-narrow', w < NARROW_PANE_PX);
    }).observe(container);
  }

  function setStatus(message, isError = false) {
    const el = byId('settings-status');
    if (!el) return;
    el.textContent = message || text().setStatusIdle;
    el.classList.toggle('is-error', Boolean(isError));
  }

  function setLoadError(message) {
    const box = byId('settings-error');
    if (!box) return;
    box.hidden = !message;
    byId('settings-error-text').textContent = message ? `${text().setLoadError}: ${message}` : '';
  }

  function renderAbout() {
    const st = getHubStatus?.() ?? null;
    const set = (id, value) => {
      const el = byId(id);
      if (el) el.textContent = value || '—';
    };
    set('about-version', st?.version);
    set('about-data-dir', st?.data_dir);
    set('about-panel-addr', st?.http && st.http !== 'off' ? st.http : window.location.origin);
  }

  /* Called each time the view becomes visible. section: id to land on, or '' to
     keep the current one. */
  function show(section = '') {
    const id = section || parseSettingsHash(window.location.hash) || active;
    onShow?.();
    renderAbout();
    setStatus('');
    applyFilter();
    const pick = SETTINGS_SECTIONS.some((s) => s.id === id) ? id : DEFAULT_SETTINGS_SECTION;
    setActive(pick);
    scrollToSection(pick);
    byId('settings-heading')?.focus({ preventScroll: true });
  }

  function bind() {
    byId('settings-search-input')?.addEventListener('input', (e) => {
      query = e.target.value;
      applyFilter();
    });
    byId('settings-search-input')?.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && query) {
        e.stopPropagation();
        e.target.value = '';
        query = '';
        applyFilter();
      }
    });
    byId('settings-retry')?.addEventListener('click', () => onRetry?.());
    pane()?.addEventListener('scroll', onScroll, { passive: true });
    observeWidth();
    renderRail();
  }

  return { bind, show, jump, setStatus, setLoadError, renderAbout, renderRail };
}
