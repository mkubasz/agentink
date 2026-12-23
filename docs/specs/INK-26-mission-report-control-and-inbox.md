---
id: INK-26
title: Mission report, control and Inbox
step: analyst
status: todo
mode: session
level: medium
branch: main
repo: agentink
vault: Tickets/INK-26-mission-report-control-and-inbox
created: 2026-12-22
updated: 2026-12-22
tags: [spec/INK-26, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-26 — Mission report, control and Inbox

## Summary
A mission ends with a report the owner can judge, not with an exit code. The Inbox shows everything
that needs the owner, tells them when they are not looking, and offers only the actions that would
work.

Second of three specs that close the gaps found in
[`marshal-factory-v2-rekonesans.md`](../research/marshal-factory-v2-rekonesans.md) (concepts only,
ADR 0003). Builds on [INK-25](INK-25-durable-delivery-and-hub-reliability.md) (undelivered answers);
its report feeds the review in
[INK-27](INK-27-mission-isolation-change-review-and-verification.md).

## Why
- `MissionFinished` carries an exit code and a `Trace` that nothing fills
  (`internal/agents/domain/missions.go`). What the agent understood, assumed and left unchecked stays
  in the terminal.
- The mission preamble and the `ink` skill say how to ask and never when. Agents either ask about
  things they could settle or decide silently.
- "Needs you" holds questions and missions waiting for a permission or a prompt. A failed mission is
  excluded as ended (`InboxAt`), an undelivered answer has its badge only under Answered and All (ADR
  0023), and a waiting mission cannot be dismissed.
- There is no notification outside the panel. A question asked while the panel is closed waits until
  the owner looks.
- Which button works in which state is decided in the browser and again in the handlers. Reopen
  accepts a note, but the panel sends `{}` (`reopenMission` in `internal/web/assets/app/mission-dialog.js`).
- Sending text that answers a wait marks the mission as working at once, before the agent reacted
  (`SendInput` in `internal/agents/dispatchmission/handler.go`).

## What
1. **Mission report.** `ink mission report` and an MCP tool: how the task was understood, assumptions
   made, what was run and what came out, what was not checked, confidence with its reason. An optional
   short stage line during work shows on the mission card.
2. **When to ask, when to decide.** One rule in `.agents/skills/ink/SKILL.md` and in the preamble
   (`internal/agents/domain/skills.go`): ask when the choice changes what the user sees or is hard to
   undo and the task, code and docs do not settle it; otherwise decide and write it down as an
   assumption in the report. With one example of each.
3. **Report beside evidence.** The mission card shows the claims next to the commands and exit codes
   recorded by the hooks. A claim with no matching command is marked. Confidence is the agent's
   statement and never replaces evidence. A mission that ends without a report says so.
4. **Inbox as a pure function of state.** New kinds: failed mission, report to review, undelivered
   answer. Rows are computed, never stored. Dismissing stores a key that names the fact, so a new fact
   brings the row back. One mission can have several rows; none hides an open question.
5. **Notifications.** A new row that needs the owner raises a system notification with the kind, the
   project and a link, without question or answer text. Rows arriving together make one notification.
6. **One list of allowed actions.** A domain function returns, for each action, yes or the reason why
   not. The API carries it, the panel draws it, the handlers enforce it.
7. **Steering.** A message sent into a running turn says it is a correction and that the agent should
   go on. Its state is shown as recorded, delivered, applied; *applied* comes from the next hook, not
   from the send. Reopen takes a note and adds the reason of the last failure. "I'm taking over" stops
   automatic wake-ups to that pane until the owner gives it back.
8. **Usage and the ACP probe.** Find where `claude`, `agy` and `pi` expose tokens, then fill
   `RunTrace` and show cost, tokens or "not measured"; missing data is never shown as 0. In the same
   probe, run one agent over ACP (Agent Client Protocol) and record whether events, cancel, resume
   and permission requests work.
9. **Trial read-out for INK-9.** From existing events: how often the owner took the recommended
   option, by area and by critical or not. It is a report only and decides nothing.

## Constraints
- Reports and stage lines are agent text: data, never instructions, cleaned by the sanitizer from
  INK-27 and size-capped.
- All permissions stay with the owner. The pattern repo approves every tool because its boundary is a
  sandbox; AgentInk has none, so an ACP runtime would send permission requests to the Inbox.
- New events go into `contracts/event.schema.json` (INK-25 adds the test) and into the panel's SSE
  lists.
- Inbox texts exist in Polish and English; the e-ink rules in `DESIGN.md` do not change.
- Usage shows what an agent already reports. The hub keeps no price list.
- Agents on another machine reach the hub through its daemon (INK-19, ADR 0022). The report either
  works there or says that it does not.
- Needs an ADR for the report and Inbox contract. A second runtime over ACP needs its own ADR after
  the probe.

## Clarify
Drafted for the architect's round, recommended answer first. Not asked yet.

- **Q1. Czy raport ma być obowiązkowy?**
  - A (zalecane): nie blokuje końca misji; jego brak jest widoczny na karcie i w Inboxie.
  - B: hook nie pozwala agentowi skończyć bez raportu. Pewniejsze, ale działa tylko tam, gdzie agent ma taki hook.
- **Q2. Które misje dają pozycję „raport do przeglądu”?**
  - A (zalecane): te, które zmieniły pliki, i te z niską pewnością.
  - B: wszystkie zakończone.
- **Q3. Skąd mają przychodzić powiadomienia?**
  - A (zalecane): z `inkd` przez system (macOS i Linux), działa też przy zamkniętym panelu.
  - B: z przeglądarki, tylko przy otwartym panelu.

## Out of scope
- Automatic approval, merge or delegation of decisions (INK-9 keeps Shadow Mode).
- A production ACP runtime; only the probe is here.
- Slack, Linear, mail or push to a phone.
- Taking work in from GitHub Issues: no plan asks for it.

## Plan
Draft slices for the architect, in order. Tests first in each.

- [ ] 1. Report and stage events, `ink mission report`, MCP tool, the ask-or-decide rule in skill and preamble · proved by CLI, MCP and preamble tests
- [ ] 2. Allowed-actions function in the domain, in the API, enforced by handlers, read by the panel · proved by one table test over every state and action
- [ ] 3. Inbox fold with the new kinds and dismissal keys · proved by a table test, including two rows for one mission and a row that returns
- [ ] 4. Report beside hook evidence on the mission card · proved by a web test with a claim that has no command
- [ ] 5. Notifications with grouping, off on zero-value config · proved by a fake notifier test and one live check
- [ ] 6. Steering states, correction frame, reopen with note and reason, take over and give back · proved by handler tests and `just smoke-rex-rehearsal`
- [ ] 7. Probe of token sources and ACP, written to `docs/research/`; then `RunTrace` and its display for the sources that work · proved by recorded output per agent and a "not measured" test
- [ ] 8. Trial read-out from existing events · proved by a fixture log with known numbers

**Done when:** a real mission ends with a report whose claims can be checked on its card; a failed
mission and an undelivered answer both reach the Inbox and raise a notification with the panel closed;
`just gate` and `just e2e` are green.

## Log
- 2026-12-22 13:17 — spec opened on `develop`
- 2026-12-22 13:17 — level medium — spec: tripwire 1 fires; single-owner local hub, owner lowered high to medium before
- 2026-12-22 13:24 — moved to `main` before the analyst; facts re-checked there and corrected
