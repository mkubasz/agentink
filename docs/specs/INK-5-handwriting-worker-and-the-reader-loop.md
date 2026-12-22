---
id: INK-5
title: Handwriting worker and the reader loop
step: analyst
status: todo
mode: session
level: high
branch: main
repo: agentink
vault: Tickets/INK-5-handwriting-worker-and-the-reader-loop
created: 2026-12-22
updated: 2026-12-22
tags: [spec/INK-5, step/analyst, branch/main, status/todo]
---
<!-- spec-card -->

# INK-5 — Handwriting worker and the reader loop

## Summary
Answer a question by hand on the reader: AgentInk reads the owner's handwriting, asks again when it is
not sure, and passes the confirmed words on like an answer from the browser. This is the part of
[INK-1](archive/INK-1-agentink-foundation.md) that was never built, moved here by the owner on
2026-12-22; item 3 of the [plan](../plans/dogfooding-hub.md) has held its place since 2026-12-15.

## What
1. **The worker reads handwriting** (INK-1 4.1). `inkworker serve` behind
   [ADR 0007](../adr/0007-worker-as-a-local-service.md): find the page by its QR and corner marks, cut
   the answer zones, read the boxes, read the text with one real engine. Today `worker/` only checks
   contracts.
2. **Nothing uncertain becomes the owner's words** (4.2). Text below the confidence limit goes to a
   confirmation page first.
3. **Measured on the owner's readers** (3.3). The full loop on the Supernote Manta (WebDAV) and the
   Boox Tab X C (Syncthing), written to `docs/architecture/latency.md`. The owner starts it.
4. **Reading quality** (INK-1's gate): character error rate ≤ 0.15 on text and no wrong boxes on the
   owner's Polish samples. The limit was assumed; the owner sets it.
5. **The other page types** (1.4b, 6.1): `critique`, `stamp`, `brief`, `summary`, `inbox`,
   `escalation`, `proposals`, with `ink show` and `ink brief`.

## Open for the analyst
- Is all of it still wanted? Since INK-3 the owner answers in the browser.
- The engine: a local LightOCR ([ADR 0011](../adr/0011-standalone-hub-with-unbrainrot-integration-boundaries.md)
  names it as optional) or a paid model.
- Whether the hub should still turn `## Clarify` into questions and write answers into the spec file
  (5.2, 5.2b), and whether anybody needs the `herdr` and `headless` adapters (5.1). Agents use
  `ink ask` today.
- A parser that opens PDFs from a reader runs with the owner's rights: `docs/architecture/security.md`
  §6 leaves the sandbox to this work.

## Plan

## Log
- 2026-12-22 18:16 — spec opened from INK-1's close (owner, Inbox round `specs-porzadki-r1`: "A")
- 2026-12-22 18:16 — level high — INK-1's close: a new worker API, a model that may cost money, the owner's devices
