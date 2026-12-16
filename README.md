<div align="center">

<img src="docs/assets/hero-banner.jpg" alt="AgentInk — The Dungeon Master's Campaign Desk & Forest Realm Map" width="100%" />

# 🐉 AgentInk — The Dungeon Master's Hub

**Command your party of coding agents across every repository from a living fantasy tabletop — and answer their questions by hand on e-ink parchment.**

*A local-first hub (`inkd` + `ink`) for orchestrating AI coding agents, tracking specs, launching research Scouts, and signing off decisions on Onyx Boox, Supernote, or the browser panel.*

[🗺️ The World Map](#-i-the-world-map--chart-your-realms) · [🏰 Founding a New City](#-founding-a-new-city-adding-projects) · [⚒️ Village & Quest Board](#-ii-the-project-village--every-repo-a-living-settlement) · [🧭 Scout Expeditions](#-iv-the-scouts-trail--research-expeditions) · [📜 DM Grimoire (CLI)](#-the-dungeon-masters-grimoire-cli-reference)

</div>

---

## 📖 Prologue: Welcome Behind the DM Screen

Every coding agent in your party is an eager adventurer — fast with a blade, tireless in the dungeon, and *constantly* pausing at a fork in the corridor to ask the Dungeon Master what to do next.

**AgentInk** is your campaign desk:

1. **An agent asks a question** (`ink ask`) from any repository or mission.
2. **The hub inscribes the scroll** — rendering it for your **e-ink reader** (Onyx Boox / Supernote over WebDAV or Syncthing) *and* placing it in the live **Inbox**.
3. **You decree the answer** — by handwriting on e-ink parchment (with OCR & confirmation) or directly in the web panel.
4. **The hub delivers your decree** straight back into the spec file and wakes the waiting agent in your own words.

Meanwhile, every repository you manage lives as a **settlement on the World Map**, complete with a pixel-art village, a wood-and-parchment **Quest Board**, a **Garrison** for dispatching live agent missions, and a **Scout Expedition Map** for deep research quests.

---

## 🗺️ Tour of the Realm

### I. The World Map — Chart Your Realms

Each registered repository appears as a living forest village pinned to an illustrated parchment map, showing task progress, active specs, and glowing beacons whenever a settlement awaits your ruling.

<p align="center">
  <img src="docs/assets/screenshots/world-map.png" alt="AgentInk World Map showing registered project villages and the + Add City clearing pin" width="100%" />
</p>

> **Empty clearings invite expansion:** click the **`+ Add City`** marker right on the map (or in the top-right bar) to name a new settlement and generate the exact CLI incantation to register it.

---

### II. The Project Village — Every Repo, a Living Settlement

Step inside any city on the map to inspect its **pixel-art island village**. Each building binds to a stage of your workflow (or custom stages in `.agentink/workflow.json`), and **Build Mode** lets you place, move, paint roads, and customize your town layout.

<p align="center">
  <img src="docs/assets/screenshots/village.png" alt="AgentInk Project Village pixel-art island with buildings and inspector" width="100%" />
</p>

<details>
<summary><strong>🏘️ Guild Directory — Buildings of the Settlement</strong></summary>

| Sprite | Building | Role in the Campaign |
| :---: | :--- | :--- |
| <img src="internal/web/assets/sprites/forge.png" width="44" alt="Blacksmith Forge" /> | **Blacksmith Forge** | Developer workbench — active implementation, task proofs, reviews, and commits |
| <img src="internal/web/assets/sprites/windmill.png" width="44" alt="Architect Study" /> | **Architect Study** | ADRs, implementation plans, gates, and system design |
| <img src="internal/web/assets/sprites/library.png" width="44" alt="Herbarium Study" /> | **Herbarium Study** | Researcher archives — cited facts, code surveys, and prior art |
| <img src="internal/web/assets/sprites/garrison.png" width="44" alt="Garrison" /> | **Garrison** | Dispatch live coding agent missions (`agy` / `claude`) into Rex |
| <img src="internal/web/assets/sprites/posthouse.png" width="44" alt="Post House" /> | **Post House** | Owner Inbox — incoming questions, wax-sealed critical approvals, and e-ink replies |
| <img src="internal/web/assets/sprites/guildboard.png" width="44" alt="Guild Board" /> | **Guild Board** | Queued backlog and upcoming contracts |
| <img src="internal/web/assets/sprites/watchtower.png" width="44" alt="Watchtower" /> | **Watchtower** | Analyst lookout — problem framing, scope, and observable success |
| <img src="internal/web/assets/sprites/gate.png" width="44" alt="Stone Gate" /> | **Stone Gate** | QA gate — verification runs before any quest is sealed |
| <img src="internal/web/assets/sprites/oak.png" width="44" alt="Oak Archive" /> | **Oak Archive** | Completed & archived quests preserved for posterity |

</details>

---

### III. The Quest Board — Wood & Parchment Workflow

Track every spec across your data-driven workflow columns (`Backlog → Analyst → Researcher → Architect → Developer → QA → Done`, or your own custom stages). Drag cards between columns, inspect checklists, append log notes, and resolve side-quest questions waiting on your approval.

<p align="center">
  <img src="docs/assets/screenshots/quest-board.png" alt="AgentInk Wood and Parchment Quest Board Kanban" width="100%" />
</p>

---

### IV. The Scout's Trail — Research Expeditions

For deep, long-running investigations, send a **Scout** onto the PixiJS expedition map. The Scholar plots a multi-stage trail of waypoints, equips your Scout with search & browser tools (tokens stored locally with `0600` permissions), and streams field notes, questions, and final Markdown reports back to your table.

<p align="center">
  <img src="docs/assets/screenshots/scout-map.png" alt="AgentInk Scout Expedition Map powered by PixiJS" width="100%" />
</p>

---

## 🏰 Founding a New City (Adding Projects)

Every Git repository you want to govern with AgentInk is registered as a **City** (project) in `inkd`. You can found a new city visually from the World Map or directly from your terminal.

### Option A: From the World Map (`+ Add City` Modal)

1. Open the **World Map** in your browser (`http://127.0.0.1:8090`).
2. Click the **`+ Add City`** pin on an open map clearing (or the **`+ Add City`** button in the header).
3. Enter your **City / Project Name** (for example `Ironspire Keep`), set the **Repository Path** (leave `.` if you will run the command inside the repo), and optionally pick a slug, project type, orchestrator, or specs directory.
4. Click **Copy CLI Command** and paste it into your terminal — your new settlement appears on the map automatically via live SSE.

<p align="center">
  <img src="docs/assets/screenshots/add-city-dialog.png" alt="Found a New City dialog generating the ink project add CLI command" width="100%" />
</p>

### Option B: Cast the Incantation Directly in Your Terminal

From inside any repository directory:

```bash
ink project add . --name "Ironspire Keep" --type go
```

Or point to a repository path anywhere on disk with full options:

```bash
ink project add ~/projects/ironspire \
  --name "Ironspire Keep" \
  --slug ironspire-keep \
  --type go \
  --orchestrator rex \
  --specs-dir docs/specs \
  --tag backend --tag core
```

List all settlements currently charted in your realm:

```bash
ink project list
```

| Flag | Purpose | Default |
| :--- | :--- | :--- |
| `<path>` | Positional path to the repository (`.` or absolute/relative path) | *(required)* |
| `--name` | Display name shown on the World Map & Village HUD | Derived from slug |
| `--slug` | Short unique identifier used by `ink` CLI commands | Lowercased directory name |
| `--type` | Language or stack badge (e.g. `go`, `python`, `web`, `rust`) | *(optional)* |
| `--orchestrator` | Agent runtime integration: `rex`, `herdr`, `headless`, or `none` | `none` |
| `--specs-dir` | Relative path inside the repo where spec markdown files live | `docs/specs` |
| `--tag` | Repeatable tag for filtering and organization | *(optional)* |

---

## 🔥 Summoning the Hub (Quickstart)

### 1. Forge the Binaries

```bash
just build
# Or build & symlink `ink` and `inkd` into ~/.local/bin:
just install
```

### 2. Light the Hearth (`inkd`)

Start the local daemon (browser tabletop defaults to `http://127.0.0.1:8090`):

```bash
bin/inkd --webdav-listen :8080 --watch boox=/srv/sync/boox
```

For local-only development without WebDAV or e-ink sync:

```bash
bin/inkd --webdav-listen off
```

> `inkd` serves the CLI API over a local Unix socket, the interactive tabletop panel on loopback (`--http-listen 127.0.0.1:8090`), and the e-ink readers' WebDAV share on Tailscale only (use `--webdav-allow-any` for local dev).

### 3. Pair an E-Ink Grimoire (Optional)

Pair a WebDAV-enabled reader (Supernote, Boox):

```bash
ink device add manta --project agentink --profile supernote-manta
```

Or watch a Syncthing-synced folder directly via `--watch <device>=<path>` (or `$AGENTINK_WATCH`).

---

## 📜 The Dungeon Master's Grimoire (CLI Reference)

| Command | Effect |
| :--- | :--- |
| `ink status` | Check if `inkd` is awake, how many cities are charted, and open questions |
| `ink project add <path> [...]` | Found a new city (register a repository on the World Map) |
| `ink project list` | List all registered project villages |
| `ink ask <file\|-> --project <slug>` | Send a structured question scroll to the Inbox & e-ink reader |
| `ink inbox [--project <slug>]` | Inspect all open questions awaiting your ruling |
| `ink answer <id> [--wait 5m]` | Read the owner's confirmed answer in their own words |
| `ink spec ls` / `ink spec move <ID> <stage>` | Browse specs and move quest cards across workflow columns |
| `ink mission launch "<prompt>"` | Dispatch a live coding agent mission from the Garrison into Rex |
| `ink mission show <id>` | Stream a mission's real-time tool activity timeline |
| `ink scout new "<topic>"` | Chart a new multi-stage Scout research expedition |
| `ink device add <name> --project <slug>` | Pair an e-ink tablet for handwritten answers |

Run `ink --help` for the full spellbook and exit codes.

---

## 📚 Lore, Architecture & Provenance

- **Architecture Decision Records:** [`docs/adr/`](docs/adr/), beginning with [ADR 0001 — Bounded Contexts, Events, and Vertical Slices](docs/adr/0001-bounded-contexts-events-and-vertical-slices.md).
- **Visual Theme ("Leśny zielnik") & E-Ink Rules:** [`DESIGN.md`](DESIGN.md).
- **Provenance & Acknowledgments:** [`ACKNOWLEDGMENTS.md`](ACKNOWLEDGMENTS.md), [ADR 0003](docs/adr/0003-clean-room-rebuild-and-provenance.md), and [`docs/architecture/inventory.md`](docs/architecture/inventory.md).
- **Specs & Campaign Log:** [`docs/specs/`](docs/specs/) (starting with [`INK-1`](docs/specs/INK-1-agentink-foundation.md)).
- **License:** All rights reserved — see [`LICENSE`](LICENSE).
