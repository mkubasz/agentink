# Architecture Decision Records

One ADR per decision that is expensive to reverse, and one per new dependency.
Files are `NNNN-<slug>.md`, written in English, and never rewritten once
*accepted*: a later ADR supersedes an earlier one and both say so.

| # | Title | Status |
|---|---|---|
| [0001](0001-bounded-contexts-events-and-vertical-slices.md) | Bounded contexts, an event-driven core and vertical slices | accepted |
| [0002](0002-monorepo-layout.md) | Monorepo layout | accepted |
| [0003](0003-clean-room-rebuild-and-provenance.md) | Clean-room rebuild and provenance rules | accepted |
| [0004](0004-go-module-path.md) | Go module path | accepted |
| [0005](0005-event-log-format-and-identifiers.md) | Event log format and identifiers | accepted |
| [0006](0006-page-rendering-with-typst.md) | Page rendering with Typst, answer zones from the template | accepted |
| [0007](0007-worker-as-a-local-service.md) | The Python worker is a local service that `agentinkd` supervises | accepted |
| [0008](0008-contracts-validated-not-generated.md) | Contracts: JSON Schema as the source of truth, validated on both sides | accepted |
| [0009](0009-just-as-the-task-runner.md) | `just` is the task runner | accepted |
| [0010](0010-evidence-backed-workflow-controller.md) | A Go controller for evidence-backed development workflow | superseded by 0074 |
| [0011](0011-standalone-hub-with-unbrainrot-integration-boundaries.md) | AgentInk stays a standalone hub and integrates with Unbrainrot by contract | accepted |
| [0012](0012-browser-hub-domain-duckdb-index-and-direct-answers.md) | Browser-first hub domain, disposable DuckDB index, and direct answers | accepted |
| [0013](0013-generalized-workflows-agent-runtime-and-batched-rounds.md) | Generalized workflows, runtime-neutral agent dispatch, and batched Clarify rounds | proposed |
| [0014](0014-scout-research-expeditions-equipment-vault-and-pixijs-map.md) | Scout research expeditions, 0600 equipment vault, and vendored PixiJS v8 map | proposed |
| [0015](0015-scout-openshell-marimo-python314-sandbox.md) | Scout OpenShell research sandbox with Python 3.14, uv_build, and interactive Marimo | proposed |
| [0016](0016-mission-activity-hooks-and-per-mission-history.md) | Mission activity from agent hooks, kept per mission beside the event log | accepted |
| [0017](0017-codemirror6-json-viewer-rich-markdown-and-attachments.md) | Vendored CodeMirror 6 review tool, lazy JSON viewer, rich Markdown, and local attachments | proposed |
| [0018](0018-steward-estate-agent-and-agnostic-ai-providers.md) | Zarządca Włości (Estate Steward), provider-agnostic AI Providers, and shadcn-inspired UI primitives | proposed |
| [0019](0019-knowledge-base-duckpgq-decision-graph-and-session-resume.md) | Knowledge Base bounded context (`internal/knowledge/`), DuckPGQ decision graph, and Session Resume | accepted |
| [0020](0020-orders-bounded-context-and-writable-base-plans.md) | Orders bounded context (`internal/orders/`) and writable Base Plans (`docs/plans/*.md`) | accepted; amended by 0075 |
| [0021](0021-module-map-lives-in-the-hub.md) | The module map lives in the hub and only the panel writes it | accepted |
| [0022](0022-host-daemon-dials-the-hub-over-grpc.md) | A daemon on a rented machine dials the hub over gRPC, and the hub keeps the one copy | proposed |
| [0023](0023-long-lived-steward-sessions-and-mission-delivery-visibility.md) | Long-lived Estate Steward CLI sessions, active/finished mission telemetry, and `DeliveryFailed` visibility with async retry-wake | accepted |
| [0024](0024-wails-linux.md) | Optional Wails Linux window | proposed |
| [0025](0025-gpui-kit.md) | Optional GPUI Kit desktop window | proposed |
| [0026](0026-settings-view-anchor-rail.md) | Settings as a routable view with an anchor rail | proposed |
| [0027](0027-kubernetes-deployment.md) | Kubernetes deployment (k3d, k3s, k8s) behind Traefik, with a trusted-proxy mode in agentinkd | proposed |
| [0028](0028-ai-rules-routers-and-gateway-bindings.md) | AI rules, custom routers and gateway bindings | proposed |
| [0029](0029-world-packs-and-core-capabilities.md) | World packs and core capabilities | proposed |
| [0030](0030-campaigns-as-a-world-owned-module.md) | Campaigns as a world-owned module on top of Scout expeditions | proposed |
| [0031](0031-encoder-inference-server-and-openshell-exposure.md) | Encoder inference server, OpenShell sandbox and in-cluster exposure | proposed |
| [0032](0032-cities-are-projects-anchored-to-a-map-place.md) | Cities are projects anchored to a map place | proposed |
| [0033](0033-one-mission-per-folder-and-worktrees-by-choice.md) | One mission per folder, and a worktree when the owner asks for one | accepted |
| [0034](0034-mission-changes-by-evidence-and-reviews-in-the-hub.md) | A mission's changes are named by evidence, and its review is kept in the hub | accepted |
| [0035](0035-universal-sandbox-manager-and-driver-contract.md) | Universal sandbox manager, engines, drivers and the `internal/sandboxes` namespace | proposed |
| [0036](0036-sandbox-catalog-templates-and-the-scout-example.md) | Sandbox catalog: classes, templates, policies, targets, and Scout Lab as an example template | proposed |
| [0037](0037-sandbox-state-store-sqlite-and-etcd.md) | Sandbox control-plane state: a `StateStore` port with SQLite (default) and etcd adapters | proposed |
| [0040](0040-local-go-quality-tools.md) | Repository-local Go quality tools | proposed |
| [0041](0041-tauri-sidecar.md) | Tauri 2 shell and bundled Go hub | proposed |
| [0042](0042-linux-installers.md) | Linux packages and service ownership | proposed |
| [0043](0043-named-profiles-per-os-user.md) | Named profiles per OS user | proposed |
| [0044](0044-rename-ink-and-inkd-binaries.md) | Rename the `ink` and `inkd` binaries to `agentink-cli` and `agentinkd` | proposed |
| [0045](0045-agentinkd-and-named-ui-binaries.md) | Name the hub `agentinkd` and the UI editions `agentink-tauri`, `agentink-wails`, `agentink-gpui`, `agentink-web` | proposed |
| [0046](0046-agentink-web-is-the-kubernetes-web-application.md) | `agentink-web` is the Kubernetes-only web application; the local web package goes | proposed |
| [0047](0047-wails-mcp-automation-is-a-development-build.md) | Wails MCP automation is a development build, loopback only, with a token | proposed |
| [0049](0049-fluidui-native-window-and-comparison-with-gpui.md) | FluidUI native window in the Wails shell (opt-in), and how it compares with GPUI | proposed |
| [0050](0050-hub-backup-targets-and-restore.md) | Hub backup sets, three targets (local, SFTP, S3) and a restore applied before the index opens | proposed |
| [0051](0051-backup-settings-in-yaml-and-secret-references.md) | Backup settings live in a YAML file, mirrored in the database, and hold secret references only | proposed |
| [0052](0052-context-modules-and-transport-per-context.md) | Contexts are modules that own their transport; `internal/app` only composes them | accepted |
| [0053](0053-versioned-integration-events-outbox-and-process-managers.md) | Versioned integration events, an idempotent outbox and process managers | accepted |
| [0054](0054-outbox-event-shapes-and-recovery-rules.md) | Outbox event shapes and the recovery rule for an attempted effect | accepted |
| [0055](0055-wails-is-the-default-desktop-application.md) | Wails is the default desktop application (`agentink`); `.bin/` is grouped by program; GPUI and Tauri build on request only | accepted |
| [0056](0056-linux-release-packages-ship-the-wails-application.md) | Linux release packages ship the Wails application as `agentink` (GTK 4, WebKitGTK 6.0); macOS and Windows stay on Tauri | accepted |
| [0057](0057-desktop-shell-hosts-the-ui-and-proxies-the-hub-api.md) | The desktop shell hosts the UI and proxies the hub API | proposed |
| [0058](0058-hub-stays-the-single-writer-shells-are-clients-local-or-remote.md) | The hub stays the single writer; shells are local or remote clients | proposed |
| [0059](0059-kmp-android-ios-client-foundation.md) | Kotlin Multiplatform, Android and iOS client foundation under `mobile/` | accepted |
| [0060](0060-tablet-only-adaptive-navigation-shell.md) | Tablet-only (`>= 7"`) adaptive navigation shell for Android | accepted |
| [0061](0061-tablets-host-the-shared-web-ui-and-mobile-keeps-contracts-and-device-bridges.md) | Tablets host the shared web UI; `mobile/` keeps the client contract and device bridges | proposed |
| [0062](0062-one-client-core-per-technology-with-thin-platform-layers.md) | One client core per technology, thin platform layers, one design source | accepted |
| [0063](0063-a-three-tier-emulation-ladder-for-the-tablet-apps.md) | A three-tier emulation ladder for the tablet apps | proposed |
| [0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md) | Users and profiles are the tenancy boundary; a profile owns a world | proposed |
| [0065](0065-the-local-core-runs-in-the-app-and-a-profile-has-one-home.md) | The local core runs in the app; a profile has one home | superseded by 0071 |
| [0066](0066-speech-is-a-client-capability-behind-a-port-with-system-engines-first.md) | Speech is a client capability behind a port, with system engines first | proposed |
| [0067](0067-a-websocket-session-channel-between-client-and-hub-and-no-proto-actor-cluster-now.md) | A WebSocket session channel between client and hub; no Proto.Actor cluster now | proposed |
| [0068](0068-remote-listener-bearer-client-tokens-and-a-tls-gate.md) | The remote listener: bearer client tokens, a TLS gate and a narrow route set | proposed |
| [0069](0069-guaranteed-delivery-by-a-durable-consumer-cursor-in-the-profile-activation.md) | Guaranteed delivery by a durable consumer cursor in the profile activation | proposed |
| [0070](0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md) | One hub process with a HostRuntime and per-profile ProfileRuntimes, and the migration policy | proposed |
| [0071](0071-clients-are-thin-and-keep-no-duckdb-only-a-minimal-sqlite-store.md) | Clients are thin and keep no DuckDB, only a minimal SQLite store | proposed |
| [0072](0072-a-profile-is-composed-by-its-own-app-shell-and-served-by-a-mux-per-runtime.md) | A profile is composed by its own App shell and served by a mux per runtime | proposed |
| [0073](0073-sse-for-one-way-streams-and-websocket-only-for-the-device-command-channel.md) | SSE for one-way streams, WebSocket only for the device command channel | proposed |
| [0074](0074-checks-run-in-the-checkout-results-live-in-the-hub.md) | Checks run in the checkout, their results live in the hub, and two moves ask for them | accepted |
| [0075](0075-improvement-runs-with-a-writer-and-a-judge.md) | Orders improves specs and prompts with a writer, a separate judge and the owner's decisions | accepted |
| [0076](0076-align-evidence-and-improvement-to-multi-profile-hub.md) | Align INK-2 evidence, improvement runs, and remote/desktop boundaries to the multi-profile hub | accepted |
| [0077](0077-dependency-aware-mission-queue-pre-clarify-and-declarative-spec-flow.md) | Dependency-aware mission queue, read-only pre-clarification, and declarative `.agentink/` spec-flow | accepted |
| [0078](0078-the-desktop-application-attaches-to-the-running-hub.md) | The desktop application attaches to the running hub, and starts a private one only when there is none | proposed |
| [0079](0079-tablet-browser-gateway-with-pluggable-tunnel-providers.md) | A browser gateway for tablets, published by tunnels the user defines | proposed |

## Template

```markdown
# NNNN — <title>

- **Status:** proposed | accepted | superseded by NNNN
- **Date:** YYYY-MM-DD
- **Spec:** docs/specs/<ID>-<slug>.md · **Decision point:** D<n>

## Context
<what is true that forces a choice; cite files as path:line>

## Decision
<what we do, in the present tense>

## Alternatives
<each option that lost, and why>

## Consequences
<what gets easier, what gets harder, what must be verified>
```

Status moves from *proposed* to *accepted* at the spec's close, after the gate
is green (see `docs/specs/README.md`).
