/* CodeMirror 6 code viewer, @codemirror/merge diff inspector, and inline
   line-comment review tool (inspired by aziis98.com/blog/codemirror-review-tool/).
   Mounts inside an open ShadowRoot so CodeMirror's style-mod uses
   CSSStyleSheet + adoptedStyleSheets (100% strict CSP `style-src 'self'` safe,
   zero inline <style> tags, DOM-node only). */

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
    '.cm-review-widget': {
      margin: '4px 16px 8px 12px',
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
    '.cm-review-widget-body': {
      margin: '0',
      whiteSpace: 'pre-wrap',
      wordBreak: 'break-word',
    },
    '.cm-review-widget-input': {
      width: '100%',
      boxSizing: 'border-box',
      minHeight: '54px',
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
    editingLine: 0, // line number currently showing the new-comment form
    editingEndLine: 0,
    comments: [], // [{ id, path, relPath, title, startLine, endLine, text }]
    view: null,
    mergeView: null,
    shadow: null,
    shadowMount: null,
    cm: null,
  };

  let nextCommentId = 1;

  function currentFileKey() {
    return state.path || state.title || 'snippet';
  }

  function commentsForCurrentFile() {
    const key = currentFileKey();
    return state.comments.filter((c) => (c.path || c.title || 'snippet') === key);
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
    if (reviewBar) reviewBar.hidden = total === 0;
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
      addSelectionCommentBtn.hidden = state.mode === 'split';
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

  function createReviewExtensions(cm) {
    const setReviewEffect = cm.StateEffect.define();

    class CommentGutterMarker extends cm.GutterMarker {
      constructor(lineNo, hasComment) {
        super();
        this.lineNo = lineNo;
        this.hasComment = hasComment;
      }
      toDOM() {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = `cm-review-gutter-btn${this.hasComment ? ' has-comment' : ''}`;
        btn.textContent = this.hasComment ? '●' : '+';
        btn.title = `Add review comment on line ${this.lineNo}`;
        btn.setAttribute('aria-label', `Add review comment on line ${this.lineNo}`);
        btn.addEventListener('click', (e) => {
          e.preventDefault();
          e.stopPropagation();
          state.editingLine = this.lineNo;
          state.editingEndLine = this.lineNo;
          refreshReviewDecorations();
        });
        return btn;
      }
    }

    class ExistingCommentWidget extends cm.WidgetType {
      constructor(comment) {
        super();
        this.comment = comment;
      }
      eq(other) {
        return other.comment.id === this.comment.id && other.comment.text === this.comment.text;
      }
      toDOM() {
        const c = this.comment;
        const range = c.endLine > c.startLine ? `L${c.startLine}–L${c.endLine}` : `L${c.startLine}`;
        const wrap = document.createElement('div');
        wrap.className = 'cm-review-widget';

        const head = document.createElement('div');
        head.className = 'cm-review-widget-head';
        const meta = document.createElement('span');
        meta.className = 'cm-review-widget-meta';
        meta.textContent = `Review comment · ${range}`;

        const delBtn = document.createElement('button');
        delBtn.type = 'button';
        delBtn.className = 'cm-review-btn is-danger';
        delBtn.textContent = 'Delete';
        delBtn.addEventListener('click', () => {
          state.comments = state.comments.filter((item) => item.id !== c.id);
          syncReviewBar();
          refreshReviewDecorations();
        });

        head.append(meta, delBtn);
        const body = document.createElement('p');
        body.className = 'cm-review-widget-body';
        body.textContent = c.text;

        wrap.append(head, body);
        return wrap;
      }
      ignoreEvent() {
        return true;
      }
    }

    class ComposerWidget extends cm.WidgetType {
      constructor(startLine, endLine) {
        super();
        this.startLine = startLine;
        this.endLine = endLine;
      }
      eq(other) {
        return other.startLine === this.startLine && other.endLine === this.endLine;
      }
      toDOM() {
        const range = this.endLine > this.startLine ? `L${this.startLine}–L${this.endLine}` : `L${this.startLine}`;
        const wrap = document.createElement('div');
        wrap.className = 'cm-review-widget';

        const head = document.createElement('div');
        head.className = 'cm-review-widget-head';
        const meta = document.createElement('span');
        meta.className = 'cm-review-widget-meta';
        meta.textContent = `New review comment on ${range}`;
        head.append(meta);

        const textarea = document.createElement('textarea');
        textarea.className = 'cm-review-widget-input';
        textarea.placeholder = 'Write inline review feedback for this line… (Cmd/Ctrl+Enter to save)';
        textarea.rows = 2;

        const save = () => {
          const text = textarea.value.trim();
          if (!text) return;
          state.comments.push({
            id: nextCommentId++,
            path: state.path,
            relPath: state.relPath,
            title: state.title,
            startLine: this.startLine,
            endLine: this.endLine,
            text,
          });
          state.editingLine = 0;
          state.editingEndLine = 0;
          syncReviewBar();
          refreshReviewDecorations();
        };

        const cancel = () => {
          state.editingLine = 0;
          state.editingEndLine = 0;
          refreshReviewDecorations();
        };

        textarea.addEventListener('keydown', (e) => {
          if (e.key === 'Escape') {
            e.preventDefault();
            cancel();
          } else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            save();
          }
        });

        const actions = document.createElement('div');
        actions.className = 'cm-review-widget-actions';
        const cancelBtn = document.createElement('button');
        cancelBtn.type = 'button';
        cancelBtn.className = 'cm-review-btn';
        cancelBtn.textContent = 'Cancel';
        cancelBtn.addEventListener('click', cancel);

        const saveBtn = document.createElement('button');
        saveBtn.type = 'button';
        saveBtn.className = 'cm-review-btn is-primary';
        saveBtn.textContent = 'Add comment';
        saveBtn.addEventListener('click', save);

        actions.append(cancelBtn, saveBtn);
        wrap.append(head, textarea, actions);
        requestAnimationFrame(() => textarea.focus());
        return wrap;
      }
      ignoreEvent() {
        return true;
      }
    }

    function buildDecos(doc) {
      const builder = new cm.RangeSetBuilder();
      const widgets = [];

      // Highlight target line range (e.g. from file:///...#L479-L485)
      if (state.startLine > 0 && state.startLine <= doc.lines) {
        const end = Math.min(doc.lines, Math.max(state.startLine, state.endLine || state.startLine));
        for (let ln = state.startLine; ln <= end; ln += 1) {
          const line = doc.line(ln);
          builder.add(line.from, line.from, cm.Decoration.line({ class: 'cm-target-line' }));
        }
      }

      for (const c of commentsForCurrentFile()) {
        const anchorLine = Math.min(doc.lines, Math.max(1, c.endLine || c.startLine));
        const line = doc.line(anchorLine);
        widgets.push({ pos: line.to, deco: cm.Decoration.widget({ widget: new ExistingCommentWidget(c), block: true, side: 1 }) });
      }

      if (state.editingLine > 0 && state.editingLine <= doc.lines) {
        const anchorLine = Math.min(doc.lines, Math.max(state.editingLine, state.editingEndLine || state.editingLine));
        const line = doc.line(anchorLine);
        widgets.push({
          pos: line.to,
          deco: cm.Decoration.widget({
            widget: new ComposerWidget(state.editingLine, anchorLine),
            block: true,
            side: 2,
          }),
        });
      }

      // Combine line decorations and block widgets sorted by `from` position.
      const all = [];
      const cur = builder.finish().iter();
      while (cur.value) {
        all.push({ pos: cur.from, side: -1, deco: cur.value });
        cur.next();
      }
      for (const w of widgets) {
        all.push({ pos: w.pos, side: 1, deco: w.deco });
      }
      all.sort((a, b) => a.pos - b.pos || a.side - b.side);

      const finalBuilder = new cm.RangeSetBuilder();
      for (const item of all) {
        finalBuilder.add(item.pos, item.pos, item.deco);
      }
      return finalBuilder.finish();
    }

    const reviewField = cm.StateField.define({
      create(st) {
        return buildDecos(st.doc);
      },
      update(decos, tr) {
        for (const e of tr.effects) {
          if (e.is(setReviewEffect)) return buildDecos(tr.state.doc);
        }
        return tr.docChanged ? buildDecos(tr.state.doc) : decos;
      },
      provide: (f) => cm.EditorView.decorations.from(f),
    });

    const reviewGutter = cm.gutter({
      class: 'cm-review-gutter',
      lineMarker(view, line) {
        const lineNo = view.state.doc.lineAt(line.from).number;
        const has = commentsForCurrentFile().some((c) => lineNo >= c.startLine && lineNo <= (c.endLine || c.startLine));
        return new CommentGutterMarker(lineNo, has);
      },
      lineMarkerChange(update) {
        return update.transactions.some((tr) => tr.effects.some((e) => e.is(setReviewEffect)));
      },
    });

    return {
      extensions: [reviewField, reviewGutter],
      setReviewEffect,
    };
  }

  let currentRefreshEffect = null;

  function refreshReviewDecorations() {
    if (state.view && currentRefreshEffect) {
      state.view.dispatch({ effects: currentRefreshEffect.of(null) });
    }
  }

  async function renderEditor() {
    destroyEditor();
    syncToolbar();
    if (!mountHost) return;

    const shadow = ensureShadow();
    if (!shadow || !state.shadowMount) return;

    if (statusEl) statusEl.textContent = 'Loading CodeMirror 6…';
    const cm = await loadCM();
    state.cm = cm;
    if (statusEl) statusEl.textContent = '';

    const canEdit = Boolean(state.editable && typeof state.onSave === 'function' && state.mode === 'file');
    const langExt = languageExtension(cm, state.language);
    const themeExts = buildAgentInkTheme(cm);
    const baseExts = [
      cm.lineNumbers(),
      cm.highlightActiveLineGutter(),
      cm.highlightSpecialChars(),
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
        : [cm.EditorState.readOnly.of(true), cm.EditorView.editable.of(false)]),
      langExt,
      ...themeExts,
    ];

    if (state.mode === 'split' && state.hasDiff) {
      currentRefreshEffect = null;
      state.mergeView = new cm.MergeView({
        a: {
          doc: state.original,
          extensions: [...baseExts],
        },
        b: {
          doc: state.content,
          extensions: [...baseExts],
        },
        parent: state.shadowMount,
        root: shadow,
        highlightChanges: true,
        gutter: true,
      });
      return;
    }

    const review = createReviewExtensions(cm);
    currentRefreshEffect = review.setReviewEffect;
    const exts = [...baseExts, ...review.extensions];

    if (state.mode === 'unified' && state.hasDiff) {
      exts.push(
        cm.unifiedMergeView({
          original: state.original,
          highlightChanges: true,
          gutter: true,
          mergeControls: false,
        }),
      );
    }

    state.view = new cm.EditorView({
      doc: state.content,
      extensions: exts,
      parent: state.shadowMount,
      root: shadow,
    });

    if (state.startLine > 0 && state.startLine <= state.view.state.doc.lines) {
      const line = state.view.state.doc.line(state.startLine);
      state.view.dispatch({
        selection: { anchor: line.from },
        effects: cm.EditorView.scrollIntoView(line.from, { y: 'center' }),
      });
    }
  }

  function updateHeader() {
    if (titleEl) titleEl.textContent = state.title || 'CodeMirror Review';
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
        bits.push(el('span', { class: 'mono-meta cr-path-label' }, state.relPath || state.path));
      }
      metaEl.replaceChildren(...bits);
    }
  }

  modeFileBtn?.addEventListener('click', () => {
    state.mode = 'file';
    void renderEditor();
  });

  modeUnifiedBtn?.addEventListener('click', () => {
    if (!state.hasDiff) return;
    state.mode = 'unified';
    void renderEditor();
  });

  modeSplitBtn?.addEventListener('click', () => {
    if (!state.hasDiff) return;
    state.mode = 'split';
    void renderEditor();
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
    if (!state.view) return;
    const sel = state.view.state.selection.main;
    const startLine = state.view.state.doc.lineAt(sel.from).number;
    const endLine = state.view.state.doc.lineAt(sel.to).number;
    state.editingLine = startLine;
    state.editingEndLine = Math.max(startLine, endLine);
    refreshReviewDecorations();
  });

  copyReviewBtn?.addEventListener('click', (e) => {
    copyWithFeedback(e.currentTarget, () => formatReviewCommentsMarkdown(state.comments), statusEl);
  });

  sendReviewBtn?.addEventListener('click', () => {
    const md = formatReviewCommentsMarkdown(state.comments);
    if (!md) return;
    if (typeof onInsertReview === 'function') {
      onInsertReview(md);
      state.comments = [];
      syncReviewBar();
      dialog?.close();
    }
  });

  clearReviewBtn?.addEventListener('click', () => {
    state.comments = [];
    state.editingLine = 0;
    state.editingEndLine = 0;
    syncReviewBar();
    refreshReviewDecorations();
  });

  dialog?.addEventListener('close', () => {
    dialog.returnValue = '';
    state.editingLine = 0;
    state.editingEndLine = 0;
    state.editable = false;
    state.dirty = false;
    state.saving = false;
    state.onSave = null;
    destroyEditor();
  });

  return {
    async openCode({ title, content, language = 'text', path = '', relPath = '', startLine = 0, endLine = 0, original = '', hasDiff = false, editable = false, onSave = null }) {
      if (!dialog) return;
      state.title = title || relPath || path || 'CodeMirror';
      state.path = path;
      state.relPath = relPath;
      state.language = language || 'text';
      state.content = String(content ?? '');
      state.original = String(original ?? '');
      state.hasDiff = Boolean(hasDiff && state.original !== state.content);
      state.startLine = startLine || 0;
      state.endLine = endLine || startLine || 0;
      state.mode = state.hasDiff && !editable ? 'unified' : 'file';
      state.editable = Boolean(editable && typeof onSave === 'function');
      state.dirty = false;
      state.saving = false;
      state.onSave = typeof onSave === 'function' ? onSave : null;
      state.editingLine = 0;
      state.editingEndLine = 0;

      updateHeader();
      if (!dialog.open) dialog.showModal();
      await renderEditor();
    },

    async openFile({ path, startLine = 0, endLine = 0, label = '', project = '', editable = false, onSave = null }) {
      if (!dialog || !path) return;
      state.title = label || path.split('/').pop() || path;
      state.path = path;
      state.relPath = '';
      state.language = 'text';
      state.content = '';
      state.original = '';
      state.hasDiff = false;
      state.startLine = startLine || 0;
      state.endLine = endLine || startLine || 0;
      state.mode = 'file';
      state.editable = Boolean(editable && typeof onSave === 'function');
      state.dirty = false;
      state.saving = false;
      state.onSave = typeof onSave === 'function' ? onSave : null;
      state.editingLine = 0;
      state.editingEndLine = 0;

      updateHeader();
      destroyEditor();
      if (!dialog.open) dialog.showModal();
      if (statusEl) statusEl.textContent = 'Reading file…';

      try {
        const qs = new URLSearchParams({ path, diff: editable ? '0' : '1' });
        if (project) qs.set('project', project);
        const res = await fetch(`/v1/files/content?${qs.toString()}`, { signal: AbortSignal.timeout(10_000) });
        if (!res.ok) {
          let errMsg = `HTTP ${res.status}`;
          try {
            const payload = await res.json();
            if (payload?.error) errMsg = payload.error;
          } catch {
            // Keep HTTP status fallback
          }
          throw new Error(errMsg);
        }
        const data = await res.json();
        state.title = label || data.rel_path || data.path.split('/').pop() || path;
        state.path = data.path || path;
        state.relPath = data.rel_path || '';
        state.language = data.language || 'text';
        state.content = data.content || '';
        state.original = data.original || '';
        state.hasDiff = Boolean(data.has_diff);
        state.mode = state.hasDiff && !state.editable ? 'unified' : 'file';
        updateHeader();
        await renderEditor();
      } catch (err) {
        if (statusEl) statusEl.textContent = '';
        showBanner(`Could not open file in CodeMirror: ${err.message}`, 'error');
        const shadow = ensureShadow();
        if (shadow && state.shadowMount) {
          const msg = document.createElement('p');
          msg.textContent = `Could not open ${path}: ${err.message}`;
          Object.assign(msg.style, { padding: '16px', margin: '0', color: 'var(--destructive)', fontFamily: 'Nunito, sans-serif' });
          state.shadowMount.replaceChildren(msg);
        }
      }
    },
  };
}
