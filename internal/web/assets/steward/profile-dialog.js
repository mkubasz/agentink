/* AgentInk Settings renderers (INK-41, ADR 0026): the Estate Steward form,
   AI Providers CRUD & connection test, and the Hub / CLI profiles, rendered into
   the containers of the Settings view. The file keeps its historical name. */

import {
  ShadAlert,
  ShadBadge,
  ShadCard,
  ShadSegmented,
  uiEl,
} from '/assets/ui-primitives.js';
import {
  DEFAULT_STEWARD_NAME,
  normalizeStewardLanguage,
  panelText,
  persistLanguage,
  persistPermissionMode,
} from '/assets/steward/i18n.js';
import { validateStewardField } from '/assets/settings/registry.js';

const LIVE_PING_TIMEOUT_MS = 50_000;

export function createStewardProfileDialog(ctx) {
  const {
    state,
    host,
    permissions,
    tr,
    activeProviderObj,
    applyLanguage,
    syncLocalizedChrome,
    renderSheetHeaderControls,
    renderSheetMessages,
    loadConfig,
  } = ctx;

  /* Containers inside the Settings view; null until the view mounts them. */
  let mounted = null;
  const SECTION_FOR_TAB = { steward: 'steward', providers: 'providers', hub: 'hub' };

  function mountSettings(containers) {
    mounted = containers;
    renderProfileBody();
  }

  function isMounted() {
    return mounted !== null;
  }

  function syncProfileLangSwitcher() {
    const group = document.getElementById('prof-st-lang');
    if (!group) return;
    for (const btn of group.querySelectorAll('[data-panel-lang]')) {
      const active = btn.dataset.panelLang === state.language;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
    }
  }

  /* Kept as the single entry point for callers that used to open the modal. */
  function openProfileDialog(tab = 'steward') {
    state.profileStatusMessage = '';
    state.profileFormDraft = null;
    syncLocalizedChrome();
    syncProfileLangSwitcher();
    renderProfileBody();
    host.openSettings?.(SECTION_FOR_TAB[tab] || 'steward');
    void loadConfig();
  }

  /* One status line for the whole page: the header of the Settings view. */
  function setStatus(message, isError = false) {
    state.profileStatusMessage = message;
    host.setSettingsStatus?.(message, isError);
  }

  function errorPrefix() {
    return String(tr().saveError('')).trim();
  }

  function reportStatus() {
    const msg = state.profileStatusMessage || '';
    host.setSettingsStatus?.(msg, Boolean(msg) && msg.startsWith(errorPrefix()));
  }

  /* The Hub card shows live status; refresh it when the status changes, unless
     the user is typing inside it. */
  function refreshHubSection() {
    if (!mounted || !state.config || mounted.hub.contains(document.activeElement)) return;
    renderHubProfileTab(mounted.hub);
  }

  /* While an autosave applies its result, nested language/chrome syncs must not
     rebuild the form the user is still working in. */
  let holdRender = false;

  /* except: a section the caller keeps as is, so a field being edited keeps focus. */
  function renderProfileBody(except = '') {
    if (!mounted || holdRender) return;
    if (!state.config) {
      host.setSettingsLoadError?.(state.configLoadError || '');
      if (!state.configLoadError) {
        for (const node of Object.values(mounted)) {
          node.replaceChildren(uiEl('p', { className: 'mono-meta', textContent: tr().loadingProfile }));
        }
      }
      return;
    }
    host.setSettingsLoadError?.('');
    if (except !== 'steward') renderStewardProfileTab(mounted.steward);
    if (except !== 'providers') renderProvidersProfileTab(mounted.providers);
    if (except !== 'hub') renderHubProfileTab(mounted.hub);
    reportStatus();
  }

  function renderStewardProfileTab(container) {
    const t = tr();
    const config = state.config;
    const draft = state.profileFormDraft || {};
    const curEnabled = draft.enabled !== undefined ? draft.enabled : config.enabled !== false;
    const curName = draft.name !== undefined ? draft.name : config.name || DEFAULT_STEWARD_NAME;
    const curProvider = draft.active_provider !== undefined ? draft.active_provider : config.active_provider;
    const curPerm = draft.permission_mode !== undefined ? draft.permission_mode : config.permission_mode;
    const curMaxIter = draft.max_iterations !== undefined ? draft.max_iterations : String(config.max_iterations || 15);
    const curTemp = draft.temperature !== undefined ? draft.temperature : String(config.temperature ?? 0.2);
    const curPrompt = draft.system_prompt !== undefined ? draft.system_prompt : config.system_prompt || '';

    const enabledCheck = uiEl('input', { type: 'checkbox', id: 'prof-st-enabled', checked: curEnabled });
    const nameInput = uiEl('input', { type: 'text', id: 'prof-st-name', className: 'text-input', value: curName, maxlength: '80' });

    const provSelect = uiEl('select', { id: 'prof-st-provider', className: 'select-compact' });
    for (const p of config.providers || []) {
      const opt = uiEl('option', {
        value: p.id,
        textContent: `${p.kind === 'cli' ? '[CLI]' : '[API]'} ${p.label} — ${p.model || 'default'} (${p.available ? 'ready' : p.status_hint})`,
      });
      if (p.id === curProvider) opt.selected = true;
      provSelect.appendChild(opt);
    }

    const permSelect = uiEl(
      'select',
      { id: 'prof-st-perm', className: 'select-compact' },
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

    const statusLine = uiEl('span', { className: 'mono-meta', textContent: state.profileStatusMessage });

    const runStewardTest = async (ping) => {
      state.stewardTestResult = { pending: true, message: ping ? tr().sendingPing : tr().testingConnection };
      renderProfileBody();
      try {
        const opts = {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ provider_id: provSelect.value, ping }),
        };
        if (ping) opts.signal = AbortSignal.timeout(LIVE_PING_TIMEOUT_MS);
        state.stewardTestResult = await host.apiFetch('/v1/steward/test', opts);
      } catch (err) {
        state.stewardTestResult = { ok: false, message: err.message };
      }
      renderProfileBody();
    };

    const testBtn = uiEl('button', {
      type: 'button',
      className: 'btn btn-quiet',
      textContent: t.testConnection,
      onClick: () => void runStewardTest(false),
    });

    const pingBtn = uiEl('button', {
      type: 'button',
      className: 'btn btn-quiet',
      textContent: t.livePing,
      title: t.livePingTitle,
      onClick: () => void runStewardTest(true),
    });

    /* Validate the simple fields; a bad value keeps what was typed and is flagged. */
    const checks = [
      ['name', nameInput],
      ['max_iterations', maxIterInput],
      ['temperature', tempInput],
    ];
    const firstInvalid = () => {
      let message = '';
      for (const [field, input] of checks) {
        const key = validateStewardField(field, input.value);
        input.toggleAttribute('aria-invalid', Boolean(key));
        if (key && !message) message = panelText(state.language)[key] || key;
      }
      return message;
    };

    /* includePrompt: only the explicit Save sends the system prompt; autosave
       sends the stored one so a half-written prompt is never stored. */
    const saveSteward = async (includePrompt) => {
      const invalid = firstInvalid();
      if (invalid) {
        setStatus(tr().saveError(invalid), true);
        return;
      }
      try {
        const nextLang = normalizeStewardLanguage(state.language);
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
            system_prompt: includePrompt ? personaInput.value : (state.config?.system_prompt ?? ''),
          }),
        });
        state.config = updated;
        state.profileFormDraft = null;
        state.language = normalizeStewardLanguage(updated.language || nextLang);
        persistLanguage(state.language);
        holdRender = !includePrompt;
        try {
          applyLanguage(state.language);
        } finally {
          holdRender = false;
        }
        state.selectedProviderId = updated.active_provider;
        const active = activeProviderObj();
        state.selectedModel = active?.model || '';
        state.selectedEffort = active?.effort || '';
        permissions.setMode(updated.permission_mode);
        persistPermissionMode(updated.permission_mode);
        syncLocalizedChrome();
        renderSheetHeaderControls();
        renderSheetMessages();
        state.profileStatusMessage = includePrompt ? tr().savedProfile : panelText(state.language).setSaved;
        /* Autosave keeps this form (and the focus in it); the others may depend on it. */
        renderProfileBody(includePrompt ? '' : 'steward');
        if (!includePrompt) host.setSettingsStatus?.(state.profileStatusMessage, false);
      } catch (err) {
        setStatus(tr().saveError(err.message), true);
      }
    };

    for (const input of [enabledCheck, nameInput, provSelect, permSelect, maxIterInput, tempInput]) {
      input.addEventListener('change', () => void saveSteward(false));
    }

    const form = uiEl(
      'form',
      {
        className: 'profile-form',
        onSubmit: (e) => {
          e.preventDefault();
          void saveSteward(true);
        },
      },
      uiEl(
        'div',
        { className: 'mission-perm-row' },
        uiEl('label', { className: 'mission-perm-toggle', for: 'prof-st-enabled' }, enabledCheck, uiEl('span', { textContent: t.enableLabel })),
      ),
      uiEl(
        'div',
        { className: 'mission-grid' },
        uiEl('div', { className: 'mission-field' }, uiEl('label', { for: 'prof-st-name', className: 'field-label', textContent: t.assistantName }), nameInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { for: 'prof-st-provider', className: 'field-label', textContent: t.activeProvider }), provSelect),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { for: 'prof-st-perm', className: 'field-label', textContent: t.defaultPermMode }), permSelect),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { for: 'prof-st-max-iter', className: 'field-label', textContent: t.maxIterLabel }), maxIterInput),
        uiEl('div', { className: 'mission-field' }, uiEl('label', { for: 'prof-st-temp', className: 'field-label', textContent: t.tempLabel }), tempInput),
      ),
      uiEl('div', { className: 'mission-field' }, uiEl('label', { for: 'prof-st-prompt', className: 'field-label', textContent: t.extraPromptLabel }), personaInput),
      state.stewardTestResult
        ? ShadAlert({
            variant: state.stewardTestResult.pending ? 'default' : state.stewardTestResult.ok ? 'success' : 'destructive',
            title: state.stewardTestResult.pending
              ? t.testingTitle
              : state.stewardTestResult.ok
                ? t.connectionOk(state.stewardTestResult.latency_ms ?? 0)
                : t.testFailed,
            description: state.stewardTestResult.message || '',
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
    const isActive = state.config.active_provider === p.id;
    const isCLI = p.kind === 'cli';

    const modelInput = uiEl('input', {
      type: 'text',
      className: 'text-input',
      value: p.model || '',
      placeholder: isCLI ? 'e.g. haiku, gemini-4-carbon-low' : 'e.g. google/gemini-2.5-flash-lite',
    });
    const effortLevels = ['', 'none', 'low', 'medium', 'high', 'xhigh', 'max'];
    const curEffort = p.effort || '';
    const effortOptions = effortLevels.includes(curEffort) ? effortLevels : [curEffort, ...effortLevels];
    const effortInput = uiEl(
      'select',
      { className: 'select-compact' },
      ...effortOptions.map((lvl) =>
        uiEl('option', {
          value: lvl,
          textContent: lvl || 'auto (default)',
          selected: lvl === curEffort,
        }),
      ),
    );
    const binaryInput = isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.binary || '', placeholder: 'claude / agy / pi / codex' })
      : null;
    const configDirInput = isCLI
      ? uiEl('input', { type: 'text', className: 'text-input', value: p.config_dir || '', placeholder: '~/.claude, ~/.pi/agent, ~/.codex' })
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

    const fields = isCLI
      ? [
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldBinary }), binaryInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldConfigDir }), configDirInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldModelCheap }), modelInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldEffort }), effortInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldSettingsFile }), settingsFileInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldExtraArgs }), extraArgsInput),
        ]
      : [
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldBaseUrl }), baseUrlInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldModel }), modelInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldApiKey }), apiKeyInput),
          uiEl('div', { className: 'mission-field' }, uiEl('label', { className: 'field-label', textContent: t.fieldAccountId }), accountIdInput),
        ];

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
              onClick: () => {
                modelInput.value = m;
              },
            }),
          ),
        )
      : null;

    const testNote = state.testResultByProvider.get(p.id);
    const isProviderDirty = () => {
      if (modelInput.value.trim() !== String(p.model || '').trim()) return true;
      if (effortInput.value.trim() !== String(p.effort || '').trim()) return true;
      if (isCLI) {
        if (binaryInput.value.trim() !== String(p.binary || '').trim()) return true;
        if (configDirInput.value.trim() !== String(p.config_dir || '').trim()) return true;
        if (settingsFileInput.value.trim() !== String(p.settings_file || '').trim()) return true;
        if (extraArgsInput.value.trim() !== (p.extra_args || []).join(' ').trim()) return true;
        return false;
      }
      if (baseUrlInput.value.trim() !== String(p.base_url || '').trim()) return true;
      if (accountIdInput.value.trim() !== String(p.account_id || '').trim()) return true;
      if (apiKeyInput.value.trim()) return true;
      return false;
    };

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
      if (p.id === state.selectedProviderId) {
        state.selectedModel = payload.model;
        state.selectedEffort = payload.effort;
      }
      await loadConfig();
      renderSheetHeaderControls();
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
              state.config = updated;
              state.selectedProviderId = p.id;
              state.selectedModel = modelInput.value.trim() || p.model || '';
              state.selectedEffort = effortInput.value.trim();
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
          state.testResultByProvider.set(p.id, { pending: true, message: tr().checking });
          renderProfileBody();
          try {
            if (isProviderDirty()) {
              await saveProvider();
            }
            const res = await host.apiFetch('/v1/steward/test', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ provider_id: p.id, model: modelInput.value.trim() }),
            });
            state.testResultByProvider.set(p.id, res);
          } catch (err) {
            state.testResultByProvider.set(p.id, { ok: false, message: err.message });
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
              await host.apiFetch(`/v1/steward/providers/${encodeURIComponent(p.id)}`, {
                method: 'DELETE',
                headers: { 'Content-Type': 'application/json' },
              });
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
    const cliProviders = (state.config.providers || []).filter((p) => p.kind === 'cli');
    const apiProviders = (state.config.providers || []).filter((p) => p.kind !== 'cli');

    const customId = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customIdPlaceholder, required: true });
    const customLabel = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customLabelPlaceholder, required: true });
    const customKind = uiEl(
      'select',
      { className: 'select-compact' },
      uiEl('option', { value: 'openai', textContent: 'HTTP API (OpenAI-compatible)' }),
      uiEl('option', { value: 'cli', textContent: 'Local CLI (Claude / Agy / Pi / Codex / Generic)' }),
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
      uiEl(
        'div',
        { className: 'mission-grid' },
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
      uiEl('p', { className: 'mono-meta', textContent: t.providersNote }),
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
    const effectiveLimit = state.config?.max_active_missions || st?.max_active_missions || 4;

    const summaryCard = st
      ? ShadCard({
          title: t.hubStatusTitle,
          description: `Data directory: ${st.data_dir || '—'}`,
          badge: ShadBadge({ label: st.version || 'dev', variant: 'outline' }),
          body: uiEl(
            'div',
            { className: 'steward-hub-kv' },
            uiEl('span', { className: 'mono-meta', textContent: `HTTP Panel: ${st.http || 'off'}` }),
            uiEl('span', { className: 'mono-meta', textContent: `Projects: ${st.projects ?? 0} · Open Questions: ${st.open_questions ?? 0}` }),
            uiEl('span', { className: 'mono-meta', textContent: `Live Agent Launch: ${st.agent_launch_enabled ? 'ON' : 'OFF'} · Max Active Missions: ${effectiveLimit}` }),
          ),
        })
      : uiEl('p', { className: 'mono-meta', textContent: t.noHubStatus });

    const limitInput = uiEl('input', {
      type: 'number',
      id: 'prof-hub-max-missions',
      className: 'text-input',
      min: '1',
      max: '500',
      step: '1',
      value: String(effectiveLimit),
    });

    const limitStatus = uiEl('span', { className: 'mono-meta', textContent: state.profileStatusMessage });

    const presetRow = uiEl(
      'div',
      { className: 'steward-preset-row' },
      uiEl('span', { className: 'mono-meta', textContent: t.presets }),
      ...[4, 16, 50, 100, 200].map((val) =>
        uiEl('button', {
          type: 'button',
          className: `btn btn-quiet btn-xs${Number(effectiveLimit) === val ? ' is-active' : ''}`,
          textContent: String(val),
          onClick: () => {
            limitInput.value = String(val);
            void saveLimit();
          },
        }),
      ),
    );

    const limitBadge = ShadBadge({ label: `${effectiveLimit} max`, variant: 'agent' });
    const saveLimit = async () => {
      const bad = validateStewardField('max_active_missions', limitInput.value);
      limitInput.toggleAttribute('aria-invalid', Boolean(bad));
      if (bad) {
        setStatus(t.maxActiveMissionsInvalid, true);
        return;
      }
      const parsed = Number.parseInt(limitInput.value, 10);
      try {
        const updated = await host.apiFetch('/v1/steward/config', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ max_active_missions: parsed }),
        });
        state.config = updated;
        if (host.refreshHubStatus) {
          await host.refreshHubStatus();
        }
        limitBadge.textContent = `${parsed} max`;
        setStatus(tr().maxActiveMissionsSaved(parsed), false);
      } catch (err) {
        setStatus(tr().saveError(err.message), true);
      }
    };
    limitInput.addEventListener('change', () => void saveLimit());

    const limitForm = uiEl(
      'form',
      {
        className: 'profile-form',
        onSubmit: (e) => {
          e.preventDefault();
          void saveLimit();
        },
      },
      uiEl(
        'div',
        { className: 'mission-field' },
        uiEl('label', { for: 'prof-hub-max-missions', className: 'field-label', textContent: t.maxActiveMissionsLabel }),
        uiEl('span', { className: 'mono-meta', textContent: t.maxActiveMissionsHint }),
        limitInput,
      ),
      presetRow,
      uiEl(
        'div',
        { className: 'sheet-footer mission-footer' },
        limitStatus,
        uiEl('button', { type: 'submit', className: 'btn btn-primary btn-xs', textContent: t.saveLimitBtn }),
      ),
    );

    const limitCard = ShadCard({
      title: t.maxActiveMissionsTitle,
      description: t.maxActiveMissionsDesc,
      badge: limitBadge,
      body: limitForm,
    });

    const workflowPresets = host.getWorkflowPresets ? host.getWorkflowPresets() : [];
    const savedProfileWorkflows = state.config?.profile_workflows || {};

    const profileCards = (st?.agent_profiles || []).map((prof) => {
      const currentWF = savedProfileWorkflows[prof.id] ?? prof.default_workflow ?? '';
      const wfSelect = uiEl(
        'select',
        {
          className: 'select-compact',
          'aria-label': `${t.profileWorkflowLabel} (${prof.id})`,
          onChange: async (e) => {
            const val = e.target.value;
            try {
              const updated = await host.apiFetch('/v1/steward/config', {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ profile_workflows: { [prof.id]: val } }),
              });
              state.config = updated;
              if (host.refreshHubStatus) {
                await host.refreshHubStatus();
              }
              state.profileStatusMessage = tr().profileWorkflowSaved(prof.id, val);
              renderProfileBody();
            } catch (err) {
              state.profileStatusMessage = tr().saveError(err.message);
              renderProfileBody();
            }
          },
        },
        uiEl('option', { value: '', selected: currentWF === '', textContent: t.profileWorkflowAuto }),
        ...workflowPresets.map((p) =>
          uiEl('option', {
            value: p.id,
            selected: currentWF === p.id,
            textContent: `${p.label || p.id} (${p.id})`,
          }),
        ),
      );

      const editPresetBtn = host.openWorkflowStudio
        ? uiEl('button', {
            type: 'button',
            className: 'btn btn-quiet btn-xs',
            textContent: t.openWorkflowStudioBtn,
            onClick: () => {
              host.openWorkflowStudio({ presetId: wfSelect.value || undefined });
            },
          })
        : null;

      return ShadCard({
        title: prof.label || prof.id,
        description: `Default model: ${prof.default_model || '—'} · Effort: ${prof.default_effort || '—'}`,
        badge: ShadBadge({ label: prof.id, variant: 'agent' }),
        body: uiEl(
          'div',
          { className: 'profile-wf-card-body' },
          uiEl(
            'div',
            { className: 'mission-field' },
            uiEl('label', { className: 'field-label', textContent: t.profileWorkflowLabel }),
            uiEl('div', { className: 'inspector-edit-row' }, wfSelect, editPresetBtn),
          ),
          uiEl(
            'div',
            { className: 'steward-preset-row' },
            ...(prof.allowed_models || []).slice(0, 10).map((m) => ShadBadge({ label: m, variant: 'outline' })),
          ),
        ),
      });
    });

    container.replaceChildren(
      summaryCard,
      limitCard,
      uiEl('h2', { className: 'section-heading', textContent: t.operatorProfilesHeading }),
      uiEl('div', { className: 'steward-provider-grid' }, ...profileCards),
    );
  }

  return {
    mountSettings,
    isMounted,
    openProfileDialog,
    renderProfileBody,
    refreshHubSection,
    syncProfileLangSwitcher,
  };
}
