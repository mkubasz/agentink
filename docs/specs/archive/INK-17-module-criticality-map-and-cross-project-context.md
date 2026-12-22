---
id: INK-17
title: Module criticality map and cross-project context
step: done
status: done
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-17-module-criticality-map-and-cross-project-context
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-17, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-17 — Module criticality map and cross-project context

## Summary
The owner marks a project's paths as modules with an importance and a priority, in the panel's "Modules" window; launched agents are told which modules matter more, and nothing stops them.
The Changes tab keeps an agent's files after a commit and lists critical modules first with a "Critical module" note; "What shipped" lists the commits on `origin/main` that touched them.
A module can point at a path in another registered project: the agent gets that path's last commits and open specs, and the supplier's side says who uses it.

## Shipped
- `b397df3` feat(projects): module map, critical changes and cross-project context
- `4f56834` docs(spec): INK-17 gate green
- Live on the owner's `agentink-service` since 2026-12-19 17:22, with `internal/platform/eventlog` marked critical.
- CI: not run, `main` not pushed. Local: `just gate`, `race`, `web-test` (97), `web-check`, `contracts`, `e2e` rc 0 on the committed code.

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | the map and the propose-in-Inbox line reach the mission prompt; the map survives a hub restart; a project without a map gets today's prompt; a prompt over the limit loses the block, not the launch | local | `go test ./internal/app/ -run '^TestModuleMap_' -count=1 -v` | ✅ 2026-12-19 17:14, `b397df3`: 5 of 5 `TestModuleMap_` PASS, among them `ReachesThePromptAndSurvivesARestart`, `ProjectWithoutAMapKeepsItsPrompt` and `BlockIsCappedAndGivesWayToThePrompt` |
| G2 | no write route on the socket; a stale revision gives 409; a path outside the project is refused | local | `go test ./internal/projects/modulemap/ ./internal/app/ -run '^TestModuleMap' -count=1 -v` | ✅ 17:14: 9 of 9 PASS in `modulemap` and `app`, among them `OnlyThePanelWritesIt`, `StaleRevisionIsRefused`, `StaleAndForeignPathsAreRefused` |
| G3 | the owner adds a named path in the "Modules" window, reloads, it is there, and the mission preview shows it | local (agentink-service from this tree on a copy of the data, browser) | agent-browser, screenshots in `.data/qa/INK-17/` | ✅ 17:18, agentink-service `b397df3` on a copy of the data: three paths and a dependency on `aiwatcher/contracts` added in the window, still there after a reload; the dispatch preview names all three, the owner's notes and the supplier's last 3 commits (`c9b6b820`, `f6480ac7`, `f1899313`, the same as `git log -3`); `qa-g3-modules.png`, `qa-g3-preview.png` |
| G4 | an agent's file stays listed after a commit during the mission and after a commit past its end; someone else's commit does not enter; no commit before the start → `HEAD` with a note | local | `go test ./internal/app/ -run '^TestMissionChanges' -count=1 -v` | ✅ 17:14: 9 of 9 `TestMissionChanges` PASS, among them `AgentFilesStayAfterCommit` and `NoCommitBeforeStart` |
| G5 | an old agentink mission shows its files again; critical ones first with the note and the author; the diff starts at the mission's start | local (as G3) | agent-browser on a mission that misses files today | ✅ 17:20, mission `01MA4C1AVQK2AN0Y086HRM8NFB` (agy): 3 files on the live hub, 53 here; "Check first · 2" on top with "Critical module: Hub API types · by this agent"; `types.go` +161 −36 from the start commit `476e036`, as `git diff --numstat` says; `qa-g5-changes.png`, `qa-g5-diff.png`. A file changed by a shell command is not known as the agent's (D12): its own spec, QAQ2 A |
| G6 | an agy write is marked as the agent's | local | `go test ./internal/agents/domain/ -run '^TestAgentTouchedPaths' -count=1 -v` | ✅ 17:14: 3 of 3 `TestAgentTouchedPaths` PASS, `FromAgy` among them |
| G7 | a dependency in the prompt has the path, note, 3 commits and the specs naming it; the supplier shows "used by"; a slow or missing project does not block the launch | local | `go test ./internal/app/ -run '^TestModuleDependencies' -count=1 -v` | ✅ 17:14: 11 of 11 `TestModuleDependencies` PASS, among them `PromptNamesTheOtherProjectsPath`, `SupplierSeesWhoUsesAFile`, `BrokenSuppliersNeverHoldAMission` |
| G8 | "what shipped" on the real repository matches `git log origin/main -- internal/platform/eventlog contracts` (top today: `476e036`); a ref that does not exist gives a sentence, not an error | local (as G3) | `curl` of the route beside that `git log` | ✅ 17:19: with `eventlog` and `contracts` critical the route lists 13 commits, the same set and order as that `git log`, top `476e036`; `origin/nope` gives 200, `no_ref` and the sentence "There is no origin/nope on this machine. Fetch it, or name another branch or tag."; `qa-g8-shipped.png` |
| G9 | `agentink-cli module ls` prints the map and the changed critical files, exit 0 | local | `go test ./cmd/agentink-cli/ -run '^TestModuleLs' -count=1 -v` | ✅ 17:14: 5 of 5 `TestModuleLs` PASS |
| G10 | a real mission gets the module block, seen in the first `prompt` record of its activity | live Rex (**the owner starts it**) | launch from the panel, then `agentink-cli mission show <id> --json` | ✅ 18:19, mission `01MA7N0VVZSR021C83PCPGW7RH` (Claude Code, `sonnet`) launched by the owner: the first `prompt` record (seq 2) holds "Modules the owner marked in this project" with `internal/platform/eventlog`: more important module, and the agent's only answer names that module. The hub calls itself `425ef4e-dirty`: built 17:09 from the tree committed as `b397df3`, no code file changed after the build |
| G11 | the repository's gate | local | `just gate`, `just race`, `just web-test`, `just e2e` | ✅ 17:08–17:10 on the tree committed as `b397df3` (build cycle, round 2): `just gate`, `race` (57 packages), `web-test` (97 of 97), `web-check`, `contracts` (46), `e2e` all rc=0; no code changed since |

## Decisions
- D1 scope → all four parts, starting from the map (owner)
- D2 who is told about a critical change → only the owner, at the end: critical modules on top of the diff with a note (owner)
- D3 does the agent stop before a critical change → no (owner)
- D4 extra verification → nothing for now, at most a command that informs (owner)
- D5 effect on effort → none, only a line in the prompt (owner)
- D6 scale → two axes, importance and priority (owner) · [ADR 0021](../../adr/0021-module-map-lives-in-the-hub.md)
- D7 "in production" → the commit is on the production ref, `origin/main` by default (owner)
- D8 context of another project → a path and basic metadata; semantic search later (owner) · ADR 0021
- D9 note on the supplier's side → yes (owner) · ADR 0021
- D10 who edits the map → the owner; an agent proposes in the Inbox (owner) · ADR 0021
- D11 where the map lives → in the hub, written only by the panel (owner) · ADR 0021
- D12 Changes after a commit → the agent's files since the mission started, others' only while uncommitted; replaces INK-13 D4 (owner)
- D13 what an agent may do in the other project → read the named path, ask in the Inbox for a change (owner) · ADR 0021
- D14 priority in the prompt → yes, as "in progress now" (owner)
- D15 `agentink-cli module ls` → yes, read only (owner)
- QA 2 files Claude writes by command → close this spec, a separate one for that (owner)

## Open
- Files an agent changes by command are not recognised, so Claude's leave Changes after a commit → INK-21
- The Polish panel shows the hub's refusals in English (`internal/web/assets/app.js:260`, `290`, `851`, `2246`) → INK-20
- No automatic test for the DOM part of the "Modules" close guard, nor for a dependency read that runs into its 2 s limit → INK-20
- Semantic search and loading of other projects' structure (D8) → no spec yet, the owner's later idea
- `main` is not pushed; a push waits for the owner

Working notes: `git show 4f56834:docs/specs/INK-17-module-criticality-map-and-cross-project-context.md` · vault `Tickets/INK-17-module-criticality-map-and-cross-project-context/`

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
- 2026-12-19 18:30 — closed
