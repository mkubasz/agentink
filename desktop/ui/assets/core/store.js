/**
 * Zero-dependency reactive signals & store built on native EventTarget,
 * AbortSignal cleanup, Object.groupBy, and Promise.withResolvers.
 * @module core/store
 */

/**
 * Create a fine-grained reactive signal backed by EventTarget.
 * Pass `{ signal: abortController.signal }` to `subscribe` for automatic teardown.
 *
 * @template T
 * @param {T} initialValue
 */
export function createSignal(initialValue) {
  const target = new EventTarget();
  let current = initialValue;

  return {
    /** @returns {T} */
    get() {
      return current;
    },

    /**
     * @param {T | ((prev: T) => T)} next
     * @returns {boolean} true if the value changed
     */
    set(next) {
      const value = typeof next === 'function' ? /** @type {(prev: T) => T} */ (next)(current) : next;
      if (Object.is(current, value)) {
        return false;
      }
      const prev = current;
      current = value;
      target.dispatchEvent(new CustomEvent('change', { detail: { value, prev } }));
      return true;
    },

    /**
     * @param {(value: T, prev: T | undefined) => void} listener
     * @param {{ signal?: AbortSignal, immediate?: boolean }} [options]
     * @returns {() => void}
     */
    subscribe(listener, options = {}) {
      const { signal, immediate = false } = options;
      if (signal?.aborted) {
        return () => {};
      }
      /** @param {Event} event */
      const handler = (event) => {
        const { value, prev } = /** @type {CustomEvent<{ value: T, prev: T }>} */ (event).detail;
        listener(value, prev);
      };
      target.addEventListener('change', handler, signal ? { signal } : undefined);
      if (immediate) {
        listener(current, undefined);
      }
      return () => target.removeEventListener('change', handler);
    },
  };
}

/**
 * Create a structured application store with shallow patching, slice selectors,
 * and AbortSignal-scoped subscriptions.
 *
 * @template {Record<string, any>} S
 * @param {S} initialState
 */
export function createStore(initialState) {
  const root = createSignal({ ...initialState });

  return {
    /** @returns {S} */
    get() {
      return root.get();
    },

    /**
     * Shallow-merge a partial patch (or updater returning a partial patch).
     * @param {Partial<S> | ((prev: S) => Partial<S>)} patch
     * @returns {boolean}
     */
    patch(patch) {
      const prev = root.get();
      const delta = typeof patch === 'function' ? patch(prev) : patch;
      if (!delta || typeof delta !== 'object') {
        return false;
      }
      let changed = false;
      for (const [k, v] of Object.entries(delta)) {
        if (!Object.is(prev[k], v)) {
          changed = true;
          break;
        }
      }
      if (!changed) {
        return false;
      }
      return root.set(/** @type {S} */ ({ ...prev, ...delta }));
    },

    /**
     * Subscribe to a derived slice; fires only when `selector(state)` changes by Object.is.
     * @template V
     * @param {(state: S) => V} selector
     * @param {(value: V, prev: V | undefined) => void} listener
     * @param {{ signal?: AbortSignal, immediate?: boolean }} [options]
     * @returns {() => void}
     */
    select(selector, listener, options = {}) {
      const { signal, immediate = false } = options;
      let last = selector(root.get());
      if (immediate && !signal?.aborted) {
        listener(last, undefined);
      }
      return root.subscribe((nextState) => {
        const nextVal = selector(nextState);
        if (Object.is(last, nextVal)) {
          return;
        }
        const prevVal = last;
        last = nextVal;
        listener(nextVal, prevVal);
      }, { signal });
    },

    subscribe: root.subscribe,
  };
}

/**
 * Group an iterable by key using native ES2024 Object.groupBy with fallback.
 * @template T
 * @param {Iterable<T>} items
 * @param {(item: T, index: number) => string} keyFn
 * @returns {Record<string, T[]>}
 */
export function groupBy(items, keyFn) {
  if (typeof Object.groupBy === 'function') {
    return /** @type {Record<string, T[]>} */ (Object.groupBy(items, keyFn));
  }
  /** @type {Record<string, T[]>} */
  const out = Object.create(null);
  let i = 0;
  for (const item of items) {
    const key = String(keyFn(item, i++));
    if (!out[key]) {
      out[key] = [];
    }
    out[key].push(item);
  }
  return out;
}

/**
 * ES2024 Promise.withResolvers wrapper with safe fallback.
 * @template T
 * @returns {{ promise: Promise<T>, resolve: (value: T | PromiseLike<T>) => void, reject: (reason?: unknown) => void }}
 */
export function deferred() {
  if (typeof Promise.withResolvers === 'function') {
    return Promise.withResolvers();
  }
  /** @type {(value: T | PromiseLike<T>) => void} */
  let resolve;
  /** @type {(reason?: unknown) => void} */
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve: resolve, reject: reject };
}
