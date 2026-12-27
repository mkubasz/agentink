# Modular hub, transport per context and event contracts

Architecture note for INK-53, [ADR 0052](../adr/0052-context-modules-and-transport-per-context.md) and
[ADR 0053](../adr/0053-versioned-integration-events-outbox-and-process-managers.md). Status: designed,
phases 0 to 3, 5, 6 and 7 are built. It describes the target and how to reach it without changing behaviour.

## Where we are

Measured on `develop` at `c391859`.

| Area | Today | Problem |
|---|---|---|
| `internal/app` | About 6,700 lines, 122 methods on `*App`, a struct with dozens of handlers and stores | God object; every feature edits it (SRP, DIP) |
| Routes | Registered in 11 `internal/app/*.go` files, plus `web/web.go`, `daemon/socket.go`, `orders/manage/handler.go` | Transport is welded to the root (SRP, ISP) |
| `agents/domain` | About 10,800 lines, 47 files | Missions, runtime, review, worktrees, skills in one package (SRP, OCP) |
| `platform/api/types.go` | 1,177 lines (now 37, see "DTO split") | One DTO file for every context (ISP) |
| `daemon` | About 6,500 lines, one package | No internal structure |
| Side effects | `bus.React` with an in-memory bounded queue | A restart can lose an intent (INK-25) |

## Target

```mermaid
flowchart TB
  main["cmd/agentinkd<br/>main: config, lifecycle"]
  root["internal/app<br/>composition root only:<br/>build, register, drain"]
  m1["inbox module<br/>routes, reactions, slices"]
  m2["agents modules<br/>mission, runtime, review,<br/>worktree, activity, profiles"]
  m3["specflow, projects,<br/>scout, orders ... modules"]
  m4["sandboxes module<br/>(already this shape)"]
  t["transport/http per context<br/>decode, call slice, encode"]
  ev["Integration events<br/>versioned contracts + golden tests"]
  port["Consumer-declared ports<br/>small interfaces"]
  plat["internal/platform<br/>eventlog, bus, duckindex, httpapi, module"]
  main --> root
  root -->|New + Register| m1
  root --> m2
  root --> m3
  root -.-> m4
  m1 --> t
  m2 --> t
  m3 --> t
  t --> ev
  t --> port
  ev --> plat
  port --> plat
```

*Modular hub:* [Excalidraw](diagrams/modular-hub-target.excalidraw) · [Mermaid source](diagrams/modular-hub-target.mmd)

### The module contract

```go
// internal/platform/module: the shared shape only, no context logic.
type Module interface {
    RegisterProjections(b *bus.Bus) // read models, replayed on start (bus.Subscribe)
    RegisterReactions(b *bus.Bus)   // live side effects (bus.React), never replayed
    RegisterRoutes(mux *http.ServeMux)
    Close() error                   // idempotent
}
```

Each context has a `New(Deps) (*Module, error)` where `Deps` is a struct of small interfaces the context
declares for itself. `internal/app` builds modules in dependency order, registers them and closes them in
reverse order with `errors.Join`.

### Go and SOLID rules this note adopts

| Rule | Meaning here |
|---|---|
| Accept interfaces, return structs | Constructors take the interfaces the package declares and return concrete types |
| Interfaces belong to the consumer | A handler declares the 2 or 3 methods it calls; the slice satisfies them implicitly |
| Small packages by responsibility | Split `agents/domain`, `daemon`, the DTO file; no package above 3,000 non-test lines without a recorded reason |
| Dependency inversion at the edge | Slices depend on ports (`Runtime`, `StateStore`, `Target`); adapters live in `internal/app` wiring |
| Open for extension | A new runtime, driver or target is a new adapter and one registration line |
| No hidden globals | No `init()` registration, no package-level mutable state; explicit constructors, no DI framework |
| Errors and lifecycle | Wrapped errors with `%w`, `errors.Join` on close, no unowned goroutines |

## Events

Two kinds: **internal** events are folded by one context's `Apply`; **integration** events are listed in the
context's `events.go`, described by `contracts/events/<context>/v1` and frozen by golden-file tests.
Every envelope has `schema_version` (absent means 1). A non-additive change adds a version and a pure
**upcaster** applied on read; logs are never rewritten, and a version newer than the binary refuses to
start.

### Outbox

```mermaid
sequenceDiagram
  participant D as Domain Decide
  participant L as events.jsonl
  participant X as Executor (bus.React)
  participant E as External effect
  D->>L: append fact + intent (one append)
  L->>X: intent event delivered
  X->>E: perform effect (key = intent event ID)
  E-->>X: outcome
  X->>L: append result: Delivered or Failed
  X->>L: after restart: scan intents without a result
  L-->>X: pending intents
  X->>E: run again, the same key makes a repeat a no-op
```

*Outbox:* [Excalidraw](diagrams/outbox-and-idempotent-executor.excalidraw) · [Mermaid source](diagrams/outbox-and-idempotent-executor.mmd)

The intent is appended in the same write as the fact that caused it. The executor is a `bus.React` worker
(never `bus.Subscribe`, ADR 0001) and uses the intent's event ID as the idempotency key. After replay at
start it scans intents without a result and runs them again; the key makes a repeat harmless. Effects that
cannot be idempotent (typing into a pane) record the attempt first and treat an unknown outcome as `needs
review`, as the sandbox controller does.

### Process managers

```mermaid
flowchart TB
  a["AnswerConfirmed"]
  b["SpecClarifyWritten"]
  c["DeliveryRequested (intent)"]
  d["AnswerDelivered"]
  e["DeliveryFailed"]
  f["retry with backoff<br/>or needs review in the Inbox"]
  a --> b
  b --> c
  c -->|ok| d
  c -->|error| e
  e --> f
  f -.->|retry| c
```

*Answer delivery:* [Excalidraw](diagrams/answer-delivery-process.excalidraw) · [Mermaid source](diagrams/answer-delivery-process.mmd)

A multi-step flow is a pure state machine in the owning domain: `evolve` on its own events, `decide` for the
next intent. Timers (retry, backoff) belong to a managed lifecycle unit, and a waiting flow holds no
goroutine. First candidates: answer delivery, mission review and push, sandbox operations.

## How we get there

Order matters; every step keeps the golden route and SSE tables green.

| Phase | Move | Risk |
|---|---|---|
| 0 | Documents, golden tables, failing architecture tests | none |
| 1 | `Module` seam, one context (default `inbox`) | low |
| 2 | Transport per context, one commit per context | low to medium |
| 3 | Split `agents/domain` | medium: many imports |
| 4 | Split DTOs | low if JSON is byte-identical |
| 5 | Event versions, contracts, upcasters | medium |
| 6 | Outbox, process managers | highest: changes delivery semantics; needs `just race` and `just e2e`; in scope of INK-53 (owner Q1 B) and carries out the outbox part of INK-25 |
| 7 | Split `daemon` | medium |
| 8 | Close, enforce rules | low |

## Rules enforced by `internal/arch` at the end

- No file outside `internal/app` imports `internal/app`.
- A transport package imports only its context, the platform and the contracts.
- Contexts talk only through integration events or consumer-declared ports.
- No `context.Background()` in a handler; goroutines start only in managed lifecycle units.
- Every integration event has a schema and a golden file.

## Agents module (phase 2)

`internal/agents/module` owns the agents context's wiring: the three projections (`agents.refs`, `agents.missions`, `agents.reviews`), the `bus.React` reactions of answer delivery, mission watching, dispatch, review delivery and change recording (registered in that order), the order its workers stop in (delivery, review courier, watcher, dispatcher, change recorder), and every agents route. Because the agents slices need hub-wide pieces (runtime, hosts link, module maps), `internal/app` builds them and hands them over once with `Attach`. Handlers that read hub state shared with other contexts (`handleMissionChanges`, `handleMissionResume`, the workspace file handlers) stay methods of `App` and are passed in as `http.Handler` values. The module exposes `RegisterRoutes` (both muxes), `RegisterSocketRoutes` and `RegisterWebRoutes` (the latter wraps launch and file routes in the TCP launch guard from `Deps.Guard`).

## Agents domain split (phase 3)

`internal/agents/domain` no longer holds Go files of its own; it is a tree of sub-packages. ADR 0001's import rule still holds: a slice, the agents module and a sibling sub-package may import them, and `internal/arch` lets `internal/daemon` (and, for the agents domain, only its `missions` package) import only the sub-packages it uses (`activity`, `mission`, `observed`, `profiles`, `rex`, `runtime`). The split is a move and rename: no logic changed, and Go has no way to split a cyclic package, so the groups follow the real import graph (measured with `go/types`, not by name).

| Package | Non-test lines | Holds | Imports |
|---|---|---|---|
| `domain/activity` | 388 | agent IDs, the pure activity state decider | none |
| `domain/runtime` | 626 | the `Runtime` interface and its shared errors, host protocol types and notes, target refs, wake helpers, `WithBoundedTimeout`, `KeyEscape` | none |
| `domain/profiles` | 1,170 | profile catalog, launch command building, skills config | `activity`, `runtime` |
| `domain/telemetry` | 2,551 | telemetry state, process tree, authorship, change tracking | `activity`, `runtime` |
| `domain/mission` | 2,195 | the `Missions` projection, `Decide*` deciders, folder queue, claims, worktree state | `activity`, `profiles`, `runtime`, `telemetry` |
| `domain/review` | 489 | review events, comments, anchors | `activity`, `mission`, `runtime` |
| `domain/rex` | 1,447 | `Runtime` (rex CLI and API) | `mission`, `profiles`, `runtime`, `telemetry` |
| `domain/observed` | 720 | hook installation and the observed (terminal) runtime | `activity`, `runtime` |
| `domain/hookprovider/...` | 186 | per-agent hook adapters (unchanged) | none |

No package is above 3,000 non-test lines. `Decide*` and `Apply` stay pure; `runtime.Runtime` stays an interface.

Where the plan's names changed, and why:

- `worktree` is part of `mission`. `Worktree` is a field of the `Missions` projection and `worktree.go` adds methods to `Missions` (`applyWorktreeRemoved`), so the two cannot sit in different packages.
- `telemetry` is a package of its own because `mission` embeds `telemetry.MissionTelemetryState`, while the process tree and authorship files must not import `mission`.
- `profiles` also holds the skills config (it shares `maxConfigBytes`), and `rex` and `observed` are split out of `runtime` because they sit above `mission` and `activity`.
- Three small helpers moved down so that no package imports one above it: `keyEscape` and `withBoundedTimeout` (from `rex_launch.go`) now live in `runtime` and are exported; four unexported telemetry helpers used by `rex` were exported.
- The 29 exported names that stuttered with their package after the move (`mission.MissionQueuedData`, `rex.RexRuntime`, ...) were renamed (`mission.QueuedData`, `rex.Runtime`, ...) with `gopls rename`; the `//nolint:revive` markers are gone.

## Event contracts (phase 5)

The rules of ADR 0053 as built. Details of the version mechanism are in [event-versioning.md](event-versioning.md).

- `eventlog.Envelope` has an optional `schema_version`. A line without it is version 1; versions 0 and 1 are never written, so every existing `events.jsonl` and every new v1 line is byte-identical to before.
- `eventlog.Upcasters` is the registry of pure steps from version n to n+1. `Store.ReplayAll` applies it on read; logs are never rewritten. The registry is empty today because no event has a second version yet.
- `Store.CheckVersions` reads every log without writing and fails with a typed `*eventlog.VersionError` (`errors.Is(err, ErrUnknownVersion)`) on the first event newer than the registry knows. `openHubStores` calls it before anything else, so `app.New` returns the error and the hub does not start; the file is untouched.
- `contracts/events/<context>/v1/<event>.schema.json` describes the `data` of the integration events other contexts consume: `QuestionAsked`, `AnswerConfirmed`, `AnswerBatchConfirmed` (inbox), `PageRendered` (pages), `SpecChanged` (specflow), `HostJoined`, `HostRevoked`, `HostAddressSet`, `HostProjectsSet` (hosts). Schemas are validated, not generated (ADR 0008) and use `additionalProperties: false`.
- Each of those events has a golden test in its owning context (`internal/platform/eventgolden.Check`): it validates the payload against the schema and compares it byte for byte with `testdata/<event>.golden.json`. `UPDATE_EVENT_GOLDEN=1` rewrites a golden file; doing so is only legitimate together with a new schema version and an upcaster.
- `internal/app/event_replay_test.go` replays a fixture log without `schema_version` and compares the read routes with a golden snapshot; the same snapshot was produced by the code before this phase.
- Phase 6 added `contracts/events/agents/v1` for `MissionRunning`, `MissionFinished`, `MissionFailed`, `MissionStopped`, `ReviewFinished`, `ReviewDelivered`, `ReviewDeliveryFailed`, `AnswerDelivered` and `DeliveryFailed`, each with a golden file. Not yet covered: the other mission events and the events of `projects`.

## Outbox and answer delivery (phase 6)

Decision: [ADR 0053](../adr/0053-versioned-integration-events-outbox-and-process-managers.md), details in [ADR 0054](../adr/0054-outbox-event-shapes-and-recovery-rules.md).

- `internal/platform/outbox` is the generic executor. It writes `OutboxIntentRecorded` before an effect, `OutboxAttempted` before it starts and `OutboxCompleted` after it (`done`, `failed`, `unknown`). `Record` is keyed by the causing event's ID, so a second delivery of that event records nothing; `Begin` lets exactly one caller run the effect; `Recover` runs after the replay.
- `internal/agents/domain/answerflow` is the pure process manager: `Evolve` is the step table (`requested`, `attempting`, `delivered`, `failed`, `needs-review`), `DecideRecovery` says what a restart does with each, and `PlanGroups` groups a batch by target in a stable order.
- `deliveranswer.Worker` takes an `Outbox` option. For a Rex target, `AnswerConfirmed` and `AnswerBatchConfirmed` record an intent before the job is queued (one for each target group), `deliverSerialized` begins it, and the result events the panel already knew (`AnswerDelivered`, `DeliveryFailed`) are followed by the completion. A manual retry records its own intent. A queue-full job closes its intent as `failed`.
- `app.New` subscribes the executor and the worker's `Apply` before the replay and calls `recoverDelivery` after it: an intent that never started runs once; an attempted one is not typed again and its questions get `DeliveryFailed` for the owner's existing retry button.
- What the owner sees is unchanged: the API, the golden route table, the SSE type lists and the payload of `AnswerDelivered` and `DeliveryFailed` (now frozen by `contracts/events/agents/v1`). `httpapi.sse` drops every `Outbox*` event, so none reaches the browser. A zero `config.Config{}` has no Rex target, so no intent is recorded and tests never touch a local tool.
- Not on the outbox, on purpose: a machine's answers (resent on start by `resendHostAnswers`) and the mission review send-back (a `not_sent` review waits for the owner, `TestReview_NothingIsSentAtStartUp`). A crash between the `AnswerConfirmed` append and its intent is closed by a scan, not by an atomic append (an append across contexts would make `inbox` write an `agents` intent): `Worker.Apply` remembers every answer confirmed after the project's first intent (so a log that predates the outbox is never touched) until an intent or a result for its question shows up, and `Recover` gives what is left `DeliveryFailed` ("the hub stopped before the agent was woken; send the answer again"). It does not wake the agent: a prompt cannot be typed twice safely (`TestOutbox_ConfirmedAnswerWithoutIntentAsksTheOwner`). One blind spot remains: an answer lost before the project's very first intent has nothing to compare with.

## Machine daemon split (phase 7)

`internal/hostd` was renamed `internal/daemon` first (owner decision): it is the daemon of a registered machine (`agentink-cli host run`), not the hub's `agentinkd`. Only the Go package and its docs changed; the CLI subcommands, flags, environment variables, sockets, data-directory paths, gRPC service and proto package names are unchanged. Error strings keep their `hostd:` prefix for now (they reach the owner's terminal and logs); renaming them is a separate decision.

The split is a move and rename, measured on the real import graph inside the old package (`internal/arch` pins the directions; a package below may not import one above it):

| Package | Non-test lines | Holds | Imports (inside the daemon) |
|---|---|---|---|
| `daemon/spool` | 941 | the durable outbound queue: items, refused notes, gaps, size limit | none |
| `daemon/ledger` | 241 | the command ledger, `Outcome` and its states | none |
| `daemon/projects` | 578 | clones and worktrees of a machine, the git helpers | none |
| `daemon/questions` | 440 | the question store on the disk, reconcile with the spool, withdrawals | `spool` |
| `daemon/missions` | 1,515 | Rex launches, stops, input, mission records, program checks, the launch brief | `ledger`, `projects`, `spool` |
| `daemon/branches` | 1,025 | ready commits, commits outside a turn, worktree sweeps | `ledger`, `missions`, `projects`, `spool` |
| `daemon` (root) | 1,952 | `Daemon`, the gRPC link and session, runner, socket and HTTP handlers (activity, questions), identity | all of the above |

Where the plan's names changed, and why:

- `link` stays in the root. The session loop calls ten `Daemon` methods (identity, link state, session end, hub file, clock skew), so a `link` package would need a port with as many methods and would only move the coupling. The root is the composition root of the machine, as ADR 0022 says, and is 1,952 lines.
- `questions` is the store, not the handlers. The HTTP handlers (`ask`, `withdraw`, `answer`) use the whole `Daemon` (projects, missions, hub file, spool, branches) and stay in the root.
- `projects` and `branches` are new packages. `projects` is the leaf that `missions` and `branches` both need; `branches` was 993 lines and the root stood at 2,948 before it left.
- `branches` reaches the missions through a two-method interface (`Lives`, `Busy`); `missions.Record` is the only type it imports from them.
- Two small test seams are exported on purpose: `questions.Store.WriteFile` (a test's own writer fails) and `branches.Manager.Hold` (a test stands for a long sweep).

The agents domain exception shrank with the split: only the root (activity handler, wake prompt) and `daemon/missions` may import `agents/domain/{activity,mission,observed,profiles,rex,runtime}`; the other five packages import nothing of the hub. The imports sit in four root and `missions` files, so a later change of the domain paths touches few files.

## DTO split (phase 4)

`platform/api/types.go` held the wire types of every context. It now keeps only the cross-cutting
envelopes (`Status`, `Error`, `EventStreamMessage`, 37 lines); the rest sits in one file per topic of the
same package, as `hosts.go`, `knowledge.go` and `orders.go` already did:

| File | Types |
|---|---|
| `inbox.go` | ask, inbox rows, questions, answers, batch confirm, retry delivery |
| `specflow.go` | spec summaries and details, spec requests, plans |
| `workflow.go` | workflow definitions, presets, skills sync, prompt transform |
| `village.go` | village layouts and requests |
| `missions.go` | mission view, launch and preview, worktree reasons, mission requests |
| `activity.go` | activity kinds, `ClippedText`, `MissionActivity` and its page |
| `review.go` | changed files, review comments, review requests |
| `files.go` | attachments, file content and search |
| `projects.go` | projects, folder picker, install |
| `devices.go` | devices |

The types did not move into the context packages. `platform/client`, `cmd/agentink-cli`, `platform/duckindex`
and `platform/httpapi` use most of them, and the platform may not import a context; several others
(`Project`, `MissionView`, `MissionActivity`, `WorkflowDefinition`) are read by two or more contexts, so
they must stay in the platform (shared value types). A per-context package would also have broken the
rule that a DTO package shared by several contexts lives in `platform`. Within one package the split is
mechanical: no import changed, and `TestTypes_Golden` (`platform/api/testdata/types.golden.json`, every
type marshaled empty and filled) plus the route and SSE goldens prove the JSON is byte-identical.

## Splitting `agents/dispatchmission` (INK-53 follow-up)

The mission dispatch slice was 3172 non-test lines, over the 3000 ceiling (exception 3300). Its
`Handler` methods share one lock and one queue, so the split moves the code that needs no handler state
down into three sub-packages of the agents domain (ADR 0052 approach: a slice may import its context's
domain tree; a domain package imports no slice). No behaviour, event type, route or JSON field changed.

| Package | Lines | Holds |
|---|---|---|
| `agents/dispatchmission` | 2984 | the handler, queue, launch, restore, reopen and host orchestration |
| `agents/domain/folders` | 111 | `Folders`: which folder a mission writes in (registered projects, data folder, symlinks) |
| `agents/domain/githost` | 76 | the GitHub origin and author settings read from a project for a machine launch |
| `agents/domain/hostlaunch` | 50 | `Conflict` (refusals the owner can fix) and `Validate` (requests that never go out) |

Exports and why: `folders.Folders{Projects, DataDir}` with `Of` and `Project` are what the handler's
`heldLocked`, `waitsLocked` and `planWorktree` call, and `Projects` is the one-method `List()` interface
so the package needs no slice type. `githost.Origin`, `Config` and `ErrNoGitHubOrigin` are used by the
preview and launch on a host; `githost.ReadTimeout` stays a variable only tests change, and
`dispatchmission.ErrNoGitHubOrigin` remains as an alias so callers do not change. `hostlaunch.Conflict`
is used by the HTTP error mapping and `hostlaunch.Validate` by the host launch. The size exception for
the slice is removed; `internal/arch` pins the new packages against importing a slice or another context.

## CLI split (INK-53 follow-up)

`cmd/agentink-cli` was a `package main` of 6,093 non-test lines (ceiling 3,000, exception 6,200). `main` packages live only in `cmd/` (ADR 0002), so the commands moved into non-main packages under `internal/cli` and `cmd/agentink-cli/main.go` is now a 19-line shim: it keeps `Version` (the justfile's `-X main.Version=` ldflag is unchanged) and calls `cli.Run`. Commands, flags, help text, exit codes and messages are byte-identical; the existing CLI tests ran unchanged against `cli.Run`.

The split follows the command groups, not the files. A package below may not import one above it (`internal/arch` pins the directions in `cliPackages`, and the hub packages each may use in `cliHubImports`):

| Package | Non-test lines | Holds | Imports (inside the CLI) |
|---|---|---|---|
| `cli/clikit` | 408 | `Env` (streams, config, client), exit codes, `UsageError`/`MachineError`, help text, `ParseInterspersed`, `Linef`, project-from-cwd, repeatable flags | none |
| `cli/questions` | 546 | `ask`, `answer`, `inbox`, `withdraw` | `clikit` |
| `cli/hook` | 588 | the hook adapter and `hook install` | `clikit` |
| `cli/host` | 483 | `host ...` and the machine daemon launcher | `clikit` |
| `cli/mcp` | 767 | the MCP stdio server | `clikit` |
| `cli/mission` | 623 | `mission ...`, `review show` | `clikit` |
| `cli/workspace` | 904 | `project`, `village`, `device`, `graph`, `report` | `clikit` |
| `cli/scout` | 615 | `scout ...` | `clikit`, `questions` |
| `cli/spec` | 1,061 | `spec ...`, `plan`, `module`, spec sync | `clikit`, `questions` |
| `cli` (root) | 324 | `Run`: global flags, config, dispatch table, `status` | all of the above |

Each command package keeps its methods on a private `type cli struct{ *clikit.Env }`, so the bodies moved with only their field names (`c.stdout` to `c.Stdout`) and shared helpers (`usageError`, `exitOK`, `writeLinef`) changed. `hook` and `host` are the only packages besides `spec` and `questions` that import the hub's domain (`cliHubImports`); the rest talk to agentinkd through `platform/client` only.

Exported on purpose, and why:

- `clikit`: everything the command packages share (`Env`, `Usage`, `Machine`, `Linef`, `ParseInterspersed`, `EmptyDash`, `ProjectFor`, `ProjectFromCwd`, `InkBinary`, `StringSliceFlag`, `MultiFlag`, the exit codes and the `Sub*`/`Key*` flag names). `Usage` and `Machine` are constructors because go vet rejects unkeyed literals of another package's struct.
- `questions.FormatQuestion`, `questions.WithAgent` (used by `scout ask`) and `questions.Answered` (used by `spec show`).
- `hook.RunAdapter` (the root dispatches `hook <agent>` before it resolves the config, so a hook never fails on config) and `hook.Command`.
- Test seams: `hook.Deadline` (the adapter's 800 ms limit; the root tests lengthen it), `host.GRPCLogger` (gRPC takes a logger only before first use), `spec.ModuleListing` and `spec.MaxCompactSpecLines` (read by the root tests that run the CLI against a real hub).

White-box tests of unexported functions moved next to them (`hook`, `mission`, `questions`); tests that run the whole CLI against a hub stay in `internal/cli` and call `Run` through a small `run` helper. The `sizeExceptions` entry for `cmd/agentink-cli` is gone: every package is under 1,100 lines.

## Knowledge domain split (INK-53 follow-up)

`internal/knowledge/domain` was 5,513 non-test lines (ceiling exception 4,800). It is now a root package plus three sub-packages, split along the real import graph. A move and rename only: no logic, event type, JSON field or route changed, and the size exception is gone.

| Package | Non-test lines | Holds | Imports |
|---|---|---|---|
| `domain` (root) | 693 | taxonomy (axes, normalisation, repo component discovery), the enrichment `Store`, shared kinds, `Completer`, small text helpers | none |
| `domain/scope` | 1,068 | `ScopeContext` and `SpecContext`, extractors for project, plan, spec, mission and scout scopes, candidate merging | `domain` |
| `domain/enrich` | 1,201 | `BatchTagger`: batch classification, heuristic and LLM enrichment, prompts | `domain`, `scope` |
| `domain/report` | 1,769 | business report: build, git changes, markdown, Mermaid, `ReportStore` | `domain`, `scope`, `enrich` |

`internal/arch` enforces the layering (`TestArch_KnowledgeDomainLayers`): the root imports no sub-package, `scope` only the root, `enrich` the root and `scope`, `report` the other three. Every package is under the 3,000-line ceiling.

Helpers exported so that no package imports one above it:

- Root, used by `scope`, `enrich` and `report`: `SourceKind*`, `CandidateKindDecision`, `StatusConfirmed`, `Completer` (from `batch.go`), `ClipStr`, `FirstNonEmpty`, `ShortScopeToken` (taxonomy needs it for cluster prefixes, so it cannot stay in `scope`), the taxonomy constants (`EnrichMode*`, `Domain*`, `Impact*`, `Kind*`, `Relation*`, `MaxTopicTags`, `Component*`).
- `enrich`, used by `report` to turn a spec decision into a report item with the same heuristics: `InferDomain`, `InferImpact`, `InferDecisionKind`, `DefaultBusinessSummary`, `ResolveRequestScopeID`.
- Three exported names that would stutter with their new package were renamed with `gopls rename`: `scope.ScopeContext` is `scope.Context`, `report.ReportInputs` is `report.Inputs`, `report.ReportStore` is `report.Store`.

## Steward domain split

`internal/steward/domain` (4,600 non-test lines, exception 4,700) held the AI provider abstraction, the
profile/provider vault, the OpenAI-compatible and CLI adapters, and the warm CLI session manager. It is now a
tree of sub-packages; the root directory holds no code. Behaviour, event types, JSON and routes are unchanged
(pure move; the tests moved with the code into external `_test` packages).

| Package | Non-test lines | Holds |
|---|---|---|
| `provider` | 945 | `Config`, `ChatRequest`, `AIProvider`, `FactoryOptions`, the shared sentinel errors and constants, the OpenAI-compatible adapter, path/URL helpers |
| `vault` | 1,225 | the 0600 `Vault` (config, providers, atomic persist), the built-in catalog, patch validation, availability probe |
| `cli` | 2,455 | CLI adapter (dialects, NDJSON stream parsing), process-group handling, the warm `SessionManager` |
| `factory` | 25 | `BuildProvider`, the one place that knows both adapters |

Layering (enforced by `TestArch_StewardDomainLayers`): `provider` imports no sibling; `vault` imports
`provider`; `cli` imports `provider` and `vault` (the session manager invalidates sessions when a vault
changes); `factory` imports `provider` and `cli`. `BuildProvider` moved out of `provider` because it needs
`cli`, which needs `provider`'s types; callers (`app`, `steward/chat`) now import `factory`.

Exported only because the move forced it:

- `provider.DefaultLookPath`, `ValidateBaseURL`, `IsLocalEndpoint`: used by the vault (availability and patch
  validation) and by the adapters, so they moved down into `provider`.
- `provider.CloneProvider`, `CloneTime`: the vault deep-copies configs and the session manager clones a
  config before a warm spawn.
- `provider.RoleUser/RoleAssistant/RoleTool`, `JSONKeyType/JSONKeyMessage`,
  `ChunkTextDelta/ChunkThinkDelta/ChunkToolStart/ChunkToolEnd/ChunkDone`, `DefaultRequestTimeout`,
  `EffortNone`, `SalvageFirstJSONObject`: protocol vocabulary shared by the OpenAI adapter (in `provider`) and
  the CLI adapter and session manager (in `cli`); they were unexported constants and one helper.

## App root split (INK-53 follow-up)

`internal/app` was 6,525 non-test lines against a ceiling of 3,000. The non-wiring logic moved into leaf
packages under `internal/app/`, with no change in behaviour: `TestRoutes_Golden`, the SSE type golden and
the app's own black-box tests run unchanged, because those tests drive the hub through `app.New`. `internal/app`
is now 2,695 lines and its size exception is removed.

| Package | Non-test lines | What moved |
|---|---|---|
| `internal/app` | 2,695 | `New`, `wire`, routes, lifecycle, host and orders/knowledge wiring, delivery routes |
| `internal/app/workspace` | 2,911 | file viewer and search, attachments, mission changes and git views, module marks, shipped modules, module context |
| `internal/app/installer` | 454 | project folder picker, install, workflow-skill sync |
| `internal/app/resume` | 232 | the mission resume page |
| `internal/app/scoutlauncher` | 220 | the Scout launcher adapter over the agent runtime |
| `internal/app/runtimenotify` | 175 | the throttled `MissionRuntimeUpdated` SSE nudge |
| `internal/agents/domain/observed` | `agy_hooks.go` | `EnsureAgyHooks`, `AgyHooksPath` (moved from `app`: one writer for agy's hooks file) |

Rules: a topic package is a leaf. It imports the contexts and the platform, never `internal/app` and never a
sibling topic (`TestArch_RejectsACrossContextImport` has the cases). `app` builds each one and mounts its
handlers.

Why the exported names exist:

- `workspace.New()` plus `Attach(Deps)` and `UseRecordChanges`, and the same `New()` plus `Attach` in `installer`
  and `resume`: the routes are mounted while `App` is being built, before the registry, the scanner, the
  activity store and the delivery worker exist. A method value of an empty service is bound first and the
  stores are attached when they exist. `UseRecordChanges` exists because `recordchanges` is built from
  `workspace.MissionWorkdir`, which in turn is needed by it.
- `workspace.Handle*`, `MissionWorkdir`, `LastLookAtChanges`, `ModuleContext`: the handlers and callbacks `app`
  hands to the agents, projects and dispatch modules.
- `workspace.SetTimeouts`, `SetSupplierClock`, `SetSupplierLimit`: the git timeouts were package variables that
  `export_test.go` changed; they are now set through these test-only entry points.
- `scoutlauncher.Lazy` resolves the runtime on each call (the scout module is built before the runtime);
  `scoutlauncher.New` is the fixed form that tests use.
- `runtimenotify.Notifier` (`Notify`, `Close`): the throttle state left `App`, so `App` keeps no mutex.
