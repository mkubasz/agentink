package plansandbox

import (
	"context"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// Handler previews plans.
type Handler struct {
	catalog domain.Catalog
	targets domain.TargetDirectory
	now     func() time.Time
}

// New wires the slice; now may be nil for the wall clock.
func New(catalog domain.Catalog, targets domain.TargetDirectory, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{catalog: catalog, targets: targets, now: now}
}

// Handle resolves the template, reads the targets and decides the plan. On
// ErrNoMatchingVariant the returned plan still carries the rejected variants.
func (h *Handler) Handle(ctx context.Context, cmd Command) (domain.ResolvedPlan, error) {
	tpl, class, policy, err := h.catalog.Resolve(ctx, cmd.Request.TemplateRef)
	if err != nil {
		return domain.ResolvedPlan{}, fmt.Errorf("plan: %w", err)
	}

	now := h.now()

	views, err := h.targets.TargetViews(ctx, now)
	if err != nil {
		return domain.ResolvedPlan{}, fmt.Errorf("plan: targets: %w", err)
	}

	return domain.DecidePlan(domain.PlanInput{
		Request: cmd.Request, Class: class, Template: tpl, Policy: policy, Targets: views, Now: now,
	})
}
