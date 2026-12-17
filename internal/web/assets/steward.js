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
  PERM_STORAGE_KEY,
  STEWARD_I18N,
  hydrateLanguage,
  hydratePermissionMode,
  normalizeStewardLanguage,
  persistLanguage,
} from '/assets/steward/i18n.js';
import { createStewardChatSheet } from '/assets/steward/chat-sheet.js';
import { createStewardProfileDialog } from '/assets/steward/profile-dialog.js';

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

export function createStewardController(host) {
  const state = {
    config: null,
    language: hydrateLanguage('en'),
    activeProfileTab: 'steward',
    selectedProviderId: '',
    selectedModel: '',
    selectedEffort: null,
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
  };

  let chatSheet = null;
  let profileDialog = null;

  const permissions = new StewardPermissions(hydratePermissionMode('ask'), () => {
    chatSheet?.renderSheetMessages();
    chatSheet?.renderSheetHeaderControls();
  });

  const tools = createStewardTools(host);
  const toolsByName = new Map(tools.map((t) => [t.name, t]));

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

  function openSheet() {
    const sheet = getSheetEl();
    if (!sheet) return;
    if (hasPopoverSupport()) {
      if (!sheet.matches(':popover-open')) sheet.showPopover();
    } else if (!sheet.open) {
      sheet.show();
    }
    syncFabState();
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
  }

  function toggleSheet() {
    if (isSheetOpen()) closeSheet();
    else openSheet();
  }

  function syncFabState() {
    const fab = getFabEl();
    if (!fab) return;
    const enabled = state.config ? state.config.enabled !== false : true;
    const name = stewardName();
    fab.hidden = !enabled;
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

    const settingsBtn = document.getElementById('steward-settings-btn');
    if (settingsBtn) {
      settingsBtn.textContent = t.sheetSettingsBtn;
      settingsBtn.title = t.sheetSettingsTitle;
    }

    const clearBtn = document.getElementById('steward-clear-btn');
    if (clearBtn) {
      clearBtn.textContent = t.sheetClearBtn;
      clearBtn.title = t.sheetClearTitle;
    }

    const closeBtn = document.getElementById('steward-close-btn');
    if (closeBtn) {
      closeBtn.textContent = t.sheetCloseBtn;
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
    syncLocalizedChrome();
    chatSheet.renderSheetHeaderControls();
    chatSheet.renderSheetMessages();
    if (profileDialog.getProfileDialogEl()?.open) {
      profileDialog.renderProfileTabs();
      profileDialog.renderProfileBody();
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
      if (data.language) {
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
      state.items.push({ kind: 'error', id: `e_${Date.now()}`, text: ev.error });
      chatSheet.renderSheetMessages();
    }
  }

  async function sendMessage(rawText) {
    const text = String(rawText ?? '').trim();
    if (!text || state.busy) return;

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

    try {
      const result = await runStewardTurn({
        task: text,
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

  function stopRun() {
    permissions.cancelPending();
    if (state.abortController) state.abortController.abort();
  }

  function clearChat() {
    stopRun();
    permissions.resetConversation();
    state.items = [];
    state.chatHistory = [];
    state.activeToolCards.clear();
    state.streamingText = '';
    state.streamingThinking = '';
    chatSheet.renderSheetMessages();
  }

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
    document.getElementById('steward-close-btn')?.addEventListener('click', () => closeSheet());
    document.getElementById('steward-settings-btn')?.addEventListener('click', () => profileDialog.openProfileDialog('steward'));
    document.getElementById('steward-clear-btn')?.addEventListener('click', () => clearChat());
    document.getElementById('steward-stop-btn')?.addEventListener('click', () => stopRun());

    const form = document.getElementById('steward-form');
    const input = document.getElementById('steward-input');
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
  };
}
