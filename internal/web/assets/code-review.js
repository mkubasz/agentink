/* CodeMirror 6 code viewer, @codemirror/merge diff inspector, and inline
   line-comment review tool (inspired by aziis98.com/blog/codemirror-review-tool/).
   Mounts inside an open ShadowRoot so CodeMirror's style-mod uses
   CSSStyleSheet + adoptedStyleSheets (100% strict CSP `style-src 'self'` safe,
   zero inline <style> tags, DOM-node only).
   Comments on a mission's change go to its review in the hub (ADR 0034); those
   on any other code stay in this page until they are put into a chat. */

import { createBoardShelf, createCommentBoard, localComments, missionComments, sameVersions, watchReviews } from '/assets/app/mission-review.js';
import { line, nameOf, pieces, SPECIAL_CHARS } from '/assets/core/plain-text.js';
import { copyWithFeedback } from '/assets/markdown.js';

let cmModulePromise = null;

export function loadCM() {
  if (!cmModulePromise) {
    cmModulePromise = import('/assets/vendor/codemirror.min.js');
  }
  return cmModulePromise;
}

export function languageExtension(cm, lang) {
  switch (String(lang || '').toLowerCase()) {
    case 'go':
    case 'golang':
      return cm.go();
    case 'json':
    case 'jsonl':
      return cm.json();
    case 'md':
    case 'markdown':
      return cm.markdown();
    case 'js':
    case 'javascript':
    case 'mjs':
    case 'cjs':
      return cm.javascript();
    case 'ts':
    case 'typescript':
      return cm.javascript({ typescript: true });
    case 'jsx':
      return cm.javascript({ jsx: true });
    case 'tsx':
      return cm.javascript({ typescript: true, jsx: true });
    case 'py':
    case 'python':
      return cm.python();
    case 'css':
      return cm.css();
    case 'html':
    case 'htm':
      return cm.html();
    case 'yaml':
    case 'yml':
      return cm.yaml();
    default:
      return [];
  }
}

export function buildAgentInkTheme(cm) {
  const { tags } = cm;
  const highlight = cm.HighlightStyle.define([
    { tag: [tags.keyword, tags.controlKeyword, tags.operatorKeyword, tags.definitionKeyword], color: 'var(--agent)', fontWeight: '600' },
    { tag: [tags.string, tags.special(tags.string)], color: 'var(--primary)' },
    { tag: [tags.number, tags.bool, tags.null, tags.atom], color: 'var(--gold-deep)' },
    { tag: [tags.comment, tags.lineComment, tags.blockComment, tags.docComment], color: 'var(--muted-fg)', fontStyle: 'italic' },
    { tag: [tags.function(tags.variableName), tags.function(tags.propertyName)], color: 'var(--fg)', fontWeight: '700' },
    { tag: [tags.typeName, tags.className, tags.namespace], color: 'var(--destructive)' },
    { tag: [tags.propertyName, tags.attributeName], color: 'var(--primary)' },
    { tag: [tags.heading], color: 'var(--primary)', fontWeight: '700' },
    { tag: [tags.link, tags.url], color: 'var(--agent)', textDecoration: 'underline' },
    { tag: [tags.invalid], color: 'var(--destructive)', textDecoration: 'underline wavy' },
  ]);

  const theme = cm.EditorView.theme({
    '&': {
      height: '100%',
      backgroundColor: 'var(--card-rim)',
      color: 'var(--fg)',
      fontFamily: "'DejaVu Sans Mono', ui-monospace, Menlo, monospace",
      fontSize: '12.5px',
      lineHeight: '1.55',
    },
    '.cm-scroller': {
      overflow: 'auto',
      fontFamily: 'inherit',
    },
    '.cm-content': {
      padding: '10px 0',
      caretColor: 'var(--primary)',
    },
    '.cm-gutters': {
      backgroundColor: 'var(--bg)',
      color: 'var(--muted-fg)',
      borderRight: '1px solid var(--border)',
      userSelect: 'none',
    },
    '.cm-activeLineGutter': {
      backgroundColor: 'var(--card)',
      color: 'var(--fg)',
      fontWeight: '700',
    },
    '.cm-activeLine': {
      backgroundColor: 'color-mix(in srgb, var(--secondary) 16%, transparent)',
    },
    '.cm-selectionBackground, ::selection': {
      backgroundColor: 'color-mix(in srgb, var(--secondary) 45%, transparent) !important',
    },
    '.cm-target-line': {
      backgroundColor: 'color-mix(in srgb, var(--gold) 24%, transparent)',
      boxShadow: 'inset 3px 0 0 var(--gold-deep)',
    },
    '.cm-review-gutter': {
      width: '24px',
      textAlign: 'center',
    },
    '.cm-review-gutter-btn': {
      display: 'inline-flex',
      alignItems: 'center',
      justifyContent: 'center',
      width: '18px',
      height: '18px',
      margin: '1px 2px',
      padding: '0',
      borderRadius: '4px',
      border: '1px solid transparent',
      backgroundColor: 'transparent',
      color: 'var(--muted-fg)',
      fontFamily: 'inherit',
      fontSize: '12px',
      fontWeight: '700',
      lineHeight: '1',
      cursor: 'pointer',
      opacity: '0.35',
    },
    '.cm-review-gutter-btn:hover, .cm-review-gutter-btn:focus-visible, .cm-review-gutter-btn.has-comment': {
      opacity: '1',
      borderColor: 'var(--primary)',
      backgroundColor: 'var(--primary)',
      color: 'var(--primary-fg)',
    },
    // The library's own strip is white in the dark theme too.
    '& .cm-collapsedLines': {
      background: 'var(--card-rim)',
      color: 'var(--muted-fg)',
    },
    // The space around a comment is padding: an editor does not count margins, and
    // the line numbers would come loose from their lines.
    '.cm-review-spot': {
      padding: '4px 16px 8px 12px',
    },
    '.cm-review-widget': {
      padding: '8px 10px',
      borderRadius: '8px',
      border: '1px solid var(--border)',
      borderLeft: '3px solid var(--agent)',
      backgroundColor: 'var(--bg)',
      fontFamily: "'Nunito', system-ui, sans-serif",
      fontSize: '12.5px',
      lineHeight: '1.45',
      color: 'var(--fg)',
      whiteSpace: 'normal',
    },
    '.cm-review-widget-head': {
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'space-between',
      gap: '8px',
      marginBottom: '6px',
    },
    '.cm-review-widget-meta': {
      fontFamily: "'DejaVu Sans Mono', ui-monospace, Menlo, monospace",
      fontSize: '11px',
      color: 'var(--agent)',
      fontWeight: '700',
    },
    '.cm-review-widget-body, .cm-review-widget-quote': {
      margin: '0',
      whiteSpace: 'pre-wrap',
      overflowWrap: 'anywhere',
    },
    '.cm-review-widget-quote': {
      maxHeight: '6lh',
      overflow: 'auto',
      marginBottom: '6px',
      padding: '4px 8px',
      borderLeft: '2px solid var(--border)',
      color: 'var(--muted-fg)',
      fontFamily: "'DejaVu Sans Mono', ui-monospace, Menlo, monospace",
      fontSize: '11px',
    },
    '.cm-review-outdated': {
      padding: '0 6px',
      borderRadius: '999px',
      border: '1px solid var(--attention-border)',
      backgroundColor: 'var(--attention)',
      color: 'var(--fg)',
      fontSize: '11px',
      fontWeight: '700',
    },
    '.cm-review-widget-error': {
      margin: '4px 0 0',
      color: 'var(--destructive)',
    },
    '.cm-review-widget-error:empty': {
      display: 'none',
    },
    '.cm-review-widget-input': {
      display: 'block',
      width: '100%',
      boxSizing: 'border-box',
      marginTop: '6px',
      fieldSizing: 'content',
      height: 'auto',
      minBlockSize: '3lh',
      maxBlockSize: '10lh',
      padding: '6px 8px',
      borderRadius: '6px',
      border: '1px solid var(--input)',
      backgroundColor: 'var(--card-rim)',
      color: 'var(--fg)',
      fontFamily: "'Nunito', system-ui, sans-serif",
      fontSize: '12.5px',
      resize: 'vertical',
    },
    '.cm-review-widget-actions': {
      display: 'flex',
      justifyContent: 'flex-end',
      gap: '6px',
      marginTop: '6px',
    },
    '.cm-review-widget-head .cm-review-widget-actions': {
      marginTop: '0',
      marginLeft: 'auto',
    },
    '.cm-review-btn': {
      padding: '3px 9px',
      borderRadius: '6px',
      border: '1px solid var(--border)',
      backgroundColor: 'var(--card)',
      color: 'var(--fg)',
      fontFamily: "'Nunito', system-ui, sans-serif",
      fontSize: '11.5px',
      fontWeight: '700',
      cursor: 'pointer',
    },
    '.cm-review-btn.is-primary': {
      backgroundColor: 'var(--primary)',
      borderColor: 'var(--primary)',
      color: 'var(--primary-fg)',
    },
    '.cm-review-btn.is-danger': {
      color: 'var(--destructive)',
      borderColor: 'var(--attention-border)',
    },
    '.cm-panels': {
      backgroundColor: 'var(--card)',
      color: 'var(--fg)',
      borderBottom: '1px solid var(--border)',
    },
    '.cm-search': {
      padding: '6px 10px',
      fontFamily: "'Nunito', system-ui, sans-serif",
      fontSize: '12px',
    },
    '.cm-textfield': {
      backgroundColor: 'var(--card-rim)',
      color: 'var(--fg)',
      border: '1px solid var(--input)',
      borderRadius: '5px',
      padding: '2px 6px',
    },
    '.cm-button': {
      backgroundImage: 'none',
      backgroundColor: 'var(--bg)',
      color: 'var(--fg)',
      border: '1px solid var(--border)',
      borderRadius: '5px',
      padding: '2px 8px',
      cursor: 'pointer',
    },
    '.cm-specialChar': {
      color: 'var(--destructive)',
    },
    '.cm-changedLine': {
      backgroundColor: 'color-mix(in srgb, var(--secondary) 24%, transparent)',
    },
    '.cm-deletedChunk': {
      backgroundColor: 'color-mix(in srgb, var(--destructive) 12%, transparent)',
      borderLeft: '3px solid var(--destructive)',
    },
    '.cm-changedText': {
      backgroundColor: 'color-mix(in srgb, var(--secondary) 48%, transparent)',
    },
    '.cm-deletedText': {
      backgroundColor: 'color-mix(in srgb, var(--destructive) 26%, transparent)',
      textDecoration: 'line-through',
    },
    '.cm-mergeView': {
      height: '100%',
    },
    '.cm-mergeViewEditors': {
      display: 'flex',
      height: '100%',
      alignItems: 'stretch',
    },
    '.cm-mergeViewEditor': {
      flex: '1 1 50%',
      minWidth: '0',
      overflow: 'auto',
      borderRight: '1px solid var(--border)',
    },
  });

  return [theme, cm.syntaxHighlighting(highlight)];
}

function drawHidden(mark, code) {
  const span = document.createElement('span');
  span.className = 'cm-specialChar';
  span.textContent = mark;
  span.title = `U+${code.toString(16).toUpperCase().padStart(4, '0')}, a character that does not show`;
  return span;
}

const textNodes = (node) => (node.nodeType === 3 ? [node] : [...node.childNodes].flatMap(textNodes));

/** Names the hidden characters in the deleted lines that are not in `seen` yet. */
export function nameHiddenInDeleted(root, seen, draw = drawHidden) {
  for (const deleted of root.querySelectorAll('.cm-deletedLine')) {
    if (seen.has(deleted)) continue;
    seen.add(deleted);
    const nodes = textNodes(deleted);
    pieces(nodes.map((n) => n.data)).forEach((parts, i) => {
      if (parts.some((p) => p.mark)) nodes[i].replaceWith(...parts.map((p) => (p.mark ? draw(p.mark, p.code) : p.text)));
    });
  }
}

/** Code with every character in sight: what turns the text around, or has no
    shape, is named in its place, also in the deleted lines of a single column,
    which the merge view draws by itself. */
export function specialChars(cm) {
  return [
    cm.highlightSpecialChars({ specialChars: SPECIAL_CHARS, render: (code) => drawHidden(nameOf(code), code) }),
    cm.ViewPlugin.define((view) => {
      const seen = new WeakSet();
      const task = { key: seen, read: () => null, write: () => nameHiddenInDeleted(view.contentDOM, seen) };
      const look = () => view.requestMeasure(task);
      look();
      view.dom.addEventListener('click', look); // "$ more lines" draws the rest
      return { update: look, destroy: () => view.dom.removeEventListener('click', look) };
    }),
  ];
}

/** The first line in sight, to come back to when the editor is built again. */
export function topLine(view, mergeView = null) {
  if (!view) return 0;
  const { scrollTop } = mergeView ? mergeView.dom : view.scrollDOM;
  return view.state.doc.lineAt(view.lineBlockAtHeight(scrollTop).from).number;
}

/** Marks the lines that a link like file.go#L3-L9 names. */
export function targetLines(cm, start, end = start) {
  const mark = cm.Decoration.line({ class: 'cm-target-line' });
  return cm.StateField.define({
    create({ doc }) {
      const lines = [];
      for (let n = start; n > 0 && n <= Math.min(doc.lines, Math.max(start, end)); n += 1) lines.push(mark.range(doc.line(n).from));
      return cm.Decoration.set(lines);
    },
    update: (marks, tr) => marks.map(tr.changes),
    provide: (field) => cm.EditorView.decorations.from(field),
  });
}

export function formatReviewCommentsMarkdown(comments) {
  if (!comments.length) return '';
  const byFile = new Map();
  for (const c of comments) {
    const key = c.relPath || c.path || c.title || 'snippet';
    if (!byFile.has(key)) byFile.set(key, []);
    byFile.get(key).push(c);
  }
  const lines = ['Code review comments:'];
  for (const [file, list] of byFile.entries()) {
    list.sort((a, b) => a.startLine - b.startLine);
    lines.push('');
    lines.push(`### ${file}`);
    for (const c of list) {
      const range = c.endLine > c.startLine ? `L${c.startLine}-L${c.endLine}` : `L${c.startLine}`;
      lines.push(`- **${file}:${range}**: ${c.text.trim()}`);
    }
  }
  return lines.join('\n');
}

export function createCodeReviewModal({ el, showBanner, onInsertReview }) {
  const dialog = document.getElementById('code-review-dialog');
  const titleEl = document.getElementById('cr-dialog-title');
  const metaEl = document.getElementById('cr-dialog-meta');
  const mountHost = document.getElementById('cr-editor-host');
  const modeGroup = document.getElementById('cr-mode-group');
  const modeFileBtn = document.getElementById('cr-mode-file');
  const modeUnifiedBtn = document.getElementById('cr-mode-unified');
  const modeSplitBtn = document.getElementById('cr-mode-split');
  const diffNavGroup = document.getElementById('cr-diff-nav');
  const prevChunkBtn = document.getElementById('cr-prev-chunk');
  const nextChunkBtn = document.getElementById('cr-next-chunk');
  const searchBtn = document.getElementById('cr-search-btn');
  const saveFileBtn = document.getElementById('cr-save-file-btn');
  const copyFileBtn = document.getElementById('cr-copy-file-btn');
  const addSelectionCommentBtn = document.getElementById('cr-comment-sel-btn');
  const reviewBar = document.getElementById('cr-review-bar');
  const reviewCountEl = document.getElementById('cr-review-count');
  const copyReviewBtn = document.getElementById('cr-copy-review-btn');
  const sendReviewBtn = document.getElementById('cr-send-review-btn');
  const clearReviewBtn = document.getElementById('cr-clear-review-btn');
  const statusEl = document.getElementById('cr-status');

  const state = {
    title: '',
    path: '',
    relPath: '',
    language: 'text',
    content: '',
    original: '',
    hasDiff: false,
    startLine: 0,
    endLine: 0,
    mode: 'file', // 'file' | 'unified' | 'split'
    editable: false,
    dirty: false,
    saving: false,
    onSave: null,
    comments: [], // [{ id, path, relPath, title, startLine, endLine, text }] on code of no mission
    review: null, // { missionId, path, query } when the file is a mission's change
    asked: { path: '', label: '', project: '' }, // what openFile() was given
    watch: null, // that mission's reviews, while the window is open
    sides: null, // the hashes of both versions shown, and where comments stand
    source: null,
    board: null, // the comments on the open file
    boardKey: '',
    late: false, // a newer version waits until the comment is written
    fileSeq: 0,
    renderSeq: 0,
    view: null,
    mergeView: null,
    shadow: null,
    shadowMount: null,
    cm: null,
  };

  const shelf = createBoardShelf();

  function leaveBoard() {
    if (state.board) shelf.leave(state.boardKey);
    Object.assign(state, { board: null, source: null, late: false });
  }

  /** The comments on the file that was just read. */
  function openBoard() {
    leaveBoard();
    const { path, relPath, title, review } = state;
    if (review) {
      // Without the hashes of what it shows, the hub takes no comment on it.
      if (!state.sides) return;
      state.source = missionComments(state.watch.store, review.path, () => state.sides);
      state.boardKey = `${review.missionId} ${review.path}`;
    } else {
      state.source = localComments({ list: () => state.comments, set: setLocalComments, file: { path, relPath, title } });
      state.boardKey = path || title;
    }
    state.board = shelf.take(state.boardKey, () => createCommentBoard(state.source, { onClose: onCommentDone }));
    state.board.setSource(state.source);
  }

  function setLocalComments(next) {
    state.comments = next;
    syncReviewBar();
  }

  function onCommentDone() {
    if (state.late) void readFile({ keepPlace: true });
    else (state.mergeView?.b ?? state.view)?.contentDOM.focus({ preventScroll: true });
  }

  function watchMission(review) {
    state.watch?.stop();
    state.review = review;
    state.watch = review ? watchReviews(review.missionId, () => void syncComments()) : null;
  }

  /** Draws the comments of a mission's review as they are now. */
  async function syncComments() {
    const { board, source, review } = state;
    if (!review || !board) return;
    const seq = state.fileSeq;
    const read = await source.place(() => fetchFile(`/v1/files/content?${review.query}`)).catch(() => null);
    if (seq !== state.fileSeq) return;
    if (read?.sha256) {
      if (!sameVersions(read, state.sides)) {
        if (board.isWriting()) state.late = true;
        else await showFile(read, { keepPlace: true });
        return;
      }
      state.sides = read;
    }
    board.redraw();
  }

  function ensureShadow() {
    if (!mountHost) return null;
    if (!state.shadow) {
      state.shadow = mountHost.attachShadow({ mode: 'open' });
      const inner = document.createElement('div');
      Object.assign(inner.style, { height: '100%', width: '100%', display: 'flex', flexDirection: 'column' });
      state.shadow.append(inner);
      state.shadowMount = inner;
    }
    return state.shadow;
  }

  function destroyEditor() {
    state.renderSeq += 1; // one that still waits for CodeMirror is stale
    if (state.mergeView) {
      state.mergeView.destroy();
      state.mergeView = null;
    }
    if (state.view) {
      state.view.destroy();
      state.view = null;
    }
    if (state.shadowMount) {
      state.shadowMount.replaceChildren();
    }
  }

  function syncReviewBar() {
    const total = state.comments.length;
    // A mission's review has its own bar, over the list of its changes.
    if (reviewBar) reviewBar.hidden = total === 0 || Boolean(state.review);
    if (reviewCountEl) {
      reviewCountEl.textContent = total === 1 ? '1 inline review comment' : `${total} inline review comments`;
    }
    if (sendReviewBtn) {
      sendReviewBtn.hidden = typeof onInsertReview !== 'function';
    }
  }

  function syncSaveButton() {
    if (!saveFileBtn) return;
    const show = Boolean(state.editable && typeof state.onSave === 'function' && state.mode === 'file');
    saveFileBtn.hidden = !show;
    saveFileBtn.disabled = !show || state.saving || !state.dirty;
    saveFileBtn.textContent = state.saving ? 'Saving…' : state.dirty ? 'Save •' : 'Saved';
  }

  function syncToolbar() {
    if (modeGroup) modeGroup.hidden = !state.hasDiff;
    if (diffNavGroup) diffNavGroup.hidden = !state.hasDiff || state.mode === 'file';
    modeFileBtn?.setAttribute('aria-pressed', String(state.mode === 'file'));
    modeUnifiedBtn?.setAttribute('aria-pressed', String(state.mode === 'unified'));
    modeSplitBtn?.setAttribute('aria-pressed', String(state.mode === 'split'));
    if (addSelectionCommentBtn) {
      addSelectionCommentBtn.hidden = !state.board;
    }
    syncSaveButton();
    syncReviewBar();
  }

  async function triggerSave() {
    if (!state.editable || typeof state.onSave !== 'function' || state.saving || !state.view) return;
    const text = state.view.state.doc.toString();
    state.saving = true;
    syncSaveButton();
    if (statusEl) statusEl.textContent = 'Saving…';
    try {
      const msg = await state.onSave(text);
      state.content = text;
      state.dirty = false;
      if (statusEl) statusEl.textContent = typeof msg === 'string' && msg ? msg : 'Saved';
    } catch (err) {
      if (statusEl) statusEl.textContent = '';
      showBanner(`Save failed: ${err.message}`, 'error');
    } finally {
      state.saving = false;
      syncSaveButton();
    }
  }

  async function renderEditor({ keepPlace = false } = {}) {
    const place = keepPlace ? topLine(state.mergeView?.b ?? state.view, state.mergeView) : 0;
    destroyEditor();
    const seq = state.renderSeq;
    syncToolbar();
    if (!mountHost) return;

    const shadow = ensureShadow();
    if (!shadow || !state.shadowMount) return;

    if (statusEl) statusEl.textContent = 'Loading CodeMirror 6…';
    const cm = await loadCM();
    if (seq !== state.renderSeq) return;
    state.cm = cm;
    if (statusEl) statusEl.textContent = '';

    const canEdit = Boolean(state.editable && typeof state.onSave === 'function' && state.mode === 'file');
    const langExt = languageExtension(cm, state.language);
    const themeExts = buildAgentInkTheme(cm);
    const baseExts = [
      cm.lineNumbers(),
      cm.highlightActiveLineGutter(),
      specialChars(cm),
      cm.foldGutter(),
      cm.drawSelection(),
      cm.bracketMatching(),
      cm.highlightActiveLine(),
      cm.highlightSelectionMatches(),
      cm.search({ top: true }),
      cm.keymap.of([
        ...(canEdit
          ? [
              {
                key: 'Mod-s',
                run: () => {
                  void triggerSave();
                  return true;
                },
              },
              cm.indentWithTab,
              ...cm.historyKeymap,
            ]
          : []),
        ...cm.defaultKeymap,
        ...cm.searchKeymap,
        ...cm.foldKeymap,
      ]),
      ...(canEdit
        ? [
            cm.history(),
            cm.indentOnInput(),
            cm.EditorView.updateListener.of((update) => {
              if (!update.docChanged) return;
              state.content = update.state.doc.toString();
              if (!state.dirty) {
                state.dirty = true;
                syncSaveButton();
              }
            }),
          ]
        : [
            cm.EditorState.readOnly.of(true),
            cm.EditorView.editable.of(false),
            // Read-only, but the arrows choose the line to comment on.
            cm.EditorView.contentAttributes.of({ tabindex: '0', 'aria-label': line(state.relPath || state.title) }),
          ]),
      langExt,
      ...themeExts,
    ];

    const comments = (options) => state.board?.extensions(cm, options) ?? [];
    const target = targetLines(cm, state.startLine, state.endLine);

    if (state.mode === 'split' && state.hasDiff) {
      state.mergeView = new cm.MergeView({
        // Only a mission's review takes a comment on the old version.
        a: { doc: state.original, extensions: [baseExts, state.review ? comments({ side: 'old' }) : []] },
        b: { doc: state.content, extensions: [baseExts, target, comments()] },
        parent: state.shadowMount,
        root: shadow,
        highlightChanges: true,
        gutter: true,
      });
    } else {
      const unified = state.mode === 'unified' && state.hasDiff;
      state.view = new cm.EditorView({
        doc: state.content,
        extensions: [
          baseExts,
          target,
          comments(unified ? { oldText: state.original } : {}),
          unified ? cm.unifiedMergeView({ original: state.original, highlightChanges: true, gutter: true, mergeControls: false }) : [],
        ],
        parent: state.shadowMount,
        root: shadow,
      });
    }

    const view = state.mergeView?.b ?? state.view;
    const { lines } = view.state.doc;
    if (place) {
      view.dispatch({ effects: cm.EditorView.scrollIntoView(view.state.doc.line(Math.min(place, lines)).from, { y: 'start' }) });
    } else if (state.startLine > 0 && state.startLine <= lines) {
      const line = view.state.doc.line(state.startLine);
      view.dispatch({ selection: { anchor: line.from }, effects: cm.EditorView.scrollIntoView(line.from, { y: 'center' }) });
    } else if (state.board?.isWriting()) {
      state.board.resume(); // the words left here when the window was closed
    }
    await syncComments();
  }

  function updateHeader() {
    if (titleEl) titleEl.textContent = line(state.title) || 'CodeMirror Review';
    if (metaEl) {
      const bits = [];
      if (state.language && state.language !== 'text') {
        bits.push(el('span', { class: 'pill pill-agent' }, state.language));
      }
      if (state.hasDiff) {
        bits.push(el('span', { class: 'pill pill-rec' }, 'git modified'));
      }
      if (state.startLine > 0) {
        const range = state.endLine > state.startLine ? `L${state.startLine}–L${state.endLine}` : `L${state.startLine}`;
        bits.push(el('span', { class: 'pill pill-muted' }, range));
      }
      if (state.path) {
        bits.push(el('span', { class: 'mono-meta cr-path-label' }, line(state.relPath || state.path)));
      }
      metaEl.replaceChildren(...bits);
    }
  }

  modeFileBtn?.addEventListener('click', () => {
    state.mode = 'file';
    void renderEditor({ keepPlace: true });
  });

  modeUnifiedBtn?.addEventListener('click', () => {
    if (!state.hasDiff) return;
    state.mode = 'unified';
    void renderEditor({ keepPlace: true });
  });

  modeSplitBtn?.addEventListener('click', () => {
    if (!state.hasDiff) return;
    state.mode = 'split';
    void renderEditor({ keepPlace: true });
  });

  prevChunkBtn?.addEventListener('click', () => {
    if (state.cm && state.view) state.cm.goToPreviousChunk(state.view);
    else if (state.cm && state.mergeView) state.cm.goToPreviousChunk(state.mergeView.b);
  });

  nextChunkBtn?.addEventListener('click', () => {
    if (state.cm && state.view) state.cm.goToNextChunk(state.view);
    else if (state.cm && state.mergeView) state.cm.goToNextChunk(state.mergeView.b);
  });

  searchBtn?.addEventListener('click', () => {
    if (state.cm && state.view) {
      state.cm.openSearchPanel(state.view);
    } else if (state.cm && state.mergeView) {
      state.cm.openSearchPanel(state.mergeView.b);
    }
  });

  saveFileBtn?.addEventListener('click', () => {
    void triggerSave();
  });

  copyFileBtn?.addEventListener('click', (e) => {
    copyWithFeedback(e.currentTarget, () => state.content, statusEl);
  });

  addSelectionCommentBtn?.addEventListener('click', () => {
    const view = state.mergeView?.b ?? state.view;
    if (view) state.board?.writeAtSelection(view);
  });

  copyReviewBtn?.addEventListener('click', (e) => {
    copyWithFeedback(e.currentTarget, () => formatReviewCommentsMarkdown(state.comments), statusEl);
  });

  sendReviewBtn?.addEventListener('click', () => {
    const md = formatReviewCommentsMarkdown(state.comments);
    if (!md) return;
    if (typeof onInsertReview === 'function') {
      onInsertReview(md);
      setLocalComments([]);
      dialog?.close();
    }
  });

  clearReviewBtn?.addEventListener('click', () => {
    setLocalComments([]);
    state.board?.discard();
    state.board?.redraw();
  });

  dialog?.addEventListener('close', () => {
    dialog.returnValue = '';
    state.fileSeq += 1;
    leaveBoard();
    watchMission(null);
    state.editable = false;
    state.dirty = false;
    state.saving = false;
    state.onSave = null;
    destroyEditor();
  });

  /** Reads a file's text and its versions from the hub. */
  async function fetchFile(url) {
    const res = await fetch(url, { signal: AbortSignal.timeout(10_000) });
    const body = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(body?.error || `HTTP ${res.status}`);
    return body;
  }

  /** Shows what the hub answered for the open file. */
  async function showFile(data, { keepPlace = false } = {}) {
    const { path, label } = state.asked;
    state.title = label || data.rel_path || (data.path || path).split('/').pop() || path;
    state.path = data.path || path;
    state.relPath = data.rel_path || '';
    state.language = data.language || 'text';
    state.content = data.content || '';
    state.original = data.original || '';
    state.hasDiff = Boolean(data.has_diff);
    state.sides = data.sha256 ? data : null;
    if (!keepPlace) state.mode = state.hasDiff && !state.editable ? 'unified' : 'file';
    else if (!state.hasDiff) state.mode = 'file';
    openBoard();
    updateHeader();
    await renderEditor({ keepPlace });
  }

  async function readFile({ keepPlace = false } = {}) {
    const { path, project } = state.asked;
    const seq = state.fileSeq;
    if (statusEl) statusEl.textContent = 'Reading file…';
    try {
      const qs = new URLSearchParams({ path, diff: state.editable ? '0' : '1' });
      if (project) qs.set('project', project);
      const data = await fetchFile(`/v1/files/content?${state.review ? state.review.query : qs}`);
      if (seq === state.fileSeq) await showFile(data, { keepPlace });
    } catch (err) {
      if (seq !== state.fileSeq) return;
      if (statusEl) statusEl.textContent = '';
      showBanner(`Could not open file in CodeMirror: ${err.message}`, 'error');
      if (keepPlace) return; // what was read before stays
      if (ensureShadow() && state.shadowMount) {
        const msg = document.createElement('p');
        msg.textContent = `Could not open ${path}: ${err.message}`;
        Object.assign(msg.style, { padding: '16px', margin: '0', color: 'var(--destructive)', fontFamily: 'Nunito, sans-serif' });
        state.shadowMount.replaceChildren(msg);
      }
    }
  }

  /** Empties the window for the next file. */
  function reset({ title, startLine, endLine, editable, onSave, review = null }) {
    state.fileSeq += 1;
    leaveBoard();
    watchMission(review);
    const canSave = typeof onSave === 'function' && !review;
    Object.assign(state, {
      title,
      path: '',
      relPath: '',
      language: 'text',
      content: '',
      original: '',
      hasDiff: false,
      startLine: startLine || 0,
      endLine: endLine || startLine || 0,
      mode: 'file',
      editable: Boolean(editable && canSave),
      dirty: false,
      saving: false,
      onSave: canSave ? onSave : null,
      sides: null,
    });
  }

  return {
    async openCode({ title, content, language = 'text', path = '', relPath = '', startLine = 0, endLine = 0, original = '', hasDiff = false, editable = false, onSave = null }) {
      if (!dialog) return;
      reset({ title: title || relPath || path || 'CodeMirror', startLine, endLine, editable, onSave });
      state.path = path;
      state.relPath = relPath;
      state.language = language || 'text';
      state.content = String(content ?? '');
      state.original = String(original ?? '');
      state.hasDiff = Boolean(hasDiff && state.original !== state.content);
      state.mode = state.hasDiff && !editable ? 'unified' : 'file';

      openBoard();
      updateHeader();
      if (!dialog.open) dialog.showModal();
      await renderEditor();
    },

    /** Opens a file of this Mac. With review it is a mission's change: the hub gives
        both versions that the mission's list compares, and keeps the comments. */
    async openFile({ path, startLine = 0, endLine = 0, label = '', project = '', editable = false, onSave = null, review = null }) {
      if (!dialog || !path) return;
      reset({ title: label || path.split('/').pop() || path, startLine, endLine, editable, onSave, review });
      state.path = path;
      state.asked = { path, label, project };

      updateHeader();
      destroyEditor();
      syncToolbar();
      if (!dialog.open) dialog.showModal();
      await readFile();
    },
  };
}
