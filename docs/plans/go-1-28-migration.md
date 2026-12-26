# Go 1.28 migration — study and evidence (INK-500)

Date: 2026-12-24. Spec: [INK-500](../specs/INK-500-go-1-28-migration.md).
Decision: [ADR 0500](../adr/0500-go-1-28-toolchain-migration.md).

## 1. State of Go 1.28 today

- **Go 1.28 is not released.** <https://go.dev/doc/go1.28> is headed
  "DRAFT RELEASE NOTES — Go 1.28 is not yet released … expected to be released
  in February 2027".
- The newest Go 1.28 build is **`go1.28rc1`** (the first entry of
  `https://go.dev/dl/?mode=json&include=all`; there is no rc2 or 1.28.0).
  The newest stable release is `go1.27.5`, the version this repository pins.
- `mise ls-remote go` ends at `1.27.5` (mise lists no release candidates).
- Everything below was tested with **`go version go1.28rc1 linux/amd64`**,
  downloaded from go.dev into a session scratch directory and checked against
  the sha256 that go.dev publishes
  (`5c92e3a1f302de11de60a77b8ce7947f5ac9af3b9b42902b105ea480ccc62665`), never
  installed globally.

The only sources used are the draft release notes, go.dev/dl, and the
golangci-lint repository (issue #6964 and draft PR #6965, "go1.28 support").
The release notes are a draft: items can still change before 1.28.0.

## 2. How it was tested

| Run | Toolchain | Language version (`go` line) | How |
|---|---|---|---|
| Baseline | go1.27.5 (mise) | 1.27.5 | worktree as is |
| A | go1.28rc1 | 1.27.5 | worktree as is, `GOTOOLCHAIN=local` |
| B | go1.28rc1 | 1.28rc1 | `GOFLAGS=-modfile=<copy of go.mod with go 1.28rc1>` |
| Lint | go1.28rc1 | 1.28rc1 | temporary `go 1.28rc1` edit of `go.mod`, restored at once (`git diff go.mod` empty) |

Harness traps worth knowing for the real migration:

- **mise exports `GOROOT`** (`/home/…/mise/installs/go/1.27.5`) and `GOBIN`.
  A second toolchain on `PATH` then runs the 1.27.5 compiler and fails with
  `flag provided but not defined: -exportpipe`. Unset or override `GOROOT`
  whenever a toolchain other than mise's is used.
- A `go` line of `go 1.28` means 1.28.0, which `go1.28rc1` refuses under
  `GOTOOLCHAIN=local`. Testing an RC needs `go 1.28rc1`; the real bump
  writes `go 1.28.0` only after the release.
- golangci-lint ignores `-modfile` (its `go list` call fails with
  `build flag -modfile only valid when using modules`), so the lint runs need
  a real, temporary edit of `go.mod`.

## 3. Results

| Check | Baseline 1.27.5 | A: rc1, go 1.27.5 | B: rc1, go 1.28rc1 |
|---|---|---|---|
| `go build ./...` | pass | pass | pass |
| `go vet ./...` | pass | **fail: 5 × `scannererr`** in `internal/app` tests (fixed, see §5) | pass (after the fix) |
| `go test ./... -count=1` | pass, 75 packages | pass, 75 packages | pass, 75 packages |
| `go test -race` on `internal/platform/...`, `internal/agents/...`, `internal/steward/...`, `internal/daemon/...`, `internal/hosts/...`, `cmd/...` | not rerun | not run | pass, 37 packages, 188 s |
| `go vet -tags e2e ./e2e/...` and compiling the e2e tests | pass | not run | pass |
| `go mod tidy -diff` | not run | not run | no diff |
| `desktop/wails`: build, test | pass | not run | pass |
| `desktop/wails`: `go vet` | pass | not run | **fail: 1 × `scannererr`** in `desktop/wails/cmd/agentink/hub_linux.go:66` (production code, left alone, see §5) |
| `e2e/hostprobe`: build, vet | pass | not run | pass |
| golangci-lint v2.16.0 as pinned (built with go1.27.5) | 0 issues | **typecheck errors**: `could not load export data: cannot import "internal/goarch" (unstable iexport format version 6 …), export data is newer version - update tool` | **refused**: `the Go language version (go1.27) used to build golangci-lint is lower than the targeted Go version (1.28rc1)` |
| golangci-lint v2.16.0 rebuilt with go1.28rc1 | — | same export-data typecheck errors | same export-data typecheck errors |
| golangci-lint v2.16.0 rebuilt with go1.28rc1 **and `golang.org/x/tools` v0.54.0** | — | 0 issues | **0 issues**, also `--build-tags e2e ./e2e/...` |
| `golangci-lint fmt --diff` (gofumpt, goimports via golangci) | clean | — | clean |
| gopls v0.25.0, Delve v1.28.0 (`.bin/go-tools`, built with 1.27.5) | — | `gopls check` on a sample package: no diagnostics; `dlv test ./internal/platform/textclip`: PASS | — |
| Cold `go build ./...` (empty `GOCACHE`), two runs each | 33.2 s, 49.0 s | — | 44.9 s, 45.1 s |
| `agentink-service` binary size | 134,006,976 B | — | 134,589,680 B (+0.4 %) |

The cold builds are too noisy on this machine to support the "about 20 %
faster" claim of the release notes either way. The build is dominated by cgo
(DuckDB). A real measurement needs `just bench`-style repetitions and
`benchstat`; it is not a migration criterion.

## 4. What 1.28 changes, and whether this repository is affected

"Affected" means the code or tooling behaves differently, not merely that a
package is imported.

| Area | Change in 1.28 (draft notes) | This repository | Affected? |
|---|---|---|---|
| Language | Composite literal type may be omitted when inferable | Optional; no code uses it | No (opportunity only) |
| Language | `string(x)` with a non-byte/rune integer is a compile error at `go 1.28` | Build at `go 1.28rc1` passes; vet's `stringintconv` already guarded this | No |
| Compiler | Generic type aliases need `go 1.24`+ | All modules declare `go 1.27.5` | No |
| Compiler / reflect | Conversions of types holding `runtime/cgo.Incomplete` to interface are rejected; reflect copies panic | Only cgo file: `desktop/wails/cmd/agentink/webkit_linux.go`; Wails builds and tests pass | No (verified) |
| Export data | Compiler export data format is now internal; `gcexportdata` cannot read it | Breaks every golangci-lint build with `x/tools` < v0.54.0, including the pinned v2.16.0 (`justfile` `go-tools` recipe) | **Yes — blocker for `just lint`** |
| `go vet` | New `scannererr` analyzer (missing `Scanner.Err()` after a `Scan` loop) | 5 test files in `internal/app`; `desktop/wails/cmd/agentink/hub_linux.go:66`. The 8 production `bufio.Scanner` loops in the root module (`cmd/agentink-cli/mcp.go`, `internal/steward/domain`, `internal/platform/activitylog`, `internal/knowledge/domain`) already check `Err()` | **Yes** (fixed in tests; Wails open) |
| `go vet` | New `sqlrowserr` analyzer (`rows.Err()` after `rows.Next` loops) | 18 loops in `internal/platform/duckindex/*`; vet passes, so all check `Err()` | No (verified) |
| `go vet` | `printf` reports `%d` on pointers/channels | vet passes | No |
| `go fix` | New `importcomment`, `reflecttypeassert`, `slicesclip`, `stringintconv`; **`omitzero` removed** because it deletes `omitempty` tags that `encoding/json/v2` reads | `go fix -diff ./...` proposes 50 files on both toolchains (pre-existing modernisations). With 1.27.5 it would also drop `omitempty` from `internal/platform/specguard/plan.go:41` (`Progress`) — exactly the rewrite 1.28 withdrew. With 1.28 it adds `bytes.CutLast` in `internal/daemon/program.go` | Advisory: do not apply 1.27's `omitzero` rewrite; the modernise diff is a separate change |
| `go fmt` / `go doc` | No longer rewrite ASCII `''`/` `` ` quotes to smart quotes in doc comments | `golangci-lint fmt --diff` is clean | No |
| `go` command | sum.golang.org verification now needs an ML-DSA-44 signature as well | No `GOSUMDB`/`GONOSUMDB`/`GOPRIVATE` settings in the repo, CI or Dockerfile; module downloads through sum.golang.org worked with rc1 (one transient `stream error … INTERNAL_ERROR` from sum.golang.org, gone on retry) | No; watch CI behind proxies |
| `go` command | Build cache trims on size growth and on a nearly full disk (Linux) | Helps CI runners and mission worktrees; no settings needed | No (benefit) |
| `go` command | `GOFIPS140=certified` selects module v1.26.0; new `GOAMD64=local`; `GORESTRICTEDBUILD=1` | Not used | No |
| Cgo | Experimental `GOEXPERIMENT=cgobindings`; `runtime/cgo` builds without a C toolchain | DuckDB (ADR 0012) still needs a C/C++ toolchain; `CGO_ENABLED=1` stays in CI, Dockerfile, `desktop/tauri/build.rs` | No |
| Runtime | New `procmem` profile in `runtime/pprof` and `net/http/pprof` | No pprof endpoint in `agentink-service` (ADR 0040 keeps profiling in tooling) | No (useful for `just` profiling recipes) |
| `log/slog` | `Handler.WithGroup("")` no longer inserts an empty group, including in `MultiHandler` | No `WithGroup` calls; `internal/platform/config/validate.go` uses plain text/JSON handlers; the test handler in `internal/daemon/daemon_test.go:536` ignores groups | No |
| `net/http` | `Transport` connection pool rewritten; limits apply to HTTP/1+HTTP/2 together; dials coalesce under HTTP/2 | Unix-socket client `internal/platform/client/client.go` shares one `Transport` between request and SSE stream clients; tests pass | Low; covered by tests, watch SSE under load |
| `net/http` | `ProxyFromEnvironment` prefers lower-case `http_proxy`/`https_proxy`/`no_proxy` when both cases differ | Only `internal/steward/domain/openai_provider.go:43` uses `DefaultTransport` (zero `http.Client`). `client.go` and `scout/manage/sandbox_runner.go` set no proxy | **Yes, behavioural** for the OpenAI-compatible provider when both spellings are set |
| `net/http` | `Transport.CancelRequest` is a no-op | Not used | No |
| `net/http` | `Server.QueryLimits`, `PostFormLimits`, `MultipartFormLimits`, `DisableImplicitMultipartForm`; `Request.ParseMultipartFormWithLimits` | `internal/app/attachments.go` uses `MaxBytesReader` + `ParseMultipartForm` and maps the error to 413 by its text. Still works on rc1; pinned by a new test | No today (pinned); the limits are a later hardening option |
| `net/http` | HTTP/2 server parks idle serve goroutines | Hub SSE streams are mostly HTTP/1 over a socket | No (benefit if HTTP/2) |
| `crypto/tls` | Clients check certificates against a local UPKI revocation cache by default **for modules at `go 1.28`**; `signature_algorithms_cert` no longer sent | Outbound TLS: the OpenAI-compatible provider over `DefaultTransport`. Verification proceeds when no cache exists. gRPC host link uses `insecure.NewCredentials()` (`internal/platform/grpcapi/dial.go:30`) | Low; default on after the bump, `GODEBUG=tlsupki=0` exists |
| `crypto/ecdsa`, `crypto/x509` | Hash length checks; stricter parsing | Not used directly | No |
| `os/exec`, `syscall` | Linux `SysProcAttr` gains Landlock and `PR_SET_NO_NEW_PRIVS` fields | Process groups/sessions only (`Setsid`, `Setpgid`, `Pdeathsig`) in `internal/daemon/git.go`, `internal/platform/gitworktree`, `internal/steward/domain/process_unix.go`, `internal/hosts/relaybranch/git.go`, `desktop/wails/cmd/agentink/hub_linux.go` | No (Landlock is an idea for INK-50 sandboxes) |
| `embed`, `testing/fstest` | `ReadAt` returns `io.EOF` at/after the end | `embed.FS` and `fstest.MapFS` are used as `fs.FS` (`internal/web`, `internal/specflow/syncskills/overlay.go`); nothing calls `ReadAt` on them | No |
| `strconv` | `Unquote` of single-quoted rune literals with `\x`/octal escapes now returns UTF-8 | Three callers (`internal/specflow/domain/parser.go:224`, `internal/specflow/domain/workflowkit/content_yaml.go:468`, `internal/hosts/relaybranch/check.go:375`) unquote double-quoted strings only | No |
| `time` | `Parse` accepts numeric zone abbreviations like `+0530` with `MST` layouts | All 15 callers use `RFC3339`, `RFC3339Nano`, `DateOnly` or `api.HostTime` (literal `Z`), none with `MST` | No |
| `testing/synctest` | New `Subtest` helper | Three tests use `synctest` (`internal/agents/{recordchanges,reviewchanges,recordactivity}`); pass | No (opportunity) |
| `sync`, `maps`, `regexp`, `flag`, `net/url`, `simd` | New APIs (`sync.Counter`, `maps.Grow`, `Regexp.All*`, `FlagSet.All`, `url.MustParse`, portable SIMD) | Not needed by the migration | No (opportunities) |
| Ports | Go 1.28 is the last release for macOS 13 Ventura | macOS release builds (`justfile` `release-mac`) | Note for release builds |
| Bootstrap | Building Go itself needs Go 1.26+ | Binary toolchains only | No |

## 5. Code changes tried during the study (reverted; the owner kept the migration a draft)

- **`scannererr` findings in tests (fix tried, then reverted).** The five SSE readers in
  `internal/app/{activity_volume,app,hooks,orders_plans,steward_integration}_test.go`
  read until the test cancels the stream, so the final error is expected. Each
  now reads `_ = sc.Err()` after the loop with a comment. This passes `go vet`
  on both toolchains and golangci-lint v2.16.0 (0 issues).
- **Pin test tried, then reverted:** `internal/app/attachments_limit_test.go`
  (`TestApp_AttachmentUploadOverBodyLimitIs413`). A 21 MiB multipart upload
  must answer 413, because the handler recognises the `MaxBytesReader` error
  by its text and 1.28 rewrites form parsing. Passes on 1.27.5 and rc1.
- **Left alone:** `desktop/wails/cmd/agentink/hub_linux.go:66`. The scanner stops
  after the startup line and `io.Copy` drains the rest, so a read error ends
  in the 15 s startup timeout instead of a message. The fix is small
  (`scanner.Err()` joined into the timeout error), but it is production code
  in a module that another branch is upgrading (Wails 3.2). It belongs to that
  branch or the migration commit.

## 6. Pins that move with the bump

| File | Today |
|---|---|
| `go.mod` | `go 1.27.5` |
| `desktop/wails/go.mod` | `go 1.27.5` |
| `e2e/hostprobe/go.mod` | `go 1.27.5` |
| `mise.toml` | `go = "1.27.5"` ("keep in sync with go.mod") |
| `gitlab-ci.yaml` (included by `.gitlab-ci.yml`) | `image: golang:1.27.5-bookworm` |
| `deploy/container/Dockerfile` | `ARG GO_VERSION=1.27.5` |
| `justfile` `go-tools` | golangci-lint v2.16.0, gopls v0.25.0, dlv v1.28.0, benchstat (all must be rebuilt with the new toolchain) |
| `README.md:25`, `docs/architecture/desktop-requirements.md:46` | name Go 1.27.5 |

No module has a `toolchain` line. `sandboxes/scout-lab/Dockerfile` and
`deploy/encoder-inference/server/Dockerfile` do not build Go.
