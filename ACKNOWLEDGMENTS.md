# Acknowledgments

AgentInk is an independent work. Its ideas were shaped by two projects whose
code is not used here (docs/adr/0003):

- **AI Workflow Engine** by Michal Franc and its fork **dark-factory** by
  Kacper Werema — the clarify round with one recommended answer, the "Needs
  you" list, the gate as a question that needs a stamp, the fresh critic's
  findings, the red-round cap and the post-mortem's proposed actions. Kacper
  Werema agreed to a rebuild of his fork; this repository takes only the
  ideas.
- **The spec flow** (analyst → researcher → architect → developer → qa) by the
  owner of this repository, whose formats `specflow` reads and writes.

Third-party software, with licences:

- `tauri`, `tauri-build`, `tauri-plugin-shell` — native WebView, build integration and Rust-side process control (ADR 0022) — Apache-2.0 OR MIT.
- `tempfile` — isolated preview profiles (ADR 0022) — MIT OR Apache-2.0.
- `tokio` — bounded asynchronous sidecar startup (ADR 0022) — MIT.

- `samber/cc-skills-golang` — the Go style skills and the `.golangci.yml`
  in this repository — MIT, Copyright 2026 Samuel Berthe.
- `github.com/oklog/ulid/v2` — ULIDs for events, questions and pages — Apache-2.0.
- `github.com/santhosh-tekuri/jsonschema/v6` — JSON Schema 2020-12 validation in Go — Apache-2.0.
- `jsonschema` (Python) — the same validation in the worker — MIT.
- Vollkorn, by Friedrich Althausen and The Vollkorn Project Authors
  (`internal/pages/domain/fonts/`) — heading and key serif face ("Leśny
  zielnik" theme, `DESIGN.md`) — SIL Open Font License 1.1
  (`internal/pages/domain/fonts/OFL-Vollkorn.txt`).
- Nunito, by Vernon Adams and The Nunito Project Authors
  (`internal/pages/domain/fonts/`) — body and label sans face ("Leśny zielnik"
  theme, `DESIGN.md`) — SIL Open Font License 1.1
  (`internal/pages/domain/fonts/OFL-Nunito.txt`).
- Caveat, by Pablo Impallari and the Caveat Project Authors
  (`internal/pages/domain/fonts/`) — optional handwriting-style accent face —
  SIL Open Font License 1.1 (`internal/pages/domain/fonts/OFL-Caveat.txt`).
- `github.com/skip2/go-qrcode` — the QR module matrix on every page — MIT.
- `golang.org/x/net/webdav` — the readers' WebDAV share — BSD-3-Clause.
- `github.com/duckdb/duckdb-go/v2` — disposable in-process DuckDB materialized index inside `inkd` (ADR 0012) — MIT.
- `pixi.js` v8.9.2 (`internal/web/assets/vendor/pixi.min.js`, bundled with `pixi.js/unsafe-eval` for strict CSP) — animated Scout Expedition Map in the browser panel (ADR 0014) — MIT.
- CodeMirror 6 (`@codemirror/state` v6.7.6, `@codemirror/view` v6.44.3, `@codemirror/commands` v6.11.2, `@codemirror/search` v6.7.3, `@codemirror/language` v6.13.1, `@codemirror/merge` v6.13.0, `@codemirror/lang-{go,json,markdown,javascript,python,css,html,yaml}`, `@lezer/highlight` v1.2.5, `style-mod`, bundled into `internal/web/assets/vendor/codemirror.min.js`) — code viewer, unified/split diff, and inline review tool in the browser panel (ADR 0017) — MIT.
- `marimo` (`scout-lab/pyproject.toml`) — reactive Python notebooks for Scout research implementation labs (ADR 0015) — Apache-2.0.
- `uv` / `uv_build` (Astral) — Python 3.14 package manager and build backend in `scout-lab/` (ADR 0015) — Apache-2.0 / MIT.
- `pydantic`, `orjson`, `structlog` (`scout-lab/pyproject.toml`) — typed config, JSON serialization, and structured logging in `scout-lab/` (ADR 0015) — MIT / Apache-2.0.
- NVIDIA OpenShell (`github.com/ai-openshell/openshell`, CNCF Sandbox) — optional external sandbox CLI integrated via declarative `openshell-policy.yaml` and CLI commands (ADR 0015) — Apache-2.0.
- `just` (casey/just) — the task runner, a developer tool only (ADR 0009) — CC0-1.0.
- Delve (`github.com/go-delve/delve`) — optional Go debugger (ADR 0021) — MIT.
- `golang.org/x/tools/gopls` and `golang.org/x/perf/cmd/benchstat` — Go language
  server and benchmark statistics, developer tools only (ADR 0021) — BSD-3-Clause.
- golangci-lint (`github.com/golangci/golangci-lint/v2`) — Go lint and formatting
  runner, a developer tool only (ADR 0021) — GPL-3.0.
- SonarQube Community Build and SonarScanner CLI (SonarSource) — optional local
  analysis in official container images (ADR 0021) — LGPL-3.0 for the server
  core and scanner; bundled analyzers are under the
  [Sonar Source-Available License](https://www.sonarsource.com/license/).
- Go modules and Python packages are listed in `go.mod`, `worker/pyproject.toml`, and `scout-lab/pyproject.toml`; each new one is recorded here with its licence when it lands.
