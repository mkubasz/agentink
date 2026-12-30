/* Garrison Mission Dispatch modal, live Rex launch, server preview & mission actions. */

import { setChildren } from '/assets/core/dom.js';
import { line } from '/assets/core/plain-text.js';
import { panelText } from '/assets/steward/i18n.js';
import { hostErrorText, hostOptions, hostPreviewNotes } from '/assets/hosts.js';
import { missionInputError } from './mission-validation.js';
import { canFocus, canStop, heldText, parseNotBeforeInput, waitText, waitView } from '/assets/app/mission-waiting.js';
import { worksInFolder, worktreeBox, worktreeText } from '/assets/app/mission-worktree.js';

const REMOVE_TIMEOUT_MS = 10 * 60_000; // as long as the hub gives git

function newMissionKey() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `ui-${crypto.randomUUID()}`;
  }
  return `ui-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

export function createMissionDialogController(ctx) {
  const {
    state,
    el,
    DEFAULT_WORKFLOW,
    apiFetch,
    showBanner,
    shellQuote,
    normalizeTags,
    workflowForProject,
    getActiveVillageProject,
    isActiveMission,
    isWaitingMission,
    missionsForProject,
    missionActivityLabel,
    openMissionTimeline,
    getMissionsController,
    getMissionDialogAttachments,
    onMissionLaunched,
    selectProjectFilter,
    switchView,
    refreshAll,
  } = ctx;

  let missionPreviewTimer = null;
  let missionPreviewSeq = 0;
  let pendingLaunchedMission = null;
  const asking = new Set();
  const boundCloseDialogs = new WeakSet();
  const boundHostSelects = new WeakSet();
  const boundWorktreeBoxes = new WeakSet();
  let worktreeChoice = null; // {folder, on}: what the owner chose for the folder, in this opening of the dialog

  function cancelPendingPreview() {
    if (missionPreviewTimer) {
      clearTimeout(missionPreviewTimer);
      missionPreviewTimer = null;
    }
    missionPreviewSeq += 1;
  }

  function ensureDialogCloseHook() {
    const dialog = document.getElementById('mission-dialog');
    if (!dialog || boundCloseDialogs.has(dialog)) return;
    boundCloseDialogs.add(dialog);
    dialog.addEventListener('close', () => {
      if (!pendingLaunchedMission) return;
      const launched = pendingLaunchedMission;
      pendingLaunchedMission = null;
      openLaunchedMission(launched);
    });
  }
  ensureDialogCloseHook();

  async function focusMission(missionId) {
    try {
      const res = await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/focus`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      showBanner(res.hint || `Focused mission ${missionId} in Rex.`);
    } catch (err) {
      showBanner(`Could not focus mission: ${err.message}`, 'error');
    }
  }

  async function sendMissionInput(missionId, payload) {
    const isKey = Boolean(payload && typeof payload === 'object' && typeof payload.key === 'string' && payload.key.trim());
    const body = isKey
      ? { key: payload.key.trim() }
      : { text: payload && typeof payload === 'object' ? String(payload.text ?? '') : String(payload ?? '') };
    try {
      await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/input`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      showBanner(isKey ? `Sent key (${body.key}) to agent.` : 'Sent message to agent.');
      await refreshAll();
      return true;
    } catch (err) {
      showBanner(`Could not send message: ${err.message}`, 'error');
      return false;
    }
  }

  async function stopMission(missionId) {
    try {
      const m = await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/stop`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      if (m?.end_unconfirmed) showBanner(waitView(m, state.missions).text, 'error');
      else showBanner(`Stopped mission ${missionId}.`);
      await refreshAll();
      renderMissionHistoryInDialog();
    } catch (err) {
      showBanner(`Could not stop mission: ${err.message}`, 'error');
    }
  }

  async function finishMission(missionId) {
    try {
      const m = await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/finish`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
      if (m?.end_unconfirmed) showBanner(waitView(m, state.missions).text, 'error');
      else showBanner(`Finished mission ${missionId} cleanly.`);
      await refreshAll();
      renderMissionHistoryInDialog();
    } catch (err) {
      showBanner(`Could not finish mission: ${err.message}`, 'error');
    }
  }

  async function reopenMission(missionId, body = {}) {
    try {
      const m = await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/reopen`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      showBanner(m.agent_session_id ? `Resumed mission ${missionId} in Rex.` : `Reopened mission ${missionId} in Rex.`);
      await refreshAll();
      renderMissionHistoryInDialog();
    } catch (err) {
      const holder = err.status === 409 && err.body?.mission_id;
      if (!holder) {
        showBanner(`Could not reopen mission: ${err.message}`, 'error');
        return;
      }
      showBanner(heldText(holder, state.missions), 'error', {
        label: waitText().reopen,
        title: waitText().shareTitle,
        onClick: () => reopenMission(missionId, { ...body, share_folder: true }),
      });
    }
  }

  /** Asks the hub for one thing about a mission, once however often it is pressed. */
  async function askOnce(missionId, action, body, failed) {
    if (asking.has(missionId)) return;
    asking.add(missionId);
    try {
      await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/${action}`, { method: 'POST', body: JSON.stringify(body) });
    } catch (err) {
      showBanner(failed(err.message), 'error');
    } finally {
      asking.delete(missionId);
    }
    await refreshAll();
    renderMissionHistoryInDialog();
  }

  /** Changes what a waiting mission waits for. */
  const requeueMission = (missionId, body) => askOnce(missionId, 'requeue', body, (why) => waitText().failed(why));

  /** Removes the directory of an ended mission; ignoredSeen gives up the ignored files that
      the hub listed last. Answers with what keeps it, or null. */
  async function removeWorktree(missionId, ignoredSeen) {
    const t = worktreeText();
    try {
      const { worktree } = await apiFetch(`/v1/missions/${encodeURIComponent(missionId)}/worktree${ignoredSeen ? '?ignored=ok' : ''}`, { method: 'DELETE', timeoutMs: REMOVE_TIMEOUT_MS });
      showBanner(worktree?.leftovers ? t.doneLeftovers(line(worktree.dir)) : t.done);
    } catch (err) {
      if (err.status === 409 && err.body) return err.body;
      showBanner(t.failed(err.message), 'error');
    }
    await refreshAll();
    return null;
  }

  /** The owner's word that the agent of an ended mission is gone. */
  const releaseMission = (missionId) => askOnce(missionId, 'release', {}, (why) => waitText().notReleased(why));

  function renderMissionRow(ms) {
    const tr = panelText(document.documentElement.lang);
    const active = isActiveMission(ms);
    const launchOn = Boolean(state.hubStatus?.agent_launch_enabled);
    const wait = waitView(ms, state.missions, undefined, launchOn);
    const statusClass =
      ms.status === 'running' || ms.status === 'launching' || ms.status === 'queued'
        ? 'pill pill-rec'
        : ms.status === 'failed'
          ? 'pill pill-blocked'
          : 'pill';

    return el(
      'div',
      { class: `mission-card is-${ms.status}`, dataset: { missionId: ms.mission_id } },
      el(
        'div',
        { class: 'mission-card-top' },
        el('span', { class: statusClass }, ms.status),
        missionActivityLabel(ms)
          ? el('span', { class: `pill pill-activity is-${ms.activity_state}${isWaitingMission(ms) ? ' is-waiting' : ''}` }, missionActivityLabel(ms))
          : null,
        el('span', { class: 'pill pill-agent' }, ms.profile || 'agy'),
        ms.spec_id ? el('span', { class: 'spec-card-id' }, ms.spec_id) : null,
        el('span', { class: 'chip-outline' }, ms.runtime_kind || 'rex'),
      ),
      ms.prompt ? el('div', { class: 'mission-card-prompt' }, ms.prompt.slice(0, 120)) : null,
      ms.reason ? el('div', { class: 'mono-meta mission-card-reason' }, line(ms.reason)) : null,
      wait ? el('div', { class: 'mono-meta' }, wait.text) : null,
      el(
        'div',
        { class: 'mission-card-actions' },
        el('button', { type: 'button', class: 'btn btn-quiet btn-xs', onClick: () => openMissionTimeline(ms) }, 'Timeline'),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              document.getElementById('mission-dialog')?.close();
              getMissionsController()?.selectRun(ms.mission_id);
              switchView('missions');
            },
          },
          tr.navMissions || 'Missions',
        ),
        active || canFocus(ms, launchOn)
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: !canFocus(ms, launchOn),
                onClick: () => void focusMission(ms.mission_id),
              },
              tr.focusInRex || 'Focus in Rex',
            )
          : null,
        active
          ? el(
              'button',
              {
                type: 'button',
                class: 'btn btn-quiet btn-xs',
                disabled: !canStop(ms, launchOn),
                onClick: () => void stopMission(ms.mission_id),
              },
              tr.stopMission || 'Stop',
            )
          : ms.worktree?.removed
            ? null
            : el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  title: wait?.release ? waitText().releaseTitle : undefined,
                  disabled: !launchOn,
                  onClick: () => void (wait?.release ? releaseMission : reopenMission)(ms.mission_id),
                },
                wait?.release ? waitText().release : ms.agent_session_id ? 'Resume' : 'Reopen',
              ),
      ),
    );
  }

  function selectedMissionProject() {
    const slug = document.getElementById('m-project')?.value || '';
    if (!slug) return null;
    return (state.projects ?? []).find((p) => p.slug === slug) || null;
  }

  function syncMissionProjectOptions(selectedSlug) {
    const sel = document.getElementById('m-project');
    if (!sel) return;
    const chosen = selectedSlug && (state.projects ?? []).some((p) => p.slug === selectedSlug) ? selectedSlug : '';
    sel.replaceChildren(
      el('option', { value: '', selected: chosen === '' }, 'Global / standalone (no project)'),
      ...(state.projects ?? []).map((p) => el('option', { value: p.slug, selected: p.slug === chosen }, p.name)),
    );
  }

  function renderMissionDialogMeta(proj, cwdText = '') {
    const metaEl = document.getElementById('m-dialog-meta');
    if (!metaEl) return;
    const profileId = document.getElementById('m-profile')?.value || 'agy';
    const briefPill = state.garrisonFormat === 'brief' ? el('span', { class: 'chip-outline' }, 'Brief only') : null;
    if (proj) {
      setChildren(
        metaEl,
        el('span', { class: 'pill pill-rec' }, proj.name),
        proj.type ? el('span', { class: 'chip-outline' }, proj.type) : null,
        el('span', { class: 'pill pill-agent' }, profileId),
        briefPill,
        cwdText || proj.path ? el('span', { class: 'mono-meta' }, cwdText || proj.path) : null,
      );
    } else {
      setChildren(
        metaEl,
        el('span', { class: 'pill pill-rec' }, 'Global (standalone)'),
        el('span', { class: 'pill pill-agent' }, profileId),
        briefPill,
        cwdText ? el('span', { class: 'mono-meta' }, cwdText) : el('span', { class: 'mono-meta' }, '<data>/missions'),
      );
    }
  }

  function renderMissionHistoryInDialog() {
    const listEl = document.getElementById('m-missions-list');
    const countEl = document.getElementById('m-missions-count');
    if (!listEl) return;
    const proj = selectedMissionProject();
    const rows = proj ? missionsForProject(proj.slug) : (state.missions ?? []).filter((m) => !m.project);
    if (countEl) countEl.textContent = String(rows.length);
    if (!rows.length) {
      listEl.replaceChildren(
        el('span', { class: 'mono-meta' }, proj ? 'No missions recorded for this project yet.' : 'No standalone global missions yet.'),
      );
      return;
    }
    listEl.replaceChildren(...rows.slice(0, 8).map(renderMissionRow));
  }

  function syncMissionCwdVisibility() {
    const proj = selectedMissionProject();
    const cwdField = document.getElementById('m-cwd-field');
    const overrideWrap = document.getElementById('m-cwd-override-wrap');
    const overrideCheck = document.getElementById('m-cwd-override');
    const cwdEl = document.getElementById('m-cwd');
    const cwdHint = document.getElementById('m-cwd-hint');
    const isGlobal = !proj;
    // A machine has its own folder for the project (ADR 0022): no Mac path goes with it.
    const onHost = Boolean(selectedMissionHost());
    const showCwd = !onHost && (isGlobal || Boolean(overrideCheck?.checked));
    if (cwdField) cwdField.hidden = !showCwd;
    if (overrideWrap) overrideWrap.hidden = isGlobal || onHost;
    if (cwdEl) {
      cwdEl.placeholder = proj?.path
        ? `${proj.path} (project default)`
        : '/path/to/dir or leave blank for <data>/missions';
      if (!showCwd) cwdEl.value = '';
    }
    if (cwdHint) {
      cwdHint.textContent = proj?.path
        ? `Optional override (blank uses project path: ${proj.path}).`
        : 'Leave blank for <data>/missions, or pick a local folder.';
    }
  }

  function selectedMissionHost() {
    return document.getElementById('m-host')?.value || '';
  }

  /* The machines a mission may run on: this Mac first, then each registered
     one with its reach. The field hides while no machine is registered. */
  function syncMissionHostOptions() {
    const sel = document.getElementById('m-host');
    if (!sel) return;
    const options = hostOptions(state.hosts);
    const keep = options.some((o) => o.value === sel.value) ? sel.value : '';
    sel.replaceChildren(...options.map((o) => el('option', { value: o.value, selected: o.value === keep }, o.label)));
    sel.value = keep;
    const field = document.getElementById('m-host-field');
    if (field) field.hidden = options.length < 2;
    if (!boundHostSelects.has(sel)) {
      boundHostSelects.add(sel);
      sel.addEventListener('change', () => {
        syncMissionCwdVisibility();
        renderMissionHostPreview(null, '');
        updateMissionPreview(true);
      });
    }
  }

  function renderMissionHostPreview(preview, host) {
    const box = document.getElementById('m-host-preview');
    if (!box) return;
    const notes = hostPreviewNotes(preview, host);
    box.hidden = notes.length === 0;
    box.replaceChildren(...notes.map((n) => el('p', { class: n.level === 'error' ? 'form-error host-preview-note' : `host-preview-note host-note-${n.level}` }, n.text)));
  }

  const worktreeFolder = () => selectedMissionProject()?.slug || document.getElementById('m-cwd')?.value.trim() || '';

  /* "In its own directory": not for a machine, where a mission always has one, and not
     for the hub's own folder, which has no project in it. */
  function syncMissionWorktree() {
    const box = document.getElementById('m-worktree');
    const row = document.getElementById('m-worktree-row');
    const note = document.getElementById('m-worktree-note');
    if (!box || !row || !note) return;
    const slug = selectedMissionProject()?.slug || '';
    const cwd = document.getElementById('m-cwd')?.value.trim() || '';
    const folder = worktreeFolder();
    if (!boundWorktreeBoxes.has(box)) {
      boundWorktreeBoxes.add(box);
      box.addEventListener('change', () => {
        worktreeChoice = { folder: worktreeFolder(), on: box.checked };
        updateMissionPreview(true);
      });
    }
    row.hidden = Boolean(selectedMissionHost()) || !folder;
    const view = worktreeBox({
      busy: worksInFolder(state.missions, slug, cwd),
      choice: worktreeChoice?.folder === folder ? worktreeChoice.on : undefined,
      preview: state.missionPreviewProj === slug ? state.missionPreview?.worktree : undefined,
    }, document.documentElement.lang);
    box.checked = !row.hidden && view.checked;
    box.disabled = view.disabled;
    note.textContent = view.note;
  }

  function syncMissionWorkflowHint() {
    const wfVal = document.getElementById('m-workflow')?.value || 'Single Mission';
    const hintEl = document.getElementById('m-workflow-hint');
    if (!hintEl) return;
    const lower = wfVal.toLowerCase();
    if (lower === 'single mission') {
      hintEl.textContent = 'One-off agent run (tracked in Missions; does not create a Quest Board card).';
    } else if (lower === 'research only') {
      hintEl.textContent = 'Read-only investigation (for deep multi-stage web/sandbox research, use Scout).';
    } else if (lower === 'code review') {
      hintEl.textContent = 'Reviews changes for bugs, risks, and missing tests without rewriting.';
    } else if (lower === 'bug investigation') {
      hintEl.textContent = 'Reproduces the bug, traces path:line root cause, and verifies a fix.';
    } else {
      hintEl.textContent = 'Structured workflow — creates & updates a spec card on the Quest Board.';
    }
  }

  function getAvailableMissionProfiles() {
    return state.hubStatus?.agent_profiles?.length
      ? state.hubStatus.agent_profiles
      : [
          { id: 'agy', label: 'Antigravity CLI', default_model: 'gemini-4-neon-high', default_effort: 'high' },
          {
            id: 'pi',
            label: 'Pi Coding Agent',
            default_model: 'gemini-4-neon',
            default_effort: 'high',
            allowed_models: [
              'gemini-4-neon',
              'gemini-4-carbon',
              'gemini-4-hydrogen',
              'gemini-3.5-flash-lite',
              'google-ai-ultra/gemini-4-neon',
              'google-ai-ultra/gemini-4-carbon',
              'google-ai-ultra/gemini-4-hydrogen',
              'google-ai-ultra/gemini-3.5-flash-lite',
            ],
            allowed_efforts: ['off', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'],
          },
          {
            id: 'claude',
            label: 'Claude Code',
            default_model: 'opus',
            default_effort: 'high',
            allowed_models: ['opus', 'claude-opus-5-6', 'fable', 'sonnet', 'claude-sonnet-5-6', 'haiku'],
            allowed_efforts: ['low', 'medium', 'high', 'xhigh', 'max'],
          },
        ];
  }

  function applySelectedMissionProfileDefaults(force = false) {
    const profiles = getAvailableMissionProfiles();
    const profSel = document.getElementById('m-profile');
    const prof = profiles.find((p) => p.id === profSel?.value) || profiles[0];
    if (!prof) return;

    const modelInput = document.getElementById('m-model');
    const modelList = document.getElementById('m-model-list');
    const allowedModels = prof.allowed_models?.length ? prof.allowed_models : [prof.default_model].filter(Boolean);
    if (modelList) {
      modelList.replaceChildren(...allowedModels.map((m) => el('option', { value: m })));
    }
    if (modelInput) {
      const cur = modelInput.value.trim();
      const disallowed = prof.allowed_models?.length && cur && !prof.allowed_models.includes(cur);
      if (force || !cur || disallowed) {
        modelInput.value = prof.default_model || prof.allowed_models?.[0] || '';
      }
    }

    const effortSel = document.getElementById('m-effort');
    if (effortSel) {
      const allowedEfforts = prof.allowed_efforts?.length ? prof.allowed_efforts : ['none', 'low', 'medium', 'high', 'xhigh', 'max'];
      const curEff = effortSel.value;
      const fallbackEff = allowedEfforts.includes('high') ? 'high' : allowedEfforts[0];
      const nextEff =
        force || !allowedEfforts.includes(curEff)
          ? prof.default_effort && allowedEfforts.includes(prof.default_effort)
            ? prof.default_effort
            : fallbackEff
          : curEff;
      effortSel.replaceChildren(...allowedEfforts.map((ef) => el('option', { value: ef, selected: ef === nextEff }, ef)));
    }
    const wfSel = document.getElementById('m-workflow');
    if (wfSel && prof.default_workflow) {
      const hasOpt = [...wfSel.options].some((o) => o.value === prof.default_workflow);
      if (hasOpt && (force || !wfSel.value || wfSel.value === 'Single Mission')) {
        wfSel.value = prof.default_workflow;
      }
    }
    syncMissionWorkflowHint();
    syncMissionFormatButtons();
  }

  function syncMissionWorkflowOptions(proj) {
    const wfSel = document.getElementById('m-workflow');
    if (!wfSel) return;
    const wf = proj ? workflowForProject(proj.slug) : DEFAULT_WORKFLOW;
    const opts = [];
    const seen = new Set();
    const pushOpt = (value, label) => {
      if (!value || seen.has(value)) return;
      seen.add(value);
      opts.push({ value, label });
    };
    if (wf.id && wf.id !== 'spec-flow') {
      pushOpt(wf.id, `${wf.label || wf.id} (${wf.id} · project)`);
    }
    pushOpt('Single Mission', 'Single Mission (standalone)');
    for (const preset of state.workflowPresets || []) {
      pushOpt(preset.id, `${preset.label || preset.id} (${preset.id})`);
    }
    pushOpt('spec-flow', 'spec-flow (structured spec)');
    pushOpt('Research Only', 'Research Only');
    pushOpt('Code Review', 'Code Review');
    pushOpt('Bug Investigation', 'Bug Investigation');

    const profiles = getAvailableMissionProfiles();
    const profSel = document.getElementById('m-profile');
    const activeProf = profiles.find((p) => p.id === profSel?.value);
    const preferred =
      (wf.id && wf.id !== 'spec-flow' ? wf.id : '') ||
      activeProf?.default_workflow ||
      wfSel.value ||
      'Single Mission';
    const selectedVal = opts.some((o) => o.value === preferred) ? preferred : opts[0].value;
    wfSel.replaceChildren(...opts.map((o) => el('option', { value: o.value, selected: o.value === selectedVal }, o.label)));
  }

  function syncMissionProfilesAndBanner(forceDefaults = false) {
    const profSel = document.getElementById('m-profile');
    const profiles = getAvailableMissionProfiles();
    if (profSel) {
      const prev = profSel.value;
      const chosen = profiles.some((p) => p.id === prev) ? prev : profiles[0].id;
      profSel.replaceChildren(...profiles.map((p) => el('option', { value: p.id, selected: p.id === chosen }, `${p.label || p.id} (${p.id})`)));
    }
    applySelectedMissionProfileDefaults(forceDefaults);

    const launchOn = Boolean(state.hubStatus?.agent_launch_enabled);
    const banner = document.getElementById('m-launch-banner');
    if (banner) {
      banner.textContent = launchOn
        ? ''
        : 'Live Rex dispatch is OFF (start agentinkd with --enable-agent-launch). Copy Command / Copy Brief fallback stays active.';
      banner.hidden = launchOn;
      banner.classList.toggle('is-live-on', launchOn);
    }

    const launchBtn = document.getElementById('m-launch-btn');
    if (launchBtn) {
      launchBtn.disabled = false;
      launchBtn.setAttribute('aria-disabled', String(!launchOn));
      launchBtn.classList.toggle('is-disabled-hint', !launchOn);
      launchBtn.title = launchOn ? 'Launch agent directly in Rex (⌘↵ / Ctrl+↵)' : 'Start agentinkd with --enable-agent-launch to enable live launch';
    }
  }

  function syncMissionFormatButtons() {
    const profileId = document.getElementById('m-profile')?.value || 'agy';
    for (const btn of document.querySelectorAll('[data-mission-format]')) {
      const active = btn.dataset.missionFormat === state.garrisonFormat;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', String(active));
    }
    const copyBtn = document.getElementById('m-copy-btn');
    if (copyBtn) {
      copyBtn.textContent = state.garrisonFormat === 'agy' ? 'Copy Command' : 'Copy Brief';
    }
    const outEl = document.getElementById('m-output');
    if (outEl) {
      outEl.placeholder =
        state.garrisonFormat === 'brief'
          ? 'Generated mission brief will appear here…'
          : `Generated ${profileId} CLI command will appear here…`;
    }
    renderMissionDialogMeta(selectedMissionProject(), document.getElementById('m-cwd')?.value.trim() || '');
  }

  function readMissionFormInputs() {
    const rawPrompt = document.getElementById('m-prompt')?.value.trim() ?? '';
    const attachments = getMissionDialogAttachments();
    const depRaw = document.getElementById('m-depends-on')?.value?.trim() ?? '';
    const dependsOn = depRaw ? depRaw.split(',').map((s) => s.trim()).filter(Boolean) : [];
    const notBeforeRaw = document.getElementById('m-not-before')?.value?.trim() ?? '';
    const parsedNotBefore = parseNotBeforeInput(notBeforeRaw);
    return {
      project: document.getElementById('m-project')?.value || '',
      host: selectedMissionHost(),
      cwd: selectedMissionHost() ? '' : (document.getElementById('m-cwd')?.value.trim() ?? ''),
      specId: document.getElementById('m-spec-id')?.value?.trim() ?? '',
      profile: document.getElementById('m-profile')?.value || 'agy',
      prompt: attachments ? attachments.compose(rawPrompt) : rawPrompt,
      workflow: document.getElementById('m-workflow')?.value || 'Single Mission',
      model: document.getElementById('m-model')?.value.trim() ?? '',
      effort: document.getElementById('m-effort')?.value || 'high',
      tags: normalizeTags(document.getElementById('m-tags')?.value ?? ''),
      skipPermissions: Boolean(document.getElementById('m-skip-permissions')?.checked),
      worktree: Boolean(document.getElementById('m-worktree')?.checked),
      dependsOn,
      notBeforeRaw,
      notBefore: parsedNotBefore.ok ? parsedNotBefore.iso : '',
      notBeforePreview: parsedNotBefore,
      preClarify: Boolean(document.getElementById('m-pre-clarify')?.checked),
      autoExit: Boolean(document.getElementById('m-auto-exit')?.checked),
    };
  }

  function syncMissionDependencyOptions(selectedSlug) {
    const sel = document.getElementById('m-depends-on');
    if (!sel || sel.tagName !== 'SELECT') return;
    const prev = sel.value || '';
    const eligible = (state.missions ?? []).filter((m) =>
      !m.host
      && (m.project || '') === (selectedSlug || '')
      && (['queued', 'launching', 'running'].includes(m.status) || (m.status === 'finished' && !m.end_unconfirmed && !m.end_dirty)),
    );
    const keepPrev = eligible.some((m) => m.mission_id === prev);
    const opts = [
      el('option', { value: '', selected: !keepPrev }, 'None (start immediately)'),
      ...eligible.map((m) => {
        const label = `${m.spec_id || m.mission_id.slice(0, 8)} · ${m.status} · ${(m.prompt || '').slice(0, 40)}`;
        return el('option', { value: m.mission_id, selected: keepPrev && m.mission_id === prev }, label);
      }),
    ];
    sel.replaceChildren(...opts);
    sel.value = keepPrev ? prev : '';
  }

  function syncQueueScheduleHints(f) {
    const schedPreview = document.getElementById('m-not-before-preview');
    if (schedPreview) {
      if (!f.notBeforeRaw) {
        schedPreview.textContent = '';
        schedPreview.hidden = true;
      } else if (!f.notBeforePreview.ok) {
        schedPreview.textContent = f.notBeforePreview.error;
        schedPreview.hidden = false;
      } else {
        schedPreview.textContent = f.notBeforePreview.label;
        schedPreview.hidden = false;
      }
    }

    const warnEl = document.getElementById('m-skip-permissions-warning');
    if (warnEl) {
      const unattended = f.dependsOn.length > 0 || Boolean(f.notBeforeRaw) || f.autoExit;
      if (f.autoExit && !f.skipPermissions && (f.profile === 'agy' || f.profile === 'claude')) {
        warnEl.textContent = `auto_exit on ${f.profile} requires Auto-approve tool permissions (--dangerously-skip-permissions).`;
        warnEl.hidden = false;
      } else if (unattended && !f.skipPermissions && (f.profile === 'agy' || f.profile === 'claude')) {
        warnEl.textContent = 'Unattended queue warning: permissions default OFF; the agent may pause for approval overnight unless you opt in.';
        warnEl.hidden = false;
      } else if (f.skipPermissions) {
        warnEl.textContent = 'Auto-approve is ON for this mission only (never persisted across launches).';
        warnEl.hidden = false;
      } else {
        warnEl.textContent = '';
        warnEl.hidden = true;
      }
    }
  }

  function missionPreviewSignature(proj, f) {
    return JSON.stringify({
      slug: proj?.slug || '',
      host: f.host,
      cwd: f.cwd,
      profile: f.profile,
      model: f.model,
      effort: f.effort,
      workflow: f.workflow,
      prompt: f.prompt,
      tags: f.tags,
      skipPermissions: Boolean(f.skipPermissions),
    });
  }

  function validateMissionInputs(f) {
    return missionInputError(f, getAvailableMissionProfiles().find((p) => p.id === f.profile));
  }

  function buildMissionOutput(proj, f) {
    if (!f.prompt) {
      return { ok: false, error: 'Enter a mission goal / prompt before copying.', text: '' };
    }

    const sig = missionPreviewSignature(proj, f);
    const preview = state.missionPreview;
    const freshPreview = preview && state.missionPreviewSig === sig ? preview : null;
    const preamble = preview?.preamble && state.missionPreviewProj === (proj?.slug || '') ? `${preview.preamble}\n\n` : '';

    if (state.garrisonFormat === 'brief') {
      if (freshPreview?.brief_preview) {
        return { ok: true, error: '', text: freshPreview.brief_preview };
      }
      const headerParts = ['Mission', proj?.slug || 'global', f.workflow, f.model || 'default', f.effort];
      if (f.tags.length) headerParts.push(f.tags.join(' '));
      return { ok: true, error: '', text: `${preamble}[${headerParts.join(' | ')}]\n${f.prompt}` };
    }

    const targetPath = f.cwd || proj?.path?.trim() || freshPreview?.cwd?.trim() || '';
    if (freshPreview?.command_preview) {
      const prefix = targetPath ? `cd ${shellQuote(targetPath)} && ` : '';
      return { ok: true, error: '', text: `${prefix}${freshPreview.command_preview}` };
    }

    const tagSegment = f.tags.length ? ` | ${f.tags.join(' ')}` : '';
    const fullBrief = `${preamble}[${f.workflow}${tagSegment}] ${f.prompt}`;
    const modelPart = f.model ? ` --model ${shellQuote(f.model)}` : '';
    const effortFlag = f.profile === 'pi' ? '--thinking' : '--effort';
    const effortPart = f.effort ? ` ${effortFlag} ${shellQuote(f.effort)}` : '';
    const skipPermPart = f.skipPermissions && (f.profile === 'agy' || f.profile === 'claude') ? ' --dangerously-skip-permissions' : '';
    const promptPart = f.profile === 'agy' ? ` --prompt-interactive=${shellQuote(fullBrief)}` : ` -- ${shellQuote(fullBrief)}`;
    const prefix = targetPath ? `cd ${shellQuote(targetPath)} && ` : '';
    const cmd = `${prefix}${shellQuote(f.profile)}${modelPart}${effortPart}${skipPermPart}${promptPart}`;
    return { ok: true, error: '', text: cmd };
  }

  function renderMissionSkillsPreview(preview) {
    const box = document.getElementById('m-skills-preview');
    if (!box) return;
    const items = preview?.items ?? [];
    const warnings = preview?.warnings ?? [];
    if (!items.length && !warnings.length) {
      box.hidden = true;
      box.replaceChildren();
      return;
    }

    const children = [];
    if (items.length) {
      children.push(
        el('div', { class: 'field-label' }, `Read-first context injected (${items.length})`),
        el(
          'ul',
          { class: 'mission-skills-list' },
          ...items.map((it) =>
            el('li', {}, el('span', { class: 'pill pill-agent' }, it.kind), ' ', el('code', { class: 'md-code' }, it.path), it.label ? ` — ${it.label}` : ''),
          ),
        ),
      );
    }
    for (const w of warnings) {
      children.push(el('div', { class: 'mission-skill-warning', role: 'alert' }, `Warning: ${w}`));
    }

    box.hidden = false;
    box.replaceChildren(...children);
  }

  async function fetchMissionServerPreview() {
    const proj = selectedMissionProject();
    const f = readMissionFormInputs();
    if (validateMissionInputs(f)) {
      updateMissionPreview(false);
      return;
    }
    const sig = missionPreviewSignature(proj, f);
    const seq = ++missionPreviewSeq;
    const endpoint = proj ? `/v1/projects/${encodeURIComponent(proj.slug)}/missions/preview` : '/v1/missions/preview';

    try {
      const resp = await apiFetch(endpoint, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          host: f.host || undefined,
          cwd: f.cwd || undefined,
          profile: f.profile,
          model: f.model,
          effort: f.effort,
          workflow: f.workflow,
          prompt: f.prompt,
          tags: f.tags.map((t) => t.replace(/^#/, '')),
          skip_permissions: f.skipPermissions || undefined,
          worktree: f.worktree || undefined,
        }),
      });
      if (seq !== missionPreviewSeq) return;
      state.missionPreview = resp;
      state.missionPreviewSig = sig;
      state.missionPreviewProj = proj?.slug || '';
      state.missionPreviewError = '';
      state.missionPreviewStatus = 0;
      renderMissionDialogMeta(proj, f.host ? `${f.host}: własny folder projektu` : f.cwd || resp?.cwd || '');
      renderMissionHostPreview(resp?.host_preview, f.host);
      renderMissionSkillsPreview(resp);
      updateMissionPreview(false);
    } catch (err) {
      if (seq !== missionPreviewSeq) return;
      state.missionPreview = null;
      state.missionPreviewSig = '';
      state.missionPreviewError = f.host ? hostErrorText(err?.message || 'Preview failed', f.host) : err?.message || 'Preview failed';
      state.missionPreviewStatus = err?.status || 0;
      renderMissionHostPreview(null, '');
      if (f.host) renderMissionDialogMeta(proj, `${f.host}: własny folder projektu`);
      renderMissionSkillsPreview(null);
      updateMissionPreview(false);
    }
  }

  function updateMissionPreview(triggerServer = true) {
    const proj = selectedMissionProject();
    const outEl = document.getElementById('m-output');
    const errEl = document.getElementById('m-form-error');
    if (triggerServer) {
      ++missionPreviewSeq;
      clearTimeout(missionPreviewTimer);
      missionPreviewTimer = null;
      state.missionIdempKey = newMissionKey();
      state.missionPreview = null;
      renderMissionSkillsPreview(null);
      state.missionPreviewSig = '';
      state.missionPreviewError = '';
      state.missionPreviewStatus = 0;
    }
    syncMissionWorktree(); // sets the box, so it comes before the form is read
    const f = readMissionFormInputs();
    syncQueueScheduleHints(f);
    const inputError = validateMissionInputs(f);
    const result = inputError ? { ok: false, error: inputError, text: '' } : buildMissionOutput(proj, f);

    if (result.ok) {
      if (outEl) outEl.value = result.text;
      if (errEl) {
        if (state.missionPreviewError) {
          errEl.textContent = state.missionPreviewError;
          errEl.hidden = false;
        } else {
          errEl.hidden = true;
        }
      }
    } else {
      if (outEl) outEl.value = '';
      if (errEl) {
        if (state.missionPreviewError) {
          errEl.textContent = state.missionPreviewError;
          errEl.hidden = false;
        } else if (inputError || f.prompt) {
          errEl.textContent = result.error;
          errEl.hidden = false;
        } else {
          errEl.hidden = true;
        }
      }
    }

    if (triggerServer && !inputError) {
      missionPreviewTimer = setTimeout(() => void fetchMissionServerPreview(), 220);
    }
    return result;
  }

  /* Presets a model, moving to an agent CLI that accepts it. False: no CLI does, the defaults stay. */
  function applyRequestedMissionModel(model) {
    const profSel = document.getElementById('m-profile');
    const modelInput = document.getElementById('m-model');
    if (!profSel || !modelInput) return false;
    const accepting = getAvailableMissionProfiles().filter(
      (p) => p.default_model === model || p.allowed_models?.includes(model),
    );
    if (!accepting.length) return false;
    if (!accepting.some((p) => p.id === profSel.value)) {
      profSel.value = accepting[0].id;
      applySelectedMissionProfileDefaults(true);
    }
    modelInput.value = model;
    return true;
  }

  function openMissionDialog(proj, opts = {}) {
    const target = opts.allowGlobal ? proj || null : proj || getActiveVillageProject() || null;

    pendingLaunchedMission = null;
    worktreeChoice = null;
    ensureDialogCloseHook();
    state.missionIdempKey = newMissionKey();
    state.missionPreview = null;
    state.missionPreviewSig = '';
    state.missionPreviewProj = target?.slug || '';
    state.missionPreviewError = '';

    const dialog = document.getElementById('mission-dialog');
    syncMissionProjectOptions(target?.slug || '');
    syncMissionDependencyOptions(target?.slug || '');
    const skipPermEl = document.getElementById('m-skip-permissions');
    if (skipPermEl) skipPermEl.checked = false;
    const specIdEl = document.getElementById('m-spec-id');
    if (specIdEl) specIdEl.value = opts.specId || '';
    const depEl = document.getElementById('m-depends-on');
    if (depEl) depEl.value = opts.dependsOn || '';
    const nbEl = document.getElementById('m-not-before');
    if (nbEl) nbEl.value = opts.notBefore || '';
    const prepEl = document.getElementById('m-pre-clarify');
    if (prepEl) prepEl.checked = Boolean(opts.preClarify);
    const autoExitEl = document.getElementById('m-auto-exit');
    if (autoExitEl) autoExitEl.checked = Boolean(opts.autoExit);
    const overrideCheck = document.getElementById('m-cwd-override');
    if (overrideCheck) overrideCheck.checked = false;
    const cwdEl = document.getElementById('m-cwd');
    if (cwdEl) cwdEl.value = '';
    syncMissionHostOptions();
    renderMissionHostPreview(null, '');
    syncMissionCwdVisibility();
    getMissionDialogAttachments()?.clear();
    const errEl = document.getElementById('m-form-error');
    if (errEl) errEl.hidden = true;
    const copyStatusEl = document.getElementById('m-copy-status');
    if (copyStatusEl) copyStatusEl.textContent = '';

    syncMissionWorkflowOptions(target);
    syncMissionProfilesAndBanner(true);
    if (opts.model && !applyRequestedMissionModel(opts.model) && copyStatusEl) {
      const used = document.getElementById('m-model')?.value || '';
      copyStatusEl.textContent =
        document.documentElement.lang === 'pl'
          ? `Żaden agent nie przyjmuje modelu „${opts.model}”. Ustawiono ${used}.`
          : `No agent CLI accepts the model "${opts.model}". Using ${used}.`;
    }
    if (opts.workflow) {
      const wfSel = document.getElementById('m-workflow');
      const wfOptions = Array.isArray(wfSel?.options) ? wfSel.options : [...(wfSel?.options ?? [])];
      if (wfSel && (!wfOptions.length || wfOptions.some((o) => o.value === opts.workflow))) {
        wfSel.value = opts.workflow;
      }
    }
    syncMissionWorkflowHint();
    syncMissionFormatButtons();
    renderMissionDialogMeta(target);
    renderMissionHistoryInDialog();
    updateMissionPreview(true);

    if (dialog && !dialog.open) dialog.showModal();
    document.getElementById('m-prompt')?.focus();
  }

  function showMissionFormError(msg, focusEl = null, statusText = 'Launch failed — see error above.') {
    cancelPendingPreview();
    const errEl = document.getElementById('m-form-error');
    const statusEl = document.getElementById('m-copy-status');
    if (errEl) {
      errEl.textContent = msg;
      errEl.hidden = false;
      if (typeof errEl.scrollIntoView === 'function') {
        errEl.scrollIntoView({ block: 'nearest' });
      }
    }
    if (statusEl && statusText !== null) {
      statusEl.textContent = statusText;
    }
    showBanner(msg, 'error');
    if (focusEl && typeof focusEl.focus === 'function') {
      focusEl.focus();
    }
  }

  function handleUploadError(err, file) {
    const dialog = document.getElementById('mission-dialog');
    if (!dialog?.open) return;
    const msg = `Could not attach ${file?.name || 'file'}: ${err?.message || 'upload failed'}`;
    showMissionFormError(msg, null, null);
  }

  async function submitMissionLaunch() {
    ensureDialogCloseHook();
    const proj = selectedMissionProject();
    const errEl = document.getElementById('m-form-error');
    const statusEl = document.getElementById('m-copy-status');
    const launchBtn = document.getElementById('m-launch-btn');
    const attachments = getMissionDialogAttachments();
    const f = readMissionFormInputs();

    if (!state.hubStatus?.agent_launch_enabled) {
      showMissionFormError('Live Rex dispatch is disabled. Start agentinkd with --enable-agent-launch (or use Copy Command / Copy Brief).');
      return;
    }

    if (attachments?.isUploading()) {
      showMissionFormError('Wait for attachments to finish uploading before launching.');
      return;
    }

    if (!f.prompt) {
      showMissionFormError('Enter a mission goal / prompt before launching.', document.getElementById('m-prompt'));
      return;
    }

    const inputError = validateMissionInputs(f);
    if (inputError) {
      showMissionFormError(inputError);
      return;
    }

    if (f.notBeforeRaw && !f.notBeforePreview.ok) {
      showMissionFormError(f.notBeforePreview.error, document.getElementById('m-not-before'));
      return;
    }

    if (f.autoExit && !f.skipPermissions && (f.profile === 'agy' || f.profile === 'claude')) {
      showMissionFormError(`auto_exit requires Auto-approve tool permissions (--dangerously-skip-permissions) on ${f.profile}.`);
      return;
    }

    cancelPendingPreview();
    errEl.hidden = true;
    statusEl.textContent = f.host ? `Wysyłam misję do ${f.host}…` : 'Launching in Rex…';
    if (launchBtn) launchBtn.disabled = true;

    if (!state.missionIdempKey) {
      state.missionIdempKey = newMissionKey();
    }

    const endpoint = proj ? `/v1/projects/${encodeURIComponent(proj.slug)}/missions` : '/v1/missions';

    const promptEl = document.getElementById('m-prompt');
    const launchedText = promptEl.value;
    const launchedItems = attachments?.getItems() ?? [];
    let m;

    try {
      m = await apiFetch(endpoint, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          host: f.host || undefined,
          cwd: f.cwd || undefined,
          spec_id: f.specId || undefined,
          profile: f.profile,
          model: f.model,
          effort: f.effort,
          workflow: f.workflow,
          prompt: f.prompt,
          tags: f.tags.map((t) => t.replace(/^#/, '')),
          idempotency_key: state.missionIdempKey,
          skip_permissions: f.skipPermissions || undefined,
          worktree: f.worktree || undefined,
          depends_on: f.dependsOn.length ? f.dependsOn : undefined,
          not_before: f.notBefore || undefined,
          pre_clarify: f.preClarify || undefined,
          auto_exit: f.autoExit || undefined,
        }),
      });
    } catch (err) {
      const message = f.host ? hostErrorText(err?.message || '', f.host) : err?.message;
      const detail = err?.status ? `${message} (HTTP ${err.status})` : message || 'Mission launch failed.';
      showMissionFormError(detail);
      return;
    } finally {
      state.missionIdempKey = newMissionKey();
      syncMissionProfilesAndBanner();
    }

    statusEl.textContent = `Launched ${m.mission_id} (${m.status}).`;
    const wait = waitView(m, state.missions);
    showBanner(
      f.host
        ? `Misja wysłana do ${f.host}: ${m.status}.`
        : wait
          ? wait.text
          : `Launched ${m.profile} mission in Rex${proj ? ` for ${proj.name}` : ' (Global)'}.`,
    );

    if (promptEl.value === launchedText) promptEl.value = '';
    attachments?.discard(launchedItems);
    const dialog = document.getElementById('mission-dialog');
    /* A launch takes seconds: what was typed or attached meanwhile is the next draft, so leave its author there. */
    if (!readMissionFormInputs().prompt && !attachments?.isUploading()) {
      pendingLaunchedMission = null;
      dialog?.close();
      openLaunchedMission(m);
    } else if (!dialog?.open) {
      pendingLaunchedMission = null;
      openLaunchedMission(m);
    } else {
      pendingLaunchedMission = m;
    }
    await refreshAll();
  }

  function openLaunchedMission(m) {
    const project = m.project || '';
    if (state.project && state.project !== project && !state.zenMode) {
      selectProjectFilter(project);
    }
    /* Bump missions sequence so any older in-flight list refresh cannot overwrite the newly launched mission. */
    state.missionsSeq = (state.missionsSeq || 0) + 1;
    /* selectRun falls back to the first run when the list does not hold the id yet. */
    if (!state.missions.some((x) => x.mission_id === m.mission_id)) {
      state.missions = [m, ...state.missions];
    }
    if (typeof onMissionLaunched === 'function' && onMissionLaunched(m) === true) {
      return;
    }
    getMissionsController()?.selectRun(m.mission_id);
    switchView('missions');
  }

  async function submitMissionCopy(event) {
    event.preventDefault();
    const proj = selectedMissionProject();
    const errEl = document.getElementById('m-form-error');
    const statusEl = document.getElementById('m-copy-status');
    const outEl = document.getElementById('m-output');

    const f = readMissionFormInputs();
    const sig = missionPreviewSignature(proj, f);
    if (validateMissionInputs(f)) {
      updateMissionPreview(false);
      statusEl.textContent = '';
      return;
    }
    if (f.prompt && state.missionPreviewSig !== sig) {
      if (missionPreviewTimer) {
        clearTimeout(missionPreviewTimer);
        missionPreviewTimer = null;
      }
      await fetchMissionServerPreview();
      if (sig !== missionPreviewSignature(selectedMissionProject(), readMissionFormInputs())) return;
    }

    const result = buildMissionOutput(proj, f);
    if (state.missionPreviewError && state.missionPreviewStatus >= 400 && state.missionPreviewStatus < 500) {
      errEl.textContent = state.missionPreviewError;
      errEl.hidden = false;
      statusEl.textContent = '';
      return;
    }
    if (!result.ok) {
      errEl.textContent = result.error;
      errEl.hidden = false;
      statusEl.textContent = '';
      return;
    }

    if (state.missionPreviewError) {
      errEl.textContent = state.missionPreviewError;
      errEl.hidden = false;
    } else {
      errEl.hidden = true;
    }
    outEl.value = result.text;

    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        await navigator.clipboard.writeText(result.text);
        statusEl.textContent = 'Copied to clipboard.';
        showBanner(`Copied Garrison ${state.garrisonFormat === 'agy' ? 'command' : 'brief'} for ${proj?.name || 'project'}.`);
        return;
      }
    } catch {
      // Fall through to selectable readonly textarea fallback.
    }

    outEl.focus();
    outEl.select();
    let copied = false;
    try {
      copied = document.execCommand('copy');
    } catch {
      copied = false;
    }
    statusEl.textContent = copied ? 'Copied to clipboard.' : 'Selected above — press Cmd/Ctrl+C to copy.';
  }

  return {
    renderMissionRow,
    focusMission,
    sendMissionInput,
    stopMission,
    finishMission,
    reopenMission,
    requeueMission,
    releaseMission,
    removeWorktree,
    selectedMissionProject,
    renderMissionDialogMeta,
    renderMissionHistoryInDialog,
    applySelectedMissionProfileDefaults,
    syncMissionDependencyOptions,
    syncMissionWorkflowOptions,
    syncMissionCwdVisibility,
    syncMissionHostOptions,
    fetchMissionServerPreview,
    syncMissionWorkflowHint,
    syncMissionProfilesAndBanner,
    syncMissionFormatButtons,
    updateMissionPreview,
    openMissionDialog,
    handleUploadError,
    submitMissionLaunch,
    submitMissionCopy,
  };
}
