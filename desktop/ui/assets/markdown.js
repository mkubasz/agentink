/* Shared DOM-node-only Markdown renderer for AgentInk (DESIGN.md).
   Supports nested ordered/unordered/task lists, GFM tables, blockquotes,
   fenced code blocks with Copy + Open in CodeMirror actions, clickable
   file:// links with #L10-L20 line ranges, and inline attachment chips/thumbs. */

const INLINE_MD_RE =
  /`([^`\n]+)`|\*\*([^*\n]+(?:\*(?!\*)[^*\n]*)*)\*\*|~~([^~\n]+)~~|\[([^\]\n]+)\]\(((?:https?:\/\/|file:\/\/)[^\s)]+)\)|(?<!\w)_([^_\n]+)_(?!\w)|\*([^*\n]+)\*/g;

const ATTACH_LINE_RE = /^\[Attached (image|file|path):\s*(.+?)\](?:\s*\(url:\s*(\/v1\/attachments\/[^\s)]+)\))?$/;
const ATTACH_PATH_RE = /\/attachments\/([0-9A-Za-z_-]{10,64})\/([^/\s\]]+)$/;

let lastCopyAnnouncement = '';
const copyTimers = new WeakMap();

export function copyWithFeedback(button, getText, liveEl) {
  const text = typeof getText === 'function' ? getText() : String(getText ?? '');
  if (!text) return;

  const announce = (ok) => {
    clearTimeout(copyTimers.get(button));
    button.removeAttribute('data-copied');
    button.removeAttribute('data-failed');
    let msg = ok ? 'Copied' : 'Copy failed';
    if (msg === lastCopyAnnouncement) msg += '\u00A0';
    lastCopyAnnouncement = msg;

    if (liveEl) liveEl.textContent = '';
    void button.offsetWidth;
    button.setAttribute(ok ? 'data-copied' : 'data-failed', '');
    const origLabel = button.dataset.origLabel || button.textContent;
    if (!button.dataset.origLabel) button.dataset.origLabel = origLabel;
    button.textContent = ok ? 'Copied' : 'Failed';
    if (liveEl) {
      requestAnimationFrame(() => {
        liveEl.textContent = msg;
      });
    }
    copyTimers.set(
      button,
      setTimeout(() => {
        button.removeAttribute('data-copied');
        button.removeAttribute('data-failed');
        button.textContent = button.dataset.origLabel || 'Copy';
        if (liveEl) liveEl.textContent = '';
      }, 1800),
    );
  };

  if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
    navigator.clipboard.writeText(text).then(
      () => announce(true),
      () => announce(false),
    );
  } else {
    announce(false);
  }
}

export function parseFileURI(uri) {
  const raw = String(uri ?? '');
  if (!raw.startsWith('file://')) return null;
  let rest = raw.slice('file://'.length);
  let startLine = 0;
  let endLine = 0;
  const hashIdx = rest.indexOf('#');
  if (hashIdx >= 0) {
    const frag = rest.slice(hashIdx + 1);
    rest = rest.slice(0, hashIdx);
    const m = frag.match(/^L(\d+)(?:-L?(\d+))?$/i);
    if (m) {
      startLine = Number.parseInt(m[1], 10) || 0;
      endLine = m[2] ? Number.parseInt(m[2], 10) || startLine : startLine;
    }
  }
  try {
    rest = decodeURIComponent(rest);
  } catch {
    // Keep undecoded path if percent-encoding is malformed.
  }
  return { path: rest, startLine, endLine };
}

function attachmentUrlFromPath(absPath) {
  const m = String(absPath ?? '').match(ATTACH_PATH_RE);
  if (!m) return '';
  return `/v1/attachments/${encodeURIComponent(m[1])}/${encodeURIComponent(m[2])}`;
}

function isImagePath(p) {
  return /\.(?:png|jpe?g|webp|gif)$/i.test(String(p ?? ''));
}

export function renderInlineMarkdown(el, text, opts = {}, depth = 0) {
  const input = String(text ?? '');
  if (depth > 4) return [document.createTextNode(input)];
  const nodes = [];
  let lastIndex = 0;

  for (const match of input.matchAll(INLINE_MD_RE)) {
    const idx = match.index ?? 0;
    if (idx > lastIndex) {
      nodes.push(document.createTextNode(input.slice(lastIndex, idx)));
    }

    if (match[1] !== undefined) {
      nodes.push(el('code', { class: 'md-code' }, match[1]));
    } else if (match[2] !== undefined) {
      nodes.push(el('strong', {}, ...renderInlineMarkdown(el, match[2], opts, depth + 1)));
    } else if (match[3] !== undefined) {
      nodes.push(el('del', {}, ...renderInlineMarkdown(el, match[3], opts, depth + 1)));
    } else if (match[4] !== undefined && match[5] !== undefined) {
      const href = match[5];
      if (href.startsWith('file://')) {
        const parsed = parseFileURI(href);
        const lineSuffix =
          parsed && parsed.startLine > 0
            ? parsed.endLine > parsed.startLine
              ? `L${parsed.startLine}–${parsed.endLine}`
              : `L${parsed.startLine}`
            : '';
        nodes.push(
          el(
            'button',
            {
              type: 'button',
              class: 'md-file-link',
              title: parsed ? `${parsed.path}${lineSuffix ? `:${lineSuffix}` : ''}` : href,
              onClick: () => {
                if (typeof opts.onOpenFile === 'function' && parsed) {
                  opts.onOpenFile({
                    path: parsed.path,
                    startLine: parsed.startLine,
                    endLine: parsed.endLine,
                    label: match[4],
                  });
                }
              },
            },
            el('span', { class: 'md-file-link-name' }, ...renderInlineMarkdown(el, match[4], opts, depth + 1)),
            lineSuffix ? el('span', { class: 'md-file-link-lines' }, lineSuffix) : null,
          ),
        );
      } else {
        nodes.push(
          el(
            'a',
            { class: 'md-link', href, target: '_blank', rel: 'noopener noreferrer' },
            ...renderInlineMarkdown(el, match[4], opts, depth + 1),
          ),
        );
      }
    } else if (match[6] !== undefined) {
      nodes.push(el('em', {}, ...renderInlineMarkdown(el, match[6], opts, depth + 1)));
    } else if (match[7] !== undefined) {
      nodes.push(el('em', {}, ...renderInlineMarkdown(el, match[7], opts, depth + 1)));
    }

    lastIndex = idx + match[0].length;
  }

  if (lastIndex < input.length) {
    nodes.push(document.createTextNode(input.slice(lastIndex)));
  }

  return nodes;
}

function parseMarkdownTableRow(line) {
  const trimmed = line.trim().replace(/^\|/, '').replace(/\|$/, '');
  return trimmed.split('|').map((cell) => cell.trim());
}

function isMarkdownTableSeparator(line) {
  const trimmed = line.trim();
  if (!trimmed.includes('|') || !trimmed.includes('-')) return false;
  const cells = parseMarkdownTableRow(trimmed);
  return cells.length > 0 && cells.every((c) => /^:?-{3,}:?$/.test(c));
}

function matchListLine(line) {
  const m = line.match(/^(\s*)(?:([-*+])|(\d+)\.)\s+(.*)$/);
  if (!m) return null;
  const indent = m[1].replaceAll('\t', '  ').length;
  return {
    indent,
    ordered: Boolean(m[3]),
    start: m[3] ? Number.parseInt(m[3], 10) : 1,
    content: m[4],
  };
}

function isBlockStarter(lines, i) {
  const line = lines[i];
  if (!line || !line.trim()) return true;
  if (line.trimStart().startsWith('```')) return true;
  if (/^\s*(?:---+|===+|\*\*\*+|___+)\s*$/.test(line)) return true;
  if (/^#{1,6}\s+/.test(line)) return true;
  if (line.includes('|') && i + 1 < lines.length && isMarkdownTableSeparator(lines[i + 1])) return true;
  if (/^\s*>\s?/.test(line)) return true;
  if (matchListLine(line)) return true;
  if (ATTACH_LINE_RE.test(line.trim())) return true;
  return false;
}

function renderListBlock(el, lines, startIdx, baseIndent, opts) {
  const first = matchListLine(lines[startIdx]);
  const tag = first.ordered ? 'ol' : 'ul';
  const items = [];
  let i = startIdx;

  while (i < lines.length) {
    if (!lines[i].trim()) {
      // Peek ahead: if next non-empty line continues this list at >= baseIndent, keep going.
      let peek = i + 1;
      while (peek < lines.length && !lines[peek].trim()) peek += 1;
      const nextList = peek < lines.length ? matchListLine(lines[peek]) : null;
      if (nextList && nextList.indent >= baseIndent) {
        i = peek;
        continue;
      }
      break;
    }

    const cur = matchListLine(lines[i]);
    if (!cur || cur.indent < baseIndent) break;
    if (cur.indent > baseIndent) {
      // Nested list belonging to the previous list item.
      const nested = renderListBlock(el, lines, i, cur.indent, opts);
      if (items.length > 0) {
        items[items.length - 1].append(nested.node);
      } else {
        items.push(el('li', {}, nested.node));
      }
      i = nested.nextIndex;
      continue;
    }

    if (cur.ordered !== first.ordered) break;

    const itemTextParts = [cur.content];
    i += 1;

    // Collect wrapped continuation lines belonging to this list item (indented further, not a sub-list).
    while (i < lines.length && lines[i].trim()) {
      const nextList = matchListLine(lines[i]);
      if (nextList) break;
      const leading = lines[i].match(/^(\s*)/)[1].replaceAll('\t', '  ').length;
      if (leading > baseIndent && !lines[i].trimStart().startsWith('```')) {
        itemTextParts.push(lines[i].trim());
        i += 1;
      } else {
        break;
      }
    }

    const fullItemText = itemTextParts.join(' ');
    const taskMatch = !first.ordered ? fullItemText.match(/^\[( |x|X)\]\s+(.*)$/) : null;
    let li;
    if (taskMatch) {
      const checked = taskMatch[1].toLowerCase() === 'x';
      li = el(
        'li',
        { class: `md-task-item ${checked ? 'is-done' : ''}` },
        el('span', { class: 'md-task-mark', 'aria-hidden': 'true' }, checked ? '✓' : '○'),
        el('span', {}, ...renderInlineMarkdown(el, taskMatch[2], opts)),
      );
    } else {
      li = el('li', {}, ...renderInlineMarkdown(el, fullItemText, opts));
    }

    // Immediately consume any nested list indented below this item.
    while (i < lines.length) {
      if (!lines[i].trim()) {
        let peek = i + 1;
        while (peek < lines.length && !lines[peek].trim()) peek += 1;
        const peekList = peek < lines.length ? matchListLine(lines[peek]) : null;
        if (peekList && peekList.indent > baseIndent) {
          i = peek;
          continue;
        }
        break;
      }
      const sub = matchListLine(lines[i]);
      if (sub && sub.indent > baseIndent) {
        const nested = renderListBlock(el, lines, i, sub.indent, opts);
        li.append(nested.node);
        i = nested.nextIndex;
        continue;
      }
      break;
    }

    items.push(li);
  }

  const listAttrs = { class: `md-list${first.ordered ? ' is-ordered' : ''}` };
  if (first.ordered && first.start !== 1) listAttrs.start = String(first.start);
  return { node: el(tag, listAttrs, ...items), nextIndex: i };
}

function renderAttachmentCard(el, kind, rawPath, explicitUrl, opts) {
  const pathText = rawPath.trim();
  const baseName = pathText.split('/').pop() || pathText;
  const url = explicitUrl || attachmentUrlFromPath(pathText);
  const showImage = (kind === 'image' || isImagePath(pathText)) && Boolean(url);

  if (showImage) {
    return el(
      'figure',
      { class: 'md-attach-figure' },
      el(
        'a',
        { href: url, target: '_blank', rel: 'noopener noreferrer', class: 'md-attach-img-link', title: `Open ${baseName}` },
        el('img', { src: url, alt: baseName, class: 'md-attach-img', loading: 'lazy' }),
      ),
      el('figcaption', { class: 'mono-meta md-attach-caption' }, baseName),
    );
  }

  return el(
    'div',
    { class: 'md-attach-chip-row' },
    kind === 'path' || !url
      ? el(
          'button',
          {
            type: 'button',
            class: 'md-attach-chip',
            title: pathText,
            onClick: () => {
              if (typeof opts.onOpenFile === 'function') {
                opts.onOpenFile({ path: pathText, label: baseName });
              }
            },
          },
          el('span', { class: 'pill pill-muted' }, kind),
          el('span', { class: 'md-attach-chip-name' }, baseName),
          el('span', { class: 'mono-meta md-attach-chip-path' }, pathText),
        )
      : el(
          'a',
          { class: 'md-attach-chip', href: url, download: baseName, title: pathText },
          el('span', { class: 'pill pill-muted' }, kind),
          el('span', { class: 'md-attach-chip-name' }, baseName),
        ),
  );
}

function renderCodeBlock(el, lang, codeText, opts) {
  const liveTip = el('span', { class: 'copy-tip', role: 'status' });
  const copyBtn = el(
    'button',
    {
      type: 'button',
      class: 'btn btn-quiet btn-xs md-code-action',
      'aria-label': lang ? `Copy ${lang} code` : 'Copy code',
      onClick: (e) => copyWithFeedback(e.currentTarget, codeText, liveTip),
    },
    'Copy',
  );

  const openEditorBtn =
    typeof opts.onOpenCode === 'function'
      ? el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs md-code-action',
            'aria-label': 'Open code in CodeMirror',
            onClick: () =>
              opts.onOpenCode({
                title: lang ? `Code block (${lang})` : 'Code block',
                language: lang || 'text',
                content: codeText,
              }),
          },
          'CodeMirror',
        )
      : null;

  return el(
    'div',
    { class: 'md-code-block' },
    el(
      'div',
      { class: 'md-code-head' },
      el('span', { class: 'mono-meta md-code-lang' }, lang || 'code'),
      el(
        'div',
        { class: 'md-code-actions' },
        openEditorBtn,
        el('span', { class: 'copy-wrap' }, copyBtn, liveTip),
      ),
    ),
    el(
      'pre',
      {
        class: 'md-pre',
        role: 'region',
        'aria-label': lang ? `Code block (${lang})` : 'Code block',
        tabindex: '0',
      },
      el('code', lang ? { class: `language-${lang}` } : {}, codeText),
    ),
  );
}

export function renderMarkdown(el, text, opts = {}) {
  const raw = String(text ?? '').replaceAll('\r\n', '\n').trim();
  if (!raw) return [];

  const lines = raw.split('\n');
  const blocks = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i += 1;
      continue;
    }

    const attMatch = line.trim().match(ATTACH_LINE_RE);
    if (attMatch) {
      blocks.push(renderAttachmentCard(el, attMatch[1], attMatch[2], attMatch[3] || '', opts));
      i += 1;
      continue;
    }

    if (line.trimStart().startsWith('```')) {
      const lang = line.trimStart().slice(3).trim().replace(/[^a-zA-Z0-9_+-]/g, '');
      const codeLines = [];
      i += 1;
      while (i < lines.length && !lines[i].trimStart().startsWith('```')) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length) i += 1;
      blocks.push(renderCodeBlock(el, lang, codeLines.join('\n'), opts));
      continue;
    }

    if (/^\s*(?:---+|===+|\*\*\*+|___+)\s*$/.test(line)) {
      blocks.push(el('hr', { class: 'md-hr' }));
      i += 1;
      continue;
    }

    const headingMatch = line.match(/^(#{1,6})\s+(.+)$/);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const tag = level <= 2 ? 'h3' : level === 3 ? 'h4' : 'h5';
      blocks.push(el(tag, { class: `md-h md-h${Math.min(level, 4)}` }, ...renderInlineMarkdown(el, headingMatch[2].trim(), opts)));
      i += 1;
      continue;
    }

    if (line.includes('|') && i + 1 < lines.length && isMarkdownTableSeparator(lines[i + 1])) {
      const headers = parseMarkdownTableRow(line);
      i += 2;
      const bodyRows = [];
      while (i < lines.length && lines[i].trim() && lines[i].includes('|')) {
        bodyRows.push(parseMarkdownTableRow(lines[i]));
        i += 1;
      }
      const thead = el(
        'thead',
        {},
        el('tr', {}, ...headers.map((h) => el('th', { scope: 'col' }, ...renderInlineMarkdown(el, h, opts)))),
      );
      const tbody = el(
        'tbody',
        {},
        ...bodyRows.map((row) =>
          el(
            'tr',
            {},
            ...headers.map((_, idx) => el('td', {}, ...renderInlineMarkdown(el, row[idx] ?? '', opts))),
          ),
        ),
      );
      blocks.push(el('div', { class: 'md-table-wrap', tabindex: '0' }, el('table', { class: 'md-table' }, thead, tbody)));
      continue;
    }

    if (/^\s*>\s?/.test(line)) {
      const quoteLines = [];
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        quoteLines.push(lines[i].replace(/^\s*>\s?/, ''));
        i += 1;
      }
      blocks.push(el('blockquote', { class: 'md-quote' }, ...renderMarkdown(el, quoteLines.join('\n'), opts)));
      continue;
    }

    const listMatch = matchListLine(line);
    if (listMatch) {
      const rendered = renderListBlock(el, lines, i, listMatch.indent, opts);
      blocks.push(rendered.node);
      i = rendered.nextIndex;
      continue;
    }

    const paraLines = [];
    while (i < lines.length && !isBlockStarter(lines, i)) {
      paraLines.push(lines[i].trim());
      i += 1;
    }
    if (paraLines.length > 0) {
      blocks.push(el('p', { class: 'md-p' }, ...renderInlineMarkdown(el, paraLines.join(' '), opts)));
    } else {
      i += 1;
    }
  }

  return blocks;
}
