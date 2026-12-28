# AgentInk repository guidance

Follow the project conventions in `CLAUDE.md`, including the architecture,
provenance, and test-isolation rules. Use the existing `justfile` and
`.golangci.yml` rather than adding competing lint or format configuration.

Before any non-trivial change, follow `.agents/skills/design-docs-english/SKILL.md`:
create or update the spec, plan, ADR and architecture note first, always in
English, even when the owner writes Polish.

For Go changes, use `.agents/skills/go-quality/SKILL.md`. Apply formatting only
to changed Go files and run the affected tests first. Run `just gate` before a
review or commit, and `just race` when changing concurrency or lifecycle code.
Report pre-existing failures separately; do not widen lint exclusions to hide
them.

For Go source security analysis, use `just go-sast`. Review findings in
context before treating them as vulnerabilities, and keep SARIF reports local.

For Go benchmarking, profiling, and debugging, use
`.agents/skills/go-performance/SKILL.md`. Compare equivalent workloads and
report what was measured. Do not use live missions, production data, or paid
model calls for local diagnostics. Never commit debug artifacts or tokens.

For GStreamer setup on Linux development hosts — installing or configuring
`gst-plugin-scanner` (`GST_PLUGIN_SCANNER`/`GST_REGISTRY`, plugin paths) or
resolving the WebKitGTK/Wails startup `msdk` `_dma_fmt_to_dma_drm_fmts`
CRITICAL — use `.agents/skills/gst-plugin-scanner/SKILL.md`. The local package
rebuild and verification runbook is
`docs/development/gstreamer-msdk-caps-typo/README.md`.

Push only to the `origin` remote, never to `public` or `upstream`. Never create, change or delete a branch on any other remote, and never add or change a remote; `.claude/settings.json` denies these commands (see `CLAUDE.md`, "Git remotes").

Translating documents: `haiku` subagents are allowed for repository documentation when the owner asks for a translation (see `CLAUDE.md`, "Translating documents", and `docs/summary/kompendium/README.md`).

Diagrams: after adding, changing or removing a drawing in `docs/architecture/diagrams/`, run `just diagrams-merge`
and commit the regenerated `docs/summary/Agentink-Diagrams.excalidraw` (see `CLAUDE.md`).
