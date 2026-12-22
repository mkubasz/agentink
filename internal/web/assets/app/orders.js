/* Orders view: Backend-persisted Prompt Collection (/v1/orders), Versioned Templates,
   Self-Improvement Pipeline (Steward AIProvider + labeled offline heuristic fallback),
   and per-order Golden Tests. */

import { clean, spell } from '../core/plain-text.js';
import { panelText } from '../steward/i18n.js';

export const ORDERS_STORAGE_KEY = 'agentink-orders:v1';
export const ORDERS_MIGRATED_KEY = 'agentink-orders-migrated:v1';
// Owner's AI agent/model choice for improvement cycles; '' means the server picks (cheapest ready).
export const ORDERS_AI_SETTINGS_KEY = 'agentink-orders-ai:v1';

const JSON_HEADERS = { 'Content-Type': 'application/json' };
const RUN_TIMEOUT_MS = 120_000;
const OTHER_MODEL = '__other__'; // picker entry that opens the free-text model field

function isPolish() {
  return document.documentElement?.lang === 'pl';
}

function safeStorageGet(storage, key) {
  try {
    return storage ? storage.getItem(key) : null;
  } catch {
    return null;
  }
}

function safeStorageSet(storage, key, val) {
  try {
    if (storage) storage.setItem(key, val);
  } catch {
    // Ignore storage quota / privacy-mode errors.
  }
}

function normalizeRubricItem(item) {
  if (typeof item === 'string') {
    const name = item.trim();
    return name ? { name, weight: 0 } : null;
  }
  if (!item || typeof item !== 'object') return null;
  const name = String(item.name ?? '').trim();
  if (!name) return null;
  const w = Number.parseInt(String(item.weight ?? 0), 10);
  const weight = Number.isFinite(w) ? Math.max(0, Math.min(100, w)) : 0;
  return { name, weight };
}

function normalizeGoldenTest(gt, idx) {
  if (!gt || typeof gt !== 'object') return null;
  const id = String(gt.id || `gt-${idx + 1}`).trim();
  const input = String(gt.input ?? '').trim();
  const expected = String(gt.expected ?? '').trim();
  if (!input && !expected) return null;
  const prod = String(gt.prod_status ?? gt.prodStatus ?? '').toUpperCase();
  const cand = String(gt.cand_status ?? gt.candStatus ?? '').toUpperCase();
  return {
    id,
    input,
    expected,
    prod_status: prod === 'PASS' || prod === 'FAIL' ? prod : '',
    cand_status: cand === 'PASS' || cand === 'FAIL' ? cand : '',
  };
}

function normalizeOrder(raw) {
  const version = String(raw?.version || 'v1');
  const scoreNum = Number(raw?.score);
  const score = Number.isFinite(scoreNum) ? Math.max(0, Math.min(100, Math.round(scoreNum))) : 80;
  const prompt = String(raw?.prompt ?? '');
  const passRate = String(raw?.pass_rate ?? raw?.passRate ?? '0/0');
  const pipe = raw?.pipeline && typeof raw.pipeline === 'object' ? raw.pipeline : {};
  const rawRubric = Array.isArray(raw?.rubric) ? raw.rubric : [];
  const rawHistory = Array.isArray(raw?.history) ? raw.history : [];
  const rawTests = Array.isArray(raw?.golden_tests)
    ? raw.golden_tests
    : Array.isArray(raw?.goldenTests)
      ? raw.goldenTests
      : [];
  const rawFb = Array.isArray(pipe.feedback_log)
    ? pipe.feedback_log
    : Array.isArray(pipe.feedbackLog)
      ? pipe.feedbackLog
      : [];

  const stageNum = Number(pipe.stage);
  const stage = Number.isFinite(stageNum) ? Math.max(1, Math.min(4, Math.round(stageNum))) : 1;
  const candScoreNum = Number(pipe.candidate_score ?? pipe.candidateScore);
  const candidateScore = Number.isFinite(candScoreNum)
    ? Math.max(0, Math.min(100, Math.round(candScoreNum)))
    : Math.min(99, score + 5);

  return {
    id: String(raw?.id || `ord-${Date.now().toString(36)}`),
    name: String(raw?.name || 'Untitled Order'),
    role: String(raw?.role || ''),
    tags: Array.isArray(raw?.tags) ? raw.tags.map((t) => String(t).trim()).filter(Boolean) : [],
    version,
    score,
    pass_rate: passRate,
    model: String(raw?.model || ''),
    prompt,
    rubric: rawRubric.map(normalizeRubricItem).filter(Boolean),
    history: rawHistory.map((h) => ({
      ver: String(h?.ver || ''),
      score: Number.isFinite(Number(h?.score)) ? Number(h.score) : 0,
      note: String(h?.note || ''),
      at: String(h?.at || ''),
    })),
    pipeline: {
      stage,
      candidate_ver: String(pipe.candidate_ver ?? pipe.candidateVer ?? 'v2-rc1'),
      candidate_score: candidateScore,
      candidate_pass_rate: String(pipe.candidate_pass_rate ?? pipe.candidatePassRate ?? passRate),
      rationale: String(pipe.rationale ?? ''),
      candidate_prompt: String(pipe.candidate_prompt ?? pipe.candidatePrompt ?? prompt),
      last_run_mode: String(pipe.last_run_mode ?? pipe.lastRunMode ?? ''),
      last_run_provider: String(pipe.last_run_provider ?? pipe.lastRunProvider ?? ''),
      last_run_model: String(pipe.last_run_model ?? pipe.lastRunModel ?? ''),
      last_run_at: String(pipe.last_run_at ?? pipe.lastRunAt ?? ''),
      fallback_reason: clean(pipe.fallback_reason ?? pipe.fallbackReason),
      feedback_log: rawFb
        .filter((f) => f && typeof f === 'object' && String(f.text ?? '').trim())
        .map((f) => ({ text: String(f.text), at: String(f.at ?? '') })),
    },
    golden_tests: rawTests.map(normalizeGoldenTest).filter(Boolean),
    created_at: String(raw?.created_at ?? ''),
    updated_at: String(raw?.updated_at ?? ''),
  };
}

export function extractTemplateVars(text) {
  const found = new Set();
  const re = /\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}/g;
  let m;
  while ((m = re.exec(String(text ?? ''))) !== null) {
    found.add(m[1]);
  }
  return [...found];
}

export function estimateTokens(text) {
  const words = String(text ?? '').trim();
  if (!words) return 0;
  return Math.max(1, Math.round(words.length / 4));
}

function lineDiff(oldText, newText) {
  const a = String(oldText ?? '').split('\n');
  const b = String(newText ?? '').split('\n');
  const aSet = new Set(a);
  const bSet = new Set(b);
  return {
    left: a.map((line) => ({ line, kind: bSet.has(line) ? 'same' : 'removed' })),
    right: b.map((line) => ({ line, kind: aSet.has(line) ? 'same' : 'added' })),
  };
}

function normalizeTab(tab) {
  if (tab === 'pipeline') return 'pipeline';
  if (tab === 'golden' || tab === 'tests') return 'golden';
  return 'library';
}

function hasPendingSignoff(ord) {
  return Boolean(ord?.pipeline && ord.pipeline.stage === 4);
}

function hasCandidateDiff(ord) {
  return Boolean(
    ord?.pipeline &&
      (ord.pipeline.stage >= 3 || (ord.pipeline.candidate_prompt && ord.pipeline.candidate_prompt !== ord.prompt)),
  );
}

function parseTagsInput(raw) {
  const seen = new Set();
  const out = [];
  for (const part of String(raw ?? '').split(',')) {
    const tag = part.trim().replace(/^#+/, '');
    if (!tag || seen.has(tag)) continue;
    seen.add(tag);
    out.push(tag);
  }
  return out;
}

function formatRunError(err, pl) {
  const status = err?.status;
  if (status === 409) {
    return pl
      ? 'Dla tego rozkazu trwa już cykl ulepszania. Poczekaj na jego zakończenie.'
      : 'An improvement cycle is already in progress for this order. Wait for it to finish.';
  }
  if (status === 429) {
    return pl
      ? 'Zbyt wiele równoległych cykli ulepszania. Poczekaj chwilę i spróbuj ponownie.'
      : 'Too many improvement cycles are running concurrently. Please wait a moment and retry.';
  }
  if (status === 504 || err?.name === 'TimeoutError' || err?.name === 'AbortError') {
    return pl
      ? 'Przekroczono limit czasu cyklu ulepszania (90s). Możesz spróbować ponownie.'
      : 'Improvement cycle timed out. You can retry when ready.';
  }
  if (status === 502 || status === 503) {
    const detail = err?.message || '';
    return pl
      ? `Błąd providera AI${detail ? `: ${detail}` : '.'}`
      : `AI provider error${detail ? `: ${detail}` : '.'}`;
  }
  return err?.message || (pl ? 'Nie udało się uruchomić cyklu ulepszania.' : 'Failed to run improvement cycle.');
}

export function createOrdersController(ctx = {}) {
  const {
    el,
    apiFetch,
    showBanner = () => {},
    copyText = () => {},
    getMissions,
    getPendingInbox,
    openMissionWithPrompt,
    askStewardAboutOrder,
    onOrdersChanged,
    storage = typeof globalThis.localStorage !== 'undefined' ? globalThis.localStorage : null,
    debounceMs = 600,
  } = ctx;

  let orders = [];
  let loaded = false;
  let loadPromise = null;
  let loadError = '';
  let migrationWarning = '';

  const promptSaves = new Map();
  const runningOrderIds = new Set();
  const decisionBusyOrderIds = new Set();
  const runErrors = new Map();
  let creatingOrder = false;

  const aiSettings = readAISettings();
  let aiProviders = [];
  let aiProvidersLoaded = false;
  let aiProvidersPromise = null;

  const ui = {
    selectedId: '',
    tab: 'library', // 'library' | 'pipeline' | 'golden'
    search: '',
    collapsed: false, // Desktop default-open; session-only in memory (never persisted to localStorage).
    rejectOpen: false,
    addingTest: false,
    editingMeta: false,
    metaDraft: null,
    metaSaving: false,
    metaError: '',
    modelSavingId: '',
    modelPickerOpen: false,
    detailStale: false,
    confirmDeleteOrderId: '',
    deletingOrderId: '',
    confirmDeleteTestId: '',
    mutatingTestsOrderId: '',
  };

  function getSaveEntry(id) {
    if (!promptSaves.has(id)) {
      promptSaves.set(id, {
        dirty: false,
        pendingPrompt: '',
        lastSavedPrompt: '',
        inFlight: null,
        needsFollowUp: false,
        timer: null,
        status: 'idle', // 'idle' | 'dirty' | 'saving' | 'saved' | 'error'
        errorMsg: '',
      });
    }
    return promptSaves.get(id);
  }

  function clearSaveTimer(entry) {
    if (entry?.timer) {
      clearTimeout(entry.timer);
      entry.timer = null;
    }
  }

  function isOrderDirty(id) {
    const entry = promptSaves.get(id);
    return Boolean(entry && (entry.dirty || entry.inFlight));
  }

  function isDirty() {
    for (const entry of promptSaves.values()) {
      if (entry.dirty || entry.inFlight) return true;
    }
    return false;
  }

  function currentOrder() {
    return orders.find((o) => o.id === ui.selectedId) || orders[0] || null;
  }

  function notifyOrdersChanged() {
    onOrdersChanged?.([...orders]);
  }

  function replaceOrderInMemory(normalized) {
    const idx = orders.findIndex((o) => o.id === normalized.id);
    if (idx >= 0) {
      orders[idx] = normalized;
    } else {
      orders.unshift(normalized);
    }
    notifyOrdersChanged();
  }

  function mergeOrdersFromBackend(rawList) {
    const next = (Array.isArray(rawList) ? rawList : []).map((raw) => {
      const norm = normalizeOrder(raw);
      const entry = promptSaves.get(norm.id);
      if (entry && (entry.dirty || entry.inFlight)) {
        norm.prompt = entry.pendingPrompt;
      }
      return norm;
    });
    orders = next;
    if (!orders.some((o) => o.id === ui.selectedId)) {
      ui.selectedId = orders[0]?.id || '';
    }
    notifyOrdersChanged();
  }

  function updateSaveStatusUI(id) {
    const statusEl = document.getElementById('order-prompt-save-status');
    if (!statusEl || statusEl.dataset.orderId !== id) return;
    const pl = isPolish();
    const entry = promptSaves.get(id);
    const st = entry?.status || 'idle';
    statusEl.className = 'order-save-status';
    if (st === 'dirty') {
      statusEl.classList.add('is-dirty');
      statusEl.replaceChildren(el('span', { class: 'mono-meta' }, pl ? 'Niezapisane…' : 'Unsaved…'));
    } else if (st === 'saving') {
      statusEl.classList.add('is-saving');
      statusEl.replaceChildren(el('span', { class: 'mono-meta' }, pl ? 'Zapisywanie…' : 'Saving…'));
    } else if (st === 'saved') {
      statusEl.classList.add('is-saved');
      statusEl.replaceChildren(el('span', { class: 'mono-meta' }, pl ? 'Zapisano' : 'Saved'));
    } else if (st === 'error') {
      statusEl.classList.add('is-error');
      statusEl.replaceChildren(
        el('span', { class: 'mono-meta' }, pl ? 'Błąd zapisu' : 'Save failed'),
        el(
          'button',
          {
            type: 'button',
            id: 'order-prompt-retry-btn',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              void flushPromptSave(id).catch(() => {});
            },
          },
          pl ? 'Ponów' : 'Retry',
        ),
      );
    } else {
      statusEl.replaceChildren();
    }
  }

  async function drainPromptSave(id) {
    const entry = getSaveEntry(id);
    while (entry.dirty) {
      const promptToSave = entry.pendingPrompt;
      entry.dirty = false;
      entry.needsFollowUp = false;
      entry.status = 'saving';
      entry.errorMsg = '';
      updateSaveStatusUI(id);
      try {
        const res = await apiFetch(`/v1/orders/${encodeURIComponent(id)}`, {
          method: 'PUT',
          headers: JSON_HEADERS,
          body: JSON.stringify({ prompt: promptToSave }),
        });
        entry.lastSavedPrompt = promptToSave;
        if (res?.order) {
          const normalized = normalizeOrder(res.order);
          if (entry.dirty || entry.needsFollowUp) {
            normalized.prompt = entry.pendingPrompt;
          }
          replaceOrderInMemory(normalized);
        }
        if (!entry.dirty && !entry.needsFollowUp) {
          entry.status = 'saved';
          updateSaveStatusUI(id);
          syncHeaderChrome();
        }
      } catch (err) {
        entry.dirty = true;
        entry.status = 'error';
        entry.errorMsg = err?.message || 'Save failed';
        updateSaveStatusUI(id);
        throw err;
      }
    }
  }

  async function flushPromptSave(id) {
    if (!id || typeof apiFetch !== 'function') return;
    const entry = promptSaves.get(id);
    if (!entry) return;
    clearSaveTimer(entry);
    if (entry.inFlight) {
      if (entry.dirty) entry.needsFollowUp = true;
      await entry.inFlight;
      if (entry.dirty) {
        return flushPromptSave(id);
      }
      return;
    }
    if (!entry.dirty) return;
    const p = drainPromptSave(id).finally(() => {
      if (entry.inFlight === p) entry.inFlight = null;
    });
    entry.inFlight = p;
    await p;
  }

  async function flushPendingSave() {
    const ids = [...promptSaves.keys()];
    for (const id of ids) {
      const entry = promptSaves.get(id);
      if (entry && (entry.dirty || entry.inFlight || entry.timer)) {
        await flushPromptSave(id);
      }
    }
  }

  function schedulePromptSave(ord, nextPrompt) {
    ord.prompt = nextPrompt;
    const entry = getSaveEntry(ord.id);
    entry.pendingPrompt = nextPrompt;
    entry.dirty = true;
    entry.errorMsg = '';
    if (entry.inFlight) {
      entry.needsFollowUp = true;
      entry.status = 'saving';
      updateSaveStatusUI(ord.id);
      return;
    }
    entry.status = 'dirty';
    updateSaveStatusUI(ord.id);
    clearSaveTimer(entry);
    entry.timer = setTimeout(() => {
      entry.timer = null;
      void flushPromptSave(ord.id).catch(() => {});
    }, debounceMs);
  }

  async function performLoad() {
    const pl = isPolish();
    if (typeof apiFetch !== 'function') {
      loadError = pl ? 'Brak klienta API dla /v1/orders.' : 'API client is not configured for /v1/orders.';
      render();
      return orders;
    }

    let listRes;
    try {
      listRes = await apiFetch('/v1/orders');
    } catch (err) {
      loadError =
        err?.message ||
        (pl
          ? 'Nie udało się połączyć z /v1/orders. Bieżący stan został zachowany.'
          : 'Unable to reach /v1/orders. Existing in-memory state was preserved.');
      render();
      return orders;
    }

    let backendOrders = Array.isArray(listRes?.orders) ? listRes.orders : [];
    let initialized = Boolean(listRes?.initialized);
    loadError = '';

    const migrated = Boolean(safeStorageGet(storage, ORDERS_MIGRATED_KEY));

    const runImport = async (payload, markAfterSuccess = true) => {
      const imp = await apiFetch('/v1/orders/import', {
        method: 'POST',
        headers: JSON_HEADERS,
        body: JSON.stringify(payload),
      });
      backendOrders = Array.isArray(imp?.orders) ? imp.orders : backendOrders;
      initialized = Boolean(imp?.initialized ?? true);
      if (markAfterSuccess) {
        safeStorageSet(storage, ORDERS_MIGRATED_KEY, '1');
      }
      const skippedList = Array.isArray(imp?.skipped) ? imp.skipped : [];
      const malformed = skippedList.filter((s) => s?.reason !== 'already exists');
      if (malformed.length > 0) {
        migrationWarning = pl
          ? `Migracja localStorage zakończona z ostrzeżeniem: pominięto ${malformed.length} nieprawidłowy(ch) wpis(ów).`
          : `Migrated localStorage orders with warning: skipped ${malformed.length} malformed entr${malformed.length === 1 ? 'y' : 'ies'}.`;
        showBanner(migrationWarning, 'warning');
      }
    };

    try {
      if (!migrated) {
        const rawLocal = safeStorageGet(storage, ORDERS_STORAGE_KEY);
        if (rawLocal !== null && rawLocal !== '') {
          let parsed;
          let parseFailed = false;
          try {
            parsed = JSON.parse(rawLocal);
          } catch {
            parseFailed = true;
          }

          if (!parseFailed && Array.isArray(parsed)) {
            if (parsed.length > 0) {
              // Non-empty legacy array: import without overwriting existing backend records.
              await runImport({ orders: parsed, seed_defaults: false }, true);
            } else if (!initialized && backendOrders.length === 0) {
              await runImport({ orders: [], seed_defaults: true }, true);
            } else {
              safeStorageSet(storage, ORDERS_MIGRATED_KEY, '1');
            }
          } else {
            // Case D: corrupt or non-array localStorage JSON — warn non-destructively.
            migrationWarning = pl
              ? 'Wykryto uszkodzone dane w localStorage (agentink-orders:v1). Pominięto je bez utraty danych z backendu.'
              : 'Detected corrupt localStorage data (agentink-orders:v1). Ignored safely without altering backend orders.';
            showBanner(migrationWarning, 'warning');
            if (!initialized && backendOrders.length === 0) {
              await runImport({ orders: [], seed_defaults: true }, true);
            } else {
              safeStorageSet(storage, ORDERS_MIGRATED_KEY, '1');
            }
          }
        } else if (!initialized && backendOrders.length === 0) {
          // Case B: fresh uninitialized backend & no legacy localStorage -> seed starter defaults once.
          await runImport({ orders: [], seed_defaults: true }, true);
        } else {
          // Case C: backend already initialized -> mark migrated without resurrecting deletions.
          safeStorageSet(storage, ORDERS_MIGRATED_KEY, '1');
        }
      } else if (!initialized && backendOrders.length === 0) {
        // Store on disk is fresh/uninitialized even though browser had an old marker: seed defaults once.
        await runImport({ orders: [], seed_defaults: true }, false);
      }
    } catch (err) {
      // Do NOT set ORDERS_MIGRATED_KEY on import failure so retry works cleanly.
      loadError =
        err?.message ||
        (pl
          ? 'Nie udało się zaimportować rozkazów do backendu. Spróbuj ponownie.'
          : 'Failed to import orders to backend. Retry to try again.');
      if (backendOrders.length > 0) {
        mergeOrdersFromBackend(backendOrders);
      }
      render();
      return orders;
    }

    mergeOrdersFromBackend(backendOrders);
    loaded = true;
    render({ preserveDirtyEditor: true });
    return orders;
  }

  function readAISettings() {
    try {
      const parsed = JSON.parse(storage?.getItem(ORDERS_AI_SETTINGS_KEY) || '{}');
      return { provider_id: String(parsed?.provider_id || ''), model: String(parsed?.model || '') };
    } catch {
      return { provider_id: '', model: '' };
    }
  }

  function writeAISettings() {
    try {
      storage?.setItem(ORDERS_AI_SETTINGS_KEY, JSON.stringify(aiSettings));
    } catch {
      // Storage full or blocked: the choice stays for this session only.
    }
  }

  function loadAIProviders() {
    if (aiProvidersLoaded || aiProvidersPromise || typeof apiFetch !== 'function') return aiProvidersPromise;
    if (!document.getElementById('orders-ai-settings')) return null;
    aiProvidersPromise = (async () => {
      try {
        const cfg = await apiFetch('/v1/steward/config');
        aiProviders = (cfg?.providers || []).filter((p) => p?.enabled && p?.id);
        aiProvidersLoaded = true;
        if (aiSettings.provider_id && !aiProviders.some((p) => p.id === aiSettings.provider_id)) {
          aiSettings.provider_id = '';
          aiSettings.model = '';
          writeAISettings();
        }
      } catch {
        // Optional: the server still picks the cheapest ready agent; retry on the next load().
      } finally {
        aiProvidersPromise = null;
      }
      render({ preserveDirtyEditor: true });
    })();
    return aiProvidersPromise;
  }

  function aiRunOverrides() {
    const out = {};
    if (aiSettings.provider_id) out.provider_id = aiSettings.provider_id;
    if (aiSettings.provider_id && aiSettings.model) out.model = aiSettings.model;
    return out;
  }

  function renderAISettings({ force = false } = {}) {
    const host = document.getElementById('orders-ai-settings');
    if (!host) return;
    // Do not rebuild a select the owner has open (SSE-driven re-renders would close it).
    const activeId = document.activeElement?.id;
    if (!force && (activeId === 'orders-ai-provider' || activeId === 'orders-ai-model')) return;
    const pl = isPolish();
    const running = runningOrderIds.size > 0;

    const providerSel = el(
      'select',
      {
        id: 'orders-ai-provider',
        class: 'select-compact',
        'aria-label': pl ? 'Agent AI cyklu ulepszania' : 'AI agent for improvement cycles',
        disabled: running,
      },
      el('option', { value: '' }, pl ? 'Najtańszy dostępny' : 'Cheapest available'),
      ...aiProviders.map((p) =>
        el('option', { value: p.id }, `${p.label || p.id}${p.available ? '' : pl ? ' (niedostępny)' : ' (unavailable)'}`),
      ),
    );
    providerSel.value = aiSettings.provider_id;
    providerSel.addEventListener('change', () => {
      aiSettings.provider_id = providerSel.value;
      aiSettings.model = '';
      writeAISettings();
      renderAISettings({ force: true });
    });

    const prov = aiProviders.find((p) => p.id === aiSettings.provider_id);
    const models = [...new Set([prov?.model, ...(prov?.models || []), aiSettings.model].map((m) => String(m || '').trim()).filter(Boolean))];
    const modelSel = el(
      'select',
      {
        id: 'orders-ai-model',
        class: 'select-compact',
        'aria-label': pl ? 'Model AI' : 'AI model',
        disabled: running || !prov,
        title: prov ? '' : pl ? 'Wybierz agenta, aby wybrać model' : 'Pick an agent to choose its model',
      },
      el('option', { value: '' }, pl ? 'Model domyślny' : 'Default model'),
      ...models.map((m) => el('option', { value: m }, m)),
    );
    modelSel.value = prov ? aiSettings.model : '';
    modelSel.addEventListener('change', () => {
      aiSettings.model = modelSel.value;
      writeAISettings();
    });

    host.replaceChildren(el('span', { class: 'field-label orders-ai-label' }, 'AI'), providerSel, modelSel);
    host.hidden = false;
  }

  function load() {
    void loadAIProviders();
    if (loadPromise) return loadPromise;
    loadPromise = performLoad().finally(() => {
      loadPromise = null;
    });
    return loadPromise;
  }

  function syncCollapsed() {
    const ws = document.getElementById('orders-workspace');
    const btn = document.getElementById('orders-panel-toggle');
    const pl = isPolish();
    if (ws) ws.classList.toggle('is-runs-collapsed', ui.collapsed);
    if (btn) {
      btn.setAttribute('aria-expanded', String(!ui.collapsed));
      btn.textContent = ui.collapsed ? '›' : '‹';
      btn.title = ui.collapsed
        ? (pl ? 'Rozwiń panel kolekcji' : 'Expand Collection panel')
        : (pl ? 'Zwiń panel kolekcji' : 'Collapse Collection panel');
    }
  }

  function syncHeaderChrome() {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const candCount = orders.filter(hasPendingSignoff).length;
    const totalGolden = orders.reduce((acc, o) => acc + (o.golden_tests?.length ?? 0), 0);

    const navBadge = document.getElementById('nav-orders-count');
    if (navBadge) {
      navBadge.textContent = String(candCount);
      navBadge.hidden = candCount === 0;
    }

    const libCnt = document.getElementById('orders-cnt-lib');
    if (libCnt) libCnt.textContent = String(orders.length);

    const candPill = document.getElementById('orders-cnt-cand');
    if (candPill) {
      candPill.hidden = false;
      if (candCount > 0) {
        candPill.textContent = pl
          ? `${candCount} ${candCount === 1 ? 'kandydat' : 'kandydatów'}`
          : `${candCount} candidate${candCount === 1 ? '' : 's'}`;
        candPill.className = 'pill pill-danger area-tab-pill';
      } else {
        candPill.textContent = pl ? 'brak' : 'none';
        candPill.className = 'pill pill-ok area-tab-pill';
      }
    }

    const goldenCnt = document.getElementById('orders-cnt-golden');
    if (goldenCnt) goldenCnt.textContent = String(totalGolden);

    for (const tabBtn of document.querySelectorAll('#orders-area-views [data-orders-tab]')) {
      const active = normalizeTab(tabBtn.dataset.ordersTab) === ui.tab;
      tabBtn.classList.toggle('is-active', active);
      tabBtn.setAttribute('aria-pressed', String(active));
    }

    const primaryBtn = document.getElementById('orders-new-btn');
    if (primaryBtn) {
      const ord = currentOrder();
      if (ui.tab === 'pipeline') {
        const isRunning = Boolean(ord && runningOrderIds.has(ord.id));
        primaryBtn.textContent = isRunning
          ? (pl ? 'Trwa cykl…' : 'Running cycle…')
          : t.runOptCycle;
        primaryBtn.disabled = !ord || isRunning;
      } else {
        primaryBtn.textContent = creatingOrder ? (pl ? 'Tworzenie…' : 'Creating…') : t.newOrder;
        primaryBtn.disabled = creatingOrder;
      }
    }
  }

  async function runImprovementCycle(ord) {
    if (!ord || runningOrderIds.has(ord.id) || typeof apiFetch !== 'function') return;
    const pl = isPolish();

    try {
      await flushPromptSave(ord.id);
    } catch (err) {
      const msg = pl
        ? `Nie udało się zapisać zmian promptu przed cyklem: ${err?.message || ''}`
        : `Could not save pending prompt edits before running cycle: ${err?.message || ''}`;
      runErrors.set(ord.id, msg);
      showBanner(msg, 'error');
      render();
      return;
    }

    runningOrderIds.add(ord.id);
    runErrors.delete(ord.id);
    render();

    try {
      const res = await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}/run`, {
        method: 'POST',
        headers: JSON_HEADERS,
        body: JSON.stringify({ mode: 'auto', ...aiRunOverrides() }),
        timeoutMs: RUN_TIMEOUT_MS,
      });

      if (res?.order) {
        const updated = normalizeOrder(res.order);
        if (isOrderDirty(ord.id)) {
          const entry = promptSaves.get(ord.id);
          if (entry) updated.prompt = entry.pendingPrompt;
        }
        replaceOrderInMemory(updated);
        const mode = res?.run?.mode || updated.pipeline.last_run_mode;
        if (mode === 'ai') {
          const prov = [res?.run?.provider_id || updated.pipeline.last_run_provider, res?.run?.model || updated.pipeline.last_run_model]
            .filter(Boolean)
            .join('/');
          showBanner(
            pl
              ? `Zakończono cykl AI (${prov || 'Steward'}) dla „${updated.name}” — gotowe do akceptacji.`
              : `Completed AI improvement cycle (${prov || 'Steward'}) for "${updated.name}" — ready for Sign-off.`,
          );
        } else {
          const reason = clean(res?.run?.fallback_reason) || updated.pipeline.fallback_reason;
          showBanner(
            pl
              ? `Zakończono cykl heurystyki offline dla „${updated.name}”${reason ? ` (${reason})` : ''} — gotowe do akceptacji.`
              : `Completed offline heuristic cycle for "${updated.name}"${reason ? ` (${reason})` : ''} — ready for Sign-off.`,
          );
        }
      }
    } catch (err) {
      const msg = formatRunError(err, pl);
      runErrors.set(ord.id, msg);
      showBanner(msg, 'error');
    } finally {
      runningOrderIds.delete(ord.id);
      render({ preserveDirtyEditor: true });
    }
  }

  async function submitDecision(ord, action, feedback = '') {
    if (!ord || runningOrderIds.has(ord.id) || decisionBusyOrderIds.has(ord.id) || typeof apiFetch !== 'function') return;
    const pl = isPolish();
    decisionBusyOrderIds.add(ord.id);
    runErrors.delete(ord.id);
    render();

    try {
      const payload = action === 'reject' ? { action: 'reject', feedback } : { action: 'promote' };
      const res = await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}/decision`, {
        method: 'POST',
        headers: JSON_HEADERS,
        body: JSON.stringify(payload),
      });
      if (res?.order) {
        const updated = normalizeOrder(res.order);
        if (action === 'promote') {
          const entry = promptSaves.get(ord.id);
          if (entry) {
            clearSaveTimer(entry);
            entry.dirty = false;
            entry.pendingPrompt = updated.prompt;
            entry.lastSavedPrompt = updated.prompt;
            entry.status = 'idle';
          }
        } else if (isOrderDirty(ord.id)) {
          const entry = promptSaves.get(ord.id);
          if (entry) updated.prompt = entry.pendingPrompt;
        }
        replaceOrderInMemory(updated);
        ui.rejectOpen = false;
        showBanner(
          action === 'promote'
            ? (pl
                ? `Awansowano „${updated.name}” do Produkcji (${updated.version}, ${updated.score}%).`
                : `Promoted "${updated.name}" to Production (${updated.version}, ${updated.score}%).`)
            : (pl
                ? 'Odrzucono kandydata i zapisano uwagę dla kolejnego cyklu.'
                : 'Rejected candidate and logged feedback for the next optimization cycle.'),
        );
      }
    } catch (err) {
      const msg =
        err?.status === 409
          ? (pl
              ? `Nie można zapisać decyzji (konflikt): ${err.message}`
              : `Cannot apply decision (conflict): ${err.message}`)
          : (err?.message || (pl ? 'Nie udało się zapisać decyzji.' : 'Failed to apply decision.'));
      runErrors.set(ord.id, msg);
      showBanner(msg, 'error');
    } finally {
      decisionBusyOrderIds.delete(ord.id);
      render({ preserveDirtyEditor: action !== 'promote' });
    }
  }

  async function saveNewVersion(ord) {
    if (!ord || typeof apiFetch !== 'function') return;
    const pl = isPolish();
    const entry = getSaveEntry(ord.id);
    clearSaveTimer(entry);
    if (entry.inFlight) {
      try {
        await entry.inFlight;
      } catch {
        // Proceed with full save below.
      }
    }
    const num = Number.parseInt(String(ord.version || 'v1').replace(/\D/g, ''), 10) || 1;
    const nextVersion = `v${num + 1}`;
    const nextHistory = [
      {
        ver: nextVersion,
        score: ord.score,
        note: pl ? 'Zapisano ręczną edycję' : 'Manual edit saved',
        at: new Date().toISOString(),
      },
      ...(ord.history ?? []),
    ];

    try {
      const res = await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}`, {
        method: 'PUT',
        headers: JSON_HEADERS,
        body: JSON.stringify({
          prompt: ord.prompt,
          version: nextVersion,
          history: nextHistory,
        }),
      });
      if (res?.order) {
        const updated = normalizeOrder(res.order);
        entry.dirty = false;
        entry.pendingPrompt = updated.prompt;
        entry.lastSavedPrompt = updated.prompt;
        entry.status = 'saved';
        replaceOrderInMemory(updated);
        showBanner(pl ? `Zapisano ${updated.name} jako ${updated.version}.` : `Saved ${updated.name} as ${updated.version}.`);
      }
      render();
    } catch (err) {
      showBanner(err?.message || (pl ? 'Nie udało się zapisać wersji.' : 'Failed to save version.'), 'error');
    }
  }

  async function saveOrderMetadata(ord, formState) {
    if (!ord || ui.metaSaving || typeof apiFetch !== 'function') return;
    const pl = isPolish();
    const name = String(formState.name ?? '').trim();
    if (!name) {
      ui.metaError = pl ? 'Nazwa rozkazu jest wymagana.' : 'Order name is required.';
      render();
      return;
    }
    const role = String(formState.role ?? '').trim();
    const model = String(formState.model ?? '').trim();
    const tags = parseTagsInput(formState.tagsText);
    const rubric = (formState.rubric ?? [])
      .map((r) => {
        const rn = String(r.name ?? '').trim();
        if (!rn) return null;
        const w = Number.parseInt(String(r.weight ?? 0), 10);
        return { name: rn, weight: Number.isFinite(w) ? Math.max(0, Math.min(100, w)) : 0 };
      })
      .filter(Boolean);

    ui.metaSaving = true;
    ui.metaError = '';
    render();

    try {
      const res = await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}`, {
        method: 'PUT',
        headers: JSON_HEADERS,
        body: JSON.stringify({ name, role, model, tags, rubric }),
      });
      if (res?.order) {
        const updated = normalizeOrder(res.order);
        if (isOrderDirty(ord.id)) {
          updated.prompt = getSaveEntry(ord.id).pendingPrompt;
        }
        replaceOrderInMemory(updated);
      }
      ui.editingMeta = false;
      ui.metaDraft = null;
      showBanner(pl ? `Zapisano szczegóły rozkazu „${name}”.` : `Saved details for "${name}".`);
    } catch (err) {
      ui.metaError = err?.message || (pl ? 'Nie udało się zapisać szczegółów.' : 'Failed to save order details.');
      showBanner(ui.metaError, 'error');
    } finally {
      ui.metaSaving = false;
      render();
    }
  }

  /* An unsaved prompt keeps the detail view (and this select) in place, so sync it by hand. */
  function syncModelPicker(orderId) {
    const select = document.getElementById('order-model-select');
    if (!select || select.dataset.orderId !== orderId) return;
    select.disabled = ui.modelSavingId === orderId;
    select.value = orders.find((o) => o.id === orderId)?.model ?? '';
  }

  async function saveOrderModel(orderId, model) {
    const ord = orders.find((o) => o.id === orderId);
    if (!ord || model === ord.model || ui.modelSavingId || typeof apiFetch !== 'function') return;
    const pl = isPolish();
    ui.modelSavingId = ord.id;
    const picker = document.getElementById('order-model-select');
    if (picker) picker.disabled = true;
    try {
      const res = await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}`, {
        method: 'PUT',
        headers: JSON_HEADERS,
        body: JSON.stringify({ model }),
      });
      if (res?.order) {
        const updated = normalizeOrder(res.order);
        if (isOrderDirty(ord.id)) updated.prompt = getSaveEntry(ord.id).pendingPrompt;
        replaceOrderInMemory(updated);
      }
      // An open details form must not write the old model back.
      if (ui.metaDraft?.orderId === ord.id) ui.metaDraft.model = model;
      showBanner(
        model
          ? pl ? `Model rozkazu „${ord.name}”: ${model}.` : `Model for "${ord.name}" set to ${model}.`
          : pl ? `Usunięto model rozkazu „${ord.name}”.` : `Model cleared for "${ord.name}".`,
      );
    } catch (err) {
      showBanner(err?.message || (pl ? 'Nie udało się zmienić modelu.' : 'Could not change the model.'), 'error');
    } finally {
      ui.modelSavingId = '';
      render({ preserveDirtyEditor: true });
      syncModelPicker(orderId);
      if (ui.selectedId === orderId) document.getElementById('order-model-select')?.focus?.({ preventScroll: true });
    }
  }

  /* The model chip in the order header is a native select: click it to change the model. */
  function renderModelPicker(ord) {
    const pl = isPolish();
    const groups = aiProviders
      .map((p) => ({
        label: p.label || p.id,
        models: [...new Set([p.model, ...(p.models || [])].map((m) => String(m || '').trim()).filter(Boolean))],
      }))
      .filter((g) => g.models.length);
    const listed = groups.some((g) => g.models.includes(ord.model));
    const select = el(
      'select',
      {
        id: 'order-model-select',
        class: 'chip-outline order-model-select',
        'data-order-id': ord.id,
        'aria-label': pl ? 'Model rozkazu' : 'Order model',
        title: pl ? 'Zmień model rozkazu' : 'Change the order model',
        disabled: ui.modelSavingId === ord.id,
      },
      el('option', { value: '' }, pl ? 'Bez modelu' : 'No model'),
      ord.model && !listed ? el('option', { value: ord.model }, ord.model) : null,
      ...groups.map((g) => el('optgroup', { label: g.label }, ...g.models.map((m) => el('option', { value: m }, m)))),
      el('option', { value: OTHER_MODEL }, pl ? 'Inny model…' : 'Other model…'),
    );
    select.value = ord.model;
    // A background refresh must not rebuild the select while its list is open.
    const markOpen = () => {
      ui.modelPickerOpen = true;
    };
    select.addEventListener('pointerdown', markOpen);
    select.addEventListener('keydown', markOpen);
    select.addEventListener('blur', () => {
      ui.modelPickerOpen = false;
      if (!ui.detailStale) return;
      // Wait out the click that caused the blur, or its target is replaced before it lands.
      setTimeout(() => {
        if (ui.detailStale) render({ preserveDirtyEditor: true });
      }, 300);
    });
    select.addEventListener('change', () => {
      ui.modelPickerOpen = false;
      if (select.value !== OTHER_MODEL) {
        void saveOrderModel(ord.id, select.value);
        return;
      }
      if (isOrderDirty(ord.id)) void flushPromptSave(ord.id).catch(() => {});
      ui.tab = 'library';
      ui.editingMeta = true;
      render();
      document.getElementById('order-meta-model')?.focus?.();
    });
    return select;
  }

  async function deleteOrder(ord) {
    if (!ord || runningOrderIds.has(ord.id) || ui.deletingOrderId || typeof apiFetch !== 'function') return;
    const pl = isPolish();
    const entry = promptSaves.get(ord.id);
    if (entry) clearSaveTimer(entry);

    ui.deletingOrderId = ord.id;
    render();

    try {
      await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}`, {
        method: 'DELETE',
        headers: JSON_HEADERS,
      });
      promptSaves.delete(ord.id);
      runErrors.delete(ord.id);
      orders = orders.filter((o) => o.id !== ord.id);
      notifyOrdersChanged();
      ui.selectedId = orders[0]?.id || '';
      ui.confirmDeleteOrderId = '';
      ui.editingMeta = false;
      ui.metaDraft = null;
      ui.rejectOpen = false;
      ui.addingTest = false;
      showBanner(pl ? `Usunięto rozkaz „${ord.name}”.` : `Deleted order "${ord.name}".`);
    } catch (err) {
      ui.confirmDeleteOrderId = '';
      const msg =
        err?.status === 409
          ? (pl
              ? 'Nie można usunąć rozkazu podczas aktywnego cyklu ulepszania.'
              : 'Cannot delete order while an improvement cycle is active.')
          : (err?.message || (pl ? 'Nie udało się usunąć rozkazu.' : 'Failed to delete order.'));
      showBanner(msg, 'error');
    } finally {
      ui.deletingOrderId = '';
      render();
    }
  }

  async function updateGoldenTests(ord, nextTests, successMsg) {
    if (!ord || ui.mutatingTestsOrderId || typeof apiFetch !== 'function') return false;
    const pl = isPolish();
    ui.mutatingTestsOrderId = ord.id;
    render();
    try {
      const res = await apiFetch(`/v1/orders/${encodeURIComponent(ord.id)}`, {
        method: 'PUT',
        headers: JSON_HEADERS,
        body: JSON.stringify({ golden_tests: nextTests }),
      });
      if (res?.order) {
        const updated = normalizeOrder(res.order);
        if (isOrderDirty(ord.id)) {
          updated.prompt = getSaveEntry(ord.id).pendingPrompt;
        }
        replaceOrderInMemory(updated);
      }
      ui.confirmDeleteTestId = '';
      if (successMsg) showBanner(successMsg);
      return true;
    } catch (err) {
      showBanner(
        err?.message || (pl ? 'Nie udało się zaktualizować złotych testów.' : 'Failed to update golden tests.'),
        'error',
      );
      return false;
    } finally {
      ui.mutatingTestsOrderId = '';
      render();
    }
  }

  async function createNewOrder() {
    if (creatingOrder || typeof apiFetch !== 'function') return;
    const pl = isPolish();
    const prev = currentOrder();
    if (prev && isOrderDirty(prev.id)) {
      void flushPromptSave(prev.id).catch(() => {});
    }

    const n = orders.length + 1;
    const title = pl ? `Nowy rozkaz #${n}` : `Custom Order #${n}`;
    creatingOrder = true;
    syncHeaderChrome();

    try {
      const res = await apiFetch('/v1/orders', {
        method: 'POST',
        headers: JSON_HEADERS,
        body: JSON.stringify({
          name: title,
          role: 'Custom',
          model: 'claude-sonnet-4',
          tags: ['custom'],
          prompt: pl
            ? `Jesteś specjalistą AgentInk dla {{project}}.\nCel: ${title}\nPodaj zwięzły, zweryfikowany wynik ze ścieżkami plików dla {{spec_id}}.`
            : `You are an AgentInk specialist for {{project}}.\nGoal: ${title}\nProvide concise, verified output with file citations for {{spec_id}}.`,
          rubric: [
            {
              name: pl
                ? 'Przestrzega konwencji projektu i weryfikuje wszystkie zmiany'
                : 'Follows project conventions and verifies all changes',
              weight: 100,
            },
          ],
          golden_tests: [],
        }),
      });
      if (res?.order) {
        const fresh = normalizeOrder(res.order);
        orders.unshift(fresh);
        notifyOrdersChanged();
        ui.selectedId = fresh.id;
        ui.tab = 'library';
        ui.rejectOpen = false;
        ui.addingTest = false;
        ui.editingMeta = false;
        ui.metaDraft = null;
        ui.confirmDeleteOrderId = '';
        ui.confirmDeleteTestId = '';
        showBanner(pl ? `Utworzono rozkaz „${fresh.name}”.` : `Created prompt order "${fresh.name}".`);
        render();
        document.getElementById('order-prompt-editor')?.focus();
      }
    } catch (err) {
      showBanner(err?.message || (pl ? 'Nie udało się utworzyć rozkazu.' : 'Failed to create order.'), 'error');
    } finally {
      creatingOrder = false;
      syncHeaderChrome();
    }
  }

  function openMetaEditor(ord) {
    ui.editingMeta = true;
    ui.metaError = '';
    ui.metaDraft = {
      orderId: ord.id,
      name: ord.name,
      role: ord.role,
      model: ord.model,
      tagsText: (ord.tags ?? []).join(', '),
      rubric: (ord.rubric ?? []).map((r) => ({ name: r.name, weight: r.weight ?? 0 })),
    };
    render();
  }

  function renderTopAlerts() {
    const pl = isPolish();
    const alerts = [];

    if (loadError) {
      alerts.push(
        el(
          'div',
          { id: 'orders-error-banner', class: 'shad-alert shad-alert-destructive orders-status-alert', role: 'alert' },
          el('div', { class: 'shad-alert-title' }, pl ? 'Brak połączenia z /v1/orders' : 'Could not reach /v1/orders'),
          el('div', { class: 'shad-alert-desc' }, loadError),
          el(
            'div',
            { class: 'shad-alert-actions' },
            el(
              'button',
              {
                type: 'button',
                id: 'orders-retry-btn',
                class: 'btn btn-primary btn-xs',
                onClick: () => {
                  void load();
                },
              },
              pl ? 'Ponów' : 'Retry',
            ),
          ),
        ),
      );
    }

    if (migrationWarning) {
      alerts.push(
        el(
          'div',
          { id: 'orders-migration-banner', class: 'shad-alert shad-alert-warning orders-status-alert', role: 'status' },
          el('div', { class: 'shad-alert-title' }, pl ? 'Ostrzeżenie migracji' : 'Migration Notice'),
          el('div', { class: 'shad-alert-desc' }, migrationWarning),
          el(
            'div',
            { class: 'shad-alert-actions' },
            el(
              'button',
              {
                type: 'button',
                id: 'orders-migration-dismiss-btn',
                class: 'btn btn-quiet btn-xs',
                onClick: () => {
                  migrationWarning = '';
                  render();
                },
              },
              pl ? 'Zamknij' : 'Dismiss',
            ),
          ),
        ),
      );
    }

    return alerts;
  }

  function renderRunModePill(pipe, pl) {
    if (pipe.last_run_mode === 'ai') {
      const target = [pipe.last_run_provider, pipe.last_run_model].filter(Boolean).join('/') || 'Steward';
      return el(
        'span',
        { class: 'pill pill-agent', 'data-run-mode': 'ai' },
        `AI: ${target} · ${pipe.candidate_ver}`,
      );
    }
    if (pipe.last_run_mode === 'heuristic') {
      return el(
        'span',
        {
          class: 'pill pill-warn',
          'data-run-mode': 'heuristic',
          title: pipe.fallback_reason || (pl ? 'Tryb heurystyki offline' : 'Offline heuristic mode'),
        },
        `${pl ? 'Heurystyka offline' : 'Offline heuristic'} · ${pipe.candidate_ver}`,
      );
    }
    return el('span', { class: 'pill pill-muted', 'data-run-mode': 'none' }, pipe.candidate_ver);
  }

  function renderList() {
    const listEl = document.getElementById('orders-list');
    const metaEl = document.getElementById('orders-list-meta');
    if (!listEl) return;

    const pl = isPolish();
    const q = ui.search.trim().toLowerCase();
    const filtered = orders.filter((o) => {
      if (!q) return true;
      const hay = [o.name, o.role, o.model, ...(o.tags ?? []), o.prompt].join(' ').toLowerCase();
      return hay.includes(q);
    });

    if (metaEl) metaEl.textContent = `${filtered.length} / ${orders.length}`;

    if (filtered.length && !filtered.some((o) => o.id === ui.selectedId)) {
      ui.selectedId = filtered[0].id;
    }

    if (!filtered.length) {
      listEl.replaceChildren(
        el(
          'p',
          { class: 'mono-meta missions-feed-empty' },
          orders.length === 0
            ? (pl ? 'Brak zapisanych rozkazów.' : 'No orders saved yet.')
            : (pl ? 'Brak rozkazów pasujących do filtra.' : 'No orders match filter.'),
        ),
      );
      return;
    }

    listEl.replaceChildren(
      ...filtered.map((ord) => {
        const active = ord.id === ui.selectedId;
        const pendingSignoff = hasPendingSignoff(ord);
        const displayScore = pendingSignoff ? ord.pipeline.candidate_score : ord.score;
        return el(
          'button',
          {
            type: 'button',
            role: 'listitem',
            class: `order-list-item${active ? ' is-selected' : ''}`,
            'data-order-id': ord.id,
            'aria-current': active ? 'true' : undefined,
            onClick: () => {
              const prevId = ui.selectedId;
              if (prevId && prevId !== ord.id && isOrderDirty(prevId)) {
                void flushPromptSave(prevId).catch(() => {});
              }
              ui.selectedId = ord.id;
              ui.rejectOpen = false;
              ui.addingTest = false;
              ui.editingMeta = false;
              ui.metaDraft = null;
              ui.confirmDeleteOrderId = '';
              ui.confirmDeleteTestId = '';
              render();
            },
          },
          el(
            'div',
            { class: 'order-item-top' },
            pendingSignoff
              ? el('span', { class: 'pill pill-danger' }, `♦ ${ord.pipeline.candidate_ver}`)
              : el('span', { class: 'pill pill-ok' }, `${ord.version} prod`),
            el('span', { class: 'chip-outline' }, ord.role || 'Prompt'),
            el('span', { class: 'pill pill-honey' }, `${displayScore}%`),
          ),
          el('div', { class: 'order-item-name' }, ord.name),
          el(
            'div',
            { class: 'mono-meta' },
            `${ord.version} · ${ord.pass_rate} ${pl ? 'testów' : 'tests'}${ord.model ? ` · ${ord.model}` : ''}`,
          ),
        );
      }),
    );
  }

  function renderMetaEditor(ord) {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const draft = ui.metaDraft && ui.metaDraft.orderId === ord.id
      ? ui.metaDraft
      : {
          orderId: ord.id,
          name: ord.name,
          role: ord.role,
          model: ord.model,
          tagsText: (ord.tags ?? []).join(', '),
          rubric: (ord.rubric ?? []).map((r) => ({ name: r.name, weight: r.weight ?? 0 })),
        };
    ui.metaDraft = draft;

    const nameInput = el('input', {
      type: 'text',
      id: 'order-meta-name',
      class: 'text-input',
      value: draft.name,
      required: true,
      placeholder: pl ? 'Nazwa rozkazu' : 'Order name',
    });
    nameInput.addEventListener('input', () => {
      draft.name = nameInput.value;
    });

    const roleInput = el('input', {
      type: 'text',
      id: 'order-meta-role',
      class: 'text-input',
      value: draft.role,
      placeholder: pl ? 'np. Architect, Reviewer' : 'e.g. Architect, Reviewer',
    });
    roleInput.addEventListener('input', () => {
      draft.role = roleInput.value;
    });

    const modelInput = el('input', {
      type: 'text',
      id: 'order-meta-model',
      class: 'text-input',
      value: draft.model,
      placeholder: 'e.g. claude-opus-4-6',
    });
    modelInput.addEventListener('input', () => {
      draft.model = modelInput.value;
    });

    const tagsInput = el('input', {
      type: 'text',
      id: 'order-meta-tags',
      class: 'text-input',
      value: draft.tagsText,
      placeholder: pl ? 'Tagi po przecinku, np. spec-flow, adr' : 'Comma-separated tags, e.g. spec-flow, adr',
    });
    tagsInput.addEventListener('input', () => {
      draft.tagsText = tagsInput.value;
    });

    const rubricInputPairs = [];
    const syncDraftFromInputs = () => {
      draft.name = nameInput.value;
      draft.role = roleInput.value;
      draft.model = modelInput.value;
      draft.tagsText = tagsInput.value;
      draft.rubric = rubricInputPairs.map(({ rName, rWeight }) => ({
        name: rName.value,
        weight: rWeight.value,
      }));
    };

    const rubricRows = draft.rubric.map((item, idx) => {
      const rName = el('input', {
        type: 'text',
        class: 'text-input order-rubric-name-input',
        value: item.name,
        placeholder: pl ? 'Kryterium oceny…' : 'Evaluation criterion…',
        'aria-label': pl ? `Kryterium ${idx + 1}` : `Criterion ${idx + 1}`,
      });
      rName.addEventListener('input', () => {
        draft.rubric[idx].name = rName.value;
      });

      const rWeight = el('input', {
        type: 'number',
        class: 'text-input order-rubric-weight-input',
        min: '0',
        max: '100',
        value: String(item.weight ?? 0),
        'aria-label': pl ? `Waga ${idx + 1}` : `Weight ${idx + 1}`,
      });
      rWeight.addEventListener('input', () => {
        draft.rubric[idx].weight = rWeight.value;
      });

      rubricInputPairs.push({ rName, rWeight });

      return el(
        'div',
        { class: 'order-rubric-edit-row' },
        rName,
        rWeight,
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs order-rubric-remove-btn',
            onClick: () => {
              syncDraftFromInputs();
              draft.rubric.splice(idx, 1);
              render();
            },
          },
          pl ? 'Usuń' : 'Remove',
        ),
      );
    });

    return el(
      'form',
      {
        id: 'order-meta-form',
        class: 'order-meta-form',
        onSubmit: (e) => {
          e.preventDefault();
          syncDraftFromInputs();
          void saveOrderMetadata(ord, draft);
        },
      },
      el(
        'div',
        { class: 'order-meta-form-head' },
        el('strong', {}, pl ? 'Edytuj szczegóły i rubrykę' : 'Edit Order Details & Rubric'),
      ),
      ui.metaError ? el('div', { class: 'shad-alert shad-alert-destructive' }, ui.metaError) : null,
      el(
        'div',
        { class: 'order-meta-grid' },
        el('label', { class: 'order-meta-field' }, el('span', { class: 'field-label' }, pl ? 'Nazwa' : 'Name'), nameInput),
        el('label', { class: 'order-meta-field' }, el('span', { class: 'field-label' }, pl ? 'Rola' : 'Role'), roleInput),
        el('label', { class: 'order-meta-field' }, el('span', { class: 'field-label' }, 'Model'), modelInput),
        el('label', { class: 'order-meta-field' }, el('span', { class: 'field-label' }, pl ? 'Tagi (po przecinku)' : 'Tags (comma-separated)'), tagsInput),
      ),
      el(
        'div',
        { class: 'order-meta-rubric-section' },
        el(
          'div',
          { class: 'order-meta-rubric-head' },
          el('span', { class: 'field-label' }, pl ? 'Kryteria rubryki (nazwa + waga 0–100)' : 'Rubric Criteria (name + weight 0–100)'),
          el(
            'button',
            {
              type: 'button',
              id: 'order-rubric-add-btn',
              class: 'btn btn-quiet btn-xs',
              onClick: () => {
                syncDraftFromInputs();
                draft.rubric.push({ name: '', weight: 0 });
                render();
              },
            },
            pl ? '+ Dodaj kryterium' : '+ Add Criterion',
          ),
        ),
        el('div', { id: 'order-meta-rubric-list', class: 'order-meta-rubric-list' }, ...rubricRows),
      ),
      el(
        'div',
        { class: 'order-editor-actions' },
        el(
          'button',
          {
            type: 'submit',
            id: 'order-meta-save-btn',
            class: 'btn btn-primary btn-xs',
            disabled: ui.metaSaving,
          },
          ui.metaSaving ? (pl ? 'Zapisywanie…' : 'Saving…') : (pl ? 'Zapisz szczegóły' : 'Save Details'),
        ),
        el(
          'button',
          {
            type: 'button',
            id: 'order-meta-cancel-btn',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              ui.editingMeta = false;
              ui.metaDraft = null;
              ui.metaError = '';
              render();
            },
          },
          t.cancel,
        ),
      ),
    );
  }

  function renderLibraryTab(ord) {
    const pl = isPolish();
    const vars = extractTemplateVars(ord.prompt);
    const tokens = estimateTokens(ord.prompt);
    const pendingSignoff = hasPendingSignoff(ord);
    const pipe = ord.pipeline;
    const delta = pipe.candidate_score - ord.score;

    const promptInput = el('textarea', {
      id: 'order-prompt-editor',
      class: 'text-area order-prompt-editor',
      rows: '10',
      'data-order-id': ord.id,
      'aria-label': pl ? 'Szablon promptu' : 'Prompt template',
    });
    promptInput.value = ord.prompt;

    const tokenPill = el('span', { class: 'pill pill-muted' }, `~${tokens} ${pl ? 'tokenów' : 'tokens'}`);
    const saveStatus = el('span', {
      id: 'order-prompt-save-status',
      class: 'order-save-status',
      'data-order-id': ord.id,
      'aria-live': 'polite',
    });

    const buildVarsChildren = (list) => [
      el('span', { class: 'mono-meta' }, pl ? 'Zmienne:' : 'Variables:'),
      ...(list.length
        ? list.map((v) => el('code', { class: 'md-code' }, `{{${v}}}`))
        : [el('span', { class: 'mono-meta' }, pl ? 'brak' : 'none')]),
    ];
    const varsRow = el('div', { class: 'order-vars-row' }, ...buildVarsChildren(vars));

    promptInput.addEventListener('input', () => {
      const nextVal = promptInput.value;
      tokenPill.textContent = `~${estimateTokens(nextVal)} ${pl ? 'tokenów' : 'tokens'}`;
      varsRow.replaceChildren(...buildVarsChildren(extractTemplateVars(nextVal)));
      schedulePromptSave(ord, nextVal);
    });

    promptInput.addEventListener('blur', () => {
      if (isOrderDirty(ord.id)) {
        void flushPromptSave(ord.id).catch(() => {});
      }
    });

    const candidateBanner = pendingSignoff
      ? el(
          'div',
          { class: 'pipeline-rationale-card' },
          el(
            'div',
            { class: 'pipeline-rationale-head' },
            el(
              'strong',
              {},
              pl
                ? `Kandydat ${pipe.candidate_ver} czeka na Twoją pieczęć`
                : `Candidate ${pipe.candidate_ver} awaits your sign-off`,
            ),
            el('span', { class: 'pill pill-danger' }, pl ? 'Do akceptacji' : 'Sign-off'),
            renderRunModePill(pipe, pl),
            el('span', { class: 'pill pill-honey' }, `${pipe.candidate_score}% (${delta >= 0 ? '+' : ''}${delta}%)`),
          ),
          el('p', { class: 'pipeline-rationale-text' }, clean(pipe.rationale)),
          el(
            'div',
            { class: 'order-editor-actions' },
            el(
              'button',
              {
                type: 'button',
                id: 'order-banner-diff-btn',
                class: 'btn btn-primary btn-xs',
                onClick: () => {
                  if (isOrderDirty(ord.id)) void flushPromptSave(ord.id).catch(() => {});
                  ui.tab = 'pipeline';
                  render();
                },
              },
              pl ? 'Zobacz diff i awansuj' : 'View diff & promote',
            ),
          ),
        )
      : null;

    const body = el(
      'div',
      { class: 'order-tab-body' },
      ui.editingMeta ? renderMetaEditor(ord) : null,
      candidateBanner,
      el(
        'div',
        { class: 'order-editor-meta' },
        varsRow,
        el(
          'div',
          { class: 'order-editor-stats' },
          saveStatus,
          tokenPill,
        ),
      ),
      promptInput,
      el(
        'div',
        { class: 'order-editor-actions' },
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () =>
              void copyText(
                ord.prompt,
                pl ? `Skopiowano prompt „${ord.name}” do schowka.` : `Copied "${ord.name}" prompt to clipboard.`,
              ),
          },
          pl ? 'Kopiuj prompt' : 'Copy Prompt',
        ),
        el(
          'button',
          {
            type: 'button',
            id: 'order-save-version-btn',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              void saveNewVersion(ord);
            },
          },
          pl ? 'Zapisz nową wersję' : 'Save New Version',
        ),
      ),
      el(
        'details',
        { class: 'order-disclosure' },
        el(
          'summary',
          {},
          pl
            ? `Rubryka oceny (${(ord.rubric ?? []).length} kryteria)`
            : `Evaluation Rubric (${(ord.rubric ?? []).length} criteria)`,
        ),
        (ord.rubric ?? []).length
          ? el(
              'ul',
              { class: 'order-rubric-list' },
              ...(ord.rubric ?? []).map((r) =>
                el('li', {}, `${r.name}${r.weight ? ` (${r.weight})` : ''}`),
              ),
            )
          : el(
              'p',
              { class: 'mono-meta order-disclosure-empty' },
              pl ? 'Brak zdefiniowanych kryteriów rubryki.' : 'No rubric criteria defined yet.',
            ),
      ),
      el(
        'details',
        { class: 'order-disclosure' },
        el(
          'summary',
          {},
          pl
            ? `Historia wersji (${(ord.history ?? []).length} wpisów)`
            : `Version History (${(ord.history ?? []).length} versions)`,
        ),
        el(
          'ul',
          { class: 'order-history-list' },
          ...(ord.history ?? []).map((h) =>
            el(
              'li',
              { class: 'order-history-row' },
              el('span', { class: 'pill pill-muted' }, h.ver),
              el('span', { class: 'pill pill-honey' }, `${h.score}%`),
              el('span', {}, clean(h.note)),
              el('span', { class: 'mono-meta' }, h.at),
            ),
          ),
        ),
      ),
    );

    queueMicrotask(() => updateSaveStatusUI(ord.id));
    return body;
  }

  function renderPipelineTab(ord) {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const pipe = ord.pipeline;
    const isRunning = runningOrderIds.has(ord.id);
    const isDeciding = decisionBusyOrderIds.has(ord.id);
    const runErr = runErrors.get(ord.id) || '';

    const stages = [
      { n: 1, label: pl ? 'Zbieranie śladów' : 'Harvest Traces' },
      { n: 2, label: pl ? 'Mutacja kandydata' : 'Mutate Prompt' },
      { n: 3, label: pl ? 'Ewaluacja i regresje' : 'Evaluate Evals' },
      { n: 4, label: pl ? 'Pieczęć właściciela' : 'Human Sign-off' },
    ];
    const showDiff = hasCandidateDiff(ord);
    const diff = lineDiff(ord.prompt, pipe.candidate_prompt);
    const delta = pipe.candidate_score - ord.score;

    const runErrBox = runErr
      ? el(
          'div',
          { id: 'order-run-error', class: 'shad-alert shad-alert-destructive', role: 'alert' },
          el('div', { class: 'shad-alert-title' }, pl ? 'Błąd cyklu ulepszania' : 'Improvement Cycle Error'),
          el('div', { class: 'shad-alert-desc' }, runErr),
        )
      : null;

    const heuristicBanner =
      pipe.last_run_mode === 'heuristic'
        ? el(
            'div',
            { class: 'shad-alert shad-alert-warning order-fallback-banner', 'data-fallback-banner': 'true' },
            el(
              'div',
              { class: 'shad-alert-title' },
              pl ? 'Użyto deterministycznej heurystyki offline (bez AI)' : 'Offline Heuristic Fallback Used (No AI Provider)',
            ),
            el(
              'div',
              { class: 'shad-alert-desc' },
              pipe.fallback_reason ||
                (pl
                  ? 'Provider AI nie był dostępny — wygenerowano deterministycznego kandydata offline.'
                  : 'AI provider was not used — generated a deterministic offline candidate.'),
            ),
          )
        : null;

    const feedbackLogBox =
      (pipe.feedback_log ?? []).length > 0
        ? el(
            'div',
            { class: 'order-feedback-log' },
            el('div', { class: 'field-label' }, pl ? 'Notatki właściciela z poprzednich cykli' : 'Owner Feedback Log'),
            el(
              'ul',
              { class: 'order-history-list' },
              ...pipe.feedback_log.slice(0, 5).map((fb) =>
                el(
                  'li',
                  { class: 'order-history-row' },
                  el('span', {}, fb.text),
                  fb.at ? el('span', { class: 'mono-meta' }, fb.at) : null,
                ),
              ),
            ),
          )
        : null;

    const rejectInput = el('textarea', {
      id: 'order-reject-feedback',
      class: 'text-area',
      rows: '2',
      placeholder: pl
        ? 'Powiedz optymalizatorowi, dlaczego odrzucasz tego kandydata (trafi do kolejnej mutacji)…'
        : 'Tell the optimizer why this candidate should be rejected (fed into next mutation)…',
    });

    if (!showDiff) {
      return el(
        'div',
        { class: 'order-tab-body' },
        runErrBox,
        el(
          'ol',
          { class: 'pipeline-stepper', 'aria-label': pl ? 'Etapy pipeline ulepszania' : 'Self-improvement pipeline stages' },
          ...stages.map((st) =>
            el(
              'li',
              { class: `pipeline-step${pipe.stage > st.n ? ' is-done' : pipe.stage === st.n ? ' is-current' : ''}` },
              el('span', { class: 'pipeline-step-num' }, String(st.n)),
              el('span', {}, st.label),
            ),
          ),
        ),
        el(
          'div',
          { class: 'pipeline-rationale-card' },
          el(
            'div',
            { class: 'pipeline-rationale-head' },
            el('strong', {}, pl ? `Brak oczekującego kandydata dla „${ord.name}”` : `No pending candidate for "${ord.name}"`),
            el('span', { class: 'pill pill-ok' }, `${ord.version} · ${ord.score}%`),
          ),
          el(
            'p',
            { class: 'pipeline-rationale-text' },
            pl
              ? `Wersja ${ord.version} działa w Produkcji (${ord.score}%, ${ord.pass_rate} testów). Uruchom nowy cykl ulepszania, aby zebrać ślady i wygenerować ocenioną mutację.`
              : `Version ${ord.version} is live in Production (${ord.score}%, ${ord.pass_rate} tests). Run an improvement cycle to harvest traces and score a fresh candidate mutation.`,
          ),
          el(
            'div',
            { class: 'pipeline-actions' },
            el(
              'button',
              {
                type: 'button',
                id: 'order-run-cycle-btn',
                class: 'btn btn-primary btn-xs',
                disabled: isRunning,
                onClick: () => {
                  void runImprovementCycle(ord);
                },
              },
              isRunning ? (pl ? 'Trwa cykl ulepszania…' : 'Running improvement cycle…') : t.runOptCycle,
            ),
          ),
        ),
        feedbackLogBox,
      );
    }

    const canPromote = pipe.stage >= 4 && Boolean(pipe.candidate_prompt) && !isRunning && !isDeciding;

    return el(
      'div',
      { class: 'order-tab-body' },
      runErrBox,
      el(
        'ol',
        { class: 'pipeline-stepper', 'aria-label': pl ? 'Etapy pipeline ulepszania' : 'Self-improvement pipeline stages' },
        ...stages.map((st) =>
          el(
            'li',
            { class: `pipeline-step${pipe.stage > st.n ? ' is-done' : pipe.stage === st.n ? ' is-current' : ''}` },
            el('span', { class: 'pipeline-step-num' }, String(st.n)),
            el('span', {}, st.label),
          ),
        ),
      ),
      heuristicBanner,
      el(
        'div',
        { class: 'pipeline-rationale-card' },
        el(
          'div',
          { class: 'pipeline-rationale-head' },
          renderRunModePill(pipe, pl),
          el('span', { class: 'pill pill-honey' }, `${ord.score}% → ${pipe.candidate_score}% (${delta >= 0 ? '+' : ''}${delta}%)`),
          el('span', { class: 'pill pill-ok' }, `${pl ? 'Złote testy' : 'Golden tests'}: ${pipe.candidate_pass_rate}`),
        ),
        el('p', { class: 'pipeline-rationale-text' }, clean(pipe.rationale)),
      ),
      el(
        'div',
        { class: 'pipeline-diff-grid' },
        el(
          'div',
          { class: 'pipeline-diff-col' },
          el(
            'div',
            { class: 'pipeline-diff-head' },
            el('strong', {}, `${pl ? 'Produkcja' : 'Production'} (${ord.version})`),
            el('span', { class: 'mono-meta' }, `${ord.score}% · ${ord.pass_rate}`),
          ),
          el(
            'div',
            { class: 'pipeline-diff-lines' },
            ...diff.left.map((r) =>
              el('div', { class: `diff-line is-${r.kind}` }, `${r.kind === 'removed' ? '- ' : '  '}${spell(r.line)}`),
            ),
          ),
        ),
        el(
          'div',
          { class: 'pipeline-diff-col' },
          el(
            'div',
            { class: 'pipeline-diff-head' },
            el('strong', {}, `${pl ? 'Kandydat' : 'Candidate'} (${pipe.candidate_ver})`),
            el('span', { class: 'mono-meta' }, `${pipe.candidate_score}% · ${pipe.candidate_pass_rate}`),
          ),
          el(
            'div',
            { class: 'pipeline-diff-lines' },
            ...diff.right.map((r) =>
              el('div', { class: `diff-line is-${r.kind}` }, `${r.kind === 'added' ? '+ ' : '  '}${spell(r.line)}`),
            ),
          ),
        ),
      ),
      ui.rejectOpen
        ? el(
            'div',
            { class: 'pipeline-reject-box' },
            el(
              'label',
              { for: 'order-reject-feedback', class: 'field-label' },
              pl ? 'Uwaga przy odrzuceniu (dla kolejnego cyklu)' : 'Rejection note for next cycle',
            ),
            rejectInput,
            el(
              'div',
              { class: 'pipeline-actions' },
              el(
                'button',
                {
                  type: 'button',
                  id: 'order-reject-confirm-btn',
                  class: 'btn btn-danger btn-xs',
                  disabled: isRunning || isDeciding,
                  onClick: () => {
                    void submitDecision(ord, 'reject', rejectInput.value.trim());
                  },
                },
                isDeciding ? (pl ? 'Zapisywanie…' : 'Submitting…') : (pl ? 'Potwierdź odrzucenie' : 'Confirm Rejection'),
              ),
              el(
                'button',
                {
                  type: 'button',
                  class: 'btn btn-quiet btn-xs',
                  onClick: () => {
                    ui.rejectOpen = false;
                    render();
                  },
                },
                t.cancel,
              ),
            ),
          )
        : null,
      el(
        'div',
        { class: 'pipeline-actions' },
        el(
          'button',
          {
            type: 'button',
            id: 'order-promote-btn',
            class: 'btn btn-primary btn-xs',
            disabled: !canPromote,
            onClick: () => {
              void submitDecision(ord, 'promote');
            },
          },
          t.promoteProd,
        ),
        el(
          'button',
          {
            type: 'button',
            id: 'order-reject-toggle-btn',
            class: 'btn btn-quiet btn-xs',
            disabled: isRunning || isDeciding,
            onClick: () => {
              ui.rejectOpen = !ui.rejectOpen;
              render();
            },
          },
          t.rejectFeedback,
        ),
        el(
          'button',
          {
            type: 'button',
            id: 'order-run-cycle-btn',
            class: 'btn btn-agent btn-xs',
            disabled: isRunning || isDeciding,
            onClick: () => {
              void runImprovementCycle(ord);
            },
          },
          isRunning ? (pl ? 'Trwa cykl ulepszania…' : 'Running improvement cycle…') : t.runOptCycle,
        ),
      ),
      feedbackLogBox,
    );
  }

  function renderTestsTab(ord) {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const tests = ord.golden_tests ?? [];
    const mutating = ui.mutatingTestsOrderId === ord.id;
    const existingInputs = new Set(tests.map((gt) => gt.input));
    const recentMissions = (getMissions?.() ?? [])
      .filter((m) => m.status === 'failed' || m.status === 'stopped' || m.reason)
      .slice(0, 3);
    const pendingQs = (getPendingInbox?.() ?? []).slice(0, 2);

    const minedCandidates = [
      ...recentMissions.map((m) => ({
        id: `mine-${m.mission_id}`,
        source: `${pl ? 'Misja' : 'Mission'} ${m.mission_id.slice(0, 8)} (${m.status})`,
        input: (m.prompt || m.reason || (pl ? 'Nieudana misja' : 'Failed mission run')).slice(0, 120),
        expected: pl
          ? 'Kończy się czysto bez błędów narzędzi lub uprawnień'
          : 'Completes cleanly without tool/permission failure',
      })),
      ...pendingQs.map((q) => ({
        id: `mine-${q.question_id}`,
        source: `Inbox ${q.spec_id || q.project}`,
        input: q.title || q.question_id,
        expected: pl
          ? 'Doprecyzowuje niejasność bez domyślnego zaznaczania niepotwierdzonej opcji'
          : 'Clarifies ambiguity without pre-selecting an unconfirmed option',
      })),
    ].filter((mc) => !existingInputs.has(mc.input));

    const addInput = el('input', {
      type: 'text',
      id: 'order-test-input',
      class: 'text-input',
      placeholder: pl ? 'Scenariusz wejściowy / problem…' : 'Input scenario / failing prompt…',
    });
    const addExpected = el('input', {
      type: 'text',
      id: 'order-test-expected',
      class: 'text-input',
      placeholder: pl ? 'Oczekiwane zachowanie / asercja…' : 'Expected behavior / assertion…',
    });

    return el(
      'div',
      { class: 'order-tab-body' },
      minedCandidates.length
        ? el(
            'div',
            { class: 'mined-traces-box' },
            el(
              'h3',
              { class: 'section-heading' },
              pl
                ? `Wykryte ślady z przestrzeni roboczej (${minedCandidates.length})`
                : `Mined from Live Workspace (${minedCandidates.length})`,
            ),
            ...minedCandidates.map((mc) =>
              el(
                'div',
                { class: 'mined-trace-row' },
                el(
                  'div',
                  {},
                  el('span', { class: 'pill pill-muted' }, mc.source),
                  el('div', { class: 'mined-trace-title' }, mc.input),
                ),
                el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs',
                    disabled: mutating,
                    onClick: () => {
                      const nextTests = [
                        ...tests,
                        {
                          id: `gt-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 5)}`,
                          input: mc.input,
                          expected: mc.expected,
                          prod_status: 'FAIL',
                          cand_status: 'PASS',
                        },
                      ];
                      void updateGoldenTests(
                        ord,
                        nextTests,
                        pl
                          ? `Promowano ślad do Złotych testów dla „${ord.name}”.`
                          : `Promoted trace to Golden Tests for "${ord.name}".`,
                      );
                    },
                  },
                  pl ? 'Promuj do testów' : 'Promote to Test',
                ),
              ),
            ),
          )
        : null,
      el(
        'div',
        { class: 'tests-section-head' },
        el(
          'div',
          { class: 'meta-row' },
          el(
            'h3',
            { class: 'section-heading' },
            pl
              ? `Złote testy regresji dla „${ord.name}” (${tests.length})`
              : `Golden Regression Tests for ${ord.name} (${tests.length})`,
          ),
          el('span', { class: 'mono-meta' }, `${ord.version} vs ${ord.pipeline.candidate_ver}`),
        ),
        el(
          'button',
          {
            type: 'button',
            id: 'order-add-test-toggle-btn',
            class: 'btn btn-quiet btn-xs',
            disabled: mutating,
            onClick: () => {
              ui.addingTest = !ui.addingTest;
              render();
            },
          },
          ui.addingTest ? t.cancel : (pl ? '+ Dodaj test' : '+ Golden Test'),
        ),
      ),
      ui.addingTest
        ? el(
            'form',
            {
              id: 'order-add-test-form',
              class: 'order-add-test-form',
              onSubmit: async (e) => {
                e.preventDefault();
                const inp = addInput.value.trim();
                const exp = addExpected.value.trim();
                if (!inp || !exp) return;
                const nextTests = [
                  ...tests,
                  {
                    id: `gt-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 5)}`,
                    input: inp,
                    expected: exp,
                    prod_status: 'FAIL',
                    cand_status: 'PASS',
                  },
                ];
                const ok = await updateGoldenTests(
                  ord,
                  nextTests,
                  pl ? 'Dodano Złoty test do rozkazu.' : 'Added Golden Test to order.',
                );
                if (ok) {
                  ui.addingTest = false;
                  render();
                }
              },
            },
            addInput,
            addExpected,
            el(
              'button',
              { type: 'submit', class: 'btn btn-primary btn-xs', disabled: mutating },
              pl ? 'Zapisz test' : 'Save Test',
            ),
          )
        : null,
      tests.length
        ? el(
            'div',
            { class: 'golden-tests-table' },
            ...tests.map((gt) => {
              const confirmingDelete = ui.confirmDeleteTestId === gt.id;
              return el(
                'div',
                { class: 'golden-test-row', 'data-test-id': gt.id },
                el(
                  'div',
                  { class: 'golden-test-main' },
                  el(
                    'div',
                    { class: 'meta-row' },
                    el('span', { class: 'chip-outline' }, gt.id),
                    el('span', { class: 'golden-test-input' }, gt.input),
                  ),
                  el('div', { class: 'mono-meta' }, `${pl ? 'Oczekiwane' : 'Expected'}: ${gt.expected}`),
                ),
                el(
                  'div',
                  { class: 'golden-test-status' },
                  el(
                    'span',
                    { class: `pill ${gt.prod_status === 'PASS' ? 'pill-ok' : 'pill-danger'}` },
                    `Prod: ${gt.prod_status || '—'}`,
                  ),
                  el('span', { class: 'mono-meta' }, '→'),
                  el(
                    'span',
                    { class: `pill ${gt.cand_status === 'PASS' ? 'pill-ok' : 'pill-danger'}` },
                    `${pl ? 'Kand' : 'Cand'}: ${gt.cand_status || '—'}`,
                  ),
                  confirmingDelete
                    ? el(
                        'span',
                        { class: 'order-confirm-group' },
                        el(
                          'button',
                          {
                            type: 'button',
                            class: 'btn btn-danger btn-xs',
                            'data-confirm-delete-test-id': gt.id,
                            disabled: mutating,
                            onClick: () => {
                              const nextTests = tests.filter((item) => item.id !== gt.id);
                              void updateGoldenTests(
                                ord,
                                nextTests,
                                pl ? 'Usunięto Złoty test.' : 'Deleted Golden Test.',
                              );
                            },
                          },
                          pl ? 'Potwierdź usunięcie' : 'Confirm delete',
                        ),
                        el(
                          'button',
                          {
                            type: 'button',
                            class: 'btn btn-quiet btn-xs',
                            onClick: () => {
                              ui.confirmDeleteTestId = '';
                              render();
                            },
                          },
                          t.cancel,
                        ),
                      )
                    : el(
                        'button',
                        {
                          type: 'button',
                          class: 'btn btn-quiet btn-xs order-delete-inline-btn',
                          'data-delete-test-id': gt.id,
                          disabled: mutating,
                          onClick: () => {
                            ui.confirmDeleteTestId = gt.id;
                            render();
                          },
                        },
                        pl ? 'Usuń' : 'Delete',
                      ),
                ),
              );
            }),
          )
        : el(
            'div',
            { class: 'empty-state' },
            pl
              ? 'Brak złotych testów dla tego rozkazu. Dodaj test powyżej lub promuj wykryty ślad z misji.'
              : 'No golden tests for this order yet. Add one above or promote a mined case.',
          ),
    );
  }

  function renderDetail() {
    const root = document.getElementById('orders-detail-col');
    if (!root) return;
    ui.modelPickerOpen = false;
    ui.detailStale = false;
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const alerts = renderTopAlerts();
    const ord = currentOrder();

    if (!ord) {
      root.replaceChildren(
        ...alerts,
        loadError && !loaded
          ? null
          : el(
              'div',
              { class: 'empty-state' },
              pl
                ? 'Brak rozkazów. Kliknij + Nowy rozkaz, aby utworzyć pierwszy szablon.'
                : 'No prompt orders yet. Click + New Order to create one.',
            ),
      );
      return;
    }

    const body =
      ui.tab === 'pipeline'
        ? renderPipelineTab(ord)
        : ui.tab === 'golden'
          ? renderTestsTab(ord)
          : renderLibraryTab(ord);

    const useInMissionPrimary = ui.tab === 'library' && !hasPendingSignoff(ord);
    const isRunning = runningOrderIds.has(ord.id);
    const confirmingDelete = ui.confirmDeleteOrderId === ord.id;
    const deleting = ui.deletingOrderId === ord.id;

    root.replaceChildren(
      ...alerts,
      el(
        'article',
        { class: 'order-detail-card', 'data-order-id': ord.id },
        el(
          'div',
          { class: 'order-detail-head' },
          el(
            'div',
            {},
            el('h2', { class: 'missions-detail-title' }, ord.name),
            el(
              'div',
              { class: 'meta-row' },
              el('span', { class: 'pill pill-ok' }, `${ord.version} · production`),
              el('span', { class: 'pill pill-honey' }, `Eval ${ord.score}%`),
              ord.role ? el('span', { class: 'chip-outline' }, ord.role) : null,
              renderModelPicker(ord),
              ...(ord.tags ?? []).map((tag) => el('span', { class: 'pill pill-tag' }, `#${tag}`)),
            ),
          ),
          el(
            'div',
            { class: 'order-editor-actions' },
            typeof openMissionWithPrompt === 'function'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: `btn ${useInMissionPrimary ? 'btn-primary' : 'btn-quiet'} btn-xs`,
                    onClick: () => openMissionWithPrompt(ord.prompt, { model: orders.find((o) => o.id === ord.id)?.model ?? ord.model }),
                  },
                  pl ? 'Użyj w misji' : 'Use in Mission',
                )
              : null,
            ui.tab === 'library'
              ? el(
                  'button',
                  {
                    type: 'button',
                    id: 'order-edit-meta-btn',
                    class: 'btn btn-quiet btn-xs',
                    onClick: () => {
                      if (ui.editingMeta) {
                        ui.editingMeta = false;
                        ui.metaDraft = null;
                        render();
                      } else {
                        openMetaEditor(ord);
                      }
                    },
                  },
                  ui.editingMeta ? (pl ? 'Ukryj szczegóły' : 'Close Details') : (pl ? 'Edytuj szczegóły' : 'Edit Details'),
                )
              : null,
            ui.tab === 'library'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs',
                    onClick: () => {
                      if (isOrderDirty(ord.id)) void flushPromptSave(ord.id).catch(() => {});
                      ui.tab = 'pipeline';
                      render();
                    },
                  },
                  'Pipeline',
                )
              : null,
            typeof askStewardAboutOrder === 'function'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-agent btn-xs',
                    onClick: () => askStewardAboutOrder(ord),
                  },
                  pl ? 'Oceń z Zarządcą' : 'Critique with Steward',
                )
              : null,
            confirmingDelete
              ? el(
                  'span',
                  { class: 'order-confirm-group' },
                  el(
                    'button',
                    {
                      type: 'button',
                      id: 'order-delete-confirm-btn',
                      class: 'btn btn-danger btn-xs',
                      disabled: isRunning || deleting,
                      onClick: () => {
                        void deleteOrder(ord);
                      },
                    },
                    deleting ? (pl ? 'Usuwanie…' : 'Deleting…') : (pl ? 'Potwierdź usunięcie' : 'Confirm delete?'),
                  ),
                  el(
                    'button',
                    {
                      type: 'button',
                      id: 'order-delete-cancel-btn',
                      class: 'btn btn-quiet btn-xs',
                      onClick: () => {
                        ui.confirmDeleteOrderId = '';
                        render();
                      },
                    },
                    t.cancel,
                  ),
                )
              : el(
                  'button',
                  {
                    type: 'button',
                    id: 'order-delete-btn',
                    class: 'btn btn-quiet btn-xs order-delete-inline-btn',
                    disabled: isRunning,
                    onClick: () => {
                      ui.confirmDeleteOrderId = ord.id;
                      render();
                    },
                  },
                  pl ? 'Usuń rozkaz' : 'Delete Order',
                ),
          ),
        ),
        body,
      ),
    );
  }

  function render(opts = {}) {
    syncCollapsed();
    syncHeaderChrome();
    renderAISettings();
    renderList();

    if (opts.preserveDirtyEditor && ui.modelPickerOpen) {
      ui.detailStale = true;
      return;
    }

    // During background SSE load(), avoid replacing the Library detail view if the
    // currently selected order has unsaved prompt edits in #order-prompt-editor.
    if (opts.preserveDirtyEditor && ui.tab === 'library') {
      const editor = document.getElementById('order-prompt-editor');
      if (editor && editor.dataset.orderId === ui.selectedId && isOrderDirty(ui.selectedId)) {
        updateSaveStatusUI(ui.selectedId);
        return;
      }
    }

    renderDetail();
  }

  function selectOrder(id) {
    const targetId = String(id ?? '').trim();
    if (!targetId || !orders.some((o) => o.id === targetId)) {
      return false;
    }
    const prevId = ui.selectedId;
    if (prevId && prevId !== targetId && isOrderDirty(prevId)) {
      void flushPromptSave(prevId).catch(() => {});
    }
    ui.search = '';
    const searchEl = document.getElementById('orders-search');
    if (searchEl) searchEl.value = '';
    ui.collapsed = false;
    ui.selectedId = targetId;
    ui.rejectOpen = false;
    ui.addingTest = false;
    ui.editingMeta = false;
    ui.metaDraft = null;
    ui.confirmDeleteOrderId = '';
    ui.confirmDeleteTestId = '';
    render();
    return true;
  }

  function bindEvents() {
    for (const tabBtn of document.querySelectorAll('#orders-area-views [data-orders-tab]')) {
      tabBtn.addEventListener('click', () => {
        const nextTab = normalizeTab(tabBtn.dataset.ordersTab);
        const ord = currentOrder();
        if (ord && ui.tab === 'library' && nextTab !== 'library' && isOrderDirty(ord.id)) {
          void flushPromptSave(ord.id).catch(() => {});
        }
        ui.tab = nextTab;
        ui.rejectOpen = false;
        ui.addingTest = false;
        ui.confirmDeleteOrderId = '';
        ui.confirmDeleteTestId = '';
        render();
      });
    }

    document.getElementById('orders-search')?.addEventListener('input', (e) => {
      ui.search = e.currentTarget.value || '';
      renderList();
      renderDetail();
    });

    document.getElementById('orders-new-btn')?.addEventListener('click', () => {
      if (ui.tab === 'pipeline') {
        const ord = currentOrder();
        if (ord) void runImprovementCycle(ord);
      } else {
        void createNewOrder();
      }
    });

    document.getElementById('orders-panel-toggle')?.addEventListener('click', (e) => {
      e.stopPropagation();
      ui.collapsed = !ui.collapsed;
      syncCollapsed();
    });

    document.querySelector('#orders-list-col .runs-panel-head')?.addEventListener('click', (e) => {
      if (e.target?.closest?.('#orders-panel-toggle')) return;
      if (ui.collapsed) {
        ui.collapsed = false;
        syncCollapsed();
      }
    });

    if (typeof MutationObserver !== 'undefined' && document.documentElement) {
      const langObserver = new MutationObserver(() => render({ preserveDirtyEditor: true }));
      langObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['lang'] });
    }
  }

  return {
    bindEvents,
    render,
    setCollapsed(collapsed) {
      ui.collapsed = Boolean(collapsed);
      syncCollapsed();
    },
    load,
    getOrders: () => [...orders],
    selectOrder,
    isDirty,
    isLoaded() {
      return loaded;
    },
    flushPendingSave,
  };
}
