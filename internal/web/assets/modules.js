/* INK-17: the "Modules" window of a project. The owner marks the paths that
   matter more or are worked on now; the hub keeps the map and puts it in every
   mission's prompt (ADR 0021). Each save sends the whole map with the revision
   it was read at, so an edit made over an older map is refused and shown. The
   model below has no DOM, which keeps it testable by node --test. */

import { h, setChildren } from './core/dom.js';
import { formatHubError } from './core/hub-errors.js';

const HIGH = 'high';
const LOW = 'low';

/* The caps of internal/projects/domain/modules.go. */
const MAX_PATH = 400;
const MAX_NAME = 80;
const MAX_NOTE = 280;
const MAX_DEPENDENCIES = 20;

const STR = {
  en: {
    title: (name) => `Modules — ${name}`,
    intro: 'Mark the paths that matter more or are worked on now. Every mission of this project gets them in its prompt; agents cannot change the list, only suggest a change in the Inbox.',
    loading: 'Reading the map…',
    retry: 'Try again',
    empty: 'Nothing is marked yet. Add the first path, for example the folder you never want changed by accident.',
    add: 'Add path',
    edit: 'Edit',
    remove: 'Remove',
    removeConfirm: 'Click again to remove',
    editLabel: (n) => `Edit ${n}`,
    removeLabel: (n) => `Remove ${n}`,
    removeConfirmLabel: (n) => `Click again to remove ${n}`,
    formAdd: 'New path',
    formEdit: (n) => `Edit ${n}`,
    path: 'Path in the project',
    pathHint: 'A folder or a file, relative to the project folder. A folder covers everything under it.',
    name: 'Name (optional)',
    critical: 'Critical module',
    criticalHint: 'Its changes go first in Changes, with a note.',
    active: 'In progress now',
    activeHint: 'The agent reads that this is where the work goes on.',
    note: 'Note for the agent (optional)',
    deps: 'Depends on other projects (optional)',
    depsHint: 'The agent gets the path, your note, its last commits and the open specs that name it. It may read there, not change anything. In that project, a change to the path goes first in Changes.',
    depsNone: 'There is no other project in the hub yet.',
    depAdd: 'Add dependency',
    depProject: 'Project',
    depPath: 'Path in that project',
    depNote: 'Note (optional)',
    depRemove: 'Remove this dependency',
    dependsOn: (p, path) => `Depends on ${p} · ${path}`,
    depMissing: 'Not in that project now',
    save: 'Save',
    cancel: 'Cancel',
    close: 'Close',
    closeDirty: 'This entry is not saved. Close again to drop it.',
    closeDirtyBoth: 'This entry and the production branch are not saved. Close again to drop them.',
    markCritical: 'Critical module',
    markActive: 'In progress now',
    markMissing: 'Not in the project folder',
    views: 'What the window shows',
    viewMap: 'Modules',
    viewShipped: 'What shipped',
    refLabel: 'Production branch',
    refHint: 'What is on this branch counts as shipped. The hub fetches nothing: commits pushed from another machine show after your next fetch.',
    shippedLoading: 'Reading the history…',
    shippedState: (ref, at) => `${ref} on this machine: last commit ${at}`,
    shippedMoved: (at) => `moved here ${at}`,
    shippedNone: (ref) => `No commit on ${ref} touched a critical module.`,
    shippedCut: 'Only the latest 200 commits are shown.',
    shippedFailed: (m) => `Could not read what shipped: ${m}`,
    problem: {
      no_critical: () => 'No module is marked as critical. Mark one under Modules, and its shipped commits show here.',
      not_git: () => 'The project folder is not in a git repository, so there is nothing to list.',
      no_ref: (ref) => `There is no ${ref} on this machine. Fetch it, or name another branch or tag.`,
      slow: () => 'Git did not read the whole history in time, so older commits may be missing.',
    },
    errEmpty: 'Enter a path.',
    errRelative: 'The path must be relative to the project folder and stay inside it.',
    errDuplicate: 'This path is already on the list. Edit that entry.',
    errDepEmpty: 'Enter a path in the other project, or remove the dependency.',
    errDepRelative: 'The path must be relative to the other project’s folder and stay inside it.',
    notice: {
      saved: () => 'Saved. New missions get this map.',
      removed: () => 'Removed.',
      stale: () => 'The map was changed in another window. The list shows the new one; look at it and save again.',
      refused: (m) => `The hub did not accept it: ${m}`,
      refUnsaved: () => 'The production branch is not saved. Close again to drop it.',
      loadFailed: (m) => `Could not read the map: ${m}`,
    },
  },
  pl: {
    title: (name) => `Moduły — ${name}`,
    intro: 'Zaznacz ścieżki, które są ważniejsze albo są teraz w robocie. Każda misja tego projektu dostaje je w prompcie; agent nie zmieni listy, może tylko zaproponować zmianę w Inboxie.',
    loading: 'Czytam mapę…',
    retry: 'Spróbuj ponownie',
    empty: 'Nic jeszcze nie jest zaznaczone. Dodaj pierwszą ścieżkę, na przykład folder, którego nikt nie powinien zmienić przypadkiem.',
    add: 'Dodaj ścieżkę',
    edit: 'Edytuj',
    remove: 'Usuń',
    removeConfirm: 'Kliknij jeszcze raz',
    editLabel: (n) => `Edytuj ${n}`,
    removeLabel: (n) => `Usuń ${n}`,
    removeConfirmLabel: (n) => `Kliknij jeszcze raz, żeby usunąć ${n}`,
    formAdd: 'Nowa ścieżka',
    formEdit: (n) => `Edycja: ${n}`,
    path: 'Ścieżka w projekcie',
    pathHint: 'Folder albo plik, względem folderu projektu. Folder obejmuje wszystko, co w nim jest.',
    name: 'Nazwa (opcjonalnie)',
    critical: 'Kluczowy moduł',
    criticalHint: 'Jego zmiany są na górze w zakładce Zmiany, z notką.',
    active: 'W robocie teraz',
    activeHint: 'Agent czyta, że tu toczą się teraz prace.',
    note: 'Notka dla agenta (opcjonalnie)',
    deps: 'Zależy od innych projektów (opcjonalnie)',
    depsHint: 'Agent dostaje ścieżkę, Twoją notkę, ostatnie commity i otwarte specy, które ją wymieniają. Może tam czytać, nie zmienia nic. W tamtym projekcie zmiana tej ścieżki jest na górze w zakładce Zmiany.',
    depsNone: 'W hubie nie ma jeszcze innego projektu.',
    depAdd: 'Dodaj zależność',
    depProject: 'Projekt',
    depPath: 'Ścieżka w tamtym projekcie',
    depNote: 'Notka (opcjonalnie)',
    depRemove: 'Usuń tę zależność',
    dependsOn: (p, path) => `Zależy od ${p} · ${path}`,
    depMissing: 'Nie ma tego teraz w tamtym projekcie',
    save: 'Zapisz',
    cancel: 'Anuluj',
    close: 'Zamknij',
    closeDirty: 'Ten wpis nie jest zapisany. Zamknij jeszcze raz, żeby go porzucić.',
    closeDirtyBoth: 'Ten wpis i gałąź produkcyjna nie są zapisane. Zamknij jeszcze raz, żeby je porzucić.',
    markCritical: 'Kluczowy moduł',
    markActive: 'W robocie teraz',
    markMissing: 'Nie ma tego w folderze projektu',
    views: 'Co pokazuje okno',
    viewMap: 'Moduły',
    viewShipped: 'Co wyszło',
    refLabel: 'Gałąź produkcyjna',
    refHint: 'To, co jest na tej gałęzi, liczy się jako wydane. Hub niczego nie pobiera: commity wypchnięte z innej maszyny widać dopiero po fetchu.',
    shippedLoading: 'Czytam historię…',
    shippedState: (ref, at) => `${ref} na tej maszynie: ostatni commit ${at}`,
    shippedMoved: (at) => `przesunięta tutaj ${at}`,
    shippedNone: (ref) => `Żaden commit na ${ref} nie ruszał kluczowego modułu.`,
    shippedCut: 'Widać tylko ostatnie 200 commitów.',
    shippedFailed: (m) => `Nie udało się odczytać, co wyszło: ${formatHubError(m, 'pl')}`,
    problem: {
      no_critical: () => 'Żaden moduł nie jest oznaczony jako kluczowy. Oznacz go w karcie Moduły, a jego wydane commity pokażą się tutaj.',
      not_git: () => 'Folder projektu nie leży w repozytorium git, więc nie ma czego wypisać.',
      no_ref: (ref) => `Na tej maszynie nie ma ${ref}. Pobierz ją fetchem albo podaj inną gałąź lub tag.`,
      slow: () => 'Git nie zdążył przeczytać całej historii, więc starszych commitów może brakować.',
    },
    errEmpty: 'Podaj ścieżkę.',
    errRelative: 'Ścieżka musi być względem folderu projektu i zostać w środku.',
    errDuplicate: 'Ta ścieżka jest już na liście. Edytuj tamten wpis.',
    errDepEmpty: 'Podaj ścieżkę w drugim projekcie albo usuń zależność.',
    errDepRelative: 'Ścieżka musi być względem folderu tamtego projektu i zostać w środku.',
    notice: {
      saved: () => 'Zapisane. Nowe misje dostaną tę mapę.',
      removed: () => 'Usunięte.',
      stale: () => 'Mapa zmieniła się w innym oknie. Lista pokazuje nową; sprawdź ją i zapisz jeszcze raz.',
      refused: (m) => `Hub tego nie przyjął: ${formatHubError(m, 'pl')}`,
      refUnsaved: () => 'Gałąź produkcyjna nie jest zapisana. Zamknij jeszcze raz, żeby ją porzucić.',
      loadFailed: (m) => `Nie udało się odczytać mapy: ${formatHubError(m, 'pl')}`,
    },
  },
};

function strings(lang) {
  return lang === 'pl' ? STR.pl : STR.en;
}

function cleanPath(path) {
  return String(path ?? '').trim().replace(/^(?:\.\/)+/, '').replace(/\/+$/, (tail, at) => (at === 0 ? '/' : ''));
}

function leavesFolder(path) {
  return path.startsWith('/') || path.split('/').includes('..');
}

/** The typed dependencies as the hub keeps them; a row left empty is dropped. */
function cleanDependencies(rows) {
  return rows
    .map((d) => ({ project: d.project, path: cleanPath(d.path), note: String(d.note ?? '').trim() }))
    .filter((d) => d.path || d.note)
    .map(({ note, ...d }) => (note ? { ...d, note } : d));
}

/** The form's fields as a map entry; what the form does not give stays as it was. */
export function moduleFromForm(values, base = {}) {
  return {
    path: cleanPath(values.path),
    name: String(values.name ?? '').trim(),
    importance: values.critical ? HIGH : LOW,
    priority: values.active ? HIGH : LOW,
    note: String(values.note ?? '').trim(),
    dependencies: cleanDependencies(values.dependencies ?? base.dependencies ?? []),
  };
}

/** Why the entry cannot be saved, or ''. The hub checks again. */
export function moduleFormError(modules, original, entry, lang) {
  const s = strings(lang);
  if (!entry.path) return s.errEmpty;
  if (leavesFolder(entry.path)) return s.errRelative;
  if (entry.path !== original && modules.some((m) => m.path === entry.path)) return s.errDuplicate;
  return '';
}

/** The first dependency row that cannot be saved, with its reason, or null. */
export function dependencyError(rows, lang) {
  const s = strings(lang);
  for (const [index, row] of rows.entries()) {
    const path = cleanPath(row.path);
    if (!path && String(row.note ?? '').trim()) return { index, message: s.errDepEmpty };
    if (leavesFolder(path)) return { index, message: s.errDepRelative };
  }
  return null;
}

/** The list with entry in the place of original, or at the end. */
export function withModule(modules, original, entry) {
  const at = original ? modules.findIndex((m) => m.path === original) : -1;
  return at < 0 ? [...modules, entry] : modules.with(at, entry);
}

export function withoutModule(modules, path) {
  return modules.filter((m) => m.path !== path);
}

/** What each line of the list says, in the hub's order. */
export function moduleRows(data, lang) {
  const s = strings(lang);
  const missing = new Set(data?.missing_paths ?? []);
  const gone = (d) => (data?.missing_dependencies ?? []).some((m) => m.project === d.project && m.path === d.path);
  return (data?.modules ?? []).map((m) => {
    const marks = [];
    if (m.importance === HIGH) marks.push({ kind: 'critical', text: s.markCritical });
    if (m.priority === HIGH) marks.push({ kind: 'active', text: s.markActive });
    if (missing.has(m.path)) marks.push({ kind: 'missing', text: s.markMissing });
    const dependencies = (m.dependencies ?? []).map((d) => ({
      text: s.dependsOn(d.project, d.path), note: d.note ?? '', missing: gone(d) ? s.depMissing : '',
    }));
    return { path: m.path, title: m.name || m.path, note: m.note ?? '', critical: m.importance === HIGH, marks, dependencies };
  });
}

function day(iso, lang) {
  return new Date(iso).toLocaleDateString(lang === 'pl' ? 'pl-PL' : 'en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
}

/** From when the production branch is, and why the list is empty or cut. */
export function shippedText(data, lang) {
  const s = strings(lang);
  const ref = data.production_ref;
  const state = data.ref_commit_at
    ? [s.shippedState(ref, day(data.ref_commit_at, lang)), data.ref_moved_at && s.shippedMoved(day(data.ref_moved_at, lang))].filter(Boolean).join(' · ')
    : '';
  let note = data.commits.length ? '' : s.shippedNone(ref);
  if (data.truncated) note = s.shippedCut;
  if (data.problem) note = s.problem[data.problem]?.(ref) ?? data.problem;
  return { state, note };
}

export function shippedRows(data, lang) {
  return data.commits.map((c) => ({ hash: c.hash.slice(0, 7), title: c.title, when: day(c.at, lang), modules: c.modules }));
}

export function noticeText(notice, lang) {
  return notice ? strings(lang).notice[notice.kind](notice.detail ?? '') : '';
}

/**
 * The window's state and its calls to the hub, with no DOM.
 * @param {{ apiFetch: Function, project: string, onChange?: () => void }} options
 */
export function createModulesModel({ apiFetch, project, onChange = () => {} }) {
  const url = `/v1/projects/${encodeURIComponent(project)}/modules`;
  const state = { data: null, loading: false, saving: false, notice: null, draft: null, ref: null, view: 'map', shipped: { data: null, loading: false, error: '' } };
  let shippedRead = 0;
  let behind = false; // another window saved the map while a form was open here

  async function read() {
    state.data = await apiFetch(url);
    behind = false;
  }

  async function load() {
    state.loading = true;
    state.notice = null;
    onChange();
    try {
      await read();
    } catch (err) {
      state.notice = { kind: 'loadFailed', detail: err.message };
    } finally {
      state.loading = false;
      onChange();
    }
  }

  /** Reads the list for the branch as it is now; a later read wins. */
  async function readShipped() {
    const mine = ++shippedRead;
    state.shipped = { ...state.shipped, loading: true, error: '' };
    onChange();
    const next = { data: null, loading: false, error: '' };
    try {
      next.data = await apiFetch(`${url}/shipped`);
    } catch (err) {
      next.error = err.message;
    }
    if (mine !== shippedRead) return;
    state.shipped = next;
    onChange();
  }

  /** Saves the map; an entry refused as stale or invalid leaves the form open. */
  async function put(change, done, closesForm = false) {
    if (!state.data || state.saving) return false;
    state.saving = true;
    onChange();
    try {
      const body = { revision: state.data.revision, production_ref: state.data.production_ref, modules: state.data.modules, ...change };
      state.data = await apiFetch(url, { method: 'PUT', body: JSON.stringify(body) });
      if (closesForm) state.draft = null;
      state.notice = { kind: done };
      return true;
    } catch (err) {
      state.notice = { kind: err.status === 409 ? 'stale' : 'refused', detail: err.message };
      if (err.status === 409) {
        try {
          await read();
        } catch (readErr) {
          state.notice = { kind: 'loadFailed', detail: readErr.message };
        }
      }
      return false;
    } finally {
      state.saving = false;
      onChange();
    }
  }

  function openDraft(draft) {
    state.draft = draft;
    state.notice = null;
    onChange();
  }

  async function remoteChange() {
    if (state.draft || state.saving) {
      behind = true;
      return;
    }
    try {
      await read();
      onChange();
    } catch {
      return; /* the next open reads it again */
    }
    if (state.view === 'shipped') await readShipped();
  }

  return {
    state,
    load,
    startAdd: () => openDraft({ original: '', entry: null }),
    startEdit(path) {
      const entry = state.data?.modules.find((m) => m.path === path);
      if (entry) openDraft({ original: path, entry });
    },
    async cancelDraft() {
      openDraft(null);
      if (behind) await remoteChange();
    },
    save: (entry) => put({ modules: withModule(state.data?.modules ?? [], state.draft?.original ?? '', entry) }, 'saved', true),
    remove: (path) => put({ modules: withoutModule(state.data?.modules ?? [], path) }, 'removed'),
    /** The branch as typed; state.ref holds it until the hub has it. */
    typeProductionRef(text) {
      state.ref = text.trim() === state.data?.production_ref ? null : text;
    },
    async saveProductionRef(ref) {
      state.ref = ref;
      const saved = await put({ production_ref: String(ref).trim() }, 'saved');
      if (saved) {
        if (state.ref === ref) state.ref = null;
        await readShipped();
      }
      return saved;
    },
    /** Another window may have saved the same branch in the meantime. */
    refUnsaved: () => state.ref !== null && state.ref.trim() !== state.data?.production_ref,
    /** Shows the typed branch that a close would drop. */
    showUnsavedRef() {
      state.view = 'shipped';
      state.notice = { kind: 'refUnsaved' };
      onChange();
    },
    /** @param {'map' | 'shipped'} view */
    async show(view) {
      state.view = view;
      state.notice = null;
      onChange();
      if (view === 'shipped') await readShipped();
    },
    /** Another window saved the map. Under an open form the old map stays, so
        the save that follows is refused as stale and the owner sees why; a
        form closed without a save shows the new map. */
    remoteChange,
  };
}

const PILL = { critical: 'pill pill-honey', active: 'pill pill-tag', missing: 'pill pill-critical' };

/**
 * The window itself, over the <dialog id="modules-dialog"> of index.html.
 * @param {{ apiFetch: Function, projects: () => { slug: string, name: string }[] }} ctx
 */
export function createModulesDialog({ apiFetch, projects }) {
  const dialog = document.getElementById('modules-dialog');
  const titleEl = document.getElementById('modules-dialog-title');
  const introEl = document.getElementById('modules-dialog-intro');
  const closeBtn = document.getElementById('modules-dialog-close');
  const body = document.getElementById('modules-dialog-body');
  const lang = () => (document.documentElement.lang === 'pl' ? 'pl' : 'en');

  let project = null;
  let model = null;
  let refs = null;
  let shownDraft = null;
  let removeArmed = '';
  let closeArmed = false;

  function build() {
    const s = strings(lang());
    refs = {
      notice: h('div', { className: 'modules-notice', role: 'status' }),
      add: h('button', { type: 'button', className: 'btn btn-quiet', onClick: () => model.startAdd() }, s.add),
      form: h('div', { className: 'modules-form-slot' }),
      list: h('ul', { className: 'modules-list' }),
      views: h('div', { className: 'segmented', role: 'group', 'aria-label': s.views },
        [['map', s.viewMap], ['shipped', s.viewShipped]].map(([view, label]) =>
          h('button', { type: 'button', className: 'seg-btn', dataset: { view }, onClick: () => void model.show(view) }, label))),
      shipped: h('section', { className: 'modules-shipped', 'aria-label': s.viewShipped }),
      shippedState: h('p', { className: 'modules-hint', role: 'status' }),
      shippedList: h('ol', { className: 'modules-list' }),
      ref: h('input', { type: 'text', id: 'modules-ref', name: 'production_ref', className: 'text-input', autocapitalize: 'none', autocorrect: 'off', spellcheck: 'false', 'aria-describedby': 'modules-ref-hint', onInput: refTyped }),
    };
    refs.refForm = h('form', { className: 'modules-ref-form', onSubmit: saveRef },
      h('label', { for: 'modules-ref', className: 'field-label' }, s.refLabel),
      refs.ref,
      h('button', { type: 'submit', className: 'btn btn-quiet' }, s.save),
      h('p', { id: 'modules-ref-hint', className: 'modules-hint' }, s.refHint));
    titleEl.textContent = s.title(project.name || project.slug);
    introEl.textContent = s.intro;
    closeBtn.textContent = s.close;
    setChildren(refs.shipped, refs.refForm, refs.shippedState, refs.shippedList);
    refs.map = h('section', { className: 'modules-map', 'aria-label': s.viewMap }, h('div', { className: 'modules-toolbar' }, refs.add), refs.form, refs.list);
    setChildren(body, refs.views, refs.notice, refs.map, refs.shipped);
  }

  function render() {
    const s = strings(lang());
    const { data, loading, saving, notice, draft, view } = model.state;
    const bad = notice && notice.kind !== 'saved' && notice.kind !== 'removed';

    refs.notice.className = `modules-notice${bad ? ' form-error' : ''}`;
    setChildren(refs.notice, loading ? s.loading : noticeText(notice, lang()),
      notice?.kind === 'loadFailed' && h('button', { type: 'button', className: 'btn btn-quiet btn-sm', onClick: () => void model.load() }, s.retry));

    for (const btn of refs.views.children) {
      btn.classList.toggle('is-active', btn.dataset.view === view);
      btn.setAttribute('aria-pressed', String(btn.dataset.view === view));
    }
    refs.map.hidden = view !== 'map';
    refs.shipped.hidden = view !== 'shipped';
    if (view === 'shipped') renderShipped(s);

    refs.add.disabled = !data || saving || Boolean(draft);
    if (draft !== shownDraft) renderForm();
    for (const btn of refs.form.querySelectorAll('button')) btn.disabled = saving;

    const held = refs.list.contains(document.activeElement) ? { ...document.activeElement.dataset } : null;
    setChildren(refs.list, moduleRows(data, lang()).map((row) => renderRow(row, s, saving || Boolean(draft))));
    if (held) {
      const [key, path] = Object.entries(held)[0];
      refs.list.querySelector(`[data-${key}="${CSS.escape(path)}"]`)?.focus();
    }
    refs.list.hidden = !data?.modules.length;
    if (data && !data.modules.length && !draft && !loading) {
      refs.list.hidden = false;
      setChildren(refs.list, h('li', { className: 'modules-empty' }, s.empty));
    }

    refs.refForm.hidden = !data;
    if (data && document.activeElement !== refs.ref) refs.ref.value = model.state.ref ?? data.production_ref;
  }

  function renderShipped(s) {
    const { data, loading, error } = model.state.shipped;
    const { state, note } = data ? shippedText(data, lang()) : { state: '', note: '' };
    const lines = loading ? [s.shippedLoading] : error ? [s.shippedFailed(error)] : [state, note].filter(Boolean);
    refs.shippedState.classList.toggle('form-error', !loading && Boolean(error));
    setChildren(refs.shippedState, lines.map((line) => h('span', null, line)));
    setChildren(refs.shippedList, (data ? shippedRows(data, lang()) : []).map((c) => h('li', { className: 'shipped-row' },
      h('code', { className: 'module-path' }, c.hash),
      h('span', { className: 'shipped-title' }, c.title),
      h('span', { className: 'shipped-when' }, c.when),
      h('span', { className: 'shipped-modules' }, c.modules.map((name) => h('span', { className: PILL.critical }, name))))));
    refs.shippedList.hidden = !refs.shippedList.children.length;
  }

  function renderRow(row, s, locked) {
    const armed = removeArmed === row.path;
    return h('li', { className: ['module-row', row.critical && 'is-critical'] },
      h('div', { className: 'module-main' },
        h('div', { className: 'module-head' },
          h('strong', { className: 'module-title' }, row.title),
          row.marks.map((m) => h('span', { className: PILL[m.kind] }, m.text))),
        row.title !== row.path && h('code', { className: 'module-path' }, row.path),
        row.note && h('p', { className: 'module-note' }, row.note),
        row.dependencies.map((d) => h('p', { className: 'module-dependency' },
          h('span', { className: 'module-path' }, d.text), d.missing && h('span', { className: PILL.missing }, d.missing), d.note && h('span', null, d.note)))),
      h('div', { className: 'module-actions' },
        h('button', { type: 'button', className: 'btn btn-quiet btn-sm', 'aria-label': s.editLabel(row.title), disabled: locked, dataset: { edit: row.path }, onClick: () => model.startEdit(row.path) }, s.edit),
        h('button', {
          type: 'button',
          className: 'btn btn-quiet btn-sm',
          'aria-label': armed ? s.removeConfirmLabel(row.title) : s.removeLabel(row.title),
          disabled: locked,
          dataset: { remove: row.path },
          onClick: () => void remove(row.path),
        }, armed ? s.removeConfirm : s.remove)));
  }

  /** The projects a module can depend on, and the one its entry names now. */
  function suppliers(current) {
    const list = projects().filter((p) => p.slug !== project.slug).map((p) => ({ slug: p.slug, name: p.name || p.slug }));
    return current && !list.some((p) => p.slug === current) ? [...list, { slug: current, name: current }] : list;
  }

  function dependencyRow(d, s) {
    const field = (label, input) => h('label', { className: 'modules-field' }, h('span', { className: 'field-label' }, label), input);
    const row = h('div', { className: 'module-dep-row' },
      field(s.depProject, h('select', { name: 'dep_project', className: 'select-compact' },
        suppliers(d.project).map((p) => h('option', { value: p.slug, selected: p.slug === d.project }, p.name)))),
      field(s.depPath, h('input', { type: 'text', name: 'dep_path', className: 'text-input module-path-input', maxlength: MAX_PATH, value: d.path ?? '', autocapitalize: 'none', autocorrect: 'off', spellcheck: 'false', 'aria-describedby': 'module-deps-error' })),
      field(s.depNote, h('input', { type: 'text', name: 'dep_note', className: 'text-input', maxlength: MAX_NOTE, value: d.note ?? '' })),
      h('button', {
        type: 'button', className: 'btn btn-quiet btn-sm', 'aria-label': s.depRemove, title: s.depRemove,
        onClick: () => { row.remove(); dependenciesChanged(); document.getElementById('module-dep-add').focus(); },
      }, s.remove));
    return row;
  }

  function dependencyFields(entry, s) {
    const rows = h('div', { id: 'module-deps-rows', className: 'module-deps-rows' }, (entry?.dependencies ?? []).map((d) => dependencyRow(d, s)));
    const none = !suppliers().length;
    return h('fieldset', { className: 'modules-deps' },
      h('legend', { className: 'field-label' }, s.deps),
      h('p', { className: 'modules-hint' }, none ? s.depsNone : s.depsHint),
      rows,
      h('div', { id: 'module-deps-error', className: 'form-error', role: 'alert', hidden: true }),
      !none && h('button', {
        type: 'button', id: 'module-dep-add', className: 'btn btn-quiet btn-sm',
        onClick: () => {
          rows.append(dependencyRow({}, s));
          dependenciesChanged();
          rows.lastElementChild.querySelector('select').focus();
        },
      }, s.depAdd));
  }

  function dependenciesChanged() {
    showDependencyError(null);
    formTouched();
    const add = document.getElementById('module-dep-add');
    add.hidden = dependencyValues().length >= MAX_DEPENDENCIES;
  }

  function dependencyValues() {
    return [...refs.form.querySelectorAll('.module-dep-row')].map((row) => ({
      project: row.querySelector('[name="dep_project"]').value,
      path: row.querySelector('[name="dep_path"]').value,
      note: row.querySelector('[name="dep_note"]').value,
    }));
  }

  function showDependencyError(problem) {
    showMessage('module-deps-error', problem?.message ?? '');
    for (const [i, input] of refs.form.querySelectorAll('[name="dep_path"]').entries()) {
      input.setAttribute('aria-invalid', String(i === problem?.index));
      if (i === problem?.index) input.focus();
    }
  }

  function renderForm() {
    const s = strings(lang());
    const { draft } = model.state;
    const before = shownDraft;
    shownDraft = draft;
    closeArmed = false;
    if (!draft) {
      setChildren(refs.form);
      focusOn(before?.original ? `[data-edit="${CSS.escape(before.original)}"]` : '');
      return;
    }
    const e = draft.entry;
    const field = (id, label, input, hint) => h('div', { className: 'modules-field' },
      h('label', { for: id, className: 'field-label' }, label), input, hint && h('p', { id: `${id}-hint`, className: 'modules-hint' }, hint));
    const check = (name, label, hint, on) => h('label', { className: 'modules-check' },
      h('input', { type: 'checkbox', name, checked: on }), h('span', null, h('strong', null, label), h('span', { className: 'modules-hint' }, hint)));
    const path = h('input', { type: 'text', id: 'module-path', name: 'path', className: 'text-input module-path-input', maxlength: MAX_PATH, value: e?.path ?? '', required: true, autocapitalize: 'none', autocorrect: 'off', spellcheck: 'false', placeholder: 'internal/platform', 'aria-describedby': 'module-path-error module-path-hint' });

    setChildren(refs.form, h('form', { className: 'modules-form', novalidate: true, 'aria-labelledby': 'module-form-title', onSubmit: saveForm, onInput: formTouched },
      h('h2', { id: 'module-form-title', className: 'section-heading' }, e ? s.formEdit(e.name || e.path) : s.formAdd),
      field('module-path', s.path, path, s.pathHint),
      h('div', { id: 'module-path-error', className: 'form-error', role: 'alert', hidden: true }),
      field('module-name', s.name, h('input', { type: 'text', id: 'module-name', name: 'name', className: 'text-input', maxlength: MAX_NAME, value: e && e.name !== e.path ? e.name : '' })),
      h('div', { className: 'modules-checks' },
        check('critical', s.critical, s.criticalHint, e?.importance === HIGH),
        check('active', s.active, s.activeHint, e?.priority === HIGH)),
      field('module-note', s.note, h('textarea', { id: 'module-note', name: 'note', className: 'text-area', rows: 2, maxlength: MAX_NOTE, value: e?.note ?? '' })),
      dependencyFields(e, s),
      h('div', { id: 'module-form-notice', className: 'form-error', role: 'alert', hidden: true }),
      h('div', { className: 'sheet-footer' },
        h('button', { type: 'button', className: 'btn btn-quiet', onClick: () => model.cancelDraft() }, s.cancel),
        h('button', { type: 'submit', className: 'btn btn-primary' }, s.save))));
    path.focus();
  }

  function formValues() {
    const form = refs.form.querySelector('form');
    const f = form.elements;
    return { path: f.path.value, name: f.name.value, critical: f.critical.checked, active: f.active.checked, note: f.note.value, dependencies: dependencyValues() };
  }

  function showMessage(id, message) {
    const box = document.getElementById(id);
    box.textContent = message;
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: 'nearest' });
  }

  function showPathError(message) {
    showMessage('module-path-error', message);
    const path = document.getElementById('module-path');
    path.setAttribute('aria-invalid', String(Boolean(message)));
    if (message) path.focus();
  }

  /** Typing again asks again: the next close warns once more. */
  function formTouched() {
    if (!closeArmed) return;
    closeArmed = false;
    showMessage('module-form-notice', '');
  }

  async function saveForm(event) {
    event.preventDefault();
    const { data, draft } = model.state;
    const values = formValues();
    const entry = moduleFromForm(values, draft.entry ?? {});
    const badDependency = dependencyError(values.dependencies, lang());
    const problem = moduleFormError(data.modules, draft.original, entry, lang());
    showDependencyError(badDependency);
    showPathError(problem);
    if (!problem && !badDependency) await model.save(entry);
  }

  async function remove(path) {
    if (removeArmed !== path) {
      removeArmed = path;
      render();
      return;
    }
    removeArmed = '';
    await model.remove(path);
    focusOn('');
  }

  function refTyped() {
    model.typeProductionRef(refs.ref.value);
    closeArmed = false;
  }

  async function saveRef(event) {
    event.preventDefault();
    const ref = refs.ref.value;
    refs.ref.blur();
    await model.saveProductionRef(ref);
  }

  /** Puts the focus back where the owner was; the list is drawn anew each time. */
  function focusOn(selector) {
    queueMicrotask(() => {
      if (dialog.open) ((selector && refs.list.querySelector(selector)) || refs.add).focus();
    });
  }

  function dirty() {
    const { draft } = model?.state ?? {};
    if (!draft) return false;
    const now = moduleFromForm(formValues(), draft.entry ?? {});
    const was = moduleFromForm({
      path: draft.entry?.path,
      name: draft.entry && draft.entry.name !== draft.entry.path ? draft.entry.name : '',
      critical: draft.entry?.importance === HIGH,
      active: draft.entry?.priority === HIGH,
      note: draft.entry?.note,
    }, draft.entry ?? {});
    return JSON.stringify(now) !== JSON.stringify(was);
  }

  /** True when closing would drop what the owner typed and they were not told yet. */
  function holdsClose() {
    if (closeArmed) return false;
    const refUnsaved = Boolean(model?.refUnsaved());
    if (dirty()) {
      if (model.state.view !== 'map') void model.show('map');
      const s = strings(lang());
      showMessage('module-form-notice', refUnsaved ? s.closeDirtyBoth : s.closeDirty);
    } else if (refUnsaved) {
      model.showUnsavedRef();
    } else {
      return false;
    }
    closeArmed = true;
    return true;
  }

  closeBtn.addEventListener('click', () => {
    if (!holdsClose()) dialog.close();
  });
  dialog.addEventListener('cancel', (event) => {
    if (event.target === dialog && holdsClose()) event.preventDefault();
  });
  dialog.addEventListener('close', () => {
    model = null;
    shownDraft = null;
    removeArmed = '';
    closeArmed = false;
  });

  return {
    async open(proj) {
      project = proj;
      shownDraft = null;
      closeArmed = false;
      const mine = createModulesModel({ apiFetch, project: proj.slug, onChange: () => { if (model === mine) render(); } });
      model = mine;
      build();
      render();
      if (!dialog.open) dialog.showModal();
      await mine.load();
    },
    /** A ProjectModulesSet event of any window. */
    onModulesChanged(slug) {
      if (model && project?.slug === slug) void model.remoteChange();
    },
  };
}
