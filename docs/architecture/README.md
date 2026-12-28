# Architecture notes

One note per subsystem. The overview is in [`../summary/technical.md`](../summary/technical.md).

| Note | Subject | Status |
|---|---|---|
| [`inventory`](inventory.md) | Verdicts and concept map from the clean-room rebuild (ADR 0003) | record |
| [`security`](security.md) | Threat model and the test behind each control | shipped |
| [`agent-runtime-and-durable-workflows`](agent-runtime-and-durable-workflows.md) | Decider, `Runtime` seam, observed runtime, outbox direction | shipped, `APIRuntime` planned |
| [`mission-folders-changes-and-review`](mission-folders-changes-and-review.md) | Folders, worktrees, change evidence, review | shipped |
| [`spec-flow-practices`](spec-flow-practices.md) | How the spec flow is run here | shipped |
| [`worlds`](worlds.md), [`campaigns`](campaigns.md), [`empire-map`](empire-map.md), [`worlds-rome-art-brief`](worlds-rome-art-brief.md) | World packs, campaigns, the empire map | in progress |
| [`sandboxes`](sandboxes.md), [`sandboxes-implementation`](sandboxes-implementation.md) | INK-50 sandbox manager | phases 0 to 3 built |
| [`encoder-inference`](encoder-inference.md) | CPU encoder service | service exists |
| [`ai-rules-routers-and-gateways`](ai-rules-routers-and-gateways.md) | INK-42 | designed |
| [`backup`](backup.md) | INK-52 | designed |
| [`modular-hub`](modular-hub.md) | INK-53: modules, transport per context, event contracts, outbox | designed |
| [`event-versioning`](event-versioning.md) | INK-53 phase 5: `schema_version`, upcasters, frozen published events | built |
| [`profiles`](profiles.md) | INK-49 | designed |
| [`installers`](installers.md), [`desktop-requirements`](desktop-requirements.md) | Packaging, libraries, data paths | shipped |
| [`desktop-shell-and-hub`](desktop-shell-and-hub.md) | The shell hosts the UI and proxies the API; the hub is the single writer; local and remote modes, tablets | proposed (INK-54, INK-55) |
| [`client-code-sharing`](client-code-sharing.md) | Where client logic lives: one core per technology, platform layers, one design source | proposed (INK-64) |
| [`users-profiles-and-local-core`](users-profiles-and-local-core.md) | Instance, users, profiles with a world and the whole domain; the offline local core and a profile's single home; host and profile runtimes, migration | proposed (INK-66, INK-69) |
| [`speech-in-the-client`](speech-in-the-client.md) | A `Speech` port in the client core, system engines first, an own model later; dictation is data | proposed (INK-67) |
| [`client-server-transport`](client-server-transport.md) | WebSocket session channel, REST stays HTTP; own activations for several devices per profile; Proto.Actor cluster revisit triggers; the delivery chain of domain events with a durable cursor | proposed (INK-68, INK-69) |
| [`remote-access`](remote-access.md) | Client device tokens, the authenticated remote listener, the TLS gate, revocation hook | proposed (INK-55) |
| [`tablet-emulation`](tablet-emulation.md) | The three-tier ladder for checking tablet apps on the dev host, and what each tier proves | proposed (INK-65) |
| [`mobile-kmp-foundation`](mobile-kmp-foundation.md) | The `mobile/` workspace: KMP core, Android tablet shell, iPad skeleton | foundation shipped, UI is a draft |
| [`diagrams/`](diagrams/README.md) | Every diagram, Mermaid and Excalidraw | |
