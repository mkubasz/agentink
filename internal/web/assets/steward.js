/* AgentInk — Estate Steward controller facade.
 * Orchestrates state, popover/FAB chrome, config loading, and agent turns,
 * delegating i18n to steward/i18n.js, chat rendering to steward/chat-sheet.js,
 * and the Profile dialog to steward/profile-dialog.js.
 */

import {
  StewardPermissions,
  runStewardTurn,
} from '/assets/steward-agent.js';
import {
  buildEstateContextSnapshot,
  buildStewardSystemPrompt,
  createStewardTools,
  describeStewardTool,
  isStewardWriteTool,
} from '/assets/steward-tools.js';
import {
  DEFAULT_STEWARD_NAME,
  LANG_STORAGE_KEY,
  PERM_STORAGE_KEY,
  STEWARD_I18N,
  applyPanelI18n,
  hydrateLanguage,
  hydratePermissionMode,
  normalizeStewardLanguage,
  persistLanguage,
} from '/assets/steward/i18n.js';
import { createStewardChatSheet } from '/assets/steward/chat-sheet.js';
import { createStewardProfileDialog } from '/assets/steward/profile-dialog.js';
import { createStewardVizStudio } from '/assets/steward/viz-modal.js';
import { uiEl } from '/assets/ui-primitives.js';

export { normalizeStewardLanguage };

/**
 * Safely appends renderMarkdown() output (Node[] or single Node) to a container.
 */
export function appendRenderedMarkdown(container, rendered) {
  if (!container || rendered === null || rendered === undefined) return;
  if (Array.isArray(rendered)) {
    for (const item of rendered) {
      if (item instanceof Node) {
        container.appendChild(item);
      } else if (typeof item === 'string' || typeof item === 'number') {
        container.appendChild(document.createTextNode(String(item)));
      }
    }
    return;
  }
  if (rendered instanceof Node) {
    container.appendChild(rendered);
    return;
  }
  if (typeof rendered === 'string' || typeof rendered === 'number') {
    container.appendChild(document.createTextNode(String(rendered)));
  }
}

function hasPopoverSupport() {
  return Object.hasOwn(HTMLElement.prototype, 'popover');
}

export function newStewardSessionId() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `tab-${crypto.randomUUID()}`;
  }
  return `tab-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`;
}

export function createStewardController(host) {
  const state = {
    config: null,
    language: hydrateLanguage('en'),
    activeProfileTab: 'steward',
    selectedProviderId: '',
    selectedModel: '',
    selectedEffort: null,
    sessionId: newStewardSessionId(),
    sessionBootstrapped: false,
    busy: false,
    abortController: null,
    testResultByProvider: new Map(),
    stewardTestResult: null,
    profileStatusMessage: '',
    profileFormDraft: null,
    items: [],
    chatHistory: [],
    streamingText: '',
    streamingThinking: '',
    activeToolCards: new Map(),
    includeActiveTab: true,
    attachments: [],
    decisionFocus: null,
    dockWide: false,
    dockWidth: 390,
  };

  let chatSheet = null;
  let profileDialog = null;
  let vizStudio = null;

  const permissions = new StewardPermissions(hydratePermissionMode('ask'), () => {
    chatSheet?.renderSheetMessages();
    chatSheet?.renderSheetHeaderControls();
  });

  const tools = createStewardTools(host);
  const toolsByName = new Map(tools.map((t) => [t.name, t]));

  const closedSessionIds = new Set();

  function closeSessionOnHub(oldId, { keepalive = false } = {}) {
    if (!oldId || closedSessionIds.has(oldId)) return;
    closedSessionIds.add(oldId);
    const url = `/v1/steward/sessions/${encodeURIComponent(oldId)}/close`;
    if (keepalive) {
      try {
        if (typeof fetch === 'function') {
          void fetch(url, {
            method: 'POST',
            keepalive: true,
            headers: { 'Content-Type': 'application/json' },
            body: '{}',
          }).catch(() => {});
          return;
        }
      } catch {
        // Fall through to sendBeacon JSON Blob fallback below.
      }
      if (typeof navigator !== 'undefined' && typeof navigator.sendBeacon === 'function' && typeof Blob !== 'undefined') {
        try {
          navigator.sendBeacon(url, new Blob(['{}'], { type: 'application/json' }));
        } catch {
          // Best-effort tab unload close.
        }
      }
      return;
    }
    if (typeof fetch === 'function') {
      void fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      }).catch(() => {});
    }
  }

  function rotateSession({ closeOld = true } = {}) {
    const oldId = state.sessionId;
    state.sessionId = newStewardSessionId();
    state.sessionBootstrapped = false;
    if (closeOld && oldId) {
      closeSessionOnHub(oldId, { keepalive: false });
    }
  }

  function tr() {
    return STEWARD_I18N[state.language] || STEWARD_I18N.en;
  }

  function stewardName() {
    const raw = String(state.config?.name ?? '').trim();
    return raw || DEFAULT_STEWARD_NAME;
  }

  function getSheetEl() { return document.getElementById('steward-sheet'); }
  function getFabEl() { return document.getElementById('steward-fab'); }

  function isSheetOpen() {
    const sheet = getSheetEl();
    if (!sheet) return false;
    return hasPopoverSupport() ? sheet.matches(':popover-open') : sheet.open;
  }

  function applyDockWidth(px) {
    const clamped = Math.max(320, Math.min(680, Math.round(px)));
    state.dockWidth = clamped;
    document.documentElement.style.setProperty('--steward-w', `${clamped}px`);
  }

  function syncDockWorkspaceState() {
    const open = isSheetOpen();
    const ws = document.getElementById('app-workspace');
    if (ws) ws.classList.toggle('is-steward-open', open);
    document.body.classList.toggle('is-steward-open', open);
    const topBtn = document.getElementById('steward-topbar-btn');
    if (topBtn) {
      topBtn.classList.toggle('is-open', open);
      topBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
    }
    const zenBtn = document.getElementById('zen-steward-btn');
    if (zenBtn) {
      zenBtn.classList.toggle('is-active', open);
      zenBtn.setAttribute('aria-pressed', open ? 'true' : 'false');
    }
    if (open && window.innerWidth < 1560 && typeof host.onDockOpenedNarrow === 'function') {
      host.onDockOpenedNarrow();
    }
  }

  function openSheet() {
    const sheet = getSheetEl();
    if (!sheet) return;
    /* Close any open modal <dialog> so #steward-sheet is never trapped behind an inert top-layer modal. */
    for (const dlg of document.querySelectorAll('dialog[open]')) {
      if (dlg !== sheet) dlg.close();
    }
    applyDockWidth(state.dockWidth);
    if (hasPopoverSupport()) {
      if (!sheet.matches(':popover-open')) sheet.showPopover();
    } else if (!sheet.open) {
      sheet.show();
    }
    syncFabState();
    syncDockWorkspaceState();
    renderContextTray();
    document.getElementById('steward-input')?.focus();
  }

  function closeSheet() {
    const sheet = getSheetEl();
    if (!sheet) return;
    if (hasPopoverSupport()) {
      if (sheet.matches(':popover-open')) sheet.hidePopover();
    } else if (sheet.open) {
      sheet.close();
    }
    syncFabState();
    syncDockWorkspaceState();
  }

  function toggleSheet() {
    if (isSheetOpen()) closeSheet();
    else openSheet();
  }

  function syncFabState() {
    const fab = getFabEl();
    if (!fab) return;
    const name = stewardName();
    // Single entry point lives in topbar (#steward-topbar-btn); keep legacy FAB hidden.
    fab.hidden = true;
    fab.lang = state.language;
    fab.title = `${name} (⌘. / Ctrl+.)`;
    fab.setAttribute('aria-expanded', isSheetOpen() ? 'true' : 'false');
    const nameEl = document.getElementById('steward-fab-label');
    if (nameEl) nameEl.textContent = name;
  }

  function syncLocalizedChrome() {
    const t = tr();
    const name = stewardName();

    const profileBtn = document.getElementById('profile-btn');
    if (profileBtn) profileBtn.title = t.profileBtnTitle;

    const profileDlg = profileDialog?.getProfileDialogEl();
    if (profileDlg) profileDlg.lang = state.language;

    const profileDesc = document.getElementById('profile-dialog-desc');
    if (profileDesc) profileDesc.textContent = t.profileSubtitle;

    const sheet = getSheetEl();
    if (sheet) sheet.lang = state.language;

    const titleEl = document.getElementById('steward-sheet-title');
    if (titleEl) titleEl.textContent = name;

    const clearBtn = document.getElementById('steward-clear-btn');
    if (clearBtn) {
      clearBtn.title = t.sheetClearTitle;
      clearBtn.setAttribute('aria-label', t.sheetClearTitle);
    }

    const closeBtn = document.getElementById('steward-close-btn');
    if (closeBtn) {
      closeBtn.textContent = '✕';
      closeBtn.title = `${t.sheetCloseBtn} (⌘.)`;
      closeBtn.setAttribute('aria-label', t.sheetCloseAria(name));
    }

    const messagesEl = document.getElementById('steward-messages');
    if (messagesEl) messagesEl.setAttribute('aria-label', t.sheetMessagesAria(name));

    const inputLabel = document.getElementById('steward-input-label');
    if (inputLabel) inputLabel.textContent = t.sheetInputLabel(name);

    const inputEl = document.getElementById('steward-input');
    if (inputEl) inputEl.placeholder = t.sheetInputPlaceholder(name);

    const sendBtn = document.getElementById('steward-send-btn');
    if (sendBtn) sendBtn.textContent = t.sheetSendBtn;

    const stopBtn = document.getElementById('steward-stop-btn');
    if (stopBtn) stopBtn.textContent = t.sheetStopBtn;

    syncFabState();
  }

  function applyLanguage(nextLang) {
    state.language = normalizeStewardLanguage(nextLang);
    persistLanguage(state.language);
    applyPanelI18n(state.language);
    syncLocalizedChrome();
    chatSheet.renderSheetHeaderControls();
    chatSheet.renderSheetMessages();
    if (profileDialog.getProfileDialogEl()?.open) {
      profileDialog.renderProfileTabs();
      profileDialog.renderProfileBody();
    }
  }

  async function selectPanelLanguage(nextLang) {
    const normalized = normalizeStewardLanguage(nextLang);
    if (profileDialog.getProfileDialogEl()?.open && state.activeProfileTab === 'steward') {
      const enabledEl = document.getElementById('prof-st-enabled');
      const nameEl = document.getElementById('prof-st-name');
      const provEl = document.getElementById('prof-st-provider');
      const permEl = document.getElementById('prof-st-perm');
      const maxIterEl = document.getElementById('prof-st-max-iter');
      const tempEl = document.getElementById('prof-st-temp');
      const promptEl = document.getElementById('prof-st-prompt');
      if (nameEl) {
        state.profileFormDraft = {
          enabled: Boolean(enabledEl?.checked),
          name: nameEl.value,
          active_provider: provEl?.value ?? state.config?.active_provider,
          permission_mode: permEl?.value ?? state.config?.permission_mode,
          max_iterations: maxIterEl?.value ?? String(state.config?.max_iterations || 15),
          temperature: tempEl?.value ?? String(state.config?.temperature ?? 0.2),
          system_prompt: promptEl?.value ?? '',
        };
      }
    }
    applyLanguage(normalized);
    try {
      const updated = await host.apiFetch('/v1/steward/config', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ language: normalized }),
      });
      state.config = updated;
    } catch {
      // Keep localStorage preference when hub is unavailable.
    }
  }

  function getProvider(id) {
    if (!state.config || !Array.isArray(state.config.providers)) return null;
    return state.config.providers.find((p) => p.id === id) || null;
  }

  function activeProviderObj() {
    return getProvider(state.selectedProviderId || state.config?.active_provider || '') || state.config?.providers?.[0] || null;
  }

  async function loadConfig() {
    try {
      const data = await host.apiFetch('/v1/steward/config');
      state.config = data;
      let savedLocalLang = null;
      try {
        savedLocalLang = window.localStorage.getItem(LANG_STORAGE_KEY);
      } catch {
        savedLocalLang = null;
      }
      if (savedLocalLang === 'en' || savedLocalLang === 'pl') {
        state.language = savedLocalLang;
      } else if (data.language) {
        state.language = normalizeStewardLanguage(data.language);
        persistLanguage(state.language);
      }
      if (!state.selectedProviderId || !getProvider(state.selectedProviderId)) {
        state.selectedProviderId = data.active_provider || data.providers?.[0]?.id || '';
      }
      const prov = activeProviderObj();
      if (!state.selectedModel && prov) state.selectedModel = prov.model || '';
      if (state.selectedEffort === null && prov) state.selectedEffort = prov.effort || '';
      if (!window.localStorage.getItem(PERM_STORAGE_KEY) && data.permission_mode) {
        permissions.setMode(data.permission_mode);
      }
      applyPanelI18n(state.language);
      syncLocalizedChrome();
      chatSheet.renderSheetHeaderControls();
      chatSheet.renderSheetMessages();
      if (profileDialog.getProfileDialogEl()?.open) {
        profileDialog.renderProfileTabs();
        profileDialog.renderProfileBody();
      }
    } catch {
      // Hub may be restarting; keep UI usable.
    }
  }

  function handleTurnEvent(ev) {
    if (ev.type === 'text_delta') {
      state.streamingText += ev.text;
      chatSheet.renderSheetMessages();
    } else if (ev.type === 'thinking_delta') {
      state.streamingThinking += ev.text;
      chatSheet.renderSheetMessages();
    } else if (ev.type === 'assistant_message') {
      const committed = (ev.text || state.streamingText).trim();
      state.streamingText = '';
      state.streamingThinking = '';
      if (committed) {
        state.items.push({ kind: 'assistant', id: `a_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`, text: committed });
      }
      chatSheet.renderSheetMessages();
    } else if (ev.type === 'tool_start') {
      const card = {
        kind: 'tool',
        id: `t_${ev.call.id}`,
        callId: ev.call.id,
        toolName: ev.call.name,
        summary: ev.summary,
        args: ev.call.arguments,
        status: 'trying',
        result: undefined,
      };
      state.activeToolCards.set(ev.call.id, card);
      state.items.push(card);
      chatSheet.renderSheetMessages();
    } else if (ev.type === 'tool_result') {
      let card = state.activeToolCards.get(ev.call.id);
      if (!card) {
        card = {
          kind: 'tool',
          id: `t_${ev.call.id}`,
          callId: ev.call.id,
          toolName: ev.call.name,
          summary: ev.summary,
          args: ev.call.arguments,
        };
        state.activeToolCards.set(ev.call.id, card);
        state.items.push(card);
      }
      card.status = ev.result?.success ? 'success' : 'error';
      card.declined = Boolean(ev.result?.declined);
      card.result = ev.result;
      chatSheet.renderSheetMessages();
    } else if (ev.type === 'error') {
      state.streamingText = '';
      state.streamingThinking = '';
      const t = tr();
      let msg = ev.error;
      if (ev.status === 429) msg = t.sessionLimitErr || ev.error;
      else if (ev.status === 409 && !msg) msg = t.sessionBusyErr || ev.error;
      state.items.push({ kind: 'error', id: `e_${Date.now()}`, text: msg });
      chatSheet.renderSheetMessages();
    }
  }

  function activeTabContextChip() {
    const snap = host.getEstateSnapshot ? host.getEstateSnapshot() : {};
    if (snap.zenMode && snap.activeZenMission) {
      const zm = snap.activeZenMission;
      const profile = zm.profile || 'agent';
      const project = zm.project || (state.language === 'pl' ? 'globalna' : 'global');
      const st = zm.state || zm.status || 'active';
      const pending = Array.isArray(zm.pending_decisions) ? zm.pending_decisions : [];
      const pendingSummary = pending.length
        ? `${pending.length} (${pending.map((d) => d.question_id || d.title).filter(Boolean).join(', ')})`
        : '0';
      return {
        label: `Zen: ${profile} · ${project} (${st})`,
        promptNote: `[Active UI Tab Context] Zen Mode — mission_id: ${zm.mission_id}, profile: ${profile}, project: ${project}, state: ${st}${zm.latest_command ? `, latest_command: ${zm.latest_command}` : ''}, pending_decisions: ${pendingSummary}.`,
      };
    }
    if (snap.zenMode) {
      const proj = snap.projectFilter || (state.language === 'pl' ? 'wszystkie projekty' : 'all projects');
      return {
        label: `Zen: ${proj}`,
        promptNote: `[Active UI Tab Context] Zen Mode (no active agent tab), Project filter: ${proj}, Open questions: ${snap.openQuestions ?? 0}, Active missions: ${snap.activeMissions ?? 0}.`,
      };
    }
    const view = snap.activeView || 'village';
    const proj = snap.projectFilter || (state.language === 'pl' ? 'wszystkie projekty' : 'all projects');
    const prefix = tr().ctxTabPrefix || 'Tab';
    return {
      label: `${prefix}: ${view} (${proj})`,
      promptNote: `[Active UI Tab Context] View: ${view}, Project filter: ${proj}, Open questions: ${snap.openQuestions ?? 0}, Active missions: ${snap.activeMissions ?? 0}.`,
    };
  }

  function renderContextTray() {
    const tray = document.getElementById('steward-context-tray');
    const promptsBar = document.getElementById('steward-decision-prompts');
    if (tray) {
      const chips = [];
      if (state.includeActiveTab) {
        const tab = activeTabContextChip();
        chips.push(
          uiEl(
            'span',
            { className: 'ctx-chip is-tab' },
            uiEl('span', { textContent: tab.label }),
            uiEl('button', {
              type: 'button',
              className: 'ctx-chip-x',
              'aria-label': 'Detach active tab context',
              textContent: '×',
              onClick: () => {
                state.includeActiveTab = false;
                renderContextTray();
              },
            }),
          ),
        );
      }

      for (const att of state.attachments) {
        chips.push(
          uiEl(
            'span',
            { className: `ctx-chip is-${att.kind || 'file'}` },
            uiEl('span', { textContent: att.label }),
            uiEl('button', {
              type: 'button',
              className: 'ctx-chip-x',
              'aria-label': `Remove ${att.label}`,
              textContent: '×',
              onClick: () => {
                state.attachments = state.attachments.filter((x) => x.id !== att.id);
                if (state.decisionFocus?.id === att.id) state.decisionFocus = null;
                renderContextTray();
              },
            }),
          ),
        );
      }

      tray.hidden = chips.length === 0;
      tray.replaceChildren(...chips);
    }

    if (promptsBar) {
      const df = state.decisionFocus;
      if (!df) {
        promptsBar.hidden = true;
        promptsBar.replaceChildren();
      } else {
        promptsBar.hidden = false;
        const t = tr();
        const quickQs = [
          {
            label: t.quickDecisionSimilar || 'Similar past decisions?',
            prompt: `Check if we already made similar or conflicting decisions to "${df.title}" (${df.question_id || df.id}) across the project history and ADRs.`,
          },
          {
            label: t.quickDecisionExplain || 'Explain options & risks',
            prompt: `Explain "${df.title}" in plain language, compare the trade-offs and risks, and tell me what I should verify before choosing an option.`,
          },
          {
            label: t.quickDecisionGraph || 'Open Knowledge Graph',
            viz: true,
          },
        ];
        promptsBar.replaceChildren(
          ...quickQs.map((q) =>
            uiEl('button', {
              type: 'button',
              className: 'steward-chip',
              textContent: q.label,
              onClick: () => {
                if (q.viz) {
                  vizStudio?.open({ mode: 'graph', title: `Graph: ${df.title}` });
                } else {
                  void sendMessage(q.prompt);
                }
              },
            }),
          ),
        );
      }
    }
  }

  async function addFilesToContext(fileList) {
    const files = [...(fileList || [])];
    for (const f of files.slice(0, 8)) {
      const isText = /^(text\/|application\/(json|xml|yaml|javascript|x-yaml))/.test(f.type) ||
        /\.(md|txt|json|csv|go|js|ts|py|ya?ml|html|css|sql|log)$/i.test(f.name);
      let content = '';
      if (isText && f.size <= 120_000) {
        try {
          content = await f.text();
        } catch {
          content = '';
        }
      }
      const kind = f.type.startsWith('image/') ? 'image' : f.type === 'application/pdf' || /\.pdf$/i.test(f.name) ? 'pdf' : 'file';
      const kb = Math.max(1, Math.round(f.size / 1024));
      state.attachments.push({
        id: `att-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 5)}`,
        kind,
        label: `${f.name} (${kb} KB)`,
        content: content
          ? `[Attached ${kind}: ${f.name} (${kb} KB)]\n\`\`\`\n${content.slice(0, 4500)}\n\`\`\``
          : `[Attached ${kind}: ${f.name} (${kb} KB, type: ${f.type || 'binary'})]`,
      });
    }
    renderContextTray();
  }

  function askAboutDecision(q) {
    if (!q) return;
    const id = `dec-${q.question_id || q.id || Date.now().toString(36)}`;
    const title = q.title || q.question_id || 'Decision';
    const existing = state.attachments.find((a) => a.id === id);
    if (!existing) {
      const prefix = tr().ctxDecisionPrefix || 'Decision';
      state.attachments.push({
        id,
        kind: 'decision',
        label: `${prefix}: ${title.slice(0, 34)}`,
        content: `[Attached Decision Context]\nID: ${q.question_id || q.id || ''}\nTitle: ${title}\nProject: ${q.project || ''}\nSpec: ${q.spec_id || ''}\nStatus: ${q.status || ''}${q.words ? `\nSaved answer: ${q.words}` : ''}`,
      });
    }
    state.decisionFocus = { id, question_id: q.question_id || q.id, title };
    openSheet();
    renderContextTray();
  }

  function askAboutOrder(ord) {
    if (!ord) return;
    const id = `ord-${ord.id}`;
    if (!state.attachments.some((a) => a.id === id)) {
      const prefix = tr().ctxOrderPrefix || 'Order';
      state.attachments.push({
        id,
        kind: 'decision',
        label: `${prefix}: ${ord.name.slice(0, 30)}`,
        content: `[Attached Prompt Order: ${ord.name} (${ord.version}, score ${ord.score}%)]\n${ord.prompt}`,
      });
    }
    openSheet();
    renderContextTray();
    const input = document.getElementById('steward-input');
    if (input && !input.value.trim()) {
      input.value = `Critique the "${ord.name}" prompt template and suggest a higher-scoring mutation.`;
      input.focus();
    }
  }

  async function sendMessage(rawText) {
    const text = String(rawText ?? '').trim();
    if (!text || state.busy) return;

    const contextBlocks = [];
    if (state.includeActiveTab) contextBlocks.push(activeTabContextChip().promptNote);
    for (const att of state.attachments) {
      if (att.content) contextBlocks.push(att.content);
    }
    const taskWithContext = contextBlocks.length
      ? `${contextBlocks.join('\n\n')}\n\n[Owner Request]\n${text}`
      : text;

    const input = document.getElementById('steward-input');
    if (input) input.value = '';

    state.items.push({ kind: 'user', id: `u_${Date.now()}`, text });
    state.streamingText = '';
    state.streamingThinking = '';
    state.busy = true;
    state.abortController = new AbortController();
    chatSheet.syncComposerBusyState();
    chatSheet.renderSheetMessages();

    const active = activeProviderObj();
    const historySnapshot = state.chatHistory.slice(-16);
    const turnSessionId = state.sessionId;
    const turnBootstrapped = state.sessionBootstrapped;

    try {
      const result = await runStewardTurn({
        sessionId: turnSessionId,
        bootstrapped: turnBootstrapped,
        onBootstrapped: (val) => {
          if (state.sessionId === turnSessionId) {
            state.sessionBootstrapped = Boolean(val);
          }
        },
        task: taskWithContext,
        history: historySnapshot,
        systemPrompt: buildStewardSystemPrompt(state.language),
        contextSnapshot: buildEstateContextSnapshot(host),
        tools,
        providerId: active?.id || '',
        model: state.selectedModel || active?.model || '',
        effort: state.selectedEffort !== null ? state.selectedEffort : (active?.effort || ''),
        temperature: state.config?.temperature ?? 0.2,
        maxIterations: state.config?.max_iterations || 15,
        permissions,
        isWriteTool: isStewardWriteTool,
        describeTool: describeStewardTool,
        signal: state.abortController.signal,
        executeTool: async (call) => {
          const def = toolsByName.get(call.name);
          if (!def) return { success: false, error: `Unknown tool: ${call.name}` };
          return def.execute(call.arguments || {});
        },
        onEvent: handleTurnEvent,
      });

      if (result.stopped !== 'error' && result.stopped !== 'aborted') {
        state.chatHistory.push({ role: 'user', content: text });
        if (result.finalText) {
          state.chatHistory.push({ role: 'assistant', content: result.finalText });
          vizStudio?.setCanvasMarkdown(result.finalText, 'Steward Analysis');
          if (/(?:^|[^\p{L}\p{N}_])(graf|graph|diagram|wizualiz|visualiz)/iu.test(text)) {
            vizStudio?.open({ mode: /```mermaid/i.test(result.finalText) ? 'canvas' : 'graph', title: text.slice(0, 60), markdown: result.finalText });
          }
        }
      }
      if (result.stopped === 'budget') {
        state.items.push({ kind: 'error', id: `b_${Date.now()}`, text: tr().budgetErr });
      } else if (result.stopped === 'no-progress') {
        state.items.push({ kind: 'error', id: `np_${Date.now()}`, text: tr().noProgressErr });
      }
    } finally {
      state.busy = false;
      state.abortController = null;
      state.streamingText = '';
      state.streamingThinking = '';
      chatSheet.syncComposerBusyState();
      chatSheet.renderSheetMessages();
    }
  }

  function abortActiveTurn() {
    permissions.cancelPending();
    if (state.abortController) state.abortController.abort();
  }

  function stopRun() {
    abortActiveTurn();
    rotateSession({ closeOld: true });
  }

  function clearChat() {
    abortActiveTurn();
    rotateSession({ closeOld: true });
    permissions.resetConversation();
    state.items = [];
    state.chatHistory = [];
    state.activeToolCards.clear();
    state.streamingText = '';
    state.streamingThinking = '';
    chatSheet.renderSheetMessages();
  }

  vizStudio = createStewardVizStudio({
    host,
    appendRenderedMarkdown,
    onRefine: (text, mode) => {
      openSheet();
      void sendMessage(`[Refine ${mode} visualization] ${text}`);
    },
    onAttachToChat: (chip) => {
      state.attachments.push(chip);
      openSheet();
      renderContextTray();
    },
  });

  chatSheet = createStewardChatSheet({
    state,
    host,
    permissions,
    tr,
    stewardName,
    getProvider,
    activeProviderObj,
    appendRenderedMarkdown,
    openProfileDialog: (tab) => profileDialog.openProfileDialog(tab),
    sendMessage,
    openVizStudio: (opts) => vizStudio.open(opts),
    renderContextTray,
    onSessionConfigChange: () => rotateSession({ closeOld: true }),
  });

  profileDialog = createStewardProfileDialog({
    state,
    host,
    permissions,
    tr,
    activeProviderObj,
    applyLanguage,
    syncLocalizedChrome,
    renderSheetHeaderControls: () => chatSheet.renderSheetHeaderControls(),
    renderSheetMessages: () => chatSheet.renderSheetMessages(),
    loadConfig,
  });

  function bindEvents() {
    document.getElementById('profile-btn')?.addEventListener('click', () => profileDialog.openProfileDialog('steward'));
    document.getElementById('steward-fab')?.addEventListener('click', () => toggleSheet());
    document.getElementById('steward-topbar-btn')?.addEventListener('click', () => toggleSheet());
    getSheetEl()?.addEventListener('toggle', () => {
      syncFabState();
      syncDockWorkspaceState();
    });
    for (const btn of document.querySelectorAll('[data-panel-lang]')) {
      btn.addEventListener('click', () => void selectPanelLanguage(btn.dataset.panelLang || 'en'));
    }
    applyPanelI18n(state.language);
    document.getElementById('steward-close-btn')?.addEventListener('click', () => closeSheet());
    document.getElementById('steward-clear-btn')?.addEventListener('click', () => clearChat());
    document.getElementById('steward-stop-btn')?.addEventListener('click', () => stopRun());
    document.getElementById('steward-viz-open-btn')?.addEventListener('click', () => vizStudio.open({ mode: 'graph' }));

    document.getElementById('steward-wide-btn')?.addEventListener('click', (e) => {
      state.dockWide = !state.dockWide;
      applyDockWidth(state.dockWide ? 540 : 390);
      e.currentTarget.setAttribute('aria-pressed', String(state.dockWide));
    });

    const resizeHandle = document.getElementById('steward-resize-handle');
    if (resizeHandle) {
      let dragging = false;
      resizeHandle.addEventListener('pointerdown', (e) => {
        dragging = true;
        resizeHandle.setPointerCapture(e.pointerId);
        e.preventDefault();
      });
      resizeHandle.addEventListener('pointermove', (e) => {
        if (!dragging) return;
        applyDockWidth(window.innerWidth - e.clientX);
      });
      const stopDrag = () => { dragging = false; };
      resizeHandle.addEventListener('pointerup', stopDrag);
      resizeHandle.addEventListener('pointercancel', stopDrag);
    }

    const addBtn = document.getElementById('steward-add-context-btn');
    const addMenu = document.getElementById('steward-add-menu');
    const fileInput = document.getElementById('steward-file-input');
    addBtn?.addEventListener('click', (e) => {
      e.stopPropagation();
      if (!addMenu) return;
      addMenu.hidden = !addMenu.hidden;
      addBtn.setAttribute('aria-expanded', String(!addMenu.hidden));
    });
    document.addEventListener('click', (e) => {
      if (!addMenu || addMenu.hidden) return;
      if (!addMenu.contains(e.target) && e.target !== addBtn) {
        addMenu.hidden = true;
        addBtn?.setAttribute('aria-expanded', 'false');
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && addMenu && !addMenu.hidden) {
        addMenu.hidden = true;
        addBtn?.setAttribute('aria-expanded', 'false');
      }
    });
    for (const item of document.querySelectorAll('[data-steward-add]')) {
      item.addEventListener('click', () => {
        const act = item.dataset.stewardAdd;
        if (addMenu) addMenu.hidden = true;
        addBtn?.setAttribute('aria-expanded', 'false');
        if (act === 'file') fileInput?.click();
        else if (act === 'tab') {
          state.includeActiveTab = true;
          renderContextTray();
        } else if (act === 'viz') {
          vizStudio.open({ mode: 'graph' });
        }
      });
    }
    fileInput?.addEventListener('change', (e) => {
      void addFilesToContext(e.currentTarget.files);
      e.currentTarget.value = '';
    });

    const form = document.getElementById('steward-form');
    form?.addEventListener('dragover', (e) => {
      e.preventDefault();
      form.classList.add('is-dragover');
    });
    form?.addEventListener('dragleave', () => form.classList.remove('is-dragover'));
    form?.addEventListener('drop', (e) => {
      e.preventDefault();
      form.classList.remove('is-dragover');
      if (e.dataTransfer?.files?.length) void addFilesToContext(e.dataTransfer.files);
    });
    const input = document.getElementById('steward-input');
    input?.addEventListener('paste', (e) => {
      const files = e.clipboardData?.files;
      if (files && files.length > 0) void addFilesToContext(files);
    });
    vizStudio.bindEvents();
    form?.addEventListener('submit', (e) => {
      e.preventDefault();
      void sendMessage(input?.value || '');
    });

    input?.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        void sendMessage(input.value);
      }
    });

    // Global shortcut: Cmd/Ctrl+. toggles Estate Steward sheet.
    document.addEventListener('keydown', (e) => {
      if ((e.metaKey || e.ctrlKey) && e.key === '.') {
        e.preventDefault();
        if (state.config?.enabled !== false) toggleSheet();
      }
    });

    // Close warm CLI session when the browser tab unloads or reloads (keeping drawer hide warm).
    const handleTabUnload = () => {
      closeSessionOnHub(state.sessionId, { keepalive: true });
    };
    window.addEventListener('pagehide', handleTabUnload);
    window.addEventListener('beforeunload', handleTabUnload);

    syncLocalizedChrome();
    chatSheet.renderSheetMessages();
    void loadConfig();
  }

  return {
    bindEvents,
    loadConfig,
    openProfileDialog: (tab) => profileDialog.openProfileDialog(tab),
    openSheet,
    closeSheet,
    toggleSheet,
    isOpen: isSheetOpen,
    askAboutDecision,
    askAboutOrder,
    refreshContextTray: renderContextTray,
    refreshContextChip: renderContextTray,
    openVizStudio: (opts) => vizStudio.open(opts),
    getSessionId: () => state.sessionId,
    isSessionBootstrapped: () => state.sessionBootstrapped,
    stopRun,
    clearChat,
    sendMessage,
  };
}
