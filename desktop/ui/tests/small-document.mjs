/* As much of a document as the panel's controllers need to draw into in node --test. */

export function node(tag = 'div') {
  const classes = new Set();
  return {
    nodeType: 1,
    tagName: tag.toUpperCase(),
    attributes: {},
    children: [],
    dataset: {},
    listeners: {},
    style: {},
    value: '',
    hidden: false,
    disabled: false,
    classList: {
      add: (...c) => c.forEach((x) => classes.add(x)),
      remove: (...c) => c.forEach((x) => classes.delete(x)),
      contains: (c) => classes.has(c),
      toggle: (c, on = !classes.has(c)) => (on ? classes.add(c) : classes.delete(c)),
    },
    get childNodes() { return this.children; },
    get ownerDocument() { return globalThis.document; },
    get textContent() { return this.children.map((c) => c.textContent).join(''); },
    set textContent(text) { this.children = text ? [{ nodeType: 3, textContent: String(text) }] : []; },
    setAttribute(k, v) { this.attributes[k] = String(v); },
    getAttribute(k) { return this.attributes[k] ?? null; },
    removeAttribute(k) { delete this.attributes[k]; },
    appendChild(n) { this.children.push(n); return n; },
    append(...nodes) {
      for (const n of nodes) if (n !== null && n !== undefined && n !== false) this.children.push(n?.nodeType ? n : { nodeType: 3, textContent: String(n) });
    },
    replaceChildren(...nodes) { this.children = []; this.append(...nodes); },
    addEventListener(type, fn) { this.listeners[type] = fn; },
    querySelector: () => null,
    querySelectorAll: () => [],
    contains: () => false,
    setCustomValidity() {},
    showModal() { this.open = true; },
    close() { this.open = false; },
    focus() { globalThis.document.activeElement = this; },
    scrollIntoView() {},
  };
}

export function el(tag, attrs = {}, ...children) {
  const n = node(tag);
  for (const [k, v] of Object.entries(attrs ?? {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'dataset') Object.assign(n.dataset, v);
    else if (k === 'disabled') n.disabled = true;
    else if (k.startsWith('on')) n.addEventListener(k.slice(2).toLowerCase(), v);
    else n.setAttribute(k, v);
  }
  n.append(...children.flat());
  return n;
}

export const all = (root, ok, out = []) => {
  for (const c of root?.children ?? []) {
    if (c.nodeType !== 1) continue;
    if (ok(c)) out.push(c);
    all(c, ok, out);
  }
  return out;
};
export const button = (root, text) => all(root, (n) => n.tagName === 'BUTTON' && n.textContent === text)[0];

export function installDocument(t, lang) {
  const byId = new Map();
  const before = globalThis.document;
  globalThis.document = {
    documentElement: { lang },
    activeElement: null,
    createElement: node,
    createElementNS: (_ns, tag) => node(tag),
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
    getElementById: (id) => byId.get(id) ?? byId.set(id, node()).get(id),
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
  };
  t.after(() => { globalThis.document = before; });
  return (id) => globalThis.document.getElementById(id);
}
