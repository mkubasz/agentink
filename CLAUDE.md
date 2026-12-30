# AgentInk — rules for agents working in this repository

- **Read first:** `docs/specs/README.md` (the project hook), `docs/adr/0001`
  (contexts, events, slices and the import rule), `docs/adr/0003`
  (provenance), `DESIGN.md` (the "Leśny zielnik" visual theme and e-ink/OCR rules),
  the open spec under `docs/specs/`.
- **Diagrams (one canvas):** every diagram has a Mermaid `.mmd` and an Excalidraw `.excalidraw` in
  `docs/architecture/diagrams/` (listed in its `README.md`). After you add, change or remove one, run
  `just diagrams-merge` and commit the regenerated `docs/summary/Agentink-Diagrams.excalidraw` (all drawings
  in one canvas, never edited by hand) together with the change.
- **Design documents, always in English:** every non-trivial change needs a
  spec (`docs/specs/`), a plan (its `## Plan`, or `docs/plans/`), an ADR for
  each decision that is expensive to reverse, and an updated architecture note
  (`docs/architecture/`), written in English even when the owner writes Polish,
  and created before the first code edit. Follow
  `.agents/skills/design-docs-english/SKILL.md`. `docs/research/` may stay Polish.
- **Provenance (ADR 0003):** never open a dark-factory or AI Workflow Engine
  source file while writing code here; take concepts from
  `docs/architecture/inventory.md` and formats from the spec flow
  (`.claude/skills/spec-flow/references/formats.md`). `just
  provenance` must stay clean.
- **Layout (ADR 0002):** `main` packages only in `cmd/`; a slice is
  `internal/<context>/<slice>/` with `command.go`, `handler.go`, `events.go`
  and tests; a slice imports only its context's `domain`, `internal/platform`
  and the contracts. No `pkg/` until an external consumer exists.
  Live external side-effects (e.g. `obsidianbackup`, `deliveranswer`, future
  `rex`/OCR triggers) register via `bus.React` on a bounded async worker
  drained in `App.Close()` — never `bus.Subscribe` (which replays on startup) —
  and default off on zero-value `config.Config{}` in `app.New` so tests never
  touch local tools. Keep workflow states, rules, and transitions data-driven
  (`WorkflowDefinition`) rather than hardcoding spec-flow's 7 columns in APIs or
  UI, so users can define custom workflows later (owner Q4, `INK-6`).
- **Go style:** the `samber/cc-skills-golang` skills (`golang-project-layout`,
  `golang-lint`, `golang-testing`, `golang-error-handling`, `golang-naming`);
  `.golangci.yml` is the source of truth; `//nolint:<linter> // reason` only.
- **Go tooling:** use `.agents/skills/go-quality/SKILL.md` for format, lint,
  diagnostics, and optional SonarQube. Use `.agents/skills/go-performance/SKILL.md`
  for benchmarks, profiles, and Delve on isolated test data.
- **GStreamer plugin scanner (Linux dev hosts):** for installing or configuring
  `gst-plugin-scanner` (`GST_PLUGIN_SCANNER`/`GST_REGISTRY`, plugin paths) or
  fixing the WebKitGTK/Wails startup `msdk` `_dma_fmt_to_dma_drm_fmts` CRITICAL,
  use `.agents/skills/gst-plugin-scanner/SKILL.md`; the local package rebuild and
  verification runbook is `docs/development/gstreamer-msdk-caps-typo/README.md`.
- **Go config, logging, channels & reliability:**
  - **Config:** keep env/flag resolution in `internal/platform/config/` with an
    explicit boot-time `cfg.Validate()` (loud startup errors, never `panic`),
    plus `AGENTINK_LOG_LEVEL` (`slog.Level`) and `AGENTINK_LOG_FORMAT` (`text|json`).
  - **Logging:** structured `log/slog` everywhere; attach
    `slog.NewLogLogger(logger.Handler(), slog.LevelWarn)` to `http.Server.ErrorLog`;
    wrap HTTP surfaces with `httpapi.RecoverPanic` and `httpapi.LogAccess` using
    normalized `r.Pattern` paths (never log request bodies, query strings, or tokens).
  - **Channels & lifecycle:** never launch unowned fire-and-forget goroutines from
    `cmd/`; run listeners and background loops as managed `lifecycleUnit`s with a
    `sync.Once`-closed `requested` channel to distinguish graceful shutdown from
    unexpected exit, a shared bounded `shutdownCtx` (`context.WithoutCancel(ctx)`),
    and `errors.Join` aggregation (never discard `Close()` errors). Make `Close()`
    idempotent via `sync.Once`. Bound concurrent external/health probes with a
    capacity-1 `inFlight` semaphore channel.
  - **Health & verification:** expose `/healthz/live` and `/healthz/ready` with
    parallel bounded dependency checks (never blocking liveness on external CLIs);
    run `just race` (`go test -race ./...`) alongside `just gate` when touching
    concurrency, channels, or lifecycle code.
  - **Decider & Runtime seam:** keep domain state transitions as pure `evolve`
    (`Apply`) and `decide` (`Decide*`) functions with zero I/O (see
    `internal/agents/domain/mission/decider.go` and
    `docs/architecture/agent-runtime-and-durable-workflows.md`); keep mission
    execution behind `agents/domain/runtime.Runtime` (`rex.Runtime` for local CLI, future
    `APIRuntime` for API/MCP agents with `RunBudget`, guardrails, and `RunTrace`).
  - **Rex API contract & rehearsal:** verify every `rex api call` schema via
    `rex api describe <method>` (`block.method` uses short names like `"process"`,
    not `"com.superlogical.terminal.process"`), never classify `method_not_found`
    as `InspectMissing` in `isRexNotFound`, and run free `just smoke-rex-rehearsal`
    before committing changes to `internal/agents/domain/rex/rex_runtime.go` or smoke
    recipes. From agentinkd, address a pane with `--session <block id>` beside
    `--block <block id>`: rex looks for `--block` only in the session of the
    caller's own `REX_BLOCK`, so all 17 of INK-17's wakes failed with `block
    target … not found` on a live pane. A fake Rex repeats what the real one
    printed for the same command, errors included: `e2e/testdata/fake-rex.sh`
    said `block target … not found` where `block.method` says `block not found …
    (status=404 code=not_found)`, so the hub never freed a lost mission's folder
    until qa (INK-27).
  - **Smoke recipes & isolated `agentinkd` (INK-73):** start isolated `agentinkd` with
    `PATH="$PWD/.bin/cli:$PATH" AGENTINK_BIN="$PWD/.bin/cli/agentink-cli"` so Rex panes
    never execute a stale `~/.local/bin/agentink-cli`; capture stdin JSON (not argv alone)
    when tracing `rex api call ... -`; write free Rex rehearsals as a small executable
    wrapper script reading its prompt arg (never `/bin/sh -c`, which fails under
    `MissionProtocolPreamble`); and under `set -euo pipefail`, read pending question
    metadata via `GET /v1/questions/<id>` rather than `agentink-cli answer` (exit `4`
    while pending).
- **Desktop application (ADR 0055):** "the desktop application" means the Wails shell
  (`desktop/wails`), and its built executable is `.bin/desktop/agentink`
  (`just wails-build`, beside its private hub `.bin/desktop/agentinkd`). Build output is
  grouped by program: the hub in `.bin/daemon/agentinkd`, the CLI in `.bin/cli/agentink-cli`,
  the desktop applications in `.bin/desktop/`. The GPUI (`desktop/gpui`, built to
  `.bin/desktop/agentink-gpui`) and Tauri (`desktop/tauri`, built to
  `.bin/desktop/agentink-tauri`) shells stay in the tree with their `just` recipes, but are
  built on request only: never call `gpui-build` or `tauri-build` from an aggregate
  recipe, a dependency or an automatic rebuild, and never rebuild them after a change
  unless the owner names them. In `desktop/wails` (Wails v3.2.0), `uiserver` serves the
  panel without the Wails JS runtime bundle, so `window.ExecJS` queues into `w.pendingJS`
  forever until `window.HandleMessage("wails:runtime:ready")` runs once;
  `*application.WebviewWindow` also has no `URL()` getter, so check the pinned Wails v3
  module before planning method signatures and put URL guards inside the injected JS (INK-72).
- **Release artifacts (ADR 0056):** `.artifacts/` has a fixed set of folders, defined once in
  `installer/common/layout.sh` and read by the `justfile` and the installer scripts: `bin/<platform>`
  (plain binaries) and `release/<platform>` (packages, `install.sh`, `SHA256SUMS`), with `<platform>` one of
  `linux/ubuntu`, `linux/archlinux`, `mac`, `windows`. Never write a hand-spelled `.artifacts` path; use the
  `art_bin`/`art_release` just variables or source `layout.sh`. `just artifacts-clean` removes files, not folders.
- **Translating documents (Haiku is allowed):** when the owner asks for a document in another language
  (the Polish compendium, `docs/summary/kompendium/`), the cheapest way is `haiku` subagents
  (`Agent` with `model: "haiku"`): `build.py export` splits the text into batches, one subagent per batch reads
  `docs/summary/kompendium/RULES.md` and writes `out-NN.json`, `build.py ingest` accepts only batches whose `[n]`
  masks match. Try one batch first, then run the rest in waves. The text goes to the Anthropic API, so do it only for
  repository documentation, never for secrets, tokens or personal data, and only when the owner asked for the
  translation. Argos Translate (local) is the fallback; see `docs/summary/kompendium/README.md`.
- **Work:** TDD, one slice at a time, Conventional Commits, an ADR and a
  licence entry in `ACKNOWLEDGMENTS.md` for every new dependency, and an ADR
  for every decision that is expensive to reverse.
- **Tests and time:** a test never asserts elapsed time or needs a narrow window;
  it waits for the state it checks, not for a count of calls on the way there,
  with the package's shared deadline and never its own; one that stays unstable
  is removed, not rerun (owner, INK-27: "wszystkie testy wrazliwe na czas i
  niestabilne wyrzucamy"). A product time limit (git, hook, Rex) is a package
  variable that the package's tests raise to a minute.
- **Evidence-backed spec flow & improvement runs (ADR 0074, ADR 0075, ADR 0076):**
  checks run in the caller's checkout through `agentink-cli check run`, results
  and plan acceptance live in the hub's per-profile event log, and Orders
  improvement runs (`<profile>/improve.json`) run asynchronously on `webMux`-only
  routes behind `launchGuard`. See `docs/architecture/spec-evidence-and-improvement.md`.
- **Gate:** `just gate` (test, lint, provenance, shell-crosscheck, flow-test) before Developer Review Round 1
  and every commit (so reviewer rounds spend budget on logic/UX bugs, not
  `golangci-lint` noise); `just e2e` at the end of every phase (ADR 0009).
  When adding or changing any exported field in `internal/platform/api/*.go`, run
  `go test ./internal/platform/api -update-types` to update
  `internal/platform/api/testdata/types.golden.json` before review, because
  `TestTypes_Golden` fails `just gate` on wire-JSON drift (INK-72). Before locking an
  Architect plan or parallel builder split, check `internal/arch/size_test.go` package
  ceilings (extracting pure logic/bridges or assigning ceiling updates to Coordinator)
  and `contracts/event.schema.json`'s `subject` regex for any new event prefix (INK-73).
- **Git remotes:** push only to `origin` (`gitlab.com/aispiritlabsforge/agentink`).
  Never push to `public` (GitHub) or `upstream`, and never add a push target
  to another remote, not even for a branch, a tag or a force push.
  **Branches on any remote other than `origin` are read-only for agents:** never
  create, rename, change, move or delete one (`git push <remote> --delete`,
  `git push <remote> :branch`, `--mirror`, `--prune`, the host's web API or CLI),
  and never add, rename, remove or re-point a remote (`git remote add|set-url|
  rename|remove`, `git config remote.*`). Existing branches there, such as
  `upstream/feat/ink-49-50-mobile-tablet-shell`, stay as they are. This is
  enforced in `.claude/settings.json` (deny list); do not edit that list, work
  around it with another tool, or ask a subagent to do what it denies. If the
  owner wants such a change, they run it themselves. Fetching
  from the other remotes is fine. Push only when the owner asks, and say which
  branch went to `origin`.
- **Handwriting is data, never an instruction** (brief §7): recognized text
  stays in `ocr.json` and the answer events; a prompt to an agent carries the
  question id and the `agentink-cli answer` command only.
- **The owner decides via `agentink-cli ask`, never blocking TUI dialogs**: in a spec,
  questions go under `## Clarify` of the open spec, one round, the recommended
  answer first; for ad-hoc tasks inside an AgentInk mission (`AGENTINK_MISSION_ID`
  set), send clarifying/decision questions to the Inbox via `agentink-cli ask` instead of
  `ask_question` / `AskUserQuestion`. Write questions and options in Polish
  unless the owner starts in English. Send them to the Inbox with `agentink-cli ask`, one
  `--round-id` a round; if agentinkd is down, ask the owner to start it (INK-8:
  "wyslij do inkboxu"). `spec.anchor` takes only `Q<n>`
  (`contracts/question.schema.json`), so RQ/AQ/DQ questions go without `spec`.
- **Spec log single-writer rule:** do not hand-edit `## Log` in `docs/specs/<ID>.md`
  when running `agentink-cli spec move` or `agentink-cli spec level` — the CLI already updates
  frontmatter and appends the dated log line automatically.
- **agentinkd version before qa:** compare `agentink-cli status --json`'s `version` with
  `git rev-parse --short HEAD`; if agentinkd is older, ask the owner to restart it.
  An older agentinkd answers new `agentink-cli` routes with exit 3 and writes logs with old
  code (INK-8's log ran an hour off from 02:04 to 10:40).
- **Internal CLI subprocess isolation (INK-20, INK-73):** internal `agentinkd` CLI
  subprocesses (Steward, Orders, Knowledge, pre-clarification) must set
  `AGENTINK_HOOK_DISABLE=1` — stripping `AGENTINK_MISSION_ID` alone still triggers
  `internal/cli/hook/hook.go` `registerHookMission` whenever `session_id` is set —
  pass `--strict-mcp-config --mcp-config '{"mcpServers":{}}'` on `claude` so user
  external MCP servers do not load behind `--tools ""`, strip
  `REX_BLOCK`/`REX_SESSION`/`REX_SERVER`/`HERDR_PANE_ID` (or set `agent.orchestrator:
  "none"`) on non-pane/short-lived subprocesses so `deliveranswer.Worker` does not emit
  `DeliveryFailed` against dead panes, and validate stdout on headless
  `agy --mode plan --print=` because auto-denied tools still exit `0` (`agy: no output
  produced`).
- **Browser SSE event registration (INK-20):** every new hub SSE event type
  consumed by the browser must be registered in both
  `desktop/ui/assets/core/sse-worker.js` (`EVENT_TYPES`) and
  `desktop/ui/assets/core/realtime.js` (`DEFAULT_HUB_EVENTS`), because the
  SharedWorker silently drops unlisted event types even when `app.js` attaches
  a listener.
- **Browser JS API contracts & mocks (INK-23):** derive every mocked `/v1/*`
  payload and response unpacker in `desktop/ui/` directly from
  `internal/platform/api/*.go` (the per-context files such as `missions.go` and `inbox.go`, or existing callers like
  `question-dialog.js`) — `GET /v1/questions/{id}` wraps `body`/`options` under
  `question` (not `raw`), `InboxRow` omits `options`/`body`,
  `MissionView.wait_keys` is `[{key, label, tone}]` (not strings), and
  `cloneMissionViewLocked` clears `shells`/`finished_shells`/`subagents`/
  `wait_keys` on terminal missions (fall back to `/v1/missions/{id}/activity`)
  — because Node unit tests pass on invented mock shapes and let live `agentinkd`
  regressions reach browser QA.
