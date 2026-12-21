/* Active world of the hub (INK-19, ADR 0029): loads the packs, follows the server, and applies the
   world's look and vocabulary. The server is the single source of truth, never the browser. */

import { setWorldTerms } from '/assets/steward/i18n.js';
import { loadCampaigns } from '/assets/app/campaigns.js';
import { loadWorldPacks, worldName, worldTerms, worlds } from '/assets/app/worlds.js';

const THEME_LINK_ID = 'world-theme-link';

export function createWorldController({ apiFetch, onChange }) {
  let ready = false;

  function applyPresentation() {
    const world = worlds.activeWorld();
    if (!world) return;
    const root = document.documentElement;
    root.dataset.world = world.id;
    setWorldTerms({ en: worldTerms(world, 'en'), pl: worldTerms(world, 'pl') });

    const mapImg = document.getElementById('world-map-img');
    if (mapImg && world.map?.worldMap) {
      if (mapImg.getAttribute('src') !== world.map.worldMap) mapImg.setAttribute('src', world.map.worldMap);
      mapImg.setAttribute('alt', `Illustrated map of ${worldName(world, 'en')} with clearings for project villages`);
    }

    let link = document.getElementById(THEME_LINK_ID);
    const href = world.theme?.stylesheet || '';
    if (!href) {
      link?.remove();
    } else {
      if (!link) {
        link = document.createElement('link');
        link.id = THEME_LINK_ID;
        link.rel = 'stylesheet';
        document.head.append(link);
      }
      if (link.getAttribute('href') !== href) link.setAttribute('href', href);
    }
  }

  /** Reads the server's choice and applies it. Returns true when the active world changed. */
  async function sync() {
    let id = worlds.getActive();
    try {
      const view = await apiFetch('/v1/world');
      id = worlds.normalizeId(view?.world);
    } catch {
      // Keep the current world when the hub cannot be reached.
    }
    const changed = worlds.getActive() !== id || !ready;
    worlds.setActive(id);
    ready = true;
    applyPresentation();
    if (changed) onChange?.(id);
    return changed;
  }

  return {
    /** Load all packs, then adopt the server's world. Resolves with the list of load errors. */
    async boot() {
      const errors = await loadWorldPacks((u) => fetch(u, { credentials: 'same-origin' }), worlds);
      errors.push(...(await loadCampaigns((u) => fetch(u, { credentials: 'same-origin' }), worlds)));
      await sync();
      return errors;
    },
    sync,
    async select(id) {
      const view = await apiFetch('/v1/world', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ world: id }),
      });
      worlds.setActive(view?.world ?? id);
      applyPresentation();
      onChange?.(worlds.getActive());
      return worlds.getActive();
    },
    ids: () => worlds.ids(),
  };
}
