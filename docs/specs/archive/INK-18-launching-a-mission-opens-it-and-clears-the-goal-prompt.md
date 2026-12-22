---
id: INK-18
title: Launching a mission opens it and clears the goal prompt
step: done
status: done
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-18-launching-a-mission-opens-it-and-clears-the-goal-prompt
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-18, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-18 — Launching a mission opens it and clears the goal prompt

## Summary
Po "Launch in Rex" okno się zamyka, prompt i załączniki są puste, a panel otwiera Missions z nową misją, z każdego widoku i także wtedy, gdy filtr by ją ukrył.
Wcześniej działało to tylko, gdy okno otwarto z widoku Missions. Nieudany start zostawia okno i prompt.
Przy okazji lint Go wrócił do zera, trzy losowo padające testy są stabilne, a Knowledge nie czyta speca spoza repozytorium.

## Shipped
- `4f17e8e` refactor: bring golangci-lint back to zero issues
- `bfd9159` test: stop three Go tests from failing at random
- `eee25c3` fix(knowledge): never read a spec outside its repository
- `a020fb3` fix(ui): open the launched mission and empty the goal prompt
- Live after `agentink-service` is rebuilt and restarted; the panel is embedded in the binary.
- CI: not run, `main` not pushed. Local, tree `54f38132`: `just gate` rc 0 twice, `just race` rc 0, `just web-test` 71/71.

| Behaviour | Where | Command | Result |
|---|---|---|---|
| Launch from Village: Missions opens on the new mission, the next dialog has an empty prompt; a failed launch keeps the dialog and the prompt | local: real `agentink-service` + fake Rex, real browser | `agent-browser` run against a temporary `agentink-service` | ✅ 2026-12-19 15:41: from Village, filter on another project: `#missions`, "Row one" selected, dialog closed, next dialog's prompt `""`; failed launch: dialog open, prompt "Row failing" kept |

## Decisions
- D1 red lint and unstable Go tests before the commit → clean them up first, then commit (owner, 2026-12-19)
- D2 one more review after the fix → yes, level stays `light` (owner, 2026-12-19)

## Open
- Twelve faults found in the reviews, eleven older than this spec → INK-20

Working notes: `git show ffcfb0c:docs/specs/INK-18-launching-a-mission-opens-it-and-clears-the-goal-prompt.md` · vault `Tickets/INK-18-launching-a-mission-opens-it-and-clears-the-goal-prompt/`

## Log
- 2026-12-19 14:55 — spec opened on `main`
- 2026-12-19 14:55 — level light — spec: one panel dialog, cause known, no tripwire
- 2026-12-19 14:56 — fix: entered at the developer
- 2026-12-19 15:11 — 2 questions waiting on the user
- 2026-12-19 15:20 — answered: Go cleanup first, then one more review
- 2026-12-19 15:42 — developer done: gate green, committed a020fb3
- 2026-12-19 15:42 — qa done: gate green
- 2026-12-19 15:43 — closed
