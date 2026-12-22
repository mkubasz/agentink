---
name: go-performance
description: Use when measuring or investigating AgentInk Go runtime performance, allocations, slow code or regressions, writing Benchmark functions, comparing benchstat output, profiling with pprof, or debugging Go tests, agentink-cli, or agentink-service with Delve or a debug build.
---

# Go performance and debugging

- Start with `docs/development/go-quality.md`. Measure the narrowest workload
  that can answer the question. Keep fixture setup out of timing and use
  `b.Loop` for focused benchmarks. Do not confuse a pure-code benchmark with
  request latency, concurrency throughput, or agent/model latency.
- Capture multiple samples with `just go-bench`; compare equivalent runs on
  the same machine and Go toolchain with `just go-benchstat`. Record the
  revision and workload alongside `ns/op`, `B/op`, and `allocs/op`. Keep
  benchmark timings separate from race, debugger, and profiler runs.
- To explain a measured regression, capture a CPU/heap profile with
  `just go-profile` and inspect it with `just go-profile-top cpu` or `heap`.
  Treat a profile as evidence for that workload only.

## Delve sessions

1. Prefer `just -- go-debug-test <package> -- -test.run '^TestName$'` with a
   synthetic fixture. For CLI or daemon behavior, run `just build-debug` and
   use `just -- go-debug agentink-cli -- <args>` or `go-debug agentink-service` with the clean
   environment example in [the Go quality guide](../../../docs/development/go-quality.md#debug-with-delve).
   Rebuild after source edits so breakpoint locations match the current code.
2. Set a breakpoint at the relevant function or source line and `continue`.
   Inspect only the needed `args`, `locals`, or `stack`; use `next` or `step`
   to narrow the cause. For a non-interactive smoke check, pass
   `--allow-non-terminal-interactive` before the program/test `--` and bound
   the session with a timeout. Do not start a Delve network listener.
3. For daemon sessions use a fresh temporary home, data directory, and Unix
   socket. Disable external integrations and use offline Steward mode as
   shown in the guide. Do not attach to a live hub, use real mission data,
   or make paid calls. Use `quit` to end the session. Report the exact
   workload, breakpoint hit, and relevant observations without sharing
   secrets, raw profiles, or temporary session data.
