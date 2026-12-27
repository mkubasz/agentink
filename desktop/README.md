# Desktop and shells

| Directory | What | Status |
|---|---|---|
| `ui/` | The one web UI ("Leśny zielnik") and the design source `assets/styles/00-tokens.css` | shared by every shell |
| `shell/` | Wails-free Go library: hub readiness (`hubstart`), supervision, the UI web server, answer delivery, inbox, MCP proxy (ADR 0062) | shared |
| `wails/` | The desktop application (`agentink`), ADR 0055 | default, built by `just wails-build` |
| `tauri/` | Tauri shell | **unsupported since INK-54**: it still parses the old `browser panel at` line and has no UI; built on request only |
| `gpui/` | GPUI shell | **unsupported since INK-54**: same; built on request only |

The hub announces its shell socket with one JSON line, `{"event":"ready","shell_socket":"<path>"}`, plus the legacy text
line `shell api at unix://<path>` for one release. `desktop/shell/hubstart` is the only parser; the shared fixtures are in
`contracts/examples/hub-ready/`. Tauri and GPUI are frozen (INK-64 Q3-A): no new features, and they do not parse the line.
