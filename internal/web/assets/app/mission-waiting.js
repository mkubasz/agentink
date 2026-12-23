/* Why a mission waits in the queue, in words (ADR 0033). The hub decides what it
   waits for, each time it is asked: one mission at a time works in a folder, and only
   as many run as the owner allows. An ended mission whose agent may still run keeps
   its folder until Rex or the owner says that the agent is gone.

   Relative imports, so node --test loads this module without the /assets/ resolver. */

import { line } from '../core/plain-text.js';

const MAX_NAME_CHARS = 60;
const PLAIN_REASONS = new Set(['slots', 'runtime', 'launching_off']); // no other mission is in them
const ACTIVE = new Set(['queued', 'launching', 'running']);

const STR = {
  en: {
    quote: (name) => `“${name}”`,
    another: 'another mission',
    folder: (who) => `Waits for ${who}, which works in the same folder.`,
    behind: (who) => `Waits behind ${who}, which also waits for this folder.`,
    unsure: (who) => `Waits: ${who} has ended, but its agent may still run in the same folder.`,
    lost: 'This mission has ended, but its agent may still run.',
    lostDo: 'Close its window first, then press “Free the folder” on its card.',
    lostOff: 'Its folder can be freed when launching agents is on again.',
    slots: 'Waits for a place: as many missions run as you allow.',
    runtime: 'Waits for Rex: it has not answered since the hub was restarted.',
    launching_off: 'Waits: launching agents is off on this hub. It starts when launching is on again.',
    queue: 'Waits in the queue.',
    short: { folder: 'waits for its folder', slots: 'waits for a place', runtime: 'waits for Rex', launching_off: 'launching is off', lost: 'agent may still run' },
    worktree: 'In its own directory',
    worktreeTitle: 'Starts now, on a git branch of its own from the last commit of the project.',
    share: 'Run anyway',
    shareTitle: 'Both missions will change files in the same folder.',
    show: 'Show that mission',
    held: (who) => `Not reopened: ${who} works in the same folder.`,
    heldUnsure: (who) => `Not reopened: the agent of ${who} may still run in the same folder.`,
    reopen: 'Reopen anyway',
    failed: (why) => `Could not start the mission: ${why}`,
    release: 'Free the folder',
    releaseTitle: 'Says that the agent is gone: the folder is free, and the mission can be reopened.',
    notReleased: (why) => `Could not free the folder: ${why}`,
  },
  pl: {
    quote: (name) => `„${name}”`,
    another: 'inna misja',
    folder: (who) => `Czeka, bo w tym samym folderze pracuje ${who}.`,
    behind: (who) => `Czeka w kolejce do tego folderu. Przed nią jest ${who}.`,
    unsure: (who) => `Czeka: ${who} to misja zakończona, ale jej agent może jeszcze działać w tym samym folderze.`,
    lost: 'Ta misja się zakończyła, ale jej agent może jeszcze działać.',
    lostDo: 'Najpierw zamknij jego okno, potem naciśnij „Zwolnij folder” na jej karcie.',
    lostOff: 'Folder da się zwolnić, gdy uruchamianie agentów znów będzie włączone.',
    slots: 'Czeka na wolne miejsce: działa tyle misji, ile pozwalasz.',
    runtime: 'Czeka na Rex: nie odpowiada, odkąd hub uruchomił się ponownie.',
    launching_off: 'Czeka: uruchamianie agentów jest wyłączone na tym hubie. Ruszy, gdy znów będzie włączone.',
    queue: 'Czeka w kolejce.',
    short: { folder: 'czeka na folder', slots: 'czeka na miejsce', runtime: 'czeka na Rex', launching_off: 'uruchamianie wyłączone', lost: 'agent może jeszcze działać' },
    worktree: 'W osobnym katalogu',
    worktreeTitle: 'Ruszy teraz, na własnej gałęzi gita od ostatniego commita projektu.',
    share: 'Uruchom mimo to',
    shareTitle: 'Obie misje będą zmieniać pliki w tym samym folderze.',
    show: 'Pokaż tamtą misję',
    held: (who) => `Nie wznowiono: w tym samym folderze pracuje ${who}.`,
    heldUnsure: (who) => `Nie wznowiono: w tym samym folderze może jeszcze działać agent misji ${who}.`,
    reopen: 'Wznów mimo to',
    failed: (why) => `Nie udało się uruchomić misji: ${why}`,
    release: 'Zwolnij folder',
    releaseTitle: 'Potwierdza, że agent już nie działa: folder jest wolny, a misję można wznowić.',
    notReleased: (why) => `Nie udało się zwolnić folderu: ${why}`,
  },
};

export function waitText(lang = typeof document !== 'undefined' ? document.documentElement?.lang : 'en') {
  return lang === 'pl' ? STR.pl : STR.en;
}

const find = (missions, id) => (missions ?? []).find((m) => m.mission_id === id);

/** A mission by the start of what it was asked to do. */
function nameOf(mission, t) {
  const words = [...(line(mission?.prompt) || line(mission?.spec_id))];
  if (!words.length) return t.another;
  return t.quote(words.length > MAX_NAME_CHARS ? `${words.slice(0, MAX_NAME_CHARS).join('')}…` : words.join(''));
}

/** The mission of this id by the start of what it was asked to do. */
export function missionName(id, missions, lang) {
  return nameOf(find(missions, id), waitText(lang));
}

/** What a queued mission waits for, or that the agent of an ended one may still run;
    null for any other. share says that it would start in the folder of another one,
    worktree that it can have a directory of its own,
    holder is that one when it can be shown, release that the owner can free the folder. */
export function waitView(mission, missions, lang, launchOn = true) {
  const t = waitText(lang);
  const plain = { share: false, worktree: false, holder: '', release: false };
  if (mission?.end_unconfirmed) return { ...plain, text: `${t.lost} ${launchOn ? t.lostDo : t.lostOff}`, short: t.short.lost, release: Boolean(launchOn) };
  const wait = mission?.status === 'queued' ? mission.waits_for : null;
  if (!wait) return null;
  const unsure = wait.reason === 'folder_unsure';
  if (wait.reason !== 'folder' && !unsure) return { ...plain, text: PLAIN_REASONS.has(wait.reason) ? t[wait.reason] : t.queue, short: t.short[wait.reason] ?? '' };
  const holder = find(missions, wait.mission_id);
  const say = unsure ? t.unsure : holder?.status === 'queued' ? t.behind : t.folder;
  return { ...plain, text: say(nameOf(holder, t)), short: t.short.folder, share: true, worktree: Boolean(wait.can_worktree), holder: holder?.mission_id ?? '' };
}

/** Whether the hub lets the owner stop it. One that waits here has no agent, so it can
    be stopped with launching off too. */
export function canStop(mission, launchOn) {
  return ACTIVE.has(mission?.status) && (Boolean(launchOn) || (mission.status === 'queued' && !mission.host));
}

const hasPane = (mission) => Object.keys(mission.handle ?? {}).length > 0;

/** Whether Rex can show its window, on this Mac: that of an ended mission too, while its
    agent may still run there. */
export function canFocus(mission, launchOn) {
  const open = mission?.status === 'running' || (mission?.end_unconfirmed && hasPane(mission));
  return Boolean(launchOn && open && mission.runtime_kind !== 'external' && !mission.host);
}

/** A page that shows the changes of a mission reads them again when this is another one:
    a mission that has not started has no list yet, nor one whose own directory is being
    made, also when it was stopped meanwhile. */
export function changesKey(mission) {
  const makesIts = mission.worktree
    && (mission.status === 'launching' || (mission.end_unconfirmed && !hasPane(mission)));
  return `${mission.mission_id} ${mission.started_at && !makesIts ? 'started' : mission.status}`;
}

/** What a waiting mission waits for changes without an event: Rex answers again, or the
    owner allows more of them. So while one waits, a page that is looked at asks again. */
export function watchWaits(missions, refresh, every = 30_000) {
  return setInterval(() => {
    if (!document.hidden && missions().some((m) => m.waits_for)) refresh();
  }, every);
}

/** Why a mission was not reopened: holderId works in its folder, or its agent may. */
export function heldText(holderId, missions, lang) {
  const t = waitText(lang);
  const holder = find(missions, holderId);
  return (holder?.end_unconfirmed ? t.heldUnsure : t.held)(nameOf(holder, t));
}
