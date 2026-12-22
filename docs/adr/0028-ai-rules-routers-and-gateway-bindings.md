# 0028 — AI rules, custom routers and gateway bindings

- **Status:** proposed
- **Date:** 2026-12-20
- **Spec:** [INK-42](../specs/INK-42-ai-settings-rules-routers-and-sandbox-gateways.md)
- **Builds on:** ADR 0018 (agnostic AI providers), ADR 0015 (OpenShell sandbox), ADR 0026 (Settings view)

## Context

AI configuration is one `system_prompt`, one `active_provider` and a two-value
`permission_mode`. The owner needs standing instructions per scope (rules), a way to
pick the provider per kind of task with a fallback (routers), and a way to say
through which gateway an OpenShell sandbox reaches a model. OpenShell routes
sandbox traffic through `inference.local` to one provider and model per gateway, and
its CLI differs between the installed 0.1.4, the documented 0.1.9 and `dev`.

## Decision

1. **Rules are first-class data**, not a field of the system prompt: Markdown files
   under `<data>/rules/` with frontmatter (`scope`, `applies_to`, `enabled`, `order`).
   Prompt assembly is a pure function; project rules follow global rules. A project's
   `AGENTS.md`/`CLAUDE.md` can be imported read-only. Handwriting never creates one.
2. **Routers** are named, ordered lists of routes (task kind → provider + model →
   fallback chain). The default router reproduces today's `active_provider`, so
   existing installs behave the same. Selection is pure; fallback runs on error or
   timeout only.
3. **Gateway** is one generic entity for any OpenAI-compatible endpoint, stored in a
   0600 file and masked in every response. Providers of kind `http` may reference a
   gateway; so may a sandbox binding.
4. **Sandbox binding** goes through the existing sandbox runner seam and the installed
   `openshell` CLI. The exact commands are fixed by the spike in INK-42 task 0, not
   copied from documentation. Backends on the host use `host.openshell.internal` or a
   LAN address, never `127.0.0.1`. Prerelease OpenShell versions are not used.
5. **Permission profile** (per-permission levels, command and MCP allow/deny lists
   with deny winning) is a separate, later slice.

## Alternatives

- **Keep one long `system_prompt`:** rejected, no scope, no switching, no preview.
- **Write rules into the repository's `AGENTS.md`/`CLAUDE.md`:** rejected as the
  default, because it would edit tracked files from the UI; import is read-only.
- **Heuristic routing (size, cost) first:** deferred; explicit routes are testable.
- **OpenShell-only gateways:** rejected; the same entity serves Steward providers.

## Consequences

- New stores (`rules/`, `routers.json`, `gateways.json`) and three API groups.
- The Steward loop and mission dispatch depend on the router seam; the default router
  keeps current behaviour.
- The binding depends on the installed OpenShell version; the spike result must be
  recorded before slice 6 starts, and the ADR is revised if the CLI differs.
