---
id: INK-17
title: Module criticality map and cross-project context
step: done
status: doing
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-17-module-criticality-map-and-cross-project-context
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-17, step/done, branch/main, status/doing]
---
<!-- spec-card -->

# INK-17 — Module criticality map and cross-project context

## Summary
The owner marks a project's paths as modules with an importance and a priority. Launched agents are told which modules matter more, the Changes tab lists critical modules first with a "Critical module" note, and the owner sees which critical changes reached `origin/main`. A module can point at a path in another registered project, with basic metadata for the agent and a note on the supplier's side.

## Plan
**Delivers:** none (no base plan names it) · **Built by:** one implementer · **Extra file:** none · **ADR:** [0021](../adr/0021-module-map-lives-in-the-hub.md) proposed
**Mechanism:** none. The map is a setting with no lifecycle, and a mission stores nothing new: its start commit is computed from `created_at` on every read.

**Must not:** change the mission prompt of a project without a map (byte for byte); block or delay a launch (module block ≤ 3000 bytes; over the prompt limit the metadata goes first, then the block); stop or message an agent; write to any project's files; change the existing fields of `/changes` and `/v1/files/content`.

The files each task touches are in the architect's note (`03-architect.md`, *Tasks*).

- [x] 1. Map in the hub → mission prompt: `ProjectModulesSet` with a revision, panel-only write route, importance and "in progress now" lines, the propose-in-Inbox line — D5, D6, D10, D11, D14 · proved by `go test ./internal/app/ -run '^TestModuleMap_' -count=1` and `go test ./internal/projects/modulemap/ -run '^TestModuleMap' -count=1`
- [x] 2. "Modules" window in the panel: add, edit and remove a path, name, importance, priority, note, production ref; stale revision and dead path visible; en and pl — D1, D6, D7, D10 · proved by `node --test internal/web/tests/modules.test.mjs`
- [x] 3. Changes since the mission started: files the agent wrote compared with the start commit whenever they are committed, others only while uncommitted; agy's `edit_file`/`write_file`/`Path` recognised in Go and in the panel — D12 (replaces INK-13 D4) · proved by `go test ./internal/app/ -run '^TestMissionChanges' -count=1`, `go test ./internal/agents/domain/ -run '^TestAgentTouchedPaths' -count=1` and `node --test internal/web/tests/mission-changes.test.mjs`
- [x] 4. Critical modules first in Changes, with the note and the author (agent or unknown), marked before the 2000-file cap — D2 · proved by `go test ./internal/app/ -run '^TestMissionChanges_CriticalModulesFirst$' -count=1` and `node --test internal/web/tests/mission-changes.test.mjs`
- [x] 5. Dependencies between projects: path, note, last 3 commits and open specs naming the path in the prompt (collected in at most 2 s, kept 60 s); "used by: <project>" on the supplier's side — D8, D9, D13 · proved by `go test ./internal/app/ -run '^TestModuleDependencies' -count=1`
- [x] 6. "What shipped": `GET /v1/projects/{slug}/modules/shipped` and its tab, the last 200 commits on the production ref that touch critical modules, with the ref's date, no network — D7 · proved by `go test ./internal/app/ -run '^TestShippedModules' -count=1`
- [x] 7. `ink module ls`: the map and the uncommitted files of critical modules, read only; a line in the `ink` skill — D4, D15 · proved by `go test ./cmd/ink/ -run '^TestModuleLs' -count=1`

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | the map and the propose-in-Inbox line reach the mission prompt; the map survives a hub restart; a project without a map gets today's prompt; a prompt over the limit loses the block, not the launch | local | `go test ./internal/app/ -run '^TestModuleMap_' -count=1 -v` | ✅ 2026-12-19 17:14, `b397df3`: 5 of 5 `TestModuleMap_` PASS, among them `ReachesThePromptAndSurvivesARestart`, `ProjectWithoutAMapKeepsItsPrompt` and `BlockIsCappedAndGivesWayToThePrompt` |
| G2 | no write route on the socket; a stale revision gives 409; a path outside the project is refused | local | `go test ./internal/projects/modulemap/ ./internal/app/ -run '^TestModuleMap' -count=1 -v` | ✅ 17:14: 9 of 9 PASS in `modulemap` and `app`, among them `OnlyThePanelWritesIt`, `StaleRevisionIsRefused`, `StaleAndForeignPathsAreRefused` |
| G3 | the owner adds a named path in the "Modules" window, reloads, it is there, and the mission preview shows it | local (inkd from this tree on a copy of the data, browser) | agent-browser, screenshots in `.data/qa/INK-17/` | ✅ 17:18, inkd `b397df3` on a copy of the data: three paths and a dependency on `aiwatcher/contracts` added in the window, still there after a reload; the dispatch preview names all three, the owner's notes and the supplier's last 3 commits (`c9b6b820`, `f6480ac7`, `f1899313`, the same as `git log -3`); `qa-g3-modules.png`, `qa-g3-preview.png` |
| G4 | an agent's file stays listed after a commit during the mission and after a commit past its end; someone else's commit does not enter; no commit before the start → `HEAD` with a note | local | `go test ./internal/app/ -run '^TestMissionChanges' -count=1 -v` | ✅ 17:14: 9 of 9 `TestMissionChanges` PASS, among them `AgentFilesStayAfterCommit` and `NoCommitBeforeStart` |
| G5 | an old agentink mission shows its files again; critical ones first with the note and the author; the diff starts at the mission's start | local (as G3) | agent-browser on a mission that misses files today | ✅ 17:20, mission `01MA4C1AVQK2AN0Y086HRM8NFB` (agy): 3 files on the live hub, 53 here; "Check first · 2" on top with "Critical module: Hub API types · by this agent"; `types.go` +161 −36 from the start commit `476e036`, as `git diff --numstat` says; `qa-g5-changes.png`, `qa-g5-diff.png`. A file changed by a shell command is not known as the agent's (D12): its own spec, QAQ2 A |
| G6 | an agy write is marked as the agent's | local | `go test ./internal/agents/domain/ -run '^TestAgentTouchedPaths' -count=1 -v` | ✅ 17:14: 3 of 3 `TestAgentTouchedPaths` PASS, `FromAgy` among them |
| G7 | a dependency in the prompt has the path, note, 3 commits and the specs naming it; the supplier shows "used by"; a slow or missing project does not block the launch | local | `go test ./internal/app/ -run '^TestModuleDependencies' -count=1 -v` | ✅ 17:14: 11 of 11 `TestModuleDependencies` PASS, among them `PromptNamesTheOtherProjectsPath`, `SupplierSeesWhoUsesAFile`, `BrokenSuppliersNeverHoldAMission` |
| G8 | "what shipped" on the real repository matches `git log origin/main -- internal/platform/eventlog contracts` (top today: `476e036`); a ref that does not exist gives a sentence, not an error | local (as G3) | `curl` of the route beside that `git log` | ✅ 17:19: with `eventlog` and `contracts` critical the route lists 13 commits, the same set and order as that `git log`, top `476e036`; `origin/nope` gives 200, `no_ref` and the sentence "There is no origin/nope on this machine. Fetch it, or name another branch or tag."; `qa-g8-shipped.png` |
| G9 | `ink module ls` prints the map and the changed critical files, exit 0 | local | `go test ./cmd/ink/ -run '^TestModuleLs' -count=1 -v` | ✅ 17:14: 5 of 5 `TestModuleLs` PASS |
| G10 | a real mission gets the module block, seen in the first `prompt` record of its activity | live Rex (**the owner starts it**) | launch from the panel, then `ink mission show <id> --json` | ✅ 18:19, mission `01MA7N0VVZSR021C83PCPGW7RH` (Claude Code, `sonnet`) launched by the owner: the first `prompt` record (seq 2) holds "Modules the owner marked in this project" with `internal/platform/eventlog`: more important module, and the agent's only answer names that module. The hub calls itself `425ef4e-dirty`: built 17:09 from the tree committed as `b397df3`, no code file changed after the build |
| G11 | the repository's gate | local | `just gate`, `just race`, `just web-test`, `just e2e` | ✅ 17:08–17:10 on the tree committed as `b397df3` (build cycle, round 2): `just gate`, `race` (57 packages), `web-test` (97 of 97), `web-check`, `contracts` (46), `e2e` all rc=0; no code changed since |

## Log
- 2026-12-19 14:53 — spec opened on `main`
- 2026-12-19 14:53 — level high — spec: tripwires 1 (new module-map schema and route) and 6 (projects, agents, specflow, web)
- 2026-12-19 14:53 — analyst started
- 2026-12-19 15:09 — 10 questions waiting on the user
- 2026-12-19 15:20 — answered
- 2026-12-19 15:20 — level medium — analyst: scope cut by the answers to information only; tripwires 1 and 6 stay, single-owner local repo prefers medium
- 2026-12-19 15:20 — analyst done: 10 decisions, scope cut to information only (map, prompt, Changes, shipped list, cross-project path)
- 2026-12-19 15:23 — researcher done: facts for 6 decision points; Changes lacks a start commit, agy writes unattributed
- 2026-12-19 15:26 — architect started
- 2026-12-19 15:45 — 5 questions waiting on the user
- 2026-12-19 15:51 — answered
- 2026-12-19 15:51 — architect done: 7 tasks, 11 gate rows, D11-D15, ADR 0021 proposed
- 2026-12-19 15:53 — build started
- 2026-12-19 17:10 — developer done: b397df3 feat(projects): module map, critical changes and cross-project context
- 2026-12-19 17:14 — gate started
- 2026-12-19 17:21 — 2 questions waiting on the user: G10 (live mission) and changes Claude makes by command
- 2026-12-19 18:28 — answered
- 2026-12-19 18:28 — qa done: gate green
