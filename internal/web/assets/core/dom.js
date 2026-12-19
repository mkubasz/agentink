/**
 * Modern zero-build DOM, View Transitions, and Web Platform primitives.
 * Strictly CSP-safe: pure DOM nodes only, zero raw HTML string injection.
 * @module core/dom
 */

/**
 * Append nested children (Node, string, number, iterable, null/boolean) into target.
 * @param {Node} target
 * @param {unknown} child
 */
function appendChildValue(target, child) {
  if (child === null || child === undefined || typeof child === 'boolean') {
    return;
  }
  if (Array.isArray(child)) {
    for (const item of child) {
      appendChildValue(target, item);
    }
    return;
  }
  if (typeof child === 'object' && typeof /** @type {Node} */ (child).nodeType === 'number') {
    target.appendChild(/** @type {Node} */ (child));
    return;
  }
  target.appendChild(target.ownerDocument.createTextNode(String(child)));
}

/**
 * Pure-DOM hyperscript builder with AbortSignal-scoped event listeners.
 *
 * Example:
 *   const ac = new AbortController();
 *   h('button', { className: 'btn', signal: ac.signal, onClick: save }, 'Save');
 *
 * @template {keyof HTMLElementTagNameMap} K
 * @param {K} tag
 * @param {Record<string, any> | null} [props]
 * @param {...unknown} children
 * @returns {HTMLElementTagNameMap[K]}
 */
export function h(tag, props = null, ...children) {
  const el = document.createElement(tag);
  if (props) {
    const sharedSignal = props.signal;
    for (const [key, value] of Object.entries(props)) {
      if (value === undefined || value === null || key === 'signal') {
        continue;
      }
      if (key === 'ref' && typeof value === 'function') {
        value(el);
        continue;
      }
      if (key === 'className' || key === 'class') {
        el.className = Array.isArray(value) ? value.filter(Boolean).join(' ') : String(value);
        continue;
      }
      if (key === 'dataset' && typeof value === 'object') {
        for (const [dk, dv] of Object.entries(value)) {
          if (dv !== undefined && dv !== null) {
            el.dataset[dk] = String(dv);
          }
        }
        continue;
      }
      if (key === 'style' && typeof value === 'object') {
        for (const [sk, sv] of Object.entries(value)) {
          if (sv === undefined || sv === null) continue;
          if (sk.startsWith('--')) {
            el.style.setProperty(sk, String(sv));
          } else {
            el.style[sk] = String(sv);
          }
        }
        continue;
      }
      if (key.startsWith('on') && typeof value === 'function') {
        const eventName = key.slice(2).toLowerCase();
        const opts = sharedSignal ? { signal: sharedSignal } : undefined;
        el.addEventListener(eventName, value, opts);
        continue;
      }
      if (typeof value === 'boolean') {
        if (value) {
          el.setAttribute(key, '');
        }
        if (key in el) {
          el[key] = value;
        }
        continue;
      }
      if (key === 'value' && 'value' in el) {
        el.value = String(value);
        continue;
      }
      el.setAttribute(key, String(value));
    }
  }
  for (const child of children) {
    appendChildValue(el, child);
  }
  return el;
}

/**
 * Safely replace children of a DOM element while flattening nested arrays and
 * dropping null, undefined, and boolean placeholders (native replaceChildren
 * coerces null into a literal "null" text node).
 * @param {Element | null | undefined} node
 * @param {...unknown} children
 */
export function setChildren(node, ...children) {
  if (!node) return;
  const flat = [];
  const collect = (item) => {
    if (item === null || item === undefined || typeof item === 'boolean') return;
    if (Array.isArray(item)) {
      for (const sub of item) collect(sub);
      return;
    }
    flat.push(item);
  };
  for (const child of children) collect(child);
  node.replaceChildren(...flat);
}

/**
 * Create a DocumentFragment populated with pure-DOM children.
 * @param {...unknown} children
 * @returns {DocumentFragment}
 */
export function fragment(...children) {
  const frag = document.createDocumentFragment();
  for (const child of children) {
    appendChildValue(frag, child);
  }
  return frag;
}

/**
 * Move an existing DOM node without losing state (focus, iframe, popover, animation)
 * using Element.prototype.moveBefore when available, falling back to insertBefore.
 * @param {Element} parent
 * @param {Node} node
 * @param {Node | null} [referenceNode]
 */
export function moveNode(parent, node, referenceNode = null) {
  if (typeof parent.moveBefore === 'function') {
    parent.moveBefore(node, referenceNode);
    return;
  }
  parent.insertBefore(node, referenceNode);
}

/**
 * Programmatically focus a newly revealed heading or view container for
 * keyboard and screen-reader users after a SPA view transition.
 * @param {HTMLElement | null | undefined} target
 */
function routeFocus(target) {
  if (!target || typeof target.focus !== 'function') {
    return;
  }
  if (!target.hasAttribute('tabindex') && target.tabIndex < 0) {
    target.setAttribute('tabindex', '-1');
  }
  target.focus({ preventScroll: true });
}

/**
 * Wrap a SPA view/state update in the View Transitions API with automatic
 * reduced-motion respect, progressive fallback, and mandatory focus routing.
 * @param {() => void | Promise<void>} updateDOM
 * @param {{ focusTarget?: HTMLElement | null, skipAnimation?: boolean }} [options]
 * @returns {Promise<void>}
 */
export async function transitionView(updateDOM, options = {}) {
  const { focusTarget = null, skipAnimation = false } = options;
  const reducedMotion = typeof window !== 'undefined'
    && typeof window.matchMedia === 'function'
    && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  // WebKitGTK can leave snapshot layers blank after navigation or a resize.
  if (skipAnimation || reducedMotion || typeof document === 'undefined' ||
      document.documentElement?.dataset?.shell || typeof document.startViewTransition !== 'function') {
    await updateDOM();
    routeFocus(focusTarget);
    return;
  }

  const transition = document.startViewTransition(() => updateDOM());
  if (transition.ready && typeof transition.ready.catch === 'function') {
    transition.ready.catch(() => {});
  }
  if (transition.updateCallbackDone && typeof transition.updateCallbackDone.catch === 'function') {
    transition.updateCallbackDone.catch(() => {});
  }
  try {
    await transition.finished;
  } catch {
    // Aborted/skipped transitions still complete DOM updates safely.
  } finally {
    routeFocus(focusTarget);
  }
}

/**
 * Feature-detect native Invoker Commands API (commandfor / command).
 * @returns {boolean}
 */
export function supportsInvokerCommands() {
  return typeof HTMLButtonElement !== 'undefined'
    && 'commandForElement' in HTMLButtonElement.prototype;
}
