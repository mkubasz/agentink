/* Scout modal dialogs: New Expedition, Equipment CRUD, and Brief/CLI Preview. */

const CATEGORY_LABELS = {
  browser: 'Browser',
  search: 'Search',
  academic: 'Papers / Code',
  custom: 'Custom',
};

export function createScoutDialogs(ctx) {
  const {
    scoutState,
    el,
    apiFetch,
    showBanner,
    getProjects,
    getHubStatus,
    copyText,
    refreshData,
    render,
  } = ctx;

  function openNewExpeditionDialog(preset) {
    const dlg = document.getElementById('scout-new-dialog');
    if (!dlg) return;
    const fill = preset && typeof preset.topic === 'string' ? preset : null;

    const projSel = document.getElementById('sc-project');
    if (projSel) {
      projSel.replaceChildren(
        el('option', { value: '' }, 'Global expedition (no project)'),
        ...getProjects().map((p) => el('option', { value: p.slug }, `${p.name} (${p.slug})`)),
      );
    }

    const profSel = document.getElementById('sc-profile');
    const hub = getHubStatus();
    const profiles = hub?.agent_profiles || [];
    if (profSel && profiles.length > 0) {
      profSel.replaceChildren(...profiles.map((p) => el('option', { value: p.id }, `${p.label} (${p.id})`)));
    }

    const eqHost = document.getElementById('sc-equipment-checks');
    if (eqHost) {
      eqHost.replaceChildren(
        ...scoutState.equipment.map((item) => {
          const id = `sc-eq-${item.id}`;
          const badge = item.has_token
            ? el('span', { class: 'pill pill-ok' }, `token ${item.token_hint}`)
            : item.requires_token
              ? el('span', { class: 'pill pill-warn' }, 'missing token')
              : el('span', { class: 'pill pill-muted' }, 'ready');
          return el('label', { class: 'scout-eq-check', for: id }, [
            el('input', { type: 'checkbox', id, name: 'equipment', value: item.id, checked: Boolean(item.enabled) }),
            el('span', { class: 'scout-eq-check-text' }, [el('strong', {}, item.name), badge]),
          ]);
        }),
      );
    }

    const errBox = document.getElementById('sc-new-error');
    if (errBox) {
      errBox.hidden = true;
      errBox.textContent = '';
    }

    const refEl = document.getElementById('sc-campaign-ref');
    if (refEl) refEl.value = fill?.campaignRef ?? '';
    if (fill) {
      document.getElementById('sc-topic').value = fill.topic;
      document.getElementById('sc-objective').value = fill.objective ?? '';
    }

    dlg.showModal();
    document.getElementById('sc-topic')?.focus();
  }

  function openEquipmentDialog() {
    const dlg = document.getElementById('scout-equipment-dialog');
    if (!dlg) return;
    renderEquipmentDialogBody();
    dlg.showModal();
  }

  function renderEquipmentDialogBody() {
    const host = document.getElementById('scout-equipment-list');
    if (!host) return;

    host.replaceChildren(
      ...scoutState.equipment.map((item) => {
        const enabledId = `eq-en-${item.id}`;
        const tokId = `eq-tok-${item.id}`;
        const engId = `eq-eng-${item.id}`;

        const enBox = el('input', { type: 'checkbox', id: enabledId, checked: Boolean(item.enabled) });

        const tokInput = el('input', {
          type: 'password',
          id: tokId,
          class: 'text-input',
          autocomplete: 'new-password',
          autocorrect: 'off',
          autocapitalize: 'none',
          spellcheck: 'false',
          placeholder: item.has_token
            ? `Saved (${item.token_hint}) — enter a new one to replace`
            : item.env_var
              ? `Enter token for ${item.env_var}`
              : 'Optional API key',
        });

        const revealBtn = el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            'aria-pressed': 'false',
            'aria-label': `Show or hide token for ${item.name}`,
            onClick: () => {
              const show = tokInput.type === 'password';
              tokInput.type = show ? 'text' : 'password';
              revealBtn.setAttribute('aria-pressed', String(show));
              revealBtn.textContent = show ? 'Hide' : 'Show';
            },
          },
          'Show',
        );

        let engineSelect = null;
        if (item.id === 'agent-browser') {
          const curEng = item.options?.search_engine || 'google';
          engineSelect = el(
            'select',
            { id: engId, class: 'select-compact' },
            ['google', 'duckduckgo', 'bing', 'scholar'].map((eng) => el('option', { value: eng, selected: eng === curEng }, eng)),
          );
        }

        const saveItem = async (clearToken = false) => {
          const payload = { enabled: enBox.checked };
          if (clearToken) {
            payload.token = '';
          } else if (tokInput.value.trim() !== '') {
            payload.token = tokInput.value.trim();
          }
          if (engineSelect) {
            payload.options = { ...(item.options || {}), search_engine: engineSelect.value };
          }
          try {
            await apiFetch(`/v1/scout/equipment/${encodeURIComponent(item.id)}`, {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(payload),
            });
            tokInput.value = '';
            await refreshData();
            renderEquipmentDialogBody();
            render();
            showBanner(`Saved equipment: ${item.name}`);
          } catch (err) {
            showBanner(`Failed to save equipment: ${err.message}`, 'error');
          }
        };

        return el('article', { class: 'scout-equip-card' }, [
          el('div', { class: 'scout-equip-head' }, [
            el('label', { class: 'checkbox-inline', for: enabledId }, [enBox, el('strong', {}, item.name)]),
            el('div', { class: 'scout-equip-badges' }, [
              el('span', { class: 'pill pill-muted' }, CATEGORY_LABELS[item.category] || item.category),
              item.env_var ? el('code', { class: 'md-code' }, item.env_var) : '',
              item.has_token
                ? el('span', { class: 'pill pill-ok' }, `Token ${item.token_hint}`)
                : item.requires_token
                  ? el('span', { class: 'pill pill-warn' }, 'Token required')
                  : el('span', { class: 'pill pill-muted' }, 'No token needed'),
            ]),
          ]),
          item.description ? el('p', { class: 'mono-meta' }, item.description) : '',
          engineSelect
            ? el('div', { class: 'scout-equip-option-row' }, [
                el('label', { for: engId, class: 'field-label' }, 'Default browser search engine'),
                engineSelect,
              ])
            : '',
          el('div', { class: 'scout-equip-token-row' }, [
            el('label', { for: tokId, class: 'sr-only' }, `API token for ${item.name}`),
            tokInput,
            revealBtn,
            el('button', { type: 'button', class: 'btn btn-primary btn-xs', onClick: () => void saveItem(false) }, 'Save'),
            item.has_token
              ? el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => void saveItem(true) }, 'Clear token')
              : '',
            !item.builtin
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-danger btn-xs',
                    onClick: async () => {
                      try {
                        await apiFetch(`/v1/scout/equipment/${encodeURIComponent(item.id)}`, { method: 'DELETE' });
                        await refreshData();
                        renderEquipmentDialogBody();
                        render();
                      } catch (err) {
                        showBanner(`Delete failed: ${err.message}`, 'error');
                      }
                    },
                  },
                  'Delete',
                )
              : '',
          ]),
        ]);
      }),
    );
  }

  async function openPreviewDialog(id) {
    const dlg = document.getElementById('scout-preview-dialog');
    if (!dlg) return;
    try {
      const prev = await apiFetch(`/v1/scout/expeditions/${encodeURIComponent(id)}/preview`);
      const cmdEl = document.getElementById('sc-preview-cmd');
      const briefEl = document.getElementById('sc-preview-brief');
      const envEl = document.getElementById('sc-preview-env');
      if (cmdEl) cmdEl.value = prev.command_preview || '(no CLI command for this mode)';
      if (briefEl) briefEl.value = prev.brief_preview || '';
      if (envEl) {
        const names = prev.env_var_names?.length ? prev.env_var_names.join(', ') : 'no extra ENV variables';
        envEl.textContent = `Injected ENV variables (values hidden): ${names}`;
      }
      dlg.showModal();
    } catch (err) {
      showBanner(`Could not load preview: ${err.message}`, 'error');
    }
  }

  function bindDialogEvents() {
    document.getElementById('scout-new-btn')?.addEventListener('click', openNewExpeditionDialog);
    document.getElementById('scout-equip-btn')?.addEventListener('click', openEquipmentDialog);

    const newForm = document.getElementById('scout-new-form');
    newForm?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const topicEl = document.getElementById('sc-topic');
      const errBox = document.getElementById('sc-new-error');
      const topic = topicEl?.value.trim() || '';
      if (!topic) {
        if (errBox) {
          errBox.textContent = 'Enter a research topic (e.g. tokenizer from scratch).';
          errBox.hidden = false;
        }
        topicEl?.focus();
        return;
      }

      const checkedEquip = Array.from(document.querySelectorAll('#sc-equipment-checks input[name="equipment"]:checked')).map((n) => n.value);
      const runtimeMode = document.querySelector('input[name="sc-runtime"]:checked')?.value || 'rex';
      const maxTurns = Number(document.getElementById('sc-max-turns')?.value || 40);
      const timeoutMin = Number(document.getElementById('sc-timeout-min')?.value || 45);
      const sandboxEnabled = Boolean(document.getElementById('sc-sandbox-enabled')?.checked);
      const marimoPort = Number(document.getElementById('sc-marimo-port')?.value || 2718);

      try {
        const created = await apiFetch('/v1/scout/expeditions', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            topic,
            objective: document.getElementById('sc-objective')?.value.trim() || '',
            campaign_ref: document.getElementById('sc-campaign-ref')?.value || undefined,
            project: document.getElementById('sc-project')?.value || '',
            runtime_mode: runtimeMode,
            profile: document.getElementById('sc-profile')?.value || 'agy',
            model: document.getElementById('sc-model')?.value.trim() || '',
            effort: document.getElementById('sc-effort')?.value || 'high',
            auto_start: Boolean(document.getElementById('sc-autostart')?.checked),
            budget: { max_turns: maxTurns, timeout_minutes: timeoutMin },
            sandbox: sandboxEnabled ? { enabled: true, marimo_port: marimoPort } : undefined,
            equipment_ids: checkedEquip,
          }),
        });
        scoutState.activeId = created.id;
        scoutState.activeDetail = created;
        scoutState.editingPlan = false;
        scoutState.editingReport = false;
        newForm.reset();
        document.getElementById('scout-new-dialog')?.close();
        await refreshData();
        showBanner(`Scholar charted expedition “${created.topic}” (${created.waypoints.length} waypoints).`);
        render();
      } catch (err) {
        if (errBox) {
          errBox.textContent = err.message;
          errBox.hidden = false;
        }
      }
    });

    const addEquipForm = document.getElementById('scout-add-equip-form');
    addEquipForm?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const id = document.getElementById('sc-custom-id')?.value.trim().toLowerCase() || '';
      const name = document.getElementById('sc-custom-name')?.value.trim() || '';
      const envVar = document.getElementById('sc-custom-env')?.value.trim().toUpperCase() || '';
      const desc = document.getElementById('sc-custom-desc')?.value.trim() || '';
      const token = document.getElementById('sc-custom-token')?.value.trim() || '';
      if (!id || !name) {
        showBanner('Enter an ID (e.g. perplexity) and tool name.', 'error');
        return;
      }
      try {
        await apiFetch(`/v1/scout/equipment/${encodeURIComponent(id)}`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            name,
            category: 'custom',
            description: desc,
            env_var: envVar,
            requires_token: Boolean(envVar),
            enabled: true,
            token: token || undefined,
          }),
        });
        addEquipForm.reset();
        await refreshData();
        renderEquipmentDialogBody();
        render();
        showBanner(`Added tool “${name}” to equipment.`);
      } catch (err) {
        showBanner(`Failed to add tool: ${err.message}`, 'error');
      }
    });

    document.getElementById('sc-copy-cmd-btn')?.addEventListener('click', () => {
      const val = document.getElementById('sc-preview-cmd')?.value || '';
      if (val) void copyText(val, 'Copied Scout CLI command.');
    });

    document.getElementById('sc-copy-brief-btn')?.addEventListener('click', () => {
      const val = document.getElementById('sc-preview-brief')?.value || '';
      if (val) void copyText(val, 'Copied Scholar/Scout brief.');
    });
  }

  return {
    openNewExpeditionDialog,
    openEquipmentDialog,
    renderEquipmentDialogBody,
    openPreviewDialog,
    bindDialogEvents,
  };
}
