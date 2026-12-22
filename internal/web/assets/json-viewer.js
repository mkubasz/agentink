/* Fast, lazy JSON tree viewer inspired by fastjsonviewer.com for AgentInk
   timeline Input / Result / Error payloads. DOM-node only, strict CSP safe,
   with instant key/value search, expand/collapse, JSONPath copy, Tree/Raw
   toggle, and "Open in CodeMirror" handoff. */

import { unpackJSON } from '/assets/core/plain-text.js';
import { copyWithFeedback } from '/assets/markdown.js';

const CHUNK_SIZE = 100;
const INLINE_STR_PREVIEW = 160;
const MAX_EXPAND_ALL_NODES = 800;

export function tryParseJSON(raw) {
  const s = String(raw ?? '').trim();
  if (!s) return null;
  const first = s[0];
  if (first !== '{' && first !== '[') return null;
  try {
    const value = unpackJSON(s);
    if (value === null || typeof value !== 'object') return null;
    return value;
  } catch {
    return null;
  }
}

export function summarizeJSON(value) {
  if (Array.isArray(value)) {
    return `[${value.length} ${value.length === 1 ? 'item' : 'items'}]`;
  }
  if (value && typeof value === 'object') {
    const keys = Object.keys(value);
    const preview = keys.slice(0, 3).join(', ');
    return `{${keys.length} ${keys.length === 1 ? 'key' : 'keys'}${preview ? `: ${preview}${keys.length > 3 ? ', …' : ''}` : ''}}`;
  }
  return '';
}

function formatJSONPath(parentPath, key, isArray) {
  if (isArray) return `${parentPath}[${key}]`;
  if (/^[A-Za-z_$][A-Za-z0-9_$]*$/.test(key)) return `${parentPath}.${key}`;
  return `${parentPath}[${JSON.stringify(key)}]`;
}

function collectMatches(value, query, path = '$', matches = new Set(), ancestorPaths = new Set(), budget = { count: 0 }) {
  if (!query || budget.count > 5000) return { matches, ancestorPaths };
  budget.count += 1;

  if (value === null || typeof value !== 'object') {
    const str = String(value).toLowerCase();
    if (str.includes(query)) {
      matches.add(path);
      return { matched: true, matches, ancestorPaths };
    }
    return { matched: false, matches, ancestorPaths };
  }

  let anyChild = false;
  if (Array.isArray(value)) {
    for (let i = 0; i < value.length; i += 1) {
      const childPath = formatJSONPath(path, i, true);
      const res = collectMatches(value[i], query, childPath, matches, ancestorPaths, budget);
      if (res.matched) anyChild = true;
    }
  } else {
    for (const key of Object.keys(value)) {
      const childPath = formatJSONPath(path, key, false);
      const keyHit = key.toLowerCase().includes(query);
      if (keyHit) {
        matches.add(childPath);
        anyChild = true;
      }
      const res = collectMatches(value[key], query, childPath, matches, ancestorPaths, budget);
      if (res.matched) anyChild = true;
    }
  }

  if (anyChild) ancestorPaths.add(path);
  return { matched: anyChild, matches, ancestorPaths };
}

export function createJsonViewer({ el, rawText, parsedValue, title = 'JSON', onOpenCode }) {
  const parsed = parsedValue !== undefined ? parsedValue : tryParseJSON(rawText);
  if (parsed === null) return null;

  const state = {
    mode: 'tree', // 'tree' | 'raw'
    query: '',
    expandDepth: 1,
    prettyText: '',
  };

  function getPrettyText() {
    if (!state.prettyText) {
      try {
        state.prettyText = JSON.stringify(parsed, null, 2);
      } catch {
        state.prettyText = String(rawText ?? '');
      }
    }
    return state.prettyText;
  }

  const root = el('div', { class: 'jv-root' });
  const liveStatus = el('span', { class: 'sr-only', role: 'status', 'aria-live': 'polite' });
  const matchBadge = el('span', { class: 'mono-meta jv-match-badge', hidden: true });
  const bodyHost = el('div', { class: 'jv-body', role: 'region', 'aria-label': `${title} JSON viewer`, tabindex: '0' });

  const searchInput = el('input', {
    type: 'search',
    class: 'jv-search-input',
    placeholder: 'Filter keys / values…',
    'aria-label': `Filter ${title} JSON`,
  });

  const treeBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs jv-mode-btn',
      'aria-pressed': 'true',
      onClick: () => {
        state.mode = 'tree';
        syncToolbar();
        renderBody();
      },
    },
    'Tree',
  );

  const rawBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs jv-mode-btn',
      'aria-pressed': 'false',
      onClick: () => {
        state.mode = 'raw';
        syncToolbar();
        renderBody();
      },
    },
    'Raw',
  );

  const expandBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs',
      onClick: () => {
        state.expandDepth = 6;
        state.mode = 'tree';
        syncToolbar();
        renderBody();
      },
    },
    'Expand',
  );

  const collapseBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs',
      onClick: () => {
        state.expandDepth = 0;
        state.mode = 'tree';
        syncToolbar();
        renderBody();
      },
    },
    'Collapse',
  );

  const copyBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs',
      'aria-label': `Copy formatted ${title} JSON`,
      onClick: (e) => copyWithFeedback(e.currentTarget, getPrettyText, liveStatus),
    },
    'Copy',
  );

  const openEditorBtn =
    typeof onOpenCode === 'function'
      ? el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-label': `Open ${title} JSON in CodeMirror`,
            onClick: () =>
              onOpenCode({
                title: `${title} (JSON)`,
                language: 'json',
                content: getPrettyText(),
              }),
          },
          'CodeMirror',
        )
      : null;

  const toolbar = el(
    'div',
    { class: 'jv-toolbar', role: 'toolbar', focusgroup: 'toolbar wrap', 'aria-label': `${title} JSON controls` },
    el('div', { class: 'jv-search-wrap' }, searchInput, matchBadge),
    el(
      'div',
      { class: 'jv-toolbar-group', role: 'group', 'aria-label': 'View mode' },
      treeBtn,
      rawBtn,
    ),
    el(
      'div',
      { class: 'jv-toolbar-group', role: 'group', 'aria-label': 'Tree actions' },
      expandBtn,
      collapseBtn,
      copyBtn,
      openEditorBtn,
    ),
  );

  let searchTimer = 0;
  searchInput.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = window.setTimeout(() => {
      state.query = searchInput.value.trim().toLowerCase();
      if (state.mode !== 'tree') {
        state.mode = 'tree';
        syncToolbar();
      }
      renderBody();
    }, 90);
  });

  function syncToolbar() {
    treeBtn.setAttribute('aria-pressed', String(state.mode === 'tree'));
    rawBtn.setAttribute('aria-pressed', String(state.mode === 'raw'));
    expandBtn.hidden = state.mode !== 'tree';
    collapseBtn.hidden = state.mode !== 'tree';
  }

  function makeNodeActions(path, value) {
    const valText = () => (typeof value === 'string' ? value : JSON.stringify(value, null, 2));
    return el(
      'span',
      { class: 'jv-node-actions' },
      el(
        'button',
        {
          type: 'button',
          class: 'jv-mini-btn',
          title: `Copy path ${path}`,
          'aria-label': `Copy JSONPath ${path}`,
          onClick: (e) => {
            e.stopPropagation();
            copyWithFeedback(e.currentTarget, path, liveStatus);
          },
        },
        'Path',
      ),
      el(
        'button',
        {
          type: 'button',
          class: 'jv-mini-btn',
          title: 'Copy value',
          'aria-label': `Copy value at ${path}`,
          onClick: (e) => {
            e.stopPropagation();
            copyWithFeedback(e.currentTarget, valText, liveStatus);
          },
        },
        'Copy',
      ),
      typeof value === 'string' && (value.includes('\n') || value.length > INLINE_STR_PREVIEW) && typeof onOpenCode === 'function'
        ? el(
            'button',
            {
              type: 'button',
              class: 'jv-mini-btn',
              title: 'Open long string in CodeMirror',
              'aria-label': `Open ${path} in CodeMirror`,
              onClick: (e) => {
                e.stopPropagation();
                onOpenCode({
                  title: `${title} · ${path}`,
                  language: tryParseJSON(value) ? 'json' : 'text',
                  content: value,
                });
              },
            },
            'View',
          )
        : null,
    );
  }

  function renderPrimitiveValue(val, isHit) {
    if (val === null) return el('span', { class: `jv-null${isHit ? ' is-hit' : ''}` }, 'null');
    switch (typeof val) {
      case 'boolean':
        return el('span', { class: `jv-bool${isHit ? ' is-hit' : ''}` }, String(val));
      case 'number':
        return el('span', { class: `jv-num${isHit ? ' is-hit' : ''}` }, String(val));
      case 'string': {
        const long = val.length > INLINE_STR_PREVIEW || val.includes('\n');
        if (!long) {
          return el('span', { class: `jv-str${isHit ? ' is-hit' : ''}` }, JSON.stringify(val));
        }
        let expanded = false;
        const textNode = el('span', { class: `jv-str is-long${isHit ? ' is-hit' : ''}` }, JSON.stringify(`${val.slice(0, INLINE_STR_PREVIEW)}…`));
        const toggleBtn = el(
          'button',
          {
            type: 'button',
            class: 'jv-inline-more',
            onClick: () => {
              expanded = !expanded;
              textNode.textContent = expanded ? val : JSON.stringify(`${val.slice(0, INLINE_STR_PREVIEW)}…`);
              textNode.classList.toggle('is-multiline', expanded);
              toggleBtn.textContent = expanded ? 'less' : `+${val.length - INLINE_STR_PREVIEW} chars`;
            },
          },
          `+${val.length - INLINE_STR_PREVIEW} chars`,
        );
        return el('span', { class: 'jv-str-wrap' }, textNode, toggleBtn);
      }
      default:
        return el('span', { class: 'jv-other' }, String(val));
    }
  }

  function renderNode(key, value, path, depth, filterInfo, budget) {
    budget.rendered += 1;
    const isHit = filterInfo ? filterInfo.matches.has(path) : false;
    const isAncestor = filterInfo ? filterInfo.ancestorPaths.has(path) : false;

    if (filterInfo && !isHit && !isAncestor) {
      return null;
    }

    const keyNode =
      key !== null
        ? el('span', { class: `jv-key${isHit ? ' is-hit' : ''}` }, typeof key === 'number' ? String(key) : JSON.stringify(key))
        : null;
    const sepNode = key !== null ? el('span', { class: 'jv-colon' }, ': ') : null;

    if (value === null || typeof value !== 'object') {
      return el(
        'div',
        { class: `jv-row is-leaf${isHit ? ' is-hit-row' : ''}` },
        keyNode,
        sepNode,
        renderPrimitiveValue(value, isHit),
        makeNodeActions(path, value),
      );
    }

    const isArr = Array.isArray(value);
    const entries = isArr ? value.map((v, idx) => [idx, v]) : Object.entries(value);
    const openBrace = isArr ? '[' : '{';
    const closeBrace = isArr ? ']' : '}';

    if (entries.length === 0) {
      return el(
        'div',
        { class: `jv-row is-leaf${isHit ? ' is-hit-row' : ''}` },
        keyNode,
        sepNode,
        el('span', { class: 'jv-brace' }, `${openBrace}${closeBrace}`),
        makeNodeActions(path, value),
      );
    }

    const shouldOpen =
      Boolean(filterInfo && isAncestor) ||
      (depth < state.expandDepth && entries.length <= 40 && budget.rendered < MAX_EXPAND_ALL_NODES);

    const childrenBox = el('div', { class: 'jv-children' });
    let loadedCount = 0;

    function renderChunk() {
      const target = Math.min(entries.length, loadedCount + CHUNK_SIZE);
      const frag = document.createDocumentFragment();
      for (let i = loadedCount; i < target; i += 1) {
        const [childKey, childVal] = entries[i];
        const childPath = formatJSONPath(path, childKey, isArr);
        const childNode = renderNode(childKey, childVal, childPath, depth + 1, filterInfo, budget);
        if (childNode) frag.append(childNode);
      }
      loadedCount = target;
      childrenBox.querySelector('.jv-load-more-row')?.remove();
      childrenBox.append(frag);
      if (loadedCount < entries.length) {
        const remain = entries.length - loadedCount;
        childrenBox.append(
          el(
            'div',
            { class: 'jv-load-more-row' },
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => renderChunk(),
              },
              `Show ${Math.min(remain, CHUNK_SIZE)} more (${remain} remaining)…`,
            ),
          ),
        );
      }
    }

    const details = el(
      'details',
      {
        class: `jv-branch${isHit ? ' is-hit-row' : ''}`,
        open: shouldOpen,
        onToggle: (e) => {
          if (e.currentTarget.open && loadedCount === 0) {
            renderChunk();
          }
        },
      },
      el(
        'summary',
        { class: 'jv-summary' },
        keyNode,
        sepNode,
        el('span', { class: 'jv-brace' }, openBrace),
        el('span', { class: 'jv-count mono-meta' }, `${entries.length} ${isArr ? (entries.length === 1 ? 'item' : 'items') : entries.length === 1 ? 'key' : 'keys'}`),
        el('span', { class: 'jv-brace jv-close-preview' }, closeBrace),
        makeNodeActions(path, value),
      ),
      childrenBox,
      el('div', { class: 'jv-close-line jv-brace' }, closeBrace),
    );

    if (shouldOpen) {
      renderChunk();
    }

    return details;
  }

  function renderBody() {
    if (state.mode === 'raw') {
      matchBadge.hidden = true;
      bodyHost.replaceChildren(
        el('pre', { class: 'timeline-pre jv-raw-pre' }, el('code', { class: 'language-json' }, getPrettyText())),
      );
      return;
    }

    let filterInfo = null;
    if (state.query) {
      const res = collectMatches(parsed, state.query);
      filterInfo = { matches: res.matches, ancestorPaths: res.ancestorPaths };
      const count = res.matches.size;
      matchBadge.textContent = count === 1 ? '1 match' : `${count} matches`;
      matchBadge.hidden = false;
      if (count === 0) {
        bodyHost.replaceChildren(el('div', { class: 'jv-empty mono-meta' }, `No keys or values match “${state.query}”.`));
        return;
      }
    } else {
      matchBadge.hidden = true;
    }

    const budget = { rendered: 0 };
    const tree = renderNode(null, parsed, '$', 0, filterInfo, budget);
    bodyHost.replaceChildren(tree || el('div', { class: 'jv-empty mono-meta' }, 'Empty JSON'));
  }

  syncToolbar();
  renderBody();

  root.append(toolbar, bodyHost, liveStatus);
  return root;
}
