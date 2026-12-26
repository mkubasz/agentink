---
status: accepted
date: 2026-12-26
---

# 0052 — Contexts are modules that own their transport; `internal/app` only composes them

- **Spec:** [INK-53](../specs/archive/INK-53-modular-hub-and-event-contracts.md) · **Builds on:** [ADR 0001](0001-bounded-contexts-events-and-vertical-slices.md), [ADR 0002](0002-monorepo-layout.md)

## Context
ADR 0001 gives each context a `domain` and vertical slices, and `internal/arch` keeps their imports clean.
The composition root has outgrown that picture: `internal/app` holds about 6,700 lines, 122 methods on
`*App` and a struct with dozens of handlers; routes are registered in 11 of its files. `agents/domain` is a
single package of about 10,800 lines, and one file, `platform/api/types.go`, defines the JSON views of every
context. Each new feature touches the same three places, and a route test needs the whole `App`. Go
practice points the other way: small packages, interfaces declared by the consumer, constructors that take
interfaces and return structs, and a `main` that wires.

## Decision
1. **A context is a module.** Each `internal/<context>` exposes one type (`Module`) built by
   `New(Deps)`, with `RegisterRoutes(*http.ServeMux)`, `RegisterReactions(*bus.Bus)` and `Close(ctx) error`.
   `Deps` lists what the module needs as small interfaces. `internal/platform/module` holds only the shared
   shape (a lifecycle contract and the registration helpers), no context logic.
2. **`internal/app` is the composition root and nothing else.** It builds platform pieces, builds modules in
   dependency order, calls their registration methods and drains them in reverse order on `Close`. It has no
   route handlers and no use-case methods; the 122 methods move into slices or module methods.
3. **Transport belongs to the context.** HTTP handlers live in `internal/<context>/transport/http`. A handler
   decodes the request, calls a slice through an interface the package declares, and encodes the result.
   No handler imports `internal/app` or another context. `internal/web` keeps the static panel and the top
   router.
4. **Interfaces at the consumer.** A package declares the few methods it calls; implementations satisfy them
   implicitly. A producing package does not export an interface just to be mocked.
5. **Split by responsibility, not by size.** `agents/domain` becomes `mission`, `runtime`, `review`,
   `worktree`, `activity` and `profiles`, each importing only the platform and the shared value types; the
   `Runtime` interface stays in `runtime`. `daemon` becomes `link`, `spool`, `ledger`, `missions`,
   `questions`. `platform/api` keeps envelopes, errors and shared value types; each context owns its views.
6. **No behaviour change.** Every phase of INK-53 up to the event work is a move or a seam, held by a golden
   table of routes and SSE types and by the existing tests.
7. **`internal/arch` enforces it.** New tests: no file outside `internal/app` imports `internal/app`; a
   transport package imports only its own context, the platform and the contracts; goroutines are started
   only in managed lifecycle units; no `context.Background()` in a handler.

## Alternatives
- **Keep `App` and add more files.** No migration cost, but the object keeps growing and routes stay coupled
  to it. Rejected.
- **One Go module per context.** Strong boundaries, but ADR 0002 keeps a single module and no `pkg/` until
  an external consumer exists; the extra build and release cost is not justified. Rejected for now.
- **A dependency injection framework (wire, fx).** Hides the order in generated code or reflection; explicit
  constructors are enough for about 20 modules. Rejected.
- **Microservices.** The hub is deliberately one process with one writer per data directory. Rejected.

## Consequences
- A route test builds one module with fakes instead of the whole `App`.
- A new context is added by writing a module and one line in the root; ADR 0035 (sandboxes) already has the shape.
- The move is large but mechanical; the golden tables make a regression visible at once.
- Transitional state: for some phases both styles coexist. `internal/arch` rules are added per context as it
  is converted, never as one big switch.
- Imports and some package names change; scripts, docs and `justfile` paths that name them are updated in the
  same commit.
