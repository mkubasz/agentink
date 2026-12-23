---
id: INK-15
title: Pi agent chat shows thinking and no duplicate messages
step: developer
status: blocked
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-15-pi-agent-chat-shows-thinking-and-no-duplicate-messages
created: 2026-12-18
updated: 2026-12-22
tags: [spec/INK-15, step/developer, branch/main, status/blocked]
---
<!-- spec-card -->

# INK-15 — Pi agent chat shows thinking and no duplicate messages

## Summary
Mission Chat for a pi run shows every prompt (and every tool record) twice and none of the agent's thinking or intermediate replies.

## Plan

**Delivers:** none · **Built by:** one implementer · **Extra file:** none · **ADR:** none

Cause: a managed launch injects the hooks (`--settings` / `--extension`) while the same hooks are also installed globally (`agentink-cli hook install`), so each event reaches agentink-service twice; the pi extension's guard sits on the per-extension `pi.events`, so it does not stop the second copy. The pi hook reports only the final reply at `agent_settled`.

- [x] 1. fix: duplicated activity records — proved by `TestHandleDropsDuplicateHookDelivery` and `TestPiHookExtensionExecutesAndDeduplicatesInNode` (two copies, one reports)
- [x] 2. fix: pi chat shows no thinking or intermediate replies — proved by `TestHookPiEventsBuildTimelineAndAutoRegister`, `TestPiHookExtensionExecutesAndDeduplicatesInNode` and `TestHandleRead_ChatShowsMessagesAndThinking`

| Gate | Where | Expect | Result |
|---|---|---|---|
| G1 | Mission panel → Chat, a new pi mission | one prompt row, thinking + agent messages visible | — run 2026-12-22, mission `01MAFBXY5RJHBFE846V1WMGXTP`: one prompt row, but the model answered 429, so no thinking and no message to look at; run again when the quota is back |

## Log
- 2026-12-18 22:04 — spec opened on `main`
- 2026-12-18 22:04 — level light — spec: fix without tripwire
- 2026-12-18 22:04 — fix: entered at the developer
- 2026-12-18 22:13 — fix built: hub dedupe + pi guard on globalThis + thinking/assistant_message records; tests green; global pi hook updated; G1 waits for inkd restart
- 2026-12-18 22:14 — inkd 298c311 live: mission 01MA5FC4 tool records after restart 1x each (before: 94/94 doubled); G1 pi mission pending
- 2026-12-22 18:16 — owner (Inbox, `specs-porzadki-r1`): "B" — run a short pi mission first, then close
- 2026-12-22 18:16 — G1 blocked: pi mission `01MAFBXY5RJHBFE846V1WMGXTP` got 429, the monthly Google AI Ultra allowance for third-party apps is used up; all pi models here use that account. Seen: `session_start`, `prompt` and `turn_end` once each. Also seen: the timeline shows no error, only an empty turn
