# 0022 — A daemon on a rented machine dials the hub over gRPC, and the hub keeps the one copy

- **Status:** proposed
- **Date:** 2026-12-19
- **Spec:** [INK-19](../specs/INK-19-remote-agents-on-a-vps-through-a-host-daemon.md) · **Decision point:** Q1, Q2, Q6, Q9, Q20, Q28 (with Q14–Q19, Q21–Q27)

## Context
The owner wants agents to run on a VPS while the hub stays on the Mac. Today a
mission works only where the hub is: the directory, the agent's program, the
hooks and the answers all go through the Mac's disk and its Rex
(`internal/agents/dispatchmission/handler.go:223-261`). The Mac sleeps, so the
link between the two will break for hours while the agent works.

Earlier decisions stand in the way, each for a reason that held on one machine:

- No spool: a record made while `agentink-service` is down is dropped, and `agentink-cli ask` fails
  (ADR 0016, decision 6; ADR 0005, *Single writer* and alternative D3 C).
- Protobuf and gRPC rejected as a second description language for six JSON files,
  and contract types written by hand (ADR 0008).
- The files in the repository are the only durable source of a spec, Obsidian is
  a best-effort backup, and live two-way sync was rejected (ADR 0012, decisions 2
  and 5, alternative D2).
- One composition root, `internal/app`; a bus with no retry queue; everything the
  hub knows is in the log (ADR 0001).
- A lost agent becomes `failed` after a few probes
  (`internal/agents/watchmissions/worker.go:176`), which on a broken link would
  fail every healthy mission.

The AgentInk repository is public, and an agent's branch goes there (Q13 B). The
first plan put a deploy key on the machine and a GitHub rule on `main`. A trial
on 2026-12-19 showed that a deploy key added by the owner passes every bypass the
owner has; the only rule that stops it stops the owner too.

What this record changes in them, for host missions and nothing else:

| Record | Today | With a host |
|---|---|---|
| 0001, *Bus* and *Consequences* | no retry queue; what is not in the log is a bug | the link has durable queues, and cursors, notes and rejected texts are files beside the log |
| 0001, composition | `internal/app` alone | `internal/hostd` on the machine |
| 0005, *Single writer*, D3 C | `agentink-cli ask` exits 3 without `agentink-service`; no spool | on the machine the daemon takes the question and keeps it |
| 0008 | no protobuf; types by hand | `host.proto` and generated types for the link |
| 0012, decision 2 | files in the repository are the only source | notes written on a host have their source in the hub's data |
| 0012, decision 4 | the panel's port and the socket | a third listener, for machines only |
| 0012, decision 5, D2 | the vault is a backup, no two-way sync | the hub also reads a spec's notes back, at the start of an actor and while a note waits |
| 0013, decision 3 | three missed checks fail a mission; Stop acts on a recorded block | the daemon says how a mission ended; Stop is a command that waits |
| 0016, decision 2 | hooks are added at launch by the hub | the machine has account-wide hooks, installed once |
| 0016, decision 3 | activity content in one place, `agentink-service` its only writer | it also waits in the machine's spool, masked; deleting history on the Mac does not reach it |
| 0016, decision 6 | no spool | a spool of 256 MB |
| 0016, decision 7, RQ1 A | `flow.sh` writes the board and `_index.md`; the hub's copier does not | on a machine `flow.sh` writes notes into a folder, and the hub carries them to the vault |
| 0021 | a session can run `agentink-cli module ls` | not on a machine; a mission gets the block at launch |

One wake-up for a round of answers (ADR 0013, decision 4) stays as it is.

## Decision
- **The machine dials, the hub listens on loopback.** `agentink-cli host run` on the VPS
  connects to a separate port of `agentink-service`, off by default, bound to 127.0.0.1 only.
  The way there is an SSH tunnel that the Mac opens (`ssh -R`, Q24 A). The port
  serves one gRPC service, `HostLink`, and nothing of the panel or the Inbox.
- **gRPC with protobuf, for this link alone** (Q20 C, against the recommendation
  of plain HTTP with JSON). `contracts/host.proto` is the source, the generated
  code is committed in `internal/platform/hostpb`, and a test in the gate catches
  a stale one. Documents that have a JSON Schema keep it and travel as bytes.
- **The link is durable on both sides.** The daemon keeps what it has to send on
  disk until the hub has answered for each item; the hub keeps commands until the
  daemon reported an outcome. Items are numbered per process start (an epoch and a
  number), so a side restored from a copy does not mistake new things for old
  ones; at every connect the two also compare their missions. A command runs at
  most once. On the Mac there is still no spool.
- **For the agent the daemon is the hub.** It serves the same routes on a local
  socket, so `agentink-cli` and the hooks do not change. It builds the brief and the
  command itself, from the clone, the skills and the profiles of its own machine.
- **No connection is a state of the machine.** Missions on it stay as they are.
- **The hub keeps the one copy of a spec and of the notes written on a host.** It
  writes new spec files and whole bodies; the fields at the top change only by the
  same rules as today. A change travels with the text it was made from, so the hub merges two
  versions, and a version that lost a line is kept and shown. Obsidian can be off: then the notes
  live on the hub and are read in the panel (Q26 A). When it is on, it gets a copy
  and gives the owner's corrections back (Q18 A).
- **The machine cannot write to GitHub; the hub pushes, and only `agentink/*`**
  (Q28 A). After each turn with a commit the daemon names the commit, the hub
  fetches it over the SSH way the Mac already has, into a bare repository of its
  own, and pushes the mission's branch with the owner's access. The hub takes the
  branch name, the GitHub address and the SSH address from its own side. A push
  with a suspected key, a spec file, a change under `.github/` or a commit from
  the owner's own terminal session waits for the owner (Q15, Q17, Q27 A).
- **A pane is not the mission.** Rex brings a pane back with an idle shell in it, so
  the daemon remembers the agent's process and types only into that one.
- **`internal/hostd` is a second composition root** beside `internal/app`, and
  `hosts` is a new context.
- **A machine sees only what the Mac granted.** One token per machine, held as a
  hash, revocable; projects are granted from the Mac.

New dependencies: `google.golang.org/grpc`, `google.golang.org/protobuf`,
`google.golang.org/genproto/googleapis/rpc` and the generator
`protoc-gen-go-grpc`, recorded in `ACKNOWLEDGMENTS.md`.

`e2e/hostprobe` is a module of its own with a `main` outside `cmd/`: a measuring tool
for the probe machine, never shipped, so ADR 0002's rule does not cover it.

## Alternatives
- **HTTP with JSON, numbered batches and a held request.** It passes any tunnel,
  reuses the schemas and adds no dependency. It was the architect's
  recommendation; the owner chose gRPC.
- **WebSocket with JSON.** One connection both ways, but the numbering, the
  replay and the liveness check would all be ours, and a library is still needed.
- **SeaweedFS as a shared file system** (the owner's idea, read from its
  documentation). Files would appear on both sides, but it knows nothing of
  missions, questions or answers, so the link would still be needed. It needs its own
  servers: one shared store is out of reach for one side whenever the link is cut,
  and two stores kept in step (`weed filer.sync`) document "last flush wins" and no
  kept copy of the version that lost. Git over a network mount is a risk of its own.
- **Tailscale in place of the tunnel.** The link comes back by itself, at the
  price of an account, an installation on both machines and rules that keep the
  VPS from the Mac's other ports. It stays possible: only the address changes.
- **The hub dials the VPS.** Nothing waits for a sleeping Mac, but the VPS would
  need an open port or the Mac a key with a shell, and questions asked in the
  night would have nowhere to go.
- **The hub itself on the VPS.** One place that never sleeps, but it moves the
  specs, the Inbox and the notes off the Mac, or keeps two hubs in step.
- **A GitHub App on the machine, with a rule for everything but `agentink/*`.** The
  branch would be on GitHub in the night too. It needs an app, an installation and
  a rule in every repository, a trial that the app does not pass the rule as the
  key did, and a paid plan for private repositories; its token could also merge
  and release through the API.
- **A second public repository for the machine's branches.** A key that reaches
  only that one, at the price of a repository for each project and no pull request
  without moving the branch by hand.
- **A deploy key and no rule.** Least work; whoever takes the machine can rewrite
  the public `main`.
- **A worktree for each mission.** Git refuses one branch in two directories,
  so the second mission of a spec would not start.

## Consequences
- An agent works through the night without the Mac: its questions, timeline and
  notes arrive when the link is back.
- There are two description languages in `contracts/`, a generator to keep at a
  pinned version, and about 6 MB more in each binary. A quick Cloudflare tunnel
  cannot carry the link.
- gRPC remembers nothing for us. A broken stream and a doubtful `Push` are
  repaired by the numbers and the ledgers, and that code is ours to keep right.
- The machine's token can change every spec of a project granted to it, because
  the agent runs under the same account. This is recorded in
  `docs/architecture/security.md`.
- While the Mac is awake, what an agent commits is public within a turn. While it
  sleeps, the commits are on the machine only and are lost with it. A held push is
  already on the Mac, and so is a key that was found in it, until the daily sweep.
  The key check knows patterns, not secrets.
- The hub writes to GitHub as the owner for the first time (`internal/platform/gitrepo`
  only reads today, and still does), and git on the Mac reads
  packs made on a machine we do not trust. A workflow file on a pushed branch would
  run there and could give itself write access, hence the hold on `.github/`. Once the
  repository has CI, code from such a branch runs in it.
- With Obsidian off, the hub's data directory holds the only copy of the notes
  written on a host. It is in neither git nor iCloud, and the panel cannot edit them.
- What the hub accepted after its last backup is lost with it: the machine has
  already dropped those items.
- After a silent cut the machine's `sshd` holds the old port until it notices.
  The installer prints a setting that shortens this to about half a minute; the
  owner has to run it with `sudo`. The interval must be shorter than the daemon's
  longest pause between reconnects: every knock on the port puts the check off, and
  with 15 s against a pause of 10 s `sshd` never let go (measured).
- Spec files are kept out of the agent's branch by a git flag, and `git merge
  origin/main` then refuses when `main` changed the same spec. `agentink-cli host
  merge-main` is the way around it.
- A spec is closed on the Mac only: closing commits to `main` and writes the vault.
- The Linux trial ran on 2026-12-19 and 20: Rex, the hooks, the tunnel and the stream
  work. The account needs lingering, or everything ends at logout; a machine with 4 GB
  needs a guard for the user manager. The installer prints both, and the owner runs
  them with `sudo`.
- The gate runs on an OrbStack machine, so a sleeping Mac and a real network are
  not proved by it.
- To be verified at the gate: a five-minute cut loses and doubles nothing, a
  restored hub still launches, no token or profile variable leaves the Mac, and
  missions on the Mac behave as before.
