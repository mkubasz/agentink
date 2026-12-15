---
name: spec
description: Run an existing spec, or open one from a brief, using the Obsidian Manager workflow, at the level the spec has (light, medium, high). Use for $spec requests; session mode stops where the level ends a run, subagents mode continues through delegated actors until blocked or closed.
---

# Spec

Arguments: `[fix|continue] [ID | title] [session|subagents] [light|medium|high]` from the user's message.

Read `../spec-flow/SKILL.md`, then `../spec-flow/commands/spec.md` as the full
brief. Follow the Codex adapter, shell contract and approval boundaries in the
shared skill. Honor the spec's persisted `mode:` and `level:`; an explicit `session` or
`subagents` argument changes the mode through `set_mode`, a bare `light`, `medium`
or `high` the level through `set_level <level> "owner: <word>"`. With no level
word on a new brief, classify it by `../spec-flow/references/levels.md` and say
the level and its reason first.

- `session`: run one run as the level cuts it (`high`: one actor; `medium`:
  analyst + researcher, architect, developer, qa + close; `light`: planner to
  close), then stop for `/compact` and `$spec <ID>`.
- `subagents`: act as the manager, delegate each actor to a fresh subagent, verify
  its Feedback, then use `next_actor` and start the next actor. Continue until an
  owner question, a required approval or owner-started gate, an unresolved blocker,
  or close. Do not stop merely because one actor finished; do not ask for
  `/compact` or another `$spec` invocation between actors. After an owner answers,
  resume the blocked actor from its note's log and continue the same manager loop.

The single-actor stop belongs to direct `$spec-<actor>` actions, not to this
manager loop in `subagents` mode. If native delegation is unavailable, report the
blocker rather than silently doing delegated actors in the session.
