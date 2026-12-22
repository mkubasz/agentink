---
name: go-quality
description: Use when writing, reviewing, or checking Go code in AgentInk, including format drift, import sorting, gopls diagnostics, staticcheck, vet, test coverage, or local SonarQube. Use go-performance instead for benchmarks, pprof, and Delve.
---

# Go quality in AgentInk

1. Read `CLAUDE.md` for package boundaries and `justfile` for available checks.
   If the tooling is missing, run `just go-tools` from the AgentInk checkout.
2. Format only files being edited: `just go-fmt path/to/file.go`. Verify without
   rewriting with `just go-fmt-check path/to/file.go`. The configured formatter
   and analyzer rules are in `.golangci.yml`; do not invent competing defaults.
3. Diagnose reported files with `just go-diagnostics path/to/file.go`. For
   package-wide findings, run `just go-lint`; verify behavior with focused
   `go test` cases. Use `just race` when editing concurrent or lifecycle code.
4. Run `just go-quality` for the Go-only gate and `just gate` when preparing a
   review or commit. Separate failures introduced by the change from verified
   baseline failures; report any checks you could not run.
5. Treat SonarQube as an optional operator-run check. Point the operator to
   `docs/development/go-quality.md`; use the Go-native checks for automated
   analysis, and do not ingest SonarQube analyzer reports.
