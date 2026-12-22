# INK-2 — Evidence and plan checks: implementation contract

**Status: owner choices recorded; not implemented or verified.** This is the
sole temporary extra file. Q1–Q4/D1–D5 define the accepted scope; on 2026-11-03
the owner selected Q5=B, Q6=A, Q7=A, Q8=A (D6–D9): standalone Go controller,
working-copy fingerprints, the outcome plan and one builder plus fresh review.
The owner's words are recorded in the spec, not inferred from critic verdicts.
ADR 0010 remains proposed until close. No orchestration engine is introduced.

## 1. Boundary and trust

The entry point is `cmd/specguard/`; private, standard-library-only code lives
in `internal/platform/specguard/`. This is repository/workflow infrastructure,
not a new product bounded context or implementation of INK-1's syncspec/OCR.
It MUST NOT import product contexts, worker code, or introduce external Go
libraries. Existing import-boundary tests remain enabled; no `pkg/`, second Go
module, daemon or Python dependency for this controller is introduced.

The shell adapter invokes current source from the repository root with
`GOTOOLCHAIN=local ${GO:-go} run -mod=readonly ./cmd/specguard ...`. Go's build
cache may be reused; an unchecked old binary MUST NOT substitute for current
source. Go >= the existing go.mod requirement (1.25) must already be available.
Missing Go or a build error denies the guarded operation; there is no automatic
toolchain installation. Merely sourcing flow.sh or preparing an analyst,
researcher or architect note MUST NOT require running the Go controller.

- The tool MUST validate the recorded plan before execution, capture local check
  executions, and validate/report readiness against the current input. It MUST
  NOT monitor whether subsequent edits respect planned file ownership (Q2).
- The shell adapter MUST retain sole ownership of Obsidian writes, through the
  CLI. The tool MUST NOT import the OCR worker, start agentink-service, install software,
  change model settings, or execute owner-started paid/device/shared checks.
- This is a cooperating local workflow, not a tamper-proof security boundary.
  An agent or program able to rewrite the tool and its records can bypass it.
  Imported owner decisions are transcriptions with provenance, not signatures.
- A recorded successful execution establishes only the planned check's result
  for the identified input. It does not establish test adequacy, semantic plan
  completeness, owner comprehension, or an environment-independent proof.
- The local process MUST have one cooperating writer per worktree. Input hashes
  at start/end/readiness are boundary checks, not continuous mutation monitoring
  or protection against a transient edit-and-restore between those boundaries.

## 2. Approved plan and input identity

The spec MUST have one versioned JSON execution block under `## Plan`, delimited
by an unambiguous `spec-flow-plan:v1` marker. Clarify, Answer, Decisions and Log
retain their existing grammar. Human-readable tasks/gates MUST be rendered from
that block; conflicting command/requirement/task presentations MUST be rejected.
Checkboxes and gate results are progress, not a second editable execution plan.

The execution block MUST describe:

| Field | Minimum meaning |
|---|---|
| version, spec, part, kind | Version 1; matching spec; stable future-part ID; change or fix |
| requirements | Unique ID, agreed outcome, acceptance basis, required check IDs and readiness stage |
| tasks | Unique ID, requirement/decision references, prerequisites, planned write scopes and proof check IDs |
| checks | Unique ID, argv array, repository-relative cwd, place, starter, timeout, stage and success predicate |
| parallel groups | Explicit tasks permitted to run together; absence means sequential |
| inherited open obligations | References to retained unfinished gates of older parts; no fabricated historic success |

An empty or unknown version, duplicate ID, unknown reference, missing proof,
invalid path, dependency cycle, or overlapping planned writes inside a parallel
group MUST fail validation. Dependent tasks MUST NOT be in the same parallel
group. Sequential tasks MAY write the same path. Write scopes MUST use a
specified conservative overlap rule: normalized literal paths and directory
prefixes; unknown globs, parent traversal and symlink-based escapes are rejected,
not treated as disjoint. This validates descriptions, not actual later edits.

A minimal fix MUST be supported without an ADR, decision-ID reference or extra
file: one requirement, one fix task with proof and one gate. It MUST still have
an approved plan, current verification, review, QA and close. If it requires a
new decision, the existing return to architect still applies.

Approval MUST identify the plan/scope digest, the owner's words, date and source
question/answer. It MUST NOT be inferred from a critic verdict or from A answers
to Q1–Q4. A semantic plan/scope change MUST invalidate approval and readiness.
Pure presentation/progress changes MUST NOT change the normative plan digest.

Input identity MUST include all tracked and non-ignored untracked repository
paths, file modes and contents, including deletions and symlink targets without
following links outside the repository. It MUST NOT be limited to task write
scopes. Tracked test inputs MUST NOT disappear due to ignore rules. Ignored
build output, Git internals and the evidence store are not source inputs; checks
that depend on external data/environment MUST declare that acceptance basis.
The tool MUST NOT claim to fingerprint arbitrary ignored files or the host.

For the active spec, normalization MUST retain immutable scope/plan/answers,
while separating documented frontmatter bookkeeping, task completion, gate
results and appended Log. Other documents, tooling and instructions remain
ordinary inputs. Unknown/unparseable shapes MUST fail closed. Tests MUST show
that changing Plan or a requirement invalidates the binding even though adding a
result/Log line does not. Whole-file or whole-directory exclusion is forbidden.

**Selected Q6-A:** fingerprint actual working files. Uncommitted inputs are
allowed; required checks which enumerate tracked files MUST first have every
new intended input visible to Git, as the existing build cycle requires. Full
staging is NOT required. Q6-B is a historical alternative, not a second mode to
implement. Canonical fingerprint v1 is SHA-256 over a deterministic, sorted
manifest of repository-relative names, file kind/mode and content/target hashes,
plus normalized spec/plan/check identities. Git internals and evidence output
are excluded, not ordinary documentation. Unsupported file kinds or ambiguous
normalization MUST fail closed, never silently disappear from the manifest.

The chosen fingerprint algorithm MUST be versioned. Command, plan, declared
acceptance criteria and relevant declared environment changes MUST invalidate
reuse. Do not store secrets or dump the full environment. Identical tested bytes
may be bound to the resulting commit; HEAD alone is never the input identity.

## 3. Commands and executed evidence

The Go CLI exposes `validate-plan`, `run <check-id>`, `ready <stage>`, `report`,
`recover` and `close-check` (prepare/inspect/finalize). Repository and spec paths
are explicit; paths MUST resolve within the selected repository. Responses are
versioned JSON diagnostics on stdout, with human diagnostics on stderr. Exit 0
means the requested check succeeded or an observational report was produced;
nonzero covers invalid plan/approval, failed/stale/missing evidence, contention
and infrastructure errors. A report exit 0 is not permission to advance: only a
successful stage-specific guard can authorize its declared transition.
Adapters MUST reject missing/malformed JSON and nonzero build/process exits,
and MUST NOT accept an unchecked boolean "ready" as proof.

A local run MUST execute only the approved check's argv with shell evaluation
disabled, declared cwd and timeout. A check whose starter is owner MUST be
refused by `run`, not silently invoked. The adapter MUST capture start/end,
code/plan/check identity, exit status, stdout/stderr and artifact hashes.

Success MUST satisfy the recorded predicate, not just an arbitrary exit-zero
wrapper. A skipped or empty test where an actual assertion was required MUST
NOT count as passed. No recipe tail, truncated log or unfinished child process
may be silently interpreted as complete output. Missing executables, timeout,
interruption or output-limit exhaustion MUST be distinguishable from passing.
Version 1 limits: execution block at most 256 KiB; at most 512 requirements,
512 tasks and 512 checks; at most 32 MiB combined stdout/stderr per run; each
check declares a timeout in 1..3600 seconds. Unknown/malformed/oversized input
MUST fail validation. Output/time overflow MUST produce an incomplete record,
never a success. Raising a per-check budget changes its approved identity;
versioned format limits change only with updated contract/tests. Normal
completion/timeout MUST stop and wait for owned subprocesses; an orphan after
a crash is a recovery diagnosis.

G7's `just e2e` recipe MUST retain full verbose Go test stdout/stderr, without
`tail -20` in the executed pipeline. Its success predicate MUST require exit 0,
a complete `--- PASS: TestE2E_AskToDelivery (...)` top-level test result and a
successful package result for `github.com/mkubasz/agentink/e2e`, with no skip/fail
result for that test. Exit-zero skip/empty output, loss of the required result,
or incomplete capture MUST leave G7 notProvable. Human console summaries MAY be
shortened only after the full evidence has been captured and hashed. Fixtures
MUST test actual-pass acceptance, exit-zero skip, empty and truncated-output
rejection; no real Typst installation or paid/device call is needed for fixtures.

The input fingerprints before/after the command MUST match. Readiness MUST
compare the completed receipt with current inputs, current approval, current
checks and actual readable log artifacts. A stale, missing, interrupted or
incomplete record MUST NOT be reused. A failed run is evidence of a failure,
not evidence of readiness. TDD's prior red proof and independent review remain
required by the build cycle; recording a runner exit is not their substitute.

## 4. Local state and publication lifecycle

Local runs live under the common Git directory, separated by worktree identity,
spec and part. Different worktrees MUST NOT share a current-success pointer.
Runs have unique IDs and atomic terminal receipt writes. The exclusive
cooperating-writer lock MUST be at `spec-flow/locks/<worktree-id>`, not below the
spec/part path: two specs in the same worktree share this one lock.

The shell coordinator or direct runner MUST acquire that lock before protected
plan/approval writes, execution and receipt writes, readiness validation, or
close preparation/finalization. For a transition it MUST hold the same lock
from validation through all protected repository/vault publication writes and
the final input check. It MUST NOT release it between a successful check and
`bump`/`move_card`. Nested checker calls by that coordinator MAY reuse only its
validated lease (worktree ID, owning process and unique operation token), not
reacquire a different per-spec lock or accept an arbitrary JSON ready flag.
Pure observational reads MAY run unlocked but cannot grant an advance.

A second cooperating controller in that worktree MUST return a contention
diagnosis before protected mutations, even when its spec/part differs. Recovery
MUST refuse a live lock; abandoned execution stays unproved and a later run gets
a new ID. Waits for an owner release the operation without granting readiness;
resumption acquires and revalidates. Unrelated worktrees and shared-vault
multi-writer transactions are outside this bounded guarantee.

No database, daemon, scheduler or automatic retry of paid work is introduced.
Existing actor notes retain the published material result.

| Event / exit | State and required behavior |
|---|---|
| Start | Durable started record; no readiness credit; lock held |
| Complete successfully | Atomic passed receipt only with matching inputs, predicate and complete artifacts |
| Check fails | Atomic failed receipt with actual output; no readiness credit |
| Timeout/output limit/interruption | Incomplete/interrupted receipt; stop owned children where possible; no credit |
| Tool crashes before terminal receipt | Started is not passed; next invocation diagnoses recovery |
| Retryable infrastructure failure | Explicit new run after inspection; never rewrite a prior failure into success |
| Source/plan/check changes | Prior record remains history but is stale; changed plan also requires reapproval |
| Manual retry | New run ID; fresh inputs and checks; no inheritance of success |
| Evidence/log deletion or clone without local store | Missing current evidence; rerun required, not rehydrate success from prose |
| Recovery / abandoned lock | Inspect owner process and children; do not clear a live lock or kill unrelated PIDs; uncompleted run remains unproved |
| Sweep | No automatic deletion of referenced evidence in this scope |
| Publish to actor note | CLI write plus content verification; failed/partial publication does not authorize an advance |
| Close | Publish material result and evidence identity to retained actor notes/final spec before deleting summary/extra |

Historical final records MUST preserve what was checked and when, without
promising current readiness after a future clone. Local detailed logs are not a
cross-machine audit archive. Final results MUST remain understandable from the
retained notes/spec, not depend exclusively on the deleted summary/contract.

## 5. Requirement outcomes and owner-controlled gates

Every agreed requirement in the applicable scope MUST have exactly one outcome:

- `held` — potwierdzone: current supporting evidence satisfies all its applicable
  checks and QA records the assessment basis;
- `notHeld` — nie działa: a cited check/observation demonstrates the unmet
  acceptance condition;
- `notProvable` — jeszcze niesprawdzone: missing, stale, incomplete, unavailable
  or insufficient evidence, with a reason and next check.

The labels are proposed technical names; owner-facing reports use Polish words.
A missing environment prerequisite MUST NOT automatically claim the product
behavior is false. QA interprets the basis; structural validation is not semantic
understanding. A held row MUST NOT have failing/missing required evidence.

Local handoff MAY occur with notProvable owner-started checks, provided every
required local proof/review/verification is current and successful. It MUST NOT
claim full acceptance. Closing without a passed owner-started check requires
the current close policy: the owner's dated words, not-run status and next
check. Accepting a known failure requires the owner's dated words plus the
follow-up spec. Outcomes remain notProvable/notHeld; the exception is separate.
No close exception waives CLAUDE.md's mandatory gate before a commit.

## 6. All entry points and partial publication

The same guard MUST be used by direct shell helpers and actor routing:

| Intent | Mandatory condition |
|---|---|
| Start/resume future execution, including fix | Valid approved current part plan; no implicit legacy exemption |
| Return to developer for a red gate | Valid plan; no requirement that failed evidence first become green |
| Declare local ready / enter QA after developer | Current required local proofs, review basis, verification and complete publication; owner checks may remain pending |
| Advance solely because finished/feedback written | Apply the same destination guard; a progress marker never substitutes for evidence |
| Finish QA / enter close | Complete per-requirement report; required current evidence or explicit legal owner exceptions |
| Move card to Developer/QA/Done or raw bump | Check the corresponding intent, including direct calls that omit actor briefs |
| Mark closed after Plan has been cut | Archived approval/plan plus complete final-tree verification and final report; all final-record correspondences and current input checks below must hold |

A blocked/diagnostic update that makes no readiness claim MUST remain possible.
A resumed stale QA handoff MUST be diagnosed without declaring readiness; the
actor may refresh local checks or return to developer. Invalid/missing plan data
requires completing/reapproving the plan, not an endless retry or a paid run.

Close has a bounded prepare → final-tree verification → finalize protocol:

1. **Prepare:** validate current local/QA evidence and legal owner exceptions.
   Preserve the approved canonical plan, approval, check definitions, requirement
   report and publication references under a unique close ID. Keep the working
   spec in Git history as existing close requires; before that commit, the
   mandatory current `just gate` must pass. Bind the archive to the resulting
   working-spec commit and verify its plan/approval digest via `git show`.
   Missing/mismatching archive or Git source MUST deny further advancement.
2. **Prepare the final tree, not Done:** apply the intended ADR acceptance,
   plan-item update where applicable, extra-file deletion and final-spec cut.
   Keep the spec not-closed and retain summary until final verification succeeds.
   Record expected before/after identities for these bounded close edits.
   Old results describe the pre-close tree, not current success for this tree.
3. **Verify final inputs:** authorize executions from the verified archived plan
   only in this identified pending-close operation. Re-run every required local
   check, including the whole mandatory pre-commit gate and applicable local gate
   rows, against the actual final repository inputs. Other closing documents
   remain ordinary fingerprinted inputs: they are NOT exempted. The archived
   contract replaces the removed live Plan as the immutable plan input; the
   immutable content of the actual final record is fingerprinted too. Final
   Result/verification references and bookkeeping use the documented progress
   normalization only. Evaluate the complete final requirement report against
   these new results, then publish material evidence through the CLI.
4. **Finalize:** only when the final-tree results are current, the report is
   complete, and publication is verified may the final record, Done card and
   `bump done done` claim completion. Recheck inputs under the same worktree lock
   immediately before this declaration and the close commit. A source, ADR,
   plan-item or other ordinary input change since the qualifying run invalidates
   completion and requires renewed verification. No final non-progress edits
   may be made after that run without rechecking. The close commit must retain
   the mandatory fresh gate; after a publication error no success is reported.

Owner-run observations retain their original tested target identity and date.
Final-tree local checks MUST NOT forge or automatically repeat them. Reuse is
allowed only if the explicitly declared tested artifact/device/model/input
identity still matches the current acceptance target. If that cannot be shown,
the row is notProvable and requires the existing owner-started next check or
explicit permitted deferral/risk decision; never an automatic waiver or held.

On interruption after edits/deletion, keep the pending close incomplete. Resume
MUST inspect the actual repository and vault state, verify the archive against
the working-spec commit, and reconcile only expected missing close edits. An
unexpected edit is a diagnosis, not a rollback over user data. Prior receipts
remain historical; re-run stale/missing final-tree checks before finalizing.
Do not restore a green marker, reapply completed edits blindly, or assume the
preflight authorizes the changed tree. Missing archive/reference MUST deny
completion. The source archive and retained notes remain available until the
final declaration/commit is verified; no automatic cleanup of pending closure.

Guards run before mutation and recheck relevant inputs at the declaration
boundary. A lock cannot make Git/Obsidian a multi-file transaction. A partial
frontmatter/card/summary write MUST be reported, not followed by a success
message. On retry/resume, inspect and reconcile only missing writes through
CLI; routing MUST revalidate rather than trust an advanced view or old marker.

## 7. Rollout and representative acceptance scenarios

**Bootstrap of this change:** INK-2 builds controls which do not yet exist.
Its owner-approved P1–P7 plan is initially governed by the existing actor loop,
fresh plan critique, TDD and mandatory gate; no executed automatic preflight is
claimed retroactively. P1 registers the Go single-test command in the project
hook before code work and derives the versioned execution record from these
approved outcomes/answers. Technical file/test mappings are the agents' work,
not additional owner filename decisions; a semantic scope change still requires
clarify. At P4 integration, the controller MUST validate INK-2's own current
accepted plan before remaining execution and final readiness. There is no
permanent bootstrap/skip-validation flag or legacy exemption in production.
After deployment, every new/future execution enters through the normal guard.

Planned test commands are `go test ./internal/platform/specguard/... -run
'^TestName$' -count=1` and the equivalent `./cmd/specguard/` command for CLI
cases. `just flow-one <TestName>` selects a proof; `just flow-test` runs both Go
packages plus `bash` and `zsh` flow self-checks. `just gate` MUST include the Go
packages through existing `go test ./...`, their existing lint, and explicit
Bash/Zsh flow checks. Existing writer/progress checks remain, with fixtures
updated to meet real plan/evidence preconditions; no production bypass is added
to preserve invalid legacy test fixtures. Full `just e2e` remains separate.

New specs and the first future execution part of open specs MUST use the new
record. Read-only/history access and preparatory actors MUST remain usable
without rewriting old records. A legacy open spec MUST NOT be silently closed
or advanced to new execution because it lacks a version marker. Its new part
MUST retain references to earlier unfinished obligations; completing that part
MUST NOT imply acceptance of the entire old spec. Migration tests operate on
copies/fixtures, never edit INK-1 history as a test side effect.

1. GIVEN a task without a proof, WHEN developer entry is requested, THEN refuse
   before writes and identify that task.
2. GIVEN a dependency cycle or two concurrent directory/file write scopes that
   intersect, WHEN the plan is checked, THEN fail; sequential overlap is valid.
3. GIVEN a complete minimal fix and owner plan acceptance, WHEN it enters
   developer, THEN permit; without acceptance refuse, without requiring D/ADR.
4. GIVEN a passed check, WHEN source/new file/deletion/plan/check changes,
   THEN refuse reuse; a result/Log-only spec update is not such a code change.
5. GIVEN interrupted execution or a missing output artifact, WHEN ready is
   requested, THEN report unproved, never recover a green result from prose.
6. GIVEN only feedback written, WHEN next_actor proposes QA, THEN the same
   readiness guard used by raw bump/move_card must refuse missing evidence.
7. GIVEN local success and an unrun paid/device row, WHEN local handoff occurs,
   THEN permit only the local claim, preserve notProvable and never start it.
8. GIVEN a missing requirement row, stale held basis, or an agent-authored
   unsupported exception, WHEN QA/close is checked, THEN refuse.
9. GIVEN an owner's valid recorded deferral/risk decision, WHEN close occurs,
   THEN keep the factual outcome and next check/follow-up; do not relabel held.
10. GIVEN a vault write fails after another view changed, WHEN resumed, THEN
    diagnose actual state and revalidate; no success inferred from the partial
    view and no blind replay of completed work.
11. GIVEN close accepts the ADR, updates a linked plan item, deletes the extra
    file and cuts the spec, WHEN finalization is requested, THEN deny the old
    receipts, run required local checks on that final tree using the verified
    archived plan and permit close only with new current evidence. Interrupt
    immediately after deletion and prove safe inspected resume; change source
    after the last qualifying run and prove finalization is denied. Include
    missing/mismatching archive and partial publication failures.
12. GIVEN an old spec with completed work and unfinished owner obligations,
    WHEN a new future part is adopted, THEN preserve historical bytes and those
    obligations; require a new accepted plan and fresh evidence for new claims.
13. GIVEN exit-zero output with TestE2E_AskToDelivery skipped, missing or cut out,
    WHEN G7 is evaluated, THEN keep it notProvable. A complete passing named test
    plus package pass is accepted only with the other receipt conditions.
14. GIVEN controller A paused after acquiring the worktree-wide lock before
    readiness publication, WHEN controller B targets another spec/part in the
    same worktree, THEN B diagnoses contention and changes no protected state.
    Recovery refuses A's live lock. After abandonment, recovery grants no success;
    the next authorized run has a new ID and fresh evidence.

Each scenario MUST have a negative test/fault that could make it fail. Integration
uses temporary Git repositories and the filesystem fake Obsidian CLI, including
Bash and Zsh entry points. Product `just gate` and `just e2e` remain separate real
checks; local fake-owner tests are not real device or paid-model acceptance.

## 8. Owner-requested diagnostic enhancements (2026-12-15)

Recorded at the owner's request without rewriting the accepted P1–P7 digest:

- **Actionable `Fix:` commands on refusal:** whenever `validate-plan`, `ready`,
  `close-check`, or `recover` refuses a transition or reports missing/stale
  evidence, both the JSON diagnostic (`fix_commands`) and stderr human output
  SHOULD include exact copy-pasteable `Fix:` commands (for example
  `specguard run <check-id>` or `specguard validate-plan ...`) so the calling
  agent does not guess what unblocks the gate.
- **Mechanical `catches` and flaky detection from receipt history:** because
  `specguard` already hashes repository inputs (including test files) and stores
  per-run receipts, `report` and receipt diagnostics SHOULD surface:
  1. a **catch** when a check transitions `failed → passed` across consecutive
     runs while its test file digest stayed unchanged (mechanical support for
     TDD's "seen red" rule, without adding JUnit XML parsers);
  2. a **flaky** signal when the same check produces conflicting terminal
     outcomes (`passed` and `failed`) on an identical input fingerprint.
