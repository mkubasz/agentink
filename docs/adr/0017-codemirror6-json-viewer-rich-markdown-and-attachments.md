# 0017 — Vendored CodeMirror 6 review tool, lazy JSON viewer, rich Markdown, and local attachments

- **Status:** proposed
- **Date:** 2026-12-16
- **Spec:** direct owner request (Inbox round `ui-rich-r1`: `01M9ZHYS0X7QM3039SB94NV977`, `01M9ZHZ85XNFY2901BMAW3C8VD`, `01M9ZHZXRBJ6D3TTRK5YDE0F06`)

## Context

The Missions live timeline (`internal/web/assets/mission-timeline.js`) rendered agent replies as plain `<p>` text and tool inputs/outputs as raw `<pre><code>` blocks. Users could not:
1. Explore structured JSON tool inputs/results quickly (search, expand/collapse, JSONPath copy, raw/tree toggle).
2. Read rich Markdown replies with nested lists, fenced code copy actions, and clickable `file://` line links (`[types.go](file:///...#L479-L485)`).
3. Inspect code files, view git diffs, or leave inline line-referenced review comments to send back to a running agent.
4. Paste screenshots (`Cmd+V`), drag-and-drop images/documents, or pick project file paths (`@`) in the mission chat or new-mission composer.

`internal/web/` enforces a zero-build Go `embed.FS` architecture and a strict CSP (`default-src 'self'; style-src 'self'; script-src 'self'`, `ADR 0011`, `ADR 0012`, `DESIGN.md`).

## Decision

1. **Vendored CodeMirror 6 + `@codemirror/merge` (`internal/web/assets/vendor/codemirror.min.js`)**:
   - Bundle CodeMirror 6 core (`@codemirror/state`, `@codemirror/view`, `@codemirror/commands`, `@codemirror/search`, `@codemirror/language`, `@lezer/highlight`), `@codemirror/merge` (`unifiedMergeView` + `MergeView`), and 8 language grammars (Go, JSON, Markdown, JS/TS, Python, CSS, HTML, YAML) into a single lazy-loaded ESM file (~668 KB, MIT).
   - Mount `EditorView` / `MergeView` inside an open `ShadowRoot` (`root: shadowRoot`) so CodeMirror's `style-mod` uses `CSSStyleSheet` + `shadowRoot.adoptedStyleSheets` rather than injecting `<style>` elements — keeping `style-src 'self'` completely intact without `'unsafe-inline'`.
   - Implement an inline review tool (`internal/web/assets/code-review.js`, inspired by `aziis98`'s CodeMirror review tool): line-gutter `+` markers, inline block `WidgetType` comment forms and comment threads, target line-range highlighting (`#L10-L20`), git `HEAD` unified/split diff modes, and one-click insertion of formatted Markdown review comments into the active mission chat.
2. **Built-in lazy JSON tree viewer (`internal/web/assets/json-viewer.js`)**:
   - Auto-detect JSON payloads in timeline `Input` / `Result` / `Error` details blocks and mount lazily on first `<details>` toggle.
   - Provide key/value search with match counts, chunked rendering (100 entries/chunk), Expand/Collapse, Tree/Raw toggle, JSONPath and value copy buttons, and an "Open in CodeMirror" handoff.
3. **Shared zero-`innerHTML` Markdown module (`internal/web/assets/markdown.js`)**:
   - Consolidate Markdown rendering for `app.js`, `mission-timeline.js`, and `missions.js`, adding nested ordered/unordered/task lists, strikethrough, fenced code headers with Copy + CodeMirror buttons, clickable `file://` links with `#L<start>-L<end>` parsing, and inline attachment image thumbnails / path chips.
4. **Local attachments & workspace file endpoints (`internal/app/workspace_files.go`)**:
   - `POST /v1/attachments` (20 MiB limit, `0600` files under `<data>/attachments/<ulid>/<safeName>`) and `GET /v1/attachments/{id}/{name}` (strict `default-src 'none'` CSP; only raster PNG/JPEG/WebP/GIF served inline, everything else forced `Content-Disposition: attachment` + `application/octet-stream`).
   - `GET /v1/files/content` (read-only, symlink-verified strictly inside registered projects, mission `cwd`s, or `<data>/{attachments,scouts,missions}`, plus bounded git `HEAD` lookup for `@codemirror/merge` diff) and `GET /v1/files/search` (project path picker and `@` autocomplete skipping `.git`, `node_modules`, etc.).
   - All TCP routes sit behind `httpapi.LocalLaunchGuard`.

## Alternatives

- **Monaco Editor**: rejected by owner (`01M9ZHYS0X7QM3039SB94NV977` choice C) — multi-megabyte bundle, worker/CSP friction, and heavier customization for inline review widgets.
- **Embedding `fastjsonviewer.com`**: not available as an embeddable open-source library; building a focused lazy tree viewer keeps zero extra dependencies and native "Leśny zielnik" theming.
- **Storing attachments inside `.agentink/attachments/` in each project repo**: rejected by owner (`01M9ZHZXRBJ6D3TTRK5YDE0F06` choice A) — avoids polluting git working trees while still handing agents readable absolute disk paths.

## Consequences

- `bin/agentink-service` embeds ~668 KB for `codemirror.min.js` (lazy-loaded by browsers only when opening the CodeMirror dialog); `bin/agentink-cli` stays unaffected (`TestWebPackage_NotImportedByCLIBinary`).
- Strict CSP (`style-src 'self'; script-src 'self'`) and zero-`innerHTML` invariants remain 100% preserved.
- `just gate` and `just race` verify attachment MIME/CSP safety, workspace path traversal boundaries, and frontend DOM safety invariants.
