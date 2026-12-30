<div align="center">

<img src="docs/assets/hero-banner.jpg" alt="AgentInk — The Dungeon Master's Campaign Desk & Forest Realm Map" width="100%" />

# 🐉 AgentInk — The Dungeon Master's Hub

**Command your party of coding agents across every repository from a living fantasy tabletop — and answer their questions by hand on e-ink parchment.**

*A local-first hub (`agentinkd` + `agentink-cli`) for orchestrating AI coding agents, tracking specs, launching research Scouts, and signing off decisions on Onyx Boox, Supernote, or the browser panel.*

[🗺️ The World Map](#-i-the-world-map--chart-your-realms) · [🏰 Founding a New City](#-founding-a-new-city-adding-projects) · [⚒️ Village & Quest Board](#-ii-the-project-village--every-repo-a-living-settlement) · [🧩 Workflow & Spec-Flow Studio](#-custom-workflows-spec-flow-studio--agent-transform) · [🧭 Scout Expeditions](#-iv-the-scouts-trail--research-expeditions) · [⚔️ Live Missions & CodeMirror Review](#-v-live-missions-rich-timeline--codemirror-6-review) · [👑 Estate Steward](#-vi-estate-steward--built-in-ai-assistant--agnostic-providers) · [🔌 MCP Server](#-model-context-protocol-ink-mcp) · [📜 DM Grimoire (CLI)](#-the-dungeon-masters-grimoire-cli-reference)

</div>

## System architecture

The Go hub (`agentinkd`) owns local state. The browser and the desktop WebView
use HTTP and server-sent events; `agentink-cli` uses a Unix socket. The hub
replays JSONL event logs to restore mission queues and uses embedded DuckDB
for indexing. Git worktrees isolate parallel missions. Optional remote hosts
connect to the hub over gRPC. No separate database or frontend build is needed.

## Installation by platform

Run commands from the repository root. Source builds need Git, Bash, Go 1.27.5,
`just` 1.60.0 and a C/C++ toolchain for CGO. The Tauri and GPUI builds (on request) also need stable
Rust and Cargo. Python and uv are for the worker and Scout Lab, not the window.
See [desktop dependencies and data paths](docs/architecture/desktop-requirements.md).

- **Linux x86-64:** On Ubuntu 24.04 install `build-essential pkg-config libgtk-4-dev
  libwebkitgtk-6.0-dev libssl-dev` with APT. For a temporary
  session run `just wails-preview`. For persistent use, follow the Linux
  package instructions below or download the GitLab build described here.
- **macOS:** Install Xcode Command Line Tools (`xcode-select --install`) and
  the tools above. Run `just release-mac` (it builds the Tauri shell, the Wails shell is Linux-only), then `just install-release` and
  `~/.local/bin/agentink-tauri`. The shell uses system WKWebView. There is
  no signed DMG installer.
- **Windows:** Native installation is not supported yet: hub IPC is missing.
  For experimental builds use Git Bash, MinGW-w64 for CGO, Visual Studio C++
  Build Tools with Windows SDK, Rust MSVC and WebView2. Run `just release-windows`
  and inspect `.artifacts/bin/windows/`. This is not an MSI installer.

### GitLab build

[GitLab CI](gitlab-ci.yaml) needs a Linux amd64 Docker runner with network access.
Download and unpack the job artifacts, then run `sha256sum -c SHA256SUMS`
and `mkdir -p agentink && tar -xzf agentink-linux-amd64.tar.gz -C agentink`.
Keep all three executables together and run `./agentink/agentink`.
The archive requires GTK 4 and WebKitGTK 6.0 at runtime. It is not a DEB or
AppImage. The desktop uses a running `agentinkd` or starts its own private hub; use the standalone Web
quickstart below for agent launching and WebDAV.

---

## 📖 Prologue: Welcome Behind the DM Screen

Every coding agent in your party is an eager adventurer — fast with a blade, tireless in the dungeon, and *constantly* pausing at a fork in the corridor to ask the Dungeon Master what to do next.

**AgentInk** is your campaign desk:

1. **An agent asks a question** (`agentink-cli ask`) from any repository or mission.
2. **The hub inscribes the scroll** — rendering it for your **e-ink reader** (Onyx Boox / Supernote over WebDAV or Syncthing) *and* placing it in the live **Inbox**.
3. **You decree the answer** — by handwriting on e-ink parchment (with OCR & confirmation) or directly in the web panel.
4. **The hub delivers your decree** straight back into the spec file and wakes the waiting agent in your own words.

Meanwhile, every repository you manage lives as a **settlement on the World Map**, complete with a pixel-art village, a wood-and-parchment **Quest Board**, a **Garrison** for dispatching live agent missions, a **Scout Expedition Map** for deep research quests, and an **Estate Steward** AI assistant right on your desk.

---

## 🗺️ Tour of the Realm

### I. The World Map — Chart Your Realms

Each registered repository appears as a living forest village pinned to an illustrated parchment map, showing task progress, active specs, and glowing beacons whenever a settlement awaits your ruling.

<p align="center">
  <img src="docs/assets/screenshots/world-map.png" alt="AgentInk World Map showing registered project villages and the + Add City clearing pin" width="100%" />
</p>

> **Empty clearings invite expansion:** click the **`+ Add City`** marker right on the map (or in the top-right bar) to pick a local repository folder with the native folder picker and register + install AgentInk skills in one click.

---

### II. The Project Village — Every Repo, a Living Settlement

Step inside any city on the map to inspect its **pixel-art island village**. Each new repository starts with its own deterministic, slug-seeded island layout drawn from **5 architectural styles** (*Crossroads Square*, *Harbor Crescent*, *Hilltop Citadel*, *Forest Clearing*, and *Twin Boulevards*) with automatically carved roads. Each building binds to a stage of your workflow (or custom stages in `.agentink/workflow.json`), and **Build Mode** lets you place, move, paint roads, pick a style, click **Shuffle Layout**, or click **Sync with Workflow** to reshape buildings to match custom workflow stages.

<p align="center">
  <img src="docs/assets/screenshots/village.png" alt="AgentInk Project Village pixel-art island with buildings and inspector" width="100%" />
</p>

<details>
<summary><strong>🏘️ Guild Directory — Buildings of the Settlement</strong></summary>

| Sprite | Building | Role in the Campaign |
| :---: | :--- | :--- |
| <img src="desktop/ui/assets/sprites/forge.png" width="44" alt="Blacksmith Forge" /> | **Blacksmith Forge** | Developer workbench — active implementation, task proofs, reviews, and commits |
| <img src="desktop/ui/assets/sprites/windmill.png" width="44" alt="Architect Study" /> | **Architect Study** | ADRs, implementation plans, gates, and system design |
| <img src="desktop/ui/assets/sprites/library.png" width="44" alt="Herbarium Study" /> | **Herbarium Study** | Researcher archives — cited facts, code surveys, and prior art |
| <img src="desktop/ui/assets/sprites/garrison.png" width="44" alt="Garrison" /> | **Garrison** | Dispatch live coding agent missions (`agy` / `claude`) into Rex |
| <img src="desktop/ui/assets/sprites/posthouse.png" width="44" alt="Post House" /> | **Post House** | Owner Inbox — incoming questions, wax-sealed critical approvals, and e-ink replies |
| <img src="desktop/ui/assets/sprites/guildboard.png" width="44" alt="Guild Board" /> | **Guild Board** | Queued backlog and upcoming contracts |
| <img src="desktop/ui/assets/sprites/watchtower.png" width="44" alt="Watchtower" /> | **Watchtower** | Analyst lookout — problem framing, scope, and observable success |
| <img src="desktop/ui/assets/sprites/gate.png" width="44" alt="Stone Gate" /> | **Stone Gate** | QA gate — verification runs before any quest is sealed |
| <img src="desktop/ui/assets/sprites/oak.png" width="44" alt="Oak Archive" /> | **Oak Archive** | Completed & archived quests preserved for posterity |

</details>

---

### III. The Quest Board — Wood & Parchment Workflow

Track every spec across your data-driven workflow columns (`Backlog → Analyst → Researcher → Architect → Developer → QA → Done`, or your own custom stages). Drag cards between columns, inspect checklists, append log notes, resolve side-quest questions waiting on your approval, or click **Customize Workflow** to tailor stages, levels, models, and actor prompts directly in the browser.

<p align="center">
  <img src="docs/assets/screenshots/quest-board.png" alt="AgentInk Wood and Parchment Quest Board Kanban" width="100%" />
</p>

#### 🧩 Custom Workflows, Spec-Flow Studio & Agent Transform

AgentInk separates **workflow structure** from **editable prose/prompts** so every team or repository can shape its own spec-flow without fighting hardcoded templates:

- **Hybrid Declarative Format:**
  - **`.agentink/workflow.json`** (validated by [`contracts/workflow.schema.json`](contracts/workflow.schema.json)) — stages, roles, allowed statuses, transitions, guards, plus per-stage `default_level`, `model`, `effort`, `critic`, and `prompt_hint`.
  - **`.agentink/spec-flow.yaml`** — human-readable YAML with multi-line `|` blocks holding workflow overview, rules, best practices, and detailed stage prompts, clarify guidance, critic checklists, and deliverables.
- **4 Curated Built-In Presets (plus Global Custom Presets in `<data>/workflows/`):**
  1. **`spec-flow`** — Optimized 7-stage Spec Flow where **Analyst** and **Researcher** default to lighter tiers (`sonnet` / `carbon-medium` at `medium` effort) while **Architect**, **Developer**, and **Reviewer** keep high reasoning strength (see [`docs/architecture/spec-flow-practices.md`](docs/architecture/spec-flow-practices.md)).
  2. **`spec-flow-lean`** — Fast 5-stage flow (`Backlog → Discovery → Plan → Build & Verify → Done`) merging Analyst + Researcher into a single lightweight Discovery stage.
  3. **`quick-fix`** — 4-stage bug-fix workflow (`Triage → Fix → Verify → Done`) enforcing a failing regression test before patching.
  4. **`research-first`** — 6-stage discovery/spike workflow (`Question → Explore → Synthesize → Decide → Prototype → Archive`).
- **Workflow & Spec-Flow Studio (4 Tabs):** Open from **Quest Board → Customize Workflow**, **Garrison → Edit Workflow JSON** (before launching a mission), or **Profile → CLI Profiles & Hub**:
  1. **Stages & Levels** — visual editor for stages, roles, models, efforts, critics, and prompt hints.
  2. **Workflow JSON** — live-validated `.agentink/workflow.json` editor with one-click Format.
  3. **Content YAML** — edit `.agentink/spec-flow.yaml` directly or regenerate a scaffold from your stages.
  4. **Agent Transform** — choose **Claude Code**, **Antigravity CLI (`agy`)**, or **Codex**, optionally paste notes about your existing workflow/spec rules, and copy (or dispatch via Garrison) a ready-to-run prompt that transforms your existing specs into AgentInk's `.agentink/workflow.json` + `.agentink/spec-flow.yaml`.
- **Profile Binding & Non-Destructive Sync:**
  - Assign a default workflow preset per CLI profile (`agy`, `claude`, custom) in **Profile → CLI Profiles & Hub** (persisted in `<data>/steward.json` `profile_workflows`).
  - **`agentink-cli spec sync`** (and the **Sync Skills** button) renders agent skills from your repository's active `.agentink/workflow.json` + `.agentink/spec-flow.yaml` (or `--preset <id>`) instead of overwriting your custom workflow with stock markdown (pass `--stock` only when you explicitly want the built-in stock bundle).

---

### IV. The Scout's Trail — Research Expeditions

For deep, long-running investigations, send a **Scout** onto the PixiJS expedition map. The Scholar plots a multi-stage trail of waypoints, equips your Scout with search & browser tools (tokens stored locally with `0600` permissions), and streams field notes, questions, and final Markdown reports back to your table.

<p align="center">
  <img src="docs/assets/screenshots/scout-map.png" alt="AgentInk Scout Expedition Map powered by PixiJS" width="100%" />
</p>

---

### V. Live Missions, Rich Timeline & CodeMirror 6 Review

Dispatch **Claude Code** or **Antigravity CLI (`agy`)** missions from the **Garrison** (or Missions view) and collaborate with them live:

- **Fast JSON Tree Viewer:** Tool `Input`, `Result`, and `Error` payloads auto-detect JSON and open in a lazy-rendered tree viewer with instant key/value search, expand/collapse, JSONPath & value copy, Tree/Raw toggle, and one-click **CodeMirror** handoff.
- **Rich Markdown & Clickable `file://` Links:** Agent replies and briefs render full Markdown (nested lists, GFM tables, fenced code blocks with Copy/CodeMirror actions) and turn `[file.go](file:///...#L10-L25)` links into interactive buttons that jump straight to those lines.
- **CodeMirror 6 + Inline Code Review (`@codemirror/merge`):** Clicking any `file://` link or **CodeMirror** button opens a vendored, offline CodeMirror 6 modal with **File / Unified Diff / Split Diff** modes against `git HEAD`, `+` gutter buttons for inline line comments, and one-click **Insert into chat** to send structured review feedback back to the running agent.
- **Screenshots, Documents & `@` Project Paths:** Paste screenshots directly (`Cmd+V` / `Ctrl+V`), drag-and-drop images or documents (stored locally under `<data>/attachments/` with `0600` permissions), or type `@` / click **`@ Path`** to attach project file paths in both the mission chat and New Mission dialog.
- **Optional Auto-Approve Mode:** Toggle **Auto-approve tool permissions (`--dangerously-skip-permissions`)** in the Mission dialog or pass `--skip-permissions` to `agentink-cli mission launch` to run Claude Code or Antigravity CLI without confirming every tool call.

---

### VI. Estate Steward — Built-In AI Assistant & Agnostic Providers

Press **`⌘.` / `Ctrl+.`** (or click the floating **Estate Steward** button) from any view to open a non-modal slide-over assistant that inspects and organizes your entire AgentInk workspace over local API tools:

<p align="center">
  <img src="docs/assets/screenshots/estate-steward.png" alt="AgentInk Estate Steward slide-over assistant alongside the Project Village" width="100%" />
</p>

- **Provider-Agnostic (Local CLI + HTTP API):** Run lightweight local CLIs (**Claude Code Haiku**, **Antigravity / Google CLI**, **Pi CLI**, **Codex CLI** — each with its own isolated config directory) or OpenAI-compatible HTTP gateways (**OpenRouter**, **Cloudflare Workers AI**, **Google Gemini API**, **OpenAI Nano**, local **LM Studio**, or custom endpoints). All keys stay strictly local in `<data>/steward.json` (`chmod 0600`).
- **Safe Tool Gating (`Ask` / `Auto`):** Read tools (projects, specs, Inbox, plans, missions, Scout expeditions, repository file search) run automatically; in **Ask** mode every state-mutating tool asks for inline approval (`Approve`, `Allow for chat`, `Deny`), and `critical: true` Inbox questions always require your explicit stamp.
- **DuckDB Decision Analytics:** Ask about recurring themes, tags, or past rulings — Estate Steward queries the local `hub.duckdb` analytical index (`analyze_decisions` and read-only `query_decisions_sql`).
- **AgentInk Profile & Language (`English` / `Polski`):** Open **Profile** from the top bar or Steward header to customize the assistant name, switch between **English** and **Polski**, configure providers, and run **Test Connection** or **Live Ping**.

<details>
<summary><strong>⚙️ AgentInk Profile — Estate Steward Settings &amp; Language Selector</strong></summary>

<p align="center">
  <img src="docs/assets/screenshots/steward-profile.png" alt="AgentInk Profile dialog showing Estate Steward settings, English/Polski language selector, and provider controls" width="100%" />
</p>

</details>

---

## 🏰 Founding a New City (Adding Projects)

Every Git repository you want to govern with AgentInk is registered as a **City** (project) in `agentinkd`. You can found a new city in one click from the World Map or directly from your terminal.

### Option A: From the World Map (`+ Add City` Folder Picker & 1-Click Installer)

1. Open the **World Map** in your browser (`http://127.0.0.1:11975`).
2. Click the **`+ Add City`** pin on an open map clearing (or the **`+ Add City`** button in the header).
3. Click **`Browse folder…`** to open the native OS folder picker — AgentInk automatically detects the repository name, slug, stack type (`go`, `python`, `web`, `rust`), git status, and specs directory.
4. Keep **Run installer after adding** checked and click **`Add Project & Run Installer`** — `agentinkd` registers the project, creates `docs/specs/`, and syncs the embedded `agentink-cli` & `spec-flow` agent skills automatically (the equivalent `agentink-cli project add` CLI command is still available under the collapsible terminal section).

<p align="center">
  <img src="docs/assets/screenshots/add-city-dialog.png" alt="Found a New City dialog generating the agentink-cli project add CLI command" width="100%" />
</p>

### Option B: Cast the Incantation Directly in Your Terminal

From inside any repository directory:

```bash
agentink-cli project add . --name "Ironspire Keep" --type go
```

Or point to a repository path anywhere on disk with full options:

```bash
agentink-cli project add ~/projects/ironspire \
  --name "Ironspire Keep" \
  --slug ironspire-keep \
  --type go \
  --orchestrator rex \
  --specs-dir docs/specs \
  --tag backend --tag core
```

List all settlements currently charted in your realm:

```bash
agentink-cli project list
```

| Flag | Purpose | Default |
| :--- | :--- | :--- |
| `<path>` | Positional path to the repository (`.` or absolute/relative path) | *(required)* |
| `--name` | Display name shown on the World Map & Village HUD | Derived from slug |
| `--slug` | Short unique identifier used by `agentink-cli` CLI commands | Lowercased directory name |
| `--type` | Language or stack badge (e.g. `go`, `python`, `web`, `rust`) | *(optional)* |
| `--orchestrator` | Agent runtime integration: `rex`, `herdr`, `headless`, or `none` | `none` |
| `--specs-dir` | Relative path inside the repo where spec markdown files live | `docs/specs` |
| `--tag` | Repeatable tag for filtering and organization | *(optional)* |

---

## 🔥 Summoning the Hub (Quickstart)

### 1. Forge the Binaries

With [mise](https://mise.jdx.dev/) installed, run `mise install` at the repository
root to install the tools configured in [`mise.toml`](mise.toml), including Go,
`just`, Python, and `uv`.
If mise is not activated in your shell, use `mise exec -- just build`.

```bash
just build
# Or build & symlink `agentink-cli` and `agentinkd` into ~/.local/bin:
just install
```

### 2. Light the Hearth (`agentinkd`)

Start the local daemon (browser tabletop defaults to `http://127.0.0.1:11975`):

```bash
.bin/daemon/agentinkd --webdav-listen :8080 --watch boox=/srv/sync/boox
```

For local-only development without WebDAV or e-ink sync:

```bash
.bin/daemon/agentinkd --webdav-listen off
```

> `agentinkd` serves the CLI API over a local Unix socket, the interactive tabletop panel on loopback (`--http-listen 127.0.0.1:11975`), and the e-ink readers' WebDAV share on Tailscale only (use `--webdav-allow-any` for local dev).

### 3. Pair an E-Ink Grimoire (Optional)

Pair a WebDAV-enabled reader (Supernote, Boox):

```bash
agentink-cli device add manta --project agentink --profile supernote-manta
```

Or watch a Syncthing-synced folder directly via `--watch <device>=<path>` (or `$AGENTINK_WATCH`).

### Local feature branches (optional)

If your clone uses Git Flow with `main` and `develop`, run `git flow feature start <name>` to branch from `develop`. After committing your changes, run `git flow feature finish <name>` to merge back into `develop` and remove the local feature branch. Neither command pushes by default.

See [Local Go quality workflow](docs/development/go-quality.md) for formatting,
lint and LSP checks, benchmarks, profiling, Delve, and optional SonarQube.

---

### Programs and editions

| Name | What it is |
| --- | --- |
| `agentinkd` | the hub daemon (HTTP API, event log, missions, sandboxes); systemd unit `agentinkd.service` |
| `agentink-cli` | the command-line client and agent hooks |
| `agentink-web` | the web application for Kubernetes only (`deploy/k8s`): `agentinkd` serves the panel to a browser with WebGPU; no local package ([ADR 0046](docs/adr/0046-agentink-web-is-the-kubernetes-web-application.md)) |
| `agentink-tauri` | desktop shell on Tauri (`desktop/tauri`) |
| `agentink` | the default desktop application, on Wails (`desktop/wails`); built to `.bin/desktop/agentink` ([ADR 0055](docs/adr/0055-wails-is-the-default-desktop-application.md)) |
| `agentink-gpui` | desktop shell on GPUI (`desktop/gpui`), built on request to `.bin/desktop/agentink-gpui` |

See [ADR 0045](docs/adr/0045-agentinkd-and-named-ui-binaries.md).

### Linux amd64 installers

Run `just packages` with the Go and Wails build dependencies (`libgtk-4-dev`, `libwebkitgtk-6.0-dev`), `curl`, `dpkg-dev`,
`desktop-file-utils`, `binutils` and `squashfs-tools`. `installer/linux/build.sh`
downloads a digest-pinned AppImage runtime or accepts `APPIMAGE_RUNTIME`.
Distribute `.artifacts/release/linux/ubuntu/install.sh` beside the `.tar.gz` file. Use a trusted
HTTPS base URL or test locally with the following **alternative** methods:

```sh
packages=.artifacts/release/linux/ubuntu
# Choose one method; use a directory containing a single release.
sh "$packages/install.sh" agentink "file://$PWD/$packages"
sudo apt install ./"$packages"/agentink_*_amd64.deb
./"$packages"/agentink-*-linux-amd64.AppImage
```

See [data directories and backups](deploy/README.md#data-directories-and-backups)
for the full map of profiles, sockets and backup scope.

- The application runs `agentink` or the AppImage directly, without systemd.
  It uses the `agentinkd` that is already running for the user, the same one as
  `agentink-web` ([ADR 0078](docs/adr/0078-the-desktop-application-attaches-to-the-running-hub.md)).
  Without one, or with `--private`, it starts a private hub that persists under
  `$XDG_DATA_HOME/com.aispiritlabs.agentink.wails/hub/data` (default data root:
  `~/.local/share`). These installations do not migrate the older Tauri profile
  (`com.aispiritlabs.agentink`).
  AppImage and curl need compatible host libraries (GTK 4 and WebKitGTK 6.0);
  use `--appimage-extract-and-run` without FUSE. The DEB and Arch packages replace
  `agentink-tauri` and `agentink-desktop` ([ADR 0056](docs/adr/0056-linux-release-packages-ship-the-wails-application.md)).

### Optional GPUI Kit desktop (Linux development build, on request)

Run `just gpui-preview` for an isolated temporary session, `just gpui-test`
for Rust tests, or `just gpui-build` and `./.bin/desktop/agentink-gpui` for
persistent data in `$XDG_DATA_HOME/com.aispiritlabs.agentink.gpui/hub`
(`data/` inside the profile, default base `~/.local/share`). Keep `agentinkd` beside
the executable.

Use Rust 1.100+, Go with CGO and the [GPUI Kit prerequisites](https://gpui-kit.com/docs/installation/),
including a working Vulkan driver, GTK 3, WebKitGTK 4.1, X11 and xkbcommon
development libraries. The [experimental WebView](https://gpui-kit.com/docs/webview/)
requires X11 or XWayland (`DISPLAY`), even on a Wayland desktop. GPUI manages
the window; WebKitGTK draws the same panel as Tauri and Wails. The private
hub disables WebDAV, backups, rendering and agent launch and runs Steward
offline. This option is independent of `just packages`.

### Wails 3.2 desktop, the default application (Linux)

Install `libgtk-4-dev` and `libwebkitgtk-6.0-dev` on Ubuntu 24.04 or
Pop!_OS 24.04, alongside Go and a C compiler. Run `just wails-build` and
launch `./.bin/desktop/agentink` with `agentinkd` next to it, or do both with
`just desktop-run` (`just desktop-run --private` for its own hub). `just wails-preview`
uses a temporary hub; `just wails-test` runs the separate module's race tests.
Two opt-in flags (both off by default):
`--fluidui` (or `WAILS_EXP_FLUIDUI=1`, `just wails-fluidui`) opens an experimental native FluidUI window with the
Inbox beside the web window (decisions can be answered there) ([ADR 0049](docs/adr/0049-fluidui-native-window-and-comparison-with-gpui.md), which
compares FluidUI with GPUI); `--mcp` (or `WAILS_MCP=1`) runs the Wails MCP server on loopback with a token, only in
the binary from `just wails-mcp-build` (`just wails-mcp`; [ADR 0047](docs/adr/0047-wails-mcp-automation-is-a-development-build.md)),
so an agent can inspect and drive the window (copy `.mcp.json.example` to `.mcp.json` and export
`WAILS_MCP_TOKEN` with the token it prints). Neither is part of the packages.
The regular profile is `$XDG_DATA_HOME/com.aispiritlabs.agentink.wails/hub`
(`data/` inside the profile, default base `~/.local/share`). It does not open
the Web or Tauri database.
The window runs offline with WebDAV, backup, rendering and agent launch disabled.
This development build does not change `just packages`.

If WebKitGTK prints a `gst-plugin-scanner`
`_dma_fmt_to_dma_drm_fmts` CRITICAL on start-up, it is a harmless whitespace typo
in GStreamer's Intel `msdk` plugin; see the
[msdk caps-string runbook](docs/development/gstreamer-msdk-caps-typo/README.md)
for the cause, local package patch and verification steps.

### Tauri 2 preview (on request)

From the repository root, run `just tauri-build` to build the native shell
or `just tauri-preview` to open it. This requires Rust/Cargo, the normal Go
toolchain with CGO, and [Tauri system dependencies](https://v2.tauri.app/start/prerequisites/)
(GTK 3 and WebKitGTK 4.1 on Linux). No separate frontend build is required.

**Preview data is deleted on exit.** Use test data only. The `--preview`
flag starts the bundled `agentinkd` with a temporary home, data directory, private
socket and ephemeral loopback port. It does not connect to your usual hub.
WebDAV, rendering, agent launch, Rex and Obsidian backup are disabled.
This is profile isolation, not a filesystem sandbox.

The Cargo build script stages `agentinkd` and `agentink-cli` under `desktop/tauri/binaries/`
for Tauri's `externalBin` and copies them next to the executable. Cross-builds
require a matching CGO toolchain; Windows IPC is not implemented yet.
Run `cargo test --locked --manifest-path desktop/tauri/Cargo.toml` for Rust tests.

## 🔌 Model Context Protocol (`agentink-cli mcp`)

AgentInk ships a built-in, zero-dependency **MCP stdio server** (`agentink-cli mcp`) designed with a **compact, token-optimal 6-tool surface** (rather than a bloated 1:1 REST mirror) so Claude Code, Antigravity CLI, Claude Desktop, or Cursor can operate the hub directly:

| MCP Tool | Capabilities |
| :--- | :--- |
| `agentink_overview` | One-shot workspace snapshot (hub status, projects, open Inbox, active missions, and Scout expeditions) |
| `agentink_inbox` | `list`, `ask`, `answer`, `withdraw` structured owner decisions |
| `agentink_spec` | `list`, `show` (compact by default), `move`, `log`, `plans` |
| `agentink_mission` | `list`, `launch` (with optional `skip_permissions`), `send` (text or raw key), `stop`, `activity` |
| `agentink_scout` | `list`, `show`, `create`, `launch` research expeditions |
| `agentink_project` | `list`, `add` local repositories |

Quick setup:

```bash
# Claude Code
claude mcp add agentink -- agentink-cli mcp

# Antigravity CLI
agy mcp add agentink -- agentink-cli mcp

# Print ready-to-paste JSON for Claude Desktop / Cursor / VS Code
agentink-cli mcp config
```

---

## 📜 The Dungeon Master's Grimoire (CLI Reference)

| Command | Effect |
| :--- | :--- |
| `agentink-cli status` | Check if `agentinkd` is awake, how many cities are charted, and open questions |
| `agentink-cli project add <path> [...]` | Found a new city (register a repository on the World Map) |
| `agentink-cli project list` | List all registered project villages |
| `agentink-cli ask <file\|-> --project <slug>` | Send a structured question scroll to the Inbox & e-ink reader |
| `agentink-cli inbox [--project <slug>]` | Inspect all open questions awaiting your ruling |
| `agentink-cli answer <id> [--wait 5m]` | Read the owner's confirmed answer in their own words |
| `agentink-cli spec ls` / `agentink-cli spec move <ID> <stage>` | Browse specs and move quest cards across workflow columns |
| `agentink-cli spec sync [--agent A…] [--preset ID] [--stock] [--dir D]` | Non-destructively render & sync agent skills from the active project workflow/YAML (or preset) into Claude, `.agents`, Antigravity, and Codex |
| `agentink-cli village generate [--style S] [--seed X] [--sync-workflow]` | Generate a procedural 8×8 Village layout (5 island styles) and optionally sync buildings to `.agentink/workflow.json` |
| `agentink-cli mission launch [--skip-permissions] "<prompt>"` | Dispatch a live coding agent mission from the Garrison into Rex |
| `agentink-cli mission show <id>` | Stream a mission's real-time tool activity timeline |
| `agentink-cli scout new "<topic>"` | Chart a new multi-stage Scout research expedition |
| `agentink-cli mcp [config]` | Start the compact AgentInk MCP stdio server (or print client setup snippets) |
| `agentink-cli device add <name> --project <slug>` | Pair an e-ink tablet for handwritten answers |

Run `agentink-cli --help` for the full spellbook and exit codes.

---

## 📚 Lore, Architecture & Provenance

- **Architecture Decision Records:** [`docs/adr/`](docs/adr/), beginning with [ADR 0001 — Bounded Contexts, Events, and Vertical Slices](docs/adr/0001-bounded-contexts-events-and-vertical-slices.md).
- **Visual Theme ("Leśny zielnik") & E-Ink Rules:** [`DESIGN.md`](DESIGN.md).
- **Spec-Flow Audit & Best Practices:** [`docs/architecture/spec-flow-practices.md`](docs/architecture/spec-flow-practices.md) (stage tiers, lighter Analyst/Researcher defaults, built-in presets, and custom workflow transformation).
- **Provenance & Acknowledgments:** [`ACKNOWLEDGMENTS.md`](ACKNOWLEDGMENTS.md), [ADR 0003](docs/adr/0003-clean-room-rebuild-and-provenance.md), and [`docs/architecture/inventory.md`](docs/architecture/inventory.md).
- **Specs & Campaign Log:** [`docs/specs/`](docs/specs/) (starting with [`INK-1`](docs/specs/archive/INK-1-agentink-foundation.md)).
- **License:** All rights reserved — see [`LICENSE`](LICENSE).
