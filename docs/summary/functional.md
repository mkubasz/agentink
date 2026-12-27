# AgentInk: functional documentation

What AgentInk does, for whom, and how an owner uses it. How it is built is in
[`technical.md`](technical.md); what is still to come is in [`roadmap.md`](roadmap.md). Status words used
here: **shipped** (in `develop`, tested), **in progress** (spec `doing`), **designed** (spec and ADR exist,
no code yet), **planned** (named in a spec, not designed).

## 1. The product in one paragraph

AgentInk is a local-first hub for people who run several AI coding agents across several repositories.
The hub (`agentinkd`) keeps the state, launches and watches the agents, tracks specs on a board, and puts
every question an agent has in one Inbox. The owner answers from a browser panel, a desktop window, the
command line, or by hand on an e-ink reader. The panel wears a fantasy "campaign desk" skin: projects are
villages, the portfolio is a world map, research runs are expeditions.

## 2. Who uses it

| Role | What they do | Main surfaces |
|---|---|---|
| **Owner** (the Dungeon Master) | Decides, answers, reviews, signs off | Panel, desktop shell, e-ink reader |
| **Agent** (Claude, agy, codex, others) | Does the work, asks when blocked | `agentink-cli`, hooks, MCP |
| **Operator** | Installs and runs the hub, backs it up | CLI, `justfile`, installers, Kubernetes manifests |

## 3. Core concepts

| Concept | Meaning |
|---|---|
| **Project** | A registered repository. Shown as a village (or city on the world map). |
| **Spec** | One change as a Markdown file under `docs/specs/`, moved across the board by the spec flow. |
| **Plan** | A base plan file under `docs/plans/`; an ordered queue of specs. |
| **Mission** | One agent run on a project: a prompt, a folder or worktree, a live activity timeline. |
| **Question / Inbox item** | A decision an agent needs. Kinds include decision, critique and escalation. |
| **Expedition (Scout)** | A research run with waypoints, notes, a final report, optionally in a sandbox. |
| **Order** | A versioned prompt template with rubrics and golden tests, run as a pipeline. |
| **Steward** | The built-in assistant for the whole estate, with agnostic model providers. |
| **Knowledge base** | The decision graph distilled from answers; supports analytics and session resume. |
| **World** | A complete visual and vocabulary setting: `forest`, `edo`, `rome`. One is active. |
| **Host** | A remote machine running a host daemon that dials the hub. |
| **Sandbox** | An isolated environment from a catalog template (see the roadmap). |

## 4. Features by view

The panel's navigation has these views (`internal/web/assets/index.html`).

| View | Purpose | Status |
|---|---|---|
| **Inbox** | All open questions, answer in place, batch confirm, withdraw stale questions, retry delivery | shipped |
| **Kanban** | Specs by workflow column; move a spec, set its level, append a log line, read its detail | shipped |
| **Plans** | Base plans and their progress; create and edit a plan; run the next item | shipped |
| **Missions** | Launch a mission (profile, spec, workflow, worktree option), live timeline, stop, reopen, requeue | shipped |
| **Review** | Per-mission changes by evidence, inline comments, finish review: accept or send back | shipped |
| **Village** | One project: modules, specs, village picture, generated style | shipped |
| **World map** | All projects as cities placed on a map; empire map with characters | in progress (INK-45, INK-48) |
| **Campaigns** | World-owned campaigns that launch expeditions with a prefilled topic | in progress (INK-44) |
| **Scout** | Expeditions: plan, waypoints, notes, report, export, equipment vault, Marimo notebook in a sandbox | shipped |
| **Orders** | Prompt library, import, run, decision sign-off | shipped |
| **Knowledge** | Decision graph, reports, DuckPGQ install, enrichment | shipped |
| **Steward** | Chat with the estate assistant; providers, tests, sessions | shipped |
| **Settings** | Anchor-rail layout: workflow presets, modules, providers, hosts, devices, world | in progress (INK-41) |
| **Zen** | Distraction-free mode | shipped |

Not yet visible anywhere: backups (INK-52), AI rules, routers and gateways (INK-42), sandbox manager views
(INK-50 phase 8), named profiles switcher (INK-49).

## 5. Main user journeys

### 5.1 Register a project and start a mission

1. Add the repository (`agentink-cli project add [path]` or the panel's folder picker).
2. The hub indexes `docs/specs/` and `docs/plans/`; specs appear on the Kanban board.
3. Launch a mission: choose a profile (`agy`, `claude`, `codex`), optionally a spec and a workflow, and
   whether it shares the folder or gets its own worktree and branch (ADR 0033).
4. Watch the timeline fill from the agent's hooks; stop, focus or reopen the mission at any time.

### 5.2 Answer a question

1. An agent runs `agentink-cli ask`; the question lands in the Inbox and, if a reader is paired, on a page.
2. The owner picks an option, types, or writes by hand. Handwriting is read by the worker and stays
   **data**: it is never executed as an instruction (security model).
3. The hub confirms the answer, writes it into the spec's `## Clarify` section, and tells the agent to
   fetch it by question ID.

Diagram: [`question-answer-loop`](../architecture/diagrams/question-answer-loop.mmd).

### 5.3 Review what a mission changed

1. Open the mission's Review. Changes are listed by evidence (this mission's files versus others').
2. Add comments on line ranges; finish the review with **accept** or **send back**.
3. A send-back types one line into the agent's pane: the review ID, the mission ID and
   `agentink-cli review show <id>`. The owner's words and file paths are not in it; the agent reads them
   from the hub.

### 5.4 Run a research expedition

1. Create an expedition from a topic (or launch a campaign in a world that has them).
2. Pick equipment (search and browser tools); optionally start the sandbox notebook.
3. Agents report waypoints and notes through `agentink-cli scout …`; the final Markdown report is saved
   and can be exported.

### 5.5 Work from a remote host

A host daemon on a VPS dials the hub over gRPC; projects and missions can run there and report back.
Status: in progress (INK-19).

## 6. Command line

`agentink-cli` talks to the hub on its Unix socket. Exit codes: 0 ok, 1 error, 2 usage, 3 hub unreachable.

| Area | Commands |
|---|---|
| Questions | `ask`, `answer`, `inbox`, `withdraw` |
| Specs | `spec ls\|show\|new\|move\|level\|log\|sync`, `plan ls\|next`, `module ls` |
| Missions | `mission ls\|preview\|launch\|show\|resume\|reopen\|focus\|stop`, `review show` |
| Research | `scout ls\|show\|new\|launch\|step\|note\|ask\|report\|stop\|equipment` |
| Knowledge | `graph [status\|enrich\|install]`, `report` |
| Projects and hub | `project add`, `village …`, `device …`, `host …`, `status`, `hook`, `mcp` |

## 7. Worlds

A world pack bundles look, vocabulary, story and map layout. `forest` is the default ("Leśny zielnik":
parchment and forest green, e-ink and OCR friendly, see `DESIGN.md`). `edo` and `rome` ship as packs;
`rome` adds campaigns and an empire map. Core capabilities (missions, inbox, specs, orders, knowledge,
steward, expeditions) are world-agnostic; a world only re-skins and renames them.

## 8. Desktop and distribution

| Shell | Technology | Status |
|---|---|---|
| `agentink-tauri` | Tauri, system WebView, private hub as a sidecar | shipped (packages and CI), built on request |
| `agentink` (Wails) | Wails, system WebView | Linux, the default desktop application (ADR 0055) |
| `agentink-gpui` | GPUI Kit, native | optional, built on request |
| `agentink-web` | Browser against a Kubernetes deployment | shipped as manifests |

Linux installs come as a user archive, DEB, AppImage or Arch package; macOS ships release binaries only;
Windows is a build target but the hub still lacks Windows IPC. See
[`desktop-requirements`](../architecture/desktop-requirements.md) for libraries and data paths.

## 9. What the owner can rely on

- **Local first:** the event log is the truth, in plain files; the index can always be rebuilt.
- **No blocking dialogs:** agents ask through the Inbox, never through a terminal prompt.
- **Handwriting is data:** nothing written on a reader runs as a command.
- **One writer:** a single `agentinkd` per profile holds the lock on the data.
