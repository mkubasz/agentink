package api

import (
	"encoding/json"
	"time"
)

// The states of a gate row (INK-2, ADR 0074).
const (
	CheckNotRun    = "not run"
	CheckConfirmed = "confirmed"
	CheckFailed    = "failed"
	CheckStale     = "stale"
	CheckWaived    = "waived"
)

// What a result rests on: the row's command, what somebody looked at, or the
// owner's word.
const (
	BasisRan   = "ran"
	BasisSeen  = "seen"
	BasisOwner = "owner"
)

// Where the owner's leave to go on without a result stands.
const (
	WaiverWaiting = "waiting"
	WaiverGiven   = "waived"
	WaiverRefused = "refused"
)

// CheckWaiver is the hub's question to the owner about one row.
type CheckWaiver struct {
	Row        string     `json:"row,omitempty"`
	QuestionID string     `json:"question_id"`
	State      string     `json:"state"`
	Why        string     `json:"why,omitempty"`
	AskedAt    *time.Time `json:"asked_at,omitempty"`
	AnsweredAt *time.Time `json:"answered_at,omitempty"`
}

// CheckEvidence is a file that shows what was seen; the hub keeps no copy.
type CheckEvidence struct {
	Path   string `json:"path"` // from the checkout's root
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// CheckRow is one row of a spec's gate table with what is known about it.
type CheckRow struct {
	ID        string `json:"id"`
	Behaviour string `json:"behaviour"`
	Where     string `json:"where"`
	Place     string `json:"place"`
	Command   string `json:"command"`
	// Run is the command in the cell; empty for a row that a person checks.
	Run      string `json:"run,omitempty"`
	Runnable bool   `json:"runnable"`
	// Identity is this wording of the row; a result belongs to it.
	Identity string `json:"identity"`
	State    string `json:"state"`
	// Reason says why a run just made showed nothing; the hub does not keep it.
	Reason string `json:"reason,omitempty"`
	// Edited says that the row reads otherwise than in the accepted plan.
	Edited bool `json:"edited,omitempty"`
	// Caught says that the row failed once and was confirmed later, Unsteady that
	// it showed both on the same code. Neither changes the state.
	Caught   bool `json:"caught,omitempty"`
	Unsteady bool `json:"unsteady,omitempty"`
	// Last is the state of a stale row's newest result, or what a waived row
	// showed when the owner was asked.
	Last     string     `json:"last,omitempty"`
	Basis    string     `json:"basis,omitempty"`
	ResultID string     `json:"result_id,omitempty"`
	Folder   string     `json:"folder,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	ExitCode int        `json:"exit_code,omitempty"`
	// Tail is the end of the command's output, or the words of who looked.
	Tail     string          `json:"tail,omitempty"`
	Evidence []CheckEvidence `json:"evidence,omitempty"`
	// Waiver is set while the owner's answer waits, holds or has just refused.
	Waiver *CheckWaiver `json:"waiver,omitempty"`
	// ChangedFiles are up to 20 files that differ from the code of a stale
	// row's result or of a waiver, ChangedMore how many there are beyond them.
	ChangedFiles []string `json:"changed_files,omitempty"`
	ChangedMore  int      `json:"changed_more,omitempty"`
	// ChangedUnknown says that the files can no longer be named.
	ChangedUnknown bool `json:"changed_unknown,omitempty"`
}

// SpecChecks is GET /v1/projects/{slug}/specs/{id}/checks: the spec's rows as the
// checkout in Folder has them, judged by the code there.
type SpecChecks struct {
	Project     string     `json:"project"`
	SpecID      string     `json:"spec_id"`
	Folder      string     `json:"folder"`
	Fingerprint string     `json:"fingerprint"`
	Ignore      []string   `json:"ignore"`
	Nested      []string   `json:"nested,omitempty"`
	Rows        []CheckRow `json:"rows"`
	// Settings is the checks block that holds in Folder.
	Settings WorkflowChecks `json:"settings"`
	// AcceptedAt is when the plan was accepted; nil when no accepted plan holds.
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
	// Dropped are the rows of the plan before that the accepted one no longer has.
	Dropped []string `json:"dropped,omitempty"`
	// PlanWaiver is the owner's leave to build without an accepted plan.
	PlanWaiver *CheckWaiver `json:"plan_waiver,omitempty"`
	// Closed says that the rows stand as they did when the spec was closed.
	Closed bool `json:"closed,omitempty"`
}

// The scope of a review round, how much a finding weighs, and what became of it.
const (
	ReviewFull  = "full"
	ReviewDelta = "delta"

	SeverityBlocks = "blocks"
	SeverityShould = "should"
	SeverityNote   = "note"

	FindingFixed        = "fixed"
	FindingAcceptedRisk = "accepted_risk"
	FindingFollowUp     = "follow_up"
	FindingNotReal      = "not_real"
	FindingSpecConflict = "spec_conflict"
	FindingOpen         = "open"
)

// ReviewFinding is one thing a reviewer said about the code.
type ReviewFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Where    string `json:"where,omitempty"`
	Outcome  string `json:"outcome"`
}

// ReviewRoundRequest is POST /v1/projects/{slug}/specs/{id}/review-rounds. The
// same round sent again replaces the earlier one.
type ReviewRoundRequest struct {
	Folder   string          `json:"folder"`
	Round    int             `json:"round"`
	Scope    string          `json:"scope"`
	Model    string          `json:"model"`
	Findings []ReviewFinding `json:"findings"`
}

// ReviewRound is a round as the report counts it.
type ReviewRound struct {
	Round  int       `json:"round"`
	Scope  string    `json:"scope"`
	Model  string    `json:"model"`
	At     time.Time `json:"at"`
	Blocks int       `json:"blocks"`
	Should int       `json:"should"`
	Notes  int       `json:"notes"`
}

// ReviewReport is GET /v1/projects/{slug}/specs/{id}/review-report. With no
// Rounds nothing was handed over, which is not a review that found nothing.
type ReviewReport struct {
	Project string        `json:"project"`
	SpecID  string        `json:"spec_id"`
	Rounds  []ReviewRound `json:"rounds"`
	Blocks  int           `json:"blocks"`
	Should  int           `json:"should"`
	Notes   int           `json:"notes"`
	// Right were fixed, taken as a risk or put off; Wrong were not real or against a decision.
	Right int `json:"right"`
	Wrong int `json:"wrong"`
	Open  int `json:"open"`
	// CleanAt is when a round first left nothing open that blocks or should be
	// fixed; nil when none did. Missed are the rows that failed after it.
	CleanAt *time.Time `json:"clean_at,omitempty"`
	Missed  []string   `json:"missed,omitempty"`
}

// AcceptPlanRequest is POST /v1/projects/{slug}/specs/{id}/checks/plan.
type AcceptPlanRequest struct {
	Folder string `json:"folder"`
}

// ReadyRequest is POST /v1/projects/{slug}/specs/{id}/checks/ready: may the spec,
// as the checkout in Folder has it, move there? A yes stores what it rests on.
type ReadyRequest struct {
	Folder string `json:"folder"`
	For    string `json:"for"`
	Status string `json:"status,omitempty"`
}

// ReadyResponse is a yes; Stored names the event that keeps what it rests on.
type ReadyResponse struct {
	SpecID string `json:"spec_id"`
	Stored string `json:"stored,omitempty"`
}

// CheckRefusal is the 409 of a move that lacks something. Error is one line, so
// a client that reads no more still says why.
type CheckRefusal struct {
	Error   string         `json:"error"`
	Guard   string         `json:"guard"`
	Missing []CheckMissing `json:"missing"`
	Fix     []string       `json:"fix"`
}

// CheckMissing is one thing that a refused move lacks: a row that is not
// confirmed, or in the row plan something about the plan itself.
type CheckMissing struct {
	Row            string     `json:"row"`
	State          string     `json:"state,omitempty"`
	Last           string     `json:"last,omitempty"`
	At             *time.Time `json:"at,omitempty"`
	Why            string     `json:"why,omitempty"`
	ChangedFiles   []string   `json:"changed_files,omitempty"`
	ChangedMore    int        `json:"changed_more,omitempty"`
	ChangedUnknown bool       `json:"changed_unknown,omitempty"`
	// QuestionID is the question about it that the owner has not answered yet.
	QuestionID string `json:"question_id,omitempty"`
}

// RecordCheckRequest is POST /v1/projects/{slug}/specs/{id}/checks/{row}/results:
// what the row's command showed, or with the basis seen what somebody saw.
type RecordCheckRequest struct {
	// ResultID is made by agentink-cli, so a result sent twice is kept once.
	ResultID    string `json:"result_id"`
	Folder      string `json:"folder"`
	Identity    string `json:"identity"`
	Basis       string `json:"basis"`
	Outcome     string `json:"outcome"`
	ExitCode    int    `json:"exit_code"`
	Fingerprint string `json:"fingerprint"`
	// Tail is the end of the output, or one line about what was seen.
	Tail string `json:"tail,omitempty"`
	// Evidence are the absolute paths of the files that show what was seen.
	Evidence []string `json:"evidence,omitempty"`
}

// WaiveCheckRequest is POST /v1/projects/{slug}/specs/{id}/checks/{row}/waiver:
// the hub asks the owner whether the spec may go on without this row. Agent and
// MissionID say whom the answer wakes, as in a question of `agentink-cli ask`.
type WaiveCheckRequest struct {
	Folder    string          `json:"folder"`
	Why       string          `json:"why"`
	Agent     json.RawMessage `json:"agent,omitempty"`
	MissionID string          `json:"mission_id,omitempty"`
}

// PassCheckRequest is POST /v1/projects/{slug}/specs/{id}/checks/{row}/pass, from
// the panel only: the owner's own result for the row and the code it showed.
type PassCheckRequest struct {
	Folder      string `json:"folder"`
	Fingerprint string `json:"fingerprint"`
	Identity    string `json:"identity"`
	Outcome     string `json:"outcome"`
	Reason      string `json:"reason"`
}
