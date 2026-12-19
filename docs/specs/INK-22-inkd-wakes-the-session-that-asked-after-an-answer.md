---
id: INK-22
title: inkd wakes the session that asked after an answer
step: done
status: doing
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-22-inkd-wakes-the-session-that-asked-after-an-answer
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-22, step/done, branch/main, status/doing]
---
<!-- spec-card -->

# INK-22 — inkd wakes the session that asked after an answer

## Summary
Po zatwierdzeniu odpowiedzi w Inboxie inkd nie budzi sesji, która pytała: `rex send` kończy się `block target … not found`, choć panel żyje (18 i 19 grudnia 47 z 47 budzeń w agentink).

## Plan
**Delivers:** none · **Built by:** one implementer · **Extra file:** none · **ADR:** none

- [x] 1. fix: the wake names the pane's session, so rex finds a pane outside inkd's own session — proved by `go test ./internal/agents/deliveranswer/ -run '^TestDeliverAnswer_NamesTheSessionOfTheBlock$' -count=1`

| # | Behaviour | Where | Command | Result |
|---|---|---|---|---|
| G1 | an answer confirmed in the panel puts the wake-up line into a pane of another Rex session than inkd's, and the log says `AnswerDelivered`; the build before the fix says `DeliveryFailed` | local: throwaway inkd and a throwaway Rex session, nothing paid | `ink ask` from the pane, confirm over HTTP, `rex` reads the pane | ✅ 2026-12-19 21:39, both hubs started with `REX_BLOCK` = a live pane of another session; the question carried the target pane's `REX_BLOCK`, sent from this session's shell. Before (`b397df3`): `DeliveryFailed`, `block target … not found`, pane empty. After (tree `56eda05`, the code of `1bc3810`): `AnswerDelivered`, the pane shows the wake line and the Enter; no answer word in it |

## Log
- 2026-12-19 21:34 — spec opened on `main`, from INK-17's post-mortem (owner, PM 1 A)
- 2026-12-19 21:34 — level light — spec: one function with a known cause, no tripwire
- 2026-12-19 21:34 — fix: entered at the developer
- 2026-12-19 21:34 — build started
- 2026-12-19 21:40 — developer done: 1bc3810 fix(agents): name the pane's session when inkd wakes an agent
- 2026-12-19 21:41 — qa done: gate green
