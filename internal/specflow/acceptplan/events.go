package acceptplan

import (
	"context"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// store publishes what was accepted, when it is new.
func (h *Handler) store(ctx context.Context, project, specID string, a domain.Acceptance) (api.ReadyResponse, error) {
	out := api.ReadyResponse{SpecID: specID, Stored: a.Stored()}
	if out.Stored == "" {
		return out, nil
	}

	e, err := a.Event(project, h.now())
	if err != nil {
		return api.ReadyResponse{}, err //nolint:wrapcheck // the domain's own error
	}

	return out, h.bus.Publish(ctx, e) //nolint:wrapcheck // the bus's own error
}
