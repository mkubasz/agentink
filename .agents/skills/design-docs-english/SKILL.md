---
name: design-docs-english
description: MANDATORY for Claude Code and Codex before and while changing this repository. Every non-trivial change (new feature, behaviour change, new dependency, architecture or UI restructuring) must have a spec, a plan, an ADR where the decision is expensive to reverse, and an updated architecture note, all written in English, even when the owner talks to you in Polish. Use when starting a task, when asked to "zrób", "dodaj", "zmień" a feature, or before the first code edit.
---

# Design documents are required, and they are written in English

The owner may write to you in Polish. Chat replies follow the owner's language.
Everything below is written in **English**, always.

## Required documents

| Document | Location | When |
|---|---|---|
| Spec | `docs/specs/INK-<n>-<slug>.md` (spec-flow format, `.agents/skills/spec-flow/references/formats.md`) | Every feature, behaviour change or UI restructuring. Open it with the `spec-new` skill. |
| Plan | the `## Plan` section of that spec (tasks, proofs, gate rows); a larger multi-spec effort goes in `docs/plans/<slug>.md` | Before the first code edit. |
| ADR | `docs/adr/NNNN-<slug>.md` plus a row in `docs/adr/README.md` | Every decision that is expensive to reverse and every new dependency. |
| Architecture | `docs/architecture/<topic>.md`, or update the existing note | Whenever a context, slice boundary, integration, data flow or deployment shape changes. |

## Procedure

1. Before editing code, check `docs/specs/` for an open spec that covers the task. If none exists, create one. Questions for the owner go under `## Clarify` (one round, recommended answer first). Inside an AgentInk mission use `agentink-cli ask`, never a blocking prompt.
2. Write or update the plan in the spec before implementing. Tick tasks as they are done.
3. Write the ADR as `proposed` when the decision is made; take the next free number and check `docs/adr/` first, numbers must not collide.
4. Update the architecture note when the structure changed, in the same change set as the code.
5. Link the documents to each other (spec -> ADR -> architecture note).
6. Do not reduce this to a comment in the code or to the commit message.

## Scope and exceptions

- Research notes (`docs/research/`) and reconnaissance may stay in the owner's language. They are not specs, plans, ADRs or architecture notes.
- A typo, a formatting change or a one-line fix with no behaviour change needs no new spec; say so in the commit message.
- Never write a spec, ADR or architecture note in Polish, and never translate an existing English one into Polish.
- Provenance: follow ADR 0003 (see CLAUDE.md) while writing these documents.

## Before you finish

State in the final report which spec, plan, ADR and architecture note you created or updated, or why none applied.
