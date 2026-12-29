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

- `gopkg.in/yaml.v3` v3.0.1 — the backup settings file `instance/backup.yaml` (INK-52, ADR 0051) — MIT and Apache-2.0, Copyright 2011-2019 Canonical Ltd, with the libyaml-derived parts under MIT, Copyright 2006-2011 Kirill Simonov.
- `filippo.io/age` v1.4.0 — always-on client-side encryption of backup sets, in `internal/platform/ageseal` (INK-52, ADR 0050 decision 5) — BSD-3-Clause, Copyright 2021 The age Authors. Indirect modules it brings: `filippo.io/hpke` (BSD-3-Clause) and `golang.org/x/crypto` (BSD-3-Clause); the per-set key is a post-quantum hybrid age identity.
- `github.com/coder/websocket` v1.8.14 — the hub's WebSocket session channel `/v1/session` (INK-68, ADR 0067) — ISC, Copyright (c) 2025 Coder.
- `github.com/wailsapp/wails/v3` — optional Linux desktop shell (ADR 0024), with its experimental FluidUI native window
  (ADR 0049) and MCP development build (ADR 0047) — MIT, Copyright 2018-Present Lea Anthony.
  Indirect modules: `github.com/ebitengine/purego` and
  `github.com/ebitengine/hideconsole` (Apache-2.0), `github.com/ebitengine/gomobile`, `github.com/srwiley/rasterx`,
  `github.com/yosida95/uritemplate/v3`, `golang.org/x/{image,oauth2,sync,sys,term,text}` (BSD-3-Clause),
  `github.com/go-ole/go-ole`, `github.com/charmbracelet/x/ansi`, `github.com/clipperhouse/{displaywidth,stringish,uax29/v2}`,
  `github.com/google/jsonschema-go`, `github.com/lucasb-eyer/go-colorful`, `github.com/mattn/go-runewidth`,
  `github.com/modelcontextprotocol/go-sdk`, `github.com/segmentio/{asm,encoding}` (MIT),
  `github.com/godbus/dbus/v5` (BSD-2-Clause). FluidUI's own third-party code and assets are listed in its
  `THIRD_PARTY.md` (for example Lucide icons, ISC).

- `gpui-kit`, `gpui-webview` — GPUI window and embedded browser adapter (ADR 0025) — Apache-2.0.
- `gdk` — GTK display synchronization on Linux (ADR 0025) — MIT.
- `wry`, `url`, `dirs` — WebView policy, URL parsing and local profile paths (ADR 0025) — MIT OR Apache-2.0.
- `tauri`, `tauri-build`, `tauri-plugin-shell` — native WebView, build integration and Rust-side process control (ADR 0041) — Apache-2.0 OR MIT.
- `tempfile` — isolated preview profiles (ADR 0041) — MIT OR Apache-2.0.
- `tokio` — bounded asynchronous sidecar startup (ADR 0041) — MIT.
- `rustix` — Linux pidfd-based sidecar shutdown (ADR 0042) — Apache-2.0 WITH LLVM-exception OR Apache-2.0 OR MIT.
- [AppImage Type 2 runtime](https://github.com/AppImage/type2-runtime) — MIT and bundled library notices in `installer/AppImage.LICENSE` (ADR 0042).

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
- `github.com/duckdb/duckdb-go/v2` — disposable in-process DuckDB materialized index inside `agentinkd` (ADR 0012) — MIT.
- `pixi.js` v8.9.2 (`desktop/ui/assets/vendor/pixi.min.js`, bundled with `pixi.js/unsafe-eval` for strict CSP) — animated Scout Expedition Map in the browser panel (ADR 0014) — MIT.
- CodeMirror 6 (`@codemirror/state` v6.7.6, `@codemirror/view` v6.44.3, `@codemirror/commands` v6.11.2, `@codemirror/search` v6.7.3, `@codemirror/language` v6.13.1, `@codemirror/merge` v6.13.0, `@codemirror/lang-{go,json,markdown,javascript,python,css,html,yaml}`, `@lezer/highlight` v1.2.5, `style-mod`, bundled into `desktop/ui/assets/vendor/codemirror.min.js`) — code viewer, unified/split diff, and inline review tool in the browser panel (ADR 0017) — MIT.
- `marimo` (`sandboxes/templates/analytics/scout-lab/pyproject.toml`) — reactive Python notebooks for Scout research implementation labs (ADR 0015) — Apache-2.0.
- `uv` / `uv_build` (Astral) — Python 3.14 package manager and build backend in `sandboxes/templates/analytics/scout-lab/` (ADR 0015) — Apache-2.0 / MIT.
- `pydantic`, `orjson`, `structlog` (`sandboxes/templates/analytics/scout-lab/pyproject.toml`) — typed config, JSON serialization, and structured logging in `sandboxes/templates/analytics/scout-lab/` (ADR 0015) — MIT / Apache-2.0.
- NVIDIA OpenShell (`github.com/ai-openshell/openshell`, CNCF Sandbox) — optional external sandbox CLI integrated via declarative `openshell-policy.yaml` and CLI commands (ADR 0015) — Apache-2.0.
- `google.golang.org/grpc` and its generator `google.golang.org/grpc/cmd/protoc-gen-go-grpc` — the link between agentinkd and a registered machine (ADR 0022) — Apache-2.0.
- `google.golang.org/protobuf` (with the generator `protoc-gen-go`) — the link's messages (ADR 0022) — BSD-3-Clause.
- `google.golang.org/genproto/googleapis/rpc` — the reasons that travel with the link's errors (ADR 0022) — Apache-2.0.
- `just` (casey/just) — the task runner, a developer tool only (ADR 0009) — CC0-1.0.
- Delve (`github.com/go-delve/delve`) — optional Go debugger (ADR 0040) — MIT.
- `golang.org/x/tools/gopls` and `golang.org/x/perf/cmd/benchstat` — Go language
  server and benchmark statistics, developer tools only (ADR 0040) — BSD-3-Clause.
- golangci-lint (`github.com/golangci/golangci-lint/v2`) — Go lint and formatting
  runner, a developer tool only (ADR 0040) — GPL-3.0.
- SonarQube Community Build and SonarScanner CLI (SonarSource) — optional local
  analysis in official container images (ADR 0040) — LGPL-3.0 for the server
  core and scanner; bundled analyzers are under the
  [Sonar Source-Available License](https://www.sonarsource.com/license/).
- Go modules and Python packages are listed in `go.mod`, `worker/pyproject.toml`, and `sandboxes/templates/analytics/scout-lab/pyproject.toml`; each new one is recorded here with its licence when it lands.
- Encoder inference service (ADR 0031, INK-47), runtime only in `deploy/encoder-inference/`: `sentence-transformers` 6.3.0 (Apache-2.0), `transformers` 5.27.1 (Apache-2.0), `torch` 2.16.0 CPU (BSD-3-Clause), `huggingface_hub` 2.8.0 (Apache-2.0), `fastapi` 0.168.3 (MIT), `uvicorn` 0.58.0 (BSD-3-Clause), `pydantic` 2.14.4 (MIT), `numpy` 2.5.5 (BSD-3-Clause); tests only: `httpx` 0.29.0 (BSD-3-Clause), `pytest` 9.2.0 (MIT), `jsonschema` 4.26.0 (MIT).
- NVIDIA OpenShell CLI and gateway chart v0.1.13 (stable, 2026-12-16; ADR 0031) — Apache-2.0.
- Model weights served by the encoder service (downloaded by the owner, not distributed with the repository or the image; pinned in `deploy/encoder-inference/server/models.lock.json`): `OPI-PIB/PolDense-150M` under the Gemma terms of use (not an OSI licence; local use only until INK-46 question 2 is settled), `sdadas/polish-reranker-base-ranknet`, `Qwen/Qwen3-Embedding-0.6B` and `Qwen/Qwen3-Reranker-0.6B` — Apache-2.0.
- Mobile Kotlin Multiplatform, Android, and iOS client foundation (`mobile/`, ADR 0059, INK-56):
  - Gradle Wrapper 9.9.2 (`gradle/wrapper`) and Foojay Toolchain Resolver plugin (`org.gradle.toolchains.foojay-resolver-convention`) — Apache-2.0.
  - Kotlin, Kotlin Multiplatform, Kotlin Compose compiler, `kotlinx-coroutines`, `kotlinx-serialization`, `kotlinx-atomicfu`, and Ktor client (`ktor-client-core`, `ktor-client-okhttp`, `ktor-client-darwin`, `ktor-client-cio`) — Apache-2.0.
  - Android Gradle Plugin (`com.android.application`, `com.android.library`, `com.android.kotlin.multiplatform.library`), AndroidX Core/Lifecycle/Activity Compose, Jetpack Compose BOM & Material 3, Material Components — Apache-2.0.
  - Okio (`com.squareup.okio:okio`) — Apache-2.0.
  - SKIE (`co.touchlab.skie`) — Apache-2.0 (analytics disabled).
  - Test dependencies: JUnit 4 (`junit:junit`, EPL-1.0), Robolectric (`org.robolectric:robolectric`, MIT), AndroidX Test (`androidx.test.ext:junit`, `espresso-core`, Apache-2.0).
  - Optional e-ink / PDF catalog entries configured for future `:providers:onyx` integration: BOOX Onyx SDK (`com.onyx.android.sdk:onyxsdk-pen`, proprietary/Onyx SDK terms, not linked in the foundation build yet), HiddenApiBypass (`org.lsposed.hiddenapibypass:hiddenapibypass`, Apache-2.0), MuPDF Fitz (`com.artifex.mupdf:fitz`, AGPL-3.0 / commercial, not linked in the foundation build yet).
