# INK-23 — Zen Mode Architecture & Parallel Build Contract

- **Spec:** `docs/specs/INK-23-zen-mode-for-focused-agent-work.md`
- **Level / Mode:** `medium` · `subagents` (Wave 1 prototype → owner sign-off → Wave 2 parallel Slice A ‖ Slice B → Wave 3 integration)
- **ADR:** none (100% reversible client-side UI mode in `internal/web/` obeying accepted `ADR 0012`, `ADR 0016`, `ADR 0017`, `ADR 0020`, `ADR 0022`, `ADR 0023`)
- **Backend / Server Mechanism:** none (zero API schema, eventlog, or DB changes; fixes existing `'OrdersUpdated'` reception in client SSE worker/client)

This file is the **single shared contract** read by Wave 2 Slice A, Wave 2 Slice B, Wave 3 integration, and the reviewer. Both parallel slices in Wave 2 own strictly disjoint files and program against the exact function signatures, DOM IDs, CSS classes, and data shapes defined below.

---

## 1. Wave & File Ownership Map (100% Disjoint in Wave 2)

| Wave | Owner | Tasks | Files (`create` / `modify`) |
|---|---|---|---|
| **Wave 1** | Prototype builder | **T1** (+ owner visual sign-off) | `create` `.data/qa/INK-23/prototype/index.html`<br>`create` `.data/qa/INK-23/prototype/zen-prototype.css`<br>`create` `.data/qa/INK-23/prototype/zen-prototype.js` |
| **Wave 2 — Slice A** | Dev A (Pure state & timeline engine) | **T2**, **T3** | `create` `internal/web/assets/app/zen-state.js`<br>`create` `internal/web/tests/zen-state.test.mjs`<br>`modify` `internal/web/assets/mission-timeline.js`<br>`create` `internal/web/tests/zen-timeline.test.mjs` |
| **Wave 2 — Slice B** | Dev B (Styles, i18n & Zen controller) | **T4**, **T5** | `create` `internal/web/assets/styles/10-zen.css`<br>`modify` `internal/web/assets/steward/i18n.js`<br>`create` `internal/web/assets/app/zen-controller.js` |
| **Wave 3** | Integrator | **T6**, **T7** | `modify` `internal/web/assets/index.html`<br>`modify` `internal/web/assets/app/orders.js`<br>`modify` `internal/web/assets/app/workflow-metrics.js`<br>`modify` `internal/web/assets/core/sse-worker.js`<br>`modify` `internal/web/assets/core/realtime.js`<br>`modify` `internal/web/assets/steward.js`<br>`modify` `internal/web/assets/steward-tools.js`<br>`modify` `internal/web/assets/app.js`<br>`create` `internal/web/tests/zen-controller.test.mjs`<br>`modify` `internal/web/web_test.go` |

**Disjointness invariant:** Slice A and Slice B share **zero** files. Slice B (`zen-controller.js`) imports from `./zen-state.js` and `../mission-timeline.js` strictly using the signatures in §2 and §3 below.

---

## 2. Exported Contract: `internal/web/assets/app/zen-state.js` (Slice A → Slice B)

Zero-DOM pure module (safe to import directly in `node --test` via relative imports; never reads `document` or `window` directly — `storage` and `now` are always passed as optional parameters with safe defaults).

### Constants
- `ZEN_MODE_STORAGE_KEY = 'agentink-zen-mode:v1'`
- `ZEN_SCOPE_STORAGE_KEY = 'agentink-zen-scope:v1'`
- `ZEN_PINNED_TABS_KEY = 'agentink-zen-pinned-tabs:v1'`
- `ZEN_DISMISSED_TABS_KEY = 'agentink-zen-dismissed-tabs:v1'`
- `ZEN_TAB_ORDER_KEY = 'agentink-zen-tab-order:v1'`
- `ZEN_RECENT_TERMINAL_WINDOW_MS = 2 * 60 * 60 * 1000` (2 hours)
- `ZEN_PINNED_TABS_LIMIT = 20`
- `ZEN_SILENCE_THRESHOLD_MS = 2 * 60 * 1000` (show silence badge when `>= 2m`)
- `ZEN_STALE_RUNNING_THRESHOLD_MS = 3 * 60 * 1000` (downgrade silent `running` mission with 0 active shells & 0 active subagents to idle/waiting instead of lying `Pracuje`)
- `ZEN_SLASH_ACTIONS` — 5 curated quick commands (each `{ id, cmd, labelKey, descKey, template: { en, pl } }`):
  - `/status` — ask agent for current progress & blockers
  - `/diff` — ask agent to summarize modified files & test status
  - `/test` — ask agent to run targeted tests for changed files
  - `/pause` — ask agent to finish current step and wait for instructions
  - `/summarize` — ask agent for a concise summary of work so far

### Functions & Return Shapes

1. `classifyZenTabState(mission, matchedQuestions = [], linkedSpec = null, nowMs = Date.now())`
   - Returns `'decision' | 'waiting' | 'working' | 'finished' | 'stopped'` (plus helper `describeZenTabState(mission, matchedQuestions, linkedSpec, nowMs)` returning `{ state, reasonKey, isIdleStale, specDoneWhileOpen, specBlocked }`):
     - `'finished'` if `mission.status === 'finished'` OR `mission.activity_state === 'ended'` (agent ended session while Rex pane stayed open!).
     - `'stopped'` if `mission.status === 'stopped' || mission.status === 'failed'`.
     - `'decision'` if `mission.activity_state === 'awaiting_permission' || matchedQuestions.length > 0`.
     - `'finished'` (`specDoneWhileOpen: true`) if `linkedSpec?.status === 'done'` AND `mission.shell_count === 0 && mission.subagent_count === 0` AND (`mission.activity_state === 'awaiting_prompt'` OR silence `>= ZEN_SILENCE_THRESHOLD_MS`) — prevents a finished spec's open terminal from masquerading as actively working!
     - `'waiting'` (`specBlocked: true`) if `linkedSpec?.status === 'blocked'` AND `mission.shell_count === 0 && mission.subagent_count === 0` — paused at a workflow stage shows clearly as waiting/paused instead of working!
     - `'waiting'` if `mission.activity_state === 'awaiting_prompt'`.
     - `'waiting'` (`isIdleStale: true`) if `mission.status === 'running'` AND `(mission.shell_count || 0) === 0 && (mission.subagent_count || 0) === 0` AND silence (`nowMs - lastActivityMs`, using `mission.activity_since || mission.last_item_at || mission.updated_at`) `>= ZEN_STALE_RUNNING_THRESHOLD_MS` (3 min) — prevents a quiet/idle `running` pane from falsely displaying green `Pracuje`!
     - `'working'` otherwise (`queued`, `launching`, `running` with recent activity or live shells/subagents).
   - Note: Scout expeditions are excluded from Zen tabs (`state.missions` only).

2. `formatSilenceDuration(activitySinceIso, nowMs = Date.now(), lang = 'en')`
   - Parses `activitySinceIso`; returns `''` if missing, invalid, or `< ZEN_SILENCE_THRESHOLD_MS`.
   - Returns concise localized string (e.g. `en`: `'quiet 4m'` / `'quiet 1h 12m'`; `pl`: `'cisza 4m'` / `'cisza 1g 12m'`).

3. `extractCapturedCommands(mission, activityRecords = [])`
   - Merges live telemetry (`mission.shells`, `mission.finished_shells` when non-terminal) with shell-tool records from `activityRecords` (`kind` in `'tool_start' | 'tool_end' | 'tool_failed'` where `tool.toLowerCase()` is `'run_command' | 'bash' | 'shell'`, parsing `CommandLine` / `command` / `toolSummary` from JSON `rec.input?.text`, matching `internal/agents/domain/activity_decider.go:96-129`).
   - Guarantees terminal (`finished`/`stopped`/`failed`) and post-restart tabs retain captured commands even though `internal/agents/domain/missions.go:874-891` strips `shells`/`finished_shells` on terminal missions.
   - Deduplicates by `(command, startedAt)` / `pid` while preserving recency order.
   - Returns `{ active: CapturedCmd[], finished: CapturedCmd[], latest: string }`, where each `CapturedCmd` has `{ command, status: 'running' | 'done' | 'failed', pid, source, startedAt, finishedAt }`.

4. `matchQuestionsToMissions(missions = [], pendingInbox = [])`
   - Matches each pending `InboxRow` (`q`):
     1. Exact match `q.mission_id && m.mission_id === q.mission_id` first.
     2. Fallback `(!q.mission_id) && q.spec_id && m.spec_id === q.spec_id && m.project === q.project` (if multiple missions match the same spec, attaches to the newest active one, else newest terminal one).
     3. Unmatched rows go into `unattached`.
   - Returns `{ byMissionId: Map<string, InboxRow[]>, unattached: InboxRow[] }`.

5. `syncPinnedFinishedTabs({ missions, storage, nowMs = Date.now(), prevActiveIds = new Set() })`
   - Loads `pinned` (`string[]`) and `dismissed` (`string[]`) safely from `storage`.
   - Auto-pins any mission `m` with terminal status (`finished | stopped | failed`) when NOT in `dismissed` AND either:
     - `prevActiveIds.has(m.mission_id)` (transitioned from active while watched), OR
     - `m.finished_at` (or `m.updated_at`) is within `ZEN_RECENT_TERMINAL_WINDOW_MS` (2 hours) of `nowMs`.
   - Prunes any ID from `pinned` and `dismissed` that is no longer present in `missions` (prevents unbounded growth when missions age out of `/v1/missions?limit=500`).
   - Enforces FIFO cap `ZEN_PINNED_TABS_LIMIT` (20) on `pinned`.
   - Persists updated arrays back to `storage` (ignoring storage errors) and returns `{ pinnedIds: string[], dismissedIds: string[], nextActiveIds: Set<string> }`.

6. `dismissPinnedTab(missionId, storage)` / `dismissAllFinishedTabs(missions, storage)`
   - Removes target ID(s) from `agentink-zen-pinned-tabs:v1`, adds them to `agentink-zen-dismissed-tabs:v1`, persists, and returns updated `{ pinnedIds, dismissedIds }`.

7. `selectVisibleZenTabs({ missions, pendingInbox, pinnedIds, specs = [], nowMs = Date.now(), scope = 'all', projectFilter = '', customOrder = [] })`
   - Filters `state.missions` to active (`queued | launching | running`) OR `pinnedIds.includes(m.mission_id)`.
   - Matches each mission's `spec_id` against `specs` (`s.id === m.spec_id`) and passes `linkedSpec` and `nowMs` into `describeZenTabState(...)`.
   - Applies `scope === 'project' && projectFilter` filter when selected.
   - Default sort by urgency then recency: `decision` → `waiting` → `working` → `finished` → `stopped`, tie-breaking by `updated_at` desc.
   - When `customOrder` (`string[]` of mission IDs) is non-empty, preserves the owner's dragged/moved order for any visible ID present in `customOrder`, placing newly seen tabs according to urgency/recency after (or ahead if `decision` — deterministic rule: explicit `customOrder` indices first in exact saved order, then unordered tabs sorted by urgency/recency).
   - Returns `{ tabs: ZenTabModel[], unattachedQuestions: InboxRow[], finishedPinnedCount: number }` where each `ZenTabModel` has `{ mission, id, state, stateReasonKey, isIdleStale, specDoneWhileOpen, specBlocked, linkedSpec, questions, silenceLabel, latestCommand, isTerminal, canSend, canFocus, canStop, canReopen }`.

8. `reorderZenTabs(currentIds = [], fromId, toId, position = 'before')` & `moveZenTabByDelta(currentIds = [], activeId, delta)`
   - Pure array reorder helpers supporting mouse drag-and-drop (`before`/`after` target) and keyboard `<` / `>` (`delta: -1 | +1`), returning a new deduplicated `string[]` without mutating inputs.

9. `createNeovimChordState()` / `stepNeovimChord(chordState, key, nowMs)`
   - Pure state machine (1000ms chord timeout) parsing Neovim-style tab shortcuts outside text inputs:
     - `gt` (next tab), `gT` (prev tab), `1gt`..`9gt` (jump to 1-indexed tab N), `g0` (first tab), `g$` (last tab), `g<` (previous/last-visited tab)
     - `gc` (`Chat` sub-view), `gs` (`Stream` sub-view), `gd` (`Diff` sub-view), `gx` (dismiss terminal tab)
     - `<` (move active tab left), `>` (move active tab right)
   - Returns `{ nextState, action, pendingLabel }` (e.g. `pendingLabel: 'g…'` or `'2g…'` while awaiting completion).

10. `groupTimelineRecords(records = [])`
   - Pure helper classifying contiguous runs of tool/reasoning records (`tool_start`, `tool_end`, `tool_failed`, `thinking`) into `{ kind: 'tool_group', records, toolCount, commandCount, fileCount }` vs `{ kind: 'record', record }`.
   - Used by both `mission-timeline.js` (`groupTools: true`) and unit tests.

11. `buildCommandPickerItems({ orders = [], query = '', lang = 'en' })`
   - Combines `ZEN_SLASH_ACTIONS` (`group: 'slash'`) and `orders` (`group: 'order'`, extracting `vars` using `extractTemplateVars` logic for `{{var}}`).
   - Filters by case-insensitive substring match on `cmd`, `name`, `role`, `tags`, `prompt`.
   - Returns `{ slash: PickerItem[], orders: PickerItem[] }` where each `PickerItem` has `{ id, group, label, subtitle, insertText, firstVarRange: [start, end] | null }`.

12. `loadZenPreference(key, fallback, storage)` / `saveZenPreference(key, value, storage)`
    - Safe `localStorage` wrappers with corrupt-JSON / `SecurityError` fallback.

---

## 3. Extended Contract: `internal/web/assets/mission-timeline.js` (Slice A → Slice B)

`createTimelineView(opts)` stays 100% backward-compatible when new options are omitted (`Missions` view and `#timeline-dialog` are untouched in behavior).

New optional options on `createTimelineView`:
- `groupTools = false`: when `true`, contiguous `tool_start`/`tool_end`/`tool_failed`/`thinking` records render inside a collapsible `<details class="timeline-tool-group"><summary>...</summary><ul class="timeline-tool-group-list">...</ul></details>`.
  - **Incremental SSE rule:** when new records arrive via `loadMore()`, if the last child of `listEl` is already a `.timeline-tool-group` and the incoming record is a tool/thinking record, append it into that existing `<details>`'s inner list and update its `<summary>` text in place — **preserving `details.open`** so expanding a group while the agent is still running never collapses it on the next SSE tick!
- `onUnreadChange = null`: `(count: number) => void` called whenever unread count changes.
  - **Pagination rule:** an `initialLoad` boolean spans the entire `tl.after === 0` `for (;;)` pagination loop so missions with `> 500` records auto-scroll to the bottom and report `unread = 0` on initial open.
  - **Bottom threshold:** `24` px (`listEl.scrollTop + listEl.clientHeight >= listEl.scrollHeight - 24`). When scrolled above 24 px, appending new SSE records preserves `scrollTop` and increments `unreadCount`.
  - **Passive scroll listener:** attached to `listEl` (`{ passive: true }`); scrolling back within 24 px of bottom resets `unreadCount` to `0` and calls `onUnreadChange(0)`.
- `onRecordsChange = null`: `(records: MissionActivity[]) => void` called after records are loaded/appended so Zen Mode immediately refreshes terminal/live captured commands.

New returned methods on `createTimelineView`:
- `scrollToBottom()`: sets `listEl.scrollTop = listEl.scrollHeight`, resets `unreadCount = 0`, calls `onUnreadChange?.(0)`.
- `getRecords()`: returns shallow copy of cached activity records for the currently attached mission (cleared on `detach()` / `attach()`).
- `setGroupTools(enabled: boolean)`: switches between grouped Zen `Chat` axis (`true`) and ungrouped raw `Stream` mode (`false`) in place on cached records without dropping the SSE stream or reloading from scratch.

---

## 4. Exported Contract: `internal/web/assets/app/zen-controller.js` (Slice B → Wave 3)

```js
export function createZenController(deps)
```
### Required `deps`
- DOM & utilities: `el`, `apiFetch`, `showBanner`, `refreshAll`
- State getters: `getMissions`, `getProjects`, `getProjectFilter`, `getPendingInbox`, `getHubStatus`, `getOrders`, `getHosts`, `getSpecs`
- Actions: `sendMissionInput`, `focusMission`, `stopMission`, `reopenMission`, `openMissionDialog`, `openQuestionDialog`, `onOpenFile`, `onOpenCode`, `askStewardAboutDecision`, `onExitZen`, `onToggleSteward`, `onActiveMissionChange`
- Optimistic sync: `onQuestionsAnswered` (wires into `missionsController.optimisticMarkAnswered` & `invalidateResume`)

### Returned Controller Methods
- `bindEvents()` — wires topbar buttons, keyboard shortcuts (`[`, `]`, `Alt+1..9`), and language `MutationObserver`
- `setVisible(visible: boolean)` — attaches/detaches `createTimelineView` SSE stream, starts/stops the 60s silence-timer refresh interval, hides `createMissionChanges` CodeMirror instance on exit
- `render()` — reconciles tabs, unattached Inbox pill, active mission header, inline decision card, Changes/Commands strip, and composer state
- `selectMission(missionId: string)` — switches active Zen tab
- `invalidateDecisions()` — clears/refreshes cached `GET /v1/questions/{id}` payload on `QuestionAsked`/`AnswerConfirmed`/`QuestionWithdrawn` SSE
- `refreshOrders()` — refreshes command picker catalog when `OrdersUpdated` or `ordersController` notifies
- `insertIntoChat(mdText: string): boolean` — inserts CodeMirror review text into `#zen-chat-input` when Zen Mode is visible
- `handleEscape(): boolean` — closes open Zen popovers (command picker → changes/commands drawer → expanded inline decision form) and returns `true` if handled (never exits Zen Mode on `Esc`)
- `isInPermissionContext(digit: number): boolean` — returns `true` when `digit` is `1..4` and active Zen tab has `awaiting_permission` (protects `1–4` permission keys)
- `getActiveMissionSnapshot()` — returns `{ mission_id, project, profile, status, state, activity_tool, latest_command, pending_decisions }` or `null` for `getEstateSnapshot().activeZenMission`

### Inline Decision Card Rules (Q5 = A)
- Fetches full question payload via `GET /v1/questions/{id}` guarded by monotonic `fetchSeq` (`if (seq !== decisionState.fetchSeq) return`), showing explicit loading and error states.
- Reuses `buildQuestionAnswerControls`, `syncAnswerModeUIForForm`, `readAnswerFormFields`, `validateAnswerSubmission`, and `buildConfirmAnswerPayload` from `./question-dialog.js` with distinct `ZEN_DECISION_IDS` (`zen-q-answer-form`, `zen-q-clear-choice-btn`, `zen-q-note-input`, `zen-q-clarify-hint`, `zen-q-submit-btn`, `zen-q-form-error`) so DOM IDs never collide with `#question-dialog` or `#inbox-detail-pane`.
- Shows `roundBanner` when `q.round_id` has `> 1` pending questions (`Pytanie X z N w rundzie`) with an explicit **"Pełna runda" / "Full round"** button calling `openQuestionDialog(q.question_id)` for batch `/v1/questions/confirm-batch` submission.
- Includes **"Zapytaj Zarządcę" / "Ask Steward"** calling `askStewardAboutDecision(q)` while keeping the inline card open beside `#steward-sheet`.

### Per-Tab Sub-View (`Chat` | `Stream` | `Diff`), Work Stage Strip, Drag-Reorder & Neovim Keyboard Rules
- **Per-tab sub-view switch (`Chat` | `Stream` | `Diff`):** rendered in `.zen-agent-header` as a segmented control (`role="tablist"`), remembered per `mission_id` in memory (default `'chat'`):
  - `'chat'`: `timeline.setGroupTools(true)` — clean conversation axis with collapsible tool groups + inline decision card + smart scroll `↓ N nowych` + `#zen-stage-strip` + composer.
  - `'stream'`: `timeline.setGroupTools(false)` — raw ungrouped live activity stream ("jak normalnie") + smart scroll `↓ N nowych` + `#zen-stage-strip` + composer.
  - `'diff'`: mounts full in-tab file changes & CodeMirror diff workspace (`createMissionChanges`, `mission-changes.js:271` with bounded scrollable/filterable file list scaling cleanly to 15–40+ files and critical modules pinned first) + captured shell commands panel inside the active tab pane beside docked `#steward-sheet` (never opens a blocking modal `<dialog>`).
- **Bottom Work Stage & Telemetry Strip (`#zen-stage-strip`, shown in `Chat`/`Stream` above composer):**
  - Never lists individual changed file chips (which overflow on large diffs). Instead displays 3 bounded zones on one crisp line:
    1. **Work stage:** for spec-linked missions (`m.spec_id` matched against `getSpecs()`), shows spec ID + current stage/status & mini step progress (`An → Re → Ar → [Dev] → QA`); for ad-hoc missions shows mission phase/runtime (`Misja · Pracuje` / `Zakończony · exit 0` / `Zatrzymany · exit 1`).
    2. **Latest captured command:** 1 truncated monospace chip (clicking jumps to commands in `Diff`).
    3. **Single compact Changes summary pill:** e.g. `Zmiany: 14 plików (+412 -88) · 1 krytyczny → Diff` (clicking switches the active tab straight to `'diff'`).
- **No language toggle in Zen topbar:** language switching remains exclusively in `#profile-dialog` (`#profile-lang-bar`, `INK-11` invariant).
- **Mouse drag-and-drop tab reordering:** every `.zen-tab` is `draggable="true"` with pure-CSS drop indicator classes (`.is-dragging`, `.is-drag-before`, `.is-drag-after` — zero inline `style=`), calls `reorderZenTabs` and persists `agentink-zen-tab-order:v1`, plus horizontal mouse-wheel scroll on `.zen-tabbar`.
- **Neovim-style tab keyboard navigation:** active in Zen Mode when focus is outside `<input>`/`<textarea>`/`<select>`/`[contenteditable]` and no `<dialog>`/popover is open (and respecting `1–4` permission keys when `awaiting_permission`): `gt` (next tab), `gT` (prev tab), `1gt`..`9gt` (Nth tab), `g0` (first), `g$` (last), `g<` (last-visited tab), `gc` / `gs` / `gd` (`Chat`/`Stream`/`Diff`), `gx` (dismiss terminal tab), `<` / `>` and `Alt+Shift+←/→` (move active tab left/right), keeping `[` / `]` and `Alt+1..9` working. Shows a compact pending-chord pill (`g…` / `2g…`) in the tabbar right corner.
- **Command Picker:** Typing `/` at position 0 of `#zen-chat-input` or clicking `#zen-cmd-picker-btn` opens `#zen-cmd-popover` positioned with `position: fixed` (anchored via `getBoundingClientRect()` using CSSOM `node.style.*` so it escapes any `overflow` container per `impeccable/reference/operate.md`).
- Selecting a command or Order **inserts** text into `#zen-chat-input` (never auto-sends) and selects the first `{{var}}` placeholder via `setSelectionRange(start, end)` when present.
- When `!canSend`, `#zen-chat-input` and `#zen-chat-send` are disabled with an explicit localized reason badge (`#zen-readonly-reason`) explaining why (`finished`/`stopped`, `external` hook mission, or agent launch disabled).

---

## 5. Wave 3 Shell & Steward Integration Contract (T6)

1. **`internal/web/assets/index.html`:**
   - Add `#zen-toggle-btn` in `.top-bar` (`data-i18n="zenMode"`, title `Zen Mode (⌘\ / Ctrl+\)`).
   - Add `<section id="view-zen" class="zen-shell" aria-label="Zen Mode" hidden>` inside `#main-content`.
   - Preserve ALL existing 9 `.view-panel` sections, 6 `.area-views` bars, 9 `.explain-btn` buttons, and `#profile-lang-bar` exclusively inside `#profile-dialog`.
2. **`internal/web/assets/app/orders.js`:**
   - Accept optional `onOrdersChanged` callback in `createOrdersController(ctx)`.
   - Invoke `onOrdersChanged?.([...orders])` after `load()` and mutations.
   - Return `getOrders: () => [...orders]` on the controller object.
3. **`internal/web/assets/core/sse-worker.js` & `internal/web/assets/core/realtime.js`:**
   - Add `'OrdersUpdated'` to `EVENT_TYPES` (`sse-worker.js`) and `DEFAULT_HUB_EVENTS` (`realtime.js`), matching `app.js:1211`.
4. **`internal/web/assets/app/workflow-metrics.js`:**
   - Support `'zen'` in `hashToView('#zen')` and `viewToHash('zen')`.
5. **`internal/web/assets/steward.js` & `internal/web/assets/steward-tools.js`:**
   - `activeTabContextChip()` (`steward.js:450-459`): when `snap.zenMode && snap.activeZenMission`, display chip `Zen: <profile> · <project> (<state>)` and enrich `promptNote` with `mission_id`, `state`, `latest_command`, `pending_decisions`.
   - `buildEstateContextSnapshot()` (`steward-tools.js:139-148`): append a `Zen Mode` line when `snap.zenMode` is true so Steward sees the active Zen agent even if the user detached the context chip.
6. **`internal/web/assets/app.js`:**
   - `enterZenMode()` / `exitZenMode()`: toggle `is-zen-mode` on `document.body` and `#app-workspace`, hide/show `#view-zen` vs active full view, call `missionsController.setVisible(false)` on enter (preventing duplicate activity `EventSource`) and restore `missionsController.setVisible(state.view === 'missions')` on exit, call `zenController.setVisible(true/false)`, never close or reset `#steward-sheet` (`ADR 0023`).
   - `--topbar-h` sync (`app.js:2436-2446`): measure `.zen-topbar` when in Zen Mode (with `Math.max(40, ...)` floor instead of `48`) and `.top-bar` in Full Mode, observing both via `ResizeObserver` so `#steward-sheet` sits 0 px flush in both modes.
   - Boot precedence (Q7 = A): explicit URL hash (`#missions`, `#village`, etc.) wins over `localStorage['agentink-zen-mode:v1']`; `#zen` or empty hash with saved `agentink-zen-mode:v1 === '1'` boots into Zen Mode.
   - `hashchange`: entering `#zen` activates Zen Mode; navigating to any other `#view` exits Zen Mode cleanly.
   - Steward `spotlight_in_panel` / `navigate_to_view` targeting a non-Zen view auto-exits Zen Mode first.
   - `codeReviewModal.onInsertReview`: route to `zenController.insertIntoChat(mdText)` first when Zen Mode is active.
   - Shortcuts: `⌘\` / `Ctrl+\` toggles Zen Mode anywhere (including inside inputs); `1–9` rail shortcuts are suppressed in Zen Mode; `Esc` runs `zenController.handleEscape()` before modal/Steward dismissal; `isInPermissionPromptContext(digit)` delegates to `zenController.isInPermissionContext(digit)` when in Zen Mode.

---

## 6. Client-Side `localStorage` Lifecycle Table

All keys are disposable browser UI preferences (`Mechanism: none` on the hub). Every read/write goes through `try/catch` (`safeStorageGet/Set`) so private browsing or disabled storage degrades cleanly to in-memory session state without throwing.

| Key | Value Shape | Created / Updated | Eviction / Prune / Cap | Explicit Clear | Corrupt JSON / Missing Storage |
|---|---|---|---|---|---|
| `agentink-zen-mode:v1` | `'1' \| '0'` | On Zen toggle (`#zen-toggle-btn`, `⌘\`, exit button, `#zen` hash) | Overwritten on toggle; explicit non-`#zen` URL hash overrides on boot | Clicking `← Pełny panel` or `⌘\` writes `'0'` | Defaults to `'0'` (Full Mode) |
| `agentink-zen-scope:v1` | `'all' \| 'project'` | On clicking Zen scope toggle (`Wszystkie \| <project>`) | Single scalar value; falls back to `'all'` if selected project is empty | Clicking `Wszystkie` writes `'all'` | Defaults to `'all'` |
| `agentink-zen-pinned-tabs:v1` | JSON `string[]` (mission IDs, newest first) | When active mission becomes terminal OR on Zen entry for terminal missions with `finished_at >= now - 2h` not in `dismissed` | Pruned on every sync against current `/v1/missions` IDs; FIFO capped at `20` entries | `×` removes 1 ID; `Zamknij zakończone` empties array | Reset to `[]`, re-derived from active + 2h window |
| `agentink-zen-dismissed-tabs:v1` | JSON `string[]` (dismissed terminal mission IDs) | On clicking `×` on a finished/stopped tab or `Zamknij zakończone` | Pruned on every sync against current `/v1/missions` IDs; capped at `100` entries | Automatically cleared as dismissed missions age out of `/v1/missions` | Reset to `[]` |
| `agentink-zen-tab-order:v1` | JSON `string[]` (custom visual order of mission IDs) | On mouse drag-drop tab reorder or `<` / `>` keyboard tab move | Pruned on every sync against visible/current `/v1/missions` IDs; capped at `100` entries | Re-ordered on next drag/move; pruned as missions age out | Reset to `[]` (falls back to default urgency/recency order) |

---

## 7. Strict CSP, Design (`impeccable` *Operate*) & Test Guardrails

1. **Strict CSP (`internal/web/web_test.go:1680-1914`):**
   - Zero `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `setAttribute('style', ...)`, `.cssText`, inline `style=`, or inline `on*=`.
   - Zero `https?://` strings anywhere in non-vendor `.js`, `.css`, or `index.html` — **even inside comments** (only `http://www.w3.org/2000/svg` and the `web_test.go:1680-1693` allowlist pass `TestWebHandler_INK11StrictCSPWalkAndAreaViewsInvariants`).
   - Dynamic coordinates (e.g. `#zen-cmd-popover` fixed positioning) MUST use CSSOM (`node.style.left = ...`, `node.style.top = ...`).
2. **Design System & `impeccable` (*Operate*):**
   - Light Parchment (`#f8f3e6`) default, Evening Dark (`#15180f`) via `:root[data-theme="dark"]` tokens in `00-tokens.css` (never `@media (prefers-color-scheme: dark)`).
   - Palette discipline (`DESIGN.md`): Moss (`#3d5c2b`) ONLY for primary CTA / active Zen cue; Sage (`#b3c888` / `#1f2713`) for `Zakończony` / confirmed; Attention (`#f5ddd5` / `#cf9686`) + Warning (`#754a06`) for `Decyzja/Zgoda` and `Czeka na odpowiedź`; Terracotta (`#96311f`) for `Zatrzymany/Błąd` and `critical` stamps; Lavender (`#56467f` / `#e4dbee`) exclusively for agent tool badges & Steward.
   - Typography: `Vollkorn` headings & option keys, `Nunito` body/labels (`>= 11px`), `DejaVu Sans Mono` commands/paths/silence timers.
   - Single scroll container: `#zen-timeline-list` (`flex: 1 1 auto; min-height: 0; overflow-y: auto`) is the sole vertical scroll region inside `#view-zen` — zero double scrollbars on desktop `1440×900` or mobile `390×844`.
   - Motion: `150–200ms` state transitions only; zero decorative animations; honor `@media (prefers-reduced-motion: reduce)`.
   - Language: all Zen strings live in `PANEL_I18N.en` and `PANEL_I18N.pl` (`steward/i18n.js`); `#profile-lang-bar` stays exclusively in `#profile-dialog`.
3. **Node ESM Unit Tests (`internal/web/tests/*.test.mjs`):**
   - Any `.test.mjs` importing modules that reference `/assets/...` MUST register `node:module` `registerHooks` mapping `/assets/` to `../assets/` (same pattern as `internal/web/tests/mission-view.test.mjs:10-16`).
   - Every single-test proof must print explicit `PASS` (0 failed, 0 skipped).
