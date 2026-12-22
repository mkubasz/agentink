# 0018 — Zarządca Włości (Estate Steward), provider-agnostic AI Providers, and shadcn-inspired UI primitives

- **Status:** proposed
- **Date:** 2026-12-16
- **Spec:** direct owner request (Inbox round `steward-r1`: `01M9ZQVXD3J2S74CANZ2FQ078P`, `01M9ZQWP8RBCBSZDW37E43679C`, `01M9ZQXJ5C65HHQASG7RYR81SA`, `01M9ZQYF3K4735V0ES9S38RVSQ`)

## Context

The owner requested an embedded UI agent inside AgentInk — **Zarządca Włości** (Estate Steward) — inspired by OTee's floating AI assistant, configurable inside an **AgentInk Profile**, capable of driving AgentInk's API through structured tools, and designed around lightweight, low-cost models.

Two architectural requirements shaped the design:

1. **Agnostic Agent & AI Providers**: the Steward agent loop must be decoupled from any specific vendor or transport. Out of the box it must support both **cheap local CLI providers** (Claude Code `haiku`, Antigravity/Google CLI `gemini-4-carbon-low`, Pi CLI, Codex CLI — each with its own isolated settings folder such as `~/.claude`, `~/.codex`) **and** **OpenAI-compatible HTTP API providers** (OpenRouter, Cloudflare Workers AI with `{account_id}` or custom Worker URL, Google Gemini API, OpenAI Nano, local LM Studio, and custom endpoints).
2. **Strict CSP & Zero-Build Web Panel**: `internal/web/` enforces `default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'` with zero npm build step and zero `innerHTML` (`ADR 0011`, `ADR 0012`, `DESIGN.md`). Therefore, LLM requests must be proxied by `agentink-service` rather than calling third-party hosts from the browser, keeping API keys strictly local on disk (`chmod 0600`).

## Decision

1. **New bounded context `internal/steward/` (ADR 0001)**:
   - `internal/steward/domain/provider.go`: defines the provider-agnostic `AIProvider` interface (`StreamChat`, `TestConnection`) emitting normalized `api.StewardStreamChunk` events (`text_delta`, `thinking_delta`, `tool_use_start`, `tool_use_end`, `done`, `error`).
   - `internal/steward/domain/cli_provider.go`: local CLI adapter supporting `claude`, `agy`, `pi`, `codex`, and generic dialects with per-provider config directories (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `PI_CODING_AGENT_DIR`, `ANTIGRAVITY_CONFIG_DIR`) and `--settings` files. Disables built-in CLI shell tools (`--tools ""` / `--disable-slash-commands`) and parses fenced ```` ```steward-tool ```` JSON blocks into normalized `tool_use_start` / `tool_use_end` events so the agent loop is identical across CLI and HTTP providers.
   - `internal/steward/domain/openai_provider.go`: zero-dependency `net/http` SSE client for OpenAI-compatible `/chat/completions`, including Cloudflare `{account_id}` URL expansion, OpenRouter headers, streamed `delta.tool_calls` assembly, and balanced-JSON argument salvage.
   - `internal/steward/domain/vault.go`: persists Steward profile and provider settings atomically in `<data>/steward.json` with `chmod 0600` (outside `events.jsonl`), masking API keys on all `GET` responses.
   - `internal/steward/chat/handler.go`: exposes `/v1/steward/config`, `/v1/steward/providers/{id}`, `/v1/steward/test`, and SSE `/v1/steward/chat` (clearing the 60s server write deadline for streaming), wrapped in `httpapi.LocalLaunchGuard` on TCP.

2. **Zero-build shadcn-inspired UI primitives & Steward Sheet (`internal/web/assets/`)**:
   - `ui-primitives.js`: composable zero-`innerHTML` primitives (`ShadBadge`, `ShadCard`, `ShadCollapsible`, `ShadSegmented`, `ShadAlert`) styled strictly with AgentInk's „Leśny zielnik” CSS tokens (Light + Evening Dark).
   - `steward-agent.js`: ReAct turn runner with `AttemptLedger` (blocks repeated refused calls and stops after 3 no-progress turns), `salvageFirstJsonObject`, write-batch failure halt, and `StewardPermissions` (`ask` vs `autonomous` with inline `Approve`, `Allow for chat`, `Deny`).
   - `steward-tools.js`: full AgentInk API toolkit (~31 tools covering read, UI navigation, specs, Inbox, missions, Scout expeditions, plus DuckDB text analytics over owner decision history via `analyze_decisions` and safe read-only SQL `query_decisions_sql` backed by `POST /v1/decisions/{analytics,query}` over `hub.duckdb`). Refuses to auto-answer `critical: true` Inbox questions, preserving `security.md` stamping rules.
   - `steward.js`: non-modal slide-over Sheet (`<dialog id="steward-sheet" popover="manual">`, `Cmd/Ctrl+.`) + top-bar **Profile** modal (`<dialog id="profile-dialog" closedby="any">`) with tabs for Steward settings, AI Providers (CLI + HTTP + custom), and Hub/CLI Profiles.

## Alternatives

- **Vendoring React + Tailwind + Radix shadcn/ui**: rejected by owner (`01M9ZQWP8RBCBSZDW37E43679C` choice A) — introduces an npm build step and ~400 KB binary overhead when composable vanilla ESM + CSS primitives satisfy strict CSP cleanly.
- **Direct browser-to-LLM fetches**: rejected — violates `connect-src 'self'` CSP and would expose API keys to browser storage.

## Consequences

- Zero new Go module dependencies; `bin/agentink-cli` stays decoupled from `internal/web` and DuckDB.
- Both local cheap CLI subscriptions (`claude haiku`, `agy gemini-4-carbon-low`) and cheap HTTP gateways (`OpenRouter`, `Cloudflare Workers AI`, `Gemini Flash-Lite`, `LM Studio`) work behind one uniform streaming & tool-calling contract.
- Zero-value `config.Config{}` in tests never invokes external CLIs or networks unless a test explicitly calls `/v1/steward/chat` or `/v1/steward/test`.
