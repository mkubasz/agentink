# Local Go quality workflow

Run `mise install` to install the pinned Go, `just`, Python, and `uv` versions
from `mise.toml`. Then run `just go-tools` (or `mise exec -- just go-tools`
without shell activation). It installs pinned Delve, gopls, benchstat, and
golangci-lint binaries into `.bin/go-tools/` without modifying the application
module. Point an editor that needs a fixed language server at `.bin/go-tools/gopls`.

- `just go-fmt internal/agents/domain/activity/activity_bench_test.go` formats selected
  files using the repository's gofumpt and goimports rules.
- `just go-fmt-check` reports formatting differences without rewriting files.
- `just go-diagnostics internal/agents/domain/activity/activity_bench_test.go` runs
  gopls diagnostics for that file.
- `just go-quality` runs the Go-only format/lint/test gate; `just gate` remains
  the broader repository gate. Use `just race` for concurrency changes.

## Measure and debug

`just go-bench` measures a state transition and a fold of 1,000 activity
records. These are pure Go benchmarks, not daemon, storage, or model
benchmarks. Override the package, benchmark regex, repeat count, and per-sample
duration as needed. Example A/B comparison (keep workload, compiler,
`GOMAXPROCS`, and machine conditions equivalent):

```sh
mkdir -p .data/go-quality
just go-bench > .data/go-quality/before.txt
# After changing code, rerun the same benchmark.
just go-bench > .data/go-quality/after.txt
just go-benchstat .data/go-quality/before.txt .data/go-quality/after.txt
```

`just go-profile` writes CPU and heap profiles plus the matching test binary
to `.data/go-quality/`. Inspect them with `just go-profile-top cpu` or
`just go-profile-top heap`. The profile recipe takes a package, benchmark
regex, and duration. Do not compare timings from profiled runs to the benchstat
baseline.

## Debug with Delve

Start with a focused test when it covers the behavior:

```sh
just -- go-debug-test ./internal/agents/domain/activity -- -test.run '^TestActivityStateDeciderFollowsTheTable$'
```

At the Delve prompt, use `break`, `continue`, `locals`, and `quit`. No running
hub is required.

For CLI or daemon behavior, build the executables with optimizations and
inlining disabled (`-gcflags "all=-N -l"`). They retain debug symbols in
`.bin/debug/` without replacing `.bin/cli/agentink-cli` or `.bin/daemon/agentinkd`. Rebuild after editing
source before launching another session.

```sh
just build-debug
just -- go-debug agentink-cli -- version
```

For the daemon, use a fresh home, data directory, and Unix socket; start from
an empty environment so the session cannot inherit live `AGENTINK_*` settings.
The following command leaves HTTP, WebDAV, Rex, rendering, Obsidian backup,
and agent launch disabled. Steward uses offline mode.

```sh
scratch=$(mktemp -d) &&
  env -i HOME="$scratch" PATH="$PATH" TERM="${TERM:-dumb}" \
    just -- go-debug agentinkd -- \
      --data "$scratch/data" --socket "$scratch/agentinkd.sock" \
      --http-listen off --webdav-listen off --render off \
      --obsidian-backup off --rex-bin off --enable-agent-launch=false --steward-offline
```

Set `break main.run` before `continue`; then inspect with `args`, `locals`,
and `stack`. Use `next` or `step` to follow the code, and `quit` to end the
session. If you need a CLI request against this daemon, continue until it is
listening and run `./.bin/debug/agentink-cli --socket /path/to/scratch/agentinkd.sock status`
in another terminal using the exact scratch socket. Do not attach to a live
hub or open a Delve network listener for this workflow. After quitting Delve,
remove the session's temporary directory if you no longer need its data.

## Go SAST with gosec

Run `just go-sast` for the Go package tree, or
`just go-sast ./cmd/agentink-cli/... ./internal/scout/...` to focus the scan. This
reuses the pinned `golangci-lint` from `just go-tools` and the existing
`.golangci.yml`, enabling only `gosec`. Each scan prints findings and updates
the local report `.data/go-quality/gosec.sarif`. Findings keep the linter's
nonzero exit status; this recipe does not change `just gate`.

Review each finding in context before treating it as a vulnerability. Keep
SARIF local: it can include source locations and details about findings.
The scan covers Go code for the current build settings, not Python,
JavaScript, container policy enforcement, or dependency CVEs. `govulncheck`
in `just audit` is a separate dependency vulnerability check when installed.

## Optional SonarQube Community

The Compose manifest is [`deploy/infrastructure/compose.sonar.yml`](../../deploy/infrastructure/compose.sonar.yml).
It mounts the repository root read-only so the scanner can find
[`sonar-project.properties`](../../sonar-project.properties) and the coverage report.

This workflow is for manual operator review; the bundled analyzers have a
[separate licence](https://www.sonarsource.com/license/). Keep analyzer
reports out of automated agent workflows.

1. With Docker Compose available, run `just sonar-up` and wait for
   `http://127.0.0.1:9000`. Use this local instance for development only. If
   Elasticsearch fails to start, check the server logs and [SonarQube host
   requirements](https://docs.sonarsource.com/sonarqube-community-build/server-installation/pre-installation/linux).
2. Complete the first-run setup, create a local project with key
   `agentink-local`, and export a project analysis token as `SONAR_TOKEN`.
   Do not store the token in the repository or paste it into a command line.
3. Run `just go-coverage` to enable coverage import. Run `just sonar-scan` to
   invoke the official SonarScanner CLI against the local server. Without a
   coverage report, review static results only; scanner success does not mean
   the asynchronous server quality gate has passed.
4. Run `just sonar-down` when finished. It keeps the Docker data volume. The
   Compose setup uses a local embedded database, not a production database.
