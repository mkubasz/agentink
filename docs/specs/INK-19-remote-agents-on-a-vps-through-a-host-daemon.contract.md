# INK-19 contract — the host link, the daemon's socket and the panel's routes

What the two builders share. MUST, SHOULD and MAY as in RFC 2119. Deleted at
close; the lasting parts go to `contracts/host.proto`, ADR 0022 and
`docs/architecture/remote-host.md`. Decision numbers are the architect's.

**Words.** *Hub*: `agentink-service` on the Mac. *Host*: a registered machine (`vps-1`).
*Daemon*: `agentink-cli host run` on it. *Item*: what the daemon sends. *Command*: what
the hub sends. *Settled*: an item the hub answered `accepted`, `duplicate` or
`refused`.

## 1. Who owns what

| Part | Package | Owns |
|---|---|---|
| Wire format | `contracts/host.proto` → `internal/platform/hostpb` | messages only, no rules |
| gRPC server | `internal/platform/grpcapi` | limits, keepalive, shutdown, panic, access log |
| Registration | `internal/hosts/enrollhost` | codes, tokens, grants, revoke; the token and protocol interceptors |
| Link, hub side | `internal/hosts/hostlink` | cursors, the command queue, reach, the attention list |
| Branch to GitHub | `internal/hosts/relaybranch` | the fetch from the host, the checks, the push, releases; a bounded worker on `bus.React`, off with no host port |
| Link, host side | `internal/hostd` | spool, command ledger, socket, worktrees, the ready ref; a second composition root |
| Launch on a host | `internal/agents/dispatchmission/host.go` | `Handler.Launch` hands over here at its start when the request names a host |
| Stop, keys, state | `internal/agents/domain/host_runtime.go` | `HostRuntime`, for missions with a `host` |

`Handler.Launch` MUST NOT build argv, resolve skills or check a directory for a
host mission, and `LaunchRequest` stays as it is: `host.go` sends a `HostCommand`.
`HostRuntime.Launch` returns an error; `Inspect` answers *unknown*.

Contexts do not import each other. `internal/app` joins them through these:

```go
// internal/hosts/hostlink: one sink per item kind, adapters in internal/app.
// Apply is atomic: it wrote everything, or it returns an error and wrote nothing.
// A refusal (final) is an Outcome; an error means "try again".
type Sink interface {
	Apply(ctx context.Context, host string, it Item) (Outcome, error)
}
type Item struct {
	Seq       Seq // epoch + n
	Kind      string
	Project   string // granted to the host before Apply is called; empty for machine items
	MissionID string
	At        time.Time // corrected for the clock difference
	Payload   []byte    // JSON, section 3
	Text      []byte    // the raw text of spec, note and file
	Base      []byte    // spec and note: the text it was made from
}
type Outcome struct{ State, Reason string } // accepted | duplicate | refused

// Specs and notes asked for directly (sections 5 and 6), implemented over specflow.
type Documents interface {
	Spec(ctx context.Context, host string, req SpecCall) (SpecResult, error)
	Notes(ctx context.Context, host string, req NotesCall) (NotesResult, error)
}

// internal/hosts/relaybranch: what the worker needs, implemented in internal/app.
type Missions interface {
	// Launched is false for a mission the hub only knows from a host's list.
	Mission(ctx context.Context, id string) (m struct{ Host, Project, SpecID string; Launched bool }, err error)
}
type Projects interface {
	Checkout(ctx context.Context, slug string) (dir string, err error) // the project on the Mac
}
type Commands interface {
	BranchSettled(ctx context.Context, host, missionID, commit string, dropped bool) error
}

// internal/agents/domain: what the agents context needs, implemented over hostlink.
type HostCommander interface {
	// Enqueue stores the command and returns at once.
	Enqueue(ctx context.Context, host string, cmd HostCommand) (id string, err error)
	// Wait returns the outcome, or ErrHostPending when ctx ends first.
	Wait(ctx context.Context, id string) (HostOutcome, error)
	Reach(host string) HostReach
}
var ErrHostPending, ErrHostOffline, ErrHostLimit, ErrHostSpecBusy, ErrHostIncompatible error
```

A Stop that gets `ErrHostPending` MUST NOT write `MissionStopped`, and a launch
that gets it MUST NOT write `MissionFailed`.

## 2. The service

```proto
syntax = "proto3";
package agentink.host.v1;

service HostLink {
  rpc Join(JoinRequest) returns (JoinReply);
  rpc Commands(CommandsRequest) returns (stream Command);
  rpc Push(PushRequest) returns (PushReply);
  rpc Spec(SpecRequest) returns (SpecReply);
  rpc Notes(NotesRequest) returns (NotesReply);
}

message Seq { string epoch = 1; uint64 n = 2; }            // epoch: ULID of a process start

message JoinRequest { string code = 1; string install_id = 2; string version = 3; }
message JoinReply   { string host = 1; string token = 2; repeated string projects = 3; }

message CommandsRequest { repeated Seq done = 1; repeated HostMission missions = 2; HostState state = 3; }
message HostMission {       // live, launching, uncertain, with a launch or an end not settled yet, or with a ready ref (section 8)
  string mission_id = 1; string project = 2; string spec_id = 3; string workflow = 4;
  string profile = 5; string model = 6; string remote_dir = 7; string origin = 8;   // panel | terminal
  string agent_session_id = 9;
  string status = 10;       // launching | running | uncertain | finished | failed | stopped
}
message HostState {
  string version = 1; uint32 limit = 2; uint64 waiting_items = 3;
  repeated string warnings = 4; repeated Refused refused = 5;
}
message Refused { string id = 1; string kind = 2; string reason = 3; string at = 4; }

message Command {
  Seq seq = 1; string id = 2;
  oneof body {
    Hello hello = 10; Launch launch = 11; Stop stop = 12; Answers answers = 13;
    Input input = 14; GetFile get_file = 15; BranchSettled branch_settled = 16;
    SpecText spec_text = 17; Grants grants = 18;
  }
}
message Hello  { string hub_time = 1; string hub_id = 2; repeated string projects = 3; string zone = 4; }
message Launch {
  string mission_id = 1; string project = 2; string origin_url = 3; string spec_id = 4;
  string workflow = 5; string profile = 6; string model = 7; string effort = 8;
  bool skip_permissions = 9; string prompt = 10; string modules_block = 11;
  repeated string tags = 12; string idempotency_key = 13;
  string author_name = 14; string author_email = 15;        // from the Mac's git, used only where the clone has none
}
message Stop        { string mission_id = 1; string project = 2; }  // the project is named in the answer, also for a mission the host does not know
message Answers     { string mission_id = 1; string round_id = 2; string batch_id = 3; repeated Answer answers = 4; }
message Answer      { string question_id = 1; bytes answer_json = 2; }
message Input       { string mission_id = 1; string text = 2; string key = 3; }
message GetFile     { string mission_id = 1; string path = 2; }
message BranchSettled { string mission_id = 1; string commit = 2; bool dropped = 3; }   // on GitHub, or given up by the owner
message SpecText    { string project = 1; string spec_id = 2; string file = 3; bytes text = 4; string hash = 5;
                      string replaces = 6; string notice = 7; bool unknown = 8; }
message Grants      { repeated string projects = 1; }

message Item {
  Seq seq = 1; string kind = 2; string project = 3; string mission_id = 4;
  string at = 5; bytes payload = 6; bytes text = 7; bytes base = 8;
}
message PushRequest { repeated Item items = 1; HostState state = 2; }
message ItemResult  { Seq seq = 1; string state = 2; string reason = 3; }
message PushReply   { repeated ItemResult results = 1; }

message SpecRequest {
  string project = 1; string spec_id = 2; string op = 3;   // read | move | level | log | new
  string step = 4; string status = 5; string level = 6; string note = 7; string at = 8;
  string title = 9; string mode = 10;                       // new
  map<string, string> known = 11;                           // read: file -> hash the host holds
}
message SpecReply {
  repeated SpecText texts = 1; repeated string closed = 2; bool more = 3;   // read
  string refused = 4;                                       // a rule said no: exit 1, nothing written
}
message NotesRequest { string project = 1; string spec_id = 2; map<string, string> known = 3; }
message Note         { string name = 1; bytes text = 2; string hash = 3; bool unknown = 4; }
message NotesReply   { repeated Note notes = 1; string source = 2; string as_of = 3; bool more = 4; } // vault | hub
```

- Times on the wire are RFC 3339, UTC, milliseconds. Hashes are sha256 in hex.
- `Hello.zone` is the Mac's time zone. Lines a person reads (`## Log`) are in it on
  both sides: `agentink-cli host where` prints it and `flow.sh` sets `TZ` before `NOW`.
- An answer is data. The daemon stores `answer_json` for `agentink-cli answer` and wakes the
  session with the question ids and the `agentink-cli answer <id> --json` command only.
- A round confirmed together is one `Answers` command and one wake-up (ADR 0013,
  decision 4); a single answer is an `Answers` with one entry.
- `origin_url` of a GitHub project is sent as `https://github.com/<owner>/<repo>.git`,
  whatever form the Mac uses: an SSH address needs a key even to read a public one.
- Fields are only added. A change an older daemon cannot read raises the protocol number.
- Documents that have a JSON Schema (question, answer, activity record) travel as
  bytes and MUST pass the same validation as on the socket.

**Metadata on every call but `Join`:** `authorization: Bearer <token>`,
`x-agentink-protocol: 1`, `x-agentink-install: <install_id>`.

| gRPC code | Reason (`ErrorInfo`) | The daemon |
|---|---|---|
| `Unauthenticated` | `TOKEN_UNKNOWN` | keeps trying, says so in `agentink-cli host status`; missions go on |
| `PermissionDenied` | `HOST_REVOKED` | stops the panel's missions, deletes the token, ends; spool and terminal sessions stay |
| `PermissionDenied` | `INSTALL_MISMATCH` | as unknown; the hub shows it beside the host. From `Join`: the name belongs to another installation (revoke it first), or this installation has another name. The code stays valid |
| `PermissionDenied` | `PROJECT_NOT_GRANTED` | `Spec` and `Notes` only; in `Push` it is the item's `refused` |
| `FailedPrecondition` | `PROTOCOL_MISMATCH` | keeps trying; the host is *incompatible*, launches to it are refused |
| `InvalidArgument` | `CODE_INVALID` | `Join` only: wrong, used, older than 10 minutes, or after 5 wrong tries |
| `ResourceExhausted` | `TOO_LARGE` | sends the items one by one; a single item is set aside as refused |
| any other | — | a failed call, retried (section 3) |

**Port.** Off by default; `agentink-service --host-listen 127.0.0.1:<port>` or `AGENTINK_HOST_LISTEN`, loopback only.

**Limits.** Item: payload, text and base 1 MiB each, the rest 64 KiB. Batch: 200 items and
2 MiB, or one item. Message: 4 MiB. Keepalive: both sides ping after 20 s of
silence and wait 10 s; the server allows a ping every 10 s. Reconnect at most
every 10 s (a fifth of jitter; never below 8 s once it is there, see `sshd` in section 9). Access log: method, code, duration, host name; never payloads or metadata.

**Order at a connect.** The daemon opens `Commands` first and calls `Push` only
after `Hello`. A second `Commands` of the same install ends the first. Before
`Hello` the hub compares `missions` with its own. A terminal session is only ever
registered by this, never ended or stopped:

| The hub has the mission | The host lists it | The hub |
|---|---|---|
| no (it was restored from a copy) | yes | registers it with the listed fields and status, if the project is granted; a terminal session outside a project without one |
| as active, from the panel, its launch is in `done` | no | `failed`, *vps-1 no longer knows this mission* |
| as active, from the panel, its launch is not in `done` | no | sends the launch, or ends it if it is too old (section 3) |
| as ended, from the panel | yes, live or uncertain | sends `Stop`: a mission shown as ended must not go on |

## 3. Items

| `kind` | Payload (JSON) and text | Sink |
|---|---|---|
| `activity` | one activity record, masked, as in `POST /v1/missions/{id}/activity` | `recordactivity` |
| `question` | `contracts/question.schema.json` plus `question_id` made by the daemon | `askquestion` |
| `withdraw` | `{question_id, reason}` | `withdrawquestion` |
| `mission` | `{status: launching\|running\|finished\|failed\|stopped, note, reason, exit_code, remote_dir, start_commit, skipped: []}` | `dispatchmission` |
| `session` | `{agent_session_id, remote_dir, last_at}`: a session opened by hand | `dispatchmission` |
| `changes` | `MissionChangesResponse` with diffs, at most 256 KB a file and 768 KB in all, the rest `too_large: true` | change view |
| `file` | `{command_id, path, error}`; text: the file | change view |
| `branch` | `{repo_dir, commit, outside: [{commit, patch, subject}]}`, section 8; `patch` is `git patch-id --stable`, empty for a merge; at most 1000, then `outside_all: true` | `relaybranch` |
| `spec` | `{file, hash, moves: [{step, status, note, at}]}`; text: the file; base | `applyspec` |
| `note` | `{spec_id, name, hash}`; text: the note; base | `syncnotes` |
| `outcome` | `{command_id, state: done\|refused\|uncertain, reason}` | `hostlink` |
| `skipped` | `{kind, mission_id, reason}`: stands in for an item set aside | `hostlink` |

A `mission` item is the only thing that changes a mission's state. An `outcome`
ends the command: `refused` for a launch also writes `MissionFailed`, and for
`answers` it is the delivery, `AnswerDelivered` or `DeliveryFailed`.

**A batch is applied in order and stops at the first error.** The reply holds
results up to the item before it; the rest is sent again. So the cursor never
passes an item that was not settled.

### Life of an item

| It leaves the spool by | When | What is left |
|---|---|---|
| success | `accepted` or `duplicate` | the hub's cursor for the epoch is `n` |
| terminal failure | `refused` with a reason | moved to `refused/`, shown beside the host; a waiting `agentink-cli ask` ends with the reason, exit 1; the cursor is `n`. The hub stores the last 200 refusals with the cursor and answers `refused` again, not `duplicate`, when the number comes again: the reply may have been lost |
| retryable failure | the call failed, or the reply ends before this item | stays first; retried after 1, 2, 4 … 10 s |
| set aside | 6 replies in a row ended before this same item; a call that failed does not count | the daemon marks it on disk and from then on sends `skipped` under the same `n`, until a reply has a result for it. `accepted` or `duplicate` → the item goes to `refused/`, reason `hub error`. A reply that ends before `skipped` too → the hub is the one that is ill: the mark goes, the item stays |
| replaced | a `changes` or `branch` item that was never sent, when a newer one for the mission, or for the branch, is made; `spec` and `note` as section 5 says | the newer one |
| deletion | `agentink-cli host uninstall --discard` | nothing; the count, and every branch with commits that no `branch_settled` named, are printed first. Without `--discard` either of them is a refusal |
| sweep | the spool is over 256 MB | the oldest `activity` items go and one record stands in their place: kind `gap`, `{from, to, count}`. With none left, new activity is counted in the gap and dropped; every other kind is still accepted |
| manual retry | `agentink-cli host retry <id>` or `--project <slug>` | a refused item goes back as a new item, with a new number |

Numbers in an epoch only grow; they may have holes. The cursor is stored after the
whole batch: a hub that dies before that takes up to 200 items once more, so a sink
knows an item it has written.

### Life of a command

| It leaves the hub's queue by | When | What is left |
|---|---|---|
| success | an `outcome` `done` | the state its items wrote |
| terminal failure | an `outcome` `refused` | the reason beside the mission, question or file |
| retryable failure | the stream broke before an outcome | sent again at the next `Commands`, same epoch and number; the daemon's ledger makes it run once |
| unknown | an `outcome` `uncertain`: the daemon died between writing the number and finishing | the panel says *uncertain, check on vps-1*; never sent again by itself |
| deletion | `agentink-cli host revoke` | a waiting launch ends the mission as failed, a waiting answer stays in the question; branches as section 8 says |
| sweep | `input` and `get_file` 60 s after they were made; a `launch` older than 10 minutes, **only at a `Commands` call whose `done` shows it was never received** | an error in the panel; the mission ends as failed, *did not reach vps-1* |
| manual retry | the owner presses the same button again | a new command |

`done` is the highest number per epoch in the daemon's ledger; the daemon answers
a command it already ran with its stored outcome and MUST NOT run it again. It
keeps 1000 outcomes.

**Epochs.** Each start of a process makes a new one. An item or command keeps the
epoch it was made in. Cursors are kept per epoch; the order between epochs is
their ULID order: a machine's new epoch, and a new command's id, sort behind what still waits,
also when the clock was set back. The hub keeps 1000 epochs of a machine. An activity record on the hub carries `origin_seq: {epoch, n}`.

## 4. Launch and stop

| Mission `status` | `host_note` | Enters when | Leaves to |
|---|---|---|---|
| — (error in the dialog, no mission) | — | host not `connected`, at its limit, launch disabled, no lingering, project without a GitHub `origin`, the spec has a live mission on a host, or its branch is on another host and not `pushed` or `dropped` | — |
| `launching` | `waiting for vps-1` | the command is stored | any below |
| `launching` | `cloning`, `preparing the folder` | a `mission` item says so | `running`, `failed`, `stopped` |
| `running` | empty | `mission running` | `finished`, `failed`, `stopped` |
| `launching`, `running` | `stop is waiting for vps-1` | Stop, until `mission stopped` arrives | `stopped`; `finished` or `failed` if that came first |
| `launching` | `uncertain` | the launch outcome is `uncertain` | `running` by a `mission` item; `stopped` by Stop. The daemon lists it as `uncertain` until then |
| `failed` | — | clone, profile or Rex failed; the machine restarted; revoked | — |

- The dialog's request waits up to 20 s for `running` or a refusal, then returns
  the mission as `launching`. It MUST NOT hold a launch slot while it waits.
- Stop for a mission started from the panel is always sent, also without a handle; `DecideStop`
  asks the runtime when the mission has a `host`. A daemon that is still
  preparing cancels the clone and reports `stopped`; no agent starts after it.
  Stop for a mission the daemon does not know, or an uncertain one that Rex does not
  know, is answered with `mission stopped` and a reason.
- Stop for a terminal session only marks it: the hub writes `MissionStopped` and sends
  nothing. Its later items still go in its timeline; the mark stays.
- A launch from the panel or `agentink-cli mission launch` with a host grants the project to
  it (`HostProjectsSet`), so the dialog offers every registered host.
- `reach` is the host's, not the mission's: `never_joined`, `connected` (a stream is
  open), `reconnecting` (closed for less than 60 s), `unknown` (longer),
  `incompatible`, `revoked`. A mission's `status` never changes because of it.
- The limit is the host's own setting (`agentink-cli host run --limit`, 2 by default), sent in
  `HostState`. The hub refuses by the last one it heard; the daemon has the last word.
- The daemon resolves directory, skills, documents, hooks, argv and environment
  itself, with its own profiles. An unknown profile is a refusal by name; a
  missing skill or document is skipped and listed in `skipped`.
- The variables of the Mac's profile MUST NOT be in any command.
- **A pane is not the program.** Rex brings its sessions back after a restart, its own or
  the machine's, with the same ids, an idle shell in them and `last_exit: null`. The daemon
  therefore keeps the program's identity beside the mission: boot id, pid and start time
  (Linux: `/proc/sys/kernel/random/boot_id` and field 22 of `/proc/<pid>/stat`; macOS, for
  the local gate: `kern.boottime` and `ps -o lstart=`).
  - A launched mission: `child` of `block.method process`. The boot id is written with the
    command's number, the rest once Rex answers. After a crash in between, `child` is taken
    only when the boot id is the same and its name is the profile's program; else `uncertain`.
  - A terminal session: each hook record carries it, the pane's `foreground` when the hook's
    own process descends from it. A newer record replaces it, so a resumed session is followed.
  - Compared before a mission is called running and before anything is typed: `input`, the
    wake for `answers`, the interrupt of Stop. Another program, or no identity stored →
    nothing is typed; a launched mission becomes `failed`, *the machine restarted* when the
    boot id differs, else *the agent's program is gone*; an `input` is `refused` with that
    reason and the answer stays with its question. Stop still closes the pane of a launched
    mission, whatever is in it.
- On Linux, without lingering for its account (`loginctl show-user <user> -p Linger`) the daemon
  refuses a launch and names the command: the mission would end about 10 s after the last
  logout.
- A clone whose `origin` names another `<owner>/<repo>`, or another provider, than the launch
  is refused: its branch would go to this project's GitHub.
- A Stop or a crash while files are written leaves no directory that counts as whole: a
  clone is made beside its place and renamed, and a worktree has a mark beside it until
  git and its hooks are done; a marked one is made again.
- Worktrees are in the clone, under `.agentink/worktrees/<spec or mission>`, listed
  in `info/exclude`, so `agentink-cli` finds the project by its path as it does today.
- `modules_block` goes out without the line that points to `agentink-cli module ls`: the map is
  on the Mac and the daemon does not serve it.
- Deleting a mission's history on the Mac does not reach into the host's spool; the hub
  answers `accepted` to later `activity` items of that run and drops them.

## 5. Specs

**Files.** A name MUST match
`^[A-Za-z][A-Za-z0-9]{1,15}-[0-9]+(-[A-Za-z0-9_-]+)?(\.contract|\.architecture)?\.md$`
(ids as in ADR 0013, decision 2) and belongs to the project's specs directory.

**Copies and bases.** A spec file can be on the machine more than once: in the clone,
in the spec's worktree, in a worktree an agent made. The daemon keeps for each *copy*
(its path) the *base*: the last text that the hub and this copy both had. A base
changes in two cases only: the daemon wrote a hub text into the copy, or an item
made from the copy was `accepted` or `duplicate`. For a copy that never had a base
and is tracked by git, the base is the text git checked out (`git show HEAD:<path>`).
Bases are files under the daemon's data directory; they survive a restart.

**Reading.** `op: read` returns every open spec file of the project, or of `spec_id`,
whose hash differs from the one in `known` (the hub's last text the daemon has), at
most 3 MiB (`more` says there is another part), and the ids of specs closed since.
The daemon reads when it connects, when it makes a worktree, and when `agentink-cli host
where` is called and 30 s have passed. Then, for every copy:

| The copy | The daemon |
|---|---|
| is missing, or its text is its base | writes the hub's text; it is the new base |
| has another text | leaves it and makes an item of it, below |

`SpecText.unknown` and `Note.unknown` say that the hub has never had the text named
in `known`: it was restored from a copy. Then the daemon first sends its own text as
an item with an empty base, and writes the hub's text after that item is settled.
The hub remembers for this the hash of every text it exchanged with a host.

**A change made on the host** is one `spec` item: the text, its base (`Item.base`, so
the hub can always merge), and

```json
{"file": "INK-30-x.md", "hash": "…",
 "moves": [{"step": "developer", "status": "doing", "note": "architect done: …", "at": "…"}]}
```

`moves` are the `agentink-cli spec move` requests the daemon could not deliver, in order; when
somebody changed the step in the file itself, one more entry without a note. There
is **at most one item per copy in the spool**. One that was never sent takes the newer
text and the newer moves and keeps its base; "sent" is written to disk before the
call. While a sent one is unsettled, the daemon makes no other for that copy, and
looks again when it is settled.

The hub applies an item as one write:

| Part | The hub |
|---|---|
| `step` with `status`, its own are those of the base | applies `moves` one by one by the rules of `movespec`; the first that a rule refuses ends it, the step stays where it got to, `notice` says why |
| `level`, `mode`, its own is that of the base | takes the new one, `level` by the rules of `setlevel` |
| any of these, its own is already the new one | nothing to do |
| any of these, its own is a third one | its own stays, `notice` says so |
| every other frontmatter field | its own stays |
| the body, its own text is the base | takes the incoming body |
| the body, its own text is another | merges from the base: `## Log` the union in time order, equal lines at most 2 minutes apart once; the rest `git merge-file --ours`, so its own wins a contested line |
| a file it does not have, spec open, `.contract.md` or `.architecture.md` | creates it |
| a file it does not have, anything else | `refused`: *closed on the Mac*, or *make it with agentink-cli spec new --title* |
| an empty base and a file it has | its own stays whole |

When a contested line, or a whole text, lost, the incoming text is stored under
`<data>/hosts/rejected/` and put on the attention list. The result goes back as
`spec_text` with `replaces` = the hash received and the `notice`; the daemon writes it
into that copy only when the file still has that hash, and into the others by the
table above. It may come before the reply to the item; that reply then leaves the base alone. The agent hears a notice from its next `agentink-cli spec` command.

**Commands online.** `agentink-cli spec move|level|log` on the host: the daemon looks at the
file, waits up to 4 s until that spec's queued items are settled, then calls
`Spec`; 7 s in all, and `flow.sh` waits 8. Not settled or no answer → exit 3, and
`flow.sh` writes locally as today; the change leaves later as a `spec` item. A
refusal by a rule → `refused`, exit 1. The log line carries the host's `at`; the hub
adds no line it already has.

**Closing** is done on the Mac: step `done` from a host is refused, and
`/spec-close` in folder mode says so. A spec file deleted on the host comes back.
For an id in `closed` the daemon removes the worktree, and the ready ref with it, if it is
clean and its last commit is on a branch of GitHub or was named by `branch_settled`.

**New spec.** `agentink-cli spec new --title "<title>" [--mode <m>] [--level <l>]` →
`POST /v1/projects/{slug}/specs/new` on the daemon's socket, body
`{"title","mode","level","origin"}` → 201 `{"id","path"}`, printed as two lines
`id: …` and `path: …`. Before it answers, the daemon writes the hub's file into the
specs directory of the caller's worktree (the mission's, else the clone) and `path` is that file. The hub takes the next number
after the largest of: the specs directory and its archive, the names on every
local branch, its own `SpecChanged` history, the vault's folders when Obsidian
answers. It writes the file with today's headings, step `analyst`, status `todo`
and the first log line; `/spec-new` then fills `## Summary`. The same title from
the same host while that spec is still `todo` returns the same spec. No
connection → exit 3, nothing written. `agentink-cli spec new <path>` is refused on a host
(exit 1, names the other form) and works as today on the Mac.

**When the daemon looks.** At every copy: at the end of a turn, before every `Spec`
and `Notes` call, and every 30 s while a session is live in that directory.

**In git.** Every worktree that `git worktree list` names has `skip-worktree` on
tracked spec files and the rest in `info/exclude`. `agentink-cli host merge-main` is the
way to take `origin/main`: it sets the spec's text aside, clears the flag, merges,
restores text and flag; on a conflict elsewhere it restores the flag and leaves
the conflict. The base of the copy does not change.

## 6. Notes

- The hub holds the main copy of a spec's notes written on a host:
  `<data>/hosts/notes/<project>/<ID>/<name>`. `name` MUST match
  `^[A-Za-z0-9_][A-Za-z0-9._-]{0,100}\.md$` (so `_index.md` too): no folder in it.
- The vault folder is made by the hub from the spec's own record
  (`Tickets/<ID>-<slug>`). A `vault` field from a host is ignored.
- **From and to the host** the rules of section 5 hold for each note: its base, one
  item at a time, the merge, `unknown`, and that the daemon writes only over a missing
  note or over the base. A note the hub does not have is created while its spec is
  open. A note whose text is not its base stays, and `agentink-cli host notes` says `fresh: no`.
- **With the vault** the hub keeps, for each note, the last text both held (*V0*) and
  the text of a write it has begun (*W*, stored before the first call of the CLI).
  An empty answer, an error or a timeout of the CLI is *no answer*, never a text;
  "no such note" needs the CLI's own words for it, twice.

| The vault has | The hub has | Then |
|---|---|---|
| V0 | V0 | nothing |
| V0 | newer | writes its copy to the vault |
| newer | V0, or no copy | takes the vault's text |
| newer | newer | merges from V0, the vault's text winning a contested line, writes both; the host's lost text goes to `rejected/` and the attention list |
| no such note | a text | writes it, also when somebody deleted it: the hub's copy is the main one |
| a text, no V0 and no W | a text | the vault's text stays and the hub takes it; its own goes to `rejected/` and the attention list |

| While there is a W, the vault has | Then |
|---|---|
| W, or W with up to three spaces at the end of its first line after the frontmatter | the write is done: the vault's text becomes V0, and the hub's copy if that is still W |
| V0, no such note, the beginning of W, or a text with U+FFFD that W does not have | writes again, with the padding and the pieces of `flow.sh:43-106`; after four tries in one pass the note goes on the attention list and the next pass tries again |
| anything else | somebody edited it: that text goes to `rejected/` and the attention list, then W is written again |

- This runs for one spec at a time, in one worker: after a note from a host, every
  60 s while something waits, and at the start of `Notes`. The `note` sink stores the
  text and returns; it never waits for the vault.
- Every read-change-write of a hub copy (the sink, the copier, this worker) holds the
  spec's lock. The CLI is called outside the lock, and a result is stored only when
  the hub's copy is still the one it was computed from; otherwise the pass starts again.
- `Notes` first does the above for the spec, at most 20 s. Obsidian did not answer or is
  off → it answers from the hub's copy, `source: hub`, and nothing is lost: the vault
  catches up later. At most 3 MiB a reply, as `read`. The daemon calls `Notes` only
  when that spec's queued items are settled, waiting up to 30 s; otherwise the local
  notes stay and `fresh: no`.
- An edit made in Obsidian in the seconds between a read and the write after it is lost,
  as with today's `flow.sh`: the CLI has no conditional write.
- Obsidian off: nothing waits, no error. Turned on later, the tables above catch up.
- For a spec with notes on the hub, the hub's own copier (`obsidianbackup`) does not
  touch `_index.md` in the vault: it makes the same change in the hub's copy, and
  the worker carries it over. It still moves the card on `Boards/Pipeline.md` for a
  move made in the panel; a move from a host (`origin: host`) does not.
- In folder mode `move_card` does nothing; the Quest Board shows the step.

## 7. Hub routes for the panel

On the TCP listener behind `LocalLaunchGuard`, and on the socket.

| Route | Answer |
|---|---|
| `GET /v1/hosts` | `{"hosts":[Host]}` |
| `DELETE /v1/hosts/{name}/attention/{id}` | 204; the owner has seen it. The hub remembers the id, so a `refused` item the host still lists does not come back; a stored text stays on disk |
| `POST /v1/missions`, `…/preview` | request gains `"host": "vps-1"`; the preview gains `"host_preview": {"reach","missing_commits","start_ref","spec_busy","limit_full"}` |
| `GET /v1/missions` | a host mission gains `host`, `remote_dir`, `host_note`, `host_skipped`, `origin` (`panel\|terminal`), `last_item_at`, `branch`; `cwd` is empty |
| `GET /v1/missions/{id}/changes` | as today, plus `"as_of"`, `"host"`, and per file `"too_large"`; `"spec_files": n` |
| `GET /v1/missions/{id}/file?path=` | 200 text; 409 `host_offline`; 413 `too_large`; 415 `binary`; 403 `outside`; 504 after 15 s |
| `POST /v1/missions/{id}/push/release` | body `{"findings":["…"]}`, exactly those shown, and an empty list to try a `failed` one, or one `held` with `unchecked`, again; 202; 409 when the list changed or names a `final` finding |
| `POST /v1/missions/{id}/push/drop` | body `{"commit":"…"}`, the one shown: the owner does not want it out; 202; 409 when it changed |
| `GET /v1/projects/{slug}/specs/{id}/notes` | `{"source":"hub\|vault","as_of","notes":[{"name","text"}]}`; 404 when there are none |

Only on the socket: `POST /v1/hosts`, `POST /v1/hosts/{name}/projects/{slug}`,
`DELETE /v1/hosts/{name}`. A single project is not taken away from a host in
INK-19; `revoke` takes all. `POST /v1/hosts` takes `{"name","ssh","projects"}` and answers 201
`{"host","code","expires_at","listen"}`; `listen` is the hub's port, absent when it is off. For a
registered host it makes a new code, adds the projects, and the old token works until the join. Wrong tries are counted in memory,
so a restart of agentink-service starts the count again.
`DELETE` answers 204, or 409 with live missions unless `?stop=true`.

```json
{"name": "vps-1", "reach": "connected", "last_seen": "2026-12-20T08:00:00.000Z",
 "version": "7198e95", "protocol": 1, "projects": ["agentink"],
 "limit": 2, "live": 1, "waiting_items": 0,
 "attention": [
   {"id": "…", "kind": "refused_item", "name": "question", "reason": "…", "at": "…"},
   {"id": "…", "kind": "rejected_text", "spec_id": "INK-30", "name": "INK-30-x.md", "path": "…", "at": "…"},
   {"id": "…", "kind": "field_kept", "spec_id": "INK-30", "name": "step", "reason": "…", "at": "…"},
   {"id": "…", "kind": "activity_gap", "name": "activity", "count": 30, "from": "…", "to": "…", "reason": "…", "at": "…"}],
 "ssh": "vps@vps-1.example:22",
 "warnings": ["sshd_keepalive", "no_linger", "can_push", "no_oom_guard", "install_mismatch"]}
```
```json
{"name": "agentink/INK-30", "state": "held", "commit": "…", "commits": 2, "at": "…", "error": "", "copied": true,
 "held": [{"finding": "…", "kind": "secret", "file": "a.go", "line": 12, "rule": "aws-access-key"},
          {"finding": "…", "kind": "terminal_commit", "commit": "1a2b3c4", "subject": "próba"},
          {"finding": "…", "kind": "ci_file", "file": ".github/workflows/x.yml"},
          {"finding": "…", "kind": "remote_changed", "commit": "9f8e7d6", "subject": "poprawka"},
          {"finding": "…", "kind": "not_launched_here"},
          {"finding": "…", "kind": "unchecked"},
          {"finding": "…", "kind": "spec_file", "file": "docs/specs/INK-30-x.md", "final": true}]}
```
`branch.state` is one of section 8's. `copied`: the hub holds `commit` in its own repository,
so a `waiting` branch says whether its commits are on the Mac too. A `secret` never carries the value. `spec_file` cannot
be released (`"final": true`, and the panel shows no button): the agent, or the next mission of the spec, takes the file out of the commit.
`unchecked` (DQ8 A): the hub did not check every commit (section 8, step 4). Its release checks
the branch once more and pushes that commit unless the check finds something new; the panel
says so ("commity nie zostały sprawdzone") and names "Wypchnij mimo to" only when that button is
there. A release of `unchecked` with more than 500 commits, or after a check that ran out of
time again, pushes commits nobody looked at: a spec file or a key among them goes out too.
An empty release checks it again.

`internal/web/tests/fixtures/hosts/*.json` has one file for each state named in
sections 4 and 7. `TestHostsAPI_MatchesPanelFixtures` reads the same files.

## 8. The branch goes out through the Mac

The host has no credential that can write to GitHub (Q28 A).

**On the host.** After a mission turn with a new commit, at the end of a mission and
when the daemon starts, the daemon sets `refs/agentink/ready/<branch>` in the clone to
the branch's last commit and queues a `branch` item: the clone's path, that commit, and
`outside`, the unpushed commits it did not see appear inside a mission's turn, or that
appeared in a turn during which a terminal session in the same worktree wrote an activity
record. A commit stays `outside` after a rebase by its patch. Never at the end of a
terminal session's turn. At every connect, after `Hello`, it queues the item of each branch
that has a ready ref: a hub that has it answers `duplicate`, a restored one learns it again.

**The record.** State belongs to the branch, not to the mission: one file for each in
`<data>/hosts/branches/<project>/`, with the host, the last mission, `repo_dir`, `commit`,
`outside`, the state, the released findings and the commit last pushed. The sink writes it
before it answers `accepted`; the worker starts from these files, so a restart loses
nothing. Every mission of the branch shows its state. A later item replaces `repo_dir`,
`commit` and `outside`, and keeps releases and the commit last pushed.

| State | The commits are | Leaves to |
|---|---|---|
| `none`: no commit reported | — | `waiting` |
| `waiting`: not fetched or not checked yet, `error` says why | on the host only, lost with it; on the Mac too once fetched | any below; `failed` when the host is revoked |
| `held`: findings | on the Mac too | `pushed` by a release or a new commit without them; checked again when `unchecked`, by *try again* or, when the check ran out of time, on step 8's schedule; a scheduled check that step 8 retries stays `held` with its findings; `failed` or `waiting` by a check that ends there; `dropped` |
| `failed`: refused by GitHub or by `fsck`, too big, a git error the hub cannot read past, no `origin`, or the host revoked | on the Mac too, if they were fetched | any, by a new item, *try again* (a check from the start) or `dropped` |
| `pushed` | on GitHub | `waiting` by a new commit |
| `dropped`: the owner gave it up | on the Mac until the sweep | `waiting` by a new commit |

**On the hub** one worker takes one branch at a time, when: its item arrives · the owner
releases or tries again · its host connects · `HostAddressSet` · the hub starts · a retry is
due. A release and a push need only the Mac's copy, not the host.

1. *Whose.* An item is `refused` when its mission is another host's or a terminal session, or
   when `repo_dir` is not absolute and made of `[A-Za-z0-9._/-]` without `..` (`agentink-cli host
   project add` refuses such a path at once). The branch is `agentink/<spec>` or
   `agentink/<mission>`, computed from the mission. It belongs to the host of the last launch
   the hub made for it; an item from another is `refused`, *the branch is on vps-2*. A mission the hub
   knows only from a host's list (it was restored, or the host invented it) adds the finding
   `not_launched_here`.
2. *Fetch* from GitHub, then `refs/agentink/ready/<branch>` from the host, into
   `<data>/hosts/git/<project>.git`, a bare repository of the hub's own, under
   `refs/hosts/<host>/<branch>`. The GitHub address is the `origin` of the project on the Mac;
   the SSH address is the one the owner gave, and may not start with `-`; none → `waiting`,
   with the command to run. From the host: `GIT_ALLOW_PROTOCOL=ssh`,
   `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, `transfer.fsckObjects=true`, no
   tags, no submodules, hooks off, `BatchMode=yes`, `ForwardAgent=no`,
   `ClearAllForwardings=yes`; stopped after 5 minutes or when the repository grew by 1 GB.
   From GitHub: 15 minutes. When the fetched commit is not the item's, the branch stays
   `waiting`: the host has a newer one and reports it.
3. *Unpushed* is `git rev-list <commit> --not --remotes=origin`, so what `main` already
   holds is not checked. A file of a commit is one that `git diff-tree -r --root -c -z
   --name-only` names: without `-r` it names directories, without `-z` it quotes
   `ż.yml`, and a check by prefix misses it. For a merge that is what differs from every parent.
4. *Check* every unpushed commit by itself, all on the hub:
   - `secret`, by patterns; `spec_file`, by the files of the commit;
   - `ci_file`: the tree of `.github` in the commit, compared whole, is not that of a merge base of
     the commit with GitHub's default branch. Deleting counts, and so does a merge that brings
     an older file back. The hub pushes with the owner's access, and a workflow on a pushed
     branch runs there and can give itself write access;
   - `terminal_commit`, from the item's `outside`. This one rests on the host's word: it guards
     against a slip, not against a captured host;
   - `unchecked`: more than 500 unpushed commits (the reason says to push some from the Mac
     first), or this step, commits and `terminal_commit` together, took over 10 minutes. What
     was found before the time ran out stays. Not checking is a finding, never a pass. Only a
     confirmed absence (git's exit 1) counts as no `.github`, no merge base or no `origin`; any
     other git error is `failed`.

   Bounds: the fetch from the host as in step 2; the fetch from GitHub and `ls-remote` 15
   minutes each, and the push 15 minutes in all, `gh`'s second try and `gh auth status`
   included; every other git call of the hub outside this step 2 minutes; this step as a
   whole 10 minutes, any one call in it up to what is left of them.
5. *GitHub's own commit* of the branch, as just fetched, must be absent, an ancestor of the
   commit, or the one last pushed. Otherwise `remote_changed`, naming it; its release
   overwrites that commit and no other.
6. Any finding not released before → `held`, nothing is pushed. A finding is
   `sha256(kind, file, rule, matched text)`; for `ci_file` the id of the `.github` tree, or
   `none`; for `terminal_commit` the patch and the subject; for `remote_changed` GitHub's
   commit; for `not_launched_here` the mission; for `unchecked` the commit, so its release lets
   out that commit and no later one. So a rebase keeps a release.
7. *Push* one refspec, `<commit>:refs/heads/<branch>`, never a tag, always with
   `--force-with-lease=<branch>:<the commit of step 5, or empty>`. Git gets no prompt
   (`GIT_TERMINAL_PROMPT=0`, `BatchMode=yes` added to the ssh command) and no global file, but the
   settings that hold in the project on the Mac: `core.sshCommand`, `credential.*`, `url.*`,
   `http.*`, read there with `git config -z` and passed in `GIT_CONFIG_COUNT` variables, never
   in argv. So a project with its own key works, and `push.followTags` does not.
   When GitHub refuses the login and `gh` is signed in, once more over HTTPS with
   `gh auth git-credential`. Both refused → `failed`, saying what is missing (for a workflow
   file through `gh`: its `workflow` scope).
8. `pushed` and `dropped` go to the host as `branch_settled`. A fetch from the host that failed in
   any way but `fsck` or size, a fetch or push at GitHub that failed on the network or ran out
   of time, any other git call of the hub that ran out of time, a lease lost twice in one run,
   and a check that ran out of time are tried again after 1, 5 and 15 minutes, then every hour:
   as `waiting`, a held branch being checked again staying `held` with its findings, and a
   check that ran out of time as `held` with `unchecked`. More than 500 commits is not tried
   again by itself. Any other failure is `failed` and waits for the owner or for a new item.
   `error` holds at most 300 characters of what git or ssh said, or of the hub's own reason,
   masked like an activity record.

**Revoke.** The hub opens no SSH connection to a revoked host. `agentink-cli host revoke` names every
branch that is not `pushed` or `dropped`, and refuses without `--stop`. With it a `waiting`
branch becomes `failed`, *the commits stay on vps-1*; a `held` one can still be released or
dropped. The branch then belongs to no host.

**Sweep**, once a day: the record and the refs of a branch that is `pushed` or `dropped`, whose
spec is closed, or that has no spec and is 30 days old; the bare repository when no host has the
project and no record is left. A key found by the check is in that repository until then.

`can_push` is a warning of the host: at its start and once a day the daemon runs, without
prompts, `git push --dry-run` from the clone to the HTTPS and the SSH address of GitHub, and
`gh auth status` when there is `gh`; a success means someone put a write credential there.

## 9. Commands of `agentink-cli host`

| On the Mac (socket) | On the host |
|---|---|
| `add <name> [--ssh <user@host[:port]>] [--project <slug>…]` prints the code once | `join --hub 127.0.0.1:<port> --code <code>` |
| `ls`, `allow <name> <slug>` | `run [--limit n]`, `install [--limit n]`, `uninstall [--discard]`, `status`, `retry <id>\|--project <slug>` |
| `revoke <name> [--stop]` | `project add <slug> [--dir <path>] [--url <address>]` |
| `ssh <name> <user@host[:port]>`, `tunnel install <name>`, `tunnel uninstall <name>` | `where [--spec <ID>]`, `notes <ID>`, `merge-main` |

`project add` ends with the one step the owner does by hand per project and host: run `claude`
once in the clone and trust the folder. AgentInk never writes that consent into Claude's
settings. A host mission whose agent has sent no hook entry yet says so in the panel, naming the
step and the directory, since a launch also clones a project nobody added.

`ssh` sets the address that both the tunnel and the branch fetch use; `tunnel install`
refuses without one. A private project needs a read-only key on the host and `--url`.

`revoke` without `--stop` refuses while the host has live missions or a branch that is not
out (section 8). With it the hub
sends Stop, waits up to 10 s, and ends the rest as failed, *host revoked, state unknown*.

`install` runs nothing with `sudo`. It prints one block for the owner to paste once, before
the first mission: `loginctl enable-linger <user>`; `OOMScoreAdjust=0` and
`Restart=on-failure` for `user@.service` in `/etc/systemd/system/user@.service.d/agentink.conf`;
`ClientAliveInterval 5`, `ClientAliveCountMax 3` for `sshd` (`sshd_keepalive` warns when the
interval is 0 or over 5: a reconnect puts the check off, and they come every 8-12 s); then `systemctl daemon-reload`,
a reload of `sshd` and a restart of `user@<uid>`, which ends every session of the account.
`no_oom_guard` reads the manager's own `oom_score_adj`, not the file. What is missing
is a warning of the host until it is there.

`agentink-cli host where` prints `key: value` lines: `host`, `project`, `repo`, `dir`,
`spec`, `notes_dir`, `zone`, `connected` (`yes|no`), `last_contact`. `project` is
empty outside a registered project. `--spec <ID>` makes the spec's worktree when
there is none: from its branch on GitHub, else from `main`. Exit: `0` this machine
is a host · `1` it is not, decided from the local file without calling anyone ·
`3` the daemon does not answer; at `3` it still prints `host:` from the local file.
`flow.sh` takes folder mode at `0`, stops at `3` only with a `host:` line,
and works as today at `1` and `2` (an older `agentink-cli`).

`agentink-cli host notes <ID>` writes fresh notes to `notes_dir/<ID>` and prints `fresh:
yes|no`, `source: vault|hub|local`, `as_of: <time>`.

`join` works beside a running daemon, which takes up the new registration within a
second or two. A revoke clears only the token it was about.

**The daemon's socket** serves `GET /v1/host` (for `status`) and `POST /v1/host/retry
{id | project}`, and, with today's bodies and codes: `/v1/status`;
`GET /v1/projects` (path = the clone); `POST /v1/questions`, `/v1/questions/{id}`
and its answer and withdraw routes; `/v1/events?subject=question/…` (for `--wait`);
`POST /v1/missions/{id}/activity`; `GET /v1/missions` and `/{id}` for its own;
`/v1/specs` and `/v1/projects/{slug}/specs/{id}` (read from the spec's worktree, else
the clone) with `move`, `log`, `level`, and the new `specs/new`. Any other route is
404, *not on a host*. Offline: `agentink-cli ask` gets an id and exit 0, or 4 with `--wait`.
Another host's or the Mac's question, mission or answer is 404.

## 10. Events

Hub-wide, project `hub`, subject `host/<name>`: `HostAdded {name, code_hash, ssh}`, `HostAddressSet {name, ssh}`,
`HostJoined {name, install_id, token_hash, version}`, `HostRevoked {name}`,
`HostProjectsSet {name, projects}`. On the project's log: `MissionBranchChanged`
(section 7's `branch`), `SpecChanged` gains `origin: "host"` and `host`,
`NotesChanged {spec_id, name, hash, host}`. Mission events gain optional `host`,
`remote_dir`, `origin`; `MissionLaunching` and `MissionRunning` of a host mission gain optional
`reason`, the machine's refusal of a Stop, cleared by its next report or the mission's end. No code, token or note text is ever in an event.

Not in the log, in `<data>/hosts/`: the records and bare repositories of section 8, cursors, the command queue, hashes of exchanged
texts, notes, V0 and W, rejected texts, the attention list. Lost together with the
directory. After a restore section 2's table brings the missions back, and what the
host has and the hub never had lands in `rejected/`, on the attention list.

## 11. Scenarios

Each is a test named in the plan; the numbers in brackets are its tasks.

1. **Replay (3).** GIVEN a batch of 40 items applied and its reply lost WHEN the
   daemon sends it again THEN every result is `duplicate` and the timeline has 40 records.
2. **Refused (3).** GIVEN items 5, 6, 7 and a sink that refuses 6 WHEN they are
   pushed THEN 5 and 7 are applied, 6 is in `refused/` with its reason, the cursor is 7.
3. **Failing item (3).** GIVEN a sink that always errors on item 6 THEN the cursor stays
   5 for 6 replies, `skipped` goes out as 6, the cursor is 6, the item is in `refused/`,
   then 7 is applied. GIVEN the reply to `skipped` is lost THEN it is sent again and the
   item still ends in `refused/`. GIVEN a hub whose disk is full, or 20 calls that time
   out, THEN nothing is set aside.
4. **Restored hub (3, 5).** GIVEN a hub started from a copy whose cursor is `(E1, 10)`
   while the daemon is at `(E1, 25)` WHEN it launches a mission THEN the command has
   a new epoch, runs once, and items from `(E1, 26)` on are applied. GIVEN a mission
   launched after the copy THEN it is in the list again, its items go in, Stop works.
   GIVEN one that ended after the copy THEN it ends as failed, not running for ever.
5. **At most once (3).** GIVEN a launch whose number is in the ledger and a daemon
   killed before the outcome WHEN it starts THEN it starts no second agent, and
   reports `done` if Rex knows the block and the mission's program is in it (section 4),
   `uncertain` if not.
6. **Shutdown (2).** GIVEN an open `Commands` stream and a `Push` inside a sink WHEN
   `agentink-service` gets SIGTERM THEN the stream ends, the `Push` finishes or is cancelled
   whole, and the stores close after it, within the shutdown budget.
7. **Slow clone (4).** GIVEN a clone of 40 s WHEN the dialog launches THEN it returns
   after 20 s with `launching`, the note says `cloning`, and the Mac can launch
   another mission meanwhile.
8. **Stop during the clone (4).** GIVEN that clone WHEN the owner presses Stop at 25 s
   THEN the mission is not `stopped` before the host says so, and no agent starts.
9. **Cut after send (5).** GIVEN a launch sent and the link cut for 20 minutes before
   its outcome THEN the mission stays `launching`, and after the link returns there
   is one agent and the mission is `running`. GIVEN a launch the host never got THEN
   it ends as failed, *did not reach vps-1*, and no agent starts.
10. **Offline move (11).** GIVEN `step: architect` on both sides, no link, and
    `flow.sh` writing `step: developer` WHEN the link returns an hour later THEN the
    hub's file and board say `developer` with that log line once, at the host's time.
    GIVEN the hub moved to `qa` meanwhile THEN it stays `qa`, and the agent and the
    attention list get the notice. GIVEN a move the project's workflow forbids THEN
    the step stays, the text still arrives. GIVEN two allowed moves made offline, one
    that needs a note, THEN both are applied in order.
11. **Both edited (10).** GIVEN a base with 3 lines in `## Log`, one new line on each side,
    and both sides editing the same task line THEN the log has 5 lines, the task line
    is the hub's, and the host's text is in `rejected/`.
12. **Spec by hand (11).** GIVEN `INK-30` written on the Mac and never pushed WHEN the
    owner opens a terminal session on the host and sources `flow.sh` THEN
    `resolve_spec INK-30` finds it with the hub's text. GIVEN `INK-20`, tracked, edited on
    the Mac and not committed THEN the host gets the Mac's text over git's.
13. **Held for a terminal commit (7, 14).** GIVEN `parser` pushed, `próba` committed
    between two mission turns, `testy` committed in the next one THEN nothing is
    pushed, `held` names `próba`; after its release both are on the remote.
14. **Rebased after a release (7).** GIVEN a released finding and a rebase that keeps
    the same match THEN the push goes out with the lease.
15. **Main merged (7, 11).** GIVEN `main` changed the same spec WHEN `agentink-cli host
    merge-main` runs and the turn ends THEN the push goes out and the spec keeps the
    hub's text.
16. **GitHub away (7).** GIVEN a push that fails on the network at the last turn THEN it
    is tried again after a minute without a new commit. GIVEN a hub restarted meanwhile
    THEN it is tried at the start.
17. **Project not granted (3).** GIVEN a host with `agentink` only WHEN it pushes a
    question for `rex` THEN the item is refused and no event is written.
18. **Obsidian off, then on (13).** GIVEN `AGENTINK_OBSIDIAN_BACKUP=off` and the
    analyst's note v2 on the hub while the vault has v1 WHEN the researcher starts there
    THEN `agentink-cli host notes` gives v2 with `source: hub`, and the spec dialog shows it.
    WHEN Obsidian is turned on and the next actor starts at once THEN it gets v2 and so
    does the vault.
19. **Owner's correction (13).** GIVEN the owner changed a line of `summary.md` in
    Obsidian while the actor on the host wrote another section THEN the next actor has
    both. GIVEN both changed the same line THEN the vault's stays and the attention list
    says where the other is.
20. **Backlog (13).** GIVEN 30 MB of activity queued before the analyst's note WHEN the
    next actor starts THEN it never gets an older note than the one on its disk.
21. **Round of answers (6).** GIVEN 4 questions confirmed together WHEN they reach the
    host THEN the session is woken once and `agentink-cli answer` gives all 4.
22. **Write cut short (13).** GIVEN a 150 KB note and a Mac that sleeps after its third
    piece WHEN it wakes THEN the note is written again and the hub's copy is whole. GIVEN
    Obsidian that answers with nothing THEN no copy changes.
23. **Two copies (11).** GIVEN offline edits of one spec in the clone and in its worktree
    WHEN the link returns THEN both are in the hub's text, or the one that lost a line is in
    `rejected/`. GIVEN a new worktree with git's old text THEN nothing is sent from it.
24. **Marked session (14).** GIVEN a terminal session the owner marked as stopped WHEN the
    link is cut and returns THEN the session goes on and nothing is sent to it.
25. **Restored notes (13).** GIVEN a hub restored with note v1, a host that has v2 THEN v2 is
    on the hub, in `rejected/` and on the attention list, before v1 replaces it on the host.
26. **Reboot (5).** GIVEN a running mission and 12 unsent items WHEN the machine
    restarts THEN the daemon starts by itself, the mission is `failed`, *the machine
    restarted*, and the 12 items arrive once.
27. **Pane without its program (5, 6).** GIVEN a running mission and a confirmed answer WHEN
    Rex restarts and brings the pane back with a shell THEN nothing is typed into it, the
    mission is `failed`, *the agent's program is gone*, and the answer stays with its question.
28. **No lingering (15).** GIVEN an account without it WHEN the dialog launches THEN it
    refuses with the command to run, and no clone is made.
29. **Mac asleep (7).** GIVEN three turns with commits and no link WHEN the link returns
    THEN one `branch` item arrives, with the last commit, and GitHub gets that commit. GIVEN
    an agent that commits while the hub fetches THEN that commit stays on the host until
    its turn ends.
30. **A host that lies (7).** GIVEN an item whose `repo_dir` starts with `-`, holds `..` or
    an address THEN it is refused and no process starts. GIVEN an item for another host's
    mission or branch THEN it is refused. GIVEN an invented mission of `INK-30` in the host's list
    THEN its branch is `held` with `not_launched_here`, and `agentink/INK-30` does not move.
31. **Workflow file (7).** GIVEN a commit that adds `.github/workflows/x.yml` THEN the branch
    is `held` with `ci_file`; after its release it goes out; a changed file is held again. The same for `ż.yml`, for a
    deleted `.github/`, and for a merge that brings an older file back. GIVEN a branch made from an
    older `main`, or `main` merged into it, THEN it is not held.
32. **Restored hub and a branch (7).** GIVEN a mission that ended, its item accepted after the copy
    was made WHEN the restored hub connects THEN the item comes again and the branch goes out, or is
    `held` with `not_launched_here` when the launch was lost too. GIVEN a branch rewritten and
    pushed after the copy THEN it is `held` with `remote_changed`, and a release sends it.
33. **Two missions, one branch (7).** GIVEN `held` after the first mission of `INK-30` WHEN the second
    one commits THEN both show the same state and one release sends both commits. WHEN the owner
    launches `INK-30` on another host meanwhile THEN the dialog refuses and says why.
34. **Revoked with commits (7).** GIVEN one branch `waiting` and one `held` WHEN the owner revokes
    THEN both are named; with `--stop` the first is `failed`, the second still goes out after a
    release, and no SSH connection is opened.
