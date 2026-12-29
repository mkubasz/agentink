# Agent Runtime & Durable Event-Sourced Workflows

Design note & architectural blueprint capturing how `AgentInk` combines:

1. **OODA Harness discipline** (Oskar Dudycz, *Vibing, Harness and OODA loop*): keeping *Orient* and *Decide* anchored in explicit specs, architectural tests, and interactive Clarify rounds with the owner, rather than outsourcing architectural judgment to unconstrained *Act* loops.
2. **Durable Event-Sourced Workflows & Deciders** (Oskar Dudycz, *Workflow Engine design proposal / Emmett*): pure `evolve` + `decide` functions over append-only event streams acting as both inbox and outbox, allowing long-running workflows to pause indefinitely (e.g., waiting for owner answers) without holding goroutines or external workflow servers.
3. **Idiomatic Go Multi-Agent Runner patterns** (`nlpodyssey/openai-agents-go`): a centralized `Runner` loop with provider-agnostic `ModelProvider`, `MCP` tools, `Session`, `RunBudget` (`MaxTurns`/`MaxTokens`/`Timeout`), input/output `Guardrails`, explicit `Handoffs`, and `RunHooks` / `RunTrace` telemetry.

---

## 1. Pure Decider (`evolve` + `decide`) over Event Streams

Every stateful slice in `internal/<context>/domain/` separates:

- **`evolve` (`Apply(eventlog.Envelope)`)**: pure projection from persisted events to in-memory state (zero I/O, idempotent replay via `bus.Subscribe`).
- **`decide` (`Decide*(input) (decision, error)`)**: pure decision functions returning event payloads and side-effect intents without touching disk, sockets, or subprocesses (first implemented in `internal/agents/domain/mission/decider.go` for `DecideLaunch`, `DecideLaunchOutcome`, and `DecideStop`).
- **Act (`internal/<context>/<slice>/handler.go`)**: thin I/O adapter that executes runtime calls, publishes decided events to `events.jsonl`, and enforces concurrency/security boundaries.

### Target Outbox Evolution (`INK-7`)
Today, async delivery (`deliveranswer`, `obsidianbackup`) uses bounded in-memory queues via `bus.React`. In `INK-7`, external side-effect intents will be checkpointed in the event stream itself (outbox pattern):

1. Domain `decide` records the durable intent (e.g., `AnswerBatchConfirmed` or `MissionQueued`).
2. A durable processor checks unacknowledged intents on startup (post-`replay()`) and on live events, executing idempotent delivery and appending the completion checkpoint (`AnswerDelivered`, `MissionRunning`, `MissionFinished`).
3. Waiting states (e.g., a mission paused on Clarify questions) consume zero goroutines: `MissionPaused` records the `round_id` + `session_ref`, and `AnswerBatchConfirmed` triggers resumption from the last checkpoint.

---

## 2. Runtime-Neutral Seam: `rex.Runtime` (Local CLI) + Future `APIRuntime` (Go + MCP)

`internal/agents/domain/runtime/runtime.go` defines one `Runtime` interface shared by all mission backends:

| Capability | `rex.Runtime` v1 (`INK-4`, shipped) | `APIRuntime` (`INK-7`, planned) |
|---|---|---|
| Execution model | Local interactive CLI (`agy`, `claude`, `codex`) in Rex Server blocks via `rex api call` | Native Go `Runner` loop calling `ModelProvider` APIs + MCP tool servers |
| Best use cases | Coding, repo edits, interactive terminal sessions | Scouting, research, triage, structured analysis, MCP-backed automation |
| Budget & safety | Operator profile allowlist, `LocalLaunchGuard`, 16 KB prompt cap | `RunBudget` (`MaxTurns`, `MaxTokens`, `Timeout`), input/output `Guardrails` enforcing `security.md #13` |
| Pause / Resume | Live terminal waits for `rex send` wake-up carrying IDs only | Durable pause (`waiting_for_owner`) persisted via `Session` + `AnswerBatchConfirmed` resume |
| Observability | Agent hooks → `agentink-cli hook` → per-mission `activity.jsonl` + SSE (`INK-8`, ADR 0016); 3 s `watchmissions` poll + exit code as fallback | `RunHooks` writing the same `MissionActivity` records + `RunTrace` summary |

### Already Prepared Seams in `internal/agents/domain/`
- `runtime.Capabilities`: includes `SupportsResume` and `SupportsStreaming` alongside `SupportsFocus`, `SupportsStop`, and `SupportsInteractiveTerminal`.
- `LaunchRequest.Budget`: optional `*RunBudget` (`MaxTurns`, `MaxTokens`, `Timeout`).
- `InspectResult.Trace`, `MissionFinishedData.Trace`, `MissionFailedData.Trace`: optional `*RunTrace` (`TraceID`, `Turns`, `ToolCalls`, `TokensIn`, `TokensOut`, `Handoffs`, `DurationMS`).

### Observed runtime: activity from hooks (`INK-8`, ADR 0016)
- `observed.Runtime` wraps any `Runtime`: before `Launch` it hands the agent `AGENTINK_MISSION_ID`, `AGENTINK_PROJECT`, `AGENTINK_SOCKET`, `AGENTINK_BIN` and `AGENTINK_REDACT_ENV`, and wires the agent's hooks to `"$AGENTINK_BIN" hook <claude|agy>` — for Claude a per-session `--settings` file, for agy `<cwd>/.agents/hooks.json` (written only when absent, kept out of git through `info/exclude`). Missions and Scout expeditions share it.
- `agentink-cli hook` normalizes each payload to a `MissionActivity` (`session_start`, `prompt`, `tool_start`/`tool_end`/`tool_failed`, `notification`, `permission_request`, `turn_end`, `session_end`), masks secrets, clips at 256 KB, and posts it on the Unix socket; it always answers `{}` with exit 0 within 1 s.
- Records go to `<data>/activity/<mission-id>/activity.jsonl`, never to `events.jsonl`; the pure decider (`activity_decider.go`) turns them into `working` / `awaiting_permission` / `awaiting_prompt` / `ended`, and only that state change (`MissionStateChanged`) and the deletion (`MissionActivityDeleted`) enter the event log. `hub_stopped` / `hub_started` markers show where the timeline may have a gap.
- Open permission waits are tracked as a FIFO `pending_permissions` queue on `ActivityState` / `MissionStateChanged` (`INK-71`, originally `4a435e6`): parallel `BypassSandbox` tool calls do not overwrite one another, `PostToolUse` removes only its own `tool_call_id`, and `SendInput` on a tool-backed permission rotates to the next queued call or applies a 5 s `InboxAt` cooldown (`LastKeySentAt`) rather than permanently clearing to `working` before `PostToolUse` arrives. A per-mission mutex serializes `dispatchmission.Handler.SendInput` with `recordactivity.Handler.publishState` so concurrent `PostToolUse` events and Inbox key clicks never race. `RexRuntime.SendKey` validates profile-declared modified keys (`ctrl+k`, `alt+j`) via `ValidateRexKey` while rejecting terminal interrupt signals (including multi-modifier variants such as `ctrl+alt+c` and `ctrl+shift+z`); Scout `sendinput` applies the same key bound, and external hook sessions (`runtime_kind === 'external'`) are excluded from Inbox quick-reply controls.
- A future `APIRuntime` writes the same records from `RunHooks`, so the panel's timeline and `agentink-cli mission show` need no second path.

---

## 3. Handoffs Mapped to `WorkflowDefinition`

Rather than hiding agent delegation inside ad-hoc prompts, multi-agent handoffs in `INK-7` map onto the existing `WorkflowDefinition` stages, roles, and guards (`internal/specflow/domain/workflow.go`):

- A handoff is an explicit tool call (`handoff_to_stage`) validated against the project's declared transitions and guards (`require_no_open_critical_questions`, `require_note`).
- Every handoff appends a traceable transition event and updates `RunTrace.Handoffs`, keeping Village avatars and Quest Board columns synchronized with the active specialist agent.

---

## 4. Guardrails That Never Relax

1. **Answer-as-data (`docs/architecture/security.md §3 #13`)**: in `APIRuntime`, owner words and OCR text are passed strictly in structured data slots / tool results — never concatenated into system instructions — and verified by an input guardrail.
2. **Bounded execution**: every API mission requires a non-zero `RunBudget` (`MaxTurns`, `Timeout`), preventing runaway loops or unbounded spend.
3. **Owner-in-the-loop for decisions**: `APIRuntime` agents ask structured questions via the same Inbox/round API (`round_id`), pausing cleanly until the owner confirms via the browser panel or e-ink loop.
4. **Zero-value test isolation**: `APIRuntime` and MCP servers stay off on zero-value `config.Config{}` and never hit external networks during `just gate` or `just race`.
