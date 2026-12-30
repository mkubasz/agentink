// Package confirmanswer is the slice behind POST /v1/questions/{id}/answer:
// serialize confirmation per question, enforce revision & critical-stamp rules,
// validate against contracts/answer.schema.json, and emit AnswerConfirmed
// (or AnswerRejected on stale revision) (ADR 0001, ADR 0012).
package confirmanswer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Validation and state errors returned by Handle.
var (
	ErrNotFound              = errors.New("confirmanswer: unknown question")
	ErrAlreadyAnswered       = errors.New("confirmanswer: question already answered or withdrawn")
	ErrStaleRevision         = errors.New("confirmanswer: stale question revision")
	ErrCriticalStampRequired = errors.New("confirmanswer: critical question requires boolean stamp field")
	ErrBadRevision           = errors.New("confirmanswer: question_rev must be >= 1")
	ErrEmptyWords            = errors.New("confirmanswer: words must not be empty")
)

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Handler confirms browser answers.
type Handler struct {
	mu        sync.Mutex
	bus       Publisher
	questions *domain.Questions
	now       func() time.Time
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, questions *domain.Questions, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, questions: questions, now: now}
}

type browserSource struct {
	Kind   string `json:"kind"`
	Actor  string `json:"actor,omitempty"`
	Device string `json:"device,omitempty"` // the remote client device, from its token
}

func sourceOf(ctx context.Context, actor string) browserSource {
	device, _ := httpapi.RemoteDeviceOf(ctx)

	return browserSource{Kind: "browser", Actor: actor, Device: device.Name}
}

type browserAnswer struct {
	QuestionID   string                     `json:"question_id"`
	QuestionRev  int                        `json:"question_rev"`
	Status       string                     `json:"status"`
	Reason       string                     `json:"reason,omitempty"`
	Source       browserSource              `json:"source"`
	Fields       map[string]api.AnswerField `json:"fields"`
	Words        string                     `json:"words,omitempty"`
	ConfirmedAt  string                     `json:"confirmed_at,omitempty"`
	RoundID      string                     `json:"round_id,omitempty"`
	BatchID      string                     `json:"batch_id,omitempty"`
	DeliveryMode string                     `json:"delivery_mode,omitempty"`
}

// Handle validates and confirms one question answer, serializing concurrent
// attempts so at most one AnswerConfirmed is appended per question.
func (h *Handler) Handle(ctx context.Context, id string, req api.ConfirmAnswerRequest) (api.Question, error) {
	if req.QuestionRev < 1 {
		return api.Question{}, ErrBadRevision
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	q, ok := h.questions.Get(id)
	if !ok {
		return api.Question{}, ErrNotFound
	}

	if !domain.IsPendingStatus(q.Status) {
		return api.Question{}, fmt.Errorf("%w: status is %s", ErrAlreadyAnswered, q.Status)
	}

	actor := normalizeActor(req.Actor)

	if q.Rev > 0 && req.QuestionRev != q.Rev {
		if err := h.emitRejected(ctx, q, req.QuestionRev, actor); err != nil {
			return api.Question{}, err
		}

		return api.Question{}, fmt.Errorf("%w: got %d, want %d", ErrStaleRevision, req.QuestionRev, q.Rev)
	}

	if q.Critical {
		if err := checkCriticalStamp(req.Fields); err != nil {
			return api.Question{}, err
		}
	}

	words := strings.TrimSpace(req.Words)
	if words == "" {
		return api.Question{}, ErrEmptyWords
	}

	now := h.now().UTC()
	doc := browserAnswer{
		QuestionID:  id,
		QuestionRev: req.QuestionRev,
		Status:      "confirmed",
		Source:      sourceOf(ctx, actor),
		Fields:      normalizeFields(req.Fields),
		Words:       words,
		ConfirmedAt: now.Format("2006-01-02T15:04:05.000Z"),
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return api.Question{}, fmt.Errorf("confirmanswer: marshal: %w", err)
	}

	if err := contracts.Validate(contracts.Answer, data); err != nil {
		return api.Question{}, err
	}

	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          domain.EventConfirmed,
		At:            now,
		Project:       q.Project,
		Subject:       "question/" + id,
		Rev:           q.Rev,
		CorrelationID: id,
		Data:          data,
	}

	if err := h.bus.Publish(ctx, env); err != nil {
		return api.Question{}, err
	}

	updated, _ := h.questions.Get(id)

	return updated, nil
}

func (h *Handler) emitRejected(ctx context.Context, q api.Question, gotRev int, actor string) error {
	now := h.now().UTC()
	doc := browserAnswer{
		QuestionID:  q.QuestionID,
		QuestionRev: gotRev,
		Status:      "rejected",
		Reason:      fmt.Sprintf("stale question_rev %d (current %d)", gotRev, q.Rev),
		Source:      sourceOf(ctx, actor),
		Fields:      map[string]api.AnswerField{},
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("confirmanswer: marshal rejected: %w", err)
	}

	if err := contracts.Validate(contracts.Answer, data); err != nil {
		return err
	}

	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          domain.EventRejected,
		At:            now,
		Project:       q.Project,
		Subject:       "question/" + q.QuestionID,
		Rev:           q.Rev,
		CorrelationID: q.QuestionID,
		Data:          data,
	}

	return h.bus.Publish(ctx, env)
}

func checkCriticalStamp(fields map[string]api.AnswerField) error {
	f, ok := fields["stamp"]
	if !ok || f.Kind != "stamp" {
		return ErrCriticalStampRequired
	}

	if _, isBool := f.Value.(bool); !isBool {
		return ErrCriticalStampRequired
	}

	return nil
}

func normalizeFields(in map[string]api.AnswerField) map[string]api.AnswerField {
	out := make(map[string]api.AnswerField, len(in))

	for k, v := range in {
		if v.Confidence == 0 {
			v.Confidence = 1
		}

		v.Confirmed = true
		out[k] = v
	}

	return out
}

func normalizeActor(actor string) string {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "owner"
	}

	runes := []rune(actor)
	if len(runes) > 64 {
		return string(runes[:64])
	}

	return actor
}
