---
id: INK-13
title: Mission change review with CodeMirror diffs
step: qa
status: doing
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-13-mission-change-review-with-codemirror-diffs
created: 2026-12-18
updated: 2026-12-18
tags: [spec/INK-13, step/qa, branch/main, status/doing]
---
<!-- spec-card -->

# INK-13 — Mission change review with CodeMirror diffs

## Summary
Owner: an agent's mission reports "added new files and tests" — I want to see,
inside the task, which files it changed (worktree or workspace) and browse the
diffs read-only in CodeMirror. First a simple prototype of navigating the changes.

## Plan

**Delivers:** prototype, then the Zmiany tab · **Built by:** one implementer · **Extra file:** none · **ADR:** none · **Mechanism:** none

- [x] 1. prototype: standalone change navigator (file list + read-only CodeMirror
  diff, unified/split, next/prev hunk, keyboard) on a fixture built from a real
  `git diff` — proved by opening it in a browser
- [x] 1b. prototype: Dokumenty (rendered Markdown preview, changed blocks
  tinted, previous text folded in place, preview/diff toggle) and Linki (added
  in the changes + opened by the agent from inkd activity; repo docs preview,
  live iframe for localhost) — proved by opening it in a browser
- [x] 1c. prototype: entry points from the mission (`mission.html`): card
  button "Zmiany · N +a −d", a changes strip above the timeline, a "diff" link
  on every Write/Edit event (`index.html#<path>@<line>`), changed paths in the
  agent's summary as links; review lists this agent's files first and folds
  "Inne zmiany w tym czasie" — proved by opening it in a browser
- [x] 1d. prototype, owner's answers (round `INK-13-review-r1`, all A): the
  review ends in "Zakończ przegląd" (accept, or send back with line comments as
  an Inbox round via `ink`); the agent's summary leads the review, each claim
  marked checked/unchecked against files and Bash exit codes; a running
  mission reviews live, "Obejrzany" belongs to a file version and shows
  "zmienione od obejrzenia"
- [x] 2. backend: `GET /v1/missions/{id}/changes` — git status + numstat of the
  mission's cwd (project path fallback) vs HEAD, untracked included, `by_agent`
  from the mission's Write/Edit activity paths — proved by `go test
  ./internal/agents/domain/ -run '^TestParseGitStatus|^TestAgentTouchedPaths' -count=1`
  and `go test ./internal/app/ -run '^TestMissionChanges' -count=1`
- [x] 3. panel: "Aktywność | Zmiany · N" in the mission card — this agent's files
  first, "Inne zmiany w tym czasie" folded, read-only unified/split diff
  (`code-review.js` helpers), chunk/file keys, "Obejrzany" per file version,
  "Komentuj" opens the existing CodeMirror review dialog — proved by G3
- [x] 4. entry: a "diff" link on Write/Edit rows of the activity log opens Zmiany
  at that file — proved by G3

**Follow-up (own spec, ADR):** base snapshot recorded on `MissionStarted` and a
worktree's base branch; Dokumenty/Linki/PDF; claims; "Zakończ przegląd" with
`ink review show`; live writes over SSE.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | changes route: statuses, counts, untracked, `by_agent` | local | `go test ./internal/agents/domain/ ./internal/app/ -run '^TestParseGitStatus\|^TestAgentTouchedPaths\|^TestMissionChanges' -count=1 -v` | ✅ PASS — 4 domain + 2 app tests (incl. subdir cwd scope) |
| G2 | gate | local | `just gate` | ✅ test PASS (`TMPDIR=/private/tmp`; default TMPDIR breaks unix-socket tests), web 51/51, provenance clean; lint: 0 in INK-13 files, ~300 pre-existing elsewhere |
| G3 | Zmiany tab on a real mission: list, agent-first, diff renders, viewed sticks, "diff" link from the log | local (inkd from this tree on a copy of the data dir, browser) | agent-browser on the panel, mission `01MA4J7127DYH9PYCKZE8P78D3`, screenshots in `.data/qa/INK-13/` | ✅ PASS — 7→11 files, agent group first, unified + split render, j/v keys, "diff" from a Write row lands on the file (g3-1…g3-5) |

## Log
- 2026-12-18 13:33 — spec opened on `main`
- 2026-12-18 13:33 — level light — spec: prototype only, owner asked for a simple prototype first
- 2026-12-18 13:33 — light: entered at the architect as planner
- 2026-12-18 13:37 — prototype ready: .data/qa/INK-13/prototype (serve: python3 -m http.server 8713 in that dir); fixture = real git diff HEAD, 12 files
- 2026-12-18 13:49 — prototype +Dokumenty (md preview with changed blocks) +Linki (diff-added + agent-opened from activity); markdown.js lacks relative links (finding)
- 2026-12-18 13:51 — prototype +PDF in Dokumenty: before/after pages in the browser viewer, text-layer changes listed and diffed in CodeMirror (2 sample PDFs in the fixture)
- 2026-12-18 14:13 — prototype +mission entry points (card button, changes strip, diff links in timeline, linked summary paths) + agent/other attribution; base-snapshot-at-start noted for task 2
- 2026-12-18 14:22 — critique (2 agents: design 26/40 + detector): fixed F1 F2 F3 F5 F7 F8 F12 F13 F14 F15 F16 F20 F23-F25 + phone overflow/scroll/contrast; open: F4 F6 F9-sticky-ok F10 F11 F17 F18 F19; 3 decisions in Inbox round INK-13-review-r1
- 2026-12-18 14:23 — owner (Inbox INK-13-review-r1): A/A/A — finish-review with send-back comments, summary as review spine, live review with per-version viewed
- 2026-12-18 14:34 — 1d in prototype: summary view is the landing (claims checked vs files and Bash exit, stale after later code writes, 'O tym podsumowanie milczy'); line comments (m, line-number click, preview 'Skomentuj') as CM block widgets; live write held behind a notice, 'Od obejrzenia' diff vs viewed text; 'Zakończ przegląd' dialog (accept/send back, agent gets id + ink review show only); mission card shows verdict
- 2026-12-18 14:36 — level light — owner: light
- 2026-12-18 14:39 — architect done: task 2 = changes route + Zmiany tab + diff link, base HEAD (light)
- 2026-12-18 14:39 — build started
- 2026-12-18 14:41 — task 2: GET /v1/missions/{id}/changes (git status+numstat vs HEAD, untracked counted, by_agent from Write/Edit activity) — TestParseGitStatus/TestParseNumstat/TestAgentTouchedPaths/TestMissionChanges red→green
- 2026-12-18 14:56 — developer done: tasks 2–4 built, review fixed, G1–G3 green
