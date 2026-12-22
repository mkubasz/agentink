---
id: INK-42
title: AI settings with rules, custom routers and OpenShell sandbox gateway bindings
step: architect
status: todo
mode: session
level: medium
branch: feature/ui-settings
repo: agentink
vault: Tickets/INK-42-ai-settings-rules-routers-and-sandbox-gateways
created: 2026-12-20
updated: 2026-12-22
tags: [spec/INK-42, step/architect, branch/feature-ui-settings, status/todo, area/web, area/steward]
---
<!-- spec-card -->

# INK-42 — AI settings with rules, custom routers and OpenShell sandbox gateway bindings

## Summary
Extend the Settings view (INK-41) with a full **AI** group modelled on the agent
settings of Warp: reusable **rules** (the priority), **custom routers** that choose
a provider and model per kind of task, a Warp-style **permission profile**, and
**gateways** that any OpenShell sandbox can be bound to. Reconnaissance:
[`ui-settings-ai-warp-rekonesans.md`](../research/ui-settings-ai-warp-rekonesans.md).
Decision: [ADR 0028](../adr/0028-ai-rules-routers-and-gateway-bindings.md).
Architecture: [`ai-rules-routers-and-gateways.md`](../architecture/ai-rules-routers-and-gateways.md).

## Why
Today the AI configuration is one `system_prompt`, one `active_provider` and a
two-value `permission_mode`. The owner cannot keep standing instructions per
project, cannot send cheap tasks to a cheap model and hard ones to a strong one,
cannot fall back when a provider fails, and cannot say through which gateway a
sandboxed agent may reach a model. Done means: rules the owner can write, scope
and switch; routes that decide the provider per task with a fallback chain; and a
sandbox that can be connected to any gateway from Settings.

## What
**In (vertical slices, in this order):**
1. **Rules** — a Rules section: list, add, edit, delete, enable/disable, reorder;
   scope `global` or `project`; applies to Steward, missions or both; a preview of
   the assembled prompt; read-only import of a project's `AGENTS.md`/`CLAUDE.md`.
2. **Routers** — a Routers section: named routers, ordered routes
   (task kind → provider + model → fallback chain), a default, a dry-run "which
   route would this take" check, one active router.
3. **Gateways** — a Gateways section: any OpenAI-compatible endpoint (base URL,
   token kept in a 0600 file), a connection test, and use as a provider base.
4. **Sandbox binding** — bind an OpenShell sandbox's `inference.local` to a chosen
   gateway and model; show the effective binding next to the Scout sandbox.
5. **Permission profile** — per-permission autonomy (apply diffs, read files,
   execute commands, ask questions: ask / allow / never), command allowlist and
   denylist as regular expressions (denylist wins), MCP allow/deny.

**Out:** cloud sync of rules, rule sharing between machines, cost accounting,
automatic model benchmarking, any prerelease OpenShell, changes to the INK-41
layout beyond new sections, Warp's proprietary features.

**Constraints (researcher):** panel rules from INK-41 (no bundler, strict CSP, no
HTML-string sinks); secrets masked in API responses; recognised handwriting never
becomes a rule or route; `bus.React` for live side-effects; OpenShell installed
locally is 0.1.4 while the public docs describe 0.1.9 and `dev`, so every
OpenShell call must be proven against the installed CLI first (task 0).
Warp's Rules page could not be read (404); rule fields are our own design.

## Clarify
One round, recommended answer first. Not answered yet; do not start tasks 1–5
until the owner answers or says "go with the recommendations".

1. **Where do rules live?**
   a. (Recommended) AgentInk-owned Markdown files under `<data>/rules/`, plus a
      read-only import of a project's `AGENTS.md`/`CLAUDE.md`.
   b. Only AgentInk-owned files, no import.
   c. Write rules into the repository's `AGENTS.md`/`CLAUDE.md`.
2. **How smart is a router?**
   a. (Recommended) Explicit routes by task kind with an ordered fallback chain.
   b. Add heuristics (prompt size, estimated cost) now.
3. **What is a gateway?**
   a. (Recommended) One generic OpenAI-compatible gateway entity, reused by
      providers and by sandbox bindings (LiteLLM, OpenRouter, Cloudflare AI
      Gateway, OpenShell's own).
   b. OpenShell gateways only.
4. **Permission profile now or later?**
   a. (Recommended) Slice 5, after rules, routers and gateways.
   b. First, before everything else.
5. **Rule precedence when scopes conflict?**
   a. (Recommended) Project rules come after global rules in the prompt, so they
      win by position; no merging.
   b. Project rules replace global rules of the same title.

## Plan
- [ ] **0. Spike (proof before design is final):** on the installed OpenShell,
  record the output of `openshell inference --help`, `openshell inference get` and
  `openshell provider --help` in `.data/qa/INK-42/openshell-0.1.4.txt`; decide the
  binding command from that, not from the docs. Proof: the file exists and the
  ADR names the exact commands.
- [ ] **1. Rules domain + store:** pure `Resolve(scope, appliesTo)` and prompt
  assembly; `<data>/rules/*.md` store; `GET/PUT/DELETE /v1/rules`; tests first.
  Proof: table tests for order, scope, disabled, applies-to; golden prompt.
- [ ] **2. Rules UI:** Settings → AI → Rules (list, editor, reorder, preview) with
  autosave status line; en/pl strings. Proof: web unit tests + live headless check.
- [ ] **3. Router domain:** pure `Select(request)` with fallback chain; wire the
  Steward loop and mission dispatch to it behind a default router equal to today's
  `active_provider`. Proof: table tests, fallback on provider error and timeout.
- [ ] **4. Routers UI + dry-run.** Proof: live check that a route change changes the
  provider used by a fake provider.
- [ ] **5. Gateways:** entity, 0600 store, masked API, connection test, provider
  base. Proof: tests with a fake OpenAI-compatible server; no secret in any response.
- [ ] **6. Sandbox binding:** apply and read the binding through the sandbox runner
  seam; UI row on the Scout sandbox. Proof: runner test with a fake `openshell`;
  one live check on the installed CLI that the owner approves first.
- [ ] **7. Permission profile.**
- [ ] **8. Docs:** update `DESIGN.md`, the architecture note and ADR status.

**Gate rows:** G1 `just gate`; G2 `node --test internal/web/tests/*.test.mjs`;
G3 live Settings check at 1440 and 600 px, light and dark; G4 secrets never appear in
any response or log; G5 handwriting text cannot create a rule (test); G6 stopped hub
shows an error on the status line instead of silently losing the edit.

## Log
- 2026-12-20 — opened from the owner's request: AI part of Settings after Warp's
  agent settings, rules are the priority, plus custom routers and binding an
  OpenShell sandbox to any gateway.
- 2026-12-22 — renumbered from INK-18 to INK-42, because `main` uses INK-18 for another spec; earlier commits still say INK-18.
