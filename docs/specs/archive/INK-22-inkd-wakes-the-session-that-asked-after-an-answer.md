---
id: INK-22
title: agentink-service wakes the session that asked after an answer
step: done
status: done
mode: session
level: light
branch: main
repo: agentink
vault: Tickets/INK-22-agentink-service-wakes-the-session-that-asked-after-an-answer
created: 2026-12-19
updated: 2026-12-19
tags: [spec/INK-22, step/done, branch/main, status/done]
---
<!-- spec-card -->

# INK-22 — agentink-service wakes the session that asked after an answer

## Summary
Po zatwierdzeniu odpowiedzi w Inboxie agentink-service nie budził sesji, która pytała: `rex send` kończył się `block target … not found`, choć panel żył (18 i 19 grudnia 47 z 47 budzeń w agentink).
Gdy agentink-service sam działa w żywym panelu Rexa, Rex szuka `--block` tylko w sesji tego panelu. Budzenie podaje teraz także sesję.
Pełny identyfikator bloku zastępuje sesję; etykieta bloku bierze sesję, z którą przyszła.

## Shipped
- `1bc3810` fix(agents): name the pane's session when agentink-service wakes an agent
- Live after `agentink-service` is rebuilt and restarted.
- CI: not run, `main` not pushed. Local, the same code: `just gate`, `just race`, `just contracts`, `just e2e` rc 0, 21:40.

| Behaviour | Where | Command | Result |
|---|---|---|---|
| an answer confirmed in the panel puts the wake-up line into a pane of another Rex session than agentink-service's, and the log says `AnswerDelivered`; the build before the fix says `DeliveryFailed` | local: throwaway agentink-service and a throwaway Rex session, nothing paid | `agentink-cli ask` from the pane, confirm over HTTP, `rex` reads the pane | ✅ 2026-12-19 21:39, both hubs started with `REX_BLOCK` = a live pane of another session; the question carried the target pane's `REX_BLOCK`, sent from this session's shell. Before (`b397df3`): `DeliveryFailed`, `block target … not found`, pane empty. After (tree `56eda05`, the code of `1bc3810`): `AnswerDelivered`, the pane shows the wake line and the Enter; no answer word in it |

## Decisions
- D1 the wake's fix → its own small spec, `fix`, `light`, at once (owner, INK-17 PM 1 A, 2026-12-19)

## Open
- A failed wake is shown nowhere in the panel → INK-20
- ADR 0012 (line 48) gives the wake as `[--block|--session]`; both are sent now. The decision, ids only, is unchanged.

Working notes: `git show 4ebeb3a:docs/specs/INK-22-agentink-service-wakes-the-session-that-asked-after-an-answer.md` · vault `Tickets/INK-22-agentink-service-wakes-the-session-that-asked-after-an-answer/`

## Log
- 2026-12-19 21:34 — spec opened on `main`, from INK-17's post-mortem (owner, PM 1 A)
- 2026-12-19 21:34 — level light — spec: one function with a known cause, no tripwire
- 2026-12-19 21:34 — fix: entered at the developer
- 2026-12-19 21:34 — build started
- 2026-12-19 21:40 — developer done: 1bc3810 fix(agents): name the pane's session when agentink-service wakes an agent
- 2026-12-19 21:41 — qa done: gate green
- 2026-12-19 21:41 — closed
