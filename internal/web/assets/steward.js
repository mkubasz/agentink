/* AgentInk — Estate Steward Slide-Over Sheet &
 * AgentInk Profile Dialog (shadcn-style composable UI, safe DOM nodes, strict CSP).
 */

import {
  ShadAlert,
  ShadBadge,
  ShadCard,
  ShadCollapsible,
  ShadSegmented,
  uiEl,
} from '/assets/ui-primitives.js';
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

const PERM_STORAGE_KEY = 'agentink-steward-perm-mode';
const LANG_STORAGE_KEY = 'agentink-steward-lang';
const DEFAULT_STEWARD_NAME = 'Estate Steward';
const LIVE_PING_TIMEOUT_MS = 50_000;

export function normalizeStewardLanguage(raw) {
  return String(raw ?? '').trim().toLowerCase() === 'pl' ? 'pl' : 'en';
}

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

const STEWARD_I18N = {
  en: {
    profileSubtitle: 'Configure Estate Steward, language, agnostic AI providers (CLI & HTTP API), and agent profiles.',
    profileBtnTitle: 'AgentInk Profile & Estate Steward settings',
    tabSteward: 'Estate Steward',
    tabProviders: 'AI Providers',
    tabHub: 'CLI Profiles & Hub',
    loadingProfile: 'Loading AgentInk profile…',
    enableLabel: 'Enable Estate Steward in AgentInk panel (shortcut ⌘. / Ctrl+.)',
    assistantName: 'Assistant name',
    languageLabel: 'Language (English / Polski)',
    languageHint: 'Controls Estate Steward & Profile UI language and preferred assistant replies.',
    activeProvider: 'Active AI Provider',
    defaultPermMode: 'Default permission mode',
    permAskOpt: 'Ask — confirm mutations in chat',
    permAutoOpt: 'Autonomous — run mutations immediately',
    maxIterLabel: 'Tool iteration limit (MaxTurns)',
    tempLabel: 'Temperature (HTTP API)',
    extraPromptLabel: 'Additional owner system instructions',
    extraPromptPlaceholder: 'Optional owner instructions for Estate Steward (e.g. style, default project, preferences)…',
    testConnection: 'Test Connection',
    livePing: 'Live Ping',
    livePingTitle: 'Send a tiny test prompt to the selected provider',
    testingConnection: 'Checking connection…',
    sendingPing: 'Sending test prompt (ping)…',
    testingTitle: 'Testing…',
    connectionOk: (ms) => `Connection OK (${ms} ms)`,
    testFailed: 'Test failed',
    saveProfile: 'Save Profile',
    savedProfile: 'Saved Estate Steward profile in <data>/steward.json (0600).',
    saveError: (msg) => `Save failed: ${msg}`,
    providersNote: 'Provider configs and API keys are stored locally only in <data>/steward.json (chmod 0600). Each CLI provider can use its own config directory (~/.claude, ~/.codex, ~/.gemini).',
    localCliHeading: 'Local CLI Providers (lightweight CLI models)',
    httpApiHeading: 'HTTP API Providers (OpenRouter, Cloudflare, Gemini, OpenAI, Ollama)',
    addCustomHeading: '+ Add Custom AI Provider (CLI or OpenAI-compat)',
    fieldId: 'ID (slug)',
    fieldName: 'Name',
    fieldType: 'Type',
    fieldEndpoint: 'Base URL / Binary',
    fieldModel: 'Model',
    fieldModelCheap: 'Model (lightweight / cheap)',
    fieldKeyOrDir: 'API Key / Config Folder',
    fieldBinary: 'Binary',
    fieldConfigDir: 'Config Folder (CLAUDE_CONFIG_DIR / CODEX_HOME / …)',
    fieldEffort: 'Effort',
    fieldSettingsFile: 'Settings JSON file (optional)',
    fieldExtraArgs: 'Extra args',
    fieldBaseUrl: 'Base URL (OpenAI-compat)',
    fieldApiKey: 'API Key / Token',
    fieldAccountId: 'Account ID (Cloudflare)',
    apiKeySaved: (hint) => `Saved (${hint}) — leave blank to keep`,
    apiKeyPlaceholder: 'Paste API key (chmod 0600)',
    presets: 'Presets:',
    setActive: 'Set as active',
    activeBadge: 'Active',
    testBtn: 'Test',
    saveBtn: 'Save',
    deleteBtn: 'Delete',
    addProviderBtn: 'Add Provider',
    checking: 'Checking…',
    errorTitle: 'Error',
    customIdPlaceholder: 'e.g. groq-fast or my-cli',
    customLabelPlaceholder: 'Display name',
    customEndpointPlaceholder: 'Base URL (HTTP) or binary name (CLI)',
    customModelPlaceholder: 'Default lightweight model',
    customKeyPlaceholder: 'API Key (HTTP) or Config Dir (CLI)',
    noHubStatus: 'Hub status unavailable.',
    hubStatusTitle: 'AgentInk Hub Status',
    operatorProfilesHeading: 'Operator Mission CLI Profiles (profiles.json)',
    sheetSettingsBtn: 'Profile',
    sheetSettingsTitle: 'Estate Steward settings in AgentInk Profile',
    sheetClearBtn: 'Clear',
    sheetClearTitle: 'Clear conversation',
    sheetCloseBtn: 'Close',
    sheetCloseAria: (name) => `Close ${name}`,
    sheetMessagesAria: (name) => `${name} conversation`,
    sheetInputLabel: (name) => `Ask ${name}`,
    sheetInputPlaceholder: (name) => `Ask ${name} or issue a command…`,
    sheetSendBtn: 'Send',
    sheetStopBtn: 'Stop',
    permAskShort: 'Ask',
    permAskTitle: 'Ask for approval before mutating AgentInk state',
    permAutoShort: 'Auto',
    permAutoTitle: 'Run mutating API tools automatically',
    cliReady: 'CLI Ready',
    apiReady: 'API Ready',
    setupNeeded: 'Setup needed',
    noProvider: 'No provider',
    configureHint: 'Configure a provider in Profile to start.',
    composerHint: (label, model) => `${label} · ${model} · Enter to send · ⌘.`,
    welcomeTitle: 'Welcome to the estate.',
    welcomeSub: (name) => `${name} reads and organizes projects, specs, Inbox, plans, missions, and Scout expeditions via the AgentInk API. In Ask mode, every mutation requires your approval.`,
    needsSetupFallback: 'needs configuration',
    setupDesc: 'Open AgentInk Profile to choose a working CLI (e.g. Claude Haiku / Antigravity) or add an API key (OpenRouter / Cloudflare).',
    openProfileBtn: 'Open Profile',
    roleYou: 'You',
    roleWriting: (name) => `${name} · writing…`,
    working: (name) => `${name} is working…`,
    stewardError: (name) => `${name} Error`,
    thinkingLabel: 'Thinking…',
    liveBadge: 'live',
    toolArgs: 'Arguments',
    toolResult: 'Result',
    toolExecuting: 'Executing tool call…',
    approveTitle: 'Approve write action?',
    approveBtn: 'Approve',
    allowChatBtn: 'Allow for chat',
    denyBtn: 'Deny',
    budgetErr: 'Reached the turn limit (MaxIterations) in a single reply.',
    noProgressErr: 'Stopped loop — no progress after 3 iterations.',
    quickPrompts: [
      { label: 'Frequent decisions', prompt: 'Which decisions do I make most often? Analyze areas, tags, recurring themes, and how often I pick the recommended option.' },
      { label: 'Estate summary', prompt: 'Check hub status, open Inbox questions, active missions, and specs. Give me a brief estate summary.' },
      { label: 'What is in Inbox?', prompt: 'List all open questions in the Inbox and highlight priorities.' },
      { label: 'Active missions', prompt: 'Which agent missions or Scout expeditions are currently active or waiting for a decision?' },
    ],
  },
  pl: {
    profileSubtitle: 'Konfiguracja Estate Steward, języka, agnostycznych AI Providerów (CLI i HTTP API) oraz profili agentów.',
    profileBtnTitle: 'Profil AgentInk i ustawienia Estate Steward',
    tabSteward: 'Estate Steward',
    tabProviders: 'Providerzy AI',
    tabHub: 'Profile CLI i Hub',
    loadingProfile: 'Ładowanie profilu AgentInk…',
    enableLabel: 'Włącz Estate Steward w panelu AgentInk (skrót ⌘. / Ctrl+.)',
    assistantName: 'Nazwa asystenta',
    languageLabel: 'Język (English / Polski)',
    languageHint: 'Ustawia język interfejsu Estate Steward i Profilu oraz domyślny język odpowiedzi.',
    activeProvider: 'Aktywny AI Provider',
    defaultPermMode: 'Domyślny tryb uprawnień',
    permAskOpt: 'Ask — potwierdzaj mutacje w czacie',
    permAutoOpt: 'Autonomous — wykonuj mutacje od razu',
    maxIterLabel: 'Limit iteracji tooli (MaxTurns)',
    tempLabel: 'Temperature (HTTP API)',
    extraPromptLabel: 'Dodatkowe instrukcje systemowe właściciela',
    extraPromptPlaceholder: 'Opcjonalne instrukcje właściciela dla Estate Steward (np. skrótowy styl, domyślny projekt)…',
    testConnection: 'Testuj połączenie',
    livePing: 'Live Ping',
    livePingTitle: 'Wyślij krótkie testowe zapytanie do wybranego providera',
    testingConnection: 'Sprawdzam połączenie…',
    sendingPing: 'Wysyłam testowe zapytanie (ping)…',
    testingTitle: 'Testowanie…',
    connectionOk: (ms) => `Połączenie OK (${ms} ms)`,
    testFailed: 'Test nieudany',
    saveProfile: 'Zapisz Profil',
    savedProfile: 'Zapisano profil Estate Steward w <data>/steward.json (0600).',
    saveError: (msg) => `Błąd zapisu: ${msg}`,
    providersNote: 'Konfiguracja providerów i kluczy API zapisuje się wyłącznie lokalnie w <data>/steward.json (chmod 0600). Każdy provider CLI może mieć własny folder ustawień (~/.claude, ~/.codex, ~/.gemini).',
    localCliHeading: 'Local CLI Providers (tanie modele CLI)',
    httpApiHeading: 'HTTP API Providers (OpenRouter, Cloudflare, Gemini, OpenAI, Ollama)',
    addCustomHeading: '+ Dodaj własnego AI Providera (CLI lub OpenAI-compat)',
    fieldId: 'ID (slug)',
    fieldName: 'Nazwa',
    fieldType: 'Typ',
    fieldEndpoint: 'Base URL / Binary',
    fieldModel: 'Model',
    fieldModelCheap: 'Model (lekki/tani)',
    fieldKeyOrDir: 'API Key / Config Folder',
    fieldBinary: 'Binarka',
    fieldConfigDir: 'Folder konfiguracji (CLAUDE_CONFIG_DIR / CODEX_HOME / …)',
    fieldEffort: 'Effort',
    fieldSettingsFile: 'Plik Settings JSON (opcjonalnie)',
    fieldExtraArgs: 'Dodatkowe argumenty',
    fieldBaseUrl: 'Base URL (OpenAI-compat)',
    fieldApiKey: 'Klucz API / Token',
    fieldAccountId: 'Account ID (Cloudflare)',
    apiKeySaved: (hint) => `Zapisany (${hint}) — zostaw puste aby zachować`,
    apiKeyPlaceholder: 'Wklej klucz API (chmod 0600)',
    presets: 'Presety:',
    setActive: 'Ustaw jako aktywny',
    activeBadge: 'Aktywny',
    testBtn: 'Test',
    saveBtn: 'Zapisz',
    deleteBtn: 'Usuń',
    addProviderBtn: 'Dodaj Providera',
    checking: 'Sprawdzam…',
    errorTitle: 'Błąd',
    customIdPlaceholder: 'np. groq-fast lub my-cli',
    customLabelPlaceholder: 'Nazwa wyświetlana',
    customEndpointPlaceholder: 'Base URL (HTTP) lub nazwa binarki (CLI)',
    customModelPlaceholder: 'Domyślny lekki model',
    customKeyPlaceholder: 'API Key (HTTP) lub Config Dir (CLI)',
    noHubStatus: 'Brak danych statusu huba.',
    hubStatusTitle: 'Status AgentInk Hub',
    operatorProfilesHeading: 'Profile CLI misji operatora (profiles.json)',
    sheetSettingsBtn: 'Profil',
    sheetSettingsTitle: 'Ustawienia Estate Steward w Profilu AgentInk',
    sheetClearBtn: 'Wyczyść',
    sheetClearTitle: 'Wyczyść rozmowę',
    sheetCloseBtn: 'Zamknij',
    sheetCloseAria: (name) => `Zamknij ${name}`,
    sheetMessagesAria: (name) => `Rozmowa z ${name}`,
    sheetInputLabel: (name) => `Zapytaj ${name}`,
    sheetInputPlaceholder: (name) => `Zapytaj ${name} lub wydaj polecenie…`,
    sheetSendBtn: 'Wyślij',
    sheetStopBtn: 'Stop',
    permAskShort: 'Ask',
    permAskTitle: 'Pytaj o zgodę przed zmianą stanu AgentInk',
    permAutoShort: 'Auto',
    permAutoTitle: 'Wykonuj narzędzia zapisu automatycznie',
    cliReady: 'CLI gotowe',
    apiReady: 'API gotowe',
    setupNeeded: 'Wymaga konfiguracji',
    noProvider: 'Brak providera',
    configureHint: 'Skonfiguruj providera w Profilu, aby rozpocząć.',
    composerHint: (label, model) => `${label} · ${model} · Enter aby wysłać · ⌘.`,
    welcomeTitle: 'Witaj we włościach.',
    welcomeSub: (name) => `${name} czyta i porządkuje projekty, spece, Inbox, plany, misje i wyprawy Scout przez API AgentInk. W trybie Ask każda mutacja wymaga Twojej zgody.`,
    needsSetupFallback: 'wymaga konfiguracji',
    setupDesc: 'Otwórz Profil AgentInk, aby wybrać działający CLI (np. Claude Haiku / Antigravity) lub dodać klucz API (OpenRouter / Cloudflare).',
    openProfileBtn: 'Otwórz Profil',
    roleYou: 'Ty',
    roleWriting: (name) => `${name} · piszę…`,
    working: (name) => `${name} pracuje…`,
    stewardError: (name) => `Błąd ${name}`,
    thinkingLabel: 'Myślenie…',
    liveBadge: 'na żywo',
    toolArgs: 'Argumenty',
    toolResult: 'Wynik',
    toolExecuting: 'Wywołuję narzędzie…',
    approveTitle: 'Zatwierdzić akcję zapisu?',
    approveBtn: 'Zatwierdź',
    allowChatBtn: 'Zezwól w czacie',
    denyBtn: 'Odrzuć',
    budgetErr: 'Osiągnięto limit tur (MaxIterations) w jednej odpowiedzi.',
    noProgressErr: 'Zatrzymano pętlę — brak postępu po 3 iteracjach.',
    quickPrompts: [
      { label: 'Najczęstsze decyzje', prompt: 'Jakie decyzje które podejmowałem najczęściej się pojawiają? Przeanalizuj obszary, tagi, powtarzające się tematy i to jak często wybieram rekomendowaną opcję.' },
      { label: 'Podsumuj stan włości', prompt: 'Sprawdź status huba, otwarte pytania w Inboxie, aktywne misje i spece. Podaj krótkie podsumowanie stanu włości.' },
      { label: 'Co czeka w Inboxie?', prompt: 'Wylistuj wszystkie otwarte pytania w Inboxie i wskaż priorytety.' },
      { label: 'Aktywne misje', prompt: 'Jakie misje agentów lub wyprawy Scout są obecnie aktywne albo czekają na decyzję?' },
    ],
  },
};

function hydratePermissionMode(fallback = 'ask') {
  try {
    const saved = window.localStorage.getItem(PERM_STORAGE_KEY);
    if (saved === 'ask' || saved === 'autonomous') return saved;
  } catch {
    // ignore storage errors
  }
  return fallback === 'autonomous' ? 'autonomous' : 'ask';
}

function persistPermissionMode(mode) {
  try {
    window.localStorage.setItem(PERM_STORAGE_KEY, mode);
  } catch {
    // ignore storage errors
  }
}

function hydrateLanguage(fallback = 'en') {
  try {
    const saved = window.localStorage.getItem(LANG_STORAGE_KEY);
    if (saved === 'en' || saved === 'pl') return saved;
  } catch {
    // ignore storage errors
  }
  return normalizeStewardLanguage(fallback);
}

function persistLanguage(lang) {
  try {
    window.localStorage.setItem(LANG_STORAGE_KEY, normalizeStewardLanguage(lang));
  } catch {
    // ignore storage errors
  }
}

function hasPopoverSupport() {
  return Object.hasOwn(HTMLElement.prototype, 'popover');
}

export function createStewardController(host) {
  let config = null;
  let language = hydrateLanguage('en');
  let activeProfileTab = 'steward';
  let selectedProviderId = '';
  let selectedModel = '';
  let selectedEffort = '';
  let busy = false;
  let abortController = null;
  let testResultByProvider = new Map();
  let stewardTestResult = null;
  let profileStatusMessage = '';
  let profileFormDraft = null;

  // Display items: { kind: 'user'|'assistant'|'tool'|'error', id, ... }
  let items = [];
  let chatHistory = []; // Normalized StewardMessage[] passed to LLM across turns
  let streamingText = '';
  let streamingThinking = '';
  let activeToolCards = new Map(); // callId -> item object

  const permissions = new StewardPermissions(hydratePermissionMode('ask'), () => {
    renderSheetMessages();
    renderSheetHeaderControls();
  });

  const tools = createStewardTools(host);
  const toolsByName = new Map(tools.map((t) => [t.name, t]));

  function tr() {
    return STEWARD_I18N[language] || STEWARD_I18N.en;
  }

  function stewardName() {
    const raw = String(config?.name ?? '').trim();
    return raw || DEFAULT_STEWARD_NAME;
  }

  function getSheetEl() { return document.getElementById('steward-sheet'); }
  function getProfileDialogEl() { return document.getElementById('profile-dialog'); }
  function getFabEl() { return document.getElementById('steward-fab'); }

  function isSheetOpen() {
    const sheet = getSheetEl();
    if (!sheet) return false;
    if (hasPopoverSupport()) {
      return sheet.matches(':popover-open');
    }
    return sheet.open;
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
    const enabled = config ? config.enabled !== false : true;
    const name = stewardName();
    fab.hidden = !enabled;
    fab.lang = language;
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

    const profileDlg = getProfileDialogEl();
    if (profileDlg) profileDlg.lang = language;

    const profileDesc = document.getElementById('profile-dialog-desc');
    if (profileDesc) profileDesc.textContent = t.profileSubtitle;

    const sheet = getSheetEl();
    if (sheet) sheet.lang = language;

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
    language = normalizeStewardLanguage(nextLang);
    persistLanguage(language);
    syncLocalizedChrome();
    renderSheetHeaderControls();
    renderSheetMessages();
    if (getProfileDialogEl()?.open) {
      renderProfileTabs();
      renderProfileBody();
    }
  }

  function getProvider(id) {
    if (!config || !Array.isArray(config.providers)) return null;
    return config.providers.find((p) => p.id === id) || null;
  }

  function activeProviderObj() {
    return getProvider(selectedProviderId || config?.active_provider || '') || config?.providers?.[0] || null;
  }

  async function loadConfig() {
    try {
      const data = await host.apiFetch('/v1/steward/config');
      config = data;
      if (data.language) {
        language = normalizeStewardLanguage(data.language);
        persistLanguage(language);
      }
      if (!selectedProviderId || !getProvider(selectedProviderId)) {
        selectedProviderId = data.active_provider || data.providers?.[0]?.id || '';
      }
      const prov = activeProviderObj();
      if (!selectedModel && prov) selectedModel = prov.model || '';
      if (!selectedEffort && prov) selectedEffort = prov.effort || '';
      if (!window.localStorage.getItem(PERM_STORAGE_KEY) && data.permission_mode) {
        permissions.setMode(data.permission_mode);
      }
      syncLocalizedChrome();
      renderSheetHeaderControls();
      renderSheetMessages();
      if (getProfileDialogEl()?.open) {
        renderProfileTabs();
        renderProfileBody();
      }
    } catch {
      // Hub may be restarting; keep UI usable.
    }
  }

  function renderSheetHeaderControls() {
    const bar = document.getElementById('steward-quick-bar');
    if (!bar) return;

    const t = tr();
    const providers = (config?.providers || []).filter((p) => p.enabled);
    const active = activeProviderObj();

    const providerSelect = uiEl('select', {
      id: 'steward-quick-provider',
      className: 'select-compact steward-quick-select',
      'aria-label': t.activeProvider,
      onChange: (e) => {
        selectedProviderId = e.target.value;
        const p = getProvider(selectedProviderId);
        selectedModel = p?.model || '';
        selectedEffort = p?.effort || '';
        renderSheetHeaderControls();
      },
    });
    for (const p of providers) {
      const opt = uiEl('option', {
        value: p.id,
        textContent: `${p.kind === 'cli' ? 'CLI' : 'API'} · ${p.label}`,
      });
      if (p.id === (active?.id || '')) opt.selected = true;
      providerSelect.appendChild(opt);
    }

    const modelList = active?.models?.length ? active.models : (active?.model ? [active.model] : []);
    const modelSelect = uiEl('select', {
      id: 'steward-quick-model',
      className: 'select-compact steward-quick-model',
      'aria-label': t.fieldModel,
      onChange: (e) => {
        selectedModel = e.target.value;
        renderSheetFooterHint();
      },
    });
    const seenModels = new Set();
    for (const m of [selectedModel, ...modelList]) {
      if (!m || seenModels.has(m)) continue;
      seenModels.add(m);
      const opt = uiEl('option', { value: m, textContent: m });
      if (m === selectedModel) opt.selected = true;
      modelSelect.appendChild(opt);
    }

    const permSeg = ShadSegmented({
      ariaLabel: t.defaultPermMode,
      compact: true,
      value: permissions.mode,
      options: [
        { value: 'ask', label: t.permAskShort, title: t.permAskTitle },
        { value: 'autonomous', label: t.permAutoShort, title: t.permAutoTitle },
      ],
      onChange: (mode) => {
        permissions.setMode(mode);
        persistPermissionMode(mode);
      },
    });

    const statusBadge = active
      ? ShadBadge({
          label: active.available ? (active.kind === 'cli' ? t.cliReady : t.apiReady) : t.setupNeeded,
          variant: active.available ? 'success' : 'warning',
          title: active.status_hint || '',
        })
      : ShadBadge({ label: t.noProvider, variant: 'warning' });

    bar.replaceChildren(
      uiEl('div', { className: 'steward-quick-row' }, providerSelect, modelSelect),
      uiEl('div', { className: 'steward-quick-row steward-quick-meta' }, permSeg, statusBadge),
    );
    renderSheetFooterHint();
  }

  function renderSheetFooterHint() {
    const hint = document.getElementById('steward-composer-hint');
    if (!hint) return;
    const t = tr();
    const active = activeProviderObj();
    if (!active) {
      hint.textContent = t.configureHint;
      return;
    }
    const modelLabel = selectedModel || active.model || 'default';
    hint.textContent = t.composerHint(active.label, modelLabel);
  }

  function formatToolJSON(obj) {
    try {
      return JSON.stringify(obj, null, 2);
    } catch {
      return String(obj);
    }
  }

  function renderToolCard(item) {
    const t = tr();
    const approval = permissions.recordFor(item.callId);
    const awaitingApproval = approval && approval.outcome === null;

    let statusLabel = 'running';
    let badgeVariant = 'agent';
    if (awaitingApproval) {
      statusLabel = 'approval';
      badgeVariant = 'warning';
    } else if (item.status === 'success') {
      statusLabel = 'ok';
      badgeVariant = 'success';
    } else if (item.status === 'error') {
      statusLabel = item.declined ? 'declined' : 'failed';
      badgeVariant = 'destructive';
    }

    const detailNodes = [];
    if (item.args && Object.keys(item.args).length > 0) {
      detailNodes.push(uiEl('div', { className: 'steward-tool-section-label', textContent: t.toolArgs }));
      detailNodes.push(uiEl('pre', { className: 'steward-tool-pre', textContent: formatToolJSON(item.args) }));
    }
    if (item.result !== undefined) {
      detailNodes.push(uiEl('div', { className: 'steward-tool-section-label', textContent: t.toolResult }));
      detailNodes.push(uiEl('pre', { className: 'steward-tool-pre', textContent: formatToolJSON(item.result) }));
    }
    if (!detailNodes.length) {
      detailNodes.push(uiEl('p', { className: 'mono-meta', textContent: t.toolExecuting }));
    }

    const collapsible = ShadCollapsible({
      label: item.summary || item.toolName,
      meta: item.toolName,
      statusBadge: ShadBadge({ label: statusLabel, variant: badgeVariant }),
      content: uiEl('div', { className: 'steward-tool-detail-body' }, ...detailNodes),
      defaultOpen: item.status === 'error',
      className: `steward-tool-card is-${item.status}`,
    });

    if (!awaitingApproval) return collapsible;

    const approvalBox = ShadAlert({
      variant: 'warning',
      title: t.approveTitle,
      description: approval.summary,
      actions: uiEl(
        'div',
        { className: 'steward-approval-btns' },
        uiEl('button', {
          type: 'button',
          className: 'btn btn-primary btn-xs',
          textContent: t.approveBtn,
          onClick: () => permissions.approve(item.callId),
        }),
        uiEl('button', {
          type: 'button',
          className: 'btn btn-quiet btn-xs',
          textContent: t.allowChatBtn,
          onClick: () => permissions.allowForConversation(item.callId),
        }),
        uiEl('button', {
          type: 'button',
          className: 'btn btn-quiet btn-xs steward-btn-danger',
          textContent: t.denyBtn,
          onClick: () => permissions.deny(item.callId),
        }),
      ),
    });

    return uiEl('div', { className: 'steward-tool-wrap' }, collapsible, approvalBox);
  }

  function renderSheetMessages() {
    const list = document.getElementById('steward-messages');
    if (!list) return;

    const t = tr();
    const name = stewardName();
    const nodes = [];
    const active = activeProviderObj();

    if (items.length === 0 && !streamingText && !streamingThinking) {
      const setupWarn = active && !active.available
        ? ShadAlert({
            variant: 'warning',
            title: `${active.label}: ${active.status_hint || t.needsSetupFallback}`,
            description: t.setupDesc,
            actions: uiEl('button', {
              type: 'button',
              className: 'btn btn-primary btn-xs',
              textContent: t.openProfileBtn,
              onClick: () => openProfileDialog('providers'),
            }),
          })
        : null;

      const chips = uiEl(
        'div',
        { className: 'steward-chips' },
        ...t.quickPrompts.map((qp) =>
          uiEl('button', {
            type: 'button',
            className: 'steward-chip',
            textContent: qp.label,
            onClick: () => void sendMessage(qp.prompt),
          }),
        ),
      );

      nodes.push(
        uiEl(
          'div',
          { className: 'steward-welcome' },
          uiEl('p', { className: 'steward-welcome-title', textContent: t.welcomeTitle }),
          uiEl('p', {
            className: 'steward-welcome-sub',
            textContent: t.welcomeSub(name),
          }),
          setupWarn,
          chips,
        ),
      );
    }

    for (const item of items) {
      if (item.kind === 'user') {
        nodes.push(
          uiEl(
            'div',
            { className: 'steward-msg steward-msg-user' },
            uiEl('div', { className: 'steward-msg-role', textContent: t.roleYou }),
            uiEl('div', { className: 'steward-msg-body', textContent: item.text }),
          ),
        );
      } else if (item.kind === 'assistant') {
        const body = uiEl('div', { className: 'steward-msg-body md-prose' });
        appendRenderedMarkdown(body, host.renderMarkdown(item.text));
        nodes.push(
          uiEl(
            'div',
            { className: 'steward-msg steward-msg-assistant' },
            uiEl('div', { className: 'steward-msg-role', textContent: name }),
            body,
          ),
        );
      } else if (item.kind === 'tool') {
        nodes.push(renderToolCard(item));
      } else if (item.kind === 'error') {
        nodes.push(ShadAlert({ variant: 'destructive', title: t.stewardError(name), description: item.text }));
      }
    }

    if (streamingThinking) {
      nodes.push(
        ShadCollapsible({
          label: t.thinkingLabel,
          statusBadge: ShadBadge({ label: t.liveBadge, variant: 'agent' }),
          content: uiEl('pre', { className: 'steward-thinking-pre', textContent: streamingThinking }),
          defaultOpen: false,
          className: 'steward-thinking-card',
        }),
      );
    }

    if (streamingText) {
      const body = uiEl('div', { className: 'steward-msg-body md-prose' });
      appendRenderedMarkdown(body, host.renderMarkdown(streamingText));
      nodes.push(
        uiEl(
          'div',
          { className: 'steward-msg steward-msg-assistant is-streaming' },
          uiEl('div', { className: 'steward-msg-role', textContent: t.roleWriting(name) }),
          body,
        ),
      );
    } else if (busy) {
      nodes.push(
        uiEl(
          'div',
          { className: 'steward-loading', role: 'status', 'aria-live': 'polite' },
          uiEl('span', { className: 'steward-dot' }),
          uiEl('span', { className: 'steward-dot' }),
          uiEl('span', { className: 'steward-dot' }),
          uiEl('span', { className: 'mono-meta', textContent: t.working(name) }),
        ),
      );
    }

    list.replaceChildren(...nodes);
    list.scrollTop = list.scrollHeight;
  }

  function syncComposerBusyState() {
    const input = document.getElementById('steward-input');
    const sendBtn = document.getElementById('steward-send-btn');
    const stopBtn = document.getElementById('steward-stop-btn');
    if (input) input.disabled = busy;
    if (sendBtn) sendBtn.hidden = busy;
    if (stopBtn) stopBtn.hidden = !busy;
  }

  async function sendMessage(rawText) {
    const text = String(rawText ?? '').trim();
    if (!text || busy) return;

    const input = document.getElementById('steward-input');
    if (input) input.value = '';

    items.push({ kind: 'user', id: `u_${Date.now()}`, text });
    streamingText = '';
    streamingThinking = '';
    busy = true;
    abortController = new AbortController();
    syncComposerBusyState();
    renderSheetMessages();

    const active = activeProviderObj();
    const historySnapshot = chatHistory.slice(-16);

    try {
      const result = await runStewardTurn({
        task: text,
        history: historySnapshot,
        systemPrompt: buildStewardSystemPrompt(language),
        contextSnapshot: buildEstateContextSnapshot(host),
        tools,
        providerId: active?.id || '',
        model: selectedModel || active?.model || '',
        effort: selectedEffort || active?.effort || '',
        temperature: config?.temperature ?? 0.2,
        maxIterations: config?.max_iterations || 15,
        permissions,
        isWriteTool: isStewardWriteTool,
        describeTool: describeStewardTool,
        signal: abortController.signal,
        executeTool: async (call) => {
          const def = toolsByName.get(call.name);
          if (!def) return { success: false, error: `Unknown tool: ${call.name}` };
          return def.execute(call.arguments || {});
        },
        onEvent: (ev) => {
          if (ev.type === 'text_delta') {
            streamingText += ev.text;
            renderSheetMessages();
          } else if (ev.type === 'thinking_delta') {
            streamingThinking += ev.text;
            renderSheetMessages();
          } else if (ev.type === 'assistant_message') {
            const committed = (ev.text || streamingText).trim();
            streamingText = '';
            streamingThinking = '';
            if (committed) {
              items.push({ kind: 'assistant', id: `a_${Date.now()}_${Math.random().toString(36).slice(2, 6)}`, text: committed });
            }
            renderSheetMessages();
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
            activeToolCards.set(ev.call.id, card);
            items.push(card);
            renderSheetMessages();
          } else if (ev.type === 'tool_result') {
            let card = activeToolCards.get(ev.call.id);
            if (!card) {
              card = {
                kind: 'tool',
                id: `t_${ev.call.id}`,
                callId: ev.call.id,
                toolName: ev.call.name,
                summary: ev.summary,
                args: ev.call.arguments,
              };
              activeToolCards.set(ev.call.id, card);
              items.push(card);
            }
            card.status = ev.result?.success ? 'success' : 'error';
            card.declined = Boolean(ev.result?.declined);
            card.result = ev.result;
            renderSheetMessages();
          } else if (ev.type === 'error') {
            streamingText = '';
            streamingThinking = '';
            items.push({ kind: 'error', id: `e_${Date.now()}`, text: ev.error });
            renderSheetMessages();
          }
        },
      });

      if (result.stopped !== 'error' && result.stopped !== 'aborted') {
        chatHistory.push({ role: 'user', content: text });
        if (result.finalText) {
          chatHistory.push({ role: 'assistant', content: result.finalText });
        }
      }
      if (result.stopped === 'budget') {
        items.push({ kind: 'error', id: `b_${Date.now()}`, text: tr().budgetErr });
      } else if (result.stopped === 'no-progress') {
        items.push({ kind: 'error', id: `np_${Date.now()}`, text: tr().noProgressErr });
      }
    } finally {
      busy = false;
      abortController = null;
      streamingText = '';
      streamingThinking = '';
      syncComposerBusyState();
      renderSheetMessages();
    }
  }

  function stopRun() {
    permissions.cancelPending();
    if (abortController) abortController.abort();
  }

  function clearChat() {
    stopRun();
    permissions.resetConversation();
    items = [];
    chatHistory = [];
    activeToolCards.clear();
    streamingText = '';
    streamingThinking = '';
    renderSheetMessages();
  }

  /* ================= AGENTINK PROFILE DIALOG ================= */

  function openProfileDialog(tab = 'steward') {
    activeProfileTab = tab;
    profileStatusMessage = '';
    profileFormDraft = null;
    const dlg = getProfileDialogEl();
    if (!dlg) return;
    syncLocalizedChrome();
    renderProfileTabs();
    renderProfileBody();
    if (!dlg.open) dlg.showModal();
    void loadConfig();
  }

  function renderProfileTabs() {
    const hostEl = document.getElementById('profile-tabs');
    if (!hostEl) return;
    const t = tr();
    hostEl.replaceChildren(
      ShadSegmented({
        ariaLabel: 'AgentInk Profile sections',
        value: activeProfileTab,
        options: [
          { value: 'steward', label: t.tabSteward },
          { value: 'providers', label: t.tabProviders },
          { value: 'hub', label: t.tabHub },
        ],
        onChange: (val) => {
          activeProfileTab = val;
          profileStatusMessage = '';
          profileFormDraft = null;
          renderProfileBody();
        },
      }),
    );
  }

  function renderProfileBody() {
    const body = document.getElementById('profile-dialog-body');
    if (!body) return;
    if (!config) {
      body.replaceChildren(uiEl('p', { className: 'mono-meta', textContent: tr().loadingProfile }));
      return;
    }

    if (activeProfileTab === 'steward') {
      renderStewardProfileTab(body);
    } else if (activeProfileTab === 'providers') {
      renderProvidersProfileTab(body);
    } else {
      renderHubProfileTab(body);
    }
  }

  function renderStewardProfileTab(container) {
    const t = tr();
    const draft = profileFormDraft || {};
    const curEnabled = draft.enabled !== undefined ? draft.enabled : config.enabled !== false;
    const curName = draft.name !== undefined ? draft.name : (config.name || DEFAULT_STEWARD_NAME);
    const curProvider = draft.active_provider !== undefined ? draft.active_provider : config.active_provider;
    const curPerm = draft.permission_mode !== undefined ? draft.permission_mode : config.permission_mode;
    const curMaxIter = draft.max_iterations !== undefined ? draft.max_iterations : String(config.max_iterations || 15);
    const curTemp = draft.temperature !== undefined ? draft.temperature : String(config.temperature ?? 0.2);
    const curPrompt = draft.system_prompt !== undefined ? draft.system_prompt : (config.system_prompt || '');

    const enabledCheck = uiEl('input', { type: 'checkbox', id: 'prof-st-enabled', checked: curEnabled });
    const nameInput = uiEl('input', { type: 'text', id: 'prof-st-name', className: 'text-input', value: curName, maxlength: '80', autofocus: true });

    const langSelect = uiEl(
      'select',
      {
        id: 'prof-st-lang',
        className: 'select-compact',
        'aria-describedby': 'prof-st-lang-hint',
        onChange: async (e) => {
          const nextLang = normalizeStewardLanguage(e.target.value);
          profileFormDraft = {
            enabled: enabledCheck.checked,
            name: nameInput.value,
            active_provider: provSelect.value,
            permission_mode: permSelect.value,
            max_iterations: maxIterInput.value,
            temperature: tempInput.value,
            system_prompt: personaInput.value,
          };
          applyLanguage(nextLang);
          try {
            const updated = await host.apiFetch('/v1/steward/config', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ language: nextLang }),
            });
            config = updated;
          } catch {
            // Keep localStorage preference if hub is restarting.
          }
        },
      },
      uiEl('option', { value: 'en', lang: 'en', textContent: 'English', selected: language === 'en' }),
      uiEl('option', { value: 'pl', lang: 'pl', textContent: 'Polski', selected: language === 'pl' }),
    );

    const provSelect = uiEl('select', { id: 'prof-st-provider', className: 'select-compact' });
    for (const p of config.providers || []) {
      const opt = uiEl('option', {
        value: p.id,
        textContent: `${p.kind === 'cli' ? '[CLI]' : '[API]'} ${p.label} — ${p.model || 'default'} (${p.available ? 'ready' : p.status_hint})`,
      });
      if (p.id === curProvider) opt.selected = true;
      provSelect.appendChild(opt);
    }

    const permSelect = uiEl('select', { id: 'prof-st-perm', className: 'select-compact' },
      uiEl('option', { value: 'ask', textContent: t.permAskOpt, selected: curPerm !== 'autonomous' }),
      uiEl('option', { value: 'autonomous', textContent: t.permAutoOpt, selected: curPerm === 'autonomous' }),
    );

    const maxIterInput = uiEl('input', {
      type: 'number',
      id: 'prof-st-max-iter',
      className: 'text-input',
      min: '1',
      max: '30',
      value: String(curMaxIter),
    });

    const tempInput = uiEl('input', {
      type: 'number',
      id: 'prof-st-temp',
      className: 'text-input',
      min: '0',
      max: '2',
      step: '0.1',
      value: String(curTemp),
    });

    const personaInput = uiEl('textarea', {
      id: 'prof-st-prompt',
      className: 'text-area',
      rows: '4',
      placeholder: t.extraPromptPlaceholder,
    });
    personaInput.value = curPrompt;

    const statusLine = uiEl('span', { className: 'mono-meta', textContent: profileStatusMessage });

    const testBtn = uiEl('button', {
      type: 'button',
      className: 'btn btn-quiet',
      textContent: t.testConnection,
      onClick: async () => {
        stewardTestResult = { pending: true, message: tr().testingConnection };
        renderProfileBody();
        try {
          const res = await host.apiFetch('/v1/steward/test', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ provider_id: provSelect.value, ping: false }),
          });
          stewardTestResult = res;
        } catch (err) {
          stewardTestResult = { ok: false, message: err.message };
        }
        renderProfileBody();
      },
    });

    const pingBtn = uiEl('button', {
      type: 'button',
      className: 'btn btn-quiet',
      textContent: t.livePing,
      title: t.livePingTitle,
      onClick: async () => {
        stewardTestResult = { pending: true, message: tr().sendingPing };
        renderProfileBody();
        try {
          const res = await host.apiFetch('/v1/steward/test', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            signal: AbortSignal.timeout(LIVE_PING_TIMEOUT_MS),
            body: JSON.stringify({ provider_id: provSelect.value, ping: true }),
          });
          stewardTestResult = res;
        } catch (err) {
          stewardTestResult = { ok: false, message: err.message };
        }
        renderProfileBody();
      },
    });

    const form = uiEl(
      'form',
      {
        className: 'profile-form',
        onSubmit: async (e) => {
          e.preventDefault();
          try {
            const nextLang = normalizeStewardLanguage(langSelect.value);
            const updated = await host.apiFetch('/v1/steward/config', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                enabled: enabledCheck.checked,
                name: nameInput.value.trim(),
                language: nextLang,
                active_provider: provSelect.value,
                permission_mode: permSelect.value,
                max_iterations: Number(maxIterInput.value) || 15,
                temperature: Number(tempInput.value),
                system_prompt: personaInput.value,
              }),
            });
            config = updated;
            profileFormDraft = null;
            language = normalizeStewardLanguage(updated.language || nextLang);
            persistLanguage(language);
            selectedProviderId = updated.active_provider;
            const active = activeProviderObj();
            selectedModel = active?.model || '';
            selectedEffort = active?.effort || '';
            permissions.setMode(updated.permission_mode);
            persistPermissionMode(updated.permission_mode);
            syncLocalizedChrome();
            renderSheetHeaderControls();
            renderSheetMessages();
            renderProfileTabs();
            profileStatusMessage = tr().savedProfile;
            renderProfileBody();
          } catch (err) {
            profileStatusMessage = tr().saveError(err.message);
            renderProfileBody();
          }
        },
      },
      uiEl(
        'div',
        { className: 'mission-perm-row' },
        uiEl('label', { className: 'mission-perm-toggle', for: 'prof-st-enabled' },
          enabledCheck,
          uiEl('span', { textContent: t.enableLabel }),
        ),
      ),
      uiEl(
        'div',
        { className: 'mission-grid' },
        uiEl('div', { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-name', className: 'field-label', textContent: t.assistantName }),
          nameInput,
        ),
        uiEl('div', { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-lang', className: 'field-label', textContent: t.languageLabel }),
          uiEl('span', { id: 'prof-st-lang-hint', className: 'mono-meta', textContent: t.languageHint }),
          langSelect,
        ),
        uiEl('div', { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-provider', className: 'field-label', textContent: t.activeProvider }),
          provSelect,
        ),
        uiEl('div', { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-perm', className: 'field-label', textContent: t.defaultPermMode }),
          permSelect,
        ),
        uiEl('div', { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-max-iter', className: 'field-label', textContent: t.maxIterLabel }),
          maxIterInput,
        ),
        uiEl('div', { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-temp', className: 'field-label', textContent: t.tempLabel }),
          tempInput,
        ),
      ),
      uiEl('div', { className: 'mission-field' },
        uiEl('label', { for: 'prof-st-prompt', className: 'field-label', textContent: t.extraPromptLabel }),
        personaInput,
      ),
      stewardTestResult
        ? ShadAlert({
            variant: stewardTestResult.pending ? 'default' : stewardTestResult.ok ? 'success' : 'destructive',
            title: stewardTestResult.pending
              ? t.testingTitle
              : stewardTestResult.ok
                ? t.connectionOk(stewardTestResult.latency_ms ?? 0)
                : t.testFailed,
            description: stewardTestResult.message || '',
          })
        : null,
      uiEl(
        'div',
        { className: 'sheet-footer mission-footer' },
        statusLine,
        uiEl(
          'div',
          { className: 'mission-footer-actions' },
          testBtn,
          pingBtn,
          uiEl('button', { type: 'submit', className: 'btn btn-primary', textContent: t.saveProfile }),
        ),
      ),
    );

    container.replaceChildren(form);
  }

  function renderProviderEditorCard(p) {
    const t = tr();
    const isActive = config.active_provider === p.id;
    const isCLI = p.kind === 'cli';

    const modelInput = uiEl('input', {
      type: 'text',
      className: 'text-input',
      value: p.model || '',
      placeholder: isCLI ? 'e.g. haiku, gemini-4-carbon-low' : 'e.g. google/gemini-2.5-flash-lite',
    });
    const effortInput = uiEl('input', {
      type: 'text',
      className: 'text-input',
      value: p.effort || '',
      placeholder: 'low / medium / high',
    });
    const binaryInput = isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.binary || '', placeholder: 'claude / agy / codex / gemini' })
      : null;
    const configDirInput = isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.config_dir || '', placeholder: '~/.claude, ~/.codex, ~/.gemini' })
      : null;
    const settingsFileInput = isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.settings_file || '', placeholder: 'Optional --settings JSON path' })
      : null;
    const extraArgsInput = isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: (p.extra_args || []).join(' '), placeholder: 'Optional extra CLI args' })
      : null;

    const baseUrlInput = !isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.base_url || '', placeholder: 'https://openrouter.ai/api/v1' })
      : null;
    const accountIdInput = !isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.account_id || '', placeholder: 'Cloudflare Account ID (optional)' })
      : null;
    const apiKeyInput = !isCLI
      ? uiEl('input', {
          type: 'password',
          className: 'text-input',
          autocomplete: 'new-password',
          placeholder: p.has_api_key ? t.apiKeySaved(p.api_key_hint) : t.apiKeyPlaceholder,
        })
      : null;

    const fields = [];
    if (isCLI) {
      fields.push(
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldBinary }), binaryInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldConfigDir }), configDirInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldModelCheap }), modelInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldEffort }), effortInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldSettingsFile }), settingsFileInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldExtraArgs }), extraArgsInput),
      );
    } else {
      fields.push(
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldBaseUrl }), baseUrlInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldModel }), modelInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldApiKey }), apiKeyInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldAccountId }), accountIdInput),
      );
    }

    const presetChips = (p.models || []).length
      ? uiEl(
          'div',
          { className: 'steward-preset-row' },
          uiEl('span', { className: 'mono-meta', textContent: t.presets }),
          ...p.models.map((m) =>
            uiEl('button', {
              type: 'button',
              className: 'steward-chip steward-chip-sm',
              textContent: m,
              onClick: () => { modelInput.value = m; },
            }),
          ),
        )
      : null;

    const testNote = testResultByProvider.get(p.id);
    const saveProvider = async () => {
      const payload = {
        model: modelInput.value.trim(),
        effort: effortInput.value.trim(),
      };
      if (isCLI) {
        payload.binary = binaryInput.value.trim();
        payload.config_dir = configDirInput.value.trim();
        payload.settings_file = settingsFileInput.value.trim();
        payload.extra_args = extraArgsInput.value.trim() ? extraArgsInput.value.trim().split(/\s+/) : [];
      } else {
        payload.base_url = baseUrlInput.value.trim();
        payload.account_id = accountIdInput.value.trim();
        if (apiKeyInput.value.trim()) payload.api_key = apiKeyInput.value.trim();
      }
      await host.apiFetch(`/v1/steward/providers/${encodeURIComponent(p.id)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      await loadConfig();
      renderProfileBody();
    };

    const actions = uiEl(
      'div',
      { className: 'steward-provider-actions' },
      !isActive
        ? uiEl('button', {
            type: 'button',
            className: 'btn btn-quiet btn-xs',
            textContent: t.setActive,
            onClick: async () => {
              await saveProvider();
              const updated = await host.apiFetch('/v1/steward/config', {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ active_provider: p.id }),
              });
              config = updated;
              selectedProviderId = p.id;
              selectedModel = modelInput.value.trim() || p.model || '';
              selectedEffort = effortInput.value.trim() || p.effort || '';
              renderSheetHeaderControls();
              renderProfileBody();
            },
          })
        : ShadBadge({ label: t.activeBadge, variant: 'success' }),
      uiEl('button', {
        type: 'button',
        className: 'btn btn-quiet btn-xs',
        textContent: t.testBtn,
        onClick: async () => {
          testResultByProvider.set(p.id, { pending: true, message: tr().checking });
          renderProfileBody();
          try {
            await saveProvider();
            const res = await host.apiFetch('/v1/steward/test', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ provider_id: p.id, model: modelInput.value.trim() }),
            });
            testResultByProvider.set(p.id, res);
          } catch (err) {
            testResultByProvider.set(p.id, { ok: false, message: err.message });
          }
          renderProfileBody();
        },
      }),
      uiEl('button', {
        type: 'button',
        className: 'btn btn-primary btn-xs',
        textContent: t.saveBtn,
        onClick: () => void saveProvider(),
      }),
      !p.builtin
        ? uiEl('button', {
            type: 'button',
            className: 'btn btn-quiet btn-xs steward-btn-danger',
            textContent: t.deleteBtn,
            onClick: async () => {
              await host.apiFetch(`/v1/steward/providers/${encodeURIComponent(p.id)}`, { method: 'DELETE' });
              await loadConfig();
              renderProfileBody();
            },
          })
        : null,
    );

    return ShadCard({
      title: p.label,
      description: p.description,
      badge: ShadBadge({
        label: p.available ? p.status_hint || 'Ready' : p.status_hint || t.setupNeeded,
        variant: p.available ? 'success' : 'warning',
      }),
      headerActions: ShadBadge({ label: isCLI ? 'CLI' : 'HTTP API', variant: isCLI ? 'agent' : 'outline' }),
      className: isActive ? 'is-active-provider' : '',
      body: uiEl(
        'div',
        { className: 'steward-provider-body' },
        uiEl('div', { className: 'mission-grid' }, ...fields),
        presetChips,
        testNote
          ? ShadAlert({
              variant: testNote.pending ? 'default' : testNote.ok ? 'success' : 'destructive',
              title: testNote.pending ? t.checking : testNote.ok ? `OK (${testNote.latency_ms ?? 0} ms)` : t.errorTitle,
              description: testNote.message || '',
            })
          : null,
      ),
      footer: actions,
    });
  }

  function renderProvidersProfileTab(container) {
    const t = tr();
    const cliProviders = (config.providers || []).filter((p) => p.kind === 'cli');
    const apiProviders = (config.providers || []).filter((p) => p.kind !== 'cli');

    const customId = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customIdPlaceholder, required: true });
    const customLabel = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customLabelPlaceholder, required: true });
    const customKind = uiEl('select', { className: 'select-compact' },
      uiEl('option', { value: 'openai', textContent: 'HTTP API (OpenAI-compatible)' }),
      uiEl('option', { value: 'cli', textContent: 'Local CLI (Claude / Agy / Codex / Gemini / Generic)' }),
    );
    const customEndpoint = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customEndpointPlaceholder });
    const customModel = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customModelPlaceholder });
    const customKeyOrDir = uiEl('input', { type: 'password', className: 'text-input', autocomplete: 'new-password', placeholder: t.customKeyPlaceholder });
    const customErr = uiEl('p', { className: 'form-error', hidden: true });

    const addForm = uiEl(
      'form',
      {
        className: 'scout-add-equip-form',
        onSubmit: async (e) => {
          e.preventDefault();
          customErr.hidden = true;
          const id = customId.value.trim().toLowerCase();
          const kind = customKind.value;
          const body = {
            label: customLabel.value.trim() || id,
            kind,
            model: customModel.value.trim(),
            enabled: true,
          };
          if (kind === 'cli') {
            body.binary = customEndpoint.value.trim();
            body.config_dir = customKeyOrDir.value.trim();
          } else {
            body.base_url = customEndpoint.value.trim();
            if (customKeyOrDir.value.trim()) body.api_key = customKeyOrDir.value.trim();
          }
          try {
            await host.apiFetch(`/v1/steward/providers/${encodeURIComponent(id)}`, {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(body),
            });
            await loadConfig();
            renderProfileBody();
          } catch (err) {
            customErr.textContent = err.message;
            customErr.hidden = false;
          }
        },
      },
      uiEl('h3', { className: 'section-heading', textContent: t.addCustomHeading }),
      uiEl('div', { className: 'mission-grid' },
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldId }), customId),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldName }), customLabel),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldType }), customKind),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldEndpoint }), customEndpoint),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldModel }), customModel),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldKeyOrDir }), customKeyOrDir),
      ),
      customErr,
      uiEl('div', { className: 'sheet-footer' }, uiEl('button', { type: 'submit', className: 'btn btn-primary btn-xs', textContent: t.addProviderBtn })),
    );

    container.replaceChildren(
      uiEl('p', {
        className: 'mono-meta',
        textContent: t.providersNote,
      }),
      uiEl('h2', { className: 'section-heading', textContent: t.localCliHeading }),
      uiEl('div', { className: 'steward-provider-grid' }, ...cliProviders.map(renderProviderEditorCard)),
      uiEl('h2', { className: 'section-heading', textContent: t.httpApiHeading }),
      uiEl('div', { className: 'steward-provider-grid' }, ...apiProviders.map(renderProviderEditorCard)),
      addForm,
    );
  }

  function renderHubProfileTab(container) {
    const t = tr();
    const st = host.getHubStatus ? host.getHubStatus() : null;
    if (!st) {
      container.replaceChildren(uiEl('p', { className: 'mono-meta', textContent: t.noHubStatus }));
      return;
    }

    const summaryCard = ShadCard({
      title: t.hubStatusTitle,
      description: `Data directory: ${st.data_dir || '—'}`,
      badge: ShadBadge({ label: st.version || 'dev', variant: 'outline' }),
      body: uiEl(
        'div',
        { className: 'steward-hub-kv' },
        uiEl('span', { className: 'mono-meta', textContent: `HTTP Panel: ${st.http || 'off'}` }),
        uiEl('span', { className: 'mono-meta', textContent: `Projects: ${st.projects ?? 0} · Open Questions: ${st.open_questions ?? 0}` }),
        uiEl('span', { className: 'mono-meta', textContent: `Live Agent Launch: ${st.agent_launch_enabled ? 'ON' : 'OFF'} · Max Active Missions: ${st.max_active_missions ?? 4}` }),
      ),
    });

    const profileCards = (st.agent_profiles || []).map((prof) =>
      ShadCard({
        title: prof.label || prof.id,
        description: `Default model: ${prof.default_model || '—'} · Effort: ${prof.default_effort || '—'}`,
        badge: ShadBadge({ label: prof.id, variant: 'agent' }),
        body: uiEl(
          'div',
          { className: 'steward-preset-row' },
          ...(prof.allowed_models || []).slice(0, 10).map((m) => ShadBadge({ label: m, variant: 'outline' })),
        ),
      }),
    );

    container.replaceChildren(
      summaryCard,
      uiEl('h2', { className: 'section-heading', textContent: t.operatorProfilesHeading }),
      uiEl('div', { className: 'steward-provider-grid' }, ...profileCards),
    );
  }

  function bindEvents() {
    document.getElementById('profile-btn')?.addEventListener('click', () => openProfileDialog('steward'));
    document.getElementById('steward-fab')?.addEventListener('click', () => toggleSheet());
    document.getElementById('steward-close-btn')?.addEventListener('click', () => closeSheet());
    document.getElementById('steward-settings-btn')?.addEventListener('click', () => openProfileDialog('steward'));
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
        if (config?.enabled !== false) toggleSheet();
      }
    });

    syncLocalizedChrome();
    renderSheetMessages();
    void loadConfig();
  }

  return {
    bindEvents,
    loadConfig,
    openProfileDialog,
    openSheet,
    closeSheet,
    toggleSheet,
  };
}
