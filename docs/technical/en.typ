#import "lib.typ": *
#set text(lang: "en")

= Overview and design principles

AgentInk is a local-first hub that lets one person steer many coding agents across many repositories.

The core is one question-and-answer loop:

+ An agent asks a question with `agentink-cli ask`.
+ The hub places it in the Inbox and, optionally, renders it as a page for an e-ink reader.
+ The owner answers in the web panel or by hand on the reader.
+ The hub writes the confirmed answer into the spec file and wakes the waiting agent.

Around the core sit a project "village" with a quest board, live missions, research expeditions (Scout), campaigns, an AI assistant (Estate Steward) and an MCP server.

#note([About this document], [State on 23 December 2026: branch `develop`, commit `1a551b6`. It consolidates the former notes from `docs/research/archive/` and checks them against the current tree. What was not verified is listed in section 13 and appendix B.])

== Design principles

#tbl((auto, 1fr),
  [Principle], [Meaning],
  [Events are the truth], [An append-only `events.jsonl` per project is the only durable history. Indexes and projections are rebuilt from it (ADR 0005).],
  [One writer], [A profile has exactly one `agentink-service` process that writes. Other clients talk to it.],
  [Bounded contexts and slices], [`internal/<context>/<slice>` with `command`, `handler`, `events`; a slice imports only its own `domain`, `platform` and the contracts. `internal/arch` enforces the rule (ADR 0001, 0002).],
  [Contracts first], [JSON Schema in `contracts/` is validated on both the Go and the Python side (ADR 0008).],
  [Handwriting is data], [Recognised text stays in `ocr.json` and answer events. A prompt to an agent carries only the question id and the `agentink-cli answer` command.],
  [Clean-room provenance], [No code from reference projects; `just provenance` must stay clean (ADR 0003).],
  [No build step for the panel], [Static ES modules embedded with `go:embed`; strict CSP, no `innerHTML`, no inline styles (ADR 0012).],
  [Local by default], [Loopback or Tailscale listeners, device tokens, secrets never in logs or events.],
)

= System architecture

#figure(kind: image,
  block(width: 100%, [
    #layer("Clients", [Tauri 2 shell (primary)], [Wails 3 / GPUI (experimental)], [Browser panel], [`agentink-cli` CLI, hooks, MCP])
    #v(4pt)
    #layer("Hub `agentink-service` (Go, CGO)", [HTTP/SSE API and embedded panel], [Event bus, projections, async workers], [Unix socket (local IPC)], [WebDAV share for readers])
    #v(4pt)
    #layer("Storage", [`events.jsonl` per project (truth)], [`hub.duckdb` (rebuildable index)], [Config files, attachments, pages])
    #v(4pt)
    #layer("Helpers", [`inkworker` (Python, OCR stub)], [Typst 0.15 page renderer], [Agents: rex, claude, pi, codex, agy], [Scout Lab (OpenShell, Docker, Marimo)], [Encoder inference (FastAPI)])
  ]),
  caption: [Runtime layers. Everything left of the hub is a client; everything below it is optional or rebuildable.],
)

== Bounded contexts

#tbl((auto, 1fr),
  [Context], [Slices and content],
  [`agents`], [`dispatchmission`, `deliveranswer`, `recordactivity`, `deleteactivity`, `watchmissions`; `RexRuntime` today, `APIRuntime` planned (ADR 0013)],
  [`inbox`], [`askquestion`, `getquestion`, `listinbox`, `confirmanswer`, `withdrawquestion`],
  [`pages`], [`renderpage`: Typst PDF with answer zones (ADR 0006)],
  [`projects`], [`registerproject`, `listprojects`, `village`; project `place` links a city to a map location (ADR 0032)],
  [`specflow`], [`registerspec`, `movespec`, `setlevel`, `logspec`, `manageplan`, `manageworkflow`, `syncskills`, `syncworkspace`, `watchspecs`, `obsidianbackup`],
  [`scout`], [expeditions, equipment vault, sandbox runner (ADR 0014, 0015)],
  [`hosts`, `hostd`], [registry of remote machines and the daemon on a rented machine that dials the hub over gRPC (ADR 0022)],
  [`steward`], [Estate Steward chat and provider-agnostic AI providers (ADR 0018)],
  [`knowledge`, `orders`], [decision graph (DuckPGQ), session resume, business report; prompt library and base plans (ADR 0019, 0020)],
  [`worlds`], [active world (forest, edo, rome); server-owned, default `rome` (ADR 0029)],
  [`platform`], [`activitylog`, `api`, `bus`, `client`, `config`, `duckindex`, `eventlog`, `httpapi`, `redact`, `specguard`, `textclip`, `webdav`],
)

Two execution rules:

- Domain transitions are pure `Apply` and `Decide*` functions without I/O (decider pattern). Mission execution sits behind the `Runtime` interface.
- Live side effects (Obsidian backup, answer delivery, Rex triggers) subscribe through `bus.React` on bounded async workers drained in `App.Close()`. They default to off in tests.

== Question and answer flow

#flow([Agent: `agentink-cli ask`], [`askquestion` writes `QuestionAsked`], [Inbox + page render + WebDAV], [Owner answers (panel or ink)], [`confirmanswer` -> spec file], [`deliveranswer` wakes agent])

Two answer paths exist: direct in the browser panel (ADR 0012) and handwritten on a reader. The handwritten path ends in OCR, which today runs the `stub` engine. Choosing a real recognition engine is the largest functional gap (section 13).

== Contracts

Seventeen JSON schemas live in `contracts/`. A mirrored name registry exists in `contracts/contracts.go` and `worker/inkworker/contracts.py`.

- Questions and answers: `question`, `answer`, `ocr`, `page`, `zones`
- Flow and events: `event`, `workflow`, `decision-pack`, `skills`, `profiles`
- Worlds and map: `world`, `empire-map`, `landmarks`, `characters`, `campaigns`, `explorers`
- Inference: `inference`

= The hub and the CLI

== `agentink-service`

One Go binary. At start it opens the data directory and rebuilds the DuckDB index from the event logs. Then it serves:

- HTTP (default `127.0.0.1:11975`, `off` disables),
- a Unix socket for local IPC,
- an optional WebDAV share for readers,
- its own async workers.

=== Dependencies

Go 1.27.5 — direct dependencies (`go.mod`):

- `duckdb-go/v2 v2.20001.0`: index, analytics, DuckPGQ (needs `CGO_ENABLED=1` and a C toolchain),
- `oklog/ulid/v2 v2.1.2`, `santhosh-tekuri/jsonschema/v6 v6.0.3`, `skip2/go-qrcode da1b6568686e`,
- `golang.org/x/net v0.65.0`: WebDAV.
- `google.golang.org/grpc v1.86.0`, `protobuf v1.36.12`,
  `genproto/googleapis/rpc` (`b14227669459`): host daemon connection to the hub.

The SSE client uses the standard library (ADR 0018).

=== Flags

Each flag has an environment twin (appendix A).

#tbl((auto, 1fr),
  [Flag], [Meaning],
  [`--data`, `--socket`], [data directory, Unix socket],
  [`--http-listen`, `--webdav-listen`], [panel and share listen addresses],
  [`--render`, `--rex-bin`], [page rendering, Rex orchestrator],
  [`--enable-agent-launch`], [opt-in for live agent and sandbox starts],
  [`--max-active-missions`], [concurrent mission cap (default 4)],
  [`--obsidian-backup`, `--watch device=path`], [vault backup, polled device folders],
  [`--profiles-file`, `--skills-file`, `--skill-dir`], [agent allowlist, skill rules and roots],
  [`--steward-offline`], [Steward without model calls],
  [`--log-level`, `--log-format`], [`slog` level, `text` or `json`],
  [`--web-dir`], [serve the panel from disk (development only)],
)

=== Lifecycle

The hub follows the house rules: managed `lifecycleUnit`s, idempotent `Close()`, a bounded shutdown context, `/healthz/live` and `/healthz/ready`, panic recovery and access logs without bodies or query strings.

== `agentink-cli`

A client, never a second daemon.

#tbl((auto, 1fr),
  [Group], [Commands],
  [Questions], [`ask`, `answer`, `inbox`, `withdraw`],
  [Specs], [`spec` (`ls`, `show`, `new`, `move`, `level`, `log`, `sync`), `plan`],
  [Missions], [`mission` (`ls`, `preview`, `launch`, `show`, `resume`, `reopen`, `focus`, `stop`)],
  [Knowledge], [`graph`, `report`, `scout`, `module ls`],
  [Remote machines], [`host` (`add`, `ls`, `ssh`, `allow`, `revoke`, `join`, `run`, `status`, `retry`)],
  [Projects], [`project` (`add` with `--place`, `list`), `village`, `device`],
  [Integration], [`hook`, `hook install`, `mcp`, `status`],
)

Hooks always exit 0 within one second and mask secrets. `agentink-cli hook install` writes hooks for Claude Code, Pi and a Codex dialect.
=== Mission queue and isolation (ADR 0033)
`inkd.lock` prevents a second hub from owning the data directory. On restart the hub restores the queue from event logs, not DuckDB, and waits for listeners and Rex readiness. A mission reserves the resolved project directory and its subdirectories until its end is confirmed.

`folder` means the directory is busy; `folder_unsure` means the previous mission may still be running. Other waits indicate capacity (`slots`), unavailable Rex (`runtime`) or disabled launches (`launching_off`).

`agentink-cli mission launch --worktree` branches from project HEAD as `agentink/<mission-id>` in `.agentink/worktrees/<mission-id>`. Spec-leading missions cannot use this option yet. Cleanup protects live or unconfirmed missions and dirty, untracked or unmerged work. Use `--share-folder` on `launch` or `reopen` only to deliberately share a directory.

=== Changes and review (ADR 0034)
`recordchanges` and `gitrepo` supply authorship evidence. `mission_changes.go` distinguishes mission work (`mission`), other changes since launch (`other`) and pre-existing changes (`before`). Timing alone does not prove authorship. The panel writes one open review per mission. A comment can become outdated when its line changes.

*Send Back* delivers IDs and `agentink-cli review show <review-id>`, not the comment text. Retry explicitly after `ReviewDeliveryFailed`. *Accept* stops the mission by default without editing files or merging branches.

== Remote machines

ADR 0022, INK-19, a proposal being implemented. Claude Code agents may run on a rented machine (VPS) while the hub stays local.

- The daemon `agentink-cli host run` on the machine dials the hub over an SSH tunnel and gRPC. The hub listens on `--host-listen 127.0.0.1:PORT` (off by default).
- `agentink-cli host add` registers a machine and `host join` exchanges the one-use code for a token. `host allow` grants a project and `host revoke` withdraws access.
- When the link drops, the daemon keeps durable queues on disk (limit `--spool-mb`, default 256) and sends them afterwards.
- The result comes back as a branch in the repository, which the local machine pushes.
- The single-writer rule holds: the one copy of the events is on the hub.

== Module map

ADR 0021 (accepted), INK-17. The owner marks project paths as modules with an importance and a priority in the panel. Only the panel writes the map. An agent receives it in its start prompt (for information) and `agentink-cli module ls` reads it. A module may point at a path in another project.

== Agent integration

- Skills (`spec-flow`, `spec*`, `agentink-cli`) are embedded and synchronised with `agentink-cli spec sync` to the `claude`, `pi` and `codex` targets.
- The Estate Steward uses local CLIs (Claude Code, Antigravity `agy`, Pi, Codex) or OpenAI-compatible gateways (OpenRouter, Cloudflare Workers AI, Gemini, LM Studio, custom).
- Model calls always go through `agentink-service`, never from the browser. Keys live in `<data>/steward.json` with mode `0600`.

= Web panel

The panel is a set of static ES modules in `internal/web/assets`, embedded in `agentink-service`.

- No bundler and no `node_modules`. Node is used only for `node --test` (101 tests) and `node --check`.
- Embedded libraries: PixiJS 8.9.2 (village and maps), CodeMirror 6 (review diffs, JSON viewer, Markdown), an in-house Mermaid-to-SVG renderer, and the fonts Vollkorn, Nunito and Caveat.
- Strict CSP (`default-src 'self'`) forbids inline styles and dynamic HTML. Helpers such as `el(tag, props, ...children)` build the DOM.

== Views

#tbl((auto, 1fr),
  [View], [Purpose],
  [World Map], [projects as cities; in worlds that have an empire map this is the single map (zoom, pan, labels revealed by importance and zoom); city card with *Open city*, *New mission* or *Found a city here*],
  [Village], [per-project island with buildings bound to workflow stages; Build Mode; five layout styles],
  [Missions, Inbox, Board], [live agent missions with timeline and CodeMirror change review; questions grouped five ways; the quest board for specs],
  [Zen Mode], [Ctrl+\\ or the *Zen* button: active agents in horizontal tabs with a Chat, Stream, Diff switch, five states and Neovim-style shortcuts (INK-23, closed)],
  [Orders, Plans, Knowledge], [prompt library, base plans (`docs/plans/*.md`), decision graph and session resume],
  [Expeditions], [Scout research expeditions with sandbox and Marimo; *+ New Expedition* is the form for a custom mission],
  [Campaigns], [world-owned campaigns and characters (separate tab since INK-48)],
  [Settings], [routable view with an anchor rail (ADR 0026), AI rules, routers and gateways (ADR 0028)],
)

Language (Polish, English) and light or dark theme are switched in the profile dialog. Polish strings live in `steward/i18n.js` and are applied through `data-i18n*` attributes.

= Worlds, map, cities and campaigns

== Worlds

A *world* is a data pack, not code (ADR 0029). `worlds/<id>/world.json` is validated by `world.schema.json` and declares vocabulary, theme, art, landmarks, characters, campaigns and, optionally, an empire map.

- Packs are limited to 100 MiB (`TestWorldPacks`). Three ship: Forest, Edo and Rome (about 3.6 MB).
- Exactly one world is active. The server owns the choice (`PUT /v1/world`, event `WorldSelected`), because a browser-owned choice once raced with SSE events (INK-43).
- Rome has been the default since 21 December.
- Scout is a capability, not a world. A world only renames it.

== Empire map

`worlds/rome/empire-cities.json` lists 316 places. Each has an id, Polish and English names, longitude and latitude, kind, tier and pixel coordinates on a 3652x2319 image.

The viewer (`map-viewport.js` for the maths, `empire-map-view.js` for the DOM) starts at 0.8x of the fit-to-view scale. It centres an axis the image does not fill and never zooms out beyond that minimum.

== Cities are projects

ADR 0032, INK-48. A project may carry an optional `place` id (lowercase `[a-z0-9-]`, up to 64 characters).

- It is stored through `POST /v1/projects` and `agentink-cli project add --place`.
- The *Add City* dialog offers a searchable list (places already taken are marked) or a click on the map.
- A city card offers *Open city* and *New mission* for the bound project.

== Campaigns

ADR 0030. Campaigns turn Scout expeditions into world-flavoured quests. They live in their own tab. Rome's former "explorers" art set was removed; the generic `explorers` contract is kept.

= Desktop shells

#tbl((1.8cm, 4cm, 3cm, 1fr),
  [Shell], [Technology], [Status], [Notes],
  [Tauri 2], [Rust, `tauri 2`, `tauri-plugin-shell`, Tokio, system WebView], [primary (ADR 0041)], [`just tauri-build`; starts a sidecar `agentink-service`, loads its verified loopback origin, stops its own child with a pidfd on Linux],
  [Wails 3], [Go, `wails/v3 v3.1.0`], [experimental, Linux (ADR 0024)], [GTK 4 and WebKitGTK 6; `just wails-build`],
  [GPUI], [Rust, `gpui-kit`, `gpui-webview`, `wry`], [experimental, Linux (ADR 0025)], [`just gpui-build`],
)

- None of the shells opens DuckDB or duplicates the panel.
- Preview mode (`--preview`) uses a temporary profile and never joins a regular session.
- Windows is not a production target: the hub lacks a named-pipe transport for local IPC.

= Data, profiles and storage

#tbl((3cm, 1fr, 3.6cm),
  [Item], [Location (relative to the data directory)], [Treatment],
  [Event logs], [`projects/<slug>/events.jsonl`], [source of truth; back up],
  [Index], [`hub.duckdb`], [rebuilt at start; not a backup; mode 0600],
  [Configuration], [`profiles.json`, `skills.json`, `steward.json`, `scout-equipment.json`, `orders.json`], [secrets 0600; never commit],
  [Generated or imported], [`pages/`, `dav/`, `render/`, `attachments/`, `workflows/`, `activity/<mission>/`], [keep what cannot be recreated],
  [Scout labs], [`scouts/<id>/lab/`], [keep notebooks and results],
  [Socket], [`$XDG_RUNTIME_DIR/agentink.sock`, fallback `<data>/agentink.sock`], [session resource; never copy],
)

- User repositories stay outside the data directory and remain the source of the spec and plan projections.
- A profile may have only one writing process.
- Back up with the hub stopped.

== Today

The data location depends on how the hub is started, so switching interface can look like data loss:

#tbl((1fr, 1fr),
  [Start method], [Default data directory (Linux)],
  [Direct `agentink-service`], [`~/.local/share/agentink`],
  [Tauri / Wails / GPUI], [`~/.local/share/com.aispiritlabs.agentink[.wails|.gpui]/hub/data`],
  [Web as user service], [`~/.local/state/agentink-web`],
  [Web from DEB (system)], [`/var/lib/agentink-web`],
  [Manual system service], [`/var/lib/agentink`],
)

== Direction: named profiles

INK-49, ADR 0043, proposed. One operating-system user owns several named profiles under `…/agentink/profiles/<name>/`. Each profile is self-contained and has one hub.

- Resolution order: `--profile`, `AGENTINK_PROFILE`, stored `active-profile`, then `default`.
- `--data` means a custom unnamed profile. Preview is an ephemeral profile. Import copies explicitly and never merges.
- A separate, optional `agentink-server` package would run a dedicated service identity, with no implicit multi-user support.
- The personal layout follows XDG (config, data, state, cache, runtime). Moving `hub.duckdb` to the cache directory needs code changes and a verified full rebuild.
- Existing Web DEB installs keep their mode until an administrator opts in.

Open Clarify questions Q1-Q4 concern the layout, the fate of the two existing directories, where the active profile is stored, and concurrent profiles.

= Scout and the sandbox lifecycle

`agentink-service` orchestrates the lab from the host. NVIDIA OpenShell runs the Marimo editor and a Python 3.14 notebook inside a container. The Scout research agent is a separate process, so stopping an expedition does not stop its lab.

Three signals mean different things:

- `config.status`: provisioning,
- `runner_state`: last managed operation, or one inferred from a port probe,
- `marimo_reachable`: latest loopback HTTP answer.

#flow([Provision: files on host, event `ScoutSandboxProvisioned`], [Start: docker build, OpenShell create + forward], [Probe port 2718, 35 s], [Edit: save on host, best-effort upload], [Stop: sandbox kept])

== Provisioning

`POST …/sandbox/init` generates `<data>/scouts/<id>/lab/` with a Dockerfile, `pyproject.toml`, OpenShell policy, notebook, tests and the report copy. No container starts. Refreshing the template overwrites generated files.

== Start

Requires `--enable-agent-launch`, a prepared lab, Docker and OpenShell.

- Limits: image build 5 min, create 2 min, readiness 35 s at 500 ms polls.
- HTTP 200-499 counts as reachable. This does not prove the service identity.
- A readiness timeout leaves an already created detached instance running.

== Editing

`PUT …/sandbox/file` saves on the host, then tries to upload. A failed upload returns a warning and does not undo the save. There is no continuous two-way sync.

== Stop

Stop cancels startup, drops forwarding and stops the sandbox, keeping both sandbox and workspace. Restart reuses an existing instance instead of deploying the new image.

- Closing the browser does not stop anything.
- A graceful hub shutdown does not stop detached instances.
- After a hub restart nothing is reconciled with OpenShell.

== Isolation

By policy:

- UID/GID 1500, read-only `/app`,
- writable only `/sandbox`, `/home/sandbox`, `/tmp`, `/dev/shm`,
- Landlock in `best_effort` mode,
- egress limited to read-only PyPI and the GitHub API (arXiv opt-in).

#note([What was not checked], [This comes from code reading. No sandbox was launched to confirm enforcement, forwarding or restart behaviour. OpenShell is currently not installed on the development machine (stable 0.1.13 is used only for the encoder task).])

= Encoder inference and model choice

INK-46/47 and ADR 0031 add a CPU-only FastAPI service. It returns vectors (bi-encoders) and pair scores (cross-encoders) for four pinned Hub models. It is infrastructure under `deploy/encoder-inference/{server,k8s,openshell}` with contract `contracts/inference.schema.json` and no change in `internal/`.

== How the service works

- `ModelRegistry` loads lazily, evicts by LRU and keeps at most two models.
- `HF_HUB_OFFLINE=1` at runtime. Weights live on a PVC filled once by a download Job.
- Access: bearer token from a Secret, NetworkPolicy allowing only labelled client pods.
- The process runs non-root on a read-only root filesystem.
- OpenShell sandboxes reach it through a provider that injects the token.

== Model choice

#tbl((2.3cm, 4.6cm, 2.6cm, 2cm, 1fr),
  [Role], [Model], [Size], [Licence], [Why],
  [Default bi-encoder], [`OPI-PIB/PolDense-150M`], [149 M, 596 MB], [gemma], [PIRB NDCG\@10 61.07, best below 200 M],
  [Default cross-encoder], [`sdadas/polish-reranker-base-ranknet`], [124 M, 498 MB], [Apache-2.0], [PIRB-Rerankers 60.32],
  [English-leaning pair], [`Qwen3-Embedding-0.6B`, `Qwen3-Reranker-0.6B`], [596 M each], [Apache-2.0], [clean licence; PIRB only 50.71, so not default for Polish],
  [Fallback (no Gemma)], [`multilingual-e5-base` + `bge-reranker-v2-m3`], [279 MB int8 + 2.3 GB], [MIT / Apache-2.0], [mature, ONNX; weaker Polish],
)

Rejected as defaults:

- `jina-*` (CC-BY-NC-4.0),
- EmbeddingGemma (gated),
- `bge-m3` as bi-encoder (large for its score),
- models that need `trust_remote_code`.

Risks to settle on the owner's own data:

- PolDense documents only Polish, while the owner's documents mix Polish and English.
- The `gemma` licence is not OSI and its use policy passes to derivatives. It needs an ADR and an `ACKNOWLEDGMENTS.md` entry before distribution (INK-46 question 2).
- Figures come mostly from model authors. Latency and memory were *not measured* (no `torch` in the research environment).

== Learning

Base weights stay frozen. Training produces an adapter or a new version beside it.

- Bi-encoder: `MultipleNegativesRankingLoss` (cached variant for small memory), `MatryoshkaLoss` where supported.
- Cross-encoder: BCE or RankNet with hard negatives from the bi-encoder.
- Cheapest start: a logistic head or small MLP on frozen vectors (`partial_fit`), class centroids and kNN, or a LightGBM ranker over BM25, score and freshness.

Guards:

- low learning rate or LoRA, replay data, weight interpolation,
- re-embed after every training run; version vectors by `model_id + adapter_id + prefix`,
- train only on text pairs; never feed handwritten content to an agent prompt,
- split evaluation by document,
- promote an adapter only if nDCG\@10 rises by a threshold and a general control set does not fall.

== Evaluation plan

- *Data:* about 120 queries (half Polish, half English, some mixed, 20 hard cross-language) over chunks of the repository's own docs. 70/30 split by document.
- *Metrics:* nDCG\@10, Recall\@5/20, MRR\@10 per language and rerank gain, plus p50/p95 latency, indexing time, peak RAM and disk.

Decision rule:

+ Drop models over budget (p95 above 1 s without reranker, or RAM above 4 GB).
+ Rank by 0.6 PL + 0.4 EN, with English no more than 3 points under `multilingual-e5-base`.
+ When the gap is below 1.5 points, prefer the smaller model and the better licence.
+ Enable a reranker only for a gain of at least 2 points.

= Security, secrets and identity

== Threat model

Source: `docs/architecture/security.md`. Handwriting and anything from a reader is untrusted data.

- Critical steps need the `stamp` zone.
- The share listens only on Tailscale or loopback, with a hashed per-device token.
- Agent permissions stay independent of the hub.
- Mission activity (`0600` files, `0700` directories), orders and device tokens have explicit storage rules.

Implemented controls: strict CSP, `RecoverPanic` and `LogAccess` with normalised patterns, secret masking in hooks and logs, and idempotent mission launch keys.

== Secrets and IAM

Proposed, not implemented. Two kinds of accounts are kept apart: the identity of people who log in to AgentInk (IAM) and the credentials AgentInk uses to reach other systems (secrets).

- Secrets never enter DuckDB, PostgreSQL, JSON files, event history or logs.
- Store: Defne (SQLCipher vault) as the primary store for Personal, and for Server only after unattended start with a separate service identity is proven. Alternatives: Secret Service, Keychain, Credential Manager, `pass`, Bitwarden Secrets Manager, HashiCorp Vault.
- `agentink-service` checks identity, profile, project, operation and target, defaults to deny, then asks a local broker to perform the operation. The agent, model and panel see only results.
- Audit records time, subject, resource, operation and outcome, without bodies.
- Personal derives the owner from the OS account. Server recognises users by OIDC `iss` + `sub` and needs a group source (mapping or SCIM).
- Policies live in a durable `iam/policies.json` written only by the hub, never in the disposable index.

#note([To do], [`steward.json` may hold keys today. Migrate with owner consent, replace values by references and rotate keys if exposure is possible.])

== authentik

Version 2026.11.1 was studied as an optional identity provider for Server, not as a requirement.

- A self-hosted IdP (Python 3.14 and Rust, PostgreSQL 14-18, no Redis) with flows and stages, policies, OIDC, SAML, LDAP/RADIUS/proxy outposts and SCIM.
- Deployable through Compose, Helm or AWS.
- With OpenShell: authentik proves identity (OIDC with PKCE), the gateway checks access, the sandbox enforces isolation.
- This was a static code reading. authentik, Helm and the gateway were never run.

= Toolchain, quality gate and workflow

#tbl((auto, 1fr),
  [Area], [Tools (pins from `go.mod`, `mise.toml`, `Cargo.toml`)],
  [Languages], [Go 1.27.5 (CGO), Rust stable 1.100.1, Python 3.14.11 (worker needs 3.12+), Node 26 for panel tests only],
  [Runner], [`just` 1.59.0 is the single entry point: `build`, `test`, `gate`, `race`, `e2e`, `provenance`, `tauri-build`, `wails-build`, `gpui-build`, `packages`, `package-arch`; `mise` pins tools including `terraform-lsp`, `antigravity-cli`, `oh-my-pi`, `pi` (latest, unpinned)],
  [Go quality (ADR 0040)], [golangci-lint v2.16.0, gopls v0.25.0, Delve v1.28.0, benchstat, govulncheck; installed into the ignored `.bin/go-tools`; optional SonarQube from `infrastructure/compose.sonar.yml`],
  [Python], [uv 0.14.0, ruff, mypy, pytest; Scout Lab image `python:3.14-slim-bookworm`],
  [Containers and cluster], [Docker, Podman, k3d 5.9, kubectl, Helm, Terraform],
  [Not used], [PostgreSQL, SQLite, Redis, Qdrant, React/Vite/Tailwind, Chromium (all rejected or deferred in ADRs)],
)

== Where output lands

- `.bin/`: local binaries (git-ignored),
- `.artifacts/`: packages and release artefacts,
- `ui/tauri/target/`: Tauri build output.

== Workflow

The spec flow: analyst, researcher, architect, developer, qa.

- Specs live under `docs/specs/`, ADRs under `docs/adr/`, architecture notes under `docs/architecture/`. All in English.
- `docs/research/` may be Polish.
- `just gate` (test, lint, provenance) runs before every commit.
- `just e2e` ends each phase and `just race` covers concurrency work.

== External programs

Called by `agentink-service`: `typst` (0.15.x pinned by `major.minor`, required for page rendering), `git`, `rex`, `openshell`, `docker`, `uv`, `obsidian`, the agent CLIs, `ps`, and a native folder picker (`osascript`, `zenity` or `kdialog`). OCR engines such as `tesseract` are not invoked.

= Distribution and deployment

== Installers

The `installer/` directory is grouped by system and distribution. Shared files live in `common/`.

#tbl((auto, 1fr),
  [Path], [Content],
  [`common/`], [`agentink.env`, `install-release.sh`, `openshell-upgrade.sh`],
  [`linux/`], [`build.sh` (curl archives, DEB, AppImage, `install.sh`), `install-user.sh`, systemd units, `agentink-web-cli`],
  [`linux/debian`, `linux/archlinux`, `linux/appimage`], [`build-deb.sh` with `postinst`, `prerm`, `postrm`; `PKGBUILD` with `build.sh`; `AppRun` and runtime licence (digest-pinned Type 2 runtime)],
  [`macos/`, `windows/`], [notes only; release binaries through `just release-mac` and `just release-windows`],
)

== Editions

- *Web*: hub as a service, port 11975.
- *Tauri*: desktop.

Web installs are alternatives: a user service with `systemctl --user`, or a DEB with `DynamicUser` and `ProtectHome=yes`. Switching editions does not migrate data (ADR 0042).

Build output goes to `.bin/`. Installers: `installer/common/`, `installer/linux/`. Systemd: `infrastructure/agentinkd.service`. Scout Lab: `sandboxes/scout-lab/`. Docker/Kubernetes: `deploy/`.

== Kubernetes

ADR 0027, INK-40. `deploy/k8s/base` (StatefulSet, Service, Ingress, NetworkPolicy) with overlays `k3d` and `cluster`, Traefik in front and a trusted-proxy mode in `agentink-service`.

== Platform matrix

#tbl((auto, auto, auto, auto),
  [Variant], [Linux], [macOS], [Windows],
  [`agentink-service` + `agentink-cli`], [ready], [ready (CGO)], [needs pipe transport],
  [Web service], [ready (ADR 0042)], [n/a], [n/a],
  [Tauri desktop], [build and preview], [build and preview], [possible, IPC missing],
  [Wails / GPUI], [experimental], [not implemented], [not implemented],
  [Python worker], [optional], [optional], [needs verification],
  [Scout via OpenShell], [Linux-focused], [optional Docker], [do not assume],
)

== Build prerequisites

- *Linux:* `build-essential`, `pkg-config`, GTK 3 and WebKitGTK 4.1 development packages (Tauri), plus `desktop-file-utils`, `binutils`, `squashfs-tools` for AppImage. Wails needs GTK 4 and WebKitGTK 6.
- *macOS:* Xcode Command Line Tools, Rust, Go with CGO. Build `agentink-service` for the shell's architecture.
- *Windows:* Go with MinGW-w64 or MSVC, Rust MSVC, Visual Studio Build Tools, WebView2.

Acceptance on a clean system: the window starts, panel and events load, the profile survives reopening, and no second process writes to the same directory. Only `amd64` is built today.

= Status, risks and open issues

== Spec status

#tbl((auto, 1fr),
  [INK], [Status · 2026-12-23],
  [2, 5, 9, 24, 25, 26, 28, 29, 40, 42, 46, 47, 49, 50], [todo],
  [19, 41, 43, 44, 45, 48], [doing],
  [15], [blocked],
  [27 · archive], [`step: done`, `status: doing`],


)

== Open issues

+ No real OCR engine, only `stub` (ADR 0007).
The merge passed `just gate` and `just race` (isolated uv environment for Scout Lab).


+ `ACKNOWLEDGMENTS.md` must be synced with `go.mod` and newer assets (Pillow, numpy, FastAPI, sentence-transformers, Tauri, Wails, GPUI).
+ Sandbox direction (Scout/OpenShell versus encoders) is undecided.
+ Profiles (INK-49) and secrets/IAM are designs only.
+ The `uv` pin differs in four places (`mise.toml` and Dockerfile 0.14.0, Scout Lab range, ADR 0015 `<0.14`).
+ The `gemma` licence question for PolDense.

== Deferred and rejected

- *Rejected:* SQLite, Chromium rendering, React and Vite, two-way Obsidian sync.
- *Deferred:* Qdrant and embeddings beyond the DuckDB step, `supernotelib`, `pypdf`, `opencv`.
- *Parked:* `herdr` and `tmux` adapters.
- *Planned:* the Unbrainrot client, BOOX and Supernote device paths, `APIRuntime`, user-defined workflows.

= Decision records

#tbl((auto, 1fr, auto),
  [ADR], [Decision], [Status],
  [0001-0002], [Bounded contexts, event-driven core, vertical slices; monorepo layout], [proposed],
  [0003], [Clean-room rebuild and provenance], [proposed],
  [0004], [Go module path], [proposed],
  [0005-0008], [Event log format; Typst page rendering; supervised Python worker; JSON Schema contracts], [proposed],
  [0009], [`just` as task runner], [accepted],
  [0010-0011], [Go controller for the evidence-backed workflow; standalone hub integrating with Unbrainrot by contract], [proposed],
  [0012], [Browser-first hub, disposable DuckDB index, direct answers], [accepted],
  [0013], [Generalised workflows, runtime-neutral dispatch, batched Clarify rounds], [accepted],
  [0014-0015], [Scout expeditions, equipment vault, PixiJS map; OpenShell + Marimo sandbox], [proposed],
  [0016], [Mission activity from agent hooks], [accepted],
  [0017-0019], [CodeMirror review; Estate Steward and AI providers; knowledge base and DuckPGQ], [proposed],
  [0020], [Orders context and writable base plans], [accepted],
  [0021 (modules)], [The module map lives in the hub and only the panel writes it], [accepted],
  [0022 (host)], [A daemon on a rented machine dials the hub over gRPC; the hub keeps the one copy], [proposed],
  [0023 (Steward)], [Long-lived Steward CLI sessions, mission telemetry and `DeliveryFailed` visibility], [accepted],
  [0024–0025], [Wails, GPUI], [proposed],
  [0026-0028], [Settings view, Kubernetes behind Traefik, AI rules and routers], [proposed],
  [0029-0031], [World packs; campaigns; encoder inference server], [proposed],
  [0032], [Map cities], [proposed],
  [0033–0034], [Mission isolation, authorship and reviews], [accepted],
  [0035–0036], [Sandbox manager and templates], [proposed],
  [0040–0044], [Go, Tauri, Linux, profiles, binary names], [proposed],
)



= Appendix A: configuration

#tbl((auto, 1fr),
  [Variable], [Effect],
  [`AGENTINK_DATA`, `AGENTINK_SOCKET`, `AGENTINK_HTTP`], [data directory, Unix socket, panel listener (flags win)],
  [`AGENTINK_RENDER`, `AGENTINK_TYPST`], [page rendering on or off; path to Typst],
  [`AGENTINK_WEBDAV`, `AGENTINK_WATCH`], [reader share address; synced folders to poll],
  [`AGENTINK_REX`, `AGENTINK_REX_SERVER`, `AGENTINK_ENABLE_AGENT_LAUNCH`], [orchestrator binary (`auto`, `off`, path); server label; live dispatch opt-in],
  [`AGENTINK_PROFILES_FILE`, `AGENTINK_SKILLS_FILE`, `AGENTINK_SKILL_DIRS`], [allowlist of agent binaries; skill rules; approved skill roots],
  [`AGENTINK_OBSIDIAN_*`, `AGENTINK_STEWARD_OFFLINE`], [vault backup switches; offline Steward mode],
  [`AGENTINK_MAX_ACTIVE_MISSIONS`, `AGENTINK_LOG_LEVEL`, `AGENTINK_LOG_FORMAT`], [mission cap (4); `slog` level; `text` or `json`],
    [`AGENTINK_HOST_LISTEN`], [listen address for remote machines (off by default)],
[`AGENTINK_PROFILE` (planned)], [named profile (INK-49)],
)

= Appendix B: sources and verification

== Sources

Notes from `docs/research/archive/` (removed from the tree in commit `0d31b22`, the content is in git history):

- current architectural stack (21 Dec) and tools and dependencies lists (18 Dec),
- encoder model reconnaissance (21 Dec),
- profiles and data refactoring (20 Dec),
- secrets and IAM, Scout sandbox lifecycle,
- worlds reconnaissance (20 Dec),
- the 19 Dec desktop architecture PDF and diagrams,
- the authentik 2026.11.1 documentation.

Current facts were re-read from `README.md`, `go.mod`, `justfile`, `mise.toml`, `installer/`, `docs/adr`, `docs/specs`, `docs/architecture` and `./.bin/agentink-cli --help`.

== Not verified

- that Kubernetes, the encoder service and the sandbox run in a cluster,
- library versions inside vendored JavaScript,
- any Windows or macOS installer behaviour,

- model latency and quality on the owner's data.
