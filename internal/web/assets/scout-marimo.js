/* Scout Research Lab Workbench:
   - Inline CodeMirror 6 editor (ShadowRoot-mounted, strict CSP `style-src 'self'` safe)
     for viewing, editing, and saving `notebooks/research_lab.py` and sandbox files.
   - Live interactive Marimo `<iframe>` (loopback-only CSP `frame-src`) connecting to
     the isolated NVIDIA OpenShell container (`marimo edit --watch`), with atomic
     fullscreen expand/restore via `Element.prototype.moveBefore()` so the running
     Marimo notebook and WebSocket session never reload. */

import { buildAgentInkTheme, languageExtension, loadCM } from '/assets/code-review.js';

const DEFAULT_NOTEBOOK_REL = 'notebooks/research_lab.py';
const STARTUP_POLL_MS = 2000;

function reparentPreservingState(targetParent, node) {
  if (!targetParent || !node) return;
  if (node.parentNode === targetParent) return;
  if ('moveBefore' in Element.prototype && node.isConnected && targetParent.isConnected) {
    targetParent.moveBefore(node, null);
  } else {
    targetParent.insertBefore(node, null);
  }
}

function joinSandboxPath(workspaceDir, relPath) {
  const base = String(workspaceDir || '').replace(/\/+$/, '');
  const rel = String(relPath || '').replace(/^\/+/, '');
  return base && rel ? `${base}/${rel}` : '';
}

function isLoopbackMarimoURL(raw) {
  try {
    const u = new URL(String(raw || ''));
    return u.protocol === 'http:' && (u.hostname === '127.0.0.1' || u.hostname === 'localhost');
  } catch {
    return false;
  }
}

function runnerStateBadge(sb) {
  if (sb?.marimo_reachable) {
    const port = sb?.config?.marimo_port || 2718;
    return { cls: 'pill-ok', label: `Live Marimo :${port}` };
  }
  switch (sb?.runner_state) {
    case 'starting':
      return { cls: 'pill-agent', label: 'Starting OpenShell…' };
    case 'stopping':
      return { cls: 'pill-warn', label: 'Stopping OpenShell…' };
    case 'error':
      return { cls: 'pill-danger', label: 'OpenShell error' };
    default:
      return { cls: 'pill-muted', label: 'Ready · Py 3.14 + uv' };
  }
}

export function createScoutMarimoWorkbench(deps) {
  const { apiFetch, el, showBanner, copyText, getHubStatus, onOpenFile, onSandboxUpdated } = deps;

  const state = {
    expId: '',
    exp: null,
    sandbox: null,
    activeTab: 'code', // 'code' | 'live' | 'ops'
    selectedFile: DEFAULT_NOTEBOOK_REL,
    loadedFileKey: '',
    content: '',
    language: 'python',
    dirty: false,
    loadingFile: false,
    savingFile: false,
    actionPending: false,
    saveStatus: '',
    iframeURL: '',
    expanded: false,
    pollTimer: null,
    cm: null,
    cmView: null,
    cmShadow: null,
    cmShadowMount: null,
  };

  // Persistent DOM elements kept alive across SSE / Scout panel re-renders.
  let rootEl = null;
  let headerEl = null;
  let tablistEl = null;
  let tabButtons = {};
  let panelCodeEl = null;
  let panelLiveEl = null;
  let panelOpsEl = null;

  // Code tab persistent nodes
  let fileSelectEl = null;
  let fileChipsEl = null;
  let saveBtnEl = null;
  let reloadFileBtnEl = null;
  let fullEditorBtnEl = null;
  let codeStatusEl = null;
  let cmHostEl = null;

  // Live Marimo iframe persistent nodes
  let liveToolbarEl = null;
  let liveStageEl = null;
  let liveEmptyEl = null;
  let iframeEl = null;

  // Ops / OpenShell tab container
  let opsBodyEl = null;

  // Fullscreen dialog refs (index.html)
  const modalDialog = document.getElementById('scout-marimo-dialog');
  const modalTitle = document.getElementById('scout-marimo-dialog-title');
  const modalMeta = document.getElementById('scout-marimo-dialog-meta');
  const modalExtLink = document.getElementById('scout-marimo-dialog-ext');
  const modalHost = document.getElementById('scout-marimo-dialog-host');

  if (modalDialog && !modalDialog.dataset.scoutMarimoBound) {
    modalDialog.dataset.scoutMarimoBound = '1';
    modalDialog.addEventListener('close', () => {
      restoreIframeInline();
    });
  }

  function clearPoll() {
    if (state.pollTimer !== null) {
      window.clearTimeout(state.pollTimer);
      state.pollTimer = null;
    }
  }

  function scheduleStartupPoll() {
    clearPoll();
    const panel = document.getElementById('view-scout');
    if (!panel || panel.hidden) return;
    if (!state.expId || state.sandbox?.runner_state !== 'starting') return;
    const pollExpId = state.expId;
    state.pollTimer = window.setTimeout(async () => {
      state.pollTimer = null;
      if (state.expId !== pollExpId) return;
      try {
        const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(pollExpId)}/sandbox`);
        if (state.expId !== pollExpId) return;
        state.sandbox = fresh;
        if (typeof onSandboxUpdated === 'function') {
          onSandboxUpdated(fresh);
        }
        syncAll();
        if (fresh?.marimo_reachable && state.activeTab !== 'live') {
          showBanner(`OpenShell Marimo is live on port ${fresh?.config?.marimo_port || 2718}.`);
        }
      } catch {
        // Keep polling on transient error while starting.
        scheduleStartupPoll();
      }
    }, STARTUP_POLL_MS);
  }

  function destroyInlineCM() {
    if (state.cmView) {
      state.cmView.destroy();
      state.cmView = null;
    }
    if (state.cmShadowMount) {
      state.cmShadowMount.replaceChildren();
    }
  }

  function ensureCMShadow() {
    if (!cmHostEl) return null;
    if (!state.cmShadow) {
      state.cmShadow = cmHostEl.attachShadow({ mode: 'open' });
      const inner = document.createElement('div');
      Object.assign(inner.style, { height: '100%', width: '100%', display: 'flex', flexDirection: 'column' });
      state.cmShadow.append(inner);
      state.cmShadowMount = inner;
    }
    return state.cmShadow;
  }

  function restoreIframeInline() {
    state.expanded = false;
    if (iframeEl && liveStageEl && iframeEl.parentNode !== liveStageEl) {
      reparentPreservingState(liveStageEl, iframeEl);
    }
    syncLivePane();
  }

  function expandIframeModal() {
    if (!modalDialog || !modalHost || !iframeEl || !state.sandbox?.marimo_reachable) return;
    const cfg = state.sandbox.config || {};
    if (modalTitle) {
      modalTitle.textContent = `Live Marimo — ${state.exp?.topic || state.expId}`;
    }
    if (modalMeta) {
      modalMeta.replaceChildren(
        el('span', { class: 'pill pill-ok' }, `OpenShell · :${cfg.marimo_port || 2718}`),
        el('span', { class: 'mono-meta' }, cfg.sandbox_name || 'sandbox'),
      );
    }
    if (modalExtLink && isLoopbackMarimoURL(cfg.marimo_url)) {
      modalExtLink.href = cfg.marimo_url;
    }
    state.expanded = true;
    if (!modalDialog.open) modalDialog.showModal();
    reparentPreservingState(modalHost, iframeEl);
    syncLivePane();
  }

  function ensureDOM() {
    if (rootEl) return;

    headerEl = el('div', { class: 'scout-section-head scout-marimo-head' });

    const makeTab = (id, key, label) =>
      el(
        'button',
        {
          type: 'button',
          id,
          role: 'tab',
          class: 'scout-marimo-tab',
          'aria-selected': String(state.activeTab === key),
          onClick: () => selectTab(key),
        },
        label,
      );

    tabButtons = {
      code: makeTab('scout-marimo-tab-code', 'code', 'CodeMirror'),
      live: makeTab('scout-marimo-tab-live', 'live', 'Live Marimo (iframe)'),
      ops: makeTab('scout-marimo-tab-ops', 'ops', 'OpenShell & Policy'),
    };
    tabButtons.code.setAttribute('focusgroupstart', '');

    tablistEl = el(
      'div',
      {
        class: 'scout-marimo-tablist',
        role: 'tablist',
        focusgroup: 'tablist nomemory',
        'aria-label': 'Research sandbox workbench',
      },
      [tabButtons.code, tabButtons.live, tabButtons.ops],
    );

    // Keyboard navigation fallback for browsers without native `focusgroup` (Safari/Firefox).
    // Uses selection-by-activation so arrowing onto the Live Marimo tab does not auto-load the iframe.
    tablistEl.addEventListener('keydown', (e) => {
      const order = [tabButtons.code, tabButtons.live, tabButtons.ops];
      const idx = order.indexOf(document.activeElement);
      if (idx < 0) return;
      let nextIdx = -1;
      if (e.key === 'ArrowRight') nextIdx = (idx + 1) % order.length;
      else if (e.key === 'ArrowLeft') nextIdx = (idx - 1 + order.length) % order.length;
      else if (e.key === 'Home') nextIdx = 0;
      else if (e.key === 'End') nextIdx = order.length - 1;
      if (nextIdx >= 0) {
        e.preventDefault();
        order[nextIdx].focus();
      }
    });

    // --- CODE TAB ---
    fileSelectEl = el('select', {
      id: 'scout-marimo-file-select',
      class: 'select-compact scout-marimo-file-select',
      'aria-label': 'Sandbox file in CodeMirror',
      onChange: (e) => {
        void loadFile(e.target.value, { force: false });
      },
    });

    saveBtnEl = el(
      'button',
      {
        type: 'button',
        id: 'scout-marimo-save-btn',
        class: 'btn btn-primary btn-xs',
        title: 'Save file to sandbox lab (Cmd/Ctrl+S) and sync into running OpenShell container',
        onClick: () => void saveCurrentFile(),
      },
      'Saved',
    );

    reloadFileBtnEl = el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        title: 'Reload file from disk',
        onClick: () => void loadFile(state.selectedFile, { force: true }),
      },
      'Reload',
    );

    fullEditorBtnEl = el(
      'button',
      {
        type: 'button',
        class: 'btn btn-quiet btn-xs',
        title: 'Open this file in the full-screen CodeMirror dialog',
        onClick: () => openCurrentFileInModal(),
      },
      'Full editor',
    );

    codeStatusEl = el('span', { class: 'mono-meta scout-marimo-code-status', role: 'status', 'aria-live': 'polite' });
    fileChipsEl = el('div', { class: 'scout-sandbox-files scout-marimo-file-chips' });
    cmHostEl = el('div', { class: 'scout-marimo-cm-host', 'aria-label': 'Inline CodeMirror 6 sandbox editor' });

    const codeInner = el('div', { class: 'scout-marimo-pane-inner' }, [
      el('div', { class: 'scout-marimo-toolbar' }, [
        el('div', { class: 'scout-marimo-toolbar-left' }, [fileSelectEl, codeStatusEl]),
        el('div', { class: 'scout-marimo-toolbar-actions' }, [saveBtnEl, reloadFileBtnEl, fullEditorBtnEl]),
      ]),
      fileChipsEl,
      cmHostEl,
    ]);

    panelCodeEl = el(
      'div',
      {
        id: 'scout-marimo-panel-code',
        role: 'tabpanel',
        'aria-labelledby': 'scout-marimo-tab-code',
      },
      [codeInner],
    );

    // --- LIVE MARIMO IFRAME TAB ---
    liveToolbarEl = el('div', { class: 'scout-marimo-toolbar' });
    liveStageEl = el('div', { class: 'scout-marimo-iframe-stage' });
    liveEmptyEl = el('div', { class: 'scout-marimo-live-empty' });

    const liveInner = el('div', { class: 'scout-marimo-pane-inner' }, [liveToolbarEl, liveStageEl, liveEmptyEl]);
    panelLiveEl = el(
      'div',
      {
        id: 'scout-marimo-panel-live',
        role: 'tabpanel',
        'aria-labelledby': 'scout-marimo-tab-live',
        hidden: true,
      },
      [liveInner],
    );

    // --- OPENSHELL & POLICY TAB ---
    opsBodyEl = el('div', { class: 'scout-marimo-pane-inner scout-marimo-ops-body' });
    panelOpsEl = el(
      'div',
      {
        id: 'scout-marimo-panel-ops',
        role: 'tabpanel',
        'aria-labelledby': 'scout-marimo-tab-ops',
        hidden: true,
      },
      [opsBodyEl],
    );

    rootEl = el('div', { class: 'scout-marimo-workbench' }, [
      headerEl,
      tablistEl,
      panelCodeEl,
      panelLiveEl,
      panelOpsEl,
    ]);
  }

  function selectTab(key) {
    if (!['code', 'live', 'ops'].includes(key)) return;
    state.activeTab = key;
    for (const [k, btn] of Object.entries(tabButtons)) {
      const selected = k === key;
      btn.setAttribute('aria-selected', String(selected));
      btn.toggleAttribute('focusgroupstart', selected);
      if (selected) {
        btn.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
      }
    }
    if (panelCodeEl) panelCodeEl.hidden = key !== 'code';
    if (panelLiveEl) panelLiveEl.hidden = key !== 'live';
    if (panelOpsEl) panelOpsEl.hidden = key !== 'ops';

    if (key === 'code') {
      void ensureFileLoaded();
    } else if (key === 'live') {
      syncLivePane();
    }
  }

  function syncSaveButton() {
    if (!saveBtnEl) return;
    saveBtnEl.disabled = state.savingFile || state.loadingFile || !state.dirty;
    saveBtnEl.textContent = state.savingFile ? 'Saving…' : state.dirty ? 'Save • (⌘S)' : 'Saved';
    if (codeStatusEl) {
      codeStatusEl.textContent = state.loadingFile ? 'Loading…' : state.saveStatus;
    }
  }

  async function mountInlineCM(content, language) {
    const shadow = ensureCMShadow();
    if (!shadow || !state.cmShadowMount) return;
    destroyInlineCM();

    const cm = await loadCM();
    state.cm = cm;

    const extensions = [
      cm.lineNumbers(),
      cm.highlightActiveLineGutter(),
      cm.highlightSpecialChars(),
      cm.foldGutter(),
      cm.drawSelection(),
      cm.bracketMatching(),
      cm.highlightActiveLine(),
      cm.highlightSelectionMatches(),
      cm.history(),
      cm.indentOnInput(),
      cm.search({ top: true }),
      cm.keymap.of([
        {
          key: 'Mod-s',
          run: () => {
            void saveCurrentFile();
            return true;
          },
        },
        cm.indentWithTab,
        ...cm.historyKeymap,
        ...cm.defaultKeymap,
        ...cm.searchKeymap,
        ...cm.foldKeymap,
      ]),
      cm.EditorView.updateListener.of((update) => {
        if (!update.docChanged) return;
        state.content = update.state.doc.toString();
        if (!state.dirty) {
          state.dirty = true;
          state.saveStatus = 'Unsaved edits';
          syncSaveButton();
        }
      }),
      languageExtension(cm, language),
      ...buildAgentInkTheme(cm),
    ];

    state.cmView = new cm.EditorView({
      doc: content,
      extensions,
      parent: state.cmShadowMount,
      root: shadow,
    });
  }

  async function loadFile(relPath, { force = false } = {}) {
    const cfg = state.sandbox?.config;
    if (!cfg?.workspace_dir || !relPath) return;

    const fileKey = `${state.expId}:${relPath}`;
    if (!force && state.loadedFileKey === fileKey && state.cmView) {
      syncFileControls();
      return;
    }

    if (state.dirty && state.loadedFileKey && state.loadedFileKey !== fileKey) {
      const proceed = window.confirm(`Discard unsaved changes in ${state.selectedFile}?`);
      if (!proceed) {
        syncFileControls();
        return;
      }
    }

    state.selectedFile = relPath;
    state.loadingFile = true;
    state.saveStatus = '';
    syncFileControls();
    syncSaveButton();

    const absPath = joinSandboxPath(cfg.workspace_dir, relPath);
    try {
      const qs = new URLSearchParams({ path: absPath, diff: '0' });
      const data = await apiFetch(`/v1/files/content?${qs.toString()}`);
      if (state.expId !== (state.exp?.id || state.expId)) return;
      state.loadedFileKey = fileKey;
      state.content = data.content || '';
      state.language = data.language || (relPath.endsWith('.py') ? 'python' : 'text');
      state.dirty = false;
      state.saveStatus = `${data.line_count || 0} lines`;
      await mountInlineCM(state.content, state.language);
    } catch (err) {
      state.loadedFileKey = '';
      state.saveStatus = `Failed to load: ${err.message}`;
      showBanner(`Could not open ${relPath}: ${err.message}`, 'error');
    } finally {
      state.loadingFile = false;
      syncFileControls();
      syncSaveButton();
    }
  }

  async function ensureFileLoaded() {
    const files = state.sandbox?.files || [];
    if (!files.length) return;
    if (!files.includes(state.selectedFile)) {
      state.selectedFile = files.includes(DEFAULT_NOTEBOOK_REL) ? DEFAULT_NOTEBOOK_REL : files[0];
    }
    const wantKey = `${state.expId}:${state.selectedFile}`;
    if (state.loadedFileKey !== wantKey || !state.cmView) {
      await loadFile(state.selectedFile, { force: false });
    }
  }

  async function saveCurrentFile() {
    if (!state.expId || !state.selectedFile || state.savingFile) return;
    const text = state.cmView ? state.cmView.state.doc.toString() : state.content;
    state.savingFile = true;
    state.saveStatus = 'Saving…';
    syncSaveButton();

    try {
      const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox/file`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ path: state.selectedFile, content: text }),
      });
      state.content = text;
      state.dirty = false;
      if (res.synced_to_runner) {
        state.saveStatus = 'Saved & synced to OpenShell (--watch)';
        showBanner(`Saved ${state.selectedFile} and synced to running OpenShell Marimo.`);
      } else if (res.sync_warning) {
        state.saveStatus = 'Saved locally (OpenShell sync skipped)';
        showBanner(`Saved ${state.selectedFile} locally. OpenShell sync note: ${res.sync_warning}`);
      } else {
        state.saveStatus = 'Saved to sandbox lab';
        showBanner(`Saved ${state.selectedFile}.`);
      }
      return state.saveStatus;
    } catch (err) {
      state.saveStatus = `Save failed: ${err.message}`;
      showBanner(`Save failed: ${err.message}`, 'error');
      throw err;
    } finally {
      state.savingFile = false;
      syncSaveButton();
    }
  }

  function openCurrentFileInModal(relPath = state.selectedFile) {
    const cfg = state.sandbox?.config;
    if (!cfg?.workspace_dir || !relPath || typeof onOpenFile !== 'function') return;
    const absPath = joinSandboxPath(cfg.workspace_dir, relPath);
    const expId = state.expId;
    onOpenFile({
      path: absPath,
      label: `${relPath} (Marimo sandbox)`,
      editable: true,
      onSave: async (newContent) => {
        const res = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(expId)}/sandbox/file`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ path: relPath, content: newContent }),
        });
        if (state.expId === expId && state.selectedFile === relPath) {
          state.content = newContent;
          state.dirty = false;
          state.loadedFileKey = '';
          void loadFile(relPath, { force: true });
        }
        if (res.synced_to_runner) {
          showBanner(`Saved ${relPath} and synced to OpenShell Marimo.`);
          return 'Saved & synced to OpenShell (--watch)';
        }
        showBanner(`Saved ${relPath}.`);
        return 'Saved to sandbox lab';
      },
    });
  }

  async function handleStartOpenShell() {
    if (!state.expId || state.actionPending) return;
    state.actionPending = true;
    syncHeader();
    syncLivePane();
    try {
      const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox/start`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      state.sandbox = fresh;
      if (typeof onSandboxUpdated === 'function') onSandboxUpdated(fresh);
      selectTab('live');
      syncAll();
      showBanner('Building Docker image and starting isolated NVIDIA OpenShell Marimo sandbox…');
    } catch (err) {
      showBanner(`OpenShell start failed: ${err.message}`, 'error');
    } finally {
      state.actionPending = false;
      syncHeader();
      syncLivePane();
    }
  }

  async function handleStopOpenShell() {
    if (!state.expId || state.actionPending) return;
    state.actionPending = true;
    syncHeader();
    syncLivePane();
    try {
      const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox/stop`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      state.sandbox = fresh;
      if (typeof onSandboxUpdated === 'function') onSandboxUpdated(fresh);
      if (modalDialog?.open) modalDialog.close();
      syncAll();
      showBanner('Stopped OpenShell Marimo sandbox.');
    } catch (err) {
      showBanner(`OpenShell stop failed: ${err.message}`, 'error');
    } finally {
      state.actionPending = false;
      syncHeader();
      syncLivePane();
    }
  }

  async function handleProbeSandbox() {
    if (!state.expId) return;
    try {
      const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox`);
      state.sandbox = fresh;
      if (typeof onSandboxUpdated === 'function') onSandboxUpdated(fresh);
      syncAll();
      if (fresh?.marimo_reachable) {
        showBanner(`Connected to live Marimo on port ${fresh?.config?.marimo_port || 2718}.`);
      } else {
        showBanner(`Marimo is not listening on port ${fresh?.config?.marimo_port || 2718} yet.`);
      }
    } catch (err) {
      showBanner(`Probe failed: ${err.message}`, 'error');
    }
  }

  function syncHeader(onRefreshTemplate) {
    if (!headerEl || !state.sandbox) return;
    const sb = state.sandbox;
    const cfg = sb.config || {};
    const hub = getHubStatus?.();
    const canStart = Boolean(hub?.agent_launch_enabled) && Boolean(sb.openshell_installed) && Boolean(sb.docker_installed);
    const isRunning = Boolean(sb.marimo_reachable) || sb.runner_state === 'running';
    const isStarting = sb.runner_state === 'starting';
    const badge = runnerStateBadge(sb);

    const actions = [
      el(
        'button',
        {
          type: 'button',
          class: 'btn btn-quiet btn-xs',
          onClick: () => {
            selectTab('code');
            void loadFile(DEFAULT_NOTEBOOK_REL, { force: false });
          },
        },
        'Edit research_lab.py',
      ),
    ];

    if (isRunning || isStarting) {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-danger btn-xs',
            disabled: state.actionPending || !hub?.agent_launch_enabled,
            onClick: () => void handleStopOpenShell(),
          },
          state.actionPending ? 'Stopping…' : 'Stop OpenShell',
        ),
      );
    } else {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            disabled: state.actionPending || !canStart,
            title: canStart
              ? 'Build image and launch Marimo inside an isolated NVIDIA OpenShell container (ADR 0015)'
              : 'Requires --enable-agent-launch plus docker & openshell in PATH',
            onClick: () => void handleStartOpenShell(),
          },
          state.actionPending ? 'Starting…' : 'Start OpenShell Marimo',
        ),
      );
    }

    if (isLoopbackMarimoURL(cfg.marimo_url)) {
      actions.push(
        el(
          'a',
          {
            class: 'btn btn-quiet btn-xs',
            href: cfg.marimo_url,
            target: '_blank',
            rel: 'noopener noreferrer',
          },
          `Open :${cfg.marimo_port || 2718} ↗`,
        ),
      );
    }

    if (typeof onRefreshTemplate === 'function') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => void onRefreshTemplate(),
          },
          'Refresh template',
        ),
      );
    }

    headerEl.replaceChildren(
      el('div', { class: 'scout-plan-head-left' }, [
        el('h2', { class: 'section-heading' }, 'Implementation Sandbox (OpenShell + Marimo)'),
        el('span', { class: `pill ${badge.cls}` }, badge.label),
        el('span', { class: `pill ${sb.openshell_installed ? 'pill-ok' : 'pill-warn'}` }, sb.openshell_installed ? 'openshell ✓' : 'openshell: missing'),
        el('span', { class: `pill ${sb.docker_installed ? 'pill-ok' : 'pill-muted'}` }, sb.docker_installed ? 'docker ✓' : 'docker: missing'),
        el('span', { class: `pill ${sb.uv_installed ? 'pill-ok' : 'pill-muted'}` }, sb.uv_installed ? 'uv ✓' : 'uv: missing'),
      ]),
      el('div', { class: 'scout-wp-card-actions' }, actions),
    );
  }

  function syncFileControls() {
    const files = state.sandbox?.files || [];
    if (fileSelectEl) {
      fileSelectEl.replaceChildren(
        ...files.map((f) => el('option', { value: f, selected: f === state.selectedFile }, f)),
      );
      if (files.includes(state.selectedFile)) {
        fileSelectEl.value = state.selectedFile;
      }
    }

    if (fileChipsEl) {
      fileChipsEl.replaceChildren(
        ...files.map((f) =>
          el(
            'button',
            {
              type: 'button',
              class: `scout-sandbox-file-chip ${f === state.selectedFile ? 'is-active' : ''}`,
              'aria-pressed': String(f === state.selectedFile),
              onClick: () => void loadFile(f, { force: false }),
            },
            f,
          ),
        ),
      );
    }
  }

  function ensureLiveIframe(url) {
    if (!iframeEl) {
      iframeEl = el('iframe', {
        class: 'scout-marimo-iframe',
        title: 'Marimo Interactive Research Notebook',
        allow: 'clipboard-read; clipboard-write; fullscreen',
        referrerpolicy: 'no-referrer',
      });
    }
    if (state.iframeURL !== url) {
      state.iframeURL = url;
      iframeEl.src = url;
    }
    if (!state.expanded && liveStageEl && iframeEl.parentNode !== liveStageEl) {
      reparentPreservingState(liveStageEl, iframeEl);
    }
  }

  function syncLivePane() {
    if (!liveToolbarEl || !liveStageEl || !liveEmptyEl || !state.sandbox) return;
    const sb = state.sandbox;
    const cfg = sb.config || {};
    const url = isLoopbackMarimoURL(cfg.marimo_url) ? cfg.marimo_url : '';
    const reachable = Boolean(sb.marimo_reachable) && Boolean(url);
    const hub = getHubStatus?.();
    const canStart = Boolean(hub?.agent_launch_enabled) && Boolean(sb.openshell_installed) && Boolean(sb.docker_installed);

    if (tabButtons.live) {
      tabButtons.live.textContent = reachable
        ? `Live Marimo (:${cfg.marimo_port || 2718} ●)`
        : sb.runner_state === 'starting'
          ? 'Live Marimo (starting…)'
          : 'Live Marimo (iframe)';
    }

    if (reachable) {
      ensureLiveIframe(url);
      liveToolbarEl.hidden = false;
      liveStageEl.hidden = false;
      liveEmptyEl.hidden = true;

      liveToolbarEl.replaceChildren(
        el('div', { class: 'scout-marimo-toolbar-left' }, [
          el('span', { class: 'pill pill-ok' }, `Connected · ${url}`),
          el('span', { class: 'mono-meta' }, 'Edits saved in CodeMirror auto-sync via openshell upload + marimo --watch'),
        ]),
        el('div', { class: 'scout-marimo-toolbar-actions' }, [
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                if (iframeEl) {
                  iframeEl.src = url;
                }
              },
            },
            'Reload iframe',
          ),
          el(
            'button',
            {
              type: 'button',
              class: 'btn btn-primary btn-xs',
              onClick: () => expandIframeModal(),
            },
            state.expanded ? 'Expanded' : 'Expand fullscreen',
          ),
          el(
            'a',
            {
              class: 'btn btn-quiet btn-xs',
              href: url,
              target: '_blank',
              rel: 'noopener noreferrer',
            },
            'New tab ↗',
          ),
        ]),
      );

      if (state.expanded) {
        liveStageEl.replaceChildren(
          el('p', { class: 'mono-meta scout-marimo-expanded-note' }, 'Live Marimo is currently expanded in fullscreen dialog — close the dialog to dock it back here without reloading.'),
        );
      }
      return;
    }

    // Not reachable: detach iframe cleanly so we don't show a broken browser error frame.
    if (iframeEl && iframeEl.parentNode) {
      iframeEl.remove();
    }
    state.iframeURL = '';
    liveToolbarEl.hidden = true;
    liveStageEl.hidden = true;
    liveEmptyEl.hidden = false;

    const statusCopy = sb.runner_state === 'starting'
      ? 'Building Docker image and launching Marimo inside NVIDIA OpenShell… This panel polls automatically every 2 seconds.'
      : sb.runner_state === 'error'
        ? `OpenShell launch failed: ${sb.runner_error || 'check Docker / OpenShell gateway logs'}`
        : `No live Marimo server detected on ${url || '127.0.0.1:2718'}. Per ADR 0015, Marimo runs strictly inside an isolated NVIDIA OpenShell container (never directly on the host).`;

    liveEmptyEl.replaceChildren(
      el('p', { class: sb.runner_state === 'error' ? 'scout-marimo-err-text' : 'mono-meta' }, statusCopy),
      el('div', { class: 'scout-wp-card-actions' }, [
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            disabled: state.actionPending || sb.runner_state === 'starting' || !canStart,
            title: canStart
              ? 'Launch Marimo inside isolated NVIDIA OpenShell container'
              : 'Requires --enable-agent-launch plus docker & openshell in PATH',
            onClick: () => void handleStartOpenShell(),
          },
          sb.runner_state === 'starting' ? 'Starting OpenShell…' : 'Start OpenShell Marimo',
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => void handleProbeSandbox(),
          },
          'Check port again',
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => selectTab('code'),
          },
          'Edit in CodeMirror',
        ),
      ]),
      sb.commands?.create_cmd
        ? el('div', { class: 'scout-sandbox-cmd-row' }, [
            el('span', { class: 'scout-step-sublabel' }, 'Or run manually in terminal (NVIDIA OpenShell + Marimo --watch)'),
            el('div', { class: 'scout-sandbox-cmd-bar' }, [
              el('code', { class: 'scout-sandbox-cmd-code' }, sb.commands.create_cmd),
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  onClick: () => void copyText(sb.commands.create_cmd, 'Copied openshell sandbox create command.'),
                },
                'Copy',
              ),
            ]),
          ])
        : '',
    );
  }

  function syncOpsPane() {
    if (!opsBodyEl || !state.sandbox) return;
    const sb = state.sandbox;
    const cfg = sb.config || {};
    const cmds = sb.commands || {};

    const cmdRow = (label, value, toastMsg) =>
      value
        ? el('div', { class: 'scout-sandbox-cmd-row' }, [
            el('span', { class: 'scout-step-sublabel' }, label),
            el('div', { class: 'scout-sandbox-cmd-bar' }, [
              el('code', { class: 'scout-sandbox-cmd-code' }, value),
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  onClick: () => void copyText(value, toastMsg),
                },
                'Copy',
              ),
            ]),
          ])
        : '';

    const clickableFiles = (sb.files || []).map((f) =>
      el(
        'button',
        {
          type: 'button',
          class: 'scout-sandbox-file-chip',
          onClick: () => {
            selectTab('code');
            void loadFile(f, { force: false });
          },
        },
        f,
      ),
    );

    opsBodyEl.replaceChildren(
      el('p', { class: 'mono-meta' }, `Workspace: ${cfg.workspace_dir || ''}${cfg.image_tag ? ` · Image: ${cfg.image_tag}` : ''}`),
      clickableFiles.length > 0
        ? el('div', { class: 'scout-sandbox-files' }, clickableFiles)
        : '',
      cmdRow('Run Marimo in NVIDIA OpenShell container (isolated)', cmds.create_cmd, 'Copied openshell sandbox create command.'),
      cmdRow('1. Build local Docker image', cmds.build_image_cmd, 'Copied docker build command.'),
      cmdRow('Forward Marimo port', cmds.forward_cmd, 'Copied openshell forward command.'),
      cmdRow('Upload edited notebook to running sandbox', cmds.upload_notebook_cmd, 'Copied openshell sandbox upload command.'),
      cmdRow('Connect sandbox shell', cmds.connect_cmd, 'Copied openshell connect command.'),
      cmdRow('Stop sandbox & port forward', cmds.stop_cmd, 'Copied openshell stop command.'),
      cmdRow('Validate policy (offline)', cmds.policy_lint_cmd, 'Copied openshell policy lint command.'),
      sb.policy_preview
        ? el('div', { class: 'scout-sandbox-policy' }, [
            el('span', { class: 'scout-step-sublabel' }, 'openshell-policy.yaml (Landlock + default-deny egress)'),
            el(
              'pre',
              { class: 'md-pre', role: 'region', 'aria-label': 'OpenShell Policy YAML', tabindex: '0' },
              el('code', { class: 'language-yaml' }, sb.policy_preview),
            ),
          ])
        : '',
    );
  }

  let latestRefreshTemplate = null;

  function syncAll() {
    syncHeader(latestRefreshTemplate);
    syncFileControls();
    syncSaveButton();
    syncLivePane();
    syncOpsPane();
    scheduleStartupPoll();
  }

  return {
    mount(host, exp, sandbox, { onRefreshTemplate }) {
      if (!host) return;
      ensureDOM();
      latestRefreshTemplate = onRefreshTemplate;

      const expChanged = state.expId !== exp.id;
      state.expId = exp.id;
      state.exp = exp;
      state.sandbox = sandbox;

      if (expChanged) {
        clearPoll();
        if (modalDialog?.open) modalDialog.close();
        state.selectedFile = DEFAULT_NOTEBOOK_REL;
        state.loadedFileKey = '';
        state.dirty = false;
        state.saveStatus = '';
        state.iframeURL = '';
        if (iframeEl && iframeEl.parentNode) iframeEl.remove();
        destroyInlineCM();
      }

      if (rootEl.parentNode !== host) {
        host.replaceChildren(rootEl);
      }

      syncAll();

      if (state.activeTab === 'code') {
        void ensureFileLoaded();
      }
    },

    unmount() {
      clearPoll();
      if (modalDialog?.open) modalDialog.close();
    },

    pausePolling() {
      clearPoll();
    },
  };
}
