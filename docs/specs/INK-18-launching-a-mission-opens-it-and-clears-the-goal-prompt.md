---
id: INK-18
title: Launching a mission opens it and clears the goal prompt
step: done
status: doing
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-18-launching-a-mission-opens-it-and-clears-the-goal-prompt
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-18, step/done, branch/main, status/doing]
---
<!-- spec-card -->

# INK-18 — Launching a mission opens it and clears the goal prompt

## Summary
Po "Launch in Rex" panel przenosi właściciela do uruchomionej misji, a pole "Mission goal / prompt" jest puste przy następnym otwarciu okna. Dziś działa to tylko, gdy okno otwarto z widoku Missions.

## Plan
**Delivers:** none · **Built by:** one implementer · **Extra file:** none · **ADR:** none
**Mechanism:** none

- [x] 1. fix: after "Launch in Rex" from any view the dialog closes, the goal prompt is empty and Missions opens on the new mission, also when a project or profile filter would hide it — proved by `node --test --test-name-pattern "launch" internal/web/tests/mission-launch.test.mjs`
- [x] 2. Go lint back to 0 issues without changing behaviour (owner, Q1 B); a spec outside the repository is no longer read into Knowledge — proved by `golangci-lint run --max-same-issues 0 ./...` and `TestExtractSpecContext_IgnoresSpecOutsideTheRepository`
- [x] 3. the three Go tests that failed at random are stable — proved by `just gate`, twice in a row

**Verification:** `just gate` rc 0 twice, `just race` rc 0, `just web-test` 71/71, 2026-12-19, tree `54f38132`

| Behaviour | Where | Command | Result |
|---|---|---|---|
| Launch from Village: Missions opens on the new mission, the next dialog has an empty prompt; a failed launch keeps the dialog and the prompt | local: real `inkd` + fake Rex, real browser | `agent-browser` run against a temporary `inkd` | ✅ 2026-12-19 15:41: from Village, filter on another project: `#missions`, "Row one" selected, dialog closed, next dialog's prompt `""`; failed launch: dialog open, prompt "Row failing" kept |

## Log
- 2026-12-19 14:55 — spec opened on `main`
- 2026-12-19 14:55 — level light — spec: one panel dialog, cause known, no tripwire
- 2026-12-19 14:56 — fix: entered at the developer
- 2026-12-19 15:11 — 2 questions waiting on the user
- 2026-12-19 15:20 — answered: Go cleanup first, then one more review
- 2026-12-19 15:42 — developer done: gate green, committed a020fb3
- 2026-12-19 15:42 — qa done: gate green
