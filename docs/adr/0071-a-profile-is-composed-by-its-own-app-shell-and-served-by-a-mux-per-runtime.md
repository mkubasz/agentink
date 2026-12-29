---
status: proposed
date: 2026-12-29
---

# 0071 — A profile is composed by its own App shell and served by a mux per runtime

- **Spec:** [INK-69](../specs/INK-69-guaranteed-delivery-to-devices-and-a-multi-profile-hub.md) slice H5 · **Builds on:** [ADR 0064](0064-users-and-profiles-are-the-tenancy-boundary-and-a-profile-owns-a-world.md), [ADR 0070](0070-one-hub-process-with-a-hostruntime-and-per-profile-profileruntimes.md)

## Context
After slice H4 only the default profile is composed: module instances, projections, workers and routes are built once on `App`, and the scope gate can only hand a request the runtime's SSE broker and counters. A second profile needs its own
module instances (a module holds the profile's registry, bus and stores), so module routes must be registered once per runtime.

## Decision
1. **One `App` shell per composed profile.** The composition root's profile part (modules, projections, reactors, workers, activity, knowledge, orders, replay) is a method run on `&App{HostRuntime: host, ProfileRuntime: p}`; the default
   profile's shell is the hub's `App`. The alternative, a second composition function copied from `New`, would drift; a `ProfileRuntime` that builds itself would need every host part passed in.
2. **A mux per runtime, one gate.** Every composed profile has its own `mux` and `webMux` holding the module routes. The host mux keeps the whole route table and the class table stays the only classification. For a `profile` route the gate serves the
   request from the acquired runtime's mux. Isolation then rests on construction: a handler is a closure over its own profile's module instances.
3. **Per-profile services.** `workspace`, `installer` and `resume` hold profile stores after `Attach`, so they move to `ProfileRuntime`. `agentRefs` stays host-level (mission ULIDs are unique).
4. **Accounts own `profile.json`.** `internal/accounts` creates, lists and archives profiles; `POST /v1/profiles` and `GET /v1/profiles` are `instance` routes; the user is always the request's scope user.
5. **Not composed in a second profile:** machines' link, relay branches, WebDAV share, sync-folder watcher and Obsidian backup; they serve the default profile until an owner decision (Clarify Q10 follow-up).

## Consequences
Positive: no cross-profile object sharing by construction; the existing composition code is reused. Negative: each open profile costs a full module set (memory is bounded by the idle close, ADR 0070); `internal/app` grows, so another cohesive part
leaves it (Q19).
