/* Scout Marimo sandbox helpers, loopback URL validation, startup polling,
   and HTTP API calls (start, stop, probe, read/write sandbox files). */

export const DEFAULT_NOTEBOOK_REL = 'notebooks/research_lab.py';
const STARTUP_POLL_MS = 2000;

export function reparentPreservingState(targetParent, node) {
  if (!targetParent || !node) return;
  if (node.parentNode === targetParent) return;
  if ('moveBefore' in Element.prototype && node.isConnected && targetParent.isConnected) {
    targetParent.moveBefore(node, null);
  } else {
    targetParent.insertBefore(node, null);
  }
}

export function joinSandboxPath(workspaceDir, relPath) {
  const base = String(workspaceDir || '').replace(/\/+$/, '');
  const rel = String(relPath || '').replace(/^\/+/, '');
  return base && rel ? `${base}/${rel}` : '';
}

export function isLoopbackMarimoURL(raw) {
  try {
    const u = new URL(String(raw || ''));
    return u.protocol === 'http:' && (u.hostname === '127.0.0.1' || u.hostname === 'localhost');
  } catch {
    return false;
  }
}

export function runnerStateBadge(sb) {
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

export function createMarimoSandboxClient(ctx) {
  const { state, apiFetch, showBanner, onSandboxUpdated, onSynced, onSelectTab, onCloseModal } = ctx;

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
        onSynced();
        if (fresh?.marimo_reachable && state.activeTab !== 'live') {
          showBanner(`OpenShell Marimo is live on port ${fresh?.config?.marimo_port || 2718}.`);
        }
      } catch {
        scheduleStartupPoll();
      }
    }, STARTUP_POLL_MS);
  }

  async function saveSandboxFile(expId, relPath, content) {
    return apiFetch(`/v1/scout/expeditions/${encodeURIComponent(expId)}/sandbox/file`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path: relPath, content }),
    });
  }

  async function startOpenShell() {
    if (!state.expId || state.actionPending) return;
    state.actionPending = true;
    onSynced({ headerAndLiveOnly: true });
    try {
      const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox/start`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      state.sandbox = fresh;
      if (typeof onSandboxUpdated === 'function') onSandboxUpdated(fresh);
      onSelectTab('live');
      onSynced();
      showBanner('Building Docker image and starting isolated NVIDIA OpenShell Marimo sandbox…');
    } catch (err) {
      showBanner(`OpenShell start failed: ${err.message}`, 'error');
    } finally {
      state.actionPending = false;
      onSynced({ headerAndLiveOnly: true });
    }
  }

  async function stopOpenShell() {
    if (!state.expId || state.actionPending) return;
    state.actionPending = true;
    onSynced({ headerAndLiveOnly: true });
    try {
      const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox/stop`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      state.sandbox = fresh;
      if (typeof onSandboxUpdated === 'function') onSandboxUpdated(fresh);
      onCloseModal();
      onSynced();
      showBanner('Stopped OpenShell Marimo sandbox.');
    } catch (err) {
      showBanner(`OpenShell stop failed: ${err.message}`, 'error');
    } finally {
      state.actionPending = false;
      onSynced({ headerAndLiveOnly: true });
    }
  }

  async function probeSandbox() {
    if (!state.expId) return;
    try {
      const fresh = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(state.expId)}/sandbox`);
      state.sandbox = fresh;
      if (typeof onSandboxUpdated === 'function') onSandboxUpdated(fresh);
      onSynced();
      if (fresh?.marimo_reachable) {
        showBanner(`Connected to live Marimo on port ${fresh?.config?.marimo_port || 2718}.`);
      } else {
        showBanner(`Marimo is not listening on port ${fresh?.config?.marimo_port || 2718} yet.`);
      }
    } catch (err) {
      showBanner(`Probe failed: ${err.message}`, 'error');
    }
  }

  return {
    clearPoll,
    scheduleStartupPoll,
    saveSandboxFile,
    startOpenShell,
    stopOpenShell,
    probeSandbox,
  };
}
