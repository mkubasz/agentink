/* Estate Steward Slide-Over Sheet renderer: quick provider/model bar,
   tool call cards with approval alerts, and streaming message list. */

import {
  ShadAlert,
  ShadBadge,
  ShadCollapsible,
  ShadSegmented,
  uiEl,
} from '/assets/ui-primitives.js';
import { persistPermissionMode } from '/assets/steward/i18n.js';

function formatToolJSON(obj) {
  try {
    return JSON.stringify(obj, null, 2);
  } catch {
    return String(obj);
  }
}

export function createStewardChatSheet(ctx) {
  const {
    state,
    host,
    permissions,
    tr,
    stewardName,
    getProvider,
    activeProviderObj,
    appendRenderedMarkdown,
    openProfileDialog,
    sendMessage,
    openVizStudio,
    renderContextTray,
    onSessionConfigChange,
  } = ctx;

  function shortProviderSlug(active) {
    if (!active) return 'ai';
    const id = String(active.id || '').toLowerCase();
    if (id) return id.replace(/-cli$/, '').replace(/-api$/, '');
    return String(active.label || 'ai').split(/\s+/)[0].toLowerCase();
  }

  function buildBrainIcon() {
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', '0 0 16 16');
    svg.setAttribute('width', '13');
    svg.setAttribute('height', '13');
    svg.setAttribute('aria-hidden', 'true');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('stroke', 'currentColor');
    svg.setAttribute('stroke-width', '1.45');
    svg.setAttribute('stroke-linecap', 'round');
    svg.setAttribute('stroke-linejoin', 'round');
    svg.setAttribute('class', 'steward-brain-icon');
    for (const d of [
      'M8 3.2v9.6',
      'M8 4.2A2.1 2.1 0 0 0 4.3 5a2 2 0 0 0-.8 3.5 2.1 2.1 0 0 0 1.4 3.5A2.1 2.1 0 0 0 8 12.2',
      'M8 4.2A2.1 2.1 0 0 1 11.7 5a2 2 0 0 1 .8 3.5 2.1 2.1 0 0 1-1.4 3.5A2.1 2.1 0 0 1 8 12.2',
    ]) {
      const p = document.createElementNS(ns, 'path');
      p.setAttribute('d', d);
      svg.appendChild(p);
    }
    return svg;
  }

  function syncComposerModelSelect(active, modelList) {
    const sel = document.getElementById('steward-composer-model');
    if (!sel) return;
    sel.replaceChildren();
    const seen = new Set();
    for (const m of [state.selectedModel, ...modelList]) {
      if (!m || seen.has(m)) continue;
      seen.add(m);
      const opt = uiEl('option', { value: m, textContent: m });
      if (m === state.selectedModel) opt.selected = true;
      sel.appendChild(opt);
    }
    sel.hidden = sel.options.length === 0;
    sel.onchange = (e) => {
      if (state.selectedModel === e.target.value) return;
      state.selectedModel = e.target.value;
      if (typeof onSessionConfigChange === 'function') onSessionConfigChange();
      renderSheetHeaderControls();
    };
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
    const modelLabel = state.selectedModel || active.model || 'default';
    const effortLabel = state.selectedEffort !== null ? state.selectedEffort : (active.effort || '');
    hint.textContent = t.composerHint(active.label, modelLabel, effortLabel);
  }

  function renderSheetHeaderControls() {
    const bar = document.getElementById('steward-quick-bar');
    if (!bar) return;

    const wasOpen = Boolean(document.getElementById('steward-config-details')?.open);
    const t = tr();
    const providers = (state.config?.providers || []).filter((p) => p.enabled);
    const active = activeProviderObj();

    const providerSelect = uiEl('select', {
      id: 'steward-quick-provider',
      className: 'select-compact steward-quick-select',
      'aria-label': t.activeProvider,
      onChange: (e) => {
        if (state.selectedProviderId === e.target.value) return;
        state.selectedProviderId = e.target.value;
        const p = getProvider(state.selectedProviderId);
        state.selectedModel = p?.model || '';
        state.selectedEffort = p?.effort || '';
        if (typeof onSessionConfigChange === 'function') onSessionConfigChange();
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

    const modelList = active?.models?.length ? active.models : active?.model ? [active.model] : [];
    const modelSelect = uiEl('select', {
      id: 'steward-quick-model',
      className: 'select-compact steward-quick-model',
      'aria-label': t.fieldModel,
      onChange: (e) => {
        if (state.selectedModel === e.target.value) return;
        state.selectedModel = e.target.value;
        if (typeof onSessionConfigChange === 'function') onSessionConfigChange();
        renderSheetHeaderControls();
      },
    });
    const seenModels = new Set();
    for (const m of [state.selectedModel, ...modelList]) {
      if (!m || seenModels.has(m)) continue;
      seenModels.add(m);
      const opt = uiEl('option', { value: m, textContent: m });
      if (m === state.selectedModel) opt.selected = true;
      modelSelect.appendChild(opt);
    }

    const effortLevels = ['', 'none', 'low', 'medium', 'high', 'xhigh', 'max'];
    const curEffort = state.selectedEffort ?? active?.effort ?? '';
    const effortSelect = uiEl('select', {
      id: 'steward-quick-effort',
      className: 'select-compact steward-quick-effort',
      'aria-label': t.fieldEffort,
      title: t.fieldEffort,
      onChange: (e) => {
        if (state.selectedEffort === e.target.value) return;
        state.selectedEffort = e.target.value;
        if (typeof onSessionConfigChange === 'function') onSessionConfigChange();
        renderSheetHeaderControls();
      },
    });
    const allEfforts = effortLevels.includes(curEffort) ? effortLevels : [curEffort, ...effortLevels];
    for (const lvl of allEfforts) {
      const opt = uiEl('option', {
        value: lvl,
        textContent: lvl ? t.effortOption(lvl) : t.effortAuto,
      });
      if (lvl === curEffort) opt.selected = true;
      effortSelect.appendChild(opt);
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
        renderSheetHeaderControls();
      },
    });

    const statusBadge = active
      ? ShadBadge({
          label: active.available ? (active.kind === 'cli' ? t.cliReady : t.apiReady) : t.setupNeeded,
          variant: active.available ? 'success' : 'warning',
          title: active.status_hint || '',
        })
      : ShadBadge({ label: t.noProvider, variant: 'warning' });

    const modelShort = state.selectedModel || active?.model || 'default';
    const providerTag = shortProviderSlug(active);
    const effortShort = curEffort || 'auto';
    const permShort = permissions.mode === 'autonomous' ? t.permAutoShort : t.permAskShort;
    const readyDotClass = active?.available ? 'steward-ready-dot is-ok' : 'steward-ready-dot is-warn';

    const summary = uiEl(
      'summary',
      {
        className: 'steward-config-summary',
        title: active?.status_hint || `${providerTag}: ${modelShort} · ${effortShort} · ${permShort}`,
      },
      uiEl(
        'span',
        { className: 'steward-config-summary-main' },
        uiEl('span', { className: readyDotClass, 'aria-hidden': 'true' }),
        uiEl('span', { className: 'steward-shortcut-model' }, `${providerTag}: ${modelShort}`),
        uiEl(
          'span',
          { className: 'steward-shortcut-effort', title: t.fieldEffort },
          buildBrainIcon(),
          uiEl('span', {}, effortShort),
        ),
      ),
      uiEl(
        'span',
        { className: 'steward-config-summary-right' },
        uiEl('span', { className: 'steward-shortcut-perm' }, permShort),
        uiEl('span', { className: 'steward-shortcut-caret', 'aria-hidden': 'true' }, '▾'),
      ),
    );

    const drawer = uiEl(
      'div',
      { className: 'steward-config-drawer' },
      uiEl('div', { className: 'steward-quick-row' }, providerSelect, modelSelect),
      uiEl('div', { className: 'steward-quick-row steward-quick-meta' }, effortSelect, permSeg, statusBadge),
    );

    const details = uiEl('details', { id: 'steward-config-details', className: 'steward-config-details' }, summary, drawer);
    if (wasOpen) details.open = true;

    bar.replaceChildren(details);
    syncComposerModelSelect(active, modelList);
    renderSheetFooterHint();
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

  function renderWelcomeBlock(t, name, active) {
    const setupWarn =
      active && !active.available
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

    return uiEl(
      'div',
      { className: 'steward-welcome' },
      uiEl('p', { className: 'steward-welcome-title', textContent: t.welcomeTitle }),
      uiEl('p', { className: 'steward-welcome-sub', textContent: t.welcomeSub(name) }),
      setupWarn,
      chips,
    );
  }

  function renderSheetMessages() {
    const list = document.getElementById('steward-messages');
    if (!list) return;

    const t = tr();
    const name = stewardName();
    const nodes = [];
    const active = activeProviderObj();

    if (state.items.length === 0 && !state.streamingText && !state.streamingThinking) {
      nodes.push(renderWelcomeBlock(t, name, active));
    }

    for (const item of state.items) {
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
        const hasRichVisual = /```mermaid|\|---|\bgraph\b|\bgraf\b|\bdecyzj|\bdecision/i.test(item.text);
        const vizAction =
          typeof openVizStudio === 'function' && (hasRichVisual || item.text.length > 260)
            ? uiEl(
                'div',
                { className: 'steward-msg-actions' },
                uiEl('button', {
                  type: 'button',
                  className: 'btn btn-quiet btn-xs',
                  textContent: t.openVizBtn || '⤢ Open in Viz Studio',
                  onClick: () => openVizStudio({ mode: hasRichVisual ? 'canvas' : 'graph', title: 'Steward Visual Analysis', markdown: item.text }),
                }),
              )
            : null;
        nodes.push(
          uiEl(
            'div',
            { className: 'steward-msg steward-msg-assistant' },
            uiEl('div', { className: 'steward-msg-role', textContent: name }),
            body,
            vizAction,
          ),
        );
      } else if (item.kind === 'tool') {
        nodes.push(renderToolCard(item));
      } else if (item.kind === 'error') {
        nodes.push(ShadAlert({ variant: 'destructive', title: t.stewardError(name), description: item.text }));
      }
    }

    if (state.streamingThinking) {
      nodes.push(
        ShadCollapsible({
          label: t.thinkingLabel,
          statusBadge: ShadBadge({ label: t.liveBadge, variant: 'agent' }),
          content: uiEl('pre', { className: 'steward-thinking-pre', textContent: state.streamingThinking }),
          defaultOpen: false,
          className: 'steward-thinking-card',
        }),
      );
    }

    if (state.streamingText) {
      const body = uiEl('div', { className: 'steward-msg-body md-prose' });
      appendRenderedMarkdown(body, host.renderMarkdown(state.streamingText));
      nodes.push(
        uiEl(
          'div',
          { className: 'steward-msg steward-msg-assistant is-streaming' },
          uiEl('div', { className: 'steward-msg-role', textContent: t.roleWriting(name) }),
          body,
        ),
      );
    } else if (state.busy) {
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
    if (typeof renderContextTray === 'function') renderContextTray();
  }

  function syncComposerBusyState() {
    const input = document.getElementById('steward-input');
    const sendBtn = document.getElementById('steward-send-btn');
    const stopBtn = document.getElementById('steward-stop-btn');
    if (input) input.disabled = state.busy;
    if (sendBtn) sendBtn.hidden = state.busy;
    if (stopBtn) stopBtn.hidden = !state.busy;
  }

  return {
    renderSheetHeaderControls,
    renderSheetFooterHint,
    renderSheetMessages,
    syncComposerBusyState,
  };
}
