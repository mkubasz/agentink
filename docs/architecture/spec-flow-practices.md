# Spec-Flow Audit & Best Practices (AgentInk)

This document captures what we learned from running our stock `spec-flow` (`.agents/skills/spec-flow/`) across `INK-1` through `INK-10`, which practices to keep, where the stock workflow over-spends effort/ceremony, and how AgentInk's declarative workflow + YAML content layer (`.agentink/workflow.json` + `.agentink/spec-flow.yaml`) lets every user customize it.

## 1. Practices Worth Keeping (Core Invariants)

Observed across `INK-3`, `INK-4`, `INK-8`, and `INK-10`:

1. **Owner decides once per round (`agentink-cli ask --round-id`)** — grouping clarifying decisions into a single round with a recommended option first, concrete trade-offs, and a single atomic confirmation eliminates ping-pong and keeps the owner in the Inbox instead of trapped in terminal prompts.
2. **Fresh critic / reviewer** — handing paths (not the author's reasoning summary) to a fresh reviewer catches real edge cases (`Reachability Rule` in `references/critic.md`: require a concrete call path `path:line → path:line`, drop hypotheticals).
3. **Evidence-backed gates & red-first proofs** — every gate row records what a real command printed where it ran; a single-test run passes only on an explicit `PASS` (never exit 0 with 0 matched tests); paid/live steps are wrapped as a free rehearsal first (`just smoke-rex-rehearsal`).
4. **Files as memory, not chat context** — spec frontmatter (`step`, `status`, `level`), `## Log`, and the project hook (`docs/specs/README.md`) survive compacts and restarts cleanly.
5. **Explicit supersede of prior ADRs** — before asking the owner, check existing ADRs and `## Decisions` so settled choices are quoted rather than re-asked.
6. **Live CLI probe before architecture** — when a design depends on how an external CLI behaves (e.g. Rex `block.method` in `INK-4`, Claude/Agy hooks in `INK-8`), verify with a minimal probe during research rather than guessing flags.

## 2. Friction Observed in Stock `spec-flow`

1. **`high` ceremony on single-owner repos (`INK-4` & `INK-8`)** — In both `INK-4` (`22:33 — owner: high is too much`) and `INK-8` (`11:41 — owner: ustaw teraz na medium level bo za duzo jest`), the owner manually lowered `high` to `medium`. Separate hard-critic passes and `/compact` stops after *both* `analyst` and `researcher` created heavy latency before a single line of code existed.
2. **Over-powered models for `analyst` and `researcher`** — Stock `SKILL.md` ran `analyst` and `researcher` on the full session model (e.g. Opus / Neon High). Framing scope (`analyst`) and read-only codebase reconnaissance (`researcher`) are structured reading/summarizing tasks that perform well on a lighter tier (`sonnet` at `medium`/`high` or `gemini-4-carbon-medium`), reserving top-tier reasoning (`opus`/`neon-high`) for **Architect**, **Developer**, and **Reviewer**.
3. **Rigid 7-stage assumption for non-spec-flow work** — Small fixes, exploratory research spikes, and lean feature iterations often want 4–6 stages (e.g. merging Analyst + Researcher into a single `Discovery` stage) instead of always running 7 columns.
4. **Destructive skill syncing** — Stock `agentink-cli spec sync` unconditionally overwrote agent skill directories from the Go binary's embedded stock markdown, preventing users from keeping customized actor prompts or stage rules.

## 3. Recommended Stage Tiers & Models

| Stage / Actor | Recommended Tier | Claude Code (`claude`) | Antigravity CLI (`agy`) | Critic | Why |
|---|---|---|---|---|---|
| **Analyst** | Light / Medium | `sonnet` · `medium` (`high` at `high`) | `gemini-4-carbon-medium` · `medium` | None at `light`/`medium`; Architect pass reads it | Problem framing, done criteria & tripwire check are concise and bounded. |
| **Researcher** | Light / Medium | `sonnet` · `medium` | `gemini-4-carbon-medium` · `medium` | None at `light`/`medium`; parallel read-only citations | Read-only file search & `path:line` citation gathering needs speed, not expensive deep coding reasoning. |
| **Architect** | High | `opus` · `high` | `gemini-4-neon-high` · `high` | `hard` (1 pass at `medium`, full at `high`) | Highest-leverage decisions, ADR trade-offs, and test/gate design. |
| **Developer** | Task-scaled | `sonnet`/`high` (`light`), `opus`/`high` (`medium`/`high`) | `gemini-4-neon-high` · `high` | `balanced` reviewer (never weaker than builder) | Implementation quality directly sets review-round cost. |
| **QA** | Medium / High | `opus` · `medium` (`high` at `high`) | `gemini-4-neon-medium` · `medium` | None (commands prove rows) | Runs concrete verification commands and records raw observed output. |

## 4. Built-in AgentInk Workflow Presets

AgentInk ships four customizable presets in its Workflow Library (editable in the **Workflow & Spec-Flow Studio** UI, stored as `.agentink/workflow.json` + `.agentink/spec-flow.yaml` per project or `<data>/workflows/<id>/` globally):

1. **`spec-flow-standard`** — Optimized 7-stage Spec Flow (`backlog → analyst → researcher → architect → developer → qa → done`) with lighter Analyst/Researcher defaults (`medium` effort, `sonnet`/`carbon-medium`), single Architect hard critic on `medium`, and full guardrails.
2. **`spec-flow-lean`** — Fast 5-stage flow (`backlog → discovery → plan → build → done`) merging Analyst + Researcher into one `discovery` stage (`medium` effort) and folding QA into `build` for high-velocity single-owner repos.
3. **`quick-fix`** — 4-stage bug-fix flow (`triage → fix → verify → done`) requiring a red reproduction test before patching and a note on terminal completion.
4. **`research-first`** — 6-stage discovery/architecture spike flow (`question → explore → synthesize → decide → prototype → archive`) designed for investigations, benchmarks, and RFCs before committing to implementation.

## 5. Customizing & Transforming Your Own Workflow

- **Structure (`.agentink/workflow.json`)** — strict JSON validated by `contracts/workflow.schema.json`: stages, roles, allowed statuses, transitions, guards, per-stage `default_level`, `model`, `effort`, `critic`, and `prompt_hint`.
- **Content (`.agentink/spec-flow.yaml`)** — strictly validated YAML (unknown keys, duplicate stages, and unknown stage IDs fail loud; folded blocks `>` and quoted commas are supported) holding overview, team rules, practices, and per-stage prompts, `session_instructions`, nested per-level `model_matrix` (`light`/`medium`/`high`), clarify guidance, critic checklists, and deliverables. `docs/specs/*.md`, `scripts/flow.sh`, and `references/*.md` stay in their canonical locations (ADR 0077).
- **Migrating existing projects (`agentink-cli spec migrate`)** — run `agentink-cli spec migrate [--dir .] [--dry-run]` to extract declarative stage rules, `## Session` instructions, and per-level model tiers from local `.agents/skills/spec-flow/` into `.agentink/workflow.json` + `.agentink/spec-flow.yaml` while preserving `checks`, `transitions`, `docs/specs/`, and `flow.sh`.
- **Non-destructive sync & self-sync protection** — `agentink-cli spec sync` (and UI **Sync Skills**) preserves canonical `## Session` sections on stock commands, uses sentinel markers for idempotent `SKILL.md` banners, fails loud on malformed `.agentink/` files (never silently falling back to stock), and refuses project-scoped sync onto any repository containing `skills_embed.go` (`ErrSelfSyncProtected`) so the canonical embedded skills tree cannot be self-clobbered (pass `--stock` only when you explicitly want the built-in stock files).
- **Quest Board mission overlay** — spec frontmatter `status:` remains `todo`/`doing`/`blocked`/`done`; active, pre-clarifying, prepared, blocked, and scheduled (`not_before`) missions render on Quest Board spec cards and `agentink-cli spec ls` via backend `SpecSummary.MissionOverlay` (ADR 0077).
- **Profile binding** — set a default workflow preset per CLI profile (`agy`, `claude`, custom) in **Profile → CLI Profiles & Hub** (`steward.json` `profile_workflows`).
- **Agent Transform Guide** — in **Quest Board → Workflow Studio → Agent Transform**, copy a ready-to-paste prompt for Claude Code, Antigravity CLI, or Codex to convert any existing workflow or spec format into AgentInk's `.agentink/workflow.json` + `.agentink/spec-flow.yaml`. Applying a preset in Workflow Studio preserves existing project `checks` and valid `transitions`, and JSON-only saves never materialize synthesized `.agentink/spec-flow.yaml`.
