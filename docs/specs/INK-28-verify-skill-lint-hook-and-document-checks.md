---
id: INK-28
title: Verify skill, lint hook and document checks
step: analyst
status: todo
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-28-verify-skill-lint-hook-and-document-checks
created: 2026-12-22
updated: 2026-12-22
tags: [spec/INK-28, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-28 — Verify skill, lint hook and document checks

## Summary
Three tools for working on AgentInk itself, split from
[INK-27](archive/INK-27-mission-isolation-change-review-and-verification.md) by the owner (INK-27 Q7 A,
2026-12-22): a skill that checks the panel in a real browser on a throwaway hub, a hook that lints Go
before an agent ends its turn, and checks of links and ids in `just gate`.

## Why
- `just smoke-rex-rehearsal` checks missions without a browser. Checking the panel is manual work for
  the qa actor each time.
- An agent learns about a lint error only at `just gate`, often in a later turn.
- Nothing checks links between documents or the uniqueness of spec ids. `main` and `develop` use
  `INK-14` and `INK-17` to `INK-24` for different specs.

## What
1. **`verify` skill.** Starts a throwaway `inkd` on a temporary data folder with a fake Rex
   (`e2e/testdata/fake-rex.sh` from INK-27, task 4), drives the panel with `agent-browser`, and stores
   screenshots and results per run. A short feature map says which flow proves which feature. It never
   touches the live data folder, port or Rex session.
2. **Lint before the agent stops.** A hook runs format and lint for changed `.go` files only, when a
   turn ends, and does nothing if no Go file changed.
3. **Document checks in the gate.** Relative links in Markdown must resolve; spec and ADR ids must be
   unique on the branch.

## Open for the architect
- Which CLIs get the lint hook (INK-27's drafted Q6): Claude Code alone, or also agy and pi. In
  agentink the owner launched agy 22 times, claude 19, pi 3.
- INK-27's RQ1: whether a project `Stop` hook runs beside the mission hooks and whether exit code 2
  reaches the agent. The probe is ready: `.data/qa/INK-27/probe-stop-hook.sh`, run by the owner.
- Facts already gathered: INK-27's researcher note, `verify`, lint and links (6 dead links, all under
  `.claude/skills/golang-*`).

## Plan

## Log
- 2026-12-22 14:10 — spec opened on `main`
- 2026-12-22 14:10 — level medium — architect of INK-27: three small tools, one open question on CLIs and one unproven hook; no tripwire seen
- 2026-12-23 — from INK-27: the drafts INK-25 and INK-26 and the marshal-factory research note, uncommitted at the close, link INK-27 at its old path; the archived INK-8 names the removed `TestHookAlwaysExitsZeroWithinOneSecond`
