package api

import "encoding/json"

// OrderRubricItem is one evaluation criterion for a prompt Order.
type OrderRubricItem struct {
	Name   string `json:"name"`
	Weight int    `json:"weight,omitempty"`
}

// OrderHistoryEntry records one promoted version in an Order's history.
type OrderHistoryEntry struct {
	Ver   string `json:"ver"`
	Score int    `json:"score"`
	Note  string `json:"note"`
	At    string `json:"at"`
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
