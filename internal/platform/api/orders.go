package api

import "encoding/json"

// OrderRubricItem is one evaluation criterion for a prompt Order.
type OrderRubricItem struct {
	Name   string `json:"name"`
	Weight int    `json:"weight,omitempty"`
}

// OrderHistoryEntry records one promoted version in an Order's history.
type OrderHistoryEntry struct {
	Ver    string `json:"ver"`
	Score  int    `json:"score"`
	Note   string `json:"note"`
	At     string `json:"at"`
	Prompt string `json:"prompt,omitempty"`
}

// OrderFeedbackEntry records one owner feedback note in an Order's pipeline log.
type OrderFeedbackEntry struct {
	Text string `json:"text"`
	At   string `json:"at"`
}

// OrderPipeline tracks the 4-stage self-improvement pipeline state for an Order
// (ADR 0020).
type OrderPipeline struct {
	Stage             int                  `json:"stage"`
	CandidateVer      string               `json:"candidate_ver,omitempty"`
	CandidateScore    int                  `json:"candidate_score,omitempty"`
	CandidatePassRate string               `json:"candidate_pass_rate,omitempty"`
	Rationale         string               `json:"rationale,omitempty"`
	CandidatePrompt   string               `json:"candidate_prompt,omitempty"`
	LastRunMode       string               `json:"last_run_mode,omitempty"`
	LastRunProvider   string               `json:"last_run_provider,omitempty"`
	LastRunModel      string               `json:"last_run_model,omitempty"`
	LastRunAt         string               `json:"last_run_at,omitempty"`
	FallbackReason    string               `json:"fallback_reason,omitempty"`
	FeedbackLog       []OrderFeedbackEntry `json:"feedback_log"`
}

// OrderGoldenTest is one prompt regression test case attached to an Order.
type OrderGoldenTest struct {
	ID         string `json:"id"`
	Input      string `json:"input"`
	Expected   string `json:"expected"`
	ProdStatus string `json:"prod_status,omitempty"`
	CandStatus string `json:"cand_status,omitempty"`
}

// Order is a versioned prompt template with rubric, improvement pipeline, and
// golden tests persisted in <data>/orders.json (ADR 0020).
type Order struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Role        string              `json:"role,omitempty"`
	Tags        []string            `json:"tags"`
	Version     string              `json:"version"`
	Score       int                 `json:"score"`
	PassRate    string              `json:"pass_rate"`
	Model       string              `json:"model,omitempty"`
	Prompt      string              `json:"prompt"`
	Rubric      []OrderRubricItem   `json:"rubric"`
	History     []OrderHistoryEntry `json:"history"`
	Pipeline    OrderPipeline       `json:"pipeline"`
	GoldenTests []OrderGoldenTest   `json:"golden_tests"`
	CreatedAt   string              `json:"created_at,omitempty"`
	UpdatedAt   string              `json:"updated_at,omitempty"`
}

// OrdersListResponse is returned by GET /v1/orders.
type OrdersListResponse struct {
	Initialized bool    `json:"initialized"`
	Orders      []Order `json:"orders"`
}

// OrderResponse wraps a single Order returned by GET, POST, PUT, and decision
// endpoints.
type OrderResponse struct {
	Order Order `json:"order"`
}

// DeleteOrderResponse is returned by DELETE /v1/orders/{id}.
type DeleteOrderResponse struct {
	Deleted string `json:"deleted"`
}

// CreateOrderRequest is the payload for POST /v1/orders.
type CreateOrderRequest struct {
	ID          string            `json:"id,omitempty"`
	Name        string            `json:"name"`
	Role        string            `json:"role,omitempty"`
	Model       string            `json:"model,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Prompt      string            `json:"prompt"`
	Rubric      []OrderRubricItem `json:"rubric,omitempty"`
	GoldenTests []OrderGoldenTest `json:"golden_tests,omitempty"`
}

// UpdateOrderRequest is the payload for PUT /v1/orders/{id}. Pointer fields
// implement explicit partial-update semantics: nil preserves the stored field,
// while a non-nil empty slice clears that slice.
type UpdateOrderRequest struct {
	Name        *string              `json:"name,omitempty"`
	Role        *string              `json:"role,omitempty"`
	Model       *string              `json:"model,omitempty"`
	Version     *string              `json:"version,omitempty"`
	Score       *int                 `json:"score,omitempty"`
	PassRate    *string              `json:"pass_rate,omitempty"`
	Prompt      *string              `json:"prompt,omitempty"`
	Tags        *[]string            `json:"tags,omitempty"`
	Rubric      *[]OrderRubricItem   `json:"rubric,omitempty"`
	GoldenTests *[]OrderGoldenTest   `json:"golden_tests,omitempty"`
	Pipeline    *OrderPipeline       `json:"pipeline,omitempty"`
	History     *[]OrderHistoryEntry `json:"history,omitempty"`
}

// ImportOrdersRequest is the payload for POST /v1/orders/import. Raw order
// objects may use canonical snake_case or legacy browser camelCase keys.
type ImportOrdersRequest struct {
	Orders       []json.RawMessage `json:"orders"`
	SeedDefaults bool              `json:"seed_defaults,omitempty"`
}

// ImportSkippedEntry explains why one item in POST /v1/orders/import was skipped.
type ImportSkippedEntry struct {
	Index  int    `json:"index"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// ImportOrdersResponse is returned by POST /v1/orders/import.
type ImportOrdersResponse struct {
	Imported    int                  `json:"imported"`
	Skipped     []ImportSkippedEntry `json:"skipped"`
	Seeded      bool                 `json:"seeded"`
	Initialized bool                 `json:"initialized"`
	Orders      []Order              `json:"orders"`
}

// RunOrderRequest is the optional payload for POST /v1/orders/{id}/run.
type RunOrderRequest struct {
	Mode       string `json:"mode,omitempty"`
	ProviderID string `json:"provider_id,omitempty"`
	Model      string `json:"model,omitempty"`
	Feedback   string `json:"feedback,omitempty"`
}

// OrderRunMeta reports execution metadata for an improvement cycle run.
type OrderRunMeta struct {
	Mode           string `json:"mode"`
	ProviderID     string `json:"provider_id,omitempty"`
	Model          string `json:"model,omitempty"`
	FallbackUsed   bool   `json:"fallback_used"`
	FallbackReason string `json:"fallback_reason,omitempty"`
	DurationMs     int64  `json:"duration_ms"`
}

// RunOrderResponse is returned by POST /v1/orders/{id}/run.
type RunOrderResponse struct {
	Order Order        `json:"order"`
	Run   OrderRunMeta `json:"run"`
}

// OrderDecisionRequest is the payload for POST /v1/orders/{id}/decision.
type OrderDecisionRequest struct {
	Action   string `json:"action"`
	Feedback string `json:"feedback,omitempty"`
}

// What an improvement run works on (INK-2, ADR 0075).
const (
	ImproveSpec   = "spec"
	ImprovePrompt = "prompt"
)

// Where an improvement run stands.
const (
	ImproveRunning     = "running"
	ImproveWaiting     = "waiting"
	ImproveClosed      = "closed"
	ImproveFailed      = "failed"
	ImproveStopped     = "stopped"
	ImproveInterrupted = "interrupted"
)

// What a running improvement run is doing.
const (
	ImproveStepBefore  = "before"
	ImproveStepWriting = "writing"
	ImproveStepAfter   = "after"
)

// What the judge says of one case.
const (
	JudgeRespected    = "respected"
	JudgeNotRespected = "not respected"
	JudgeNotApplying  = "does not apply"
	JudgeNoAnswer     = "no answer"
)

// Where one proposal stands.
const (
	ProposalOpen        = "open"
	ProposalAccepted    = "accepted"
	ProposalRejected    = "rejected"
	ProposalCannotApply = "cannot apply"
)

// ImproveModel is a model that may write or judge, and the company its text goes to.
type ImproveModel struct {
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Company   string `json:"company,omitempty"`
	Available bool   `json:"available,omitempty"`
	// Hint says why it is not available.
	Hint string `json:"hint,omitempty"`
}

// ImproveStrategy is a named pair of who writes and who judges.
type ImproveStrategy struct {
	ID     string       `json:"id"`
	Writer ImproveModel `json:"writer"`
	Judge  ImproveModel `json:"judge"`
}

// ImproveSettings is GET /v1/improve/settings: the strategy the owner chose, all
// there are, and the models that may write or judge.
type ImproveSettings struct {
	Strategy   string            `json:"strategy"`
	Strategies []ImproveStrategy `json:"strategies"`
	Models     []ImproveModel    `json:"models"`
}

// SetImproveSettingsRequest is the payload for PUT /v1/improve/settings.
type SetImproveSettingsRequest struct {
	Strategy string `json:"strategy"`
}

// ImproveFolder is a checkout of the project that has the spec of a run.
type ImproveFolder struct {
	Folder string `json:"folder"`
	Branch string `json:"branch,omitempty"` // empty on a bare commit
	Step   string `json:"step,omitempty"`
	Status string `json:"status,omitempty"`
	// Newest is the newest line of the spec's log there.
	Newest string `json:"newest,omitempty"`
	// Building means that the spec has come to where its plan is built.
	Building bool `json:"building,omitempty"`
}

// ImprovePreview is GET /v1/improve/preview: what a run would work on and what it
// would ask, without asking any model. With a Problem it would not start.
type ImprovePreview struct {
	Title  string `json:"title,omitempty"`
	Folder string `json:"folder,omitempty"`
	File   string `json:"file,omitempty"`
	// ExtraFile stands beside the spec and is sent for reading only.
	ExtraFile string `json:"extra_file,omitempty"`
	// Folders are the checkouts that have the spec, the last worked on first.
	Folders []ImproveFolder `json:"folders"`

	Cases     int            `json:"cases"`
	LeftOut   int            `json:"left_out"`
	HeldBack  int            `json:"held_back"`
	Rounds    QuestionRounds `json:"rounds"`
	Golden    int            `json:"golden"`
	GoldenOut int            `json:"golden_left_out"`
	// Calls is how often a model is asked, MaxCalls when no answer can be read at first.
	Calls    int    `json:"calls"`
	MaxCalls int    `json:"max_calls"`
	Problem  string `json:"problem,omitempty"`
}

// StartImproveRequest is the payload for POST /v1/improve/runs. Writer and Judge
// are those of the strategy when they are left out.
type StartImproveRequest struct {
	Kind    string        `json:"kind"`
	Project string        `json:"project"`
	SpecID  string        `json:"spec_id,omitempty"`
	OrderID string        `json:"order_id,omitempty"`
	Folder  string        `json:"folder,omitempty"`
	Writer  *ImproveModel `json:"writer,omitempty"`
	Judge   *ImproveModel `json:"judge,omitempty"`
}

// ImproveAnswer is what the judge said of one case, with a line of why.
type ImproveAnswer struct {
	Answer string `json:"answer"`
	Why    string `json:"why,omitempty"`
}

// ImproveCase is one of the owner's decisions a run was held against.
type ImproveCase struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	SpecID string `json:"spec_id,omitempty"`
	Title  string `json:"title"`
	Chosen string `json:"chosen,omitempty"`
	Words  string `json:"words,omitempty"`

	Before *ImproveAnswer `json:"before,omitempty"`
	After  *ImproveAnswer `json:"after,omitempty"`
}

// ImproveScore counts the judge's answers. Of are the cases that apply, those
// without an answer among them.
type ImproveScore struct {
	Respected    int `json:"respected"`
	NotRespected int `json:"not_respected"`
	NotApplying  int `json:"not_applying"`
	NoAnswer     int `json:"no_answer"`
	Of           int `json:"of"`
}

// What the judge says of the output of a golden test.
const (
	GoldenPassed = "passed"
	GoldenFailed = "failed"
)

// ImproveOutput is what the writer's model put out for a golden test, and what the
// judge said of it: passed, failed or no answer.
type ImproveOutput struct {
	Output string `json:"output"`
	Answer string `json:"answer"`
	Why    string `json:"why,omitempty"`
}

// ImproveGolden is one golden test of a prompt, run with the prompt as it was and
// with every kept change. NotRun is one that this run left out.
type ImproveGolden struct {
	ID       string `json:"id"`
	Input    string `json:"input"`
	Expected string `json:"expected"`
	NotRun   bool   `json:"not_run,omitempty"`

	Before *ImproveOutput `json:"before,omitempty"`
	After  *ImproveOutput `json:"after,omitempty"`
}

// ImproveHeldBackCheck counts how often the judge, with its prompt as it was and as
// changed, names the option that the owner chose in the decisions kept from it.
// Rule is how often "always the recommended" does.
type ImproveHeldBackCheck struct {
	Of      int  `json:"of"`
	Rule    int  `json:"rule"`
	Before  *int `json:"before,omitempty"`
	After   *int `json:"after,omitempty"`
	LeftOut int  `json:"left_out,omitempty"`
}

// ImproveCheck is one case of a proposal's small test: the text as it was, and
// the text with only this change.
type ImproveCheck struct {
	Case   string        `json:"case"`
	Before ImproveAnswer `json:"before"`
	After  ImproveAnswer `json:"after"`
}

// ImproveProposal is one change the writer proposes. A dropped one has only the
// reason why it was dropped.
type ImproveProposal struct {
	N       int      `json:"n"`
	OldText string   `json:"old_text"`
	NewText string   `json:"new_text"`
	Why     string   `json:"why"`
	Cases   []string `json:"cases"`

	State  string         `json:"state,omitempty"`
	Reason string         `json:"reason,omitempty"`
	Checks []ImproveCheck `json:"checks,omitempty"`

	Dropped string `json:"dropped,omitempty"`
}

// ActorRounds is how often one actor came back to the owner with more questions.
type ActorRounds struct {
	Actor string `json:"actor"`
	Extra int    `json:"extra"`
}

// QuestionRounds counts the rounds of questions after the first, per actor.
type QuestionRounds struct {
	Extra []ActorRounds `json:"extra"`
	Specs int           `json:"specs"`
}

// ImproveRun is one improvement run (ADR 0075). Text, Cases and Golden are only in
// the answer about a single run.
type ImproveRun struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Project string `json:"project"`
	SpecID  string `json:"spec_id,omitempty"`
	OrderID string `json:"order_id,omitempty"`
	Title   string `json:"title"`
	Folder  string `json:"folder,omitempty"`
	File    string `json:"file,omitempty"`
	// ExtraFile stands beside the spec and was sent for reading only.
	ExtraFile string `json:"extra_file,omitempty"`

	Strategy string       `json:"strategy"`
	Writer   ImproveModel `json:"writer"`
	Judge    ImproveModel `json:"judge"`

	State string `json:"state"`
	Step  string `json:"step,omitempty"`
	Error string `json:"error,omitempty"`
	Calls int    `json:"calls"`

	// Text is what the run read, Hash what an accepted change expects on disk.
	Text string `json:"text,omitempty"`
	Hash string `json:"hash"`
	// Version is the prompt's version that the accepted changes made.
	Version string `json:"version,omitempty"`

	Cases    []ImproveCase  `json:"cases,omitempty"`
	LeftOut  int            `json:"left_out"`
	HeldBack int            `json:"held_back"`
	Rounds   QuestionRounds `json:"rounds"`

	// Golden are the golden tests of a prompt. HeldBackCheck is there when the run
	// is on the judge's own prompt.
	Golden        []ImproveGolden       `json:"golden,omitempty"`
	HeldBackCheck *ImproveHeldBackCheck `json:"held_back_check,omitempty"`

	Before    *ImproveScore     `json:"before,omitempty"`
	After     *ImproveScore     `json:"after,omitempty"`
	Proposals []ImproveProposal `json:"proposals"`
	Dropped   []ImproveProposal `json:"dropped"`

	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// RejectProposalRequest is the payload for POST
// /v1/improve/runs/{id}/proposals/{n}/reject.
type RejectProposalRequest struct {
	Reason string `json:"reason,omitempty"`
}

// ImproveRunResponse wraps one improvement run.
type ImproveRunResponse struct {
	Run ImproveRun `json:"run"`
}

// ImproveRunsResponse lists the improvement runs, the newest first.
type ImproveRunsResponse struct {
	Runs []ImproveRun `json:"runs"`
}
