/* Focused Zen Mode workspace controller (INK-23).
   Strict CSP: pure DOM nodes via el()/createElement/textContent/classList only,
   CSSOM style assignments for dynamic fixed popover coordinates. */

import { setChildren } from '../core/dom.js';
import { attachComposerEnhancements } from '../attachments.js';
import { renderInlineMarkdown, renderMarkdown } from '../markdown.js';
import { createMissionChanges } from '../mission-changes.js';
import { bindImeSafeEnterSubmit, createTimelineView, permissionQuickActions } from '../mission-timeline.js';
import { normalizeStewardLanguage, panelText } from '../steward/i18n.js';
import { canFocus, canStop, changesKey, waitView } from './mission-waiting.js';
import {
  buildConfirmAnswerPayload,
  buildQuestionAnswerControls,
  isClosedQuestionStatus,
  readAnswerFormFields,
  syncAnswerModeUIForForm,
  validateAnswerSubmission,
} from './question-dialog.js';
import {
  ZEN_SCOPE_STORAGE_KEY,
  ZEN_TAB_ORDER_KEY,
  buildCommandPickerItems,
  createNeovimChordState,
  dismissAllFinishedTabs,
  dismissPinnedTab,
  extractCapturedCommands,
  formatSilenceDuration,
  isTerminalStatus,
  loadZenPreference,
  moveZenTabByDelta,
  reorderZenTabs,
  saveZenPreference,
  selectVisibleZenTabs,
  stepNeovimChord,
  syncPinnedFinishedTabs,
} from './zen-state.js';

export const ZEN_DECISION_IDS = {
  form: 'zen-q-answer-form',
  clearChoiceBtn: 'zen-q-clear-choice-btn',
  noteInput: 'zen-q-note-input',
  clarifyHint: 'zen-q-clarify-hint',
  submitBtn: 'zen-q-submit-btn',
  formError: 'zen-q-form-error',
};

const SPEC_STEPS = ['An', 'Re', 'Ar', 'Dev', 'QA'];
const SILENCE_REFRESH_MS = 60_000;
const CHORD_TIMEOUT_MS = 1000;
const CHANGES_CACHE_TTL_MS = 20_000;

function resolveSpecStageInfo(spec, t) {
  if (!spec) return null;
  const raw = String(spec.step || spec.column || '').trim().toLowerCase();
  const status = String(spec.status || '').trim().toLowerCase();
  if (status === 'done' || raw === 'done' || raw === 'closed' || raw === 'archived') {
    return { stepIdx: 5, label: t.zenStageDone, showTrack: true };
  }
  if (raw.includes('analyst') || raw.includes('analiz') || raw === 'an') {
    return { stepIdx: 0, label: 'Analyst', showTrack: true };
  }
  if (raw.includes('research') || raw.includes('badan') || raw === 're') {
    return { stepIdx: 1, label: 'Researcher', showTrack: true };
  }
  if (raw.includes('architect') || raw.includes('architekt') || raw === 'ar') {
    return { stepIdx: 2, label: 'Architect', showTrack: true };
  }
  if (raw.includes('dev') || raw.includes('implement') || raw.includes('build')) {
    return { stepIdx: 3, label: 'Developer', showTrack: true };
  }
  if (raw.includes('qa') || raw.includes('review') || raw.includes('verify') || raw.includes('test')) {
    return { stepIdx: 4, label: 'QA', showTrack: true };
  }
  const label = String(spec.column || spec.step || spec.status || '').trim();
  return label ? { stepIdx: -1, label, showTrack: false } : null;
}

function isEditableNode(node) {
  if (!node || node.nodeType !== 1) return false;
  const tag = node.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (node.isContentEditable) return true;
  return Boolean(node.closest?.('[contenteditable], .cm-editor'));
}

function hasOpenModalDialog() {
  if (typeof document === 'undefined') return false;
  for (const dlg of document.querySelectorAll('dialog[open]')) {
    if (dlg.id === 'steward-sheet') continue;
    return true;
  }
  return false;
}

function normalizeChordAction(action) {
  if (!action) return null;
  if (typeof action === 'string') return { type: action };
  if (typeof action === 'object') {
    const type = String(action.type || action.kind || action.action || '').trim();
    if (!type) return null;
    return { ...action, type };
  }
  return null;
}

function defaultEl(tag, attrs = {}, ...kids) {
  const node = document.createElement(tag);
  for (const [key, val] of Object.entries(attrs || {})) {
    if (val === undefined || val === null || val === false) continue;
    if (key === 'class' || key === 'className') {
      node.className = Array.isArray(val) ? val.filter(Boolean).join(' ') : String(val);
    } else if (key === 'dataset' && typeof val === 'object') {
      for (const [dk, dv] of Object.entries(val)) {
        if (dv !== undefined && dv !== null) node.dataset[dk] = String(dv);
      }
    } else if (key.startsWith('on') && typeof val === 'function') {
      node.addEventListener(key.slice(2).toLowerCase(), val);
    } else if (typeof val === 'boolean') {
      node.setAttribute(key, '');
      if (key in node) node[key] = true;
    } else if (key === 'value' && 'value' in node) {
      node.value = String(val);
    } else {
      node.setAttribute(key, String(val));
    }
  }
  for (const kid of kids.flat(Infinity)) {
    if (kid === null || kid === undefined || typeof kid === 'boolean') continue;
    if (typeof kid === 'object' && typeof kid.nodeType === 'number') node.appendChild(kid);
    else node.appendChild(document.createTextNode(String(kid)));
  }
  return node;
}

export function createZenController(deps = {}) {
  const {
    el = defaultEl,
    apiFetch,
    showBanner = () => {},
    refreshAll = async () => {},
    getMissions = () => [],
    getProjects = () => [],
    getProjectFilter = () => '',
    getPendingInbox = () => [],
    getHubStatus = () => null,
    getOrders = () => [],
    getSpecs = () => [],
    isMissionsLoaded = () => true,
    sendMissionInput,
    focusMission,
    stopMission,
    reopenMission,
    openMissionDialog,
    openQuestionDialog,
    onOpenFile,
    onOpenCode,
    askStewardAboutDecision,
    onExitZen,
    onToggleSteward,
    onActiveMissionChange,
    onQuestionsAnswered,
    storage = typeof globalThis !== 'undefined' ? globalThis.localStorage : null,
    now = () => Date.now(),
    rootEl = null,
  } = deps;

  const ui = {
    visible: false,
    built: false,
    eventsBound: false,
    scope: loadZenPreference(ZEN_SCOPE_STORAGE_KEY, 'all', storage) === 'project' ? 'project' : 'all',
    localProject: '',
    pinnedIds: [],
    prevActiveIds: new Set(),
    customOrder: (() => {
      const saved = loadZenPreference(ZEN_TAB_ORDER_KEY, [], storage);
      return Array.isArray(saved) ? saved.filter((id) => typeof id === 'string') : [];
    })(),
    activeMissionId: '',
    lastActiveMissionId: '',
    subViewByMission: new Map(),
    draftsByMission: new Map(),
    composerBoundId: '',
    sendingIds: new Set(),
    stopConfirmId: '',
    stopConfirmTimer: null,
    attachedTimelineId: '',
    attachedTimelineLive: false,
    attachedGroupTools: true,
    diffShownFor: '',
    diffFilterQuery: '',
    diffCmdsOpen: false,
    unreadCount: 0,
    draggedTabId: '',
    cmdPickerOpen: false,
    cmdPickerQuery: '',
    cmdPickerActiveIdx: 0,
    shortcutsOpen: false,
    chordState: createNeovimChordState(),
    chordTimer: null,
    silenceTimer: null,
    visibleTabs: [],
    unattachedQuestions: [],
    finishedPinnedCount: 0,
    lastSnapshotKey: '',
    langObserver: null,
  };

  const decisionState = {
    fetchSeq: 0,
    questionId: '',
    loading: false,
    error: '',
    submitting: false,
    collapsed: false,
    cache: new Map(),
    staleIds: new Set(),
    drafts: new Map(),
    renderedKey: '',
  };

  const changesSummaryCache = new Map();
  const refs = {};
  let timeline = null;
  let changes = null;
  let composerEnhancements = null;

  function getRoot() {
    return rootEl || (typeof document !== 'undefined' ? document.getElementById('view-zen') : null);
  }

  function getLang() {
    return normalizeStewardLanguage(typeof document !== 'undefined' ? document.documentElement.lang : 'en');
  }

  function currentText() {
    return panelText(getLang());
  }

  function isLaunchEnabled() {
    return Boolean(getHubStatus?.()?.agent_launch_enabled);
  }

  function projectLabel(slug) {
    if (!slug) return '';
    const match = (getProjects?.() ?? []).find((p) => p.slug === slug);
    return match?.name || slug;
  }

  function stateLabel(tabState, t = currentText()) {
    switch (tabState) {
      case 'decision':
        return t.zenStateDecision;
      case 'working':
        return t.zenStateWorking;
      case 'waiting':
        return t.zenStateWaiting;
      case 'finished':
        return t.zenStateFinished;
      default:
        return t.zenStateStopped;
    }
  }

  function reasonLabel(tab, t = currentText()) {
    if (!tab) return '';
    if (tab.mission?.activity_state === 'ended' && !tab.isTerminal) return t.zenReasonSessionEnded;
    if (tab.specDoneWhileOpen) return t.zenReasonSpecDone;
    if (tab.specBlocked) return t.zenReasonSpecBlocked;
    if (tab.isIdleStale) return t.zenReasonIdleStale;
    if (tab.stateReasonKey && typeof t[tab.stateReasonKey] === 'string') return t[tab.stateReasonKey];
    return '';
  }

  function getActiveTab() {
    if (!ui.visibleTabs.length) return null;
    const found = ui.visibleTabs.find((tab) => tab.id === ui.activeMissionId);
    return found || ui.visibleTabs[0] || null;
  }

  function getTabSubView(missionId) {
    return ui.subViewByMission.get(missionId) || 'chat';
  }

  function effectiveCapabilities(tab) {
    const launchOn = isLaunchEnabled();
    if (!tab) {
      return { canSend: false, canFocus: false, canStop: false, canReopen: false };
    }
    const m = tab.mission || {};
    const external = m.runtime_kind === 'external';
    const remote = Boolean(m.host);
    const active = m.status === 'running' || m.status === 'launching' || m.status === 'queued';
    return {
      canSend: Boolean(tab.canSend) && launchOn && !external && m.status === 'running',
      canFocus: canFocus(m, launchOn),
      canStop: canStop(m, launchOn),
      canReopen: Boolean(tab.canReopen) && launchOn && !active && !remote,
    };
  }

  function clearStopConfirm() {
    if (ui.stopConfirmTimer) {
      clearTimeout(ui.stopConfirmTimer);
      ui.stopConfirmTimer = null;
    }
    ui.stopConfirmId = '';
  }

  function clearChord() {
    ui.chordState = createNeovimChordState();
    if (ui.chordTimer) {
      clearTimeout(ui.chordTimer);
      ui.chordTimer = null;
    }
    renderChordPill('');
  }

  function renderChordPill(label) {
    if (!refs.chordPill) return;
    if (label) {
      refs.chordPill.textContent = label;
      refs.chordPill.hidden = false;
    } else {
      refs.chordPill.textContent = '';
      refs.chordPill.hidden = true;
    }
  }

  function buildStewardBtnIcon() {
    const existing = typeof document !== 'undefined' ? document.querySelector('#steward-topbar-btn svg') : null;
    if (existing) return existing.cloneNode(true);
    return el('span', { class: 'zen-tool-mono', 'aria-hidden': 'true' }, '✦');
  }

  function ensureDOM() {
    if (ui.built) return true;
    const root = getRoot();
    if (!root) return false;
    ui.built = true;

    const t = currentText();

    refs.exitArrow = el('span', { class: 'zen-exit-arrow', 'aria-hidden': 'true' }, '←');
    refs.exitLabel = el('span', { class: 'zen-exit-label' }, t.zenExit);
    refs.exitBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-exit-btn',
        class: 'zen-bar-btn zen-exit-btn',
        title: t.zenExitTitle,
        onClick: () => onExitZen?.(),
      },
      refs.exitArrow,
      refs.exitLabel,
      el('kbd', { class: 'zen-kbd-hint zen-kbd-desktop' }, '⌘\\'),
    );

    refs.scopeGroup = el('div', { id: 'zen-scope-group', class: 'zen-scope-group', role: 'group', 'aria-label': t.allProjects });
    refs.dismissFinishedBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-dismiss-finished-btn',
        class: 'zen-bar-btn zen-dismiss-finished-btn',
        hidden: true,
        onClick: () => handleDismissAllFinished(),
      },
      t.zenDismissFinished,
    );

    refs.newMissionBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-new-mission-btn',
        class: 'zen-bar-btn zen-new-mission-btn',
        onClick: () => openMissionDialog?.(),
      },
      t.zenNewMission,
    );

    refs.inboxPillLabel = el('span', { id: 'zen-inbox-pill-label' }, t.zenInboxPill(0));
    refs.inboxPill = el(
      'button',
      {
        type: 'button',
        id: 'zen-inbox-pill',
        class: 'zen-inbox-pill',
        hidden: true,
        title: t.zenInboxPillTitle,
        onClick: () => {
          const first = ui.unattachedQuestions[0];
          if (first) void openQuestionDialog?.(first.question_id);
        },
      },
      el('span', { class: 'zen-status-dot is-attention', 'aria-hidden': 'true' }),
      refs.inboxPillLabel,
    );

    refs.stewardLabel = el('span', { class: 'zen-steward-label' }, t.steward);
    refs.stewardBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-steward-btn',
        class: 'zen-bar-btn zen-steward-toggle',
        'aria-controls': 'steward-sheet',
        'aria-pressed': 'false',
        title: t.stewardTitle,
        onClick: () => {
          onToggleSteward?.();
          syncStewardButtonState();
        },
      },
      buildStewardBtnIcon(),
      refs.stewardLabel,
      el('kbd', { class: 'zen-kbd-hint zen-kbd-desktop' }, '⌘.'),
    );

    refs.topbar = el(
      'header',
      { id: 'zen-topbar', class: 'zen-topbar' },
      el(
        'div',
        { class: 'zen-topbar-left' },
        refs.exitBtn,
        el('span', { class: 'zen-bar-sep', 'aria-hidden': 'true' }),
        refs.scopeGroup,
        refs.dismissFinishedBtn,
      ),
      el(
        'div',
        { class: 'zen-topbar-right' },
        refs.newMissionBtn,
        refs.inboxPill,
        refs.stewardBtn,
      ),
    );

    refs.tabbar = el('div', { id: 'zen-tabbar', class: 'zen-tabbar', role: 'tablist', 'aria-label': t.zenTabsAria });
    refs.chordPill = el('span', { id: 'zen-chord-pill', class: 'zen-chord-pill', 'aria-live': 'polite', hidden: true });
    refs.shortcutsHint = el('span', { class: 'zen-shortcut-hint-text' }, t.zenShortcutsHint);
    refs.shortcutsBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-shortcuts-btn',
        class: 'zen-shortcuts-btn',
        'aria-expanded': 'false',
        'aria-controls': 'zen-shortcuts-popover',
        title: t.zenShortcutsBtnTitle,
        onClick: () => toggleShortcutsPopover(),
      },
      '?',
    );
    refs.tabbarWrap = el(
      'div',
      { class: 'zen-tabbar-wrap' },
      refs.tabbar,
      el(
        'div',
        { class: 'zen-tab-right-tools' },
        refs.chordPill,
        el('div', { class: 'zen-tab-shortcuts zen-kbd-desktop' }, refs.shortcutsHint, refs.shortcutsBtn),
      ),
    );

    refs.agentHeader = el('div', { id: 'zen-agent-header', class: 'zen-agent-header' });
    refs.decisionSlot = el('div', { id: 'zen-decision-slot', class: 'zen-decision-slot', hidden: true });
    refs.permSlot = el('div', { id: 'zen-perm-slot', class: 'zen-perm-slot', hidden: true });
    refs.emptyStage = el('div', { id: 'zen-empty-stage', class: 'zen-empty-stage', hidden: true });

    refs.timelineList = el('ul', {
      id: 'zen-timeline-list',
      class: 'zen-timeline-list timeline-list',
      tabindex: '0',
      role: 'region',
      'aria-label': t.zenTimelineAria,
    });
    refs.jumpPillText = el('span', { id: 'zen-jump-pill-text' }, t.zenJumpPill(0));
    refs.jumpPill = el(
      'button',
      {
        type: 'button',
        id: 'zen-jump-pill',
        class: 'zen-jump-pill',
        hidden: true,
        onClick: () => {
          timeline?.scrollToBottom?.();
          updateJumpPill(0);
        },
      },
      refs.jumpPillText,
    );
    refs.timelineWrap = el('div', { class: 'zen-timeline-wrap' }, refs.timelineList, refs.jumpPill);

    refs.diffFilterInput = el('input', {
      type: 'search',
      id: 'zen-diff-filter-input',
      class: 'zen-diff-filter-input',
      placeholder: t.zenDiffFilterPlaceholder,
      'aria-label': t.zenDiffFilterAria,
      onInput: () => {
        ui.diffFilterQuery = refs.diffFilterInput.value;
        applyDiffFileFilter();
      },
    });
    refs.diffChangesHost = el('div', { id: 'zen-diff-changes-host', class: 'mission-changes zen-diff-changes-host' });
    refs.diffCmdsSummary = el('summary', { class: 'zen-diff-cmds-summary' });
    refs.diffCmdsList = el('ul', { class: 'zen-diff-cmds-list' });
    refs.diffCmdsDetails = el(
      'details',
      {
        id: 'zen-diff-cmds-details',
        class: 'zen-diff-cmds-panel',
        onToggle: () => {
          ui.diffCmdsOpen = refs.diffCmdsDetails.open;
        },
      },
      refs.diffCmdsSummary,
      refs.diffCmdsList,
    );
    refs.diffPane = el(
      'section',
      { id: 'zen-diff-pane', class: 'zen-diff-pane', 'aria-label': t.zenSubviewDiff, hidden: true },
      el(
        'div',
        { class: 'zen-diff-pane-inner' },
        el('div', { class: 'zen-diff-filter-bar' }, refs.diffFilterInput),
        refs.diffChangesHost,
        refs.diffCmdsDetails,
      ),
    );

    refs.stageStrip = el('div', {
      id: 'zen-stage-strip',
      class: 'zen-stage-strip',
      'aria-label': t.zenStageStripAria,
      hidden: true,
    });

    refs.readonlyReason = el('span', { id: 'zen-readonly-reason', class: 'zen-readonly-reason' });
    refs.reopenBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-resume-session-btn',
        class: 'btn btn-quiet btn-xs',
        hidden: true,
        onClick: () => {
          const active = getActiveTab();
          if (active) void reopenMission?.(active.id);
        },
      },
      t.zenReopenBtn,
    );
    refs.readonlyBanner = el(
      'div',
      { id: 'zen-readonly-banner', class: 'zen-readonly-banner', hidden: true },
      el(
        'div',
        { class: 'zen-readonly-copy' },
        el('span', { class: 'zen-status-dot is-stopped', 'aria-hidden': 'true' }),
        refs.readonlyReason,
      ),
      refs.reopenBtn,
    );

    refs.attachmentsTray = el('div', { id: 'zen-attachments-tray', class: 'zen-attachments-tray attach-chips', hidden: true });
    refs.pathPicker = el('div', { id: 'zen-path-picker', class: 'zen-path-picker path-picker', hidden: true });
    refs.fileInput = el('input', { id: 'zen-file-input', type: 'file', multiple: true, hidden: true });
    refs.composerLabel = el('label', { class: 'sr-only', for: 'zen-chat-input' }, t.zenComposerLabel);
    refs.chatInput = el('textarea', {
      id: 'zen-chat-input',
      class: 'zen-chat-input',
      rows: '2',
      placeholder: t.zenComposerPlaceholder,
    });
    refs.cmdPickerBtnLabel = el('span', {}, t.zenCommandsBtn);
    refs.cmdPickerBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-cmd-picker-btn',
        class: 'zen-tool-btn',
        'aria-haspopup': 'listbox',
        'aria-expanded': 'false',
        'aria-controls': 'zen-cmd-popover',
        onClick: () => {
          if (ui.cmdPickerOpen) closeCommandPicker();
          else openCommandPicker('');
        },
      },
      el('span', { class: 'zen-tool-mono' }, '/'),
      refs.cmdPickerBtnLabel,
    );
    refs.attachPathLabel = el('span', {}, t.zenAttachPathBtn);
    refs.attachPathBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-attach-path-btn',
        class: 'zen-tool-btn',
      },
      el('span', { class: 'zen-tool-mono' }, '@'),
      refs.attachPathLabel,
    );
    refs.attachFileBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-attach-file-btn',
        class: 'zen-tool-btn',
      },
      t.zenAttachFileBtn,
    );
    refs.composerHint = el('span', { class: 'zen-composer-hint zen-kbd-desktop' }, t.zenComposerHint);
    refs.chatSend = el(
      'button',
      {
        type: 'submit',
        id: 'zen-chat-send',
        class: 'btn btn-primary zen-send-btn',
      },
      t.zenSendBtn,
    );
    refs.composerBox = el(
      'div',
      { id: 'zen-composer-box', class: 'zen-composer-box' },
      refs.composerLabel,
      refs.chatInput,
      el(
        'div',
        { class: 'zen-composer-bar' },
        el(
          'div',
          { class: 'zen-composer-tools' },
          refs.cmdPickerBtn,
          refs.attachPathBtn,
          refs.attachFileBtn,
          refs.composerHint,
        ),
        refs.chatSend,
      ),
    );
    refs.composerForm = el(
      'form',
      { id: 'zen-composer-form', class: 'zen-composer-form', novalidate: true },
      refs.attachmentsTray,
      refs.pathPicker,
      refs.fileInput,
      refs.composerBox,
    );
    refs.composerDock = el('div', { id: 'zen-composer-dock', class: 'zen-composer-dock' }, refs.readonlyBanner, refs.composerForm);

    refs.cmdPopover = el('div', {
      id: 'zen-cmd-popover',
      class: 'zen-cmd-popover',
      role: 'listbox',
      'aria-label': t.zenCommandsBtn,
      hidden: true,
    });
    refs.shortcutsPopover = el('div', {
      id: 'zen-shortcuts-popover',
      class: 'zen-shortcuts-popover',
      role: 'dialog',
      'aria-label': t.zenShortcutsTitle,
      hidden: true,
    });

    const mainCol = el(
      'div',
      { class: 'zen-main' },
      refs.tabbarWrap,
      refs.agentHeader,
      refs.decisionSlot,
      refs.permSlot,
      refs.emptyStage,
      refs.timelineWrap,
      refs.diffPane,
      refs.stageStrip,
      refs.composerDock,
    );
    const workspace = el('div', { class: 'zen-workspace' }, mainCol);

    setChildren(root, refs.topbar, workspace, refs.cmdPopover, refs.shortcutsPopover);

    // Wire horizontal mouse-wheel scroll on tab strip
    refs.tabbar.addEventListener(
      'wheel',
      (ev) => {
        if (refs.tabbar.scrollWidth <= refs.tabbar.clientWidth) return;
        if (Math.abs(ev.deltaY) > Math.abs(ev.deltaX)) {
          ev.preventDefault();
          refs.tabbar.scrollLeft += ev.deltaY;
        }
      },
      { passive: false },
    );

    // Capture-phase keydown on chat input so Command Picker arrows/Enter intercept before Enter-to-submit
    refs.chatInput.addEventListener(
      'keydown',
      (ev) => {
        if (!ui.cmdPickerOpen) return;
        const flat = getFlatPickerItems();
        if (ev.key === 'ArrowDown') {
          ev.preventDefault();
          ev.stopImmediatePropagation();
          if (flat.length) {
            ui.cmdPickerActiveIdx = (ui.cmdPickerActiveIdx + 1) % flat.length;
            renderCommandPicker();
          }
        } else if (ev.key === 'ArrowUp') {
          ev.preventDefault();
          ev.stopImmediatePropagation();
          if (flat.length) {
            ui.cmdPickerActiveIdx = (ui.cmdPickerActiveIdx - 1 + flat.length) % flat.length;
            renderCommandPicker();
          }
        } else if ((ev.key === 'Enter' || ev.key === 'Tab') && !ev.shiftKey) {
          if (flat[ui.cmdPickerActiveIdx]) {
            ev.preventDefault();
            ev.stopImmediatePropagation();
            applyCommandPickerItem(flat[ui.cmdPickerActiveIdx]);
          }
        } else if (ev.key === 'Escape') {
          ev.preventDefault();
          ev.stopImmediatePropagation();
          closeCommandPicker();
        }
      },
      true,
    );

    refs.chatInput.addEventListener('input', () => {
      const val = refs.chatInput.value;
      if (ui.composerBoundId) ui.draftsByMission.set(ui.composerBoundId, val);
      if (val.startsWith('/')) {
        openCommandPicker(val.slice(1));
      } else if (ui.cmdPickerOpen) {
        closeCommandPicker();
      }
    });

    composerEnhancements = attachComposerEnhancements({
      el,
      showBanner,
      dropZoneEl: refs.composerBox,
      textarea: refs.chatInput,
      chipsEl: refs.attachmentsTray,
      fileInputEl: refs.fileInput,
      attachFileBtn: refs.attachFileBtn,
      attachPathBtn: refs.attachPathBtn,
      pathPickerEl: refs.pathPicker,
      getScope: () => {
        const active = getActiveTab();
        return {
          project: active?.mission?.project || '',
          cwd: active?.mission?.cwd || '',
        };
      },
      onOpenFile,
    });

    bindImeSafeEnterSubmit(refs.chatInput, refs.composerForm);

    refs.composerForm.addEventListener('submit', (ev) => {
      ev.preventDefault();
      void submitComposerText();
    });

    timeline = createTimelineView({
      el,
      showBanner,
      listEl: refs.timelineList,
      onOpenFile,
      onOpenCode,
      onOpenDiff: ({ path, line }) => {
        const active = getActiveTab();
        if (active) openDiffSubView(active.id, { path, line });
      },
      groupTools: true,
      onUnreadChange: (count) => updateJumpPill(count),
      onRecordsChange: (records) => handleTimelineRecords(records),
    });

    changes = createMissionChanges({
      el,
      paneEl: refs.diffChangesHost,
      onOpenFile,
      onCount: (missionId, data) => handleChangesCount(missionId, data),
      isLive: (missionId) => !isTerminalStatus(ui.visibleTabs.find((tab) => tab.id === missionId)?.mission?.status),
      storage,
    });

    return true;
  }

  function syncStewardButtonState() {
    if (!refs.stewardBtn) return;
    const ws = typeof document !== 'undefined' ? document.getElementById('app-workspace') : null;
    const sheet = typeof document !== 'undefined' ? document.getElementById('steward-sheet') : null;
    const isOpen = Boolean(
      ws?.classList.contains('is-steward-open') ||
        sheet?.hasAttribute('open') ||
        sheet?.matches?.(':popover-open'),
    );
    refs.stewardBtn.classList.toggle('is-active', isOpen);
    refs.stewardBtn.setAttribute('aria-pressed', String(isOpen));
  }

  function applyStaticI18n() {
    if (!ui.built) return;
    const t = currentText();
    refs.exitLabel.textContent = t.zenExit;
    refs.exitBtn.title = t.zenExitTitle;
    refs.dismissFinishedBtn.textContent = t.zenDismissFinished;
    refs.newMissionBtn.textContent = t.zenNewMission;
    refs.inboxPill.title = t.zenInboxPillTitle;
    refs.stewardLabel.textContent = t.steward;
    refs.stewardBtn.title = t.stewardTitle;
    refs.tabbar.setAttribute('aria-label', t.zenTabsAria);
    refs.shortcutsHint.textContent = t.zenShortcutsHint;
    refs.shortcutsBtn.title = t.zenShortcutsBtnTitle;
    refs.timelineList.setAttribute('aria-label', t.zenTimelineAria);
    refs.diffPane.setAttribute('aria-label', t.zenSubviewDiff);
    refs.diffFilterInput.placeholder = t.zenDiffFilterPlaceholder;
    refs.diffFilterInput.setAttribute('aria-label', t.zenDiffFilterAria);
    refs.stageStrip.setAttribute('aria-label', t.zenStageStripAria);
    refs.composerLabel.textContent = t.zenComposerLabel;
    refs.cmdPickerBtnLabel.textContent = t.zenCommandsBtn;
    refs.attachPathLabel.textContent = t.zenAttachPathBtn;
    refs.attachFileBtn.textContent = t.zenAttachFileBtn;
    refs.composerHint.textContent = t.zenComposerHint;
    refs.reopenBtn.textContent = t.zenReopenBtn;
    refs.cmdPopover.setAttribute('aria-label', t.zenCommandsBtn);
    refs.shortcutsPopover.setAttribute('aria-label', t.zenShortcutsTitle);
  }

  function updateJumpPill(count) {
    ui.unreadCount = Math.max(0, Number(count) || 0);
    if (!refs.jumpPill || !refs.jumpPillText) return;
    if (ui.unreadCount > 0 && ui.visible) {
      const active = getActiveTab();
      const subView = active ? getTabSubView(active.id) : 'chat';
      refs.jumpPillText.textContent = currentText().zenJumpPill(ui.unreadCount);
      refs.jumpPill.hidden = subView === 'diff';
    } else {
      refs.jumpPill.hidden = true;
    }
  }

  function handleTimelineRecords(records) {
    const active = getActiveTab();
    if (!active) return;
    const arr = Array.isArray(records) ? records : [];
    const last = arr[arr.length - 1];
    if (last && last.kind === 'tool_end') {
      const toolLower = String(last.tool || '').toLowerCase();
      if (['write', 'edit', 'multiedit', 'edit_file', 'write_file'].includes(toolLower)) {
        changesSummaryCache.delete(active.id);
        void ensureChangesSummary(active.id);
      }
    }
    renderAgentHeader(active);
    renderStageStrip(active);
    if (getTabSubView(active.id) === 'diff') {
      renderDiffCommands(active);
    }
    notifyActiveMissionIfChanged();
  }

  function handleChangesCount(missionId, data) {
    if (!missionId) return;
    changesSummaryCache.set(missionId, { at: now(), data: data || null });
    const active = getActiveTab();
    if (active && active.id === missionId) {
      renderAgentHeader(active);
      renderStageStrip(active);
    }
  }

  async function ensureChangesSummary(missionId) {
    if (!missionId || !changes) return;
    const cached = changesSummaryCache.get(missionId);
    if (cached && now() - cached.at < CHANGES_CACHE_TTL_MS) return;
    changesSummaryCache.set(missionId, { at: now(), data: cached?.data ?? null, pending: true });
    const data = await changes.count(missionId);
    handleChangesCount(missionId, data);
  }

  function getMissionCapturedCommands(tab) {
    if (!tab) return { active: [], finished: [], latest: '' };
    const recs = timeline && ui.attachedTimelineId === tab.id ? timeline.getRecords?.() ?? [] : [];
    return extractCapturedCommands(tab.mission, recs);
  }

  function applyDiffFileFilter() {
    if (!refs.diffChangesHost) return;
    const q = ui.diffFilterQuery.trim().toLowerCase();
    for (const btn of refs.diffChangesHost.querySelectorAll('.mc-file[data-path]')) {
      const path = String(btn.dataset.path || '').toLowerCase();
      const li = btn.closest('li');
      if (li) li.hidden = Boolean(q && !path.includes(q));
    }
  }

  function renderDiffCommands(tab) {
    if (!refs.diffCmdsDetails || !refs.diffCmdsSummary || !refs.diffCmdsList) return;
    const t = currentText();
    const cmds = getMissionCapturedCommands(tab);
    const all = [...cmds.active, ...cmds.finished];
    refs.diffCmdsDetails.open = Boolean(ui.diffCmdsOpen);
    setChildren(
      refs.diffCmdsSummary,
      el('span', {}, t.zenCmdsHeading(all.length)),
      el('span', { class: 'mono-meta' }, ui.diffCmdsOpen ? '▾' : '▸'),
    );

    if (!all.length) {
      setChildren(refs.diffCmdsList, el('li', { class: 'mono-meta' }, t.zenCmdsEmpty));
      return;
    }

    const statusLabel = (st) => {
      if (st === 'running') return t.zenCmdStatusRunning;
      if (st === 'failed') return t.zenCmdStatusFailed;
      return t.zenCmdStatusDone;
    };

    const rows = all.map((c) => {
      const dotClass = c.status === 'failed' ? 'is-stopped' : c.status === 'running' ? 'is-working' : 'is-finished';
      return el(
        'li',
        { class: `zen-diff-cmd-item${c.status === 'failed' ? ' is-failed' : ''}`, title: c.command },
        el(
          'span',
          { class: 'zen-diff-cmd-main' },
          el('span', { class: `zen-status-dot ${dotClass}`, 'aria-hidden': 'true' }),
          el('span', { class: 'zen-diff-cmd-text' }, c.command),
        ),
        el('span', { class: 'zen-diff-cmd-status' }, statusLabel(c.status)),
      );
    });
    setChildren(refs.diffCmdsList, ...rows);
  }

  function openDiffSubView(missionId, land = null, openCmds = false) {
    if (!missionId) return;
    ui.subViewByMission.set(missionId, 'diff');
    if (openCmds) ui.diffCmdsOpen = true;
    const active = getActiveTab();
    if (active && active.id === missionId) {
      syncSubViewStage(active, land);
      renderAgentHeader(active);
      renderStageStrip(active);
    } else {
      render();
    }
  }

  function setTabSubView(missionId, mode) {
    const clean = mode === 'stream' ? 'stream' : mode === 'diff' ? 'diff' : 'chat';
    ui.subViewByMission.set(missionId, clean);
    const active = getActiveTab();
    if (active && active.id === missionId) {
      syncSubViewStage(active);
      renderAgentHeader(active);
      renderStageStrip(active);
    } else {
      render();
    }
  }

  function syncSubViewStage(tab, diffLand = null) {
    if (!ui.built) return;
    if (!tab) {
      refs.emptyStage.hidden = false;
      refs.timelineWrap.hidden = true;
      refs.diffPane.hidden = true;
      refs.decisionSlot.hidden = true;
      refs.permSlot.hidden = true;
      refs.stageStrip.hidden = true;
      if (ui.attachedTimelineId) {
        timeline?.detach();
        ui.attachedTimelineId = '';
      }
      if (changes?.isVisible()) changes.hide();
      ui.diffShownFor = '';
      renderEmptyState();
      return;
    }

    refs.emptyStage.hidden = true;
    const subView = getTabSubView(tab.id);
    const isDiff = subView === 'diff';

    // Keep timeline SSE attached cleanly whenever visible; switch Chat <-> Stream in place
    if (ui.visible) {
      const wantLive = !tab.isTerminal;
      const wantGroup = subView === 'chat';
      if (ui.attachedTimelineId !== tab.id || ui.attachedTimelineLive !== wantLive) {
        const switchingTab = ui.attachedTimelineId !== tab.id;
        ui.attachedTimelineId = tab.id;
        ui.attachedTimelineLive = wantLive;
        ui.attachedGroupTools = wantGroup;
        updateJumpPill(0);
        if (switchingTab) timeline?.detach?.();
        timeline?.setGroupTools?.(wantGroup);
        timeline?.attach(tab.id, { live: wantLive });
      } else if (ui.attachedGroupTools !== wantGroup) {
        ui.attachedGroupTools = wantGroup;
        timeline?.setGroupTools?.(wantGroup);
      }
    }

    refs.timelineList.classList.toggle('is-stream-mode', subView === 'stream');
    refs.timelineWrap.hidden = isDiff;
    refs.diffPane.hidden = !isDiff;

    if (isDiff) {
      refs.decisionSlot.hidden = true;
      refs.permSlot.hidden = true;
      refs.stageStrip.hidden = true;
      refs.jumpPill.hidden = true;
      renderDiffCommands(tab);
      const shown = changesKey(tab.mission);
      if (ui.visible && changes && (ui.diffShownFor !== shown || diffLand)) {
        ui.diffShownFor = shown;
        void changes.show(tab.id, diffLand || {}).then(() => {
          applyDiffFileFilter();
        });
      }
    } else {
      if (changes?.isVisible()) changes.hide();
      ui.diffShownFor = '';
      renderInlineDecision(tab);
      renderPermissionBanner(tab);
      renderStageStrip(tab);
      updateJumpPill(ui.unreadCount);
    }
  }

  function renderEmptyState() {
    if (!refs.emptyStage) return;
    const t = currentText();
    const actions = [];
    if (ui.scope === 'project') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              ui.scope = 'all';
              ui.localProject = '';
              saveZenPreference(ZEN_SCOPE_STORAGE_KEY, 'all', storage);
              render();
            },
          },
          t.zenShowAllScope,
        ),
      );
    }
    if (typeof openMissionDialog === 'function') {
      actions.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            onClick: () => openMissionDialog(),
          },
          t.zenNewMission,
        ),
      );
    }
    setChildren(
      refs.emptyStage,
      el(
        'div',
        { class: 'zen-empty-card' },
        el('h2', { class: 'zen-empty-title' }, t.zenEmptyTitle),
        el('p', { class: 'zen-empty-desc' }, t.zenEmptyDesc),
        actions.length ? el('div', { class: 'zen-empty-actions' }, ...actions) : null,
      ),
    );
  }

  /* ---------- Topbar Scope, Dismiss Finished & Inbox Pill ---------- */
  function resolveScopeTarget() {
    const globalFilter = String(getProjectFilter?.() || '').trim();
    const project = ui.localProject || globalFilter;
    const scope = ui.scope === 'project' && project ? 'project' : 'all';
    return { scope, project };
  }

  function renderTopbarControls(allVisibleTabs) {
    if (!ui.built) return;
    const t = currentText();
    const { scope, project } = resolveScopeTarget();

    const byProject = new Map();
    for (const tab of allVisibleTabs) {
      const p = tab.mission?.project || '';
      if (!p) continue;
      byProject.set(p, (byProject.get(p) || 0) + 1);
    }

    const scopeButtons = [
      el(
        'button',
        {
          type: 'button',
          class: `zen-scope-pill${scope === 'all' ? ' is-active' : ''}`,
          'aria-pressed': String(scope === 'all'),
          onClick: () => {
            ui.scope = 'all';
            ui.localProject = '';
            saveZenPreference(ZEN_SCOPE_STORAGE_KEY, 'all', storage);
            render();
          },
        },
        `${t.zenScopeAll} (${allVisibleTabs.length})`,
      ),
    ];

    const projectCandidates = [];
    const globalFilter = String(getProjectFilter?.() || '').trim();
    if (globalFilter) projectCandidates.push(globalFilter);
    for (const slug of byProject.keys()) {
      if (!projectCandidates.includes(slug)) projectCandidates.push(slug);
    }

    for (const slug of projectCandidates.slice(0, 4)) {
      const cnt = byProject.get(slug) || 0;
      const active = scope === 'project' && project === slug;
      scopeButtons.push(
        el(
          'button',
          {
            type: 'button',
            class: `zen-scope-pill${active ? ' is-active' : ''}`,
            'aria-pressed': String(active),
            onClick: () => {
              ui.scope = 'project';
              ui.localProject = slug;
              saveZenPreference(ZEN_SCOPE_STORAGE_KEY, 'project', storage);
              render();
            },
          },
          `${projectLabel(slug)} (${cnt})`,
        ),
      );
    }

    setChildren(refs.scopeGroup, ...scopeButtons);

    refs.dismissFinishedBtn.hidden = ui.finishedPinnedCount <= 0;

    const unattachedLen = ui.unattachedQuestions.length;
    refs.inboxPill.hidden = unattachedLen === 0;
    refs.inboxPillLabel.textContent = t.zenInboxPill(unattachedLen);

    syncStewardButtonState();
  }

  /* ---------- Draggable Horizontal Agent Tabbar ---------- */
  function clearDragIndicators() {
    if (!refs.tabbar) return;
    for (const node of refs.tabbar.querySelectorAll('.zen-tab')) {
      node.classList.remove('is-dragging', 'is-drag-before', 'is-drag-after');
    }
  }

  function applyTabReorder(nextOrder) {
    ui.customOrder = nextOrder;
    saveZenPreference(ZEN_TAB_ORDER_KEY, nextOrder, storage);
    render();
  }

  function handleDismissTab(tab) {
    if (!tab) return;
    const t = currentText();
    if (!tab.isTerminal) {
      showBanner(t.zenCannotDismissActive);
      return;
    }
    const { pinnedIds } = dismissPinnedTab(tab.id, storage);
    ui.pinnedIds = pinnedIds;
    showBanner(t.zenTabDismissed(tab.mission?.profile || tab.id));
    render();
  }

  function handleDismissAllFinished() {
    const { pinnedIds } = dismissAllFinishedTabs(getMissions?.() ?? [], storage);
    ui.pinnedIds = pinnedIds;
    showBanner(currentText().zenDismissedAll);
    render();
  }

  function renderTabs(activeTab) {
    if (!refs.tabbar) return;
    const t = currentText();
    const lang = getLang();
    const visibleIds = ui.visibleTabs.map((x) => x.id);

    const nodes = ui.visibleTabs.map((tab) => {
      const m = tab.mission || {};
      const isActive = Boolean(activeTab && activeTab.id === tab.id);
      const classes = ['zen-tab', `state-${tab.state}`];
      if (isActive) classes.push('is-active');
      if (tab.isIdleStale) classes.push('is-idle-stale');
      if (tab.specDoneWhileOpen) classes.push('is-spec-done-open');

      const metaParts = [m.project, m.spec_id].filter(Boolean);
      const silenceStr = tab.silenceLabel || formatSilenceDuration(m.activity_since || m.last_item_at || m.updated_at, now(), lang);
      let subcue = '';
      if (tab.state === 'working' && tab.latestCommand) subcue = tab.latestCommand;
      else if (tab.specDoneWhileOpen) subcue = t.zenStageDone;
      else if (tab.state === 'waiting' && silenceStr) subcue = silenceStr;
      else if (tab.state === 'stopped' && m.exit_code !== null && m.exit_code !== undefined) subcue = `exit ${m.exit_code}`;

      const reason = reasonLabel(tab, t);

      const mainBtn = el(
        'button',
        {
          type: 'button',
          class: 'zen-tab-main',
          role: 'tab',
          'aria-selected': String(isActive),
          dataset: { missionId: tab.id },
          title: reason || `${m.profile || 'agent'} · ${m.project || ''}`,
          onClick: () => selectMission(tab.id),
        },
        el('span', { class: `zen-status-dot is-${tab.state}`, 'aria-hidden': 'true' }),
        el('span', { class: 'zen-tab-profile' }, m.profile || 'agent'),
        metaParts.length ? el('span', { class: 'zen-tab-meta' }, metaParts.join(' · ')) : null,
        el('span', { class: `zen-tab-state-pill is-${tab.state}` }, stateLabel(tab.state, t)),
        subcue ? el('span', { class: 'zen-tab-subcue' }, subcue) : null,
      );

      const closeBtn = tab.isTerminal
        ? el(
            'button',
            {
              type: 'button',
              class: 'zen-tab-close',
              'aria-label': t.zenTabCloseAria(m.profile || tab.id),
              onClick: (ev) => {
                ev.stopPropagation();
                handleDismissTab(tab);
              },
            },
            '×',
          )
        : null;

      const wrap = el(
        'div',
        {
          class: classes.join(' '),
          draggable: true,
          dataset: { dragTabId: tab.id },
        },
        mainBtn,
        closeBtn,
      );

      wrap.addEventListener('dragstart', (ev) => {
        ui.draggedTabId = tab.id;
        wrap.classList.add('is-dragging');
        if (ev.dataTransfer) {
          ev.dataTransfer.effectAllowed = 'move';
          ev.dataTransfer.setData('text/plain', tab.id);
        }
      });

      wrap.addEventListener('dragover', (ev) => {
        ev.preventDefault();
        if (!ui.draggedTabId || ui.draggedTabId === tab.id) return;
        const rect = wrap.getBoundingClientRect();
        const isBefore = ev.clientX < rect.left + rect.width / 2;
        wrap.classList.toggle('is-drag-before', isBefore);
        wrap.classList.toggle('is-drag-after', !isBefore);
        if (ev.dataTransfer) ev.dataTransfer.dropEffect = 'move';
      });

      wrap.addEventListener('dragleave', () => {
        wrap.classList.remove('is-drag-before', 'is-drag-after');
      });

      wrap.addEventListener('drop', (ev) => {
        ev.preventDefault();
        const sourceId = ui.draggedTabId || ev.dataTransfer?.getData('text/plain') || '';
        const rect = wrap.getBoundingClientRect();
        const pos = ev.clientX < rect.left + rect.width / 2 ? 'before' : 'after';
        clearDragIndicators();
        ui.draggedTabId = '';
        if (!sourceId || sourceId === tab.id) return;
        const nextOrder = reorderZenTabs(visibleIds, sourceId, tab.id, pos);
        applyTabReorder(nextOrder);
      });

      wrap.addEventListener('dragend', () => {
        clearDragIndicators();
        ui.draggedTabId = '';
      });

      return wrap;
    });

    setChildren(refs.tabbar, ...nodes);
  }

  /* ---------- Active Agent Context Header ---------- */
  function renderAgentHeader(tab) {
    if (!refs.agentHeader) return;
    if (!tab) {
      refs.agentHeader.hidden = true;
      refs.agentHeader.replaceChildren();
      return;
    }
    refs.agentHeader.hidden = false;

    const t = currentText();
    const lang = getLang();
    const m = tab.mission || {};
    const caps = effectiveCapabilities(tab);
    const cmds = getMissionCapturedCommands(tab);
    const latestCmd = cmds.latest || tab.latestCommand || '';
    const silenceStr = tab.silenceLabel || formatSilenceDuration(m.activity_since || m.last_item_at || m.updated_at, now(), lang);
    const reason = reasonLabel(tab, t);
    const cachedChanges = changesSummaryCache.get(tab.id)?.data;
    const diffCount = Array.isArray(cachedChanges?.files) ? cachedChanges.files.length : null;

    const titleText = [m.profile || 'agent', m.project ? projectLabel(m.project) : ''].filter(Boolean).join(' · ');

    const left = el(
      'div',
      { class: 'zen-agent-ident' },
      el('h1', { class: 'zen-agent-name' }, titleText),
      m.spec_id ? el('span', { class: 'zen-agent-badge' }, m.spec_id) : null,
      el('span', { class: `zen-tab-state-pill is-${tab.state}` }, stateLabel(tab.state, t)),
      reason ? el('span', { class: 'zen-reason-chip' }, reason) : null,
    );

    const statusCue =
      tab.state === 'working' && latestCmd
        ? el(
            'span',
            { class: 'zen-live-cmd-chip', title: latestCmd },
            el('span', { class: 'zen-status-dot is-working', 'aria-hidden': 'true' }),
            el('span', {}, latestCmd),
          )
        : tab.state === 'waiting' && silenceStr
          ? el('span', { class: 'zen-silence-chip' }, silenceStr)
          : tab.state === 'stopped' && m.exit_code !== null && m.exit_code !== undefined
            ? el('span', { class: 'zen-critical-chip' }, `exit ${m.exit_code}`)
            : null;

    const actionBtns = [];
    if (caps.canFocus && typeof focusMission === 'function') {
      actionBtns.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => void focusMission(tab.id),
          },
          t.zenFocusBtn,
        ),
      );
    }
    if (caps.canStop && typeof stopMission === 'function') {
      const armed = ui.stopConfirmId === tab.id;
      const staleStopCue = tab.specDoneWhileOpen || tab.isIdleStale || m.activity_state === 'ended';
      actionBtns.push(
        el(
          'button',
          {
            type: 'button',
            class: `btn ${armed ? 'btn-danger' : 'btn-quiet'} btn-xs`,
            onClick: () => {
              if (!armed) {
                clearStopConfirm();
                ui.stopConfirmId = tab.id;
                ui.stopConfirmTimer = setTimeout(() => {
                  clearStopConfirm();
                  renderAgentHeader(getActiveTab());
                }, 4000);
                renderAgentHeader(tab);
                return;
              }
              clearStopConfirm();
              void stopMission(tab.id);
            },
          },
          armed ? t.zenStopConfirmBtn : staleStopCue ? t.zenStopOpenPane : t.zenStopBtn,
        ),
      );
    }
    if (caps.canReopen && typeof reopenMission === 'function') {
      actionBtns.push(
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-primary btn-xs',
            onClick: () => void reopenMission(tab.id),
          },
          t.zenReopenBtn,
        ),
      );
    }

    const activeSub = getTabSubView(tab.id);
    const modes = [
      { id: 'chat', label: t.zenSubviewChat, shortcut: 'gc', count: null },
      { id: 'stream', label: t.zenSubviewStream, shortcut: 'gs', count: null },
      { id: 'diff', label: t.zenSubviewDiff, shortcut: 'gd', count: diffCount },
    ];
    const segmented = el(
      'div',
      { id: 'zen-subview-segmented', class: 'zen-subview-segmented', role: 'tablist', 'aria-label': t.zenSubviewAria },
      ...modes.map((mode) =>
        el(
          'button',
          {
            type: 'button',
            role: 'tab',
            class: `zen-subview-btn${activeSub === mode.id ? ' is-active' : ''}`,
            'aria-selected': String(activeSub === mode.id),
            dataset: { zenSubview: mode.id },
            title: `${mode.label} (${mode.shortcut})`,
            onClick: () => setTabSubView(tab.id, mode.id),
          },
          el('span', {}, mode.label),
          mode.count !== null ? el('span', { class: 'zen-subview-count' }, String(mode.count)) : null,
        ),
      ),
    );

    const right = el(
      'div',
      { class: 'zen-agent-right' },
      statusCue,
      actionBtns.length ? el('div', { class: 'zen-agent-actions' }, ...actionBtns) : null,
      segmented,
    );

    setChildren(refs.agentHeader, el('div', { class: 'zen-agent-header-inner' }, left, right));
  }

  /* ---------- Inline Decision Card (GET /v1/questions/{id} + fetchSeq) ---------- */
  function findRoundPeers(q) {
    if (!q || isClosedQuestionStatus(q.status)) return [];
    const pending = getPendingInbox?.() ?? [];
    let peers = [];
    if (q.round_id) {
      peers = pending.filter((r) => r.project === q.project && r.round_id === q.round_id);
    } else if (q.spec_id) {
      peers = pending.filter((r) => r.project === q.project && r.spec_id === q.spec_id && !r.round_id);
    }
    if (!peers.some((r) => r.question_id === q.question_id)) peers = [q, ...peers];
    return peers.length > 1 ? peers : [];
  }

  function snapshotDecisionDraft(q) {
    const form = typeof document !== 'undefined' ? document.getElementById(ZEN_DECISION_IDS.form) : null;
    if (!q || !form) return null;
    const { stampVal, rawChoiceVal, isClarify, itemStates, note, fields, words } = readAnswerFormFields(
      form,
      document.getElementById(ZEN_DECISION_IDS.noteInput),
    );
    const hasAny = Boolean(words || stampVal !== null || rawChoiceVal || note);
    if (!hasAny) {
      decisionState.drafts.delete(q.question_id);
      return null;
    }
    const draft = {
      question_id: q.question_id,
      question_rev: q.rev || 1,
      stamp: stampVal,
      choice: rawChoiceVal,
      isClarify,
      items: itemStates,
      note,
      fields,
      words,
    };
    decisionState.drafts.set(q.question_id, draft);
    return draft;
  }

  function isDecisionFormDirtyOrFocused(qId) {
    if (decisionState.drafts.has(qId)) return true;
    const form = typeof document !== 'undefined' ? document.getElementById(ZEN_DECISION_IDS.form) : null;
    if (!form) return false;
    const activeEl = typeof document !== 'undefined' ? document.activeElement : null;
    if (activeEl && form.contains?.(activeEl)) return true;
    const noteEl = document.getElementById(ZEN_DECISION_IDS.noteInput);
    if (noteEl?.value?.trim()) return true;
    return Boolean(form.querySelector('input[name="choice"]:checked, input[name="stamp"]:checked'));
  }

  async function fetchFullQuestion(questionId, { silent = false } = {}) {
    if (!questionId || typeof apiFetch !== 'function') return;
    const seq = ++decisionState.fetchSeq;
    const prevCached = decisionState.cache.get(questionId) || null;
    decisionState.questionId = questionId;
    decisionState.loading = true;
    decisionState.error = '';
    if (!silent) {
      decisionState.renderedKey = '';
      const active = getActiveTab();
      if (active) renderInlineDecision(active);
    }

    try {
      const full = await apiFetch(`/v1/questions/${encodeURIComponent(questionId)}`);
      if (seq !== decisionState.fetchSeq) return;
      decisionState.staleIds.delete(questionId);
      decisionState.loading = false;
      decisionState.error = '';
      if (isClosedQuestionStatus(full?.status)) {
        decisionState.cache.delete(questionId);
        decisionState.drafts.delete(questionId);
        decisionState.renderedKey = '';
        const current = getActiveTab();
        if (current && getTabSubView(current.id) === 'chat') {
          renderInlineDecision(current);
        }
        return;
      }
      decisionState.cache.set(questionId, full);
      if (silent && isDecisionFormDirtyOrFocused(questionId) && prevCached && (full?.rev || 1) === (prevCached.rev || 1)) {
        return;
      }
    } catch (err) {
      if (seq !== decisionState.fetchSeq) return;
      decisionState.loading = false;
      if (!silent) {
        decisionState.error = err?.message || String(err);
      } else {
        return;
      }
    }
    decisionState.renderedKey = '';
    const current = getActiveTab();
    if (current && getTabSubView(current.id) === 'chat') {
      renderInlineDecision(current);
    }
  }

  async function submitInlineDecision(event, q) {
    event.preventDefault();
    if (!q || decisionState.submitting || typeof apiFetch !== 'function') return;

    const form = event.currentTarget;
    const errBox = document.getElementById(ZEN_DECISION_IDS.formError);
    if (errBox) {
      errBox.hidden = true;
      errBox.textContent = '';
    }

    const parsed = readAnswerFormFields(form, document.getElementById(ZEN_DECISION_IDS.noteInput));
    const validationErr = validateAnswerSubmission(q, parsed);
    if (validationErr) {
      if (errBox) {
        errBox.textContent = validationErr;
        errBox.hidden = false;
      }
      return;
    }

    const t = currentText();
    const submitBtn = document.getElementById(ZEN_DECISION_IDS.submitBtn);
    decisionState.submitting = true;
    if (submitBtn) {
      submitBtn.disabled = true;
      submitBtn.textContent = t.zenDecisionSubmitting;
    }

    try {
      await apiFetch(`/v1/questions/${encodeURIComponent(q.question_id)}/answer`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(buildConfirmAnswerPayload(q, parsed)),
      });
      decisionState.cache.delete(q.question_id);
      decisionState.drafts.delete(q.question_id);
      decisionState.renderedKey = '';
      onQuestionsAnswered?.([
        {
          question_id: q.question_id,
          choice: parsed.isClarify ? 'Clarify' : parsed.choiceVal,
          words: parsed.words,
          isClarify: Boolean(parsed.isClarify),
        },
      ]);
      showBanner(t.zenDecisionSubmitted);
      await refreshAll?.();
    } catch (err) {
      if (errBox) {
        errBox.textContent = err?.message || String(err);
        errBox.hidden = false;
      }
    } finally {
      decisionState.submitting = false;
      if (submitBtn) {
        submitBtn.disabled = false;
        syncAnswerModeUIForForm({ el, form, ids: ZEN_DECISION_IDS });
      }
    }
  }

  function renderInlineDecision(tab) {
    if (!refs.decisionSlot) return;
    const questions = tab?.questions ?? [];
    if (!questions.length || getTabSubView(tab.id) !== 'chat') {
      refs.decisionSlot.hidden = true;
      refs.decisionSlot.replaceChildren();
      decisionState.questionId = '';
      decisionState.renderedKey = '';
      return;
    }

    const qSummary = questions[0];
    const qId = qSummary.question_id;
    const cached = decisionState.cache.get(qId) || null;
    if (isClosedQuestionStatus(qSummary.status) || isClosedQuestionStatus(cached?.status)) {
      refs.decisionSlot.hidden = true;
      refs.decisionSlot.replaceChildren();
      decisionState.questionId = '';
      decisionState.renderedKey = '';
      return;
    }
    const switchingQuestion = decisionState.questionId !== qId;
    if (switchingQuestion) {
      decisionState.collapsed = false;
      decisionState.error = '';
      decisionState.loading = false;
      if (cached) {
        decisionState.fetchSeq += 1;
        decisionState.questionId = qId;
      }
    }
    if (!cached && (switchingQuestion || (!decisionState.loading && !decisionState.error))) {
      void fetchFullQuestion(qId);
      return;
    }
    if (cached && decisionState.staleIds.has(qId) && !decisionState.loading && !isDecisionFormDirtyOrFocused(qId)) {
      decisionState.staleIds.delete(qId);
      void fetchFullQuestion(qId, { silent: true });
    }

    const t = currentText();
    const lang = getLang();
    const q = cached || qSummary;
    const roundPeers = findRoundPeers(q);
    const renderKey = [
      qId,
      lang,
      decisionState.loading ? 'L' : 'R',
      decisionState.error,
      decisionState.collapsed ? 'C' : 'E',
      cached?.rev || 0,
      roundPeers.length,
    ].join('|');

    refs.decisionSlot.hidden = false;
    if (decisionState.renderedKey === renderKey) return;
    decisionState.renderedKey = renderKey;

    if (decisionState.loading && !cached) {
      setChildren(
        refs.decisionSlot,
        el(
          'section',
          { id: 'zen-inline-decision-card', class: 'zen-decision-card', 'aria-busy': 'true' },
          el('div', { class: 'zen-decision-state' }, el('span', {}, t.zenDecisionLoading)),
        ),
      );
      return;
    }

    if (decisionState.error && !cached) {
      setChildren(
        refs.decisionSlot,
        el(
          'section',
          { id: 'zen-inline-decision-card', class: 'zen-decision-card' },
          el(
            'div',
            { class: 'zen-decision-state' },
            el('span', { class: 'form-error', role: 'alert' }, t.zenDecisionError(decisionState.error)),
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => void fetchFullQuestion(qId),
              },
              t.zenDecisionRetry,
            ),
          ),
        ),
      );
      return;
    }

    const raw =
      q.question && typeof q.question === 'object'
        ? q.question
        : q.raw && typeof q.raw === 'object'
          ? q.raw
          : q;
    const roundIdx = Math.max(1, roundPeers.findIndex((r) => r.question_id === qId) + 1);
    const roundBanner =
      roundPeers.length > 1
        ? el(
            'div',
            { class: 'zen-round-banner' },
            el('span', {}, t.zenRoundBanner(roundIdx, roundPeers.length)),
            el(
              'button',
              {
                type: 'button',
                id: 'zen-full-round-btn',
                class: 'btn btn-quiet btn-xs',
                onClick: () => void openQuestionDialog?.(q.question_id),
              },
              t.zenFullRoundBtn,
            ),
          )
        : null;

    const head = el(
      'div',
      { class: 'zen-decision-head' },
      el('h2', { class: 'zen-decision-title' }, q.title || q.question_id),
      el(
        'div',
        { class: 'zen-decision-head-actions' },
        q.critical ? el('span', { class: 'zen-critical-chip' }, 'CRITICAL') : null,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              decisionState.collapsed = !decisionState.collapsed;
              decisionState.renderedKey = '';
              renderInlineDecision(tab);
            },
          },
          decisionState.collapsed ? t.zenDecisionExpand : t.zenDecisionCollapse,
        ),
      ),
    );

    if (decisionState.collapsed) {
      setChildren(
        refs.decisionSlot,
        el('section', { id: 'zen-inline-decision-card', class: 'zen-decision-card' }, roundBanner, head),
      );
      return;
    }

    const bodyText = String(raw.body || raw.context || q.body || '').trim();
    const contextNode = bodyText
      ? el('div', { class: 'zen-decision-context md-prose' }, ...renderMarkdown(el, bodyText, { onOpenFile, onOpenCode }))
      : null;

    const criticalStrip = q.critical
      ? el('div', { class: 'zen-critical-alert' }, el('span', {}, t.zenDecisionCritical))
      : null;

    const controls = buildQuestionAnswerControls({
      el,
      q,
      raw,
      draft: decisionState.drafts.get(q.question_id) || null,
      renderInlineMarkdown: (txt) => renderInlineMarkdown(el, txt, { onOpenFile, onOpenCode }),
      ids: ZEN_DECISION_IDS,
      onChange: () => snapshotDecisionDraft(q),
      onClear: () => snapshotDecisionDraft(q),
      onClarifySelect: () => snapshotDecisionDraft(q),
    });

    const errNode = el('div', { id: ZEN_DECISION_IDS.formError, class: 'form-error', role: 'alert', hidden: true });
    const submitBtn = el(
      'button',
      {
        type: 'submit',
        id: ZEN_DECISION_IDS.submitBtn,
        class: 'btn btn-primary btn-xs',
      },
      t.approveBtn,
    );

    const footer = el(
      'div',
      { class: 'zen-decision-footer' },
      el(
        'div',
        { class: 'zen-decision-footer-left' },
        typeof askStewardAboutDecision === 'function'
          ? el(
              'button',
              {
                type: 'button',
                id: 'zen-ask-steward-btn',
                class: 'btn btn-agent btn-xs',
                onClick: () => askStewardAboutDecision(q),
              },
              t.askSteward,
            )
          : null,
        typeof openQuestionDialog === 'function'
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                onClick: () => void openQuestionDialog(q.question_id),
              },
              t.zenDecisionOpenDialog,
            )
          : null,
      ),
      el('div', { class: 'zen-decision-footer-right' }, submitBtn),
    );

    const form = el(
      'form',
      {
        id: ZEN_DECISION_IDS.form,
        class: 'zen-decision-form',
        novalidate: true,
        onSubmit: (ev) => void submitInlineDecision(ev, q),
      },
      ...controls,
      errNode,
      footer,
    );

    setChildren(
      refs.decisionSlot,
      el('section', { id: 'zen-inline-decision-card', class: 'zen-decision-card' }, roundBanner, head, contextNode, criticalStrip, form),
    );
    syncAnswerModeUIForForm({ el, form, ids: ZEN_DECISION_IDS });
  }

  /* ---------- Terminal Permission Prompt Bar ---------- */
  function renderPermissionBanner(tab) {
    if (!refs.permSlot) return;
    const m = tab?.mission;
    const caps = effectiveCapabilities(tab);
    const awaiting = Boolean(m && !tab.isTerminal && m.activity_state === 'awaiting_permission');
    if (!awaiting || getTabSubView(tab.id) === 'diff') {
      refs.permSlot.hidden = true;
      refs.permSlot.replaceChildren();
      return;
    }

    const t = currentText();
    const spec = permissionQuickActions(m.wait_keys, m.activity_tool, m.activity_detail, m.pending_permissions);
    const isChoice = m.activity_tool === 'ask_question' || m.activity_tool === 'AskUserQuestion';
    const disabled = !caps.canSend || ui.sendingIds.has(tab.id);

    refs.permSlot.hidden = false;
    setChildren(
      refs.permSlot,
      el(
        'div',
        { id: 'zen-perm-banner', class: 'zen-perm-banner' },
        el(
          'div',
          { class: 'zen-perm-head' },
          el('span', { class: 'zen-perm-title' }, isChoice ? t.zenPermQuestionTitle : t.zenPermTitle),
          m.activity_tool ? el('span', { class: 'pill pill-agent' }, m.activity_tool) : null,
          spec.queuedCount > 0 ? el('span', { class: 'pill' }, `+${spec.queuedCount} queued`) : null,
          spec.lastKeySent
            ? el('span', { class: 'mono-meta' }, `Sent "${spec.lastKeySent}" · click again if terminal still asks`)
            : null,
        ),
        spec.detail ? el('code', { class: 'zen-perm-cmd' }, spec.detail) : null,
        el(
          'div',
          { class: 'zen-perm-actions' },
          ...spec.buttons.map((b) =>
            el(
              'button',
              {
                type: 'button',
                class: b.tone === 'primary' ? 'btn btn-primary btn-xs' : b.tone === 'danger' ? 'btn btn-danger btn-xs' : 'btn btn-quiet btn-xs',
                disabled,
                onClick: () => void sendMissionPayload(tab.id, b.payload),
              },
              b.label,
            ),
          ),
        ),
      ),
    );
  }

  /* ---------- Bounded Bottom Work Stage & Telemetry Strip ---------- */
  function renderStageStrip(tab) {
    if (!refs.stageStrip) return;
    if (!tab || getTabSubView(tab.id) === 'diff') {
      refs.stageStrip.hidden = true;
      refs.stageStrip.replaceChildren();
      return;
    }

    const t = currentText();
    const m = tab.mission || {};
    const stageInfo = resolveSpecStageInfo(tab.linkedSpec, t);
    const cmds = getMissionCapturedCommands(tab);
    const totalCmds = cmds.active.length + cmds.finished.length;
    const latestObj = cmds.active[0] || cmds.finished[0] || null;
    const cachedChanges = changesSummaryCache.get(tab.id);
    const changeData = cachedChanges?.data || null;
    const files = Array.isArray(changeData?.files) ? changeData.files : [];
    const critCount = files.filter((f) => Boolean(f.critical)).length;

    let leftNode;
    if (stageInfo && tab.linkedSpec) {
      const stageLabel =
        stageInfo.stepIdx >= 0 && stageInfo.stepIdx < 5
          ? `${tab.linkedSpec.id} · ${stageInfo.label} (${stageInfo.stepIdx + 1}/5)`
          : `${tab.linkedSpec.id} · ${stageInfo.label}`;
      const track = stageInfo.showTrack
        ? el(
            'span',
            { class: 'zen-stage-track', 'aria-hidden': 'true' },
            ...SPEC_STEPS.map((stepName, idx) =>
              el(
                'span',
                {
                  class: `zen-stage-step${idx < stageInfo.stepIdx ? ' is-done' : ''}${idx === stageInfo.stepIdx ? ' is-current' : ''}`,
                },
                stepName,
              ),
            ),
          )
        : null;
      leftNode = el(
        'div',
        { class: 'zen-stage-left' },
        el(
          'span',
          { class: `zen-stage-pill is-${tab.state}` },
          el('span', { class: `zen-status-dot is-${tab.state}`, 'aria-hidden': 'true' }),
          el('span', {}, stageLabel),
        ),
        track,
      );
    } else {
      const exitSuffix = tab.state === 'stopped' && m.exit_code !== null && m.exit_code !== undefined ? ` · exit ${m.exit_code}` : '';
      leftNode = el(
        'div',
        { class: 'zen-stage-left' },
        el(
          'span',
          { class: `zen-stage-pill is-${tab.state}` },
          el('span', { class: `zen-status-dot is-${tab.state}`, 'aria-hidden': 'true' }),
          el('span', {}, `${t.zenStageMission} · ${stateLabel(tab.state, t)}${exitSuffix}`),
        ),
      );
    }

    const midNode = el(
      'div',
      { class: 'zen-stage-mid' },
      latestObj
        ? el(
            'button',
            {
              type: 'button',
              class: `zen-stage-cmd-btn is-${latestObj.status}`,
              title: latestObj.command,
              onClick: () => openDiffSubView(tab.id, null, true),
            },
            el('span', {
              class: `zen-status-dot ${latestObj.status === 'failed' ? 'is-stopped' : latestObj.status === 'running' ? 'is-working' : 'is-finished'}`,
              'aria-hidden': 'true',
            }),
            el('span', { class: 'zen-stage-cmd-text' }, latestObj.command),
            totalCmds > 1 ? el('span', { class: 'zen-stage-cmd-count' }, `· ${t.zenCmdsShort(totalCmds)}`) : null,
          )
        : null,
    );

    const changesChildren = [];
    if (!cachedChanges || (cachedChanges.pending && !changeData)) {
      changesChildren.push(el('span', {}, t.zenChangesLoading));
    } else if (files.length === 0) {
      changesChildren.push(el('span', {}, t.zenChangesEmpty));
    } else {
      changesChildren.push(
        el('span', {}, t.zenChangesSummary(files.length)),
        el('span', { class: 'zen-file-stat-add' }, `+${changeData.additions ?? 0}`),
        el('span', { class: 'zen-file-stat-del' }, `-${changeData.deletions ?? 0}`),
        critCount > 0 ? el('span', { class: 'zen-stage-crit-badge' }, t.zenCriticalCount(critCount)) : null,
      );
    }
    changesChildren.push(el('span', { class: 'zen-stage-diff-arrow' }, t.zenDiffArrow));

    const changesBtn = el(
      'button',
      {
        type: 'button',
        id: 'zen-stage-changes-btn',
        class: `zen-stage-changes-btn${critCount > 0 ? ' has-critical' : ''}`,
        onClick: () => {
          ui.diffFilterQuery = '';
          if (refs.diffFilterInput) refs.diffFilterInput.value = '';
          openDiffSubView(tab.id);
        },
      },
      ...changesChildren,
    );

    refs.stageStrip.hidden = false;
    setChildren(refs.stageStrip, el('div', { class: 'zen-stage-inner' }, leftNode, midNode, changesBtn));
  }

  /* ---------- Composer, Read-only Reason & Command Picker ---------- */
  function readonlyReasonText(tab, t) {
    if (!tab) return '';
    const m = tab.mission || {};
    if (m.end_unconfirmed) return waitView(m, getMissions(), undefined, isLaunchEnabled()).text;
    if (m.status === 'finished') return t.zenReadonlyFinished;
    if (m.status === 'stopped' || m.status === 'failed') return t.zenReadonlyStopped;
    if (m.activity_state === 'ended') return t.zenReasonSessionEnded;
    if (m.runtime_kind === 'external') return t.zenReadonlyExternal;
    const wait = waitView(m, getMissions());
    if (wait) return wait.text;
    if (!isLaunchEnabled()) return t.zenReadonlyLaunchDisabled;
    if (m.status === 'queued' || m.status === 'launching') return t.zenReadonlyQueued;
    return t.zenComposerReadonlyPlaceholder;
  }

  function renderComposer(tab) {
    if (!refs.composerDock) return;
    const t = currentText();
    if (!tab) {
      refs.composerDock.hidden = true;
      return;
    }
    refs.composerDock.hidden = false;

    if (ui.composerBoundId !== tab.id) {
      if (ui.composerBoundId) ui.draftsByMission.set(ui.composerBoundId, refs.chatInput.value);
      ui.composerBoundId = tab.id;
      refs.chatInput.value = ui.draftsByMission.get(tab.id) ?? '';
      composerEnhancements?.clear?.();
      closeCommandPicker();
    }

    const caps = effectiveCapabilities(tab);
    const isSending = ui.sendingIds.has(tab.id);
    const disabled = !caps.canSend || isSending;

    refs.chatInput.disabled = disabled;
    refs.chatSend.disabled = disabled;
    refs.cmdPickerBtn.disabled = disabled;
    refs.attachPathBtn.disabled = disabled;
    refs.attachFileBtn.disabled = disabled;
    refs.composerBox.classList.toggle('is-disabled', !caps.canSend);
    refs.chatSend.textContent = isSending ? t.zenSendingBtn : t.zenSendBtn;

    if (!caps.canSend) {
      refs.chatInput.placeholder = t.zenComposerReadonlyPlaceholder;
      refs.readonlyBanner.hidden = false;
      refs.readonlyReason.textContent = readonlyReasonText(tab, t);
      refs.reopenBtn.hidden = !caps.canReopen;
    } else {
      refs.readonlyBanner.hidden = true;
      refs.chatInput.placeholder =
        tab.state === 'waiting' ? t.zenComposerWaitingPlaceholder : t.zenComposerPlaceholder;
    }
  }

  async function sendMissionPayload(missionId, payload) {
    if (!missionId || typeof sendMissionInput !== 'function' || ui.sendingIds.has(missionId)) return false;
    ui.sendingIds.add(missionId);
    const active = getActiveTab();
    if (active) {
      renderComposer(active);
      renderPermissionBanner(active);
    }
    try {
      return Boolean(await sendMissionInput(missionId, payload));
    } finally {
      ui.sendingIds.delete(missionId);
      const latest = getActiveTab();
      if (latest) {
        renderComposer(latest);
        renderPermissionBanner(latest);
      }
    }
  }

  async function submitComposerText() {
    const tab = getActiveTab();
    if (!tab) return;
    const caps = effectiveCapabilities(tab);
    if (!caps.canSend || ui.sendingIds.has(tab.id)) return;
    const raw = refs.chatInput.value;
    const composed = composerEnhancements ? composerEnhancements.compose(raw) : raw.trim();
    if (!composed.trim()) return;

    const ok = await sendMissionPayload(tab.id, composed);
    if (ok) {
      ui.draftsByMission.delete(tab.id);
      composerEnhancements?.clear?.();
      closeCommandPicker();
      if (ui.composerBoundId === tab.id) {
        refs.chatInput.value = '';
        refs.chatInput.focus();
      }
      if (getTabSubView(tab.id) === 'diff') {
        setTabSubView(tab.id, 'chat');
      }
    }
  }

  function getPickerCatalog() {
    return buildCommandPickerItems({
      orders: getOrders?.() ?? [],
      query: ui.cmdPickerQuery,
      lang: getLang(),
    });
  }

  function getFlatPickerItems() {
    const cat = getPickerCatalog();
    return [...(cat.slash ?? []), ...(cat.orders ?? [])];
  }

  function positionFixedPopover(popoverEl, anchorEl, maxWidth, preferAbove) {
    if (!popoverEl || !anchorEl || typeof window === 'undefined') return;
    const rect = anchorEl.getBoundingClientRect();
    const popW = Math.min(maxWidth, window.innerWidth - 24);
    const rawLeft = preferAbove ? rect.left : rect.right - popW;
    const left = Math.max(12, Math.min(rawLeft, window.innerWidth - popW - 12));
    popoverEl.style.left = `${Math.round(left)}px`;
    popoverEl.style.width = `${Math.round(popW)}px`;

    if (preferAbove) {
      const popH = Math.min(340, popoverEl.offsetHeight || 260);
      const top = Math.max(52, rect.top - popH - 8);
      popoverEl.style.top = `${Math.round(top)}px`;
    } else {
      const top = Math.max(52, rect.bottom + 8);
      popoverEl.style.top = `${Math.round(top)}px`;
    }
  }

  function openCommandPicker(query = '') {
    ui.cmdPickerOpen = true;
    ui.cmdPickerQuery = String(query ?? '');
    ui.cmdPickerActiveIdx = 0;
    refs.cmdPickerBtn?.setAttribute('aria-expanded', 'true');
    renderCommandPicker();
  }

  function closeCommandPicker() {
    ui.cmdPickerOpen = false;
    refs.cmdPickerBtn?.setAttribute('aria-expanded', 'false');
    if (refs.cmdPopover) refs.cmdPopover.hidden = true;
  }

  function applyCommandPickerItem(item) {
    if (!item || !refs.chatInput) return;
    const text = String(item.insertText ?? '');
    refs.chatInput.value = text;
    if (ui.composerBoundId) ui.draftsByMission.set(ui.composerBoundId, text);
    closeCommandPicker();
    refs.chatInput.focus();

    if (Array.isArray(item.firstVarRange) && item.firstVarRange.length === 2) {
      refs.chatInput.setSelectionRange(item.firstVarRange[0], item.firstVarRange[1]);
    } else {
      const match = /\{\{[^}]+\}\}/.exec(text);
      if (match) {
        refs.chatInput.setSelectionRange(match.index, match.index + match[0].length);
      } else {
        refs.chatInput.setSelectionRange(text.length, text.length);
      }
    }
  }

  function renderCommandPicker() {
    if (!refs.cmdPopover) return;
    if (!ui.cmdPickerOpen) {
      refs.cmdPopover.hidden = true;
      return;
    }

    const t = currentText();
    const { slash = [], orders = [] } = getPickerCatalog();
    const flatLen = slash.length + orders.length;
    if (ui.cmdPickerActiveIdx >= flatLen) {
      ui.cmdPickerActiveIdx = Math.max(0, flatLen - 1);
    }

    const nodes = [];
    if (flatLen === 0) {
      nodes.push(el('div', { class: 'zen-cmd-empty' }, t.zenCmdEmpty));
    } else {
      let idx = 0;
      const appendGroup = (title, items, badgeFallback) => {
        if (!items.length) return;
        nodes.push(el('div', { class: 'zen-cmd-group-title' }, title));
        for (const item of items) {
          const curIdx = idx++;
          const subtitle = item.subtitle && typeof t[item.subtitle] === 'string' ? t[item.subtitle] : item.subtitle || '';
          const label = item.label && typeof t[item.label] === 'string' ? t[item.label] : item.label || item.id;
          nodes.push(
            el(
              'button',
              {
                type: 'button',
                role: 'option',
                'aria-selected': String(curIdx === ui.cmdPickerActiveIdx),
                class: `zen-cmd-item${curIdx === ui.cmdPickerActiveIdx ? ' is-active' : ''}`,
                onClick: () => applyCommandPickerItem(item),
              },
              el(
                'span',
                { class: 'zen-cmd-item-main' },
                el('span', { class: 'zen-cmd-label' }, label),
                subtitle ? el('span', { class: 'zen-cmd-desc' }, subtitle) : null,
              ),
              el('span', { class: 'zen-cmd-badge' }, badgeFallback),
            ),
          );
        }
      };
      appendGroup(t.zenSlashGroupTitle, slash, 'slash');
      appendGroup(t.zenOrdersGroupTitle, orders, 'Order');
    }

    setChildren(refs.cmdPopover, ...nodes);
    refs.cmdPopover.hidden = false;
    positionFixedPopover(refs.cmdPopover, refs.composerBox || refs.cmdPickerBtn, 440, true);
  }

  /* ---------- Neovim Keyboard Shortcuts Cheat-Sheet Popover ---------- */
  function toggleShortcutsPopover() {
    ui.shortcutsOpen = !ui.shortcutsOpen;
    refs.shortcutsBtn?.setAttribute('aria-expanded', String(ui.shortcutsOpen));
    renderShortcutsPopover();
  }

  function closeShortcutsPopover() {
    ui.shortcutsOpen = false;
    refs.shortcutsBtn?.setAttribute('aria-expanded', 'false');
    if (refs.shortcutsPopover) refs.shortcutsPopover.hidden = true;
  }

  function renderShortcutsPopover() {
    if (!refs.shortcutsPopover) return;
    if (!ui.shortcutsOpen) {
      refs.shortcutsPopover.hidden = true;
      return;
    }
    const t = currentText();
    const rows = (t.zenShortcutsList || []).map(([keys, desc]) =>
      el(
        'div',
        { class: 'zen-shortcut-row' },
        el('span', { class: 'zen-shortcut-keys' }, keys),
        el('span', { class: 'zen-shortcut-desc' }, desc),
      ),
    );
    setChildren(
      refs.shortcutsPopover,
      el('h3', { class: 'zen-shortcuts-pop-title' }, t.zenShortcutsTitle),
      el('div', { class: 'zen-shortcuts-grid' }, ...rows),
    );
    refs.shortcutsPopover.hidden = false;
    positionFixedPopover(refs.shortcutsPopover, refs.shortcutsBtn, 360, false);
  }

  /* ---------- Keyboard Handling (Neovim Chords + [, ], Alt+1..9) ---------- */
  function moveActiveTab(delta) {
    const active = getActiveTab();
    if (!active || ui.visibleTabs.length <= 1) return;
    const ids = ui.visibleTabs.map((x) => x.id);
    const nextOrder = moveZenTabByDelta(ids, active.id, delta);
    applyTabReorder(nextOrder);
  }

  function executeChordAction(rawAction) {
    const act = normalizeChordAction(rawAction);
    if (!act) return false;
    const visible = ui.visibleTabs;
    const active = getActiveTab();
    const curIdx = active ? visible.findIndex((x) => x.id === active.id) : -1;

    switch (act.type) {
      case 'next_tab':
      case 'nextTab':
        if (visible.length > 0) selectMission(visible[(curIdx + 1) % visible.length].id);
        return true;
      case 'prev_tab':
      case 'prevTab':
        if (visible.length > 0) selectMission(visible[(curIdx - 1 + visible.length) % visible.length].id);
        return true;
      case 'goto_tab':
      case 'gotoTab':
      case 'jump_tab': {
        const idx = (Number(act.index ?? act.tab ?? act.count) || 1) - 1;
        if (visible[idx]) selectMission(visible[idx].id);
        return true;
      }
      case 'first_tab':
      case 'firstTab':
        if (visible[0]) selectMission(visible[0].id);
        return true;
      case 'last_tab':
      case 'lastTab':
        if (visible.length > 0) selectMission(visible[visible.length - 1].id);
        return true;
      case 'last_visited':
      case 'lastVisited':
      case 'last_visited_tab':
      case 'prev_visited':
      case 'prevVisited':
      case 'prev_visited_tab':
        if (ui.lastActiveMissionId && visible.some((x) => x.id === ui.lastActiveMissionId)) {
          selectMission(ui.lastActiveMissionId);
        }
        return true;
      case 'subview': {
        const targetView = act.view || act.subview;
        if (active && targetView) setTabSubView(active.id, targetView);
        return true;
      }
      case 'view_chat':
      case 'chat':
        if (active) setTabSubView(active.id, 'chat');
        return true;
      case 'view_stream':
      case 'stream':
        if (active) setTabSubView(active.id, 'stream');
        return true;
      case 'view_diff':
      case 'diff':
        if (active) setTabSubView(active.id, 'diff');
        return true;
      case 'dismiss':
      case 'dismiss_tab':
      case 'dismissTab':
      case 'close_tab':
        if (active) handleDismissTab(active);
        return true;
      case 'move_left':
      case 'moveLeft':
        moveActiveTab(-1);
        return true;
      case 'move_right':
      case 'moveRight':
        moveActiveTab(1);
        return true;
      case 'move_tab':
        moveActiveTab(Number(act.delta) || 0);
        return true;
      default:
        return false;
    }
  }

  function handleKeyDown(ev) {
    if (!ui.visible || ev.defaultPrevented) return;
    if (hasOpenModalDialog()) return;

    if (ev.altKey && ev.shiftKey && (ev.key === 'ArrowLeft' || ev.key === 'ArrowRight')) {
      ev.preventDefault();
      clearChord();
      moveActiveTab(ev.key === 'ArrowRight' ? 1 : -1);
      return;
    }

    if (ev.altKey && !ev.shiftKey && !ev.ctrlKey && !ev.metaKey && ev.key >= '1' && ev.key <= '9') {
      const idx = Number(ev.key) - 1;
      if (ui.visibleTabs[idx]) {
        ev.preventDefault();
        clearChord();
        selectMission(ui.visibleTabs[idx].id);
      }
      return;
    }

    if (ev.ctrlKey || ev.metaKey || ev.altKey) return;
    if (isEditableNode(document.activeElement) || isEditableNode(ev.target)) return;
    if (ui.cmdPickerOpen) return;

    if (ev.key === '?') {
      ev.preventDefault();
      clearChord();
      toggleShortcutsPopover();
      return;
    }

    if (ev.key === '[' || ev.key === ']') {
      ev.preventDefault();
      clearChord();
      if (ui.visibleTabs.length > 1) {
        const active = getActiveTab();
        const curIdx = active ? ui.visibleTabs.findIndex((x) => x.id === active.id) : 0;
        const delta = ev.key === ']' ? 1 : -1;
        const nextIdx = (curIdx + delta + ui.visibleTabs.length) % ui.visibleTabs.length;
        selectMission(ui.visibleTabs[nextIdx].id);
      }
      return;
    }

    // Protect terminal permission digits 1..4 when awaiting_permission and no chord is pending
    if (ev.key >= '1' && ev.key <= '4' && !refs.chordPill?.textContent && isInPermissionContext(Number(ev.key))) {
      return;
    }

    const step = stepNeovimChord(ui.chordState, ev.key, now());
    if (step) {
      ui.chordState = step.nextState ?? createNeovimChordState();
      if (ui.chordTimer) {
        clearTimeout(ui.chordTimer);
        ui.chordTimer = null;
      }
      if (step.action) {
        ev.preventDefault();
        renderChordPill('');
        executeChordAction(step.action);
        return;
      }
      if (step.pendingLabel) {
        ev.preventDefault();
        renderChordPill(step.pendingLabel);
        ui.chordTimer = setTimeout(clearChord, CHORD_TIMEOUT_MS);
        return;
      }
      renderChordPill('');
    }
  }

  function handleDocumentClick(ev) {
    if (!ui.visible) return;
    const target = ev.target;
    if (
      ui.cmdPickerOpen &&
      refs.cmdPopover &&
      !refs.cmdPopover.contains(target) &&
      !refs.cmdPickerBtn?.contains(target) &&
      target !== refs.chatInput
    ) {
      closeCommandPicker();
    }
    if (
      ui.shortcutsOpen &&
      refs.shortcutsPopover &&
      !refs.shortcutsPopover.contains(target) &&
      !refs.shortcutsBtn?.contains(target)
    ) {
      closeShortcutsPopover();
    }
  }

  function handleResize() {
    if (!ui.visible) return;
    if (ui.cmdPickerOpen) positionFixedPopover(refs.cmdPopover, refs.composerBox || refs.cmdPickerBtn, 440, true);
    if (ui.shortcutsOpen) positionFixedPopover(refs.shortcutsPopover, refs.shortcutsBtn, 360, false);
  }

  /* ---------- Public Controller API ---------- */
  function getActiveMissionSnapshot() {
    const tab = getActiveTab();
    if (!tab) return null;
    const m = tab.mission || {};
    const cmds = getMissionCapturedCommands(tab);
    return {
      mission_id: m.mission_id,
      project: m.project || '',
      profile: m.profile || '',
      status: m.status || '',
      state: tab.state,
      activity_tool: m.activity_tool || '',
      latest_command: cmds.latest || tab.latestCommand || '',
      pending_decisions: (tab.questions || []).map((q) => ({
        question_id: q.question_id,
        title: q.title || '',
        critical: Boolean(q.critical),
      })),
    };
  }

  function notifyActiveMissionIfChanged() {
    const snap = getActiveMissionSnapshot();
    const key = snap
      ? `${snap.mission_id}|${snap.state}|${snap.activity_tool}|${snap.latest_command}|${snap.pending_decisions.length}`
      : 'none';
    if (key !== ui.lastSnapshotKey) {
      ui.lastSnapshotKey = key;
      onActiveMissionChange?.(snap);
    }
  }

  function render() {
    if (!ensureDOM()) return;
    applyStaticI18n();

    const missions = getMissions?.() ?? [];
    const pendingInbox = getPendingInbox?.() ?? [];
    const specs = getSpecs?.() ?? [];
    const currentMs = now();
    const allowPrune = Boolean(isMissionsLoaded?.());

    const synced = syncPinnedFinishedTabs({
      missions,
      storage,
      nowMs: currentMs,
      prevActiveIds: ui.prevActiveIds,
      allowPrune,
    });
    ui.pinnedIds = synced.pinnedIds;
    ui.prevActiveIds = synced.nextActiveIds;

    // Prune customOrder to existing missions only once missions have loaded cleanly
    if (allowPrune) {
      const validIds = new Set(missions.map((m) => m.mission_id));
      ui.customOrder = ui.customOrder.filter((id) => validIds.has(id));
    }

    const { scope, project } = resolveScopeTarget();
    const lang = getLang();
    const hubStatus = getHubStatus?.() ?? null;
    const allRes = selectVisibleZenTabs({
      missions,
      pendingInbox,
      pinnedIds: ui.pinnedIds,
      specs,
      nowMs: currentMs,
      scope: 'all',
      projectFilter: '',
      customOrder: ui.customOrder,
      lang,
      hubStatus,
    });
    const scopedRes =
      scope === 'project'
        ? selectVisibleZenTabs({
            missions,
            pendingInbox,
            pinnedIds: ui.pinnedIds,
            specs,
            nowMs: currentMs,
            scope: 'project',
            projectFilter: project,
            customOrder: ui.customOrder,
            lang,
            hubStatus,
          })
        : allRes;

    ui.visibleTabs = scopedRes.tabs || [];
    ui.unattachedQuestions = allRes.unattachedQuestions || [];
    ui.finishedPinnedCount = allRes.finishedPinnedCount || 0;

    if (!ui.visibleTabs.some((tab) => tab.id === ui.activeMissionId)) {
      ui.activeMissionId = ui.visibleTabs[0]?.id || '';
    }

    const activeTab = getActiveTab();

    renderTopbarControls(allRes.tabs || []);
    renderTabs(activeTab);
    renderAgentHeader(activeTab);
    syncSubViewStage(activeTab);
    renderComposer(activeTab);
    if (ui.cmdPickerOpen) renderCommandPicker();
    if (ui.shortcutsOpen) renderShortcutsPopover();

    if (activeTab && ui.visible) {
      void ensureChangesSummary(activeTab.id);
    }

    notifyActiveMissionIfChanged();
  }

  function selectMission(missionId, { ensureVisible = false } = {}) {
    if (!missionId) return;
    if (ensureVisible && ui.scope === 'project') {
      const targetProject = resolveScopeTarget().project;
      const targetMission = (getMissions?.() || []).find((m) => m && m.mission_id === missionId);
      if (targetMission && targetProject && (targetMission.project || '') !== targetProject) {
        ui.scope = 'all';
        ui.localProject = '';
        saveZenPreference(ZEN_SCOPE_STORAGE_KEY, 'all', storage);
      }
    }
    if (missionId !== ui.activeMissionId) {
      if (ui.activeMissionId) ui.lastActiveMissionId = ui.activeMissionId;
      ui.activeMissionId = missionId;
      ui.diffFilterQuery = '';
      if (refs.diffFilterInput) refs.diffFilterInput.value = '';
      clearStopConfirm();
      closeCommandPicker();
    }
    render();
  }

  function setVisible(visible) {
    const next = Boolean(visible);
    if (ui.visible === next && ui.built) {
      if (next) render();
      return;
    }
    ui.visible = next;
    if (next) {
      ensureDOM();
      if (!ui.silenceTimer) {
        ui.silenceTimer = setInterval(() => {
          if (ui.visible) render();
        }, SILENCE_REFRESH_MS);
      }
      render();
    } else {
      if (ui.silenceTimer) {
        clearInterval(ui.silenceTimer);
        ui.silenceTimer = null;
      }
      clearStopConfirm();
      clearChord();
      closeCommandPicker();
      closeShortcutsPopover();
      composerEnhancements?.closePicker?.();
      if (ui.attachedTimelineId) {
        timeline?.detach();
        ui.attachedTimelineId = '';
      }
      if (changes?.isVisible()) changes.hide();
      ui.diffShownFor = '';
    }
  }

  function invalidateDecisions() {
    for (const id of decisionState.cache.keys()) {
      decisionState.staleIds.add(id);
    }
    decisionState.error = '';
  }

  function refreshOrders() {
    if (ui.visible && ui.cmdPickerOpen) {
      renderCommandPicker();
    }
  }

  function insertIntoChat(mdText) {
    if (!ui.visible || !refs.chatInput || refs.chatInput.disabled) return false;
    const snippet = String(mdText ?? '').trim();
    if (!snippet) return false;
    const prev = refs.chatInput.value;
    refs.chatInput.value = prev ? `${prev}\n${snippet}` : snippet;
    if (ui.composerBoundId) ui.draftsByMission.set(ui.composerBoundId, refs.chatInput.value);
    refs.chatInput.focus();
    const len = refs.chatInput.value.length;
    refs.chatInput.setSelectionRange(len, len);
    return true;
  }

  function handleEscape() {
    if (!ui.visible) return false;
    if (hasOpenModalDialog()) return false;
    if (refs.chordPill && !refs.chordPill.hidden) {
      clearChord();
      return true;
    }
    if (ui.cmdPickerOpen) {
      closeCommandPicker();
      return true;
    }
    if (ui.shortcutsOpen) {
      closeShortcutsPopover();
      return true;
    }
    if (refs.pathPicker && !refs.pathPicker.hidden) {
      composerEnhancements?.closePicker?.();
      return true;
    }
    const active = getActiveTab();
    if (active && getTabSubView(active.id) === 'diff') {
      setTabSubView(active.id, 'chat');
      return true;
    }
    if (active && active.questions?.length > 0 && !decisionState.collapsed && !refs.decisionSlot?.hidden) {
      decisionState.collapsed = true;
      decisionState.renderedKey = '';
      renderInlineDecision(active);
      return true;
    }
    return false;
  }

  function isInPermissionContext(digit) {
    if (!ui.visible || digit < 1 || digit > 4) return false;
    const active = getActiveTab();
    return Boolean(active && !active.isTerminal && active.mission?.activity_state === 'awaiting_permission');
  }

  function bindEvents() {
    ensureDOM();
    if (ui.eventsBound || typeof document === 'undefined') return;
    ui.eventsBound = true;

    document.addEventListener('keydown', handleKeyDown);
    document.addEventListener('click', handleDocumentClick);
    window.addEventListener('resize', handleResize);

    if (typeof MutationObserver !== 'undefined') {
      ui.langObserver = new MutationObserver(() => {
        decisionState.renderedKey = '';
        if (ui.visible) {
          if (ui.attachedTimelineId && ui.attachedGroupTools) {
            timeline?.setGroupTools?.(false);
            timeline?.setGroupTools?.(true);
          }
          render();
        }
      });
      ui.langObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
    }
  }

  return {
    bindEvents,
    setVisible,
    render,
    selectMission,
    invalidateDecisions,
    refreshOrders,
    insertIntoChat,
    handleEscape,
    isInPermissionContext,
    getActiveMissionSnapshot,
  };
}
