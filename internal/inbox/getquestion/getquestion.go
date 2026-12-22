// Package getquestion is the query slice behind `agentink-cli answer <id>`: where a
// question stands and, once confirmed, its answer (ADR 0001). An agent calls
// it when its orchestrator tells it the answer is in; it never has to poll.
package getquestion

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// ErrUnknown is returned for an id the hub never saw.
var ErrUnknown = errors.New("getquestion: unknown question")

var idRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// Option configures a Handler.
type Option func(*Handler)

// WithPlanLookup resolves plan_id from (project, spec_id) when omitted on the question.
func WithPlanLookup(fn domain.PlanLookup) Option {
	return func(h *Handler) { h.planLookup = fn }
}

// WithRetryCheck injects an eligibility predicate for manual wake delivery
// retries so internal/inbox never imports internal/agents (ADR 0001).
func WithRetryCheck(fn func(questionID string) bool) Option {
	return func(h *Handler) { h.canRetry = fn }
}

// Handler serves GET /v1/questions/{id}.
type Handler struct {
	questions  *domain.Questions
	planLookup domain.PlanLookup
	canRetry   func(questionID string) bool
}

// New wires the slice.
func New(questions *domain.Questions, opts ...Option) *Handler {
	h := &Handler{questions: questions}
	for _, opt := range opts {
		opt(h)
	}

	return h
}

// ServeHTTP answers with the question's view, 404 for an unknown id.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !idRe.MatchString(id) {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("getquestion: a question id is a 26-character ULID"))

		return
	}

	q, ok := h.questions.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, ErrUnknown)

		return
	}

	if q.PlanID == "" && q.SpecID != "" && h.planLookup != nil {
		q.PlanID = h.planLookup(q.Project, q.SpecID)
	}

	if h.canRetry != nil && q.Status == domain.StatusConfirmed && q.DeliveryError != "" {
		q.CanRetryDelivery = h.canRetry(q.QuestionID)
	}

	httpapi.WriteJSON(w, http.StatusOK, q)
}
