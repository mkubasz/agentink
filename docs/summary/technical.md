# AgentInk: technical documentation

How AgentInk is built. What it does for the owner is in [`functional.md`](functional.md); what is still to
build is in [`roadmap.md`](roadmap.md). Every diagram named here is listed in
[`../architecture/diagrams/README.md`](../architecture/diagrams/README.md) in Mermaid and Excalidraw form.
Decisions live in [`docs/adr/`](../adr/README.md), one per choice that is expensive to reverse.

## 1. System at a glance

One Go service, `agentinkd`, owns all local state. Clients are thin: the browser panel and desktop shells
use HTTP and server-sent events (SSE); `agentink-cli` uses a Unix socket; e-ink readers use WebDAV with a
per-device token. Coding agents run outside the hub (in Rex panes or worktrees) and report back through
hooks and the CLI. A host daemon on another machine dials the hub over gRPC.

```mermaid
flowchart TB
  web["Browser panel<br/>(HTTP + SSE)"]
  desk["Desktop shells<br/>Tauri, Wails, GPUI"]
  cli["agentink-cli<br/>(Unix socket)"]
  eink["E-ink readers<br/>(WebDAV, device token)"]
  hub["agentinkd - the hub<br/>API, event log, projections, supervisors"]
  data["Local data<br/>events.jsonl, DuckDB index,<br/>activity, attachments"]
  agents["Coding agents<br/>claude, agy, codex via Rex"]
  host["Remote host daemon<br/>(gRPC, INK-19)"]
  sbx["Sandboxes<br/>OpenShell engine"]
  web --> hub
  desk --> hub
  cli --> hub
  eink --> hub
  hub -->|read / write| data
  hub -->|launch, stop| agents
  hub -->|dial| host
  hub -.->|control plane| sbx
```

*System context:* [Excalidraw](../architecture/diagrams/system-context.excalidraw) · [Mermaid source](../architecture/diagrams/system-context.mmd)

## 2. Repository layout

| Path | Contents |
|---|---|
| `cmd/agentinkd`, `cmd/agentink-cli` | The only `main` packages for the hub and the CLI (ADR 0002) |
| `internal/<context>/<slice>/` | One use case: `command.go`, `handler.go`, `events.go`, tests |
| `internal/<context>/domain/` | Pure types, `Decide*` and `Apply`, ports |
| `internal/platform/` | Shared infrastructure: `eventlog`, `bus`, `duckindex`, `httpapi`, `grpcapi`, `gitworktree`, `config`, `redact`, `webdav`, `specguard` |
| `internal/app/` | Composition root: the only place that wires slices together |
| `internal/web/` | The embedded panel: static assets, no frontend build step |
| `desktop/{tauri,wails,gpui}` | Desktop shells, each starting its own private hub; Wails uses the running `agentinkd` first (ADR 0078) |
| `contracts/` | JSON schemas, validated in tests, not generated (ADR 0008) |
| `worker/` | Python handwriting worker, a local service (ADR 0007) |
| `sandboxes/` | Sandbox catalog templates (INK-50) |
| `deploy/` | Container image, Kubernetes base and overlays, systemd unit, encoder service |
| `installer/` | Linux, macOS and Windows packaging |
| `docs/` | Specs, ADRs, plans, architecture notes, this summary |

## 3. Bounded contexts and slices

```mermaid
flowchart TB
  app["internal/app<br/>composition root"]
  agents["agents"]
  inbox["inbox"]
  specflow["specflow"]
  projects["projects"]
  scout["scout"]
  steward["steward"]
  knowledge["knowledge"]
  orders["orders"]
  worlds["worlds"]
  sbx["sandboxes"]
  hosts["hosts"]
  ink["ink (readers)"]
  pages["pages"]
  web["web (panel)"]
  daemon["daemon"]
  plat["internal/platform<br/>eventlog, bus, duckindex, httpapi, gitworktree, config, redact"]
  app -->|wires| agents
  app --> inbox
  app --> specflow
  app --> projects
  app --> scout
  agents -.-> steward
  inbox -.-> knowledge
  specflow -.-> orders
  projects -.-> worlds
  scout -.->|INK-50| sbx
  steward -.-> hosts
  orders -.-> pages
  worlds -.-> web
  hosts --> plat
  pages --> plat
  web --> plat
```

*Bounded contexts:* [Excalidraw](../architecture/diagrams/bounded-contexts.excalidraw) · [Mermaid source](../architecture/diagrams/bounded-contexts.mmd)

Contexts under `internal/`: `agents`, `inbox`, `specflow`, `projects`, `scout`, `steward`, `knowledge`,
`orders`, `worlds`, `hosts`, `daemon`, `ink` (readers), `pages`, `sandboxes`, `web`.

The import rule (ADR 0001, enforced by `internal/arch`): a slice imports only its own context's `domain`,
`internal/platform` and the contracts. Contexts never import each other; `internal/app` composes them.
Live external side-effects (answer delivery, Obsidian backup, future rex or OCR triggers) are registered
with `bus.React` on a bounded async worker drained in `App.Close()`, never with `bus.Subscribe`, which
replays history at start. They default off on a zero-value `config.Config{}` so tests never touch local tools.

### Modules (INK-53)

Each context has a module (`internal/<context>/module`) that builds its projections and slices, registers its
read models, its `bus.React` reactions and its HTTP routes, and closes what it owns; `internal/app` only builds
the modules and wires them (ADR 0052). `agents/domain` is a tree of sub-packages (`activity`, `runtime`,
`profiles`, `telemetry`, `mission`, `review`, `rex`, `observed`), and the machine daemon is
`internal/daemon` (`spool`, `ledger`, `projects`, `questions`, `missions`, `branches`). View types live in
per-topic files of `internal/platform/api`. Events carry an optional `schema_version` (absent is v1), and
answer delivery runs through an idempotent outbox (ADR 0053, ADR 0054). Details and the package map:
[`modular-hub`](../architecture/modular-hub.md), [`event-versioning`](../architecture/event-versioning.md).

## 4. Event sourcing

```mermaid
flowchart TB
  cmd["Command<br/>(HTTP, CLI, hook)"]
  slice["Slice handler<br/>thin I/O adapter"]
  decide["domain Decide*<br/>pure, returns events + intents"]
  log["events.jsonl<br/>append-only truth per project"]
  apply["domain Apply<br/>pure evolve on replay"]
  bus["bus.React workers<br/>bounded async side-effects"]
  idx["DuckDB index<br/>derived, rebuilt at start"]
  sse["SSE /v1/events<br/>panel refreshes"]
  ext["External side-effects<br/>answer delivery, Obsidian backup"]
  cmd --> slice
  slice --> decide
  decide -->|events| log
  log -->|replay| apply
  log --> bus
  log --> idx
  apply --> sse
  bus --> ext
```

*Event sourcing:* [Excalidraw](../architecture/diagrams/event-sourcing.excalidraw) · [Mermaid source](../architecture/diagrams/event-sourcing.mmd)

- **Truth:** an append-only `events.jsonl` per project (ADR 0005 fixes the envelope and ULID identifiers).
- **Decide / Apply:** domain functions are pure. `Decide*` returns events and side-effect intents;
  `Apply` folds events into state. Handlers do the I/O and append the decided events.
- **Projections:** DuckDB (`hub.duckdb`) is a derived index, dropped and rebuilt at each start (ADR 0012).
  The decision graph uses DuckPGQ when installed, with a CTE fallback (ADR 0019).
- **Realtime:** the hub fans events out on `GET /v1/events` (SSE). A new SSE event type must be added to
  both `internal/web/assets/core/sse-worker.js` (`EVENT_TYPES`) and `core/realtime.js`
  (`DEFAULT_HUB_EVENTS`), or the SharedWorker silently drops it.
- **Outbox direction (INK-7):** external intents move into the event stream so waiting states consume no
  goroutines; see [`agent-runtime-and-durable-workflows`](../architecture/agent-runtime-and-durable-workflows.md).

## 5. Agents and missions

`agents/domain.Runtime` is the seam behind which a mission runs. `rex.Runtime` launches an interactive CLI
agent (`claude`, `agy`, `codex`) in a Rex pane through `rex api call`; a future `APIRuntime` will call model
APIs directly with a `RunBudget` and guardrails. `observed.Runtime` wraps either one and wires the agent's
hooks to `agentink-cli hook`, which normalizes tool and prompt events into a per-mission
`activity.jsonl` (secrets masked, 256 KB clip, always answers `{}` within one second, ADR 0016).

```mermaid
flowchart TB
  q["queued<br/>waiting for a free folder or slot"]
  l["launching<br/>Rex pane or worktree"]
  r["running<br/>hooks stream activity"]
  w["working / awaiting_permission /<br/>awaiting_prompt (activity state)"]
  fin["finished"]
  fail["failed"]
  stop["stopped"]
  rev["review: changes of this mission,<br/>send back or accept"]
  q --> l
  l --> r
  r --> w
  w --> fin
  w --> fail
  w --> stop
  fin --> rev
  rev -.->|send back| r
```

*Mission lifecycle:* [Excalidraw](../architecture/diagrams/mission-lifecycle.excalidraw) · [Mermaid source](../architecture/diagrams/mission-lifecycle.mmd)

Mission status values: `queued`, `launching`, `running`, `finished`, `failed`, `stopped`. Inside `running`,
the pure activity decider derives `working`, `awaiting_permission`, `awaiting_prompt` and `ended`.
Folder isolation, worktrees and review evidence are described in
[`mission-folders-changes-and-review`](../architecture/mission-folders-changes-and-review.md); the diagram is
[`mission-folders-and-review`](../architecture/diagrams/mission-folders-and-review.mmd).

## 6. Questions, answers and the spec flow

```mermaid
sequenceDiagram
  participant A as Agent
  participant C as agentink-cli
  participant H as agentinkd
  participant P as Panel / e-ink reader
  participant O as Owner
  A->>C: agentink-cli ask question.json
  C->>H: askquestion over the Unix socket
  H->>P: InboxItem + SSE event
  P->>O: page or panel card with options
  O->>P: answer: choice, text or handwriting
  P->>H: answer (handwriting is data, via OCR)
  H->>H: confirmanswer, syncspec Clarify section
  H-->>A: deliveranswer: agentink-cli answer with the question ID only
```

*Question and answer loop:* [Excalidraw](../architecture/diagrams/question-answer-loop.excalidraw) · [Mermaid source](../architecture/diagrams/question-answer-loop.mmd)

`inbox` owns questions (`askquestion`, `confirmanswer`, `listinbox`, `withdrawquestion`, `getquestion`).
`ink` ingests reader input; `pages` renders pages with Typst (ADR 0006). Recognized handwriting stays in
`ocr.json` and answer events; the prompt to an agent carries the question ID and the
`agentink-cli answer` command only (security model, brief §7).

`specflow` indexes `docs/specs/` and `docs/plans/` into data-driven workflow columns (a
`WorkflowDefinition`, not seven hardcoded states), moves specs with a hash compare-and-swap, and writes
`## Clarify` answers back atomically.

```mermaid
flowchart TB
  b["Backlog<br/>status: todo"]
  a["Analyst<br/>why"]
  re["Researcher<br/>what"]
  ar["Architect<br/>how"]
  dev["Developer<br/>TDD, slice by slice"]
  qa["QA<br/>run where the product runs"]
  done["Done<br/>archive/"]
  b --> a
  a --> re
  re --> ar
  ar --> dev
  dev --> qa
  qa --> done
```

*Spec flow board:* [Excalidraw](../architecture/diagrams/spec-flow-board.excalidraw) · [Mermaid source](../architecture/diagrams/spec-flow-board.mmd)

## 7. HTTP, SSE and CLI surface

`internal/platform/httpapi` serves `/v1/*` with `RecoverPanic` and `LogAccess` (normalized route patterns,
no bodies, queries or tokens). Probes: `/healthz/live` and `/healthz/ready`. Route families:

| Family | Examples |
|---|---|
| Status and events | `GET /v1/status`, `GET /v1/events` (SSE) |
| Questions | `POST /v1/questions`, `…/{id}/answer`, `…/confirm-batch`, `…/{id}/withdraw` |
| Projects and specs | `/v1/projects`, `…/{slug}/specs/{id}/move`, `…/plans`, `…/village`, `…/workflow` |
| Missions | `POST /v1/missions`, `…/{id}/activity`, `…/changes`, `…/stop`, `…/review/finish` |
| Scout | `/v1/scout/expeditions`, `…/launch`, `…/sandbox/*`, `/v1/scout/equipment` |
| Orders, knowledge, steward | `/v1/orders`, `/v1/knowledge/*`, `/v1/steward/*`, `/v1/decisions/*` |
| Hosts and devices | `/v1/hosts`, `/v1/devices` |
| World | `/v1/world`, `/v1/villages` |

When writing browser code or mocks, derive payloads from `internal/platform/api/*.go` (for example
`GET /v1/questions/{id}` nests `body` and `options` under `question`, and `MissionView.wait_keys` is a list
of `{key, label, tone}`).

## 8. Data on disk

| Data | Location | Kind |
|---|---|---|
| Event logs | `<data>/projects/<slug>/events.jsonl` | Truth |
| Mission activity | `<data>/activity/<mission-id>/activity.jsonl` (`0600`) | Truth, outside the event log |
| Steward config, orders, equipment vault, pages | `<data>/steward.json`, `orders.json`, … (`0600`) | Truth |
| Decision graph and reports | `decision-graph.jsonl`, `business-reports.jsonl` | Truth |
| Index | `<data>/hub.duckdb` | Derived |
| Reader share | `<data>/dav/Ink/` (WebDAV) | Exchange folder |

Profiles (ADR 0043, INK-49 designed) move these roots under
`$XDG_{DATA,CONFIG,STATE,CACHE}_HOME/agentink/profiles/<name>/`. Backup and restore are designed in
[`backup`](../architecture/backup.md).

## 9. Configuration

Resolved in `internal/platform/config` with an explicit boot-time `Validate()` (loud errors, never a panic).
Notable variables: `AGENTINK_DATA`, `AGENTINK_SOCKET`, `AGENTINK_HTTP`, `AGENTINK_HTTP_ALLOWED_HOSTS`,
`AGENTINK_ENABLE_AGENT_LAUNCH`, `AGENTINK_MAX_ACTIVE_MISSIONS`, `AGENTINK_REX`, `AGENTINK_WEBDAV`,
`AGENTINK_STEWARD_OFFLINE`, `AGENTINK_RENDER`, `AGENTINK_OBSIDIAN_*`, `AGENTINK_LOG_LEVEL` and
`AGENTINK_LOG_FORMAT` (`text|json`). Live agent launch is off unless enabled.

## 10. Lifecycle and reliability

Listeners and background loops run as managed units with a `sync.Once`-closed `requested` channel, a shared
bounded shutdown context (`context.WithoutCancel`) and `errors.Join` aggregation; `Close()` is idempotent.
Health probes run in parallel and never block liveness on external CLIs; a capacity-1 semaphore bounds
concurrent probes. Run `just race` when touching concurrency.

## 11. Security model

Summary of [`security.md`](../architecture/security.md): handwriting and anything from a reader is untrusted
data; critical steps need the stamp zone; the hub listens on loopback or Tailscale with a token per device
(sha256 at rest); agents keep their own permissions; secrets are masked in activity and logs. Every control
names its test. Internal CLI subprocesses (Steward, Orders, Knowledge) set `AGENTINK_HOOK_DISABLE=1` and an
empty MCP config so user servers do not load.

## 12. Deployment

```mermaid
flowchart TB
  pdesk["Personal: desktop shell<br/>Tauri / Wails / GPUI"]
  pweb["Enterprise: browser<br/>agentink-web"]
  phub["agentinkd on the workstation<br/>private data dir, loopback, Unix socket"]
  khub["agentinkd StatefulSet<br/>k3d / k3s / k8s"]
  pdata["Profile data dir<br/>(XDG, INK-49)"]
  kdata["Persistent volume<br/>network policy, ingress"]
  sbx["Sandboxes via OpenShell<br/>(rootless, planned)"]
  pdesk --> phub
  pweb --> khub
  phub --> pdata
  khub --> kdata
  phub -.-> sbx
  khub -.-> sbx
```

*Deployment modes:* [Excalidraw](../architecture/diagrams/deployment-modes.excalidraw) · [Mermaid source](../architecture/diagrams/deployment-modes.mmd)

- **Personal:** a desktop shell starts a private `agentinkd` bound to `127.0.0.1:0`, a Unix socket and a
  private data directory. Packages: user archive, DEB, AppImage, Arch (`installer/`, ADR 0042).
- **Kubernetes:** `deploy/k8s` is a Kustomize base (namespace, StatefulSet, service, ingress, network
  policy) with `k3d` and `cluster` overlays (ADR 0027, 0046); `just k3d-up` creates a local cluster.
- **Systemd:** `deploy/infrastructure/agentinkd.service`.
- **Optional services:** the encoder inference service (`deploy/encoder-inference`, ADR 0031) and SonarQube
  (`compose.sonar.yml`) for quality scans.

## 13. Build, test and quality

`just` is the single entry point (ADR 0009). `just gate` runs test, lint and provenance before every
commit; `just e2e` runs the whole loop with fakes at the end of each phase; `just race` runs `go test -race`.

| Recipe | Purpose |
|---|---|
| `build`, `build-linux` | `.bin/daemon/agentinkd` and `.bin/cli/agentink-cli` |
| `tauri-build`, `wails-build`, `gpui-build` | Desktop shells |
| `test`, `web-test`, `worker` | Go, panel and Python tests |
| `lint`, `go-lint`, `go-quality` | golangci-lint v2, ruff, mypy |
| `provenance` | No upstream (dark-factory) names in the tree (ADR 0003) |
| `k3d-up`, `k8s-image` | Local cluster |

Go style follows the `samber/cc-skills-golang` skills; `.golangci.yml` is the source of truth and
`//nolint:<linter> // reason` is the only allowed form.

## 14. Sandboxes (INK-50)

A universal sandbox manager shaped like the Kubernetes control plane: a lifecycle API, a state store, a
controller that reconciles, and drivers for engines. Phases 0 to 3 are built (contracts, pure domain, ten
use-case slices, memory store, fake driver, conformance suite). Detail:
[`sandboxes`](../architecture/sandboxes.md) and
[`sandboxes-implementation`](../architecture/sandboxes-implementation.md).

| Diagram | Mermaid | Excalidraw |
|---|---|---|
| Control plane | [mmd](../architecture/diagrams/sandboxes-control-plane.mmd) | [excalidraw](../architecture/diagrams/sandboxes-control-plane.excalidraw) |
| Lifecycle | [mmd](../architecture/diagrams/sandboxes-lifecycle.mmd) | [excalidraw](../architecture/diagrams/sandboxes-lifecycle.excalidraw) |
| Create | [mmd](../architecture/diagrams/sandboxes-create.mmd) | [excalidraw](../architecture/diagrams/sandboxes-create.excalidraw) |
| Restart and crash | [mmd](../architecture/diagrams/sandboxes-restart-and-crash.mmd) | [excalidraw](../architecture/diagrams/sandboxes-restart-and-crash.excalidraw) |

The word "provider" is never used for AgentInk's own sandbox concepts, because OpenShell already uses it for
credentials; the neutral terms are engine, driver and target.

## 15. Other subsystems

| Subsystem | Note |
|---|---|
| Worlds and campaigns | [`worlds`](../architecture/worlds.md), [`campaigns`](../architecture/campaigns.md), [`empire-map`](../architecture/empire-map.md) |
| AI rules, routers, gateways | [`ai-rules-routers-and-gateways`](../architecture/ai-rules-routers-and-gateways.md) (designed) |
| Encoder inference | [`encoder-inference`](../architecture/encoder-inference.md) |
| Profiles | [`profiles`](../architecture/profiles.md) (designed) |
| Installers | [`installers`](../architecture/installers.md) |
| Backup | [`backup`](../architecture/backup.md) (designed) |
