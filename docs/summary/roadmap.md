# AgentInk: roadmap and future work

What is open, in what order, and what proof each step needs. The record of each item is its spec under
[`docs/specs/`](../specs/README.md); this page groups them by theme. Status is the spec's `status:` field
on 2026-12-26: `doing` means work has started, `todo` means a spec exists and nothing is built yet,
`blocked` means waiting on something outside the spec.

![Roadmap overview](../architecture/diagrams/roadmap-overview.excalidraw)

```mermaid
flowchart TB
  now["Now (doing): INK-19 remote hosts, INK-41 settings, INK-43/44/45/48 worlds and campaigns"]
  now --> sb["Sandboxes: INK-50, 46, 47, 24"]
  now --> data["Data safety: INK-52 backup, INK-25 reliability"]
  now --> ux["Shells and UI: INK-51 Wails 3.2 + MCP, INK-49 profiles"]
  sb -.-> ai["AI layer: INK-42 rules, routers, gateways; INK-9 decision memory; INK-5 handwriting"]
  data -.-> flow["Spec flow tooling: INK-2, 26, 28, 29"]
  ux -.-> plat["Platform: INK-40 distribution"]
```

Files: [Excalidraw](../architecture/diagrams/roadmap-overview.excalidraw) ·
[Mermaid](../architecture/diagrams/roadmap-overview.mmd).

## 1. In progress

| Spec | Theme | What is left |
|---|---|---|
| INK-19 | Claude agents on a VPS driven from the local hub through a host daemon that dials in (ADR 0022); results return as a branch | Finish the stages after the Linux probe (mission to branch, reconnect, panel); the sandbox runner will reuse the host link (INK-50 phase 9) |
| INK-41 | Settings view with an anchor rail, search, autosave | Complete the sections as the new subsystems land |
| INK-43 | Multiple worlds on one template | Finish the world-pack template and the Rome world |
| INK-44 | Roman campaigns as the Expeditions view | Campaign data and launch flow |
| INK-45 | Zoomable empire map and historical characters | Map assets, viewport, character cards |
| INK-48 | World Map shows only the empire map; cities are projects; Campaigns tab | Move cities to project anchors (ADR 0032) |

## 2. Sandboxes (INK-50 and followers)

The largest planned block. Phases 0 to 3 are built. Phases 4 to 9 are specified in
[`docs/plans/sandbox-control.md`](../plans/sandbox-control.md); design in
[`sandboxes`](../architecture/sandboxes.md) and
[`sandboxes-implementation`](../architecture/sandboxes-implementation.md).

![Sandbox roadmap](../architecture/diagrams/sandbox-roadmap.excalidraw)

```mermaid
flowchart TB
  p03["Phases 0 to 3 (done): contracts, domain, slices, memory store, fake driver, conformance"]
  p03 --> p4["4. Controller: reconcile loop, TTL, adoption"]
  p4 --> p5["5. Catalog loader: YAML templates, revisions"]
  p5 --> p6["6. State store adapters: SQLite, etcd, outbox relay"]
  p6 --> p7["7. OpenShell driver, moved out of Scout"]
  p7 --> p8["8. Wiring: HTTP v1, CLI, SSE, Scout facade"]
  p8 -.-> p9["9. Remote runner and more drivers"]
```

Files: [Excalidraw](../architecture/diagrams/sandbox-roadmap.excalidraw) ·
[Mermaid](../architecture/diagrams/sandbox-roadmap.mmd).

| Phase | Delivers | Proof |
|---|---|---|
| 4 Controller | `internal/sandboxes/controller`, a managed lifecycle unit: claim, observe, one driver call per step, retry with backoff, TTL, quota, adoption after restart | Conformance acceptance tests run through the controller; `just race` |
| 5 Catalog | `go:embed` catalog, YAML validated against `contracts/sandboxes/catalog/v1`, immutable `id@revision`, `scout-lab` template, `agentink-cli sandbox catalog lint` | A new YAML dependency needs an ADR and an `ACKNOWLEDGMENTS.md` entry |
| 6 Store adapters | SQLite (`modernc.org/sqlite`) then etcd; outbox relay to the event log and SSE; `agentink-cli sandbox store check` | Both pass `conformance.RunStateStore`; etcd run is `just test-etcd`, outside `just gate` |
| 7 OpenShell driver | Command pipeline moved from `internal/scout/manage`, policy from fragments, credential bindings mapped inside the driver only | `conformance.RunDriver` against a command stub; one live `just smoke-sandbox` |
| 8 Wiring | HTTP v1 with `Idempotency-Key`, `If-Match`, `problem+json`, SSE with `Last-Event-ID`; `agentink-cli sandbox …`; Scout calls the manager | SSE types registered in both browser files; `internal/arch` import rule |
| 9 Later | Remote runner over the INK-19 link, Kubernetes Agent Sandbox, E2B, OpenSandbox drivers | Each driver passes the same conformance suite |

Related specs:

| Spec | Goal |
|---|---|
| INK-24 | Run an agent inside an OpenShell sandbox as a host (needs INK-50 and INK-19) |
| INK-46 | Choose small, Polish-capable encoder models to run in a sandbox |
| INK-47 | OpenShell sandbox and in-cluster service for encoder inference (bi- and cross-encoders); the service exists under `deploy/encoder-inference`, a Go slice that calls it does not |

## 3. Data safety and reliability

| Spec | Goal | Notes |
|---|---|---|
| INK-52 | Back up and restore the hub's data with DuckDB, from the CLI and the web client | Designed: ADR 0050 and 0051, [`backup`](../architecture/backup.md). Targets: local directory, SFTP, S3-compatible; settings in `backup.yaml`; secrets by reference (`env:`, `file:`, `pm:` reserved) |
| INK-25 | Durable delivery and hub reliability | A confirmed answer reaches the agent or the hub says so; side effects survive a restart (the outbox part of INK-7); no orphaned Rex panes; bounded activity history |
| INK-26 | Mission report, control and Inbox | A mission ends with a report the owner can judge, not an exit code; the Inbox offers only actions that would work |

## 4. Shells, profiles and distribution

| Spec | Goal | Notes |
|---|---|---|
| INK-49 | Named profiles for one OS user, shared by every client | ADR 0043; one writer, a lock, a socket and a dynamic loopback port per profile |
| INK-51 | Wails 3.2 with the built-in MCP server | ADR 0047: MCP automation is a development build. A native FluidUI shell was tried in a separate branch (INK-90) and discarded on 2026-12-26; the Wails shell keeps hosting the web panel |
| INK-54 | The desktop shell owns the UI and its web server; the hub serves only the API | Designed: ADR 0057, [`desktop-shell-and-hub`](../architecture/desktop-shell-and-hub.md); awaiting Clarify |
| INK-55 | What else moves from the hub to the shell; iPad and Android tablets as remote clients | Designed: ADR 0058; the verdict is that little more moves; follow-ups INK-59 to INK-63 are proposals, not opened |
| INK-64 | Share client code across the desktop and tablet shells; one design source; Wails on Linux, macOS and Windows | Done 2026-12-28 ([spec](../specs/INK-64-share-client-code-across-desktop-and-mobile.md), ADR 0062 accepted): `desktop/shell` core, platform layer, generated tokens, shared fixtures, KMP layering check; open: Windows and macOS runs, web UI loading `navigation.json`, retiring native drafts (INK-62) |
| INK-65 | Emulate the iPad and Android tablet apps on the dev host, within the limits of Linux | Designed: ADR 0063; a three-tier ladder (Android preview, WebKit iPad profile, native wrapper); four questions open, no code yet |
| INK-66 | Users, profiles with their own world and domain, and an offline local core for mobile and desktop | Designed: ADR 0064 and 0065; eight questions open; relates to INK-49 (its "profile" becomes "instance"), no code yet |
| INK-67 | Speech input and output built into the client, system engines first | Designed: ADR 0066; three questions open; Wails mobile has TTS but no STT, so bridges are ours; no code yet |
| INK-68 | Client-server transport and whether virtual actors on Proto.Actor fit | Designed: ADR 0067; a WebSocket session channel with own activations for several devices per profile, no cluster now, revisit triggers; Kotlin library dead since 2020; three questions open, no code yet |
| INK-69 | Guaranteed delivery of domain events to devices, and one hub process for many profiles | Designed: ADR 0069 and 0070; a durable cursor in the profile activation replaces the at-most-once bridge, a feed with an allow-list per token kind, `HostRuntime` and per-profile `ProfileRuntime` through the registry, automatic and CLI migration; takes over INK-66 steps 3 to 5; open questions Q5 to Q13; no code yet |
| INK-40 | AgentInk desktop (Tauri 2) and containerized hub for k3d, K3s and Kubernetes | A requirements draft: DuckDB stays embedded in `agentinkd`, one live writer per data directory |
| Windows | A working desktop release | The hub lacks Windows IPC; today only a build target |

## 5. AI layer

| Spec | Goal | Notes |
|---|---|---|
| INK-42 | AI settings: rules, custom routers, gateway bindings | Designed (ADR 0028, [`ai-rules-routers-and-gateways`](../architecture/ai-rules-routers-and-gateways.md)); nothing built. Files: `gateways.json`, `routers.json`, `rules/*.md` |
| INK-9 | Decision memory, distillation, batch-trained preference model | Builds on the decision graph (ADR 0019) |
| INK-5 | Handwriting worker and the reader loop | Worker as a local service (ADR 0007); the OCR path stays data-only |
| `APIRuntime` | Run missions through model APIs with `RunBudget` and guardrails | Seam exists in `agents/domain`; see [`agent-runtime-and-durable-workflows`](../architecture/agent-runtime-and-durable-workflows.md) |

## 6. Spec flow and developer tooling

| Spec | Goal |
|---|---|
| INK-2 | Evidence-backed spec flow (workflow controller, `specguard`) |
| INK-28 | Verify skill, lint hook and document checks |
| INK-29 | Spec flow writes the spec to the main folder from a worktree |
| INK-15 | Pi agent chat shows thinking, no duplicates (blocked) |
| INK-53 | Modular hub: modules own their transport, split `agents/domain` and `daemon`, versioned events, outbox and process managers | Built on `develop`, phases 0 to 7: golden route, SSE and DTO tables; modules for 11 contexts; `agents/domain` split into sub-packages; `internal/hostd` renamed `internal/daemon` and split; `schema_version` and v1 contracts; an outbox behind answer delivery (ADR 0054). Open: ADRs 0052 to 0054 await acceptance; the review send-back and the large `knowledge`, `steward` and `dispatchmission` packages stay as follow-ups; see [`modular-hub`](../architecture/modular-hub.md) |

## 7. Known gaps, not yet specified

- Windows hub IPC and a signed installer; a signed macOS `.app`.
- A native, non-web desktop UI: the first FluidUI attempt did not reach parity with the panel (layout,
  scaling, interaction). A retry needs a fresh spec and should take one view at a time, checked on screen
  against real data.
- Owner proposals of 2026-12 not yet specified: a rootless installer that adds missing packages, a desktop
  monitor for CPU, GPU, disk and container tools (Docker, Podman, k3d), LLM usage and cost per provider,
  an uninstall that cleans everything, and an install guide written for an AI agent.
- Diff colouring in the panel review for non-web shells; Steward chat attachments in non-web shells.
- Flaky eventlog ULID test; `just e2e` and the full gate on every worktree.

## 8. How an item moves

1. Open a spec (`/spec-new`) with the owner's brief; questions go under `## Clarify`.
2. The architect writes the plan and the ADRs before any code; docs in English.
3. The developer builds one slice at a time with TDD; `just gate` before every commit.
4. QA runs the change where the product runs; `just e2e` closes each phase.
5. Close: the spec moves to `docs/specs/archive/`, undone work moves to an open spec.
