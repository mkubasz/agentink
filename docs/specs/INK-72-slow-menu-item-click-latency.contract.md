# INK-72 Contract — Menu Click Latency Fix (Cross-Slice Specification)

This working contract is the single shared source of truth for the two disjoint developer slices implementing [INK-72](INK-72-slow-menu-item-click-latency.md). It uses RFC 2119 requirement keywords (**MUST**, **MUST NOT**, **SHOULD**, **MAY**). It is deleted when INK-72 closes (`docs/specs/README.md`).

---

## 1. Slice Ownership (Disjoint File Boundaries)

No file MAY be modified by both slices:

- **Slice 1 — Go backend & Wails shell:**
  - `internal/platform/api/activity.go` (`modify`)
  - `internal/platform/activitylog/store.go` (`modify`)
  - `internal/platform/activitylog/store_test.go` (`modify`)
  - `internal/agents/recordactivity/command.go` (`modify`)
  - `internal/agents/recordactivity/handler.go` (`modify`)
  - `internal/agents/recordactivity/handler_test.go` (`modify`)
  - `desktop/wails/cmd/agentink/panel_other.go` (`modify`)
  - `desktop/wails/cmd/agentink/panel_other_test.go` (`create`)
- **Slice 2 — Frontend UI:**
  - `desktop/ui/assets/core/view-scheduler.js` (`create`)
  - `desktop/ui/assets/app.js` (`modify`)
  - `desktop/ui/assets/mission-timeline.js` (`modify`)
  - `desktop/ui/assets/missions.js` (`modify`)
  - `desktop/ui/assets/styles/05-scout-knowledge.css` (`modify`)
  - `desktop/ui/assets/app/village-renderer.js` (`modify`)
  - `desktop/ui/assets/app/village.js` (`modify`)
  - `desktop/ui/assets/scout-map.js` (`modify`)
  - `desktop/ui/assets/scout.js` (`modify`)
  - `desktop/ui/tests/view-switch.test.mjs` (`create`)
  - `desktop/ui/tests/zen-timeline.test.mjs` (`modify`)
  - `desktop/ui/tests/mission-view.test.mjs` (`modify`)
  - `desktop/ui/tests/village.test.mjs` (`modify`)
  - `desktop/ui/tests/scout.test.mjs` (`modify`)

---

## 2. HTTP & Store Contract — `GET /v1/missions/{id}/activity` (D1 A)

### 2.1 Wire Schema (`internal/platform/api/activity.go`)
- `api.MissionActivityPage` **MUST** add one optional pointer field:
  ```go
  HasMoreBefore *bool `json:"has_more_before,omitempty"`
  ```
- Existing fields (`records`, `state`, `since`, `next_after`, `total_records`, `total_matched`, `filtered`) **MUST NOT** change names, types, or semantics.
- When the request uses `tail` or `before`, `has_more_before` **MUST** be populated as a non-nil pointer (`true` or `false`) so it is always serialized in JSON.
- When the request uses legacy forward paging (`after` / default) or filtered search (`q` / `kind`), `has_more_before` **MUST** remain `nil` (omitted from JSON) so legacy responses are byte-for-byte unchanged.

### 2.2 Query Parameters & Validation (`internal/agents/recordactivity/command.go`, `handler.go`)
- `recordactivity.Read` **MUST** add `Tail int` and `Before int64`.
- `ServeRead` **MUST** parse optional integer query parameters `tail` and `before` alongside existing `after`, `limit`, `q`, `kind`:
  - `tail`: optional positive integer (`1 <= tail <= MaxLimit`; values `> MaxLimit` clamp to `MaxLimit = 500`; non-integer or `<= 0` when explicitly provided **MUST** return HTTP `400 Bad Request`).
  - `before`: optional positive integer (`before > 0`; non-integer or `<= 0` when explicitly provided **MUST** return HTTP `400 Bad Request`). `limit` defaults to `DefaultLimit` (`200`) and clamps to `MaxLimit` (`500`).
  - Mutually exclusive parameter combinations **MUST** return HTTP `400 Bad Request`:
    - `tail` combined with `after` (when `after` is explicitly supplied in query)
    - `tail` combined with `before`
    - `after` (explicitly supplied) combined with `before`
    - `tail` or `before` combined with a non-empty `q` or non-`"all"` `kind` filter
- Records returned by `tail` or `before` **MUST** be ordered in **ascending `seq` order** (oldest to newest within the page), matching forward paging.
- `next_after` **MUST** equal the `seq` of the newest record in the returned page (or `0` when the page is empty).

### 2.3 Store Reverse Chunk Readers (`internal/platform/activitylog/store.go`)
- `Store.ReadTail(id string, limit int) (recs []api.MissionActivity, hasMoreBefore bool, err error)` and `Store.ReadBefore(id string, before int64, limit int) (recs []api.MissionActivity, hasMoreBefore bool, err error)` **MUST**:
  - Validate `id` with `s.path(id)` and return `ErrBadID` / `ErrNotFound` identically to `Read()`.
  - Execute **lock-free** (no `s.acquire` mutex, matching `Read()`) by reading fixed chunks backwards from EOF (`os.File.ReadAt`).
  - Assemble lines spanning multiple chunks up to `MaxRecordBytes` (`1 << 20`, 1 MiB) without truncation or OOM.
  - Skip torn or unparseable trailing lines silently (matching `Read()`).
  - In `ReadBefore`, use `peekSeq(line)` to skip lines with `seq >= before` without full JSON decoding, then collect up to `limit` valid records with `seq < before`.
  - Detect `hasMoreBefore` accurately by checking whether at least one valid record with `seq < recs[0].Seq` exists earlier in the file (never guessing `len == limit`).
  - Return `recs` in ascending `seq` order.

### 2.4 Scout Expedition `stateOf` Optimization (`internal/agents/recordactivity/handler.go`)
- When `h.missions.Get(id)` misses (Scout expeditions), `stateOf` **MUST NOT** call `h.store.All(id)` on every `?tail=` or `?before=` read.
- Instead, `stateOf` **MUST** fold activity state from tail records (reusing already-read tail records on `?tail=` reads or calling `ReadTail(id, DefaultLimit)`), applying `activity.EndedAt(st, at)` when `h.ended != nil` reports a terminal timestamp, and falling back to `h.store.All(id)` **only** if `st.State == ""` and `hasMoreBefore == true`.

### 2.5 `GIVEN/WHEN/THEN` Scenarios (API & Store)
- **S1 — Tail read on large file:**
  - **GIVEN** a mission activity file with 1,200 records (`seq` 1..1200), including at least one record >64 KiB and an incomplete trailing line without a newline
  - **WHEN** `GET /v1/missions/{id}/activity?tail=200` is called
  - **THEN** HTTP `200` returns `records` with `seq` 1001..1200 in ascending order, `next_after: 1200`, `has_more_before: true`, and the torn line is skipped.
- **S2 — Tail read when file fits in window:**
  - **GIVEN** a mission activity file with 50 records (`seq` 1..50)
  - **WHEN** `GET /v1/missions/{id}/activity?tail=200` is called
  - **THEN** HTTP `200` returns `records` with `seq` 1..50, `next_after: 50`, and `has_more_before: false` (explicit JSON `false`, NOT omitted).
- **S3 — Before paging to start of file:**
  - **GIVEN** a mission activity file with 500 records (`seq` 1..500)
  - **WHEN** `GET /v1/missions/{id}/activity?before=201&limit=200` is called
  - **THEN** HTTP `200` returns `records` with `seq` 1..200 in ascending order, `next_after: 200`, and `has_more_before: false`.
- **S4 — Before at seq 1:**
  - **GIVEN** a mission activity file with records starting at `seq` 1
  - **WHEN** `GET /v1/missions/{id}/activity?before=1&limit=200` is called
  - **THEN** HTTP `200` returns `records: []`, `next_after: 0`, and `has_more_before: false`.
- **S5 — Legacy forward paging unchanged:**
  - **GIVEN** a mission activity file with 500 records
  - **WHEN** `GET /v1/missions/{id}/activity?after=0&limit=200` is called
  - **THEN** HTTP `200` returns `seq` 1..200, `next_after: 200`, and `has_more_before` is **omitted** from the JSON object.
- **S6 — Conflicting or invalid params rejected:**
  - **GIVEN** a valid mission ID
  - **WHEN** `GET /v1/missions/{id}/activity` is called with `?tail=0`, `?tail=-5`, `?before=0`, `?tail=10&after=0`, `?tail=10&before=5`, `?after=1&before=5`, or `?tail=10&q=foo`
  - **THEN** HTTP `400 Bad Request` is returned.
- **S7 — Known mission without activity file:**
  - **GIVEN** a mission present in `h.missions` with no `activity.jsonl` on disk yet
  - **WHEN** `GET /v1/missions/{id}/activity?tail=200` is called
  - **THEN** HTTP `200` returns `records: []`, `next_after: 0`, `has_more_before: false`.

---

## 3. Wails Native Shell Contract (`desktop/wails/cmd/agentink/panel_other.go`, D2)

- `panel_other.go` (`//go:build !linux`) **MUST** expose a package-private testable function `bindPanelTarget(target panelTarget, panel string)` called by `bindPanel`.
- Before calling `target.SetURL(panel)`, `bindPanelTarget` **MUST** register handlers on both `events.Mac.WebViewDidFinishNavigation` and `events.Windows.WebViewNavigationCompleted`.
- Note: `*application.WebviewWindow` in Wails v3.2.0 has no `URL()` getter and never resets `w.runtimeLoaded` after `HandleMessage("wails:runtime:ready")`. Therefore, when either navigation-finished event fires:
  - On the first navigation finish, the handler **MUST** call `target.HandleMessage("wails:runtime:ready")` once (`sync.Once`) strictly **before** calling `target.ExecJS(...)`, flushing Wails v3.2.0's `pendingJS` queue (matching `panel_linux.go:25-30`).
  - On initial load and every subsequent reload, the handler **MUST** call `target.ExecJS(...)` with a script guarded by `window.location.href.startsWith(<JSON-quoted panel>)` (so any early `about:blank` completion is a harmless no-op) that sets `window.agentInkNative = 'wails'` and `document.documentElement.dataset.shell = 'wails'`.
- **GIVEN** a fake `panelTarget` **WHEN** `bindPanelTarget(target, "http://127.0.0.1:41234/")` runs and navigation-finished events fire twice (initial load and reload, on Mac or Windows event types) **THEN** event handlers are registered before `SetURL(panel)`, load 1 calls `HandleMessage("wails:runtime:ready")` strictly before `ExecJS(...)`, load 2 re-runs `ExecJS(...)` without calling `HandleMessage` a second time, and the injected JS guards against `about:blank` with `window.location.href.startsWith("http://127.0.0.1:41234/")` before setting `window.agentInkNative` and `document.documentElement.dataset.shell`.

---

## 4. Frontend UI Contracts (Slice 2 — `desktop/ui/`)

### 4.1 Dirty-View Scheduler & Navigation (`core/view-scheduler.js`, `app.js`, D2 A)
- `createViewScheduler(views, renderers)` **MUST** be a pure ES module with zero DOM globals supporting `markDirty(...views)`, `markAllDirty()`, `renderIfDirty(view)`, `renderActive(view)`, and `isDirty(view)`.
- Every data/theme/language/storage/hash refresh path in `app.js` (`refreshAll`, `refreshInbox`, `renderWaitingViews`, `worldController.onChange`, `storage`, `langObserver`, `hashchange`) **MUST**:
  1. Update shared top-bar chrome and nav badges (`#nav-project-tag`, `#nav-missions-count`, `#nav-open-count`, `#nav-orders-count`, `#nav-scout-count`).
  2. Mark all affected hidden views dirty in the scheduler.
  3. Render **only** the active view (plus `zenController.render()` when `state.zenMode`, and `#mission-dialog` when open).
- `switchView(name)` **MUST**:
  - Pass `skipAnimation: true` to `transitionView()` (D2 A — instant single-frame switching across Wails and `agentink-web`, keeping `transitionView()` in `core/dom.js` intact).
  - Deactivate previous view controllers (`villageView.setVisible(false)`, `scoutController.setVisible(false)`, `missionsController.setVisible(false)`, `knowledgeController.setVisible(false)`), toggle `.nav-tab` and `.view-panel[hidden]`, activate target view controllers, and render `name` **at most once** (never calling `missionsController.render()` twice).
- `enterZenMode()` **MUST** call `villageView.setVisible(false)` and `scoutController.setVisible(false)` so 60 fps PixiJS tickers pause behind Zen Mode; `exitZenMode({ skipHash, skipRender })` **MUST** skip redundant rendering when `skipRender: true` (when called by `switchView`).

### 4.2 Bounded Timeline, Older Hub Fallback & Visibility Guard (`mission-timeline.js`, `missions.js`, D1 A)
- `createTimelineView` **MUST**:
  - Clear `listEl.replaceChildren()` and reset load-older UI/state inside `detach()`.
  - Track explicit `tl.initialized` (boolean) and a monotonic request generation token `tl.gen` (incremented on `attach`, `detach`, `setFilter`) to discard stale in-flight responses from `loadMore` / `loadOlder`.
  - Pass `prevRecord` explicitly into `renderRecord(r, prevRecord)` instead of mutating closure-level `tl.prev`, so `hubGap(r, prevRecord)` is chronologically accurate on prepend and boundary update.
  - On initial unfiltered load (`!tl.initialized`), request `GET /v1/missions/{id}/activity?tail=200`:
    - If `typeof page.has_more_before === 'boolean'` (tail-capable hub): render the returned window, set `tl.initialized = true`, `tl.oldestSeq = recs[0]?.seq ?? 0`, `tl.after = Math.max(tl.after, page.next_after)`, `tl.hasMoreBefore = page.has_more_before`, and show/hide the top "Load older" button (`button.timeline-load-older`) accordingly.
    - If `page.has_more_before === undefined` (older `agentinkd`): fall back cleanly to the existing forward `?after=<tl.after>&limit=500` loop until EOF, then set `tl.initialized = true`.
  - On "Load older" click, fetch `GET /v1/missions/{id}/activity?before=${tl.oldestSeq}&limit=200`, prepend records to `tl.records` and `listEl` while preserving viewport scroll position (`listEl.scrollTop += listEl.scrollHeight - prevScrollHeight`), update `tl.oldestSeq` and `tl.hasMoreBefore`, and when `tl.groupTools === true`, merge contiguous tool/thinking records across the prepend boundary into an existing leading `<details.timeline-tool-group>` **without** resetting `details.open`.
  - Keep live SSE incremental appends (`?after=${tl.after}&limit=500`) and full-file filtered search (`?q=&kind=`) intact.
- `missions.js` **MUST**:
  - Keep `ui.visible` solely for live timeline attachment (`missions.js:1215`) and guard `render()` DOM/resume work **only** when `document.getElementById('view-missions')?.hidden === true` (always updating `#nav-missions-count` first), so all minimal-DOM tests (`mission-cleanup`, `mission-waiting`, `mission-launch`, `delivery-failed`) stay green.
  - Expose `updateNavBadge()`, allow `setVisible(true, { render: false })` (or avoid double-rendering when invoked from `switchView`), and in `setVisible(false)` call `timeline?.detach()`, `changes?.hide()`, and reset `ui.changesFor = ''`.

### 4.3 Village & Scout PixiJS Lifecycle (`village-renderer.js`, `village.js`, `scout-map.js`, `scout.js`)
- `village.js` **MUST**:
  - Expose `setVisible(visible)` and guard `renderVillageView()` only when `explicitlyHidden || Boolean(document.getElementById('view-village')?.hidden)` (keeping `spotlight.test.mjs` green).
  - Avoid detaching/re-inserting the Pixi `<canvas>` when `#village-stage` already holds the mounted `.iso-pixi-host`, and schedule `nudgeRenderedLabels(boardWrap)` once via `requestAnimationFrame` (never synchronously + rAF).
- `village-renderer.js` **MUST**:
  - Destroy removed children in `clearLayers()` (`for (const c of layer.removeChildren()) c.destroy();`, preserving `TEXTURE_CACHE` textures) and in `rebuildParticles()` (rebuilding whenever `activeTheme !== theme || activeDark !== isDark || particles.length === 0`).
  - Memoize the full render signature (`gridSize`, `theme`, `isDark`, `buildMode`, `buildTool`, `movingBuildingId`, tiles/roads/buildings) to skip redundant terrain/prop rebuilds on unchanged re-entry.
  - Track a persistent `paused` boolean, expose `setPaused(paused)`, and immediately call `instance.ticker.stop()` after `await instance.init(...)` if `paused` became true during async initialization.
- `scout-map.js` and `scout.js` **MUST**:
  - Track `this.paused` in `ScoutPixiMap`, expose `setPaused(paused)`, stop `app.ticker` immediately after `await app.init(...)` if `this.paused` is true, and expose `scoutController.setVisible(visible)` calling `pixiMap?.setPaused(!visible)` and `marimoWorkbench.pausePolling()` when hidden.
