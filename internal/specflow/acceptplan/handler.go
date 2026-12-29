// Package acceptplan is the slice behind POST …/specs/{id}/checks/plan and
// …/checks/ready (ADR 0074): it says whether a checkout's plan and code allow a
// move of a spec that flow.sh is about to write, and keeps what a yes rests on.
package acceptplan

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// Publisher is the event bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves a project by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Handler accepts plans and answers whether a spec is ready to move.
type Handler struct {
	bus      Publisher
	projects Projects
	checks   *domain.Checks
	now      func() time.Time

	accepting sync.Mutex // the same thing accepted twice at once is stored once
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, checks *domain.Checks, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, checks: checks, now: now}
}

// Handle accepts the plan in the checkout, or says what it lacks.
func (h *Handler) Handle(ctx context.Context, project, specID string, cmd Command) (api.ReadyResponse, error) {
	at, err := h.open(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.ReadyResponse{}, err
	}

	h.accepting.Lock()
	defer h.accepting.Unlock()

	plan, err := h.checks.AcceptPlan(at)
	if err != nil {
		return api.ReadyResponse{}, err //nolint:wrapcheck // it is the answer
	}

	return h.store(ctx, project, specID, plan)
}

// HandleReady says whether the spec may move as asked, or what is missing for it.
func (h *Handler) HandleReady(ctx context.Context, project, specID string, cmd Ready) (api.ReadyResponse, error) {
	at, err := h.open(ctx, project, specID, cmd.Folder)
	if err != nil {
		return api.ReadyResponse{}, err
	}

	x, err := workflowkit.CrossingOf(at.Workflow, at.Spec.Summary.Step, at.Spec.Summary.Status, cmd.For, cmp.Or(cmd.Status, domain.StatusDoing))
	if err != nil {
		return api.ReadyResponse{}, err //nolint:wrapcheck // it names the move
	}

	h.accepting.Lock()
	defer h.accepting.Unlock()

	rests, err := h.checks.Decide(ctx, at, x)
	if err != nil {
		return api.ReadyResponse{}, err //nolint:wrapcheck // it is the answer
	}

	return h.store(ctx, project, specID, rests)
}

func (h *Handler) open(ctx context.Context, project, specID, folder string) (domain.SpecCheckout, error) {
	proj, err := h.projects.Get(project)
	if err != nil {
		return domain.SpecCheckout{}, domain.ErrNotFound
	}

	return h.checks.Open(ctx, proj, folder, specID) //nolint:wrapcheck // the domain's own errors
}

// ServeHTTP handles POST /v1/projects/{slug}/specs/{id}/checks/plan.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { serve(w, r, h.Handle) }

// ServeReady handles POST /v1/projects/{slug}/specs/{id}/checks/ready.
func (h *Handler) ServeReady(w http.ResponseWriter, r *http.Request) { serve(w, r, h.HandleReady) }

func serve[C any](w http.ResponseWriter, r *http.Request, handle func(context.Context, string, string, C) (api.ReadyResponse, error)) {
	var cmd C
	if err := httpapi.Decode(r, &cmd); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	out, err := handle(r.Context(), r.PathValue("slug"), r.PathValue("id"), cmd)

	var refused *domain.CheckRefusedError

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, out)
	case errors.As(err, &refused):
		httpapi.WriteJSON(w, http.StatusConflict, refused.Refusal)
	case errors.Is(err, domain.ErrNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, domain.ErrInvalidWorkflow):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, domain.ErrNotACheckout), errors.Is(err, workflowkit.ErrMove):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
