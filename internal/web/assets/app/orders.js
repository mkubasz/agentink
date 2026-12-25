/* Orders view: the prompt collection kept in the hub (/v1/orders), its versions and golden
   tests, and the place of the improvement runs (orders-improve.js). */

import { clean, spell } from '../core/plain-text.js';
import { panelText } from '../steward/i18n.js';

export const ORDERS_STORAGE_KEY = 'agentink-orders:v1';
export const ORDERS_MIGRATED_KEY = 'agentink-orders-migrated:v1';

const JSON_HEADERS = { 'Content-Type': 'application/json' };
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
  return {
    id,
    input,
    expected,
    // Old statuses that no run gave: sent back as they are, never shown.
    prod_status: String(gt.prod_status ?? gt.prodStatus ?? ''),
    cand_status: String(gt.cand_status ?? gt.candStatus ?? ''),
  };
}

function normalizeOrder(raw) {
  const version = String(raw?.version || 'v1');
  const scoreNum = Number(raw?.score);
  const score = Number.isFinite(scoreNum) ? Math.max(0, Math.min(100, Math.round(scoreNum))) : 0; // 0: nobody scored it
  const prompt = String(raw?.prompt ?? '');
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
  return {
    id: String(raw?.id || `ord-${Date.now().toString(36)}`),
    name: String(raw?.name || 'Untitled Order'),
    role: String(raw?.role || ''),
    tags: Array.isArray(raw?.tags) ? raw.tags.map((t) => String(t).trim()).filter(Boolean) : [],
    version,
    score,
    model: String(raw?.model || ''),
    prompt,
    rubric: rawRubric.map(normalizeRubricItem).filter(Boolean),
    history: rawHistory.map((h) => ({
      ver: String(h?.ver || ''),
      score: Number.isFinite(Number(h?.score)) ? Number(h.score) : 0,
      note: String(h?.note || ''),
      at: String(h?.at || ''),
      ...(h?.prompt ? { prompt: String(h.prompt) } : {}), // the text a change replaced
    })),
    pipeline: {
      stage,
      candidate_ver: String(pipe.candidate_ver ?? pipe.candidateVer ?? ''),
      candidate_prompt: String(pipe.candidate_prompt ?? pipe.candidatePrompt ?? ''),
      rationale: String(pipe.rationale ?? ''),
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

function normalizeTab(tab) {
  if (tab === 'improve') return 'improve';
  if (tab === 'golden' || tab === 'tests') return 'golden';
  return 'library';
}

/* A candidate of the scoring that was removed: nobody ever tested it. */
function hasOldCandidate(ord) {
  const { stage, candidate_prompt: text } = ord.pipeline;
  return stage >= 3 && Boolean(text) && text !== ord.prompt;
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
    improve, // the improvement runs: view, load, draw, openDialog
    storage = typeof globalThis.localStorage !== 'undefined' ? globalThis.localStorage : null,
    debounceMs = 600,
  } = ctx;

  let orders = [];
  let loaded = false;
  let loadPromise = null;
  let loadError = '';
  let migrationWarning = '';

  const promptSaves = new Map();
  let creatingOrder = false;

  let waitingRuns = 0; // improvement runs that wait for the owner
  let aiProviders = [];
  let aiProvidersLoaded = false;
  let aiProvidersPromise = null;

  const ui = {
    selectedId: '',
    tab: 'library', // 'library' | 'improve' | 'golden'
    search: '',
    collapsed: false, // Desktop default-open; session-only in memory (never persisted to localStorage).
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

  function loadAIProviders() {
    if (aiProvidersLoaded || aiProvidersPromise || typeof apiFetch !== 'function') return aiProvidersPromise;
    if (!document.getElementById('orders-list')) return null;
    aiProvidersPromise = (async () => {
      try {
        const cfg = await apiFetch('/v1/steward/config');
        aiProviders = (cfg?.providers || []).filter((p) => p?.enabled && p?.id);
        aiProvidersLoaded = true;
        render({ preserveDirtyEditor: true });
      } catch {
        // The picker still shows the model that is set; the list is read on the next load().
      } finally {
        aiProvidersPromise = null;
      }
    })();
    return aiProvidersPromise;
  }

  function load() {
    void loadAIProviders();
    void improve?.load();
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
    const totalGolden = orders.reduce((acc, o) => acc + (o.golden_tests?.length ?? 0), 0);

    const navBadge = document.getElementById('nav-orders-count');
    if (navBadge) {
      navBadge.textContent = String(waitingRuns);
      navBadge.hidden = waitingRuns === 0;
    }

    const libCnt = document.getElementById('orders-cnt-lib');
    if (libCnt) libCnt.textContent = String(orders.length);

    const waitingPill = document.getElementById('orders-cnt-improve');
    if (waitingPill) {
      waitingPill.hidden = waitingRuns === 0;
      waitingPill.textContent = pl ? `czeka: ${waitingRuns}` : `${waitingRuns} waiting`;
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
      if (ui.tab === 'improve') {
        primaryBtn.textContent = t.improveNew;
        primaryBtn.disabled = false;
      } else {
        primaryBtn.textContent = creatingOrder ? (pl ? 'Tworzenie…' : 'Creating…') : t.newOrder;
        primaryBtn.disabled = creatingOrder;
      }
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
        score: 0, // nobody scored the new text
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
          score: 0,
          pass_rate: '',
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
    if (!ord || ui.deletingOrderId || typeof apiFetch !== 'function') return;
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
      orders = orders.filter((o) => o.id !== ord.id);
      notifyOrdersChanged();
      ui.selectedId = orders[0]?.id || '';
      ui.confirmDeleteOrderId = '';
      ui.editingMeta = false;
      ui.metaDraft = null;
      ui.addingTest = false;
      showBanner(pl ? `Usunięto rozkaz „${ord.name}”.` : `Deleted order "${ord.name}".`);
    } catch (err) {
      ui.confirmDeleteOrderId = '';
      const msg = err?.message || (pl ? 'Nie udało się usunąć rozkazu.' : 'Failed to delete order.');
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
              if (ui.tab === 'improve') ui.tab = 'library';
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
            el('span', { class: 'pill pill-ok' }, `${ord.version} prod`),
            el('span', { class: 'chip-outline' }, ord.role || 'Prompt'),
          ),
          el('div', { class: 'order-item-name' }, ord.name),
          el(
            'div',
            { class: 'mono-meta' },
            `${pl ? 'złote testy' : 'golden tests'}: ${ord.golden_tests.length}${ord.model ? ` · ${ord.model}` : ''}`,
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

    const body = el(
      'div',
      { class: 'order-tab-body' },
      ui.editingMeta ? renderMetaEditor(ord) : null,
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
              el('span', { class: 'pill pill-muted' }, scoreText(h.score)),
              el('span', {}, clean(h.note)),
              el('span', { class: 'mono-meta' }, h.at),
              h.prompt
                ? el('details', { class: 'order-disclosure' },
                    el('summary', {}, pl ? `Tekst wersji ${h.ver}` : `Text of ${h.ver}`),
                    el('pre', { class: 'agent-pre' }, spell(h.prompt)))
                : null,
            ),
          ),
        ),
      ),
      renderOldCandidate(ord),
    );

    queueMicrotask(() => updateSaveStatusUI(ord.id));
    return body;
  }

  /* What the removed scoring left behind: to read and copy, not to promote. */
  function renderOldCandidate(ord) {
    const pl = isPolish();
    const { candidate_ver: ver, candidate_prompt: text, rationale, feedback_log: notes } = ord.pipeline;
    const old = hasOldCandidate(ord);
    if (!old && !notes.length) return null;
    return el(
      'details',
      { class: 'order-disclosure', id: 'order-old-candidate' },
      el('summary', {}, old
        ? `${pl ? 'Stary kandydat, nigdy nietestowany' : 'An old candidate, never tested'}${ver ? ` (${ver})` : ''}`
        : (pl ? 'Twoje notatki do starych kandydatów' : 'Your notes on old candidates')),
      old && rationale ? el('p', {}, clean(rationale)) : null,
      old ? el('pre', { class: 'agent-pre' }, spell(text)) : null,
      notes.length
        ? el('ul', { class: 'order-history-list' }, ...notes.map((n) =>
            el('li', { class: 'order-history-row' }, el('span', {}, clean(n.text)), n.at ? el('span', { class: 'mono-meta' }, n.at) : null)))
        : null,
    );
  }

  function scoreText(score) {
    if (!score) return isPolish() ? 'bez oceny' : 'not scored';
    return `${isPolish() ? 'stara ocena' : 'old score'}: ${score}`;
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
          el('span', { class: 'mono-meta' }, pl
            ? 'Uruchamiane tylko w przebiegu ulepszania: przed zmianami i po nich.'
            : 'They run only in an improvement run: before its changes and after them.'),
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

    if (ui.tab === 'improve' && improve) {
      const view = improve.view();
      // It draws itself; put in again it would lose the focus and the scroll.
      if (alerts.length || root.children.length !== 1 || root.children[0] !== view) root.replaceChildren(...alerts, view);
      return;
    }

    if (!ord) {
      root.replaceChildren(
        ...alerts,
        ...(loadError && !loaded
          ? []
          : [el(
              'div',
              { class: 'empty-state' },
              pl
                ? 'Brak rozkazów. Kliknij + Nowy rozkaz, aby utworzyć pierwszy szablon.'
                : 'No prompt orders yet. Click + New Order to create one.',
            )]),
      );
      return;
    }

    const body = ui.tab === 'golden' ? renderTestsTab(ord) : renderLibraryTab(ord);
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
              el('span', { class: 'pill pill-muted' }, scoreText(ord.score)),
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
                    class: `btn ${ui.tab === 'library' ? 'btn-primary' : 'btn-quiet'} btn-xs`,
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
            improve
              ? el(
                  'button',
                  {
                    type: 'button',
                    id: 'order-improve-btn',
                    class: 'btn btn-quiet btn-xs',
                    onClick: () => improve.openDialog({ kind: 'prompt', orderId: ord.id }),
                  },
                  t.improveThis,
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
                      disabled: deleting,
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
    if (ui.tab === 'improve') ui.tab = 'library';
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
      if (ui.tab === 'improve') {
        void improve?.openDialog();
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
      const langObserver = new MutationObserver(() => {
        improve?.draw();
        render({ preserveDirtyEditor: true });
      });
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
    /** Sends what was typed in this prompt and not saved yet. */
    savePrompt: flushPromptSave,
    setWaitingRuns(n) {
      waitingRuns = n;
      syncHeaderChrome();
    },
    showRuns() {
      ui.tab = 'improve';
      render();
    },
    isDirty,
    isLoaded() {
      return loaded;
    },
    flushPendingSave,
  };
}
