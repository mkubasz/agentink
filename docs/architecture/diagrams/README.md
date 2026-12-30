# Diagrams

Every diagram has a Mermaid source (`.mmd`, renders in GitLab and GitHub) and an Excalidraw drawing
(`.excalidraw`, open it at excalidraw.com). A PNG exists only for drawings exported by hand. `-` means
that form does not exist yet.

[`../../summary/Agentink-Diagrams.excalidraw`](../../summary/Agentink-Diagrams.excalidraw) merges every drawing below into one grid, each under its file name; run `just diagrams-merge` after adding or changing a drawing (it is a generated copy, not a source).

Keep the two forms in sync. The `.mmd` files for the sandbox and backup diagrams are copies of the blocks
inside their architecture notes ([`sandboxes-implementation`](../sandboxes-implementation.md),
[`backup`](../backup.md), [`mission-folders-changes-and-review`](../mission-folders-changes-and-review.md));
edit the note and the file together. The Excalidraw twins of the flowcharts are simplified layered layouts:
open them and move boxes freely.

| Diagram | Mermaid | Excalidraw | PNG |
|---|---|---|---|
| **All diagrams in one canvas** (generated; do not edit by hand) | - | [excalidraw](../../summary/Agentink-Diagrams.excalidraw) | - |
| Schema of a clean database | [mmd](backup-clean-schema.mmd) | [excalidraw](backup-clean-schema.excalidraw) | - |
| Backup components: instance set with a part per profile, age sealing (INK-52) | [mmd](backup-components.mmd) | [excalidraw](backup-components.excalidraw) | - |
| A restore, staged and applied before the index opens (sequence, INK-52) | [mmd](backup-restore.mmd) | [excalidraw](backup-restore.excalidraw) | - |
| A backup run, sealed set (sequence, INK-52) | [mmd](backup-run.mmd) | [excalidraw](backup-run.excalidraw) | - |
| Bounded contexts and the import rule | [mmd](bounded-contexts.mmd) | [excalidraw](bounded-contexts.excalidraw) | - |
| Personal desktop versus Kubernetes | [mmd](deployment-modes.mmd) | [excalidraw](deployment-modes.excalidraw) | - |
| Command, decide, append, project | [mmd](event-sourcing.mmd) | [excalidraw](event-sourcing.excalidraw) | - |
| Hub communication (original Polish drawing, with PNG) | [mmd](hub-communication-en.mmd) (English twin) | [excalidraw](hub-communication.excalidraw) · [English twin](hub-communication-en.excalidraw) | [png](hub-communication.png) |
| Shell internals and hub sockets (INK-54) | [mmd](shell-internals-and-hub-sockets.mmd) | [excalidraw](shell-internals-and-hub-sockets.excalidraw) | - |
| Tablet shell with a device token (INK-55) | [mmd](tablet-shell-device-token.mmd) | [excalidraw](tablet-shell-device-token.excalidraw) | - |
| mobile/ module and dependency graph (ADR 0059) | [mmd](mobile-module-graph.mmd) | [excalidraw](mobile-module-graph.excalidraw) | - |
| Instance, users, profiles and worlds (INK-66) | [mmd](users-profiles-worlds.mmd) | [excalidraw](users-profiles-worlds.excalidraw) | - |
| Thin clients and the hub, no local core (ADR 0071; file name kept, was "hub or local core") | [mmd](profile-home-hub-or-local-core.mmd) | [excalidraw](profile-home-hub-or-local-core.excalidraw) | - |
| Client-server transport options (INK-68) | [mmd](client-server-transport-options.mmd) | [excalidraw](client-server-transport-options.excalidraw) | - |
| Virtual actors mapped onto AgentInk (INK-68) | [mmd](virtual-actors-mapped-onto-agentink.mmd) | [excalidraw](virtual-actors-mapped-onto-agentink.excalidraw) | - |
| One profile on several devices (INK-68) | [mmd](profile-activation-with-several-devices.mmd) | [excalidraw](profile-activation-with-several-devices.excalidraw) | - |
| Delivery chain of domain events and crash points (INK-69) | [mmd](domain-event-delivery-chain.mmd) | [excalidraw](domain-event-delivery-chain.excalidraw) | - |
| HostRuntime and per-profile ProfileRuntimes, scope classes, session hub and feed (INK-69 H2 to H7) | [mmd](hostruntime-and-profileruntimes.mmd) | [excalidraw](hostruntime-and-profileruntimes.excalidraw) | - |
| Client code layers (INK-64) | [mmd](client-code-layers.mmd) | [excalidraw](client-code-layers.excalidraw) | - |
| One hub readiness contract (INK-64) | [mmd](hub-readiness-contract.mmd) | [excalidraw](hub-readiness-contract.excalidraw) | - |
| Wails platform layers (INK-64) | [mmd](wails-platform-layers.mmd) | [excalidraw](wails-platform-layers.excalidraw) | - |
| Desktop shell and hub, local mode (INK-54) | [mmd](desktop-shell-local-mode.mmd) | [excalidraw](desktop-shell-local-mode.excalidraw) | - |
| Tablet and remote mode (INK-55) | [mmd](tablet-remote-mode.mmd) | [excalidraw](tablet-remote-mode.excalidraw) | - |
| Android tablet development cycle (INK-56) | [mmd](android-tablet-cycle.mmd) | [excalidraw](android-tablet-cycle.excalidraw) | - |
| Mission folders, changes and review | [mmd](mission-folders-and-review.mmd) | [excalidraw](mission-folders-and-review.excalidraw) | - |
| Dependency-aware mission queue and pre-clarification (INK-73 / ADR 0077) | [mmd](mission-queue-and-preclarify.mmd) | [excalidraw](mission-queue-and-preclarify.excalidraw) | - |
| Mission statuses | [mmd](mission-lifecycle.mmd) | [excalidraw](mission-lifecycle.excalidraw) | - |
| The question and answer loop (sequence) | [mmd](question-answer-loop.mmd) | [excalidraw](question-answer-loop.excalidraw) | - |
| Open specs by theme | [mmd](roadmap-overview.mmd) | [excalidraw](roadmap-overview.excalidraw) | - |
| INK-50 phases still to build | [mmd](sandbox-roadmap.mmd) | [excalidraw](sandbox-roadmap.excalidraw) | - |
| Sandbox control plane | [mmd](sandboxes-control-plane.mmd) | [excalidraw](sandboxes-control-plane.excalidraw) | [png](sandboxes-control-plane.png) |
| Create a sandbox (sequence) | [mmd](sandboxes-create.mmd) | [excalidraw](sandboxes-create.excalidraw) | [png](sandboxes-create.png) |
| Sandbox lifecycle states | [mmd](sandboxes-lifecycle.mmd) | [excalidraw](sandboxes-lifecycle.excalidraw) | [png](sandboxes-lifecycle.png) |
| Restart adoption and crash window (sequence) | [mmd](sandboxes-restart-and-crash.mmd) | [excalidraw](sandboxes-restart-and-crash.excalidraw) | [png](sandboxes-restart-and-crash.png) |
| The spec flow columns | [mmd](spec-flow-board.mmd) | [excalidraw](spec-flow-board.excalidraw) | - |
| System context: clients, hub, data, agents, hosts, sandboxes | [mmd](system-context.mmd) | [excalidraw](system-context.excalidraw) | - |
| Target shape: modules composed by a thin root (INK-53) | [mmd](modular-hub-target.mmd) | [excalidraw](modular-hub-target.excalidraw) | - |
| Outbox and idempotent executor (sequence, INK-53) | [mmd](outbox-and-idempotent-executor.mmd) | [excalidraw](outbox-and-idempotent-executor.excalidraw) | - |
| Process manager: answer to delivery (INK-53) | [mmd](answer-delivery-process.mmd) | [excalidraw](answer-delivery-process.excalidraw) | - |
