---
id: INK-500
title: Migrate every Go module to Go 1.28
step: architect
status: todo
mode: session
level: medium
branch: develop
repo: agentink
created: 2026-12-24
updated: 2026-12-24
tags: [spec/INK-500, area/platform, area/tooling]
---
<!-- spec-card -->

# INK-500 — Migrate every Go module to Go 1.28

## Summary
Move the root module, `desktop/wails` and `e2e/hostprobe`, and every toolchain pin (mise, CI image, hub
Dockerfile, `.bin/go-tools`), from Go 1.27.5 to Go 1.28.0 in one step. **Go 1.28 is not released yet**
(draft notes, expected February 2027); the study ran the tree on `go1.28rc1` and found no language or library
break, one tooling blocker (golangci-lint cannot read the new export data before a go1.28-built release) and
six new `go vet` findings. Evidence: [`go-1-28-migration.md`](../research/go-1-28-migration.md). Decision:
[ADR 0500](../adr/0500-go-1-28-toolchain-migration.md). Builds on
[ADR 0040](../adr/0040-local-go-quality-tools.md) (pinned `.bin/go-tools`) and
[ADR 0012](../adr/0012-browser-hub-domain-duckdb-index-and-direct-answers.md) (cgo for DuckDB).

## Why
The owner wants the repository on the newest Go. Staying a release behind costs build speed (1.28 promises
faster builds and smaller caches, which matter for parallel mission worktrees), security defaults (post-quantum
TLS, UPKI revocation) and the new `go vet` checks. Doing the bump blind would break `just gate` on the linter
and could put a release candidate into CI and the hub image, so the move needs a study first and a plan that
waits for the right moment.

## What
1. **Study (done; this spec is a draft with no implementation).** The research note: the real state of Go 1.28, every 1.28
   change checked against this code with file references, and the results of build, vet, test, race, lint and
   the other modules on `go1.28rc1`.
2. **Pre-migration fixes that pass on both toolchains (not applied; the owner kept this spec a draft without
   implementation).** The five `scannererr` findings in `internal/app` tests; a pin test for the attachment upload limit
   (`internal/app/attachments_limit_test.go`), because 1.28 rewrites form parsing and the handler matches the
   `MaxBytesReader` error by text.
3. **The bump (waits for 1.28.0).** `go 1.28.0` in the three `go.mod` files; `mise.toml`; `gitlab-ci.yaml`
   image `golang:1.28.0-bookworm`; `deploy/container/Dockerfile` `ARG GO_VERSION=1.28.0`; `README.md` and
   `docs/architecture/desktop-requirements.md`. No `toolchain` line.
4. **Tooling.** `justfile` `go-tools`: golangci-lint to the first release built with go1.28 whose
   `golang.org/x/tools` is v0.54.0 or later; rebuild gopls, dlv and benchstat with go1.28 and move their pins
   if their release notes require it.
5. **Wails.** The `scannererr` finding at `desktop/wails/cmd/agentink/hub_linux.go:66` is fixed on the Wails 3.2
   branch (INK-51): the scanner's error is logged after the loop.
6. **Defaults accepted.** UPKI revocation checks, lower-case proxy precedence and the new `net/http` pool
   apply from the `go 1.28` line; no `GODEBUG` override.

## Out of scope
Adopting new 1.28 features (inferred composite literals, `sync.Counter`, `simd`, `maps.Grow`, the `net/http`
form limits, `synctest.Subtest`, Landlock in `SysProcAttr` for INK-50 sandboxes); the ~50-file `go fix`
modernise diff; `GOEXPERIMENT=vetfiles` or `cgobindings`; `GORESTRICTEDBUILD`; a pprof `procmem` endpoint in
`agentink-service`; Rust, Python and Node toolchains; benchmarks of the build-speed claim beyond the note's
two-run sample.

## Clarify
One round, recommended answer first. Not answered yet; the plan proceeds with the recommended answers.

1. **When do we bump?**
   a. (Recommended) After `go1.28.0` is released and a golangci-lint release built with go1.28 exists; both
      are prerequisites, checked in Phase 1.
   b. At `go1.28.0`, with a self-built golangci-lint (v2.16.0 + `x/tools` v0.54.0, which the study shows
      works) until upstream releases.
   c. Now, on `go1.28rc1`, in a branch that is not merged until GA.
2. **Which `go` line?**
   a. (Recommended) `go 1.28.0` in all three modules, no `toolchain` line.
   b. `go 1.28.0` only in the root module; `desktop/wails` and `e2e/hostprobe` stay on 1.27.5 until they need it.
3. **New TLS and proxy defaults for the OpenAI-compatible provider?**
   a. (Recommended) Accept them (UPKI revocation on, lower-case proxy variables win).
   b. Keep 1.27 behaviour with `GODEBUG=tlsupki=0` until a later decision.
4. **The `go fix` modernise diff (~50 files)?**
   a. (Recommended) Separate spec after the bump, reviewed fixer by fixer; never the 1.27 `omitzero` rewrite.
   b. Apply it in the migration commit.

## Plan
0. **Study (this draft).** Research note, this spec, ADR 0500 and its row in `docs/adr/README.md`. The
   `scannererr` test fixes and the attachment-limit pin test described in the research note are not applied. No architecture note
   changes: the bump changes no context, port or event. Proof: `just gate` green on 1.27.5; the same `go vet`,
   `go test` and lint commands green on `go1.28rc1` (research note §3).
1. **Readiness check (when go1.28.0 ships).** Confirm `go1.28.0` on go.dev/dl, the `golang:1.28.0-bookworm`
   image, and a golangci-lint release built with go1.28 (issue #6964 closed). Rerun the research note's §3
   table on 1.28.0 and update it. If any row turns red, stop and amend ADR 0500.
2. **Tool pins.** Bump golangci-lint (and gopls, dlv, benchstat if needed) in `justfile` `go-tools`; run
   `just go-tools` with Go 1.28.0 so `.bin/go-tools` is rebuilt; `just lint` must report 0 issues on the
   unchanged code.
3. **The bump, one commit.** `go 1.28.0` in `go.mod`, `desktop/wails/go.mod`, `e2e/hostprobe/go.mod`;
   `go mod tidy` in each (expect no diff); `mise.toml`; `gitlab-ci.yaml` image; `deploy/container/Dockerfile`
   `GO_VERSION`; `README.md:25` and `docs/architecture/desktop-requirements.md:46`; mention the change in
   `docs/research/agentink_stos_i_zaleznosci.md`. The Wails `scannererr` fix is already on the Wails 3.2 branch.
4. **Verification.** `just gate`, `just race`, `just audit` (`go vet` with the new analyzers), `just e2e`;
   `go build`, `go vet`, `go test` in `desktop/wails` and `e2e/hostprobe`; `docker build -f
   deploy/container/Dockerfile .`; the CI pipeline on the branch (Linux desktop bundle); a Tauri build
   (`desktop/tauri/build.rs` builds the Go sidecars with `CGO_ENABLED=1`). Restart `agentink-service` and check
   `agentink-cli status --json` reports the new build.
5. **Close.** ADR 0500 to accepted; this spec to done with the record of what printed.

## Gate rows
| Proof | Where |
|---|---|
| Whole tree builds and tests on the new toolchain | `go build ./...`, `go test ./... -count=1` on 1.28.0 (rc1: pass, 75 packages) |
| Language 1.28 accepted by all code | build and test with `go 1.28.0` in every `go.mod` (rc1 with `go 1.28rc1`: pass) |
| No races introduced by the runtime/`net/http` changes | `just race` (rc1: 37 concurrency-heavy packages pass) |
| New vet analyzers clean | `just audit` in the root module and `go vet ./...` in `desktop/wails` |
| Lint policy unchanged and green | `just lint` with the go1.28-built golangci-lint (rc1 + `x/tools` v0.54.0: 0 issues) |
| Upload limit still answers 413 | `TestApp_AttachmentUploadOverBodyLimitIs413` |
| CI image and hub image build | GitLab pipeline; `docker build -f deploy/container/Dockerfile .` |
| End-to-end loop | `just e2e` |

## Log
- 2026-12-24 — opened from the owner's request: study the Go 1.28 migration in its own worktree with tests,
  a spec and an ADR. Go 1.28 is unreleased; tested `go1.28rc1`. Build, tests, race, e2e build tag and the
  other modules pass; golangci-lint v2.16.0 cannot read 1.28 export data (works rebuilt with `x/tools`
  v0.54.0); six new `scannererr` vet findings. ADR 0500 drafted, Clarify unanswered.
- 2026-12-24 — the owner kept it as a draft, spec and ADR only, with no implementation; the test edits the study
  made were reverted. The Wails `scannererr` site was fixed on the Wails 3.2 branch.
