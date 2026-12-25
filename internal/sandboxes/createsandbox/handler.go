package createsandbox

import (
	"context"
	"fmt"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// Deps are what the slice needs.
type Deps struct {
	Catalog   domain.Catalog
	Targets   domain.TargetDirectory
	Store     domain.Store
	NewID     func(prefix string) string // "sb" and "op" ids
	Now       func() time.Time
	MaxActive int // active sandboxes per hub; 0 = no limit
}

// Handler creates sandboxes.
type Handler struct{ d Deps }

// New wires the slice; Now may be nil for the wall clock.
func New(d Deps) *Handler {
	if d.Now == nil {
		d.Now = time.Now
	}

	return &Handler{d: d}
}

// Handle replays a repeated key, plans, checks the preview's fingerprint,
// decides and commits. It answers with the sandbox and its create operation.
func (h *Handler) Handle(ctx context.Context, cmd Command) (domain.CommitResult, error) {
	idem := domain.IdempotencyRecord{Scope: Scope, Key: cmd.IdempotencyKey, Fingerprint: domain.FingerprintOf(cmd.Request)}

	if idem.Key != "" {
		prev, fp, found, err := h.d.Store.FindIdempotent(ctx, idem.Scope, idem.Key)
		if err != nil {
			return domain.CommitResult{}, fmt.Errorf("create: %w", err)
		}

		if found && fp != idem.Fingerprint {
			return domain.CommitResult{}, domain.ErrIdempotencyMismatch
		}

		if found {
			prev.Replayed = true

			return prev, nil
		}
	}

	plan, err := h.plan(ctx, cmd.Request)
	if err != nil {
		return domain.CommitResult{}, err
	}

	if cmd.PlanFingerprint != "" && cmd.PlanFingerprint != plan.Fingerprint {
		return domain.CommitResult{}, domain.ErrPlanChanged
	}

	sandboxID, opID := h.d.NewID("sb"), h.d.NewID("op")

	d, err := domain.DecideCreate(domain.CreateCommand{
		SandboxID: sandboxID, OperationID: opID, CorrelationID: cmd.CorrelationID,
		Owner: cmd.Request.Owner, Labels: cmd.Request.Labels, Plan: plan, Now: h.d.Now(),
	})
	if err != nil {
		return domain.CommitResult{}, err
	}

	s, events := domain.Evolve(domain.Sandbox{}, d.Events)

	res, err := h.d.Store.CommitIntent(ctx, domain.Intent{
		Sandbox: s, OperationID: opID, Operations: d.Operations, Events: events,
		Idempotency: idem, MaxActive: h.d.MaxActive,
	})
	if err != nil {
		return domain.CommitResult{}, fmt.Errorf("create: %w", err)
	}

	return res, nil
}

// plan re-checks the request against the catalog and the targets as they are now.
func (h *Handler) plan(ctx context.Context, req domain.PlanRequest) (domain.ResolvedPlan, error) {
	tpl, class, policy, err := h.d.Catalog.Resolve(ctx, req.TemplateRef)
	if err != nil {
		return domain.ResolvedPlan{}, fmt.Errorf("create: %w", err)
	}

	now := h.d.Now()

	views, err := h.d.Targets.TargetViews(ctx, now)
	if err != nil {
		return domain.ResolvedPlan{}, fmt.Errorf("create: targets: %w", err)
	}

	return domain.DecidePlan(domain.PlanInput{Request: req, Class: class, Template: tpl, Policy: policy, Targets: views, Now: now})
}
