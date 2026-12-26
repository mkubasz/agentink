# 0010 — A Go controller for evidence-backed development workflow

- **Status:** superseded by [0035](0035-checks-run-in-the-checkout-results-live-in-the-hub.md)
- **Date:** 2026-11-03
- **Spec:** docs/specs/archive/INK-2-evidence-backed-spec-flow.md · **Decision points:** D2–D9

## Context

The owner approved current evidence before readiness, recorded-plan validation
before execution, per-requirement outcomes, and forward-only adoption for open
work (INK-2, Decisions D2–D5). Existing flow helpers update state and use note
progress markers without evaluating plan/evidence content
(.claude/skills/spec-flow/scripts/flow.sh:147–168,198–211); actor instructions
already require review, proof and current verification
(.claude/skills/spec-flow/references/build-cycle.md:17–28,46–48).

The owner chose **Go**, working-copy input identity, the outcome plan and one
builder with independent review: "q5 B golang bedzie corem aplikacji q6 A q7 A
q8A" (docs/specs/INK-2-evidence-backed-spec-flow.md:238–241).
This is tooling used to develop AgentInk, not OCR runtime quality assessment,
a replacement for its product bounded contexts, or a request for another
orchestration engine. Python remains the OCR worker's language.

## Decision

- Add a thin standalone entry point under `cmd/specguard/` and private workflow
  infrastructure under `internal/platform/specguard/`. Use Go's standard
  library only, the existing root module and Go version. No new third-party
  dependency, public package, daemon or product-context import is introduced.
  This package implements local repository/workflow plumbing; it is not a
  product slice or an extraction of shared product domain behavior.
- Keep Bash/Zsh and the existing Obsidian CLI adapter. Invoke current Go source
  with `GOTOOLCHAIN=local ${GO:-go} run -mod=readonly ./cmd/specguard ...`
  from the repository root. Build-cache reuse is permitted; an unchecked old
  binary, missing compiler, failed build or malformed response is not permission
  to advance. Do not automatically install Go. Preparatory roles and history
  reads need not launch the controller.
- A versioned execution block within the spec's Plan is the single normative
  machine-readable plan. Its readable tasks/gates are a checked presentation.
  Approval names the accepted scope/plan and the owner's dated source words;
  a critic or a completed instruction log is not owner approval. Preserve the
  Clarify/Answer/Decisions/Log grammar.
- Validate completeness, references, dependency cycles and conservative planned
  write-scope overlap within declared concurrent groups **before execution**.
  Do not monitor later actual edits for compliance with those write scopes.
- Bind actual local executions and complete artifacts to a versioned SHA-256
  working-copy manifest, plan/check identity and declared acceptance basis.
  Include tracked and non-ignored new inputs, modes, deletion and symlink
  targets, not just task paths. Ordinary documentation and instructions count.
  Normalize only documented active-spec progress/bookkeeping, never its agreed
  plan/scope. Full staging is not required; new files must be visible to checks.
- Reject stale, absent, interrupted, incomplete or merely skipped assertions.
  In particular, E2E requires the actual named loop test and package PASS with
  complete evidence, not exit zero after SKIP. Capture full output before any
  human summary. Test adequacy remains an independent review responsibility.
- Require the same guards for direct helpers, destination card changes and
  routing shortcuts. One worktree-wide cooperating-writer lease spans validation
  through protected publication. Unique local run receipts are atomically
  completed below the common Git directory, separated by worktree/spec/part.
  This is neither a multi-file Git/Obsidian transaction nor protection against
  a program deliberately falsifying files with the same permissions.
- Report every applicable requirement as confirmed, failing or unproved, with
  basis. Pending owner-started trials may coexist with local handoff, not with
  an invented full pass. Preserve existing close exceptions: owner's dated
  words and next check/follow-up, without relabeling the factual outcome.
- Closing archives the accepted working plan/approval/report and its Git source,
  prepares all final repository edits, then re-runs required local checks on the
  actual final tree. Only current final-tree evidence and verified publication
  authorize finalization. A pre-close receipt does not prove a changed closing
  tree. Resume inspects actual state and never blindly overwrites unexpected
  edits or recovers success from a marker.
- Adopt on new specs and future parts of open work, retaining prior history and
  unfinished obligations. Minimal fixes retain their smaller plan. INK-2 itself
  initially builds the absent controller under the existing reviewed-plan/TDD
  process; its own plan must pass the controller at integration before remaining
  work/readiness. No permanent bootstrap or legacy bypass is introduced.

## Alternatives

- **Standard-library Python controller.** No separate Go build step and Python
  already exists for OCR, but it adds another Python area and a requirement for
  development workflow even without OCR. The owner selected Go as the core
  application language and preferred the existing Go toolchain.
- **Require a fully staged candidate tree.** Simpler input identity, but forces
  preparation before final tests and interferes with other unprepared work.
  The owner selected actual working-copy identity instead.
- **Instructions and manual checks only.** Existing actors retain these duties,
  but alone this does not implement the approved automatic plan/readiness
  guards. Not a substitute for D2/D3.
- **Another workflow engine or runtime service.** Outside the approved scope;
  the existing actor loop, owner decisions and Obsidian adapter remain.

## Consequences

- Go >= the existing go.mod requirement is needed for guarded workflow actions;
  no claim of negligible startup/build cost or measured time savings is made.
- Broad input identity can require rerunning after ordinary documentation edits.
  Local artifacts missing after a clone mean no reusable current evidence.
- Bootstrap, normal execution, partial publication, lock contention/recovery,
  legacy future parts and final-tree close each need negative integration tests.
  Go tests/lint and explicit Bash/Zsh self-checks belong in the repository gate.
- Full product `just gate` remains mandatory before every commit; `just e2e`
  remains a separate phase-end check. Missing tools do not pass either.
- No device or paid OCR trial is automatically started. OCR implementation and
  INK-1 history are not changed by this decision.
- The temporary contract's durable rules move here or into an area guide at
  close; scenarios live as tests, and material results remain in retained actor
  notes and the final spec rather than the deleted summary.
