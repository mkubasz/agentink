---
status: proposed
date: 2026-12-24
---

# 0500 — Move every Go module to Go 1.28 in one step, after 1.28.0 and a compatible golangci-lint

## Context
The repository pins Go 1.27.5 in three modules (`go.mod`, `desktop/wails/go.mod`, `e2e/hostprobe/go.mod`), in
`mise.toml`, in the CI image (`gitlab-ci.yaml`, `golang:1.27.5-bookworm`) and in the hub image
(`deploy/container/Dockerfile`, `ARG GO_VERSION`). The owner asked to prepare a move to Go 1.28.

As of 2026-12-24 Go 1.28 is **not released**: go.dev carries draft release notes ("expected to be released in
February 2027") and the newest build is `go1.28rc1`. The study in
[`docs/research/go-1-28-migration.md`](../research/go-1-28-migration.md) ran the whole tree on `go1.28rc1`:
build, `go test ./...`, `go test -race` on the concurrency-heavy packages, the e2e build tag, `go mod tidy` and
the other two modules all pass, also with the language version raised to 1.28. Three things do not:

1. **golangci-lint.** Go 1.28 makes the compiler's export data internal. golangci-lint v2.16.0 (our pin in
   `justfile` `go-tools`) reports `typecheck` errors on every package, even when rebuilt with go1.28rc1, and
   refuses `go 1.28` outright when built with go1.27. Rebuilt with go1.28rc1 **and** `golang.org/x/tools`
   v0.54.0 it reports 0 issues. Upstream tracks this in golangci-lint issue #6964 and says release binaries stay
   on go1.27 until go1.28 is GA. `just lint`, and so `just gate`, cannot pass on 1.28 before that release.
2. **`go vet` `scannererr`.** A new analyzer flags `bufio.Scanner` loops without a final `Err()`: five SSE
   readers in `internal/app` tests (not yet fixed; this ADR is a draft without implementation) and `desktop/wails/cmd/agentink/hub_linux.go:66`.
3. **Behaviour defaults that switch on with the `go 1.28` line**: TLS clients check a local UPKI revocation
   cache, and `ProxyFromEnvironment` prefers lower-case proxy variables. Both reach only
   `internal/steward/domain/openai_provider.go`, which uses `http.DefaultTransport`.

## Decision
- **Wait for `go1.28.0`.** Never commit an RC to a `go` line or an image tag. Until then the study is kept
  reproducible (the research note lists the commands) and can be rerun on each new RC.
- **One commit moves every pin together**: the three `go` lines to `go 1.28.0`, `mise.toml`, the CI image tag,
  the Dockerfile `GO_VERSION`, and the docs that name the version (`README.md`,
  `docs/architecture/desktop-requirements.md`). The `go` line never runs ahead of the CI image, because a newer
  `go` line makes a `GOTOOLCHAIN=local` build fail and an `auto` build download a toolchain at build time.
- **No `toolchain` line** in any `go.mod`; the version comes from mise locally and from the image in CI, as
  today.
- **The golangci-lint pin moves first, in the same commit or before it**: to the first golangci-lint release
  built with go1.28 whose `x/tools` reads the new export data (v0.54.0 or later), and the other `.bin/go-tools`
  binaries (gopls, dlv, benchstat) are rebuilt with go1.28 (`just go-tools`, ADR 0040). If no such
  golangci-lint release exists when 1.28.0 ships, the migration waits; we do not ship a self-built linter or
  switch the gate off.
- **Fix the vet findings in code**, not by disabling the analyzer: the Wails `scannererr` site is already fixed on the Wails 3.2 branch, the test sites with the migration.
- **Accept the new 1.28 defaults** (UPKI revocation, proxy precedence, the new `net/http` connection pool)
  without `GODEBUG` overrides. The release notes name the escape hatches (`tlsupki=0`) if a field problem
  appears; any override is a new decision recorded in this ADR's successor.
- **Do not take `go fix` rewrites in the migration commit.** In particular, never apply the 1.27 `omitzero`
  rewrite (it deletes `omitempty`, which `encoding/json/v2` reads; 1.28 removed that fixer). The ~50-file
  modernise diff is a separate, optional change.

Alternatives considered: bump now to `go1.28rc1` (puts a pre-release in CI and in the hub image and breaks
`just lint`); bump only the root module (the three modules share mise, CI and the Dockerfile, and a split
leaves `desktop/wails` on an older language than its sidecar); build golangci-lint ourselves against `x/tools`
v0.54.0 (works today, but makes the gate depend on a private build that upstream does not support); add a
`toolchain go1.28.0` line and keep `go 1.27.5` (hides the version from mise and CI and downloads toolchains
silently).

## Consequences
- The migration is one small mechanical commit plus the Wails vet fix, ready as soon as 1.28.0 and a matching
  golangci-lint exist; the study shows no language or library change breaking this code.
- Until then development stays on 1.27.5; the pin test for the upload limit and the `scannererr` test fixes (described in the research note) are to be added with the migration; nothing is implemented yet.
- A developer who runs a second Go next to mise must override `GOROOT`, because mise exports it.
- Outbound HTTPS from the OpenAI-compatible provider gains revocation checks once a UPKI cache is installed on
  the host; without one nothing changes.
- Go 1.28 is the last release for macOS 13; macOS release builds on Go 1.29 and later need macOS 14.
