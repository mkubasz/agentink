// Package api holds the wire types of inkd's local HTTP API, shared by the
// slices that serve them and the CLI client that calls them. It depends on
// nothing but the standard library, so both sides can import it.
package api

import (
	"encoding/json"
	"time"
)

// Project is a registered repository (ADR 0001, projects context).
type Project struct {
	Slug         string    `json:"slug"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	SpecsDir     string    `json:"specs_dir"`
	Orchestrator string    `json:"orchestrator"`
	Type         string    `json:"type,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
	RegisteredAt time.Time `json:"registered_at"`
}

// RegisterProjectRequest is POST /v1/projects.
type RegisterProjectRequest struct {
	Slug         string   `json:"slug"`
	Name         string   `json:"name,omitempty"`
	Path         string   `json:"path"`
	SpecsDir     string   `json:"specs_dir,omitempty"`
	Orchestrator string   `json:"orchestrator,omitempty"`
	Type         string   `json:"type,omitempty"`
	Tags         []string `json:"tags,omitempty"`
}

// AskRequest is POST /v1/questions: a question (contracts/question.schema.json)
// for a project named explicitly or found by the caller's working directory.
type AskRequest struct {
	Project  string          `json:"project,omitempty"`
	Cwd      string          `json:"cwd,omitempty"`
	Question json.RawMessage `json:"question"`
}

// AskResponse is what POST /v1/questions returns.
type AskResponse struct {
	QuestionID string `json:"question_id"`
	Project    string `json:"project"`
	Rev        int    `json:"rev"`
	Status     string `json:"status"`
}

// InboxRow is one line of the owner's inbox.
type InboxRow struct {
	QuestionID       string     `json:"question_id"`
	Project          string     `json:"project"`
	Rev              int        `json:"rev,omitempty"`
	Kind             string     `json:"kind"`
	Title            string     `json:"title"`
	Critical         bool       `json:"critical"`
	Status           string     `json:"status"`
	SpecID           string     `json:"spec_id,omitempty"`
	MissionID        string     `json:"mission_id,omitempty"`
	RoundID          string     `json:"round_id,omitempty"`
	PlanID           string     `json:"plan_id,omitempty"`
	Area             string     `json:"area,omitempty"`
	Tags             []string   `json:"tags,omitempty"`
	AskedAt          time.Time  `json:"asked_at"`
	AnsweredAt       *time.Time `json:"answered_at,omitempty"`
	DeliveryError    string     `json:"delivery_error,omitempty"`
	DeliveryFailedAt *time.Time `json:"delivery_failed_at,omitempty"`
	CanRetryDelivery bool       `json:"can_retry_delivery,omitempty"`
	// Host is the registered machine whose agent asked; empty on the Mac (ADR 0022).
	Host string `json:"host,omitempty"`
}

// Question is GET /v1/questions/{id}: where one question stands and, once
// the owner confirmed it, the answer (contracts/answer.schema.json) and the
// owner's words. Answer is empty while Status is before "confirmed".
type Question struct {
	QuestionID       string          `json:"question_id"`
	Project          string          `json:"project"`
	Rev              int             `json:"rev,omitempty"`
	Kind             string          `json:"kind"`
	Title            string          `json:"title"`
	Critical         bool            `json:"critical"`
	Status           string          `json:"status"`
	SpecID           string          `json:"spec_id,omitempty"`
	MissionID        string          `json:"mission_id,omitempty"`
	RoundID          string          `json:"round_id,omitempty"`
	PlanID           string          `json:"plan_id,omitempty"`
	Area             string          `json:"area,omitempty"`
	Tags             []string        `json:"tags,omitempty"`
	Question         json.RawMessage `json:"question,omitempty"`
	AskedAt          time.Time       `json:"asked_at"`
	Answer           json.RawMessage `json:"answer,omitempty"`
	Words            string          `json:"words,omitempty"`
	ConfirmedAt      *time.Time      `json:"confirmed_at,omitempty"`
	DeliveryError    string          `json:"delivery_error,omitempty"`
	DeliveryFailedAt *time.Time      `json:"delivery_failed_at,omitempty"`
	CanRetryDelivery bool            `json:"can_retry_delivery,omitempty"`
	// Host is the registered machine whose agent asked; empty on the Mac (ADR 0022).
	Host string `json:"host,omitempty"`
	// Refusal is why the hub refused a question asked on a registered machine;
	// only that machine's socket shows it, with the status "refused".
	Refusal string `json:"refusal,omitempty"`
}

// Device is a reader with WebDAV access to some projects (ADR 0001, ink).
type Device struct {
	Name      string     `json:"name"`
	Profile   string     `json:"profile"`
	Projects  []string   `json:"projects"`
	AddedAt   time.Time  `json:"added_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// AddDeviceRequest is POST /v1/devices.
type AddDeviceRequest struct {
	Name     string   `json:"name"`
	Profile  string   `json:"profile,omitempty"`
	Projects []string `json:"projects"`
}

// AddDeviceResponse carries the token exactly once.
type AddDeviceResponse struct {
	Device Device `json:"device"`
	Token  string `json:"token"`
	WebDAV string `json:"webdav,omitempty"`
}

// Status is GET /v1/status.
type Status struct {
	Version            string           `json:"version"`
	DataDir            string           `json:"data_dir"`
	Render             string           `json:"render"` // "on", or why rendering is off
	WebDAV             string           `json:"webdav"` // the address the readers use, or why it is off
	HTTP               string           `json:"http,omitempty"`
	Projects           int              `json:"projects"`
	OpenQuestions      int              `json:"open_questions"`
	AgentLaunchEnabled bool             `json:"agent_launch_enabled"`
	MaxActiveMissions  int              `json:"max_active_missions"`
	AgentProfiles      []ProfileSummary `json:"agent_profiles,omitempty"`
}

// Error is every non-2xx body. MissionID names the mission that is in the way,
// when one is.
type Error struct {
	Error     string `json:"error"`
	MissionID string `json:"mission_id,omitempty"`
}

// AnswerField is one structured field of an answer (contracts/answer.schema.json).
type AnswerField struct {
	Kind       string  `json:"kind"`
	Value      any     `json:"value"`
	Confidence float64 `json:"confidence"`
	Confirmed  bool    `json:"confirmed,omitempty"`
	Crop       string  `json:"crop,omitempty"`
}

// ConfirmAnswerRequest is POST /v1/questions/{id}/answer from the browser panel.
type ConfirmAnswerRequest struct {
	QuestionRev int                    `json:"question_rev"`
	Fields      map[string]AnswerField `json:"fields"`
	Words       string                 `json:"words"`
	Actor       string                 `json:"actor,omitempty"`
}

// WithdrawQuestionRequest is POST /v1/questions/{id}/withdraw: the owner or an
// agent takes back a stale question. Both fields are optional.
type WithdrawQuestionRequest struct {
	Reason string `json:"reason,omitempty"`
	Actor  string `json:"actor,omitempty"`
}

// ConfirmBatchItem is one question's staged answer inside POST /v1/questions/confirm-batch.
type ConfirmBatchItem struct {
	QuestionID  string                 `json:"question_id"`
	QuestionRev int                    `json:"question_rev"`
	Fields      map[string]AnswerField `json:"fields"`
	Words       string                 `json:"words"`
}

// ConfirmBatchRequest is POST /v1/questions/confirm-batch.
type ConfirmBatchRequest struct {
	RoundID string             `json:"round_id,omitempty"`
	Actor   string             `json:"actor,omitempty"`
	Answers []ConfirmBatchItem `json:"answers"`
}

// BatchItemError identifies one failing item in POST /v1/questions/confirm-batch.
type BatchItemError struct {
	QuestionID string `json:"question_id,omitempty"`
	Error      string `json:"error"`
}

// ConfirmBatchResponse is returned on 200 OK from POST /v1/questions/confirm-batch.
type ConfirmBatchResponse struct {
	BatchID   string     `json:"batch_id"`
	RoundID   string     `json:"round_id,omitempty"`
	Confirmed []Question `json:"confirmed"`
}

// ConfirmBatchErrorResponse is returned on 400/404/409/500 from POST /v1/questions/confirm-batch.
type ConfirmBatchErrorResponse struct {
	Error          string           `json:"error"`
	Errors         []BatchItemError `json:"errors,omitempty"`
	CommittedIDs   []string         `json:"committed_ids,omitempty"`
	UncommittedIDs []string         `json:"uncommitted_ids,omitempty"`
}

// EventStreamMessage is one SSE payload pushed on GET /v1/events.
type EventStreamMessage struct {
	ID      string    `json:"id"`
	Type    string    `json:"type"`
	Project string    `json:"project"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
	Reason  string    `json:"reason,omitempty"`
}

// RetryDeliveryResponse is returned on 202 Accepted by POST /v1/questions/{id}/retry-delivery.
type RetryDeliveryResponse struct {
	Queued     bool   `json:"queued"`
	QuestionID string `json:"question_id"`
}

// SpecTask is one checklist item parsed from a spec's ## Plan section.
type SpecTask struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Done  bool   `json:"done"`
}

// SpecSummary is one Kanban card / compact spec list row.
type SpecSummary struct {
	Project       string   `json:"project"`
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Path          string   `json:"path"`
	Step          string   `json:"step"`
	Status        string   `json:"status"`
	Column        string   `json:"column"`
	Level         string   `json:"level,omitempty"`
	Mode          string   `json:"mode,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Area          string   `json:"area,omitempty"`
	PlanID        string   `json:"plan_id,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Updated       string   `json:"updated,omitempty"`
	SpecHash      string   `json:"spec_hash"`
	TasksTotal    int      `json:"tasks_total"`
	TasksDone     int      `json:"tasks_done"`
	OpenQuestions int      `json:"open_questions"`
	Archived      bool     `json:"archived,omitempty"`
}

// SpecAgentContext holds technical metadata collapsed by default in the UI.
type SpecAgentContext struct {
	Path        string            `json:"path"`
	SpecHash    string            `json:"spec_hash"`
	Vault       string            `json:"vault,omitempty"`
	Frontmatter map[string]string `json:"frontmatter,omitempty"`
	RawMarkdown string            `json:"raw_markdown"`
	LogLines    []string          `json:"log_lines,omitempty"`
	ProjectType string            `json:"project_type,omitempty"`
	ProjectTags []string          `json:"project_tags,omitempty"`
}

// SpecDetail is GET /v1/projects/{slug}/specs/{id}, separating human-first
// summary/checklist from collapsed agent context.
type SpecDetail struct {
	SpecSummary
	Tasks        []SpecTask       `json:"tasks,omitempty"`
	Questions    []InboxRow       `json:"questions,omitempty"`
	AgentContext SpecAgentContext `json:"agent_context"`
}

// MoveSpecRequest is POST /v1/projects/{slug}/specs/{id}/move.
type MoveSpecRequest struct {
	SpecHash string `json:"spec_hash"`
	Column   string `json:"column,omitempty"`
	Step     string `json:"step,omitempty"`
	Status   string `json:"status,omitempty"`
	Note     string `json:"note,omitempty"`
	// Origin is "flow" when flow.sh moves the spec through ink (INK-8).
	Origin string `json:"origin,omitempty"`
	// Folder is the checkout whose code and plan a guarded move is judged by.
	Folder string `json:"folder,omitempty"`
}

// SetSpecLevelRequest is POST /v1/projects/{slug}/specs/{id}/level (INK-8):
// the hub writes level: and one log line; flow.sh keeps the floor rules.
type SetSpecLevelRequest struct {
	SpecHash string `json:"spec_hash"`
	Level    string `json:"level"`
	Note     string `json:"note"`
	Origin   string `json:"origin,omitempty"`
}

// The states of a gate row (INK-2).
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
	// ResultID is made by ink, so a result sent twice is kept once.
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
// MissionID say whom the answer wakes, as in a question of `ink ask`.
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

// RegisterSpecRequest is POST /v1/projects/{slug}/specs (INK-8): the hub
// reads a spec file /spec-new wrote; it never writes one.
type RegisterSpecRequest struct {
	Path   string `json:"path"`
	Origin string `json:"origin,omitempty"`
}

// LogSpecRequest is POST /v1/projects/{slug}/specs/{id}/log.
type LogSpecRequest struct {
	SpecHash string `json:"spec_hash"`
	Message  string `json:"message"`
}

// PlanItem is one ordered entry in a base plan's <!-- spec-queue --> list.
type PlanItem struct {
	Ord        int    `json:"ord"`
	SpecID     string `json:"spec_id,omitempty"`
	Title      string `json:"title"`
	Note       string `json:"note,omitempty"`
	Status     string `json:"status"`
	Step       string `json:"step,omitempty"`
	Column     string `json:"column,omitempty"`
	Terminal   bool   `json:"terminal,omitempty"`
	TasksTotal int    `json:"tasks_total,omitempty"`
	TasksDone  int    `json:"tasks_done,omitempty"`
}

// PlanView is one base plan from docs/plans/*.md with its linked spec queue.
type PlanView struct {
	Project    string     `json:"project"`
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Path       string     `json:"path"`
	Health     string     `json:"health,omitempty"`
	PlanHash   string     `json:"plan_hash,omitempty"`
	TotalCount int        `json:"total_count"`
	DoneCount  int        `json:"done_count"`
	Items      []PlanItem `json:"items"`
}

// CreatePlanRequest is POST /v1/projects/{slug}/plans (ADR 0020).
type CreatePlanRequest struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Health  string `json:"health,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// UpdatePlanRequest is PATCH /v1/projects/{slug}/plans/{id} (ADR 0020).
type UpdatePlanRequest struct {
	PlanHash string  `json:"plan_hash"`
	Health   *string `json:"health"`
}

// PlanResponse wraps a single base plan returned by plan write endpoints.
type PlanResponse struct {
	Plan PlanView `json:"plan"`
}

// StageDefinition describes one ordered column/stage in a workflow.
type StageDefinition struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	AllowedStatuses []string `json:"allowed_statuses,omitempty"`
	DefaultStatus   string   `json:"default_status,omitempty"`
	Terminal        bool     `json:"terminal,omitempty"`
	Role            string   `json:"role,omitempty"`
	Actor           string   `json:"actor,omitempty"`
	Description     string   `json:"description,omitempty"`
	DefaultLevel    string   `json:"default_level,omitempty"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	Critic          string   `json:"critic,omitempty"`
	PromptHint      string   `json:"prompt_hint,omitempty"`
}

// TransitionRule declares one allowed stage move and its guards.
type TransitionRule struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Guards []string `json:"guards,omitempty"`
}

// WorkflowLevelRule describes ceremony bounds for a workflow level (light/medium/high).
type WorkflowLevelRule struct {
	Summary          string `json:"summary,omitempty"`
	MaxTasks         int    `json:"max_tasks,omitempty"`
	MaxQuestions     int    `json:"max_questions,omitempty"`
	HardCriticPasses int    `json:"hard_critic_passes,omitempty"`
	RequireADR       bool   `json:"require_adr,omitempty"`
	Postmortem       bool   `json:"postmortem,omitempty"`
}

// WorkflowDefinition is a project's declarative workflow (.agentink/workflow.json
// or the built-in spec-flow default).
type WorkflowDefinition struct {
	ID           string                       `json:"id"`
	Label        string                       `json:"label,omitempty"`
	Description  string                       `json:"description,omitempty"`
	DefaultLevel string                       `json:"default_level,omitempty"`
	ContentFile  string                       `json:"content_file,omitempty"`
	Levels       map[string]WorkflowLevelRule `json:"levels,omitempty"`
	Stages       []StageDefinition            `json:"stages"`
	Transitions  []TransitionRule             `json:"transitions,omitempty"`
	Checks       *WorkflowChecks              `json:"checks,omitempty"`
}

// WorkflowChecks is what the guards about plans and gate rows know of a project.
type WorkflowChecks struct {
	// GateCommand is the project's own verification, the row gate of every spec.
	GateCommand string `json:"gate_command,omitempty"`
	// Ignore are repository paths whose edits leave results current, a folder
	// with a / at its end; the specs folder when there is none.
	Ignore []string `json:"ignore,omitempty"`
	// OwnerPlaces are the places of rows that only the owner starts.
	OwnerPlaces []string `json:"owner_places,omitempty"`
	// Exempt are specs that move freely until their next accepted plan.
	Exempt []string `json:"exempt,omitempty"`
}

// WorkflowStageContent holds rich human/agent text for one workflow stage in spec-flow.yaml.
type WorkflowStageContent struct {
	ID              string   `json:"id"`
	Title           string   `json:"title,omitempty"`
	Description     string   `json:"description,omitempty"`
	Prompt          string   `json:"prompt,omitempty"`
	ClarifyGuidance string   `json:"clarify_guidance,omitempty"`
	CriticGuidance  string   `json:"critic_guidance,omitempty"`
	Deliverables    []string `json:"deliverables,omitempty"`
}

// WorkflowContent holds editable textual content, descriptions, rules, and actor
// prompts persisted in .agentink/spec-flow.yaml (or <data>/workflows/<id>/content.yaml).
type WorkflowContent struct {
	Version     int                    `json:"version,omitempty"`
	ID          string                 `json:"id"`
	Name        string                 `json:"name,omitempty"`
	Description string                 `json:"description,omitempty"`
	Overview    string                 `json:"overview,omitempty"`
	Rules       []string               `json:"rules,omitempty"`
	Practices   []string               `json:"practices,omitempty"`
	Stages      []WorkflowStageContent `json:"stages,omitempty"`
}

// ProjectWorkflow pairs a registered project with its active workflow or load error.
type ProjectWorkflow struct {
	Project          string             `json:"project"`
	Definition       WorkflowDefinition `json:"definition"`
	Source           string             `json:"source,omitempty"`
	ContentYAML      string             `json:"content_yaml,omitempty"`
	Content          *WorkflowContent   `json:"content,omitempty"`
	HasCustomContent bool               `json:"has_custom_content,omitempty"`
	Error            string             `json:"error,omitempty"`
}

// WorkflowsResponse is GET /v1/workflows.
type WorkflowsResponse struct {
	Workflows []ProjectWorkflow `json:"workflows"`
}

// WorkflowPreset is one reusable workflow + content bundle (built-in or saved in <data>/workflows/).
type WorkflowPreset struct {
	ID          string             `json:"id"`
	Label       string             `json:"label"`
	Description string             `json:"description,omitempty"`
	Builtin     bool               `json:"builtin"`
	Definition  WorkflowDefinition `json:"definition"`
	ContentYAML string             `json:"content_yaml,omitempty"`
	Content     *WorkflowContent   `json:"content,omitempty"`
}

// WorkflowPresetsResponse is GET /v1/workflow-presets.
type WorkflowPresetsResponse struct {
	Presets []WorkflowPreset `json:"presets"`
}

// SaveWorkflowRequest is PUT /v1/projects/{slug}/workflow.
type SaveWorkflowRequest struct {
	Definition  WorkflowDefinition `json:"definition"`
	ContentYAML string             `json:"content_yaml,omitempty"`
}

// SaveWorkflowPresetRequest is PUT /v1/workflow-presets/{id}.
type SaveWorkflowPresetRequest struct {
	Definition  WorkflowDefinition `json:"definition"`
	ContentYAML string             `json:"content_yaml,omitempty"`
}

// SyncWorkflowSkillsRequest is POST /v1/projects/{slug}/workflow/sync-skills.
type SyncWorkflowSkillsRequest struct {
	Agents   []string `json:"agents,omitempty"`
	PresetID string   `json:"preset_id,omitempty"`
	Stock    bool     `json:"stock,omitempty"`
	DryRun   bool     `json:"dry_run,omitempty"`
}

// SyncWorkflowSkillsResponse is returned by POST /v1/projects/{slug}/workflow/sync-skills.
type SyncWorkflowSkillsResponse struct {
	Project     string   `json:"project"`
	WorkflowID  string   `json:"workflow_id"`
	Source      string   `json:"source"`
	FilesSynced int      `json:"files_synced"`
	Targets     []string `json:"targets"`
}

// TransformPromptRequest is POST /v1/workflows/transform-prompt.
type TransformPromptRequest struct {
	TargetAgent  string              `json:"target_agent,omitempty"`
	Project      string              `json:"project,omitempty"`
	ExistingSpec string              `json:"existing_spec,omitempty"`
	Workflow     *WorkflowDefinition `json:"workflow,omitempty"`
	ContentYAML  string              `json:"content_yaml,omitempty"`
}

// TransformPromptResponse is returned by POST /v1/workflows/transform-prompt.
type TransformPromptResponse struct {
	TargetAgent string `json:"target_agent"`
	Title       string `json:"title"`
	Prompt      string `json:"prompt"`
}

// GenerateVillageRequest is POST /v1/projects/{slug}/village/generate.
type GenerateVillageRequest struct {
	Style        string `json:"style,omitempty"`
	Theme        string `json:"theme,omitempty"`
	Seed         string `json:"seed,omitempty"`
	SyncWorkflow bool   `json:"sync_workflow,omitempty"`
	Save         *bool  `json:"save,omitempty"`
}

// VillageStyleInfo describes one built-in procedural village layout archetype.
type VillageStyleInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// VillageThemeInfo describes one built-in visual biome/era theme for villages.
type VillageThemeInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// VillageTile describes one procedurally generated or customized terrain tile.
// Only non-default tiles (water, bridge, plaza, garden, elevated terraces, or props)
// need to be serialized; omitted coordinates default to flat grass at elevation 0.
type VillageTile struct {
	GX        int    `json:"gx"`
	GY        int    `json:"gy"`
	Kind      string `json:"kind"`
	Elevation int    `json:"elevation,omitempty"`
	Prop      string `json:"prop,omitempty"`
}

// VillageBuilding is one placed building tile on a project's village grid.
type VillageBuilding struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Label       string   `json:"label"`
	GX          int      `json:"gx"`
	GY          int      `json:"gy"`
	FilterArea  string   `json:"filterArea,omitempty"`
	StageRole   string   `json:"stageRole,omitempty"`
	BoundStages []string `json:"boundStages,omitempty"`
}

// VillageLayout is a project's declarative village map (.agentink/village.json
// or the built-in procedural default layout).
type VillageLayout struct {
	GridSize  int               `json:"gridSize,omitempty"`
	Theme     string            `json:"theme,omitempty"`
	Style     string            `json:"style,omitempty"`
	Seed      string            `json:"seed,omitempty"`
	Buildings []VillageBuilding `json:"buildings"`
	Roads     []string          `json:"roads"`
	Tiles     []VillageTile     `json:"tiles,omitempty"`
}

// ProjectVillage pairs a registered project with its active village layout.
type ProjectVillage struct {
	Project string        `json:"project"`
	Layout  VillageLayout `json:"layout"`
	Source  string        `json:"source"`
	Error   string        `json:"error,omitempty"`
}

// VillagesResponse is GET /v1/villages.
type VillagesResponse struct {
	Villages []ProjectVillage `json:"villages"`
}

// KeyAction is one key the owner may press in an agent's terminal from the
// hub while the agent waits; its profile declares it.
type KeyAction struct {
	// Key is a rex send-key name, such as "1", "escape" or "ctrl+k".
	Key   string `json:"key"`
	Label string `json:"label"`
	// Tone is how the button looks: primary, quiet or danger.
	Tone string `json:"tone,omitempty"`
	// Answers is true when the press answers the wait, so the hub shows the
	// agent working before its next hook; false for one that only opens a view.
	Answers bool `json:"answers,omitempty"`
}

// ProfileSummary describes one operator-allowlisted agent CLI profile exposed to UI/CLI.
type ProfileSummary struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	DefaultModel    string   `json:"default_model,omitempty"`
	DefaultEffort   string   `json:"default_effort,omitempty"`
	DefaultWorkflow string   `json:"default_workflow,omitempty"`
	AllowedModels   []string `json:"allowed_models,omitempty"`
	AllowedEfforts  []string `json:"allowed_efforts,omitempty"`
}

// SkillPreviewItem is one resolved skill or repo-doc read-first pointer.
type SkillPreviewItem struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Label  string `json:"label,omitempty"`
	Reason string `json:"reason,omitempty"`
	RuleID string `json:"rule_id,omitempty"`
}

// MissionPreviewRequest is POST /v1/projects/{slug}/missions/preview or POST /v1/missions/preview.
type MissionPreviewRequest struct {
	Project         string   `json:"project,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	Profile         string   `json:"profile,omitempty"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	SpecID          string   `json:"spec_id,omitempty"`
	Workflow        string   `json:"workflow,omitempty"`
	Stage           string   `json:"stage,omitempty"`
	Prompt          string   `json:"prompt,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	SkipPermissions bool     `json:"skip_permissions,omitempty"`
	// Host is the registered machine the mission runs on; empty is this one.
	Host string `json:"host,omitempty"`
	// Worktree asks how many files it would not have in a directory of its own.
	Worktree bool `json:"worktree,omitempty"`
}

// MissionPreviewResponse is returned by POST /v1/projects/{slug}/missions/preview or POST /v1/missions/preview.
type MissionPreviewResponse struct {
	Preamble       string             `json:"preamble"`
	Items          []SkillPreviewItem `json:"items"`
	Warnings       []string           `json:"warnings,omitempty"`
	CommandPreview string             `json:"command_preview"`
	BriefPreview   string             `json:"brief_preview"`
	Cwd            string             `json:"cwd,omitempty"`
	// HostPreview is set when the request names a machine.
	HostPreview *HostPreview `json:"host_preview,omitempty"`
	// Worktree is set when it does not.
	Worktree *WorktreePreview `json:"worktree,omitempty"`
}

// WorktreePreview says whether the mission could have a directory of its own.
type WorktreePreview struct {
	// Refused is spec for a mission that leads one, and no_repository where nothing is
	// committed; empty when it could have one.
	Refused string `json:"refused,omitempty"`
	// Uncommitted counts the files that it would not have there.
	Uncommitted int `json:"uncommitted,omitempty"`
}

// LaunchMissionRequest is POST /v1/projects/{slug}/missions or POST /v1/missions.
type LaunchMissionRequest struct {
	Project         string   `json:"project,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	Profile         string   `json:"profile,omitempty"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	SpecID          string   `json:"spec_id,omitempty"`
	Workflow        string   `json:"workflow,omitempty"`
	Stage           string   `json:"stage,omitempty"`
	Prompt          string   `json:"prompt"`
	Tags            []string `json:"tags,omitempty"`
	IdempotencyKey  string   `json:"idempotency_key,omitempty"`
	SkipPermissions bool     `json:"skip_permissions,omitempty"`
	// Host is the registered machine the mission runs on; empty is this one.
	Host string `json:"host,omitempty"`
	// ShareFolder starts the mission also where another one works.
	ShareFolder bool `json:"share_folder,omitempty"`
	// Worktree gives the mission a directory and a branch of its own.
	Worktree bool `json:"worktree,omitempty"`
}

// MissionWait is why a mission is still in the queue. Reason is folder, with the
// mission that works there or is before it; folder_unsure, with an ended mission
// whose agent may still work there; or slots.
type MissionWait struct {
	Reason    string `json:"reason"`
	MissionID string `json:"mission_id,omitempty"`
	// CanWorktree says that a directory of its own would let it start.
	CanWorktree bool `json:"can_worktree,omitempty"`
}

// MissionWorktree is a mission's own directory and branch in the project's repository.
type MissionWorktree struct {
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
	// Removed is set once the owner had the hub take the directory away; Commit is
	// where it stood then, when somebody could tell.
	Removed bool   `json:"removed,omitempty"`
	Commit  string `json:"commit,omitempty"`
	// Leftovers says that Dir still has files, which could not be deleted.
	Leftovers bool `json:"leftovers,omitempty"`
}

// WorktreeRefusal is the answer when a mission's own directory stays: Reasons say what
// would be lost. Without any, Ignored are the files that git ignores there, and the
// owner may confirm them.
type WorktreeRefusal struct {
	Error   string           `json:"error"`
	Reasons []WorktreeReason `json:"reasons,omitempty"`
	Ignored []string         `json:"ignored,omitempty"`
}

// WorktreeReason is one thing that keeps a mission's own directory: live and
// end_unconfirmed name the mission, uncommitted, untracked and unmerged count, and git
// has git's own words.
type WorktreeReason struct {
	Reason    string `json:"reason"`
	MissionID string `json:"mission_id,omitempty"`
	Count     int    `json:"count,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// MissionSubagentView describes one active or finished subagent detected inside a mission.
type MissionSubagentView struct {
	ID         string     `json:"id"`
	Role       string     `json:"role,omitempty"`
	AgentType  string     `json:"agent_type,omitempty"`
	Source     string     `json:"source,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// MissionShellView describes one active or finished shell process detected inside a mission.
type MissionShellView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name,omitempty"`
	Command    string     `json:"command,omitempty"`
	Background bool       `json:"background,omitempty"`
	PID        int        `json:"pid,omitempty"`
	Source     string     `json:"source,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// MissionView is one tracked agent mission returned by GET/POST /v1/missions*.
type MissionView struct {
	MissionID      string             `json:"mission_id"`
	Project        string             `json:"project"`
	Cwd            string             `json:"cwd,omitempty"`
	SpecID         string             `json:"spec_id,omitempty"`
	Workflow       string             `json:"workflow,omitempty"`
	Stage          string             `json:"stage,omitempty"`
	Profile        string             `json:"profile"`
	Model          string             `json:"model,omitempty"`
	Effort         string             `json:"effort,omitempty"`
	Prompt         string             `json:"prompt,omitempty"`
	RuntimeKind    string             `json:"runtime_kind"`
	Status         string             `json:"status"`
	IdempotencyKey string             `json:"idempotency_key,omitempty"`
	AgentSessionID string             `json:"agent_session_id,omitempty"`
	Handle         map[string]string  `json:"handle,omitempty"`
	ExitCode       *int               `json:"exit_code,omitempty"`
	Reason         string             `json:"reason,omitempty"`
	SkillItems     []SkillPreviewItem `json:"skill_items,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
	FinishedAt     *time.Time         `json:"finished_at,omitempty"`
	// StartCommit and EndCommit are HEAD of the mission's folder when it was
	// launched and when it ended; StartDirty and EndDirty count the paths that
	// were not committed then. All are empty for a mission older than ADR 0034
	// and outside a repository.
	StartCommit string `json:"start_commit,omitempty"`
	StartDirty  int    `json:"start_dirty,omitempty"`
	EndCommit   string `json:"end_commit,omitempty"`
	EndDirty    int    `json:"end_dirty,omitempty"`
	// EndUnconfirmed is set for an ended mission whose agent may still run: it holds
	// its folder until Rex or the owner says that the agent is gone.
	EndUnconfirmed bool `json:"end_unconfirmed,omitempty"`
	// Worktree is set for a mission with a directory of its own; Cwd lies in it.
	Worktree *MissionWorktree `json:"worktree,omitempty"`
	// StartedAt is when the mission left the queue, or was reopened after a stop in
	// it; a later reopen keeps it.
	StartedAt *time.Time `json:"started_at,omitempty"`
	// WaitsFor is set for a queued mission only, as the queue is now.
	WaitsFor *MissionWait `json:"waits_for,omitempty"`
	// ActivityState is what the agent is doing now (ADR 0016): working,
	// awaiting_permission, awaiting_prompt or ended; empty before any hook.
	ActivityState  string `json:"activity_state,omitempty"`
	ActivityTool   string `json:"activity_tool,omitempty"`
	ActivityDetail string `json:"activity_detail,omitempty"`
	// ActivitySubagentID names the subagent whose tool call waits on a
	// permission; empty when the root agent's does.
	ActivitySubagentID string     `json:"activity_subagent_id,omitempty"`
	ActivityToolCallID string     `json:"activity_tool_call_id,omitempty"`
	ActivitySince      *time.Time `json:"activity_since,omitempty"`
	// WaitKeys are the keys the mission's profile offers for what it waits
	// on now; empty when it waits for nothing or the profile names none.
	WaitKeys []KeyAction `json:"wait_keys,omitempty"`
	// InboxAt is when a waiting mission shows in the Inbox: at once for a
	// permission, 60 s after an idle prompt; nil when it waits for nothing.
	InboxAt *time.Time `json:"inbox_at,omitempty"`
	// Live subagent and shell process telemetry for active missions.
	HasSubagents          bool                  `json:"has_subagents,omitempty"`
	SubagentCount         int                   `json:"subagent_count,omitempty"`
	Subagents             []MissionSubagentView `json:"subagents,omitempty"`
	HasShells             bool                  `json:"has_shells,omitempty"`
	ShellCount            int                   `json:"shell_count,omitempty"`
	Shells                []MissionShellView    `json:"shells,omitempty"`
	FinishedSubagentCount int                   `json:"finished_subagent_count,omitempty"`
	FinishedSubagents     []MissionSubagentView `json:"finished_subagents,omitempty"`
	FinishedShellCount    int                   `json:"finished_shell_count,omitempty"`
	FinishedShells        []MissionShellView    `json:"finished_shells,omitempty"`
	// A mission on a registered machine (ADR 0022): cwd is empty, and remote_dir
	// is a path there, never one to open here.
	Host        string         `json:"host,omitempty"`
	RemoteDir   string         `json:"remote_dir,omitempty"`
	HostNote    string         `json:"host_note,omitempty"`
	HostSkipped []string       `json:"host_skipped,omitempty"`
	Origin      string         `json:"origin,omitempty"`
	LastItemAt  *time.Time     `json:"last_item_at,omitempty"`
	Branch      *MissionBranch `json:"branch,omitempty"`
}

// FocusMissionResponse is POST /v1/missions/{id}/focus.
type FocusMissionResponse struct {
	Focused     bool   `json:"focused"`
	AppSwitched bool   `json:"app_switched"`
	Hint        string `json:"hint,omitempty"`
}

// SendMissionInputRequest is POST /v1/missions/{id}/input or POST /v1/scout/expeditions/{id}/input.
// Supply either Text (bracketed paste + Enter) or Key (single allowlisted terminal key press
// such as "1", "2", "3", "escape" for interactive TUI selectors like Claude Code permissions).
type SendMissionInputRequest struct {
	Text string `json:"text,omitempty"`
	Key  string `json:"key,omitempty"`
}

// SendMissionInputResponse is returned by POST /v1/missions/{id}/input or POST /v1/scout/expeditions/{id}/input.
type SendMissionInputResponse struct {
	MissionID string `json:"mission_id"`
	Sent      bool   `json:"sent"`
}

// RegisterMissionRequest is POST /v1/missions/register (Unix socket only),
// sent by `ink hook` when a coding agent starts or resumes so AgentInk tracks
// both reopened and manually opened agent sessions.
type RegisterMissionRequest struct {
	MissionID      string `json:"mission_id,omitempty"`
	Project        string `json:"project,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	Agent          string `json:"agent"`
	AgentSessionID string `json:"agent_session_id,omitempty"`
	Model          string `json:"model,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	Event          string `json:"event,omitempty"`
	RexSession     string `json:"rex_session,omitempty"`
	RexWindow      string `json:"rex_window,omitempty"`
	RexBlock       string `json:"rex_block,omitempty"`
	RexServer      string `json:"rex_server,omitempty"`
}

// RegisterMissionResponse is returned by POST /v1/missions/register.
type RegisterMissionResponse struct {
	MissionID string      `json:"mission_id"`
	Project   string      `json:"project,omitempty"`
	Reopened  bool        `json:"reopened,omitempty"`
	Created   bool        `json:"created,omitempty"`
	Mission   MissionView `json:"mission"`
}

// ReopenMissionRequest is POST /v1/missions/{id}/reopen.
type ReopenMissionRequest struct {
	Prompt          string `json:"prompt,omitempty"`
	SkipPermissions bool   `json:"skip_permissions,omitempty"`
	// ShareFolder starts it also where another mission works.
	ShareFolder bool `json:"share_folder,omitempty"`
}

// RequeueMissionRequest is POST /v1/missions/{id}/requeue: what a waiting mission
// should not wait for any more.
type RequeueMissionRequest struct {
	ShareFolder bool `json:"share_folder,omitempty"`
	Worktree    bool `json:"worktree,omitempty"`
}

// Mission activity kinds (ADR 0016): what an agent hook reported, normalized.
// hub_stopped and hub_started are written by inkd only.
const (
	ActivitySessionStart      = "session_start"
	ActivityPrompt            = "prompt"
	ActivityToolStart         = "tool_start"
	ActivityToolEnd           = "tool_end"
	ActivityToolFailed        = "tool_failed"
	ActivityNotification      = "notification"
	ActivityPermissionRequest = "permission_request"
	ActivitySubagentStart     = "subagent_start"
	ActivitySubagentStop      = "subagent_stop"
	ActivityTurnEnd           = "turn_end"
	// ActivityAssistantMessage is an agent's message mid-turn (before its
	// tool calls); the turn's last reply stays on turn_end (INK-15).
	ActivityAssistantMessage = "assistant_message"
	// ActivityThinking is the visible reasoning of an agent's message.
	ActivityThinking   = "thinking"
	ActivitySessionEnd = "session_end"
	ActivityHubStopped = "hub_stopped"
	ActivityHubStarted = "hub_started"
)

// ClippedText is a masked text field of an activity record; over the clip
// budget it holds the head and the tail and says how long the original was.
type ClippedText struct {
	Text          string `json:"text"`
	Clipped       bool   `json:"clipped,omitempty"`
	OriginalBytes int    `json:"original_bytes,omitempty"`
}

// MissionActivity is one line of <data>/activity/<id>/activity.jsonl and the
// body of POST /v1/missions/{id}/activity (without seq, which inkd assigns).
type MissionActivity struct {
	Seq            int64        `json:"seq,omitempty"`
	OriginSeq      *OriginSeq   `json:"origin_seq,omitempty"` // of a record from a registered machine
	At             time.Time    `json:"at"`
	MissionID      string       `json:"mission_id"`
	Project        string       `json:"project,omitempty"`
	Agent          string       `json:"agent"`
	AgentSessionID string       `json:"agent_session_id,omitempty"`
	Kind           string       `json:"kind"`
	Tool           string       `json:"tool,omitempty"`
	ToolCallID     string       `json:"tool_call_id,omitempty"`
	SubagentID     string       `json:"subagent_id,omitempty"`
	SubagentType   string       `json:"subagent_type,omitempty"`
	Input          *ClippedText `json:"input,omitempty"`
	Output         *ClippedText `json:"output,omitempty"`
	Text           *ClippedText `json:"text,omitempty"`
	Idle           bool         `json:"idle,omitempty"`
}

// OriginSeq is the number that a machine gave to a record: it stays the same when
// the record comes again.
type OriginSeq struct {
	Epoch string `json:"epoch"`
	N     uint64 `json:"n"`
}

// MissionActivityPage is GET /v1/missions/{id}/activity.
type MissionActivityPage struct {
	Records      []MissionActivity `json:"records"`
	State        string            `json:"state,omitempty"`
	Since        *time.Time        `json:"since,omitempty"`
	NextAfter    int64             `json:"next_after"`
	TotalRecords int               `json:"total_records,omitempty"`
	TotalMatched int               `json:"total_matched,omitempty"`
	Filtered     bool              `json:"filtered,omitempty"`
}

// MissionChangedFile is one path that differs from the mission's base in
// GET /v1/missions/{id}/changes (INK-13). ByAgent marks the mission's own; in
// one with no recorded start those are the paths its Write/Edit records named.
type MissionChangedFile struct {
	Path      string     `json:"path"`
	Status    string     `json:"status"`
	Untracked bool       `json:"untracked,omitempty"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Binary    bool       `json:"binary,omitempty"`
	ByAgent   bool       `json:"by_agent,omitempty"`
	Writes    int        `json:"writes,omitempty"`
	LastSeq   int64      `json:"last_seq,omitempty"`
	LastAt    *time.Time `json:"last_at,omitempty"`
	// Base is the commit that holds the old side: the mission's start, or the
	// parent of the first commit of the file when that was made on a branch without
	// the start. It is empty for a new file and, with no_start, for HEAD. At is the
	// commit that holds the new side, empty when that is the file on disk.
	Base string `json:"base,omitempty"`
	At   string `json:"at,omitempty"`
	// Group is mission, other or before (ADR 0034). Why explains other (unknown,
	// mission:<id> or commit_outside) and Evidence mission (hook, commit, mtime
	// or directory: it lies in the mission's own).
	Group    string   `json:"group,omitempty"`
	Why      string   `json:"why,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
	// Shared marks a file of the mission that somebody else also changed, and
	// ChangedAfterEnd one that is no longer as the mission left it.
	Shared          bool `json:"shared,omitempty"`
	ChangedAfterEnd bool `json:"changed_after_end,omitempty"`
	// Branch holds the mission's commit of the file when HEAD does not.
	Branch string `json:"branch,omitempty"`
	// SHA256 names the content of the new side, so that a reader sees when it is
	// another one. It is empty for a deleted file.
	SHA256 string `json:"sha256,omitempty"`
	// Critical marks a file of a module the owner marked as important in the
	// project's map; Module is that module's name.
	Critical bool   `json:"critical,omitempty"`
	Module   string `json:"module,omitempty"`
	// UsedBy names the projects whose modules depend on this file.
	UsedBy []string `json:"used_by,omitempty"`
}

// MissionChangesResponse is GET /v1/missions/{id}/changes: what changed in the
// mission's folder since StartCommit, committed or not. The files of critical
// modules come first, then those other projects use, the mission's own, the
// rest, and what was there before it. Base and BaseCommit are HEAD now.
// StartCommit is empty when the branch had no commit then. Notes name what the
// list lacks: no_start, base_gone, dir_gone, incomplete.
type MissionChangesResponse struct {
	MissionID   string               `json:"mission_id"`
	Project     string               `json:"project,omitempty"`
	Root        string               `json:"root"`
	Base        string               `json:"base"`
	BaseCommit  string               `json:"base_commit,omitempty"`
	StartCommit string               `json:"start_commit,omitempty"`
	Notes       []string             `json:"notes,omitempty"`
	Files       []MissionChangedFile `json:"files"`
	AgentFiles  int                  `json:"agent_files"`
	Additions   int                  `json:"additions"`
	Deletions   int                  `json:"deletions"`
	Truncated   bool                 `json:"truncated,omitempty"`
}

// ReviewComment is the owner's comment on lines of a file a mission changed.
type ReviewComment struct {
	ID        string `json:"comment_id"`
	Path      string `json:"path"`
	Side      string `json:"side"` // old or new
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	// SHA256 is the file's content when the comment was written, and Quote its
	// first commented lines: they say whether the lines are still the same.
	SHA256    string    `json:"sha256"`
	Quote     string    `json:"quote,omitempty"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MissionReview is one round of the owner's review of a mission's changes
// (ADR 0034). Delivery says whether the agent heard of a review that asks for
// changes: not_sent, sending, sent or failed; it is empty for any other.
type MissionReview struct {
	ID             string          `json:"review_id"`
	MissionID      string          `json:"mission_id"`
	Project        string          `json:"project"`
	Status         string          `json:"status"` // open or finished
	Verdict        string          `json:"verdict,omitempty"`
	Note           string          `json:"note,omitempty"`
	Comments       []ReviewComment `json:"comments"`
	OpenedAt       time.Time       `json:"opened_at"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
	Delivery       string          `json:"delivery,omitempty"`
	DeliveredBy    string          `json:"delivered_by,omitempty"` // input or reopen
	DeliveredAt    *time.Time      `json:"delivered_at,omitempty"`
	DeliveryReason string          `json:"delivery_reason,omitempty"`
	// DeliveryHeldBy is the mission that works in the folder of an ended one, whose
	// agent was therefore not started for the review.
	DeliveryHeldBy string `json:"delivery_held_by,omitempty"`
}

// DeliverReviewRequest is POST /v1/reviews/{rid}/deliver; the body is optional.
type DeliverReviewRequest struct {
	// ShareFolder starts the agent of an ended mission also where another one works.
	ShareFolder bool `json:"share_folder,omitempty"`
}

// MissionReviewsResponse is GET /v1/missions/{id}/reviews. A write names the
// Revision it was made against; Finished is newest first.
type MissionReviewsResponse struct {
	MissionID string          `json:"mission_id"`
	Revision  int             `json:"revision"`
	Open      *MissionReview  `json:"open"`
	Finished  []MissionReview `json:"finished"`
}

// ReviewCommentPlace is where a comment stands in the file as it is now.
// Outdated says that its lines are not there any more, or not only once.
type ReviewCommentPlace struct {
	StartLine int  `json:"start_line"`
	EndLine   int  `json:"end_line"`
	Outdated  bool `json:"outdated,omitempty"`
}

// PutReviewCommentRequest is PUT /v1/missions/{id}/review/comments/{cid}: a new
// comment, or new words for one that is there.
type PutReviewCommentRequest struct {
	Revision  int    `json:"revision"`
	Path      string `json:"path"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	SHA256    string `json:"sha256"`
	Quote     string `json:"quote"`
	Text      string `json:"text"`
}

// FinishReviewRequest is POST /v1/missions/{id}/review/finish. Close, only with
// accept, also stops the mission.
type FinishReviewRequest struct {
	Revision int    `json:"revision"`
	Verdict  string `json:"verdict"` // accept or changes
	Note     string `json:"note,omitempty"`
	Close    bool   `json:"close,omitempty"`
}

// FinishReviewResponse holds the finished review. CloseError is why the mission
// was not stopped though the review was accepted.
type FinishReviewResponse struct {
	Review     MissionReview `json:"review"`
	Closed     bool          `json:"closed,omitempty"`
	CloseError string        `json:"close_error,omitempty"`
}

// AttachmentResponse is returned by POST /v1/attachments when uploading an
// image, screenshot, or document to <data>/attachments/<id>/<name>.
type AttachmentResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	IsImage     bool   `json:"is_image"`
}

// FileContentResponse is returned by GET /v1/files/content for the embedded
// CodeMirror 6 viewer and unified diff review modal.
type FileContentResponse struct {
	Path      string `json:"path"`
	RelPath   string `json:"rel_path,omitempty"`
	Root      string `json:"root,omitempty"`
	Language  string `json:"language,omitempty"`
	Content   string `json:"content"`
	Original  string `json:"original,omitempty"`
	HasDiff   bool   `json:"has_diff,omitempty"`
	Size      int64  `json:"size"`
	LineCount int    `json:"line_count"`
	// SHA256 and OriginalSHA256 name what the new and the old side show; a review
	// comment keeps the one of the side it is on.
	SHA256         string `json:"sha256"`
	OriginalSHA256 string `json:"original_sha256"`
	// Comments says where the comments of the mission's open review stand on this
	// file, by comment id. It is there only when the request names the mission.
	Comments map[string]ReviewCommentPlace `json:"comments,omitempty"`
}

// FileSearchItem is one entry returned by GET /v1/files/search.
type FileSearchItem struct {
	Rel string `json:"rel"`
	Abs string `json:"abs"`
	Dir bool   `json:"dir,omitempty"`
}

// FileSearchResponse is returned by GET /v1/files/search for project path
// picking and @ autocomplete.
type FileSearchResponse struct {
	Root  string           `json:"root"`
	Files []FileSearchItem `json:"files"`
}

// PickFolderResponse is returned by POST /v1/system/pick-folder.
type PickFolderResponse struct {
	Path      string `json:"path,omitempty"`
	Name      string `json:"name,omitempty"`
	Slug      string `json:"slug,omitempty"`
	Type      string `json:"type,omitempty"`
	SpecsDir  string `json:"specs_dir,omitempty"`
	IsGit     bool   `json:"is_git,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// InstallProjectRequest is POST /v1/projects/{slug}/install.
type InstallProjectRequest struct {
	SyncSkills     bool     `json:"sync_skills"`
	CreateSpecsDir bool     `json:"create_specs_dir"`
	Agents         []string `json:"agents,omitempty"`
}

// InstallProjectResponse is returned by POST /v1/projects/{slug}/install.
type InstallProjectResponse struct {
	Project         string   `json:"project"`
	Path            string   `json:"path"`
	SpecsDirCreated bool     `json:"specs_dir_created,omitempty"`
	SkillsChanged   int      `json:"skills_changed"`
	Targets         []string `json:"targets,omitempty"`
}
