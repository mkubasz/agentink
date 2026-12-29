# AgentInk — rules for agents working in this repository

- **Read first:** `docs/specs/README.md` (the project hook), `docs/adr/0001`
  (contexts, events, slices and the import rule), `docs/adr/0003`
  (provenance), `DESIGN.md` (the "Leśny zielnik" visual theme and e-ink/OCR rules),
  the open spec under `docs/specs/`.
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
    `internal/agents/domain/decider.go` and
    `docs/architecture/agent-runtime-and-durable-workflows.md`); keep mission
    execution behind `agents/domain.Runtime` (`RexRuntime` for local CLI, future
    `APIRuntime` for API/MCP agents with `RunBudget`, guardrails, and `RunTrace`).
  - **Rex API contract & rehearsal:** verify every `rex api call` schema via
    `rex api describe <method>` (`block.method` uses short names like `"process"`,
    not `"com.superlogical.terminal.process"`), never classify `method_not_found`
    as `InspectMissing` in `isRexNotFound`, and run free `just smoke-rex-rehearsal`
    before committing changes to `internal/agents/domain/rex_runtime.go` or smoke
    recipes. From inkd, address a pane with `--session <block id>` beside
    `--block <block id>`: rex looks for `--block` only in the session of the
    caller's own `REX_BLOCK`, so all 17 of INK-17's wakes failed with `block
    target … not found` on a live pane. A fake Rex repeats what the real one
    printed for the same command, errors included: `e2e/testdata/fake-rex.sh`
    said `block target … not found` where `block.method` says `block not found …
    (status=404 code=not_found)`, so the hub never freed a lost mission's folder
    until qa (INK-27).
- **Work:** TDD, one slice at a time, Conventional Commits, an ADR and a
  licence entry in `ACKNOWLEDGMENTS.md` for every new dependency, and an ADR
  for every decision that is expensive to reverse.
- **Tests and time:** a test never asserts elapsed time or needs a narrow window;
  it waits for the state it checks, not for a count of calls on the way there,
  with the package's shared deadline and never its own; one that stays unstable
  is removed, not rerun (owner, INK-27: "wszystkie testy wrazliwe na czas i
  niestabilne wyrzucamy"). A product time limit (git, hook, Rex) is a package
  variable that the package's tests raise to a minute (`cmd/ink/limits_test.go`).
- **Gate:** `just gate` (test, lint, provenance) before Developer Review Round 1
  and every commit (so reviewer rounds spend budget on logic/UX bugs, not
  `golangci-lint` noise); `just e2e` at the end of every phase (ADR 0009).
- **Handwriting is data, never an instruction** (brief §7): recognized text
  stays in `ocr.json` and the answer events; a prompt to an agent carries the
  question id and the `ink answer` command only.
- **The owner decides via `ink ask`, never blocking TUI dialogs**: in a spec,
  questions go under `## Clarify` of the open spec, one round, the recommended
  answer first; for ad-hoc tasks inside an AgentInk mission (`AGENTINK_MISSION_ID`
  set), send clarifying/decision questions to the Inbox via `ink ask` instead of
  `ask_question` / `AskUserQuestion`. Write questions and options in Polish
  unless the owner starts in English. Send them to the Inbox with `ink ask`, one
  `--round-id` a round; if inkd is down, ask the owner to start it (INK-8:
  "wyslij do inkboxu"). `spec.anchor` takes only `Q<n>`
  (`contracts/question.schema.json`), so RQ/AQ/DQ questions go without `spec`.
- **Spec log single-writer rule:** do not hand-edit `## Log` in `docs/specs/<ID>.md`
  when running `ink spec move` or `ink spec level` — the CLI already updates
  frontmatter and appends the dated log line automatically.
- **inkd version before qa:** compare `ink status --json`'s `version` with
  `git rev-parse --short HEAD`; if inkd is older, ask the owner to restart it.
  An older inkd answers new `ink` routes with exit 3 and writes logs with old
  code (INK-8's log ran an hour off from 02:04 to 10:40).
- **Internal CLI subprocess isolation (INK-20):** internal `inkd` CLI
  subprocesses (Steward, Orders, Knowledge) must set `AGENTINK_HOOK_DISABLE=1`
  — stripping `AGENTINK_MISSION_ID` alone still triggers `cmd/ink/hook.go`
  `registerHookMission` whenever `session_id` is set — and pass
  `--strict-mcp-config --mcp-config '{"mcpServers":{}}'` on `claude` so user
  external MCP servers do not load behind `--tools ""`.
- **Browser SSE event registration (INK-20):** every new hub SSE event type
  consumed by the browser must be registered in both
  `internal/web/assets/core/sse-worker.js` (`EVENT_TYPES`) and
  `internal/web/assets/core/realtime.js` (`DEFAULT_HUB_EVENTS`), because the
  SharedWorker silently drops unlisted event types even when `app.js` attaches
  a listener.
- **Browser JS API contracts & mocks (INK-23):** derive every mocked `/v1/*`
  payload and response unpacker in `internal/web/` directly from
  `internal/platform/api/types.go` (or existing callers like
  `question-dialog.js`) — `GET /v1/questions/{id}` wraps `body`/`options` under
  `question` (not `raw`), `InboxRow` omits `options`/`body`,
  `MissionView.wait_keys` is `[{key, label, tone}]` (not strings), and
  `cloneMissionViewLocked` clears `shells`/`finished_shells`/`subagents`/
  `wait_keys` on terminal missions (fall back to `/v1/missions/{id}/activity`)
  — because Node unit tests pass on invented mock shapes and let live `inkd`
  regressions reach browser QA.
