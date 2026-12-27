# Client code sharing

Where client logic lives, so that a feature is written once. Decisions: [ADR 0062](../adr/0062-one-client-core-per-technology-with-thin-platform-layers.md);
work: [INK-64](../specs/INK-64-share-client-code-across-desktop-and-mobile.md).

## Layers

```mermaid
flowchart TB
  ui["desktop/ui: the one web UI + 00-tokens.css (design source)"]
  subgraph wailsline["Wails line (Go)"]
    shell["desktop/shell: supervision, uiserver, answer, inbox, MCP proxy (no Wails, no cgo)"]
    plat["platform_linux / darwin / windows: processes, signals, data dir, WebView tweaks"]
    app["desktop/wails: windows and main"]
  end
  subgraph kmpline["KMP line (Kotlin)"]
    core["mobile/core: HubClient, contract (commonMain)"]
    expect["expect/actual: HTTP engine, secure storage"]
    android["mobile/android: wrapper, BOOX bridge"]
    ios["mobile/ios: wrapper, Apple privacy"]
  end
  contracts["contracts/: schemas, fixtures, navigation.json"]
  tokens["generated AgentInkTokens.kt / .swift"]
  ui --> app
  app --> shell
  app --> plat
  core --> expect
  android --> core
  ios --> core
  contracts --> shell
  contracts --> core
  ui -. generates .-> tokens
  tokens -.-> android
  tokens -.-> ios
```

## Rules

| Rule | Check |
|---|---|
| The Go shell core imports no Wails, GTK or cgo | `go list -deps ./desktop/shell/...` |
| Platform code only in `platform_*.go` or `expect/actual` | review, plus the Gradle layering check |
| Colours and spacing come from the generated tokens, never by hand | freshness test of `just tokens` |
| The hub readiness line has one parser | `grep -rn "shell api at"` |
| Wire formats come from `contracts/`, with the same fixtures in Go and Kotlin tests | G5 of INK-64 |

## Today versus target

| Area | Today | Target |
|---|---|---|
| Wails shell | 13 files in one `main` package, 4 `_linux` | `desktop/shell` + three small platform files |
| Hub readiness | parsed in Go and two Rust shells | one JSON line, one Go parser |
| Theme | CSS, Compose and Swift by hand | CSS, generated Kotlin and Swift |
| UI | web UI plus native drafts | web UI everywhere; drafts removed after INK-62 |
| Contract tests | Go only | Go and Kotlin on the same fixtures |
