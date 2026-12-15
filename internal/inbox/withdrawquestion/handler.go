// Package withdrawquestion is the slice behind POST /v1/questions/{id}/withdraw:
// the owner (or an agent) takes back a question that is stale or no longer
// relevant. The log is append-only, so "delete" is a QuestionWithdrawn event;
// the projections drop the question from every inbox view (ADR 0001).
package withdrawquestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// State errors returned by Handle.
var (
	ErrNotFound   = errors.New("withdrawquestion: unknown question")
	ErrNotPending = errors.New("withdrawquestion: only a question still awaiting an answer can be withdrawn")
)

const (
	maxReasonRunes = 500
	maxActorRunes  = 64
)

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Withdrawn is the payload of QuestionWithdrawn.
type Withdrawn struct {
	Reason      string `json:"reason,omitempty"`
	Actor       string `json:"actor"`
	WithdrawnAt string `json:"withdrawn_at"`
}

// Handler withdraws questions.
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

// Handle emits QuestionWithdrawn for one pending question. Check and publish
// are serialized so a question is withdrawn at most once.
func (h *Handler) Handle(ctx context.Context, id string, req api.WithdrawQuestionRequest) (api.Question, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	q, ok := h.questions.Get(id)
	if !ok {
		return api.Question{}, ErrNotFound
	}

	if !domain.IsPendingStatus(q.Status) {
		return api.Question{}, fmt.Errorf("%w: status is %s", ErrNotPending, q.Status)
	}

	now := h.now().UTC()

	actor := clip(strings.TrimSpace(req.Actor), maxActorRunes)
	if actor == "" {
		actor = "owner"
	}

	data, err := json.Marshal(Withdrawn{
		Reason:      clip(strings.TrimSpace(req.Reason), maxReasonRunes),
		Actor:       actor,
		WithdrawnAt: now.Format("2006-01-02T15:04:05.000Z"),
	})
	if err != nil {
		return api.Question{}, fmt.Errorf("withdrawquestion: marshal: %w", err)
	}

	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          domain.EventWithdrawn,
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

func clip(s string, n int) string {
	runes := []rune(s)
	if len(runes) > n {
		return string(runes[:n])
	}

	return s
}
