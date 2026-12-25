package renewsandbox

import (
	"context"
	"time"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// Handler handles renew.
type Handler struct {
	store domain.Store
	newID func(prefix string) string
	now   func() time.Time
}

// New wires the slice; now may be nil for the wall clock.
func New(store domain.Store, newID func(prefix string) string, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{store: store, newID: newID, now: now}
}

// Handle replays a repeated key, checks If-Match, decides and commits.
func (h *Handler) Handle(ctx context.Context, cmd Command) (domain.CommitResult, error) {
	idem := domain.IdempotencyRecord{Scope: Scope(cmd.SandboxID), Key: cmd.IdempotencyKey, Fingerprint: domain.FingerprintOf(cmd.TTL)}

	if res, ok, err := domain.Replay(ctx, h.store, idem); ok || err != nil {
		return res, err
	}

	s, prev, err := domain.LoadForChange(ctx, h.store, cmd.SandboxID, cmd.IfMatch)
	if err != nil {
		return domain.CommitResult{}, err
	}

	opID := h.newID("op")

	d, err := domain.DecideAction(s, domain.ActionCommand{
		Action: domain.ActionRenew, OperationID: opID, CorrelationID: cmd.CorrelationID, Previous: prev, Now: h.now(), TTL: cmd.TTL,
	})
	if err != nil {
		return domain.CommitResult{}, err
	}

	return domain.CommitChange(ctx, h.store, s, prev, d, opID, idem)
}
