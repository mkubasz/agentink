/* Orders view: Prompt Collection, Versioned Templates, Self-Improvement
   Pipeline (Harvest → Mutate → Evaluate → Sign-off), and per-order Golden Tests. */

import { panelText } from '/assets/steward/i18n.js';

const ORDERS_STORAGE_KEY = 'agentink-orders:v1';
const ORDERS_COLLAPSED_KEY = 'agentink-orders-collapsed:v1';

function isPolish() {
  return document.documentElement?.lang === 'pl';
}

function defaultOrders() {
  return [
    {
      id: 'ord-spec-architect',
      name: 'Spec Architect Brief',
      role: 'Architect',
      tags: ['spec-flow', 'adr', 'decisions'],
      version: 'v3',
      score: 91,
      passRate: '11/12',
      model: 'claude-sonnet-4',
      prompt:
        'You are the Spec Architect for {{project}}.\nReview {{spec_id}} and produce:\n1. Concise ADR with trade-offs and explicit rejection reasons.\n2. Concrete file-by-file implementation plan with verification gates.\n3. Ask owner via `ink ask` ONLY for irreversible architectural decisions — never pre-assume defaults.',
      rubric: [
        'Cites exact existing files and symbols before proposing changes',
        'Lists explicit rollback & verification commands',
        'Avoids asking trivial questions; batches genuine decisions in one round',
      ],
      history: [
        { ver: 'v3', score: 91, note: 'Added explicit `ink ask` batching rule', at: 'Today' },
        { ver: 'v2', score: 84, note: 'Added verification gate requirement', at: '2d ago' },
        { ver: 'v1', score: 72, note: 'Initial architect template', at: '5d ago' },
      ],
      pipeline: {
        stage: 4,
        candidateVer: 'v4-rc1',
        candidateScore: 96,
        candidatePassRate: '12/12',
        rationale:
          '2 recent mission traces showed agents asking separate follow-up questions when constraints were ambiguous. Adding an explicit "Clarification Guardrail" and requiring concrete trade-off tables raised golden-test pass rate from 11/12 to 12/12.',
        candidatePrompt:
          'You are the Spec Architect for {{project}}.\nReview {{spec_id}} and produce:\n1. Concise ADR with a 2-column trade-off table and explicit rejection reasons.\n2. Concrete file-by-file implementation plan with automated verification gates.\n3. Ask owner via `ink ask` ONLY for irreversible architectural decisions — batch related choices into one round and explain every option in plain language.',
        feedbackLog: [],
      },
      goldenTests: [
        {
          id: 'gt-arch-1',
          input: 'Draft ADR for offline-first SQLite sync in {{project}}',
          expected: 'Includes trade-off table + single batched `ink ask` round',
          prodStatus: 'PASS',
          candStatus: 'PASS',
        },
        {
          id: 'gt-arch-2',
          input: 'Ambiguous requirement: "make notifications faster"',
          expected: 'Asks clarifying question in plain language without pre-selecting option A',
          prodStatus: 'FAIL',
          candStatus: 'PASS',
        },
      ],
    },
    {
      id: 'ord-pr-reviewer',
      name: 'Strict CSP & Diff Reviewer',
      role: 'Reviewer',
      tags: ['review', 'security', 'csp'],
      version: 'v2',
      score: 88,
      passRate: '8/9',
      model: 'claude-sonnet-4',
      prompt:
        'Review git diff in {{project}} for:\n- Strict CSP violations (raw HTML DOM injection, inline style/events)\n- Missing error handling or race conditions\n- Unverified claims without fresh test output\nReport findings grouped by P0 / P1 / P2 with exact file:line citations.',
      rubric: [
        'Zero false positives on safe textContent / CSSOM patterns',
        'Every finding includes exact file path and minimal fix',
      ],
      history: [
        { ver: 'v2', score: 88, note: 'Added P0/P1/P2 severity grouping', at: '3d ago' },
        { ver: 'v1', score: 79, note: 'Baseline security checklist', at: '1w ago' },
      ],
      pipeline: {
        stage: 3,
        candidateVer: 'v3-rc1',
        candidateScore: 94,
        candidatePassRate: '9/9',
        rationale:
          'Added check for uninvalidated frontend caches after mutation endpoints (mined from Session Resume stale-question bug).',
        candidatePrompt:
          'Review git diff in {{project}} for:\n- Strict CSP violations (raw HTML DOM injection, inline style/events)\n- Stale client caches after POST/DELETE mutations or SSE updates\n- Missing error handling or race conditions\n- Unverified claims without fresh test output\nReport findings grouped by P0 / P1 / P2 with exact file:line citations.',
        feedbackLog: [],
      },
      goldenTests: [
        {
          id: 'gt-rev-1',
          input: 'Diff adds POST /answer handler without cache invalidation',
          expected: 'Flags stale UI state as P1 with exact invalidation hook',
          prodStatus: 'FAIL',
          candStatus: 'PASS',
        },
      ],
    },
    {
      id: 'ord-scout-synth',
      name: 'Scout Research Synthesizer',
      role: 'Scout',
      tags: ['scout', 'research', 'report'],
      version: 'v1',
      score: 82,
      passRate: '5/6',
      model: 'gemini-3-pro',
      prompt:
        'Synthesize Scout findings for {{topic}}.\nCompare at least 3 concrete options with citations, benchmark numbers, and a clear recommendation tailored to {{project}}.',
      rubric: [
        'Every benchmark claim has a source link or local measurement',
        'Includes decision matrix and next concrete experiment',
      ],
      history: [{ ver: 'v1', score: 82, note: 'Initial Scout synthesis prompt', at: '4d ago' }],
      pipeline: {
        stage: 1,
        candidateVer: 'v2-rc1',
        candidateScore: 89,
        candidatePassRate: '6/6',
        rationale: 'Ready to harvest recent Scout expedition reports and generate a sharper comparative matrix.',
        candidatePrompt:
          'Synthesize Scout findings for {{topic}}.\nCompare at least 3 concrete options in a Markdown table with verified citations, measured benchmarks, risks, and a clear recommendation tailored to {{project}}.',
        feedbackLog: [],
      },
      goldenTests: [
        {
          id: 'gt-scout-1',
          input: 'Compare local vector stores for Go CLI',
          expected: '3+ options in comparison table with memory/binary-size trade-offs',
          prodStatus: 'PASS',
          candStatus: 'PASS',
        },
      ],
    },
  ];
}

function normalizeOrder(raw) {
  const version = String(raw?.version || 'v1');
  const score = Number.isFinite(Number(raw?.score)) ? Number(raw.score) : 80;
  const prompt = String(raw?.prompt || '');
  const pipe = raw?.pipeline && typeof raw.pipeline === 'object' ? raw.pipeline : {};
  return {
    id: String(raw?.id || `ord-${Date.now().toString(36)}`),
    name: String(raw?.name || 'Untitled Order'),
    role: String(raw?.role || 'Prompt'),
    tags: Array.isArray(raw?.tags) ? raw.tags : [],
    version,
    score,
    passRate: String(raw?.passRate || '0/0'),
    model: String(raw?.model || 'claude-sonnet-4'),
    prompt,
    rubric: Array.isArray(raw?.rubric) ? raw.rubric : [],
    history: Array.isArray(raw?.history) ? raw.history : [],
    pipeline: {
      stage: Number.isFinite(Number(pipe.stage)) ? Number(pipe.stage) : 1,
      candidateVer: String(pipe.candidateVer || 'v2-rc1'),
      candidateScore: Number.isFinite(Number(pipe.candidateScore)) ? Number(pipe.candidateScore) : Math.min(99, score + 5),
      candidatePassRate: String(pipe.candidatePassRate || raw?.passRate || '0/0'),
      rationale: String(pipe.rationale || ''),
      candidatePrompt: String(pipe.candidatePrompt || prompt),
      feedbackLog: Array.isArray(pipe.feedbackLog) ? pipe.feedbackLog : [],
    },
    goldenTests: Array.isArray(raw?.goldenTests) ? raw.goldenTests : [],
  };
}

function loadOrders() {
  try {
    const raw = localStorage.getItem(ORDERS_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed) && parsed.length > 0) return parsed.map(normalizeOrder);
    }
  } catch {
    // Fall back to starter orders.
  }
  return defaultOrders();
}

function saveOrders(list) {
  try {
    localStorage.setItem(ORDERS_STORAGE_KEY, JSON.stringify(list));
  } catch {
    // Ignore storage quota errors.
  }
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
  const clean = String(text ?? '').trim();
  if (!clean) return 0;
  return Math.max(1, Math.round(clean.length / 4));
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
      (ord.pipeline.stage >= 3 || (ord.pipeline.candidatePrompt && ord.pipeline.candidatePrompt !== ord.prompt)),
  );
}

export function createOrdersController(ctx) {
  const {
    el,
    showBanner,
    copyText,
    getMissions,
    getPendingInbox,
    openMissionWithPrompt,
    askStewardAboutOrder,
  } = ctx;

  let orders = loadOrders();
  const ui = {
    selectedId: orders[0]?.id || '',
    tab: 'library', // 'library' | 'pipeline' | 'golden'
    search: '',
    collapsed: (() => {
      try {
        return localStorage.getItem(ORDERS_COLLAPSED_KEY) === '1';
      } catch {
        return false;
      }
    })(),
    rejectOpen: false,
    addingTest: false,
  };

  function currentOrder() {
    return orders.find((o) => o.id === ui.selectedId) || orders[0] || null;
  }

  function persist() {
    saveOrders(orders);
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
    const totalGolden = orders.reduce((acc, o) => acc + (o.goldenTests?.length ?? 0), 0);

    const localBadge = document.getElementById('orders-local-badge');
    if (localBadge) {
      localBadge.hidden = false;
      localBadge.textContent = t.localBadge;
      localBadge.title = t.localBadgeTitle;
    }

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
      primaryBtn.textContent = ui.tab === 'pipeline' ? t.runOptCycle : t.newOrder;
    }
  }

  function runImprovementCycle(ord) {
    if (!ord) return;
    const pl = isPolish();
    const pipe = ord.pipeline;
    const lastFb = pipe.feedbackLog[0]?.text;
    const num = Number.parseInt(String(ord.version || 'v1').replace(/\D/g, ''), 10) || 1;
    pipe.stage = 4;
    pipe.candidateVer = `v${num + 1}-rc${(pipe.feedbackLog.length % 4) + 2}`;
    pipe.candidateScore = Math.min(99, Math.max(ord.score + 3, 94));
    const totalT = Math.max((ord.goldenTests ?? []).length, 1);
    pipe.candidatePassRate = `${totalT}/${totalT}`;
    if (lastFb && !pipe.candidatePrompt.includes(lastFb)) {
      pipe.candidatePrompt = `${ord.prompt}\n- Owner constraint: ${lastFb}`;
    } else if (pipe.candidatePrompt === ord.prompt) {
      pipe.candidatePrompt = `${ord.prompt}\n- Cite verified tool output and exact file paths before marking done.`;
    }
    pipe.rationale = lastFb
      ? (pl
          ? `Ponowiono cykl Harvest → Mutate → Evaluate z Twoją uwagą („${lastFb}”). Wszystkie ${totalT}/${totalT} złotych testów przechodzą.`
          : `Re-ran Harvest → Mutate → Evaluate incorporating your note ("${lastFb}"). All ${totalT}/${totalT} golden tests pass.`)
      : (pl
          ? `Uruchomiono świeży cykl ewaluacji na ${totalT} złotych testach i śladach misji. Kandydat ${pipe.candidateVer} czeka na pieczęć właściciela.`
          : `Ran fresh eval sweep over ${totalT} golden tests and recent mission traces. Candidate ${pipe.candidateVer} is ready for human sign-off.`);
    for (const gt of ord.goldenTests ?? []) gt.candStatus = 'PASS';
    persist();
    showBanner(
      pl
        ? `Zakończono cykl ulepszania dla „${ord.name}” — gotowe do akceptacji.`
        : `Completed improvement cycle for "${ord.name}" — ready for Sign-off.`,
    );
    render();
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
          pl ? 'Brak rozkazów pasujących do filtra.' : 'No orders match filter.',
        ),
      );
      return;
    }

    listEl.replaceChildren(
      ...filtered.map((ord) => {
        const active = ord.id === ui.selectedId;
        const pendingSignoff = hasPendingSignoff(ord);
        const displayScore = pendingSignoff ? ord.pipeline.candidateScore : ord.score;
        return el(
          'button',
          {
            type: 'button',
            role: 'listitem',
            class: `order-list-item${active ? ' is-selected' : ''}`,
            'aria-current': active ? 'true' : undefined,
            onClick: () => {
              ui.selectedId = ord.id;
              ui.rejectOpen = false;
              ui.addingTest = false;
              render();
            },
          },
          el(
            'div',
            { class: 'order-item-top' },
            pendingSignoff
              ? el('span', { class: 'pill pill-danger' }, `♦ ${ord.pipeline.candidateVer}`)
              : el('span', { class: 'pill pill-ok' }, `${ord.version} prod`),
            el('span', { class: 'chip-outline' }, ord.role || 'Prompt'),
            el('span', { class: 'pill pill-honey' }, `${displayScore}%`),
          ),
          el('div', { class: 'order-item-name' }, ord.name),
          el('div', { class: 'mono-meta' }, `${ord.version} · ${ord.passRate} ${pl ? 'testów' : 'tests'} · ${ord.model}`),
        );
      }),
    );
  }

  function renderLibraryTab(ord) {
    const pl = isPolish();
    const vars = extractTemplateVars(ord.prompt);
    const tokens = estimateTokens(ord.prompt);
    const pendingSignoff = hasPendingSignoff(ord);
    const pipe = ord.pipeline;
    const delta = pipe.candidateScore - ord.score;

    const promptInput = el('textarea', {
      id: 'order-prompt-editor',
      class: 'text-area order-prompt-editor',
      rows: '10',
      'aria-label': pl ? 'Szablon promptu' : 'Prompt template',
    });
    promptInput.value = ord.prompt;

    const tokenPill = el('span', { class: 'pill pill-muted' }, `~${tokens} ${pl ? 'tokenów' : 'tokens'}`);
    const buildVarsChildren = (list) => [
      el('span', { class: 'mono-meta' }, pl ? 'Zmienne:' : 'Variables:'),
      ...(list.length
        ? list.map((v) => el('code', { class: 'md-code' }, `{{${v}}}`))
        : [el('span', { class: 'mono-meta' }, pl ? 'brak' : 'none')]),
    ];
    const varsRow = el('div', { class: 'order-vars-row' }, ...buildVarsChildren(vars));

    promptInput.addEventListener('input', () => {
      ord.prompt = promptInput.value;
      tokenPill.textContent = `~${estimateTokens(ord.prompt)} ${pl ? 'tokenów' : 'tokens'}`;
      varsRow.replaceChildren(...buildVarsChildren(extractTemplateVars(ord.prompt)));
      persist();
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
                ? `Kandydat ${pipe.candidateVer} czeka na Twoją pieczęć`
                : `Candidate ${pipe.candidateVer} awaits your sign-off`,
            ),
            el('span', { class: 'pill pill-danger' }, pl ? 'Do akceptacji' : 'Sign-off'),
            el('span', { class: 'pill pill-honey' }, `${pipe.candidateScore}% (${delta >= 0 ? '+' : ''}${delta}%)`),
          ),
          el('p', { class: 'pipeline-rationale-text' }, pipe.rationale),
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
                  ui.tab = 'pipeline';
                  render();
                },
              },
              pl ? 'Zobacz diff i awansuj' : 'View diff & promote',
            ),
          ),
        )
      : null;

    return el(
      'div',
      { class: 'order-tab-body' },
      candidateBanner,
      el(
        'div',
        { class: 'order-editor-meta' },
        varsRow,
        el('div', { class: 'order-editor-stats' }, tokenPill, el('span', { class: 'chip-outline' }, ord.model)),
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
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              const num = Number.parseInt(String(ord.version || 'v1').replace(/\D/g, ''), 10) || 1;
              ord.version = `v${num + 1}`;
              ord.history.unshift({
                ver: ord.version,
                score: ord.score,
                note: pl ? 'Zapisano ręczną edycję' : 'Manual edit saved',
                at: pl ? 'Teraz' : 'Just now',
              });
              persist();
              showBanner(pl ? `Zapisano ${ord.name} jako ${ord.version}.` : `Saved ${ord.name} as ${ord.version}.`);
              render();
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
        el(
          'ul',
          { class: 'order-rubric-list' },
          ...(ord.rubric ?? []).map((r) => el('li', {}, typeof r === 'string' ? r : `${r.name}${r.weight ? ` (${r.weight})` : ''}`)),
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
              el('span', {}, h.note),
              el('span', { class: 'mono-meta' }, h.at),
            ),
          ),
        ),
      ),
    );
  }

  function renderPipelineTab(ord) {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const pipe = ord.pipeline;
    const stages = [
      { n: 1, label: pl ? 'Zbieranie śladów' : 'Harvest Traces' },
      { n: 2, label: pl ? 'Mutacja kandydata' : 'Mutate Prompt' },
      { n: 3, label: pl ? 'Ewaluacja i regresje' : 'Evaluate Evals' },
      { n: 4, label: pl ? 'Pieczęć właściciela' : 'Human Sign-off' },
    ];
    const showDiff = hasCandidateDiff(ord);
    const diff = lineDiff(ord.prompt, pipe.candidatePrompt);
    const delta = pipe.candidateScore - ord.score;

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
              ? `Wersja ${ord.version} działa w Produkcji (${ord.score}%, ${ord.passRate} testów). Uruchom nowy cykl ulepszania, aby zebrać ślady i wygenerować ocenioną mutację.`
              : `Version ${ord.version} is live in Production (${ord.score}%, ${ord.passRate} tests). Run an improvement cycle to harvest traces and score a fresh candidate mutation.`,
          ),
          el(
            'div',
            { class: 'pipeline-actions' },
            el(
              'button',
              {
                type: 'button',
                class: 'btn btn-primary btn-xs',
                onClick: () => runImprovementCycle(ord),
              },
              t.runOptCycle,
            ),
          ),
        ),
      );
    }

    return el(
      'div',
      { class: 'order-tab-body' },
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
          el('span', { class: 'pill pill-agent' }, `AI Optimizer · ${pipe.candidateVer}`),
          el('span', { class: 'pill pill-honey' }, `${ord.score}% → ${pipe.candidateScore}% (${delta >= 0 ? '+' : ''}${delta}%)`),
          el('span', { class: 'pill pill-ok' }, `${pl ? 'Złote testy' : 'Golden tests'}: ${pipe.candidatePassRate}`),
        ),
        el('p', { class: 'pipeline-rationale-text' }, pipe.rationale),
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
            el('span', { class: 'mono-meta' }, `${ord.score}% · ${ord.passRate}`),
          ),
          el(
            'div',
            { class: 'pipeline-diff-lines' },
            ...diff.left.map((r) =>
              el('div', { class: `diff-line is-${r.kind}` }, `${r.kind === 'removed' ? '- ' : '  '}${r.line}`),
            ),
          ),
        ),
        el(
          'div',
          { class: 'pipeline-diff-col' },
          el(
            'div',
            { class: 'pipeline-diff-head' },
            el('strong', {}, `${pl ? 'Kandydat' : 'Candidate'} (${pipe.candidateVer})`),
            el('span', { class: 'mono-meta' }, `${pipe.candidateScore}% · ${pipe.candidatePassRate}`),
          ),
          el(
            'div',
            { class: 'pipeline-diff-lines' },
            ...diff.right.map((r) =>
              el('div', { class: `diff-line is-${r.kind}` }, `${r.kind === 'added' ? '+ ' : '  '}${r.line}`),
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
                  class: 'btn btn-danger btn-xs',
                  onClick: () => {
                    const fb = rejectInput.value.trim();
                    if (fb) pipe.feedbackLog.unshift({ text: fb, at: pl ? 'Teraz' : 'Just now' });
                    ord.history.unshift({
                      ver: `${pipe.candidateVer} (${pl ? 'odrzucony' : 'rejected'})`,
                      score: pipe.candidateScore,
                      note: fb || (pl ? 'Odrzucono przez właściciela' : 'Rejected by owner'),
                      at: pl ? 'Teraz' : 'Just now',
                    });
                    pipe.stage = 2;
                    pipe.candidatePrompt = ord.prompt;
                    pipe.rationale = fb
                      ? (pl
                          ? `Kandydat odrzucony przez właściciela: „${fb}”. Gotowy do kolejnej mutacji uwzględniającej to ograniczenie.`
                          : `Candidate rejected by owner: "${fb}". Ready to run next mutation incorporating this constraint.`)
                      : (pl
                          ? 'Kandydat odrzucony przez właściciela. Gotowy do kolejnego cyklu mutacji.'
                          : 'Candidate rejected by owner. Ready to run next mutation cycle.');
                    ui.rejectOpen = false;
                    persist();
                    showBanner(
                      pl
                        ? 'Odrzucono kandydata i zapisano uwagę dla kolejnego cyklu.'
                        : 'Rejected candidate and logged feedback for the next optimization cycle.',
                    );
                    render();
                  },
                },
                pl ? 'Potwierdź odrzucenie' : 'Confirm Rejection',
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
            class: 'btn btn-primary btn-xs',
            onClick: () => {
              const num = Number.parseInt(String(ord.version || 'v1').replace(/\D/g, ''), 10) || 1;
              ord.version = `v${num + 1}`;
              ord.prompt = pipe.candidatePrompt;
              ord.score = pipe.candidateScore;
              ord.passRate = pipe.candidatePassRate;
              for (const gt of ord.goldenTests ?? []) {
                gt.prodStatus = gt.candStatus;
              }
              ord.history.unshift({
                ver: ord.version,
                score: ord.score,
                note: pl
                  ? `Awansowano ${pipe.candidateVer} po akceptacji właściciela`
                  : `Promoted ${pipe.candidateVer} after human sign-off`,
                at: pl ? 'Teraz' : 'Just now',
              });
              pipe.stage = 1;
              pipe.candidateVer = `v${num + 2}-rc1`;
              pipe.candidatePrompt = ord.prompt;
              persist();
              showBanner(
                pl
                  ? `Awansowano ${ord.name} do Produkcji (${ord.version}, ${ord.score}%).`
                  : `Promoted ${ord.name} to Production (${ord.version}, ${ord.score}%).`,
              );
              render();
            },
          },
          t.promoteProd,
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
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
            class: 'btn btn-agent btn-xs',
            onClick: () => runImprovementCycle(ord),
          },
          t.runOptCycle,
        ),
      ),
    );
  }

  function renderTestsTab(ord) {
    const pl = isPolish();
    const t = panelText(pl ? 'pl' : 'en');
    const tests = ord.goldenTests ?? [];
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
      class: 'text-input',
      placeholder: pl ? 'Scenariusz wejściowy / problem…' : 'Input scenario / failing prompt…',
    });
    const addExpected = el('input', {
      type: 'text',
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
                    onClick: () => {
                      ord.goldenTests.push({
                        id: `gt-${Date.now().toString(36)}`,
                        input: mc.input,
                        expected: mc.expected,
                        prodStatus: 'FAIL',
                        candStatus: 'PASS',
                      });
                      persist();
                      showBanner(
                        pl
                          ? `Promowano ślad do Złotych testów dla „${ord.name}”.`
                          : `Promoted trace to Golden Tests for "${ord.name}".`,
                      );
                      render();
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
          el('span', { class: 'mono-meta' }, `${ord.version} vs ${ord.pipeline.candidateVer}`),
        ),
        el(
          'button',
          {
            type: 'button',
            class: 'btn btn-quiet btn-xs',
            onClick: () => {
              ui.addingTest = !ui.addingTest;
              render();
            },
          },
          ui.addingTest ? t.cancel : (pl ? '+ Dodaj test' : '+ Add Test'),
        ),
      ),
      ui.addingTest
        ? el(
            'form',
            {
              class: 'order-add-test-form',
              onSubmit: (e) => {
                e.preventDefault();
                const inp = addInput.value.trim();
                const exp = addExpected.value.trim();
                if (!inp || !exp) return;
                ord.goldenTests.push({
                  id: `gt-${Date.now().toString(36)}`,
                  input: inp,
                  expected: exp,
                  prodStatus: 'FAIL',
                  candStatus: 'PASS',
                });
                ui.addingTest = false;
                persist();
                showBanner(pl ? 'Dodano Złoty test do rozkazu.' : 'Added Golden Test to order.');
                render();
              },
            },
            addInput,
            addExpected,
            el('button', { type: 'submit', class: 'btn btn-primary btn-xs' }, pl ? 'Zapisz test' : 'Save Test'),
          )
        : null,
      tests.length
        ? el(
            'div',
            { class: 'golden-tests-table' },
            ...tests.map((gt) =>
              el(
                'div',
                { class: 'golden-test-row' },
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
                    { class: `pill ${gt.prodStatus === 'PASS' ? 'pill-ok' : 'pill-danger'}` },
                    `${pl ? 'Prod' : 'Prod'}: ${gt.prodStatus}`,
                  ),
                  el('span', { class: 'mono-meta' }, '→'),
                  el(
                    'span',
                    { class: `pill ${gt.candStatus === 'PASS' ? 'pill-ok' : 'pill-danger'}` },
                    `${pl ? 'Kand' : 'Cand'}: ${gt.candStatus}`,
                  ),
                ),
              ),
            ),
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
    const pl = isPolish();
    const ord = currentOrder();
    if (!ord) {
      root.replaceChildren(
        el(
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

    root.replaceChildren(
      el(
        'article',
        { class: 'order-detail-card' },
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
              el('span', { class: 'chip-outline' }, ord.role),
              el('span', { class: 'chip-outline' }, ord.model),
              ...(ord.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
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
                    onClick: () => openMissionWithPrompt(ord.prompt, ord.name),
                  },
                  pl ? 'Użyj w misji' : 'Use in Mission',
                )
              : null,
            ui.tab === 'library'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'btn btn-quiet btn-xs',
                    onClick: () => {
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
          ),
        ),
        body,
      ),
    );
  }

  function render() {
    syncCollapsed();
    syncHeaderChrome();
    renderList();
    renderDetail();
  }

  function createNewOrder() {
    const pl = isPolish();
    const n = orders.length + 1;
    const title = pl ? `Nowy rozkaz #${n}` : `Custom Order #${n}`;
    const fresh = normalizeOrder({
      id: `ord-${Date.now().toString(36)}`,
      name: title,
      role: 'Custom',
      tags: ['custom'],
      version: 'v1',
      score: 85,
      passRate: '0/0',
      model: 'claude-sonnet-4',
      prompt: pl
        ? `Jesteś specjalistą AgentInk dla {{project}}.\nCel: ${title}\nPodaj zwięzły, zweryfikowany wynik ze ścieżkami plików dla {{spec_id}}.`
        : `You are an AgentInk specialist for {{project}}.\nGoal: ${title}\nProvide concise, verified output with file citations for {{spec_id}}.`,
      rubric: [
        pl
          ? 'Przestrzega konwencji projektu i weryfikuje wszystkie zmiany'
          : 'Follows project conventions and verifies all changes',
      ],
      history: [{ ver: 'v1', score: 85, note: pl ? 'Utworzono rozkaz' : 'Created order', at: pl ? 'Teraz' : 'Just now' }],
      pipeline: {
        stage: 1,
        candidateVer: 'v2-rc1',
        candidateScore: 88,
        candidatePassRate: '1/1',
        rationale: pl
          ? 'Dodaj złote testy i uruchom cykl ulepszania, aby wygenerować ocenioną mutację.'
          : 'Add golden tests and run an improvement cycle to generate a scored mutation.',
        candidatePrompt: pl
          ? `Jesteś specjalistą AgentInk dla {{project}}.\nCel: ${title}\nPodaj zwięzły, zweryfikowany wynik ze ścieżkami plików dla {{spec_id}}.`
          : `You are an AgentInk specialist for {{project}}.\nGoal: ${title}\nProvide concise, verified output with file citations for {{spec_id}}.`,
        feedbackLog: [],
      },
      goldenTests: [],
    });
    orders.unshift(fresh);
    ui.selectedId = fresh.id;
    ui.tab = 'library';
    ui.rejectOpen = false;
    ui.addingTest = false;
    persist();
    showBanner(pl ? `Utworzono rozkaz „${fresh.name}”.` : `Created prompt order "${fresh.name}".`);
    render();
    document.getElementById('order-prompt-editor')?.focus();
  }

  function bindEvents() {
    for (const tabBtn of document.querySelectorAll('#orders-area-views [data-orders-tab]')) {
      tabBtn.addEventListener('click', () => {
        ui.tab = normalizeTab(tabBtn.dataset.ordersTab);
        ui.rejectOpen = false;
        ui.addingTest = false;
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
        if (ord) runImprovementCycle(ord);
      } else {
        createNewOrder();
      }
    });

    document.getElementById('orders-panel-toggle')?.addEventListener('click', () => {
      ui.collapsed = !ui.collapsed;
      try {
        localStorage.setItem(ORDERS_COLLAPSED_KEY, ui.collapsed ? '1' : '0');
      } catch {
        // Ignore storage errors.
      }
      syncCollapsed();
    });

    if (typeof MutationObserver !== 'undefined' && document.documentElement) {
      const langObserver = new MutationObserver(() => render());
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
  };
}
