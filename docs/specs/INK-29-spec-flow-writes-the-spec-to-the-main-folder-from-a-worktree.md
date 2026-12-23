---
id: INK-29
title: Spec-flow writes the spec to the main folder from a worktree
step: analyst
status: todo
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-29-spec-flow-writes-the-spec-to-the-main-folder-from-a-worktree
created: 2026-12-22
updated: 2026-12-22
tags: [spec/INK-29, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-29 — Spec-flow writes the spec to the main folder from a worktree

## Summary
A mission that leads a spec can work in its own worktree, while its spec file, decision records and
board stay in the project's main folder. Two specs of one project can then move at the same time.
Asked for by the owner in
[INK-27](archive/INK-27-mission-isolation-change-review-and-verification.md) (Q5 B, 2026-12-22, against the
recommendation). It starts after INK-27, which brings worktrees and refuses one to such missions
until this spec closes.

## Why
- All 8 hub missions in unbrainrot-app and 14 of 37 in agentink run `spec-flow`, so with INK-27 alone
  none of them can be isolated.
- The hub reads specs from the project's registered folder and writes the owner's answers there. A
  spec changed in a worktree would be a second copy, and an uncommitted one is not in the worktree
  at all.

## Known facts
- `flow.sh` binds everything to the current checkout: `REPO` is `git rev-parse --show-toplevel`
  (line 12), `SPEC_ROOT` is `$REPO/docs/specs` unless `SPEC_FLOW_ROOT` is set (line 13), and
  `hub_write` finds the project by that path (line 297).
- `snap` (line 442) and the developer's commit by path must stay with the code in the worktree, so
  the code and the spec would be committed on different branches.
- Folder mode for rented machines (INK-19) already separates the two: the hub keeps the spec, and it
  never enters a commit there.

## Open for the architect
- On which branch and by whom the spec and the ADR are committed when the code is on
  `agentink/<mission>`.
- What the close does when the code's branch is not merged yet.

## Plan

## Log
- 2026-12-22 14:12 — spec opened on `main`
- 2026-12-22 14:12 — level medium — architect of INK-27: owner's Q5 B; changes the shared flow script and where specs are committed
- 2026-12-23 — from INK-27: the hub refuses to remove a worktree after a squash merge (idea: `git merge-tree`), with submodules, or when it was moved by hand; a removal cut by the 10-minute limit is left half done; Serena leaves an untracked `.serena/` in each worktree, which blocks the button where the project does not ignore it; in one of two real runs the agent started only after 2 minutes, when its pane was opened, cause unknown (`just smoke-worktree-claude` now records the pane)
