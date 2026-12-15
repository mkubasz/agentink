const COLUMNS = ['Backlog', 'Analyst', 'Researcher', 'Architect', 'Developer', 'QA', 'Done'];

const state = {
  view: 'inbox',
  project: '',
  inboxStatus: 'pending',
  groupBy: 'spec',
  kanbanPlan: '',
  kanbanArea: '',
  includeArchived: false,
  projects: [],
  inbox: [],
  specs: [],
  allAreas: new Set(),
  plans: [],
  activeQuestion: null,
  activeSpec: null,
};

const el = (tag, attrs = {}, ...children) => {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') node.className = v;
    else if (k === 'dataset') Object.assign(node.dataset, v);
    else if (k.startsWith('on') && typeof v === 'function') node.addEventListener(k.slice(2).toLowerCase(), v);
    else if (k === 'checked' || k === 'disabled' || k === 'selected' || k === 'required') node[k] = Boolean(v);
    else node.setAttribute(k, String(v));
  }
  for (const child of children) {
    if (child === null || child === undefined || child === false) continue;
    node.append(typeof child === 'string' ? document.createTextNode(child) : child);
  }
  return node;
};

async function apiFetch(path, options = {}) {
  const signal = AbortSignal.timeout(10_000);
  const res = await fetch(path, { ...options, signal });
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const body = await res.json();
      if (body?.error) msg = body.error;
    } catch {
      // keep status text
    }
    const err = new Error(msg);
    err.status = res.status;
    throw err;
  }
  return res.json();
}

function showBanner(msg) {
  const b = document.getElementById('status-banner');
  if (!msg) {
    b.hidden = true;
    b.replaceChildren();
    return;
  }
  b.textContent = msg;
  b.hidden = false;
}

const INLINE_MD_RE = /`([^`\n]+)`|\*\*([^*\n]+(?:\*(?!\*)[^*\n]*)*)\*\*|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(?<!\w)_([^_\n]+)_(?!\w)|\*([^*\n]+)\*/g;

function renderInlineMarkdown(text, depth = 0) {
  const input = String(text ?? '');
  if (depth > 3) return [document.createTextNode(input)];
  const nodes = [];
  let lastIndex = 0;

  for (const match of input.matchAll(INLINE_MD_RE)) {
    const idx = match.index ?? 0;
    if (idx > lastIndex) {
      nodes.push(document.createTextNode(input.slice(lastIndex, idx)));
    }

    if (match[1] !== undefined) {
      nodes.push(el('code', { class: 'md-code' }, match[1]));
    } else if (match[2] !== undefined) {
      nodes.push(el('strong', {}, ...renderInlineMarkdown(match[2], depth + 1)));
    } else if (match[3] !== undefined && match[4] !== undefined) {
      nodes.push(
        el(
          'a',
          { class: 'md-link', href: match[4], target: '_blank', rel: 'noopener noreferrer' },
          ...renderInlineMarkdown(match[3], depth + 1),
        ),
      );
    } else if (match[5] !== undefined) {
      nodes.push(el('em', {}, ...renderInlineMarkdown(match[5], depth + 1)));
    } else if (match[6] !== undefined) {
      nodes.push(el('em', {}, ...renderInlineMarkdown(match[6], depth + 1)));
    }

    lastIndex = idx + match[0].length;
  }

  if (lastIndex < input.length) {
    nodes.push(document.createTextNode(input.slice(lastIndex)));
  }

  return nodes;
}

function renderMarkdown(text) {
  const raw = String(text ?? '').replaceAll('\r\n', '\n').trim();
  if (!raw) return [];

  const lines = raw.split('\n');
  const blocks = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i += 1;
      continue;
    }

    if (line.trimStart().startsWith('```')) {
      const codeLines = [];
      i += 1;
      while (i < lines.length && !lines[i].trimStart().startsWith('```')) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length) i += 1;
      blocks.push(el('pre', { class: 'md-pre' }, el('code', {}, codeLines.join('\n'))));
      continue;
    }

    const headingMatch = line.match(/^#{1,4}\s+(.+)$/);
    if (headingMatch) {
      blocks.push(el('h3', { class: 'md-h' }, ...renderInlineMarkdown(headingMatch[1].trim())));
      i += 1;
      continue;
    }

    if (line.startsWith('> ')) {
      const quoteLines = [];
      while (i < lines.length && lines[i].startsWith('> ')) {
        quoteLines.push(lines[i].slice(2));
        i += 1;
      }
      blocks.push(el('blockquote', { class: 'md-quote' }, ...renderInlineMarkdown(quoteLines.join(' '))));
      continue;
    }

    if (/^\s*[-*]\s+/.test(line)) {
      const items = [];
      while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*[-*]\s+/, '');
        items.push(el('li', {}, ...renderInlineMarkdown(itemText)));
        i += 1;
      }
      blocks.push(el('ul', { class: 'md-list' }, ...items));
      continue;
    }

    if (/^\s*\d+\.\s+/.test(line)) {
      const items = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        const itemText = lines[i].replace(/^\s*\d+\.\s+/, '');
        items.push(el('li', {}, ...renderInlineMarkdown(itemText)));
        i += 1;
      }
      blocks.push(el('ol', { class: 'md-list' }, ...items));
      continue;
    }

    const paraLines = [];
    while (
      i < lines.length &&
      lines[i].trim() &&
      !lines[i].trimStart().startsWith('```') &&
      !/^#{1,4}\s+/.test(lines[i]) &&
      !lines[i].startsWith('> ') &&
      !/^\s*[-*]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i])
    ) {
      paraLines.push(lines[i].trim());
      i += 1;
    }
    blocks.push(el('p', { class: 'md-p' }, ...renderInlineMarkdown(paraLines.join(' '))));
  }

  return blocks;
}

function visibleSpecTags(tags) {
  return (tags ?? []).filter(
    (t) =>
      t &&
      !t.startsWith('spec/') &&
      !t.startsWith('step/') &&
      !t.startsWith('status/') &&
      !t.startsWith('branch/'),
  );
}

function groupItems(items, keyFn) {
  if (typeof Object.groupBy === 'function') {
    return Object.groupBy(items, keyFn);
  }
  const acc = Object.create(null);
  for (const item of items) {
    const k = String(keyFn(item));
    (acc[k] ??= []).push(item);
  }
  return acc;
}

async function refreshAll() {
  try {
    const inboxParams = new URLSearchParams({ status: state.inboxStatus });
    if (state.project) inboxParams.set('project', state.project);

    const specParams = new URLSearchParams();
    if (state.project) specParams.set('project', state.project);
    if (state.kanbanPlan) specParams.set('plan_id', state.kanbanPlan);
    if (state.kanbanArea) specParams.set('area', state.kanbanArea);
    if (state.includeArchived) specParams.set('include_archived', 'true');

    const planParams = new URLSearchParams();
    if (state.project) planParams.set('project', state.project);

    const [status, projects, inbox, specs, plans] = await Promise.all([
      apiFetch('/v1/status'),
      apiFetch('/v1/projects'),
      apiFetch(`/v1/inbox?${inboxParams}`),
      apiFetch(`/v1/specs?${specParams}`),
      apiFetch(`/v1/plans?${planParams}`),
    ]);

    state.projects = projects ?? [];
    state.inbox = inbox ?? [];
    state.specs = specs ?? [];
    for (const s of state.specs) {
      if (s.area) state.allAreas.add(s.area);
    }
    state.plans = plans ?? [];

    document.getElementById('nav-open-count').textContent = String(status.open_questions ?? 0);
    renderFilterOptions();
    renderInbox();
    renderKanban();
    renderPlans();
    showBanner('');
  } catch (err) {
    showBanner(`Hub sync error: ${err.message}`);
  }
}

function renderFilterOptions() {
  const projSel = document.getElementById('project-filter');
  const prevProj = state.project;
  projSel.replaceChildren(
    el('option', { value: '' }, 'All projects'),
    ...state.projects.map((p) => el('option', { value: p.slug, selected: p.slug === prevProj }, `${p.name} (${p.slug})`)),
  );

  const planSel = document.getElementById('kanban-plan-filter');
  planSel.replaceChildren(
    el('option', { value: '' }, 'All plans'),
    ...state.plans.map((pl) => el('option', { value: pl.id, selected: pl.id === state.kanbanPlan }, pl.title || pl.id)),
  );

  const areas = [...state.allAreas].toSorted();
  const areaSel = document.getElementById('kanban-area-filter');
  areaSel.replaceChildren(
    el('option', { value: '' }, 'All areas'),
    ...areas.map((a) => el('option', { value: a, selected: a === state.kanbanArea }, a)),
  );
}

function renderInbox() {
  const root = document.getElementById('inbox-sections');
  if (!state.inbox.length) {
    root.replaceChildren(el('div', { class: 'empty-state' }, 'No questions in this view.'));
    return;
  }

  const keyFor = (row) => {
    switch (state.groupBy) {
      case 'spec':
        return row.spec_id ? `Spec ${row.spec_id}` : 'General / No spec';
      case 'area':
        return row.area ? `Area: ${row.area}` : 'General area';
      case 'plan':
        return row.plan_id ? `Plan: ${row.plan_id}` : 'Unplanned / Ad-hoc';
      case 'project':
        return `Project: ${row.project}`;
      default:
        return 'All Questions';
    }
  };

  const grouped = groupItems(state.inbox, keyFor);
  const sections = Object.entries(grouped).map(([heading, rows]) =>
    el(
      'section',
      { class: 'inbox-group' },
      el(
        'div',
        { class: 'inbox-group-header' },
        el('h2', { class: 'inbox-group-title' }, heading),
        el('span', { class: 'pill' }, String(rows.length)),
      ),
      ...rows.map((row) =>
        el(
          'button',
          {
            type: 'button',
            class: `inbox-row${row.critical ? ' is-critical' : ''}`,
            onClick: () => openQuestionDialog(row.question_id),
          },
          el(
            'div',
            {},
            el('span', { class: 'inbox-row-title' }, ...renderInlineMarkdown(row.title)),
            el(
              'div',
              { class: 'inbox-row-meta' },
              el('span', { class: 'pill' }, row.kind),
              row.critical ? el('span', { class: 'pill pill-critical' }, 'CRITICAL') : null,
              row.spec_id ? el('span', { class: 'pill pill-agent' }, row.spec_id) : null,
              row.area ? el('span', { class: 'pill' }, row.area) : null,
              row.plan_id ? el('span', { class: 'pill' }, row.plan_id) : null,
              ...(row.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
              el('span', { class: 'mono-meta' }, `${row.project} · ${row.status}`),
            ),
          ),
          el('span', { class: 'pill' }, row.status === 'confirmed' || row.status === 'delivered' ? 'View' : 'Answer'),
        ),
      ),
    ),
  );

  root.replaceChildren(...sections);
}

function renderKanban() {
  const board = document.getElementById('kanban-board');
  const byCol = groupItems(state.specs, (s) => s.column || 'Backlog');

  const cols = COLUMNS.map((col) => {
    const cards = byCol[col] ?? [];
    const colNode = el(
      'section',
      {
        class: 'kanban-col',
        dataset: { column: col },
        onDragover: (e) => {
          e.preventDefault();
          colNode.classList.add('is-drop-target');
        },
        onDragleave: () => colNode.classList.remove('is-drop-target'),
        onDrop: async (e) => {
          e.preventDefault();
          colNode.classList.remove('is-drop-target');
          const raw = e.dataTransfer?.getData('application/json');
          if (!raw) return;
          try {
            const payload = JSON.parse(raw);
            if (payload.column === col) return;
            await apiFetch(`/v1/projects/${encodeURIComponent(payload.project)}/specs/${encodeURIComponent(payload.id)}/move`, {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ spec_hash: payload.spec_hash, column: col }),
            });
            await refreshAll();
          } catch (err) {
            showBanner(`Could not move card: ${err.message}`);
            await refreshAll();
          }
        },
      },
      el(
        'div',
        { class: 'kanban-col-head' },
        el('h2', { class: 'kanban-col-title' }, col),
        el('span', { class: 'pill' }, String(cards.length)),
      ),
      ...cards.map((sp) => {
        const card = el(
          'button',
          {
            type: 'button',
            class: 'spec-card',
            draggable: 'true',
            onClick: () => openSpecDialog(sp.project, sp.id),
            onDragstart: (e) => {
              e.dataTransfer?.setData(
                'application/json',
                JSON.stringify({ project: sp.project, id: sp.id, spec_hash: sp.spec_hash, column: sp.column }),
              );
            },
          },
          el(
            'div',
            { class: 'spec-card-top' },
            el('span', { class: 'spec-card-id' }, sp.id),
            sp.status === 'blocked' ? el('span', { class: 'pill pill-blocked' }, 'blocked') : null,
          ),
          el('div', { class: 'spec-card-title' }, ...renderInlineMarkdown(sp.title)),
          sp.summary ? el('p', { class: 'spec-card-summary' }, ...renderInlineMarkdown(sp.summary)) : null,
          el(
            'div',
            { class: 'spec-card-foot' },
            sp.tasks_total > 0 ? el('span', { class: 'pill' }, `${sp.tasks_done}/${sp.tasks_total}`) : null,
            sp.open_questions > 0 ? el('span', { class: 'pill pill-critical' }, `${sp.open_questions} Q`) : null,
            sp.level ? el('span', { class: 'mono-meta' }, sp.level) : null,
            sp.area ? el('span', { class: 'pill' }, sp.area) : null,
            ...visibleSpecTags(sp.tags)
              .slice(0, 3)
              .map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
          ),
        );
        return card;
      }),
    );
    return colNode;
  });

  board.replaceChildren(...cols);
}

function renderPlans() {
  const root = document.getElementById('plans-list');
  if (!state.plans.length) {
    root.replaceChildren(el('div', { class: 'empty-state' }, 'No base plans with <!-- spec-queue --> found yet.'));
    return;
  }

  const cards = state.plans.map((pl) =>
    el(
      'article',
      { class: 'plan-card' },
      el(
        'div',
        { class: 'plan-head' },
        el('h2', { class: 'plan-title' }, pl.title || pl.id),
        el('span', { class: 'mono-meta' }, `${pl.done_count}/${pl.total_count} done · ${pl.project}`),
      ),
      el('progress', { class: 'plan-progress', max: Math.max(pl.total_count, 1), value: pl.done_count }),
      el(
        'ol',
        { class: 'plan-queue' },
        ...(pl.items ?? []).map((it) =>
          el(
            'li',
            { class: 'plan-item' },
            it.spec_id && it.status !== 'unopened'
              ? el(
                  'button',
                  {
                    type: 'button',
                    class: 'plan-item-btn',
                    onClick: () => openSpecDialog(pl.project, it.spec_id),
                  },
                  ...renderInlineMarkdown(`${it.ord}. ${it.spec_id} — ${it.title}`),
                )
              : el('span', {}, ...renderInlineMarkdown(`${it.ord}. ${it.spec_id ? `${it.spec_id} — ` : ''}${it.title}`)),
            el(
              'span',
              { class: `pill${it.status === 'done' ? ' pill-rec' : it.status === 'blocked' ? ' pill-blocked' : ''}` },
              it.column || it.status,
            ),
          ),
        ),
      ),
    ),
  );

  root.replaceChildren(...cards);
}

async function openQuestionDialog(id) {
  const dialog = document.getElementById('question-dialog');
  const errBox = document.getElementById('q-form-error');
  errBox.hidden = true;

  try {
    const q = await apiFetch(`/v1/questions/${encodeURIComponent(id)}`);
    state.activeQuestion = q;
    const raw = q.question ?? {};

    document.getElementById('q-dialog-title').replaceChildren(...renderInlineMarkdown(q.title));
    document.getElementById('q-dialog-meta').replaceChildren(
      el('span', { class: 'pill' }, q.kind),
      q.spec_id ? el('span', { class: 'pill pill-agent' }, q.spec_id) : null,
      q.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${q.plan_id}`) : null,
      q.area ? el('span', { class: 'pill' }, q.area) : null,
      ...(q.tags ?? []).map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
      el('span', { class: 'mono-meta' }, `${q.project} · rev ${q.rev || 1} · ${q.status}`),
    );
    document.getElementById('q-dialog-critical').hidden = !q.critical;

    const bodyRoot = document.getElementById('q-dialog-body');
    const bodyNodes = [];
    if (raw.body) {
      bodyNodes.push(el('div', { class: 'md-prose' }, ...renderMarkdown(raw.body)));
    }
    const isAnswered = q.status === 'confirmed' || q.status === 'delivered';
    if (isAnswered) {
      bodyNodes.push(
        el(
          'div',
          { class: 'confirmed-box' },
          el('div', { class: 'field-label' }, 'Confirmed Answer'),
          el('div', { class: 'md-prose' }, ...renderMarkdown(q.words || '(empty)')),
        ),
      );
    }
    bodyRoot.replaceChildren(...bodyNodes);

    const form = document.getElementById('q-answer-form');
    const controls = document.getElementById('q-form-controls');
    if (isAnswered) {
      form.hidden = true;
      controls.replaceChildren();
    } else {
      form.hidden = false;
      controls.replaceChildren(...buildQuestionControls(q, raw));
    }

    if (!dialog.open) dialog.showModal();
  } catch (err) {
    showBanner(`Could not open question: ${err.message}`);
  }
}

function buildQuestionControls(q, raw) {
  const nodes = [];

  if (q.critical || q.kind === 'stamp') {
    nodes.push(
      el(
        'fieldset',
        { class: 'stamp-group' },
        el('legend', { class: 'field-label' }, q.critical ? 'Required Critical Stamp' : 'Decision Stamp'),
        el(
          'label',
          { class: 'stamp-choice' },
          el('input', { type: 'radio', name: 'stamp', value: 'true', required: q.critical }),
          el('span', {}, 'Approve (Yes)'),
        ),
        el(
          'label',
          { class: 'stamp-choice is-deny' },
          el('input', { type: 'radio', name: 'stamp', value: 'false', required: q.critical }),
          el('span', {}, 'Reject (No)'),
        ),
      ),
    );
  }

  if (Array.isArray(raw.options) && raw.options.length > 0) {
    for (const opt of raw.options) {
      nodes.push(
        el(
          'label',
          { class: `option-card${opt.recommended ? ' is-recommended' : ''}` },
          el('input', { type: 'radio', name: 'choice', value: opt.key, checked: Boolean(opt.recommended) }),
          el(
            'div',
            {},
            el(
              'div',
              {},
              el('span', { class: 'option-key' }, `${opt.key}. `),
              el('strong', {}, ...renderInlineMarkdown(opt.label)),
              ' ',
              opt.recommended ? el('span', { class: 'pill pill-rec' }, 'recommended') : null,
            ),
            opt.why ? el('div', { class: 'mono-meta' }, ...renderInlineMarkdown(opt.why)) : null,
            opt.cost ? el('div', { class: 'mono-meta' }, 'Cost: ', ...renderInlineMarkdown(opt.cost)) : null,
          ),
        ),
      );
    }
  }

  if (Array.isArray(raw.items) && raw.items.length > 0) {
    for (const it of raw.items) {
      nodes.push(
        el(
          'label',
          { class: 'option-card' },
          el('input', { type: 'checkbox', name: 'item', value: it.id, checked: true }),
          el(
            'div',
            {},
            el('strong', {}, `${it.id}${it.severity ? ` [${it.severity}]` : ''}: `),
            el('span', {}, ...renderInlineMarkdown(it.text)),
          ),
        ),
      );
    }
  }

  nodes.push(
    el('label', { for: 'q-note-input', class: 'field-label' }, 'Note / owner words'),
    el('textarea', {
      id: 'q-note-input',
      class: 'text-area',
      placeholder: 'Optional rationale or free-text answer...',
      maxlength: '3500',
    }),
  );

  return nodes;
}

async function submitQuestionAnswer(event) {
  event.preventDefault();
  const q = state.activeQuestion;
  if (!q) return;

  const errBox = document.getElementById('q-form-error');
  errBox.hidden = true;

  const form = event.currentTarget;
  const fields = {};
  const wordParts = [];

  const stampInput = form.querySelector('input[name="stamp"]:checked');
  if (q.critical && !stampInput) {
    errBox.textContent = 'Select Approve or Reject stamp before submitting a critical question.';
    errBox.hidden = false;
    return;
  }
  if (stampInput) {
    const approved = stampInput.value === 'true';
    fields.stamp = { kind: 'stamp', value: approved, confidence: 1, confirmed: true };
    wordParts.push(approved ? 'Approved' : 'Rejected');
  }

  const choiceInput = form.querySelector('input[name="choice"]:checked');
  if (choiceInput) {
    fields.choice = { kind: 'choice', value: choiceInput.value, confidence: 1, confirmed: true };
    wordParts.push(choiceInput.value);
  }

  const itemInputs = [...form.querySelectorAll('input[name="item"]')];
  if (itemInputs.length > 0) {
    const accepted = [];
    for (const inp of itemInputs) {
      fields[`item_${inp.value}`] = { kind: 'check', value: inp.checked, confidence: 1, confirmed: true };
      if (inp.checked) accepted.push(inp.value);
    }
    wordParts.push(accepted.length ? `Accepted: ${accepted.join(', ')}` : 'None accepted');
  }

  const note = document.getElementById('q-note-input')?.value.trim() ?? '';
  if (note) {
    fields.note = { kind: 'text', value: note, confidence: 1, confirmed: true };
    wordParts.push(note);
  }

  const words = wordParts.join(' — ').trim();
  if (!words) {
    errBox.textContent = 'Select an option or enter an answer note.';
    errBox.hidden = false;
    return;
  }

  try {
    await apiFetch(`/v1/questions/${encodeURIComponent(q.question_id)}/answer`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        question_rev: q.rev || 1,
        fields,
        words,
        actor: 'owner',
      }),
    });
    document.getElementById('question-dialog').close();
    await refreshAll();
    const specDialog = document.getElementById('spec-dialog');
    if (specDialog.open && state.activeSpec) {
      const fresh = await apiFetch(
        `/v1/projects/${encodeURIComponent(state.activeSpec.project)}/specs/${encodeURIComponent(state.activeSpec.id)}`,
      );
      state.activeSpec = fresh;
      renderSpecDialog(fresh);
    }
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  }
}

async function openSpecDialog(project, id) {
  const dialog = document.getElementById('spec-dialog');
  const errBox = document.getElementById('s-action-error');
  errBox.hidden = true;

  try {
    const detail = await apiFetch(`/v1/projects/${encodeURIComponent(project)}/specs/${encodeURIComponent(id)}`);
    state.activeSpec = detail;
    renderSpecDialog(detail);
    // Keep Agent Context collapsed by default for clean human-first reading.
    document.getElementById('s-agent-context').open = false;
    if (!dialog.open) dialog.showModal();
  } catch (err) {
    showBanner(`Could not open spec ${id}: ${err.message}`);
  }
}

function renderSpecDialog(d) {
  document.getElementById('s-dialog-title').replaceChildren(...renderInlineMarkdown(`${d.id} — ${d.title}`));
  const displayTags = [...new Set([...visibleSpecTags(d.tags), ...(d.agent_context?.project_tags ?? [])])];
  document.getElementById('s-dialog-meta').replaceChildren(
    el('span', { class: 'pill pill-rec' }, d.column),
    el('span', { class: `pill${d.status === 'blocked' ? ' pill-blocked' : ''}` }, d.status),
    d.level ? el('span', { class: 'pill' }, d.level) : null,
    d.plan_id ? el('span', { class: 'pill pill-agent' }, `plan:${d.plan_id}`) : null,
    d.area ? el('span', { class: 'pill' }, d.area) : null,
    ...displayTags.map((t) => el('span', { class: 'pill pill-tag' }, `#${t}`)),
    el('span', { class: 'mono-meta' }, `${d.project}${d.branch ? ` · ${d.branch}` : ''}`),
  );

  const summaryRoot = document.getElementById('s-dialog-summary');
  if (d.summary) {
    summaryRoot.replaceChildren(...renderMarkdown(d.summary));
  } else {
    summaryRoot.replaceChildren(el('p', { class: 'md-p mono-meta' }, 'No summary written yet.'));
  }

  const colSel = document.getElementById('s-move-column');
  colSel.replaceChildren(...COLUMNS.map((c) => el('option', { value: c, selected: c === d.column }, c)));
  syncStatusOptionsForColumn(d.column, d.status || 'doing');
  document.getElementById('s-move-note').value = '';
  document.getElementById('s-log-msg').value = '';

  const qRoot = document.getElementById('s-dialog-questions');
  const openQs = (d.questions ?? []).filter((q) => q.status !== 'confirmed' && q.status !== 'delivered');
  if (!openQs.length) {
    qRoot.replaceChildren(el('span', { class: 'mono-meta' }, 'No open questions for this spec.'));
  } else {
    qRoot.replaceChildren(
      ...openQs.map((q) =>
        el(
          'button',
          {
            type: 'button',
            class: `inbox-row${q.critical ? ' is-critical' : ''}`,
            onClick: () => openQuestionDialog(q.question_id),
          },
          el('span', {}, q.title),
          el('span', { class: 'pill' }, 'Answer'),
        ),
      ),
    );
  }

  document.getElementById('s-tasks-progress').textContent =
    d.tasks_total > 0 ? `(${d.tasks_done}/${d.tasks_total})` : '';
  const tasksRoot = document.getElementById('s-dialog-tasks');
  if (!d.tasks?.length) {
    tasksRoot.replaceChildren(el('li', { class: 'mono-meta' }, 'No plan tasks listed yet.'));
  } else {
    tasksRoot.replaceChildren(
      ...d.tasks.map((t) =>
        el(
          'li',
          { class: `task-row${t.done ? ' is-done' : ''}` },
          el('span', { class: 'mono-meta' }, t.done ? '[x]' : '[ ]'),
          el('span', {}, `${t.index}. `, ...renderInlineMarkdown(t.text)),
        ),
      ),
    );
  }

  const ctx = d.agent_context ?? {};
  const fmLines = Object.entries(ctx.frontmatter ?? {})
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
  const logText = (ctx.log_lines ?? []).map((l) => `- ${l}`).join('\n');

  document.getElementById('s-agent-body').replaceChildren(
    el('div', { class: 'mono-meta' }, `Path: ${ctx.path || d.path}`),
    el('div', { class: 'mono-meta' }, `Hash: ${ctx.spec_hash || d.spec_hash}`),
    ctx.project_type || ctx.project_tags?.length
      ? el('div', { class: 'mono-meta' }, `Project profile: type=${ctx.project_type || '-'} tags=${(ctx.project_tags ?? []).join(', ') || '-'}`)
      : null,
    fmLines ? el('div', {}, el('div', { class: 'field-label' }, 'Frontmatter'), el('pre', { class: 'agent-pre' }, fmLines)) : null,
    logText ? el('div', {}, el('div', { class: 'field-label' }, 'Recent Log'), el('pre', { class: 'agent-pre' }, logText)) : null,
    el('div', {}, el('div', { class: 'field-label' }, 'Raw Markdown'), el('pre', { class: 'agent-pre' }, ctx.raw_markdown || '')),
  );
}

function syncStatusOptionsForColumn(column, preferredStatus) {
  const sel = document.getElementById('s-move-status');
  const allowed =
    column === 'Backlog' ? ['todo'] : column === 'Done' ? ['done'] : ['doing', 'blocked'];
  for (const opt of sel.options) {
    opt.disabled = !allowed.includes(opt.value);
  }
  sel.value = allowed.includes(preferredStatus) ? preferredStatus : allowed[0];
}

async function submitSpecMove(event) {
  event.preventDefault();
  const sp = state.activeSpec;
  if (!sp) return;
  const errBox = document.getElementById('s-action-error');
  errBox.hidden = true;

  try {
    await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/move`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          spec_hash: sp.spec_hash,
          column: document.getElementById('s-move-column').value,
          status: document.getElementById('s-move-status').value,
          note: document.getElementById('s-move-note').value.trim(),
        }),
      },
    );
    const fresh = await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}`,
    );
    state.activeSpec = fresh;
    renderSpecDialog(fresh);
    await refreshAll();
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  }
}

async function submitSpecLog(event) {
  event.preventDefault();
  const sp = state.activeSpec;
  if (!sp) return;
  const errBox = document.getElementById('s-action-error');
  errBox.hidden = true;

  const msg = document.getElementById('s-log-msg').value.trim();
  if (!msg) return;

  try {
    await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}/log`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ spec_hash: sp.spec_hash, message: msg }),
      },
    );
    const fresh = await apiFetch(
      `/v1/projects/${encodeURIComponent(sp.project)}/specs/${encodeURIComponent(sp.id)}`,
    );
    state.activeSpec = fresh;
    renderSpecDialog(fresh);
    await refreshAll();
  } catch (err) {
    errBox.textContent = err.message;
    errBox.hidden = false;
  }
}

function wireDialogFallbacks() {
  for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
    dialog.addEventListener('close', () => {
      dialog.returnValue = '';
    });
  }

  // Fallback for browsers without <dialog closedby="any"> (e.g. Safari).
  if (!('closedBy' in HTMLDialogElement.prototype)) {
    const outside = (e, dialog) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
      let pressedOutside = false;
      dialog.addEventListener('pointerdown', (e) => {
        pressedOutside = outside(e, dialog);
      });
      dialog.addEventListener('pointerup', (e) => {
        if (pressedOutside && outside(e, dialog)) dialog.close();
      });
    }
  }
}

function wireSSE() {
  const badge = document.getElementById('sse-badge');
  const es = new EventSource('/v1/events');

  es.onopen = () => {
    badge.textContent = 'live';
  };
  es.onerror = () => {
    badge.textContent = 'reconnecting';
  };

  for (const evt of ['QuestionAsked', 'QuestionWithdrawn', 'AnswerConfirmed', 'AnswerDelivered', 'SpecChanged', 'ProjectRegistered']) {
    es.addEventListener(evt, () => {
      void refreshAll();
    });
  }
}

function switchView(name) {
  state.view = name;
  for (const btn of document.querySelectorAll('.nav-tab')) {
    const active = btn.dataset.view === name;
    btn.classList.toggle('is-active', active);
    if (active) btn.setAttribute('aria-current', 'page');
    else btn.removeAttribute('aria-current');
  }
  for (const sec of document.querySelectorAll('.view-panel')) {
    sec.hidden = sec.id !== `view-${name}`;
  }
}

const THEME_STORAGE_KEY = 'agentink-color-scheme';

function currentTheme() {
  const meta = document.querySelector('meta[name="color-scheme"]');
  return meta?.content === 'dark' ? 'dark' : 'light';
}

function applyTheme(scheme) {
  const next = scheme === 'dark' ? 'dark' : 'light';
  const meta = document.querySelector('meta[name="color-scheme"]');
  if (meta) meta.content = next;
  document.documentElement.dataset.theme = next;
}

function wireThemeToggle() {
  applyTheme(currentTheme());

  const btn = document.getElementById('theme-toggle');
  if (btn) {
    btn.addEventListener('click', () => {
      const next = currentTheme() === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      try {
        localStorage.setItem(THEME_STORAGE_KEY, next);
      } catch {
        // Theme is still applied for the active session when storage is unavailable.
      }
    });
  }

  window.addEventListener('storage', (e) => {
    if (e.key === THEME_STORAGE_KEY || e.key === null) {
      applyTheme(e.newValue === 'dark' ? 'dark' : 'light');
    }
  });
}

function init() {
  wireDialogFallbacks();
  wireThemeToggle();

  for (const btn of document.querySelectorAll('.nav-tab')) {
    btn.addEventListener('click', () => switchView(btn.dataset.view));
  }

  for (const btn of document.querySelectorAll('[data-inbox-status]')) {
    btn.addEventListener('click', () => {
      state.inboxStatus = btn.dataset.inboxStatus;
      for (const b of document.querySelectorAll('[data-inbox-status]')) {
        b.classList.toggle('is-active', b === btn);
      }
      void refreshAll();
    });
  }

  for (const btn of document.querySelectorAll('[data-group-by]')) {
    btn.addEventListener('click', () => {
      state.groupBy = btn.dataset.groupBy;
      for (const b of document.querySelectorAll('[data-group-by]')) {
        b.classList.toggle('is-active', b === btn);
      }
      renderInbox();
    });
  }

  document.getElementById('project-filter').addEventListener('change', (e) => {
    state.project = e.target.value;
    state.kanbanPlan = '';
    state.kanbanArea = '';
    state.allAreas.clear();
    void refreshAll();
  });

  document.getElementById('kanban-plan-filter').addEventListener('change', (e) => {
    state.kanbanPlan = e.target.value;
    void refreshAll();
  });

  document.getElementById('kanban-area-filter').addEventListener('change', (e) => {
    state.kanbanArea = e.target.value;
    void refreshAll();
  });

  document.getElementById('kanban-archived-toggle').addEventListener('change', (e) => {
    state.includeArchived = e.target.checked;
    void refreshAll();
  });

  document.getElementById('refresh-btn').addEventListener('click', async () => {
    try {
      await apiFetch('/v1/workspace/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      });
    } catch {
      // still refresh UI state
    }
    await refreshAll();
  });

  for (const btn of document.querySelectorAll('[data-close-dialog]')) {
    btn.addEventListener('click', () => {
      document.getElementById(btn.dataset.closeDialog)?.close();
    });
  }

  document.getElementById('s-move-column').addEventListener('change', (e) => {
    syncStatusOptionsForColumn(e.target.value, document.getElementById('s-move-status').value);
  });

  document.getElementById('q-answer-form').addEventListener('submit', submitQuestionAnswer);
  document.getElementById('s-move-form').addEventListener('submit', submitSpecMove);
  document.getElementById('s-log-form').addEventListener('submit', submitSpecLog);

  wireSSE();
  void refreshAll();
}

init();
