/* AgentInk Profile Dialog renderer: Estate Steward settings tab,
   AI Providers CRUD & connection test tab, and CLI Profiles & Hub tab. */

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
  persistLanguage,
  persistPermissionMode,
} from '/assets/steward/i18n.js';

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

  function getProfileDialogEl() {
    return document.getElementById('profile-dialog');
  }

  function openProfileDialog(tab = 'steward') {
    state.activeProfileTab = tab;
    state.profileStatusMessage = '';
    state.profileFormDraft = null;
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
        value: state.activeProfileTab,
        options: [
          { value: 'steward', label: t.tabSteward },
          { value: 'providers', label: t.tabProviders },
          { value: 'hub', label: t.tabHub },
        ],
        onChange: (val) => {
          state.activeProfileTab = val;
          state.profileStatusMessage = '';
          state.profileFormDraft = null;
          renderProfileBody();
        },
      }),
    );
  }

  function renderProfileBody() {
    const body = document.getElementById('profile-dialog-body');
    if (!body) return;
    if (!state.config) {
      body.replaceChildren(uiEl('p', { className: 'mono-meta', textContent: tr().loadingProfile }));
      return;
    }

    if (state.activeProfileTab === 'steward') {
      renderStewardProfileTab(body);
    } else if (state.activeProfileTab === 'providers') {
      renderProvidersProfileTab(body);
    } else {
      renderHubProfileTab(body);
    }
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
    const nameInput = uiEl('input', { type: 'text', id: 'prof-st-name', className: 'text-input', value: curName, maxlength: '80', autofocus: true });

    const langSelect = uiEl(
      'select',
      {
        id: 'prof-st-lang',
        className: 'select-compact',
        'aria-describedby': 'prof-st-lang-hint',
        onChange: async (e) => {
          const nextLang = normalizeStewardLanguage(e.target.value);
          state.profileFormDraft = {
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
            state.config = updated;
          } catch {
            // Keep localStorage preference if hub is restarting.
          }
        },
      },
      uiEl('option', { value: 'en', lang: 'en', textContent: 'English', selected: state.language === 'en' }),
      uiEl('option', { value: 'pl', lang: 'pl', textContent: 'Polski', selected: state.language === 'pl' }),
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
            state.config = updated;
            state.profileFormDraft = null;
            state.language = normalizeStewardLanguage(updated.language || nextLang);
            persistLanguage(state.language);
            state.selectedProviderId = updated.active_provider;
            const active = activeProviderObj();
            state.selectedModel = active?.model || '';
            state.selectedEffort = active?.effort || '';
            permissions.setMode(updated.permission_mode);
            persistPermissionMode(updated.permission_mode);
            syncLocalizedChrome();
            renderSheetHeaderControls();
            renderSheetMessages();
            renderProfileTabs();
            state.profileStatusMessage = tr().savedProfile;
            renderProfileBody();
          } catch (err) {
            state.profileStatusMessage = tr().saveError(err.message);
            renderProfileBody();
          }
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
        uiEl(
          'div',
          { className: 'mission-field' },
          uiEl('label', { for: 'prof-st-lang', className: 'field-label', textContent: t.languageLabel }),
          uiEl('span', { id: 'prof-st-lang-hint', className: 'mono-meta', textContent: t.languageHint }),
          langSelect,
        ),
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
            await saveProvider();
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
    const cliProviders = (state.config.providers || []).filter((p) => p.kind === 'cli');
    const apiProviders = (state.config.providers || []).filter((p) => p.kind !== 'cli');

    const customId = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customIdPlaceholder, required: true });
    const customLabel = uiEl('input', { type: 'text', className: 'text-input', placeholder: t.customLabelPlaceholder, required: true });
    const customKind = uiEl(
      'select',
      { className: 'select-compact' },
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
          },
        }),
      ),
    );

    const limitForm = uiEl(
      'form',
      {
        className: 'profile-form',
        onSubmit: async (e) => {
          e.preventDefault();
          const parsed = Number.parseInt(limitInput.value, 10);
          if (!Number.isInteger(parsed) || parsed < 1 || parsed > 500) {
            state.profileStatusMessage = t.maxActiveMissionsInvalid;
            renderProfileBody();
            return;
          }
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
            state.profileStatusMessage = tr().maxActiveMissionsSaved(parsed);
            renderProfileBody();
          } catch (err) {
            state.profileStatusMessage = tr().saveError(err.message);
            renderProfileBody();
          }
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
      badge: ShadBadge({ label: `${effectiveLimit} max`, variant: 'agent' }),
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
              getProfileDialogEl()?.close();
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
    getProfileDialogEl,
    openProfileDialog,
    renderProfileTabs,
    renderProfileBody,
  };
}
