package enrollhost

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// publish writes one event about a machine to the hub's own log.
func (h *Handler) publish(ctx context.Context, eventType, name string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("enrollhost: marshal: %w", err)
	}

	now := h.now().Round(0) // wall clock only: the other one stands still while the Mac sleeps, and codes expire
	e := eventlog.Envelope{
		ID: eventlog.NewID(now), Type: eventType, At: now,
		Project: domain.HubProject, Subject: "host/" + name, Rev: 1, Data: data,
	}
	e.CorrelationID = e.ID

	return h.bus.Publish(ctx, e)
}
