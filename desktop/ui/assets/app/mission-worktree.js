/* A directory of its own for a mission (ADR 0033): a git worktree on a branch of its
   own, so that two missions of one project do not change the same files. The hub says
   whether a mission can have one, and why the directory of an ended one stays when the
   owner wants it removed; this says both in words.

   Relative imports only, so node --test loads this module without the /assets/ resolver. */

import { line, nameOf, spell } from '../core/plain-text.js';
import { missionName } from './mission-waiting.js';

const LIVE = new Set(['queued', 'launching', 'running']);

const STR = {
  en: {
    wait: 'Somebody works in this folder: a mission will wait until the folder is free.',
    own: 'Works on a branch of its own, from the last commit of the project.',
    lacks: (n) => `It will not have ${n} uncommitted ${n === 1 ? 'file' : 'files'} of the project folder.`,
    refused: {
      spec: 'Not for a mission that leads a spec: the spec lives in the project folder.',
      no_repository: 'Not here: nothing of this folder is committed in git.',
      other: 'This mission cannot have its own directory.',
    },
    left: (n) => `${n} mission ${n === 1 ? 'directory' : 'directories'} left`,
    leftTitle: 'Directories of ended missions that are still on disk. Shows the newest of these missions.',
    remove: 'Remove its directory',
    removeTitle: 'Removes the git worktree of this mission. It stays when work would be lost.',
    removing: 'Removing…',
    removed: (dir) => `${dir} (does not exist)`,
    leftovers: (dir) => `${dir} (removed, but some files could not be deleted)`,
    done: 'The directory of the mission was removed.',
    doneLeftovers: (dir) => `The directory of the mission was removed, but some files in it could not be deleted. Delete them yourself: ${dir}`,
    failed: (why) => `Could not remove the directory: ${why}`,
    kept: 'The directory stays:',
    why: {
      live: (who) => `${who} works in it`,
      end_unconfirmed: (who) => `the agent of ${who} may still run in it`,
      dependent: (who) => `${who} depends on its branch`,
      uncommitted: (n) => `${n} changed ${n === 1 ? 'file is' : 'files are'} not committed`,
      untracked: (n) => `${n} new ${n === 1 ? 'file is' : 'files are'} not in git`,
      unmerged: (n) => `${n} ${n === 1 ? 'commit is' : 'commits are'} not in the project yet`,
      other: 'it cannot be removed now',
    },
    ignored: 'Git ignores these files, so no commit has them. They would be lost:',
    removeAnyway: 'Remove with these files',
  },
  pl: {
    wait: 'W tym folderze ktoś pracuje: misja poczeka, aż będzie wolny.',
    own: 'Pracuje na własnej gałęzi, od ostatniego commita projektu.',
    lacks: (n) => `Nie będzie tam ${n} ${n === 1 ? 'niezacommitowanego pliku' : 'niezacommitowanych plików'} z folderu projektu.`,
    refused: {
      spec: 'Nie dla misji, która prowadzi spec: spec jest w folderze projektu.',
      no_repository: 'Nie tutaj: ten folder nie ma w gicie żadnego commita.',
      other: 'Ta misja nie może mieć osobnego katalogu.',
    },
    left: (n) => `${n} ${plural(n, 'katalog', 'katalogi', 'katalogów')} po misjach`,
    leftTitle: 'Katalogi zakończonych misji, które są jeszcze na dysku. Pokazuje najnowszą z tych misji.',
    remove: 'Usuń katalog misji',
    removeTitle: 'Usuwa git worktree tej misji. Katalog zostaje, gdy przepadłaby praca.',
    removing: 'Usuwam…',
    removed: (dir) => `${dir} (nie istnieje)`,
    leftovers: (dir) => `${dir} (usunięty, ale części plików nie udało się skasować)`,
    done: 'Katalog misji został usunięty.',
    doneLeftovers: (dir) => `Katalog misji został usunięty, ale części plików nie udało się skasować. Skasuj je ręcznie: ${dir}`,
    failed: (why) => `Nie udało się usunąć katalogu: ${why}`,
    kept: 'Katalog zostaje:',
    why: {
      live: (who) => `pracuje w nim ${who}`,
      end_unconfirmed: (who) => `może w nim jeszcze działać agent misji ${who}`,
      dependent: (who) => `od jej gałęzi zależy ${who}`,
      uncommitted: (n) => `${n} ${plural(n, 'zmieniony plik', 'zmienione pliki', 'zmienionych plików')} bez commita`,
      untracked: (n) => `${n} ${plural(n, 'nowy plik, którego', 'nowe pliki, których', 'nowych plików, których')} nie ma w gicie`,
      unmerged: (n) => `${n} ${plural(n, 'commit, którego', 'commity, których', 'commitów, których')} nie ma jeszcze w projekcie`,
      other: 'teraz nie można go usunąć',
    },
    ignored: 'Git ignoruje te pliki, więc nie ma ich w żadnym commicie. Przepadną:',
    removeAnyway: 'Usuń razem z tymi plikami',
  },
};

function plural(n, one, few, many) {
  if (n === 1) return one;
  return n % 10 >= 2 && n % 10 <= 4 && !(n % 100 >= 12 && n % 100 <= 14) ? few : many;
}

export function worktreeText(lang = typeof document !== 'undefined' ? document.documentElement?.lang : 'en') {
  return lang === 'pl' ? STR.pl : STR.en;
}

/** Whether a live mission or session works in the project's folder, or without a project
    in cwd. An ended one whose agent may still run counts; one on another machine or in a
    directory of its own does not. */
export function worksInFolder(missions, project, cwd) {
  return (missions ?? []).some((m) =>
    (LIVE.has(m.status) || m.end_unconfirmed) && !m.host && !m.worktree
    && (project ? m.project === project : Boolean(cwd) && m.cwd === cwd));
}

/** The box: ticked when the owner chose so, else when somebody works in the folder.
    preview is what the hub said of this mission's worktree, if it has already. */
export function worktreeBox({ busy = false, choice, preview }, lang) {
  const t = worktreeText(lang);
  if (preview?.refused) return { checked: false, disabled: true, note: t.refused[preview.refused] ?? t.refused.other };
  const checked = choice ?? busy;
  if (!checked) return { checked, disabled: false, note: busy ? t.wait : '' };
  return { checked, disabled: false, note: preview?.uncommitted ? `${t.own} ${t.lacks(preview.uncommitted)}` : t.own };
}

/** Whether the directory of an ended mission is still on disk. */
export function leavesDirectory(mission) {
  return Boolean(mission?.worktree) && !lacksDirectory(mission) && !LIVE.has(mission.status);
}

/** Whether the mission's own directory was removed, or never made: that is done when the
    mission leaves the queue. */
export function lacksDirectory(mission) {
  return Boolean(mission?.worktree) && (Boolean(mission.worktree.removed) || !mission.started_at);
}

/** The mission's folder, with what became of it. */
export function folderText(worktree, cwd, lang) {
  if (!worktree?.removed) return cwd;
  const t = worktreeText(lang);
  return worktree.leftovers ? t.leftovers(worktree.dir) : t.removed(cwd);
}

/** The ended missions of a project whose directories nobody has removed. */
export function directoriesLeft(missions, project) {
  return project ? (missions ?? []).filter((m) => m.project === project && leavesDirectory(m)) : [];
}

/** Writes their count on the project page's button, which is hidden when there are none. */
export function showDirectoriesLeft(button, missions, project, lang) {
  if (!button) return;
  const t = worktreeText(lang);
  const left = directoriesLeft(missions, project).length;
  button.hidden = !left;
  button.textContent = left ? t.left(left) : '';
  button.title = t.leftTitle;
}

/** Why a directory stays, from the hub's refusal. confirm says that only files which git
    ignores are in the way, and that the owner may give them up. */
export function keptView(refusal, missions, lang) {
  const t = worktreeText(lang);
  const say = ({ reason, mission_id: id, count, detail }) => {
    if (reason === 'git' && detail) return line(detail);
    if (id) return (t.why[reason] ?? t.why.live)(missionName(id, missions, lang));
    return count && t.why[reason] ? t.why[reason](count) : t.why.other;
  };
  const reasons = (refusal?.reasons ?? []).map((r) => ({
    text: say(r),
    holder: r.mission_id && (missions ?? []).some((m) => m.mission_id === r.mission_id) ? r.mission_id : '',
  }));
  const ignored = (refusal?.ignored ?? []).map((name) => spell(name).replace(/[\n\t]/g, (c) => nameOf(c.codePointAt(0))));
  return { reasons, ignored, confirm: !reasons.length && ignored.length > 0 };
}
