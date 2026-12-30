/**
 * Pure dirty-view scheduler for lazy per-view rendering.
 * Keeps zero DOM globals so it runs identically in browser and Node tests.
 * @module core/view-scheduler
 */

/**
 * Create a dirty-view scheduler tracking which views need re-rendering.
 * @param {string[]} [views]
 * @param {Record<string, () => void>} [renderers]
 */
export function createViewScheduler(views = [], renderers = {}) {
  const known = new Set(Array.isArray(views) ? views : []);
  const dirty = new Set();

  function markDirty(...names) {
    for (const name of names) {
      if (known.has(name)) {
        dirty.add(name);
      }
    }
  }

  function markAllDirty() {
    for (const name of known) {
      dirty.add(name);
    }
  }

  function isDirty(name) {
    return dirty.has(name);
  }

  function renderIfDirty(name) {
    if (!dirty.has(name)) return false;
    dirty.delete(name);
    const fn = renderers[name];
    if (typeof fn === 'function') {
      fn();
      return true;
    }
    return false;
  }

  function renderActive(name) {
    dirty.delete(name);
    const fn = renderers[name];
    if (typeof fn === 'function') {
      fn();
      return true;
    }
    return false;
  }

  return {
    markDirty,
    markAllDirty,
    renderIfDirty,
    renderActive,
    isDirty,
  };
}
