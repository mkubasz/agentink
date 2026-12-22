// Package listinbox is the query slice behind `agentink-cli inbox` and the browser
// Inbox view: pending, answered or filtered questions as JSON (ADR 0001).
package listinbox

import (
	"context"
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// QueryFunc lets the hub serve filtered inbox queries from a materialized index
// (such as DuckDB) with automatic fallback to in-memory projections on error.
type QueryFunc func(ctx context.Context, f domain.InboxFilter) ([]api.InboxRow, error)

// Option configures a Handler.
type Option func(*Handler)

// WithQuestions enables status=pending|answered|all and context filtering
// backed by the full Questions projection.
func WithQuestions(qs *domain.Questions) Option {
	return func(h *Handler) { h.questions = qs }
}

// WithPlanLookup resolves plan_id from (project, spec_id) at query time.
func WithPlanLookup(fn domain.PlanLookup) Option {
	return func(h *Handler) { h.planLookup = fn }
}

// WithQuery sets an optional indexed query function; errors fall back to memory.
func WithQuery(fn QueryFunc) Option {
	return func(h *Handler) { h.query = fn }
}

// WithRetryCheck injects an eligibility predicate for manual wake delivery
// retries so internal/inbox never imports internal/agents (ADR 0001).
func WithRetryCheck(fn func(questionID string) bool) Option {
	return func(h *Handler) { h.canRetry = fn }
}

// Handler serves GET /v1/inbox[?project=&status=&spec_id=&plan_id=&area=&tag=].
type Handler struct {
	inbox      *domain.Inbox
	questions  *domain.Questions
	planLookup domain.PlanLookup
	query      QueryFunc
	canRetry   func(questionID string) bool
}

// New wires the slice.
func New(inbox *domain.Inbox, opts ...Option) *Handler {
	h := &Handler{inbox: inbox}
	for _, opt := range opts {
		opt(h)
	}

	return h
}

// ServeHTTP lists the rows matching the optional query parameters.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	filter := parseFilter(r)
	if !validStatus(filter.Status) {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("listinbox: status must be pending, answered or all"))

		return
	}

	if h.query != nil && hasAdvancedFilter(filter) {
		if rows, err := h.query(r.Context(), filter); err == nil {
			httpapi.WriteJSON(w, http.StatusOK, h.applyRetryCheck(rows))

			return
		}
	}

	if h.questions != nil {
		httpapi.WriteJSON(w, http.StatusOK, h.applyRetryCheck(h.questions.Rows(filter, h.planLookup)))

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, h.applyRetryCheck(h.fallbackRows(filter.Project)))
}

func (h *Handler) applyRetryCheck(rows []api.InboxRow) []api.InboxRow {
	if h.canRetry == nil {
		return rows
	}

	for i := range rows {
		if rows[i].Status == domain.StatusConfirmed && rows[i].DeliveryError != "" {
			rows[i].CanRetryDelivery = h.canRetry(rows[i].QuestionID)
		}
	}

	return rows
}

func parseFilter(r *http.Request) domain.InboxFilter {
	q := r.URL.Query()

	return domain.InboxFilter{
		Project:   q.Get("project"),
		Status:    q.Get("status"),
		SpecID:    q.Get("spec_id"),
		MissionID: q.Get("mission_id"),
		RoundID:   q.Get("round_id"),
		PlanID:    q.Get("plan_id"),
		Area:      q.Get("area"),
		Tag:       q.Get("tag"),
	}
}

func validStatus(status string) bool {
	switch status {
	case "", "pending", "answered", "all":
		return true
	default:
		return false
	}
}

func hasAdvancedFilter(f domain.InboxFilter) bool {
	return f.Status != "" || f.SpecID != "" || f.MissionID != "" || f.RoundID != "" || f.PlanID != "" || f.Area != "" || f.Tag != ""
}

func (h *Handler) fallbackRows(project string) []api.InboxRow {
	rows := h.inbox.Rows(project)
	if h.planLookup == nil {
		return rows
	}

	for i := range rows {
		if rows[i].PlanID == "" && rows[i].SpecID != "" {
			rows[i].PlanID = h.planLookup(rows[i].Project, rows[i].SpecID)
		}
	}

	return rows
}
