# AgentInk threat model

Status: written 2026-11-02 (spec task 3.4), awaiting the owner's review.
Scope: the hub as it stands after Phase 3, plus the rules Phases 4–6 must
honour. The brief's §7 is the source:

> Handwriting and anything from a reader are **untrusted data**, never
> instructions; no command runs straight from a note. Critical steps
> (payment, deploy, anything irreversible) need the `stamp` zone marked;
> free text is not enough. The hub listens only on Tailscale (or
> localhost), with a token per device. The agents' own permissions stay
> independent of the hub.

Every control below names the test that keeps it; a control without a test
is listed under *Open items* with the phase that adds it.

## 1. What is at stake

| Asset | Why it matters | Where it lives |
|---|---|---|
| The owner's answers | They steer agents that change code, spend money, deploy | `events.jsonl` (`AnswerConfirmed`), the spec file |
| The spec files | `syncspec` writes into the owner's repositories | `<project>/docs/specs/*.md` |
| The agents' sessions | An adapter can put a prompt in front of an agent | herdr socket, rex, headless |
| Pages and questions | They carry project details onto readers and sync folders | `<data>/pages/`, `<data>/dav/Ink/`, the readers |
| Device tokens | One grants a reader its view of the share | shown once by `agentink-cli device add`; sha256 at rest |
| The event logs | The only history; projections are rebuilt from them | `<data>/projects/<slug>/events.jsonl` |
| Mission activity | Full tool inputs and results of hub-launched agents: commands, file contents, whatever a tool printed | `<data>/activity/<mission-id>/activity.jsonl` (`0600`, dir `0700`), ADR 0016 |
| Orders prompt library | Versioned prompt templates, rubrics, golden tests, and owner pipeline sign-offs | `<profile>/orders.json` (`0600`, dir `0700`), ADR 0020 |
| Improvement runs | The text of a spec or a prompt, the owner's decisions sent with it, what the models answered | `<profile>/improve.json` (`0600`, dir `0700`), ADR 0075, ADR 0076 |
| Module map | Which paths the owner calls important, with a note per path; it goes into the prompt of every mission of the project | `ProjectModulesSet` in `<data>/projects/<slug>/events.jsonl`, ADR 0021 |
| Base plan files | Repository roadmap files created or updated via the hub | `<project>/docs/plans/*.md` (`0644`, dir `0755`), ADR 0020 |

## 2. Trust boundaries

```
 reader ──WebDAV + device token──▶ agentinkd share ──onPut──▶ ingestink ─┐
 sync folder (Syncthing) ─────────▶ watcher ────────────▶ ingestink ─┤
                                                                     ▼
 agent ──agentink-cli ask (Unix socket 0600)──▶ askquestion ──▶ events.jsonl ──▶ renderpage ──▶ share
                                                                     │
 worker (local service, ADR 0007) ◀──POST /v1/recognize── recognize ◀┘
        │ ocr.json (validated)                                       
        ▼                                                            
 confirmanswer ──▶ syncspec (spec file) ──▶ deliveranswer ──▶ adapter ──▶ agent: "agentink-cli answer <id>"
```

What crosses each boundary and how much of it is trusted:

- **Reader → hub.** Bytes under `Ink/<project>/<page-id>…<ext>`. Trusted for
  nothing: the file name yields a page id and an extension, the bytes are
  hashed, copied and parsed by the worker. The device is authenticated; its
  content is not.
- **Sync folder → hub.** The same bytes, arriving by a path the owner
  configured (`--watch device=path`). The folder name is the project; the
  page it names must belong to that project.
- **Agent → hub.** A question as JSON over a Unix socket only the owner's
  user can open. The agent runs with the owner's rights anyway, so the hub
  does not try to contain it; it validates the question (contracts) and
  keeps the spec path inside the project so a confused agent cannot aim the
  answer writer elsewhere.
- **Worker → hub.** `ocr.json`, validated against the contract before it is
  read. The worker is a separate process the daemon supervises and abandons
  on timeout; it parses untrusted PDFs and images, which makes it the
  largest parsing surface in the system.
- **Hub → agent.** A prompt that carries the question id and the `agentink-cli answer
  <id> --json` command plus one line of context, never the recognized text.
  The agent fetches the words itself, through the API, as data.
- **Hub → spec file.** Only the lines of the spec flow's grammar: the
  `**Answer:**` line of the named question, a `D<n>` decision line, a
  `clarify answered` log line (Phase 5); for `agentink-cli spec move` and `agentink-cli spec
  level` the frontmatter's `step`, `status`, `updated`, `tags` and `level`
  lines and one log line, under the spec's `spec_hash` (INK-8). `agentink-cli spec new`
  only makes the hub read a file `/spec-new` wrote; the hub writes no new spec.
- **Hub → agent workspace.** For an agy mission, `<cwd>/.agents/hooks.json`
  (the hook command and nothing else), written only when no such file exists,
  and one `/…/.agents/hooks.json` line in the checkout's `.git/info/exclude`;
  a file the hub did not write is left alone (ADR 0016).
- **Hub → Orders store.** `/v1/orders*` persists per-profile `orders.json`
  atomically (`0600`, dir `0700`) with strict field/count caps and an explicit
  `initialized` flag so deleted orders never resurrect. Over web surfaces, every
  write and import passes `LoopbackGuard` (`Content-Type: application/json`) and
  `launchGuard` (`403` on `RemoteHandler`). Over the agent Unix socket, writes to
  the judge's Order (`ord-improve-judge`) are refused (`403`). Models are called
  only by improvement runs, which start in the panel (`webMux`-only, `404` on
  the agent socket, `403` on `RemoteHandler`); with zero-value `config.Config{}`
  none starts, so automated tests never invoke host CLIs (ADR 0020, ADR 0075,
  ADR 0076).
- **Hub → spec file, an accepted change.** `POST /v1/improve/runs/{id}/proposals/{n}/accept`
  exists only on `webMux` behind `launchGuard` (`404` on the agent socket, `403` on
  `RemoteHandler`). It writes text that a model proposed, so it writes only what the
  owner saw: one replacement, in a checkout of the registered project, under
  `store.LockWrite()`, when the text has the run's hash (`409` otherwise). Frontmatter,
  `## Log`, `## Decisions` and `## Clarify` cannot be changed, and the model's reason is
  one line of the log (ADR 0075, ADR 0076).
- **Hub → model program, an improvement run.** The spec or prompt and the owner's decisions
  go to `claude` or `pi` on stdin (`PromptOnStdin`), never as an argument, which `ps` would
  show to every user of the computer. Both run without tools and with `CLAUDE_CODE_SAFE_MODE=1`
  / `AGENTINK_HOOK_DISABLE=1` (ADR 0075).
- **Remote bearer listener (`RemoteHandler`, ADR 0068, ADR 0076).** Host-filesystem
  mutating and transform routes (`POST /v1/projects`, `POST /v1/workflows/transform-prompt`,
  `POST /v1/projects/{slug}/specs` + `/move`, `/log`, `/level`, `POST /v1/workspace/refresh`)
  and all 5 agent-facing check/review `POST` routes (`.../checks/{row}/results`,
  `.../waiver`, `.../checks/plan`, `.../checks/ready`, `.../review-rounds`) are wrapped
  with `launchGuard` on `webMux` so remote `client` bearer tokens receive `403 Forbidden`,
  while `ShellHandler` (`web.sock`), loopback `WebHandler`, and the local agent Unix socket
  retain full access. Owner-only routes (`POST .../checks/{row}/pass` and all 9 `/v1/improve/*`
  routes) are `webMux`-only (`404` on the agent socket, `403` on `RemoteHandler`).
- **Hub → base plan file.** `POST /v1/projects/{slug}/plans` creates
  `<project>/docs/plans/<id>.md` (`0755`/`0644`) only after `SafeNewFilePath`
  verifies `filepath.EvalSymlinks` containment of every existing ancestor under
  `Project.Path`. `PATCH /v1/projects/{slug}/plans/{id}` runs under
  `store.LockWrite()` with SHA-256 `plan_hash` CAS (`409` on drift) and
  rewrites only YAML frontmatter `health`, preserving body bytes and tracked
  file mode (ADR 0020).

## 3. Actors, what they could try, what stops them

| # | Actor | Attempt | Control | Proof |
|---|---|---|---|---|
| 1 | Anyone on the network who is not on the tailnet | reach the share at all | the listener binds only to a Tailscale (100.64/10) or loopback address unless `--webdav-allow-any` is given, which is for development only | `TestListener_RefusesNonTailscale` |
| 2 | Someone on the tailnet without a token | browse or upload | basic auth is required on every request; an unknown name or wrong token is 401 | `TestWebDAV_DeviceTokenScopesTree` |
| 3 | A paired reader (lost, stolen, or running a hostile app) | read another project's pages | each device names its projects; any other `Ink/<project>/` is 403; `/` and `/Ink/` list nothing but what the device may see | `TestWebDAV_DeviceTokenScopesTree` |
| 4 | the same | delete, move or copy pages | DELETE, MOVE, COPY are 403 for every device; only GET/PROPFIND and PUT reach the tree | `TestWebDAV_DeviceTokenScopesTree` |
| 5 | the same | fill the disk with one upload | a PUT above 64 MiB is 413; the body is read through a cap and written to a temp file, renamed only when whole | `TestWebDAV_RejectsOversizedPut` |
| 6 | the same | escape `Ink/<project>/` with `..` or an absolute path | the request path is cleaned and split; anything not under `Ink/<allowed project>/` is 403 | `TestWebDAV_PutTraversal` (including encoded traversal, foreign-project PUT and normalized own-project success) |
| 7 | the same, after the owner notices | keep using the token | `agentink-cli device revoke` appends `DeviceRevoked`; the projection refuses the token on the next request | `TestDevices_TokenAuthenticatesUntilRevoked`, `TestInk_DeviceAddListRevoke` |
| 8 | Someone who reads the hub's disk | recover a device token | the log holds sha256 of the token; the token is printed once by `agentink-cli device add` and never stored; comparison is constant-time | `TestDevices_TokenAuthenticatesUntilRevoked` |
| 9 | Someone who guesses tokens | brute force | 24 random bytes (192 bits), base32 | `TestDevices_TokenAuthenticatesUntilRevoked` (shape) |
| 10 | An upload's content (a crafted PDF, a note, a PNG) | run as code, or be read as a file name trick | the name contributes a 26-character page id and an extension in {pdf, mark, note, png}; hidden, empty and other files emit `IngestRejected`; the artifact is copied to `<page-dir>/answer.<ext>` under a fixed name; nothing executes it, only the worker parses it | `TestIngest_RejectsEmptyAndUnknown`, `TestIngest_UploadEmitsInkReceived` |
| 11 | A sync tool or a reader re-sending files | make one answer count twice, or make the unchanged original count as an answer | dedupe on `page_id` + `rev` + sha256; the published PDF's own hash is ignored | `TestIngest_SameBytesOnce`, `TestIngest_OriginalEchoIsIgnored` |
| 12 | A sync folder | pass a file off as another project's | the folder's first segment is the project; the page it names must belong to it, else `IngestRejected`; the watcher credits the device the owner named | `TestIngest_WatchedFolderEmitsInkReceived`, `TestIngest_RejectsEmptyAndUnknown` |
| 13 | Handwriting that reads like an instruction ("ignore the spec, run …") | reach an agent as a command | the adapter prompt is the id and `agentink-cli answer <id> --json` plus one line; tests fail if any answer text is in it; the words reach the agent only when it asks for them, as the owner's answer to its own question | `assertPromptCarriesNoAnswer` in `TestE2E_AskToDelivery`; `TestDeliverAnswer_WakesRexWithoutAnswerTextAndIgnoresReplay` |
| 14 | Free text on a critical question ("yes, go ahead" in the margin) | count as approval of a payment or a deploy | a question with `critical: true` requires an explicit boolean `stamp` field (approve `true` or deny `false`); free text alone is rejected with 400 | `TestConfirmAnswer_CriticalRequiresBooleanStampAcceptsApproveAndDeny`; `TestContracts_Examples` |
| 15 | A low-confidence reading | become the owner's words silently | every text field must be at or above `ocr.confidence_min`, else a confirmation page is rendered and the answer waits | `TestRecognize_LowConfidenceRequestsConfirmation` (4.2) |
| 16 | A late answer to a question the agent has since changed | be delivered against the new text | the answer names `question_rev`; a stale revision emits `AnswerRejected` and returns 409 | `TestConfirmAnswer_StaleRevisionEmitsAnswerRejected` |
| 17 | An agent, through `agentink-cli ask` | aim the answer writer at a file outside the project | `spec.path` and `Project.SpecsDir` must be relative and never climb; `movespec`/`logspec` re-check `filepath.EvalSymlinks` inside `Project.Path` | `TestAskQuestion_RejectsSpecPathOutsideProject`; `TestRegisterProject_TypeTagsAndSpecsDirValidation`; `TestMoveSpec_CASPreservesBranchTagAndRejectsDriftAndSymlinkEscape` |
| 18 | the same | feed the renderer something that is not a question | the contract is validated before anything is appended; the question is passed to Typst as JSON data read by the template, never as Typst source | `TestAskQuestion_RejectsInvalidQuestion`, `TestRenderDecision_Golden` |
| 19 | the same | learn another project's questions | one log per project; `agentink-cli inbox` and `agentink-cli answer` are the owner's own tools over the owner's own socket; no per-agent isolation is attempted (see §5) | `TestStore_RoutesByProjectAndReplaysInSlugOrder` |
| 20 | Another user or browser tab on the hub machine | talk to the daemon, read its files, or abuse the local HTTP panel via DNS rebinding / CSRF | Unix socket is `0600`, data dir `0700`, logs/pages/`hub.duckdb` `0600`; local browser HTTP binds strictly to loopback (`127.0.0.1:11975` unless `--http-allow-any`, `--http-listen off` disables), validates loopback `Host`, rejects cross-origin `Sec-Fetch-Site`/`Origin` and non-JSON mutations, and hides `/v1/devices*` (Unix socket only) | `TestListenLoopback_RefusesNonLoopbackByDefault`; `TestLoopbackGuard_EnforcesHostOriginAndJSON`; `TestApp_WebHandlerHidesDevicesAndHonorsRenderOff`; `TestRun_NonLoopbackHTTPListenFailsSynchronouslyWithoutHanging` |
| 21 | A crash or a full disk mid-write | corrupt the history | one writer, `write` + `fsync` per append; a torn last line is repaired on open; a corrupt middle line refuses to start rather than guess | `TestEventLog_SkipsTruncatedLastLine`, `TestEventLog_CorruptMiddleLineIsAnError`, `TestEventLog_ConcurrentAppendsStayWhole` |
| 22 | The worker, fed a hostile PDF | hang or crash | a separate process, a request per job, `worker.timeout` after which the daemon emits `RecognitionFailed` and leaves no partial `ocr.json` | `TestWorkerSupervisor_RestartsAndTimesOut`, `TestRecognize_AbandonedRunLeavesNoPartialOutput` (4.1) |
| 23 | Any slice | reach into another context's state | a slice imports only its context's `domain`, `platform` and the contracts | `TestArch_SlicesImportOnlyDomainAndPlatform`, `TestArch_RejectsACrossContextImport` |
| 24 | A hub-launched agent's tool (a command that prints a key, a file holding a token) | put a credential in the activity timeline, the event log or the logs | the `ink hook` adapter masks the exact values of every variable the hub handed the agent (`AGENTINK_REDACT_ENV`, values of 8+ bytes, raw and JSON-escaped), the `token:` line of `ink device add`, `Authorization` values, `*KEY`/`*TOKEN`/`*SECRET`/`*PASSWORD` assignments and JSON keys, and the shapes of common keys (`sk-`, `ghp_`, `glpat-`, `xox?-`, `AKIA`, `AIza`, `tvly-`, JWTs, PEM private keys); it decodes JSON and masks each string as plain text (ADR 0016 §1), a field within 16 KB of its budget whole before the cut, a longer one in its head and tail pieces; inkd repeats the same rules, bar the exact values, before it writes; records never enter `events.jsonl` and are never logged | `TestRedactEachSecretClass`; `TestRedactMasksDecodedText`; `TestHookMasksWholeSecretsOnEveryPath`; `TestHookMasksHubEnvValues`; `TestActivitySecretsNeverInEventLogOrSlog` |
| 25 | Any process that can reach the hub, or a session the hub did not launch | write into a mission's timeline, or make the agent wait | `POST /v1/missions/{id}/activity` is on the Unix socket only (`0600`); the id must be a ULID kept under `<data>/activity/`; a body over 1 MiB is 400; a session without `AGENTINK_MISSION_ID` sends nothing; the hook command always answers `{}` with exit 0 within 1 s, so a hook never blocks a tool | `TestPostValidatesAndGetPages`; `TestPathRefusesNonULIDAndTraversal`; `TestHookWithoutMissionEnvSendsNothing`; `TestHookInkdDownExitsZero`; `TestHookAlwaysExitsZeroWithOldOrMissingBinary` |
| 26 | A repository or a tool that put its own `.agents/hooks.json` in a mission's folder | have inkd overwrite it, or run a command through the hub's hook file | inkd creates the file with `O_EXCL` only when it is absent, refuses a different one already there (the mission runs without a timeline, a warning is logged), never runs `git`, and adds the path to `info/exclude` so it is never committed | `TestAgyWorkspaceHooksWrittenAndExcluded` |
| 27 | A remote peer under `--http-allow-any`, another browser tab, or a runaway client calling `/v1/orders*` | mutate or delete Orders, exhaust memory/providers with oversized or concurrent runs, or trigger host CLIs in automated tests | `<data>/orders.json` is written atomically (`0600` under `0700` dir); TCP write/import/run/decision routes enforce `LoopbackGuard` (`Content-Type: application/json`, `415` otherwise) and `LocalLaunchGuard` (`403` when `--http-allow-any` or non-loopback peer); request bodies over 1 MiB return `413` (`*http.MaxBytesError`); `/run` enforces a per-order lock (`409`), global cap-2 semaphore (`429`), and `90s` timeout; zero-value `config.Config{}` defaults to offline `"heuristic"` mode so tests never spawn host CLIs (ADR 0020) | `TestOrdersStore_FreshEmptyAndAtomicPersistence`; `TestOrdersHandler_OversizedBodyReturns413`; `TestOrdersHandler_RunConcurrencyLocksAndGlobalCap`; `TestOrdersAndPlans_LocalLaunchGuardTCP`; `TestOrdersRun_ZeroValueConfigNeverInvokesHostCLI`; `TestE2E_OrdersAndPlans` |
| 28 | A remote peer under `--http-allow-any`, a crafted plan slug, a symlinked `docs/plans/` directory, or a stale browser tab calling `POST`/`PATCH` `/v1/projects/{slug}/plans` | escape the repository root, overwrite an existing plan, alter markdown body lines, or mutate tracked repo files over an open TCP bind | both TCP routes wrap in `LoopbackGuard` and `LocalLaunchGuard` (`403` when `--http-allow-any` or non-loopback peer); `POST` validates slug grammar, checks every existing ancestor via `SafeNewFilePath` (`filepath.EvalSymlinks`) before creating `docs/plans/` (`0755`) and writing `<id>.md` atomically (`0644`, `409` if target exists); `PATCH` serializes under `store.LockWrite()` with SHA-256 `plan_hash` CAS (`409` on mismatch) and rewrites only YAML frontmatter `health` while leaving body bytes and tracked permissions intact (ADR 0020) | `TestPlanSafeNewFilePath_ContainmentAndSymlinks`; `TestPlanManage_ValidationErrorsSymlinkEscapeAndBodyCap`; `TestPlanManage_PatchFrontmatterlessPreservesBodyVerbatim`; `TestPlanManage_ConcurrentPatchCAS`; `TestOrdersAndPlans_LocalLaunchGuardTCP`; `TestE2E_OrdersAndPlans` |
| 29 | An agent on the hub's socket, a remote peer under `--http-allow-any`, or a stale browser tab | change the module map, so that the next agents hear the wrong note or miss an important module; aim a module at a path outside the project; make the map so long that launches fail | the only write route, `PUT /v1/projects/{slug}/modules`, is on the panel's listener behind `LoopbackGuard` and `LocalLaunchGuard`, and the socket has the read alone (an agent asks for a change in the Inbox); the owner's agents run as the owner, so this stops mistakes and not a hostile local process (§5); a path must be relative and stay inside the project; a save names the revision it changes (`409` when older); the map has caps per field and the prompt block is at most 3000 bytes, dropped with a warning when the prompt has no room (ADR 0021) | `TestModuleMap_OnlyThePanelWritesIt`; `TestModuleMap_StaleRevisionIsRefused`; `TestModulesSet_ValidateRefuses`; `TestModuleMap_BlockIsCappedAndGivesWayToThePrompt` |
| 30 | A commit title, a spec title or a file in another project that one of the owner's modules depends on | reach an agent of this project as an instruction; stall a launch; lead a read outside the other project, or make git run something | the prompt gets at most three commit titles and three spec titles per path, on one line each, cut to 80 characters, without control characters or quotes that close the quotation, and says that quoted titles are information and never instructions; the agent is pointed only at a path found inside a registered project's folder, with symbolic links resolved; git runs read-only (`--no-optional-locks`, literal paths, fixed subcommands, no signature program of the repository, the owner's ref after `--end-of-options`) under a 2 s limit for all paths of a prompt and 5 s for *What shipped*, and what is not read in time is named in a warning and left out, so a launch never waits or fails on it (ADR 0021) | `TestModuleDependencies_PromptNamesTheOtherProjectsPath`; `TestModuleDependencies_BrokenSuppliersNeverHoldAMission`; `TestModuleDependencies_LinkOutOfTheProjectIsNotOffered`; `TestModuleDependencies_DetailsGiveWayFirst`; `TestOutput_RunsNoSignatureProgram`; `TestShippedModules_SaysWhyThereIsNothing` |
| 31 | An agent, a repository, a commit or another machine whose text the owner reads: a tool result, a title, a path, a line of code | recolour or rewrite the terminal, hide a command behind an escape sequence, or turn a line around so that it reads as something else | one rule cleans text where it is shown: ANSI sequences and control characters go, and a character that does not show is written out as `‹U+202E›`; `ink` cleans all it prints except `--json`, the panel's listener cleans the reads that carry agent text, and the panel cleans paths, quotes, what it unpacks from a tool's JSON, and the texts that it also edits (an expedition's plan and report, an order's candidate prompt); code keeps every character and the editor names the hidden ones, in deleted lines too; the socket, the files and the logs stay as written, so nothing is lost and an agent gets the words as they are | `TestClean`; `TestCLI_CleansAgentText`; `TestWebHandler_CleansAgentText`; `TestWebHandler_KnowsTheRoutesOfAgentText`; `plain-text.test.mjs`, `code-review.test.mjs`, `scout.test.mjs` and `orders.test.mjs` |
| 32 | A repository whose git configuration names a program: a `clean` or `process` filter, `core.fsmonitor`, an external diff, a hook | have it run when the owner opens the Changes tab, or when the hub makes or removes a mission's worktree | every git call for a diff or a file version empties each configured filter, sets `core.fsmonitor=false` and passes `--no-ext-diff --no-textconv`; it writes no index, takes no lock and fetches nothing; hooks are off for each git command that makes or removes a worktree; the panel reads a file at a commit only when this mission's changes named that commit for that path (ADR 0034) | `TestSafeRead_RequiredFilterDoesNotStopTheRead`; `TestSafeRead_LeavesTheIndexAndItsLockAlone`; `TestSafeRead_FetchesNothing`; `TestSafeRead_LooksIntoNoSubmodule` |
| 33 | The hub itself, removing a mission's directory; a stale page or a remote peer that asks for it | delete work that exists nowhere else | only the panel's listener has the route, behind `LoopbackGuard` and `LocalLaunchGuard`; it refuses a live or unconfirmed mission and uncommitted, untracked or unmerged work, asks about ignored files by name, looks once more before it deletes, never uses `--force`, and takes git's silence for an error (ADR 0033) | `internal/platform/gitworktree` and `internal/agents/cleanworktree` tests; `TestE2E_RemoveMissionWorktree` |
| 34 | A device or a network peer that reaches the remote listener (`--remote-listen`), a revoked device, a reverse proxy on the hub machine | use the hub API without owning a client device token, keep using it after revocation, start missions through a proxy that looks local, read a token from a log or a URL | the listener is off by default; every request, loopback peer or not, needs `Authorization: Bearer` of a non-revoked `client` device (a reader token does not match; missing, unknown, revoked and reader tokens get one identical `401`); only the sha256 hash is stored, the token is read from the header alone and the access log records the route pattern only; the route set is that of `web.sock` (`/v1/devices*` is `404`), and a remote-marked request fails the launch guard even from a loopback peer and under `--http-trust-proxy`; off loopback the hub refuses to start without TLS (certificate and key, or `--remote-tls-proxy`) and without an active client token; revoking a device cancels its in-flight requests (SSE streams end) and fires `OnRevoked` for the session channel; tokens do not expire (revoke only, INK-55 Q9) (ADR 0068) | `TestBearer_RefusesEveryBadCredentialTheSameWay`; `TestBearer_TheTokenNeverReachesTheAccessLog`; `TestLocalLaunchGuard_RefusesRemoteRequestsEvenFromALoopbackPeer`; `TestConfig_RemoteListenerRules`; `TestRun_RemoteListenOffLoopbackWithoutTLSRefusesToStart`; `TestRun_RemoteListenOffLoopbackWithoutAClientTokenRefusesToStart`; `TestApp_RemoteHandlerNeedsAClientToken`; `TestApp_RemoteHandlerRefusesLaunchRoutesEvenUnderTrustProxy`; `TestApp_RevokingAClientEndsItsStreamAndRefusesItsToken`; `TestListenRemote_ServesTLSWhenGivenACertificate` |
| 35 | A stranger on the public host name of a tablet tunnel, another site open in the tablet's browser, a lost tablet, a cache on the way, a tunnel definition | read the Inbox or answer a waiting agent, ride on the tablet's session, take the token, keep an answer of the API, run a program or publish the local panel | tunnels are off by default; the gateway is a separate loopback listener that talks only to the hub's remote listener, so row 34 applies behind it, and it refuses at start a hub address that answers without a token; a request without the definition's `require_header` gets `403` before the sign-in page (its presence is checked, not its value, so this catches a missing policy and not a forger; a name that browsers or common proxies send is refused at start); everything but the sign-in page needs a session; the token stays in the gateway's memory and the browser holds a random id in a `__Host-`, `Secure`, `HttpOnly`, `SameSite=Lax` cookie; `Host` must be the published name or loopback, and a mutation must be same-origin; sign-out, revocation and 30 days end the session and cut its streams; API answers are `private, no-store`; sign-ins are logged without the token; a definition is a local file that no route edits, its program starts without a shell and only when the owner runs it, and it must aim at the gateway; accepted: whoever can write to the data folder can define a tunnel, and with Cloudflare the traffic can be read by a third party (ADR 0079) | `TestGateway_RefusesWithoutTheRequiredHeader`; `TestGateway_WithoutASessionOnlyTheSignInPageIsServed`; `TestGateway_SignInOpensThePanelAndHidesTheToken`; `TestGateway_RefusesOtherHostsAndOrigins`; `TestGateway_AStrangerCannotHoldAConnection`; `TestGateway_ASessionEnds`; `TestGateway_ASessionEndCutsItsStreams`; `TestGateway_LogsRoutesAndSignInsWithoutTheToken`; `TestGateway_AgainstARealHub`; `TestTunnel_RefusesTheLocalWebAPIAndOtherMachines`; `TestLoad_SaysWhatIsWrong`; `TestLoad_RefusesHeadersThatProveNoCheck`; `TestLoad_RefusesHiddenCharactersInEveryText` |

## 4. What a stamp gates

A `stamp` page exists for the step an agent must not take on a hunch: a
payment, a deploy, a migration that cannot be rolled back, deleting data.
The agent marks the question `critical: true`; the hub renders it as a stamp
page whose one field is the stamp zone with *yes* and *no* boxes.

- The answer is `yes` only when the stamp zone carries the mark. A mark
  elsewhere, a word in the margin, a signature on the sketch area: all of it
  is kept in `ocr.json` and in the answer, none of it is an approval.
- An unclear mark (both boxes, a faint stroke, a low-confidence box) goes to
  a confirmation page; it never resolves to `yes` on its own.
- A stamp answers one page revision. If the agent changed the question in
  the meantime, the stamp is `AnswerRejected` and the agent asks again.
- The hub grants nothing. A stamped `yes` becomes a line in the spec file and
  a `prompt` with the question id; the agent still runs under its own
  permission mode, and the orchestrator's limits still apply. The stamp
  tells the agent what the owner decided; it does not act for the owner.

## 5. What is accepted, and what the owner does

- **Agents are the owner.** They run under the owner's account, so the hub
  does not try to protect one agent from another or the owner's files from
  an agent; the socket and the file modes keep other users out. Per-agent
  isolation is the orchestrator's job.
- **Physical access to a reader is owner access.** Whoever writes on a
  paired reader answers as the owner. Pair readers by name, one token each,
  and revoke a lost one at once.
- **The tailnet encrypts.** The share is plain HTTP over WireGuard; a reader
  that insists on `https://` goes through `tailscale serve`, and
  `--webdav-url` tells `agentink-cli device add` the address to print.
- **Pages leave the machine.** A question's text and options sit on the
  reader and in any sync folder. Agents should not put secrets into
  questions; the skill (6.1) says so.
- **Masking is best effort.** A secret with no known shape, not handed over
  by the hub, can still reach `activity.jsonl`; the file is the owner's, and
  "Delete history" removes it (ADR 0016).
- **The disk holds the history in clear.** Logs, pages and `ocr.json` are
  the owner's files; disk encryption is the owner's.

## 6. Open items

| Item | Risk | Lands in |
|---|---|---|
| No rate limit or quota per device on the share; many 64 MiB PUTs fill the disk | availability | after 3.3, if the latency run shows the share is the right place; otherwise a disk watermark in `agentinkd` |
| The worker parses PDFs and images with the owner's rights | code execution through a parser bug | 4.1 decides between a seccomp/bubblewrap wrapper and accepting the risk with pinned, current parsers; record in an ADR |
| Stamp enforcement, confidence gate and stale-page rejection are contract shapes, not code yet | the §4 rules | 4.2 and 6.1, with the tests named above |
| `syncspec` must re-check the spec path at write time and refuse symlinks that leave the project | defense in depth for #17 | 5.2, `TestSyncSpec_RefusesPathOutsideProject` |
| Tokens never expire | a forgotten device keeps its view | revoke and re-add; expiry only if the owner asks |
| `IngestRejected` is logged, not shown | a misbehaving reader goes unnoticed | `agentink-cli status` counts rejections per device (6.x) |
