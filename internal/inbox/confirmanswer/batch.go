package confirmanswer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const maxBatchSize = 50

var roundIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// BatchError carries the HTTP status and per-question diagnostics for a failed
// batch confirmation (400/404/409/500).
type BatchError struct {
	Status         int
	Message        string
	Errors         []api.BatchItemError
	CommittedIDs   []string
	UncommittedIDs []string
}

func (e *BatchError) Error() string { return e.Message }

// HandleBatch serves POST /v1/questions/confirm-batch.
func (h *Handler) HandleBatch(w http.ResponseWriter, r *http.Request) {
	var req api.ConfirmBatchRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	resp, err := h.ConfirmBatch(r.Context(), req)
	if err != nil {
		var bErr *BatchError
		if errors.As(err, &bErr) {
			httpapi.WriteJSON(w, bErr.Status, api.ConfirmBatchErrorResponse{
				Error:          bErr.Message,
				Errors:         bErr.Errors,
				CommittedIDs:   bErr.CommittedIDs,
				UncommittedIDs: bErr.UncommittedIDs,
			})

			return
		}

		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

type preparedBatchItem struct {
	question api.Question
	item     api.ConfirmBatchItem
	data     []byte
}

// ConfirmBatch atomically pre-validates every answer in req under h.mu in strict
// precedence order (400 structural -> 404 existence -> 400 domain/schema -> 409
// conflict with AnswerRejected on stale rev) before appending any AnswerConfirmed
// or AnswerBatchConfirmed event (ADR 0013).
func (h *Handler) ConfirmBatch(ctx context.Context, req api.ConfirmBatchRequest) (api.ConfirmBatchResponse, error) {
	if err := validateBatchStructure(req); err != nil {
		return api.ConfirmBatchResponse{}, err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	questions, err := h.resolveBatchQuestions(req.Answers)
	if err != nil {
		return api.ConfirmBatchResponse{}, err
	}

	now := h.now().UTC()
	batchID := eventlog.NewID(now)
	actor := normalizeActor(req.Actor)

	prepared, project, err := prepareBatchItems(questions, req.Answers, req.RoundID, batchID, actor, now)
	if err != nil {
		return api.ConfirmBatchResponse{}, err
	}

	if err := h.checkBatchConflicts(ctx, prepared, actor); err != nil {
		return api.ConfirmBatchResponse{}, err
	}

	return h.commitBatch(ctx, project, batchID, req.RoundID, prepared, now)
}

// Step 1: structural checks (400 Bad Request, zero events).
func validateBatchStructure(req api.ConfirmBatchRequest) error {
	if len(req.Answers) == 0 {
		return &BatchError{Status: http.StatusBadRequest, Message: "confirmbatch: answers must not be empty"}
	}

	if len(req.Answers) > maxBatchSize {
		return &BatchError{Status: http.StatusBadRequest, Message: fmt.Sprintf("confirmbatch: at most %d answers per batch", maxBatchSize)}
	}

	if req.RoundID != "" && !roundIDRe.MatchString(req.RoundID) {
		return &BatchError{Status: http.StatusBadRequest, Message: "confirmbatch: invalid round_id format"}
	}

	seen := make(map[string]struct{}, len(req.Answers))

	var itemErrs []api.BatchItemError

	for _, it := range req.Answers {
		if !idRe.MatchString(it.QuestionID) {
			itemErrs = append(itemErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: "question_id must be a 26-character ULID"})

			continue
		}

		if _, dup := seen[it.QuestionID]; dup {
			itemErrs = append(itemErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: "duplicate question_id in batch"})

			continue
		}

		seen[it.QuestionID] = struct{}{}

		if it.QuestionRev < 1 {
			itemErrs = append(itemErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: ErrBadRevision.Error()})
		}
	}

	if len(itemErrs) > 0 {
		return &BatchError{Status: http.StatusBadRequest, Message: "confirmbatch: invalid batch structure", Errors: itemErrs}
	}

	return nil
}

// Step 2: existence checks (404 Not Found, zero events).
func (h *Handler) resolveBatchQuestions(items []api.ConfirmBatchItem) ([]api.Question, error) {
	questions := make([]api.Question, len(items))

	var missing []api.BatchItemError

	for i, it := range items {
		q, ok := h.questions.Get(it.QuestionID)
		if !ok {
			missing = append(missing, api.BatchItemError{QuestionID: it.QuestionID, Error: ErrNotFound.Error()})

			continue
		}

		questions[i] = q
	}

	if len(missing) > 0 {
		return nil, &BatchError{Status: http.StatusNotFound, Message: "confirmbatch: unknown question(s)", Errors: missing}
	}

	return questions, nil
}

// Step 3: domain & schema validation (400 Bad Request, zero events).
func prepareBatchItems(
	questions []api.Question,
	items []api.ConfirmBatchItem,
	reqRoundID, batchID, actor string,
	now time.Time,
) ([]preparedBatchItem, string, error) {
	project := questions[0].Project
	prepared := make([]preparedBatchItem, 0, len(items))

	var domErrs []api.BatchItemError

	for i, it := range items {
		q := questions[i]
		if q.Project != project {
			domErrs = append(domErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: "mixed-project batches are not allowed"})

			continue
		}

		if q.Critical {
			if err := checkCriticalStamp(it.Fields); err != nil {
				domErrs = append(domErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: err.Error()})

				continue
			}
		}

		words := strings.TrimSpace(it.Words)
		if words == "" {
			domErrs = append(domErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: ErrEmptyWords.Error()})

			continue
		}

		effRound := reqRoundID
		if effRound == "" {
			effRound = q.RoundID
		}

		doc := browserAnswer{
			QuestionID:   q.QuestionID,
			QuestionRev:  it.QuestionRev,
			Status:       "confirmed",
			Source:       browserSource{Kind: "browser", Actor: actor},
			Fields:       normalizeFields(it.Fields),
			Words:        words,
			ConfirmedAt:  now.Format("2006-01-02T15:04:05.000Z"),
			RoundID:      effRound,
			BatchID:      batchID,
			DeliveryMode: "batch",
		}

		data, err := json.Marshal(doc)
		if err != nil {
			domErrs = append(domErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: err.Error()})

			continue
		}

		if err := contracts.Validate(contracts.Answer, data); err != nil {
			domErrs = append(domErrs, api.BatchItemError{QuestionID: it.QuestionID, Error: err.Error()})

			continue
		}

		prepared = append(prepared, preparedBatchItem{question: q, item: it, data: data})
	}

	if len(domErrs) > 0 {
		return nil, "", &BatchError{Status: http.StatusBadRequest, Message: "confirmbatch: validation failed", Errors: domErrs}
	}

	return prepared, project, nil
}

// Step 4: conflict checks (409 Conflict; emits AnswerRejected only for stale-rev items, zero AnswerConfirmed).
func (h *Handler) checkBatchConflicts(ctx context.Context, prepared []preparedBatchItem, actor string) error {
	var (
		conflicts []api.BatchItemError
		stale     []preparedBatchItem
	)

	for _, p := range prepared {
		if !domain.IsPendingStatus(p.question.Status) {
			conflicts = append(conflicts, api.BatchItemError{
				QuestionID: p.question.QuestionID,
				Error:      fmt.Sprintf("%s: status is %s", ErrAlreadyAnswered.Error(), p.question.Status),
			})

			continue
		}

		if p.question.Rev > 0 && p.item.QuestionRev != p.question.Rev {
			stale = append(stale, p)
			conflicts = append(conflicts, api.BatchItemError{
				QuestionID: p.question.QuestionID,
				Error:      fmt.Sprintf("%s: got %d, want %d", ErrStaleRevision.Error(), p.item.QuestionRev, p.question.Rev),
			})
		}
	}

	if len(conflicts) == 0 {
		return nil
	}

	for _, p := range stale {
		if err := h.emitRejected(ctx, p.question, p.item.QuestionRev, actor); err != nil {
			return err
		}
	}

	return &BatchError{Status: http.StatusConflict, Message: "confirmbatch: conflict on one or more questions", Errors: conflicts}
}

// Step 5: commit N x AnswerConfirmed (delivery_mode="batch") + 1 x AnswerBatchConfirmed.
func (h *Handler) commitBatch(
	ctx context.Context,
	project, batchID, roundID string,
	prepared []preparedBatchItem,
	now time.Time,
) (api.ConfirmBatchResponse, error) {
	committed := make([]string, 0, len(prepared))
	confirmed := make([]api.Question, 0, len(prepared))

	for i, p := range prepared {
		env := eventlog.Envelope{
			ID:            eventlog.NewID(now),
			Type:          domain.EventConfirmed,
			At:            now,
			Project:       project,
			Subject:       "question/" + p.question.QuestionID,
			Rev:           p.question.Rev,
			CorrelationID: batchID,
			Data:          p.data,
		}

		if err := h.bus.Publish(ctx, env); err != nil {
			uncommitted := make([]string, 0, len(prepared)-i)
			for _, rem := range prepared[i:] {
				uncommitted = append(uncommitted, rem.question.QuestionID)
			}

			return api.ConfirmBatchResponse{}, &BatchError{
				Status:         http.StatusInternalServerError,
				Message:        fmt.Sprintf("confirmbatch: mid-batch write failed: %v", err),
				CommittedIDs:   committed,
				UncommittedIDs: uncommitted,
			}
		}

		committed = append(committed, p.question.QuestionID)
		if updated, ok := h.questions.Get(p.question.QuestionID); ok {
			confirmed = append(confirmed, updated)
		}
	}

	batchPayload := map[string]any{
		"batch_id":     batchID,
		"question_ids": committed,
	}
	if roundID != "" {
		batchPayload["round_id"] = roundID
	}

	batchData, err := json.Marshal(batchPayload)
	if err != nil {
		return api.ConfirmBatchResponse{}, err
	}

	batchEnv := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          domain.EventBatchConfirmed,
		At:            now,
		Project:       project,
		Subject:       "round/" + batchID,
		Rev:           1,
		CorrelationID: batchID,
		Data:          batchData,
	}

	if err := h.bus.Publish(ctx, batchEnv); err != nil {
		return api.ConfirmBatchResponse{}, &BatchError{
			Status:       http.StatusInternalServerError,
			Message:      fmt.Sprintf("confirmbatch: batch summary write failed: %v", err),
			CommittedIDs: committed,
		}
	}

	return api.ConfirmBatchResponse{
		BatchID:   batchID,
		RoundID:   roundID,
		Confirmed: confirmed,
	}, nil
}
