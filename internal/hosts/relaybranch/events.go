package relaybranch

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// changed puts the branch as the panel shows it on the project's log. The record
// is the truth: an event that could not be written is logged, and the next
// change writes the state again.
func (h *Handler) changed(ctx context.Context, r record) {
	data, err := json.Marshal(r.view())
	if err == nil {
		now := h.now().Round(0)
		e := eventlog.Envelope{
			ID: eventlog.NewID(now), Type: EventMissionBranchChanged, At: now,
			Project: r.Project, Subject: "mission/" + r.Mission, Rev: 1, Data: data,
		}
		e.CorrelationID = e.ID

		err = h.bus.Publish(ctx, e)
	}

	if err != nil {
		h.logger.Error("a branch's change was not logged", slog.String("project", r.Project), slog.String("branch", r.Branch),
			slog.Any("error", fmt.Errorf("relaybranch: %w", err)))
	}
}
