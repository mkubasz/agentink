---
id: INK-13
title: Mission change review with CodeMirror diffs
step: done
status: done
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-13-mission-change-review-with-codemirror-diffs
created: 2026-12-18
updated: 2026-12-18
tags: [spec/INK-13, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-13 — Mission change review with CodeMirror diffs

## Summary
Owner: a mission reports "added new files and tests"; they want to see, inside
the mission, which files it changed and read the diffs in read-only CodeMirror.
Delivered: an Activity | Changes tab on the mission card, built on a prototype.

## Shipped
- `be35c24` feat: new pi — the owner's commit carried the first cut of the changes route
- `298c311` feat: new diff — the owner's commit: review fixes to the route, the Changes tab,
  the "diff" link, CSS/i18n, tests
- Live in the panel only from this tree: `GET /v1/missions/{id}/changes`, Activity | Changes · N
  tab (missions, not scouts), "diff" on finished Write/Edit rows
- CI: none, local commits on `main`, not pushed

| Behaviour | Where | Command | Result |
|---|---|---|---|
| changes route: statuses, counts, untracked, `by_agent` | local | `go test ./internal/agents/domain/ ./internal/app/ -run '^TestParseGitStatus\|^TestAgentTouchedPaths\|^TestMissionChanges' -count=1 -v` | ✅ PASS — 4 domain + 2 app tests (incl. subdir cwd scope) |
| gate | local | `just gate` | ✅ test PASS (`TMPDIR=/private/tmp`; default TMPDIR breaks unix-socket tests), web 51/51, provenance clean; lint: 0 in INK-13 files, ~300 pre-existing elsewhere |
| Zmiany tab on a real mission: list, agent-first, diff renders, viewed sticks, "diff" link from the log | local (agentink-service from this tree on a copy of the data dir, browser) | agent-browser on the panel, mission `01MA4J7127DYH9PYCKZE8P78D3`, screenshots in `.data/qa/INK-13/` | ✅ PASS — 7→11 files, agent group first, unified + split render, j/v keys, "diff" from a Write row lands on the file (g3-1…g3-5) |

## Decisions
- D1 How does a review end? → "Zakończ przegląd": accept, or send back with line comments as an Inbox round (owner, `INK-13-review-r1`, A) · prototype only
- D2 What leads the review? → the agent's summary, each claim checked against files and Bash exit codes (A) · prototype only
- D3 A running mission? → live review; "Obejrzany" belongs to a file version (A) · built as per-version Viewed
- D4 Diff base → HEAD of the mission folder's repo, scoped to that folder (light, no ADR)

## Open
- Base snapshot at `MissionStarted` and a worktree's base branch; Dokumenty/Linki/PDF; summary claims;
  "Zakończ przegląd" with `agentink-cli review show`; live writes over SSE → own follow-up spec with an ADR (not opened)
- Submodules are skipped without a note; tablist `aria-label` untranslated → dropped (minor)
- `TestPiHookExtensionExecutesAndDeduplicatesInNode` flaky under full-suite load → not this spec's; unowned

Working notes: vault `Tickets/INK-13-mission-change-review-with-codemirror-diffs/` (the working spec was never committed on its own)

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
- 2026-12-18 14:34 — 1d in prototype: summary view is the landing (claims checked vs files and Bash exit, stale after later code writes, 'O tym podsumowanie milczy'); line comments (m, line-number click, preview 'Skomentuj') as CM block widgets; live write held behind a notice, 'Od obejrzenia' diff vs viewed text; 'Zakończ przegląd' dialog (accept/send back, agent gets id + agentink-cli review show only); mission card shows verdict
- 2026-12-18 14:36 — level light — owner: light
- 2026-12-18 14:39 — architect done: task 2 = changes route + Zmiany tab + diff link, base HEAD (light)
- 2026-12-18 14:39 — build started
- 2026-12-18 14:41 — task 2: GET /v1/missions/{id}/changes (git status+numstat vs HEAD, untracked counted, by_agent from Write/Edit activity) — TestParseGitStatus/TestParseNumstat/TestAgentTouchedPaths/TestMissionChanges red→green
- 2026-12-18 14:56 — developer done: tasks 2–4 built, review fixed, G1–G3 green
- 2026-12-18 15:58 — closed (owner: close only, no commit)
- 2026-12-19 18:30 — D4 (diff base HEAD) replaced by INK-17 D12: an agent's files are compared with the mission's start commit
