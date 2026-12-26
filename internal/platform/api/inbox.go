package api

import (
	"encoding/json"
	"time"
)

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

// RetryDeliveryResponse is returned on 202 Accepted by POST /v1/questions/{id}/retry-delivery.
type RetryDeliveryResponse struct {
	Queued     bool   `json:"queued"`
	QuestionID string `json:"question_id"`
}
