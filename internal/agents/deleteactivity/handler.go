package deleteactivity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Publisher appends an event to a project's log and its projections.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Options wires the slice; Bus and Missions may be nil (no milestone).
type Options struct {
	Bus      Publisher
	Missions *agentmission.Missions
	// Logger hears of a delete that has no project log (an expedition's).
	// May be nil.
	Logger *slog.Logger
	Now    func() time.Time
}

// Handler deletes a run's timeline.
type Handler struct {
	store    *activitylog.Store
	bus      Publisher
	missions *agentmission.Missions
	logger   *slog.Logger
	now      func() time.Time
}

// New wires the slice over the activity store.
func New(store *activitylog.Store, opts Options) *Handler {
	h := &Handler{store: store, bus: opts.Bus, missions: opts.Missions, logger: opts.Logger, now: opts.Now}
	if h.now == nil {
		h.now = time.Now
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
	}

	return h
}

// Handle removes the file, then logs the milestone for a mission.
func (h *Handler) Handle(ctx context.Context, cmd Delete) error {
	if err := h.store.Delete(cmd.ID); err != nil {
		return fmt.Errorf("deleteactivity: %w", err)
	}

	var (
		view api.MissionView
		ok   bool
	)

	if h.missions != nil {
		view, ok = h.missions.Get(cmd.ID)
	}

	if !ok {
		h.logger.InfoContext(ctx, "activity deleted", "id", cmd.ID)

		return nil
	}

	if h.bus == nil {
		return nil
	}

	raw, err := json.Marshal(activity.MissionActivityDeletedData{MissionID: cmd.ID})
	if err != nil {
		return fmt.Errorf("deleteactivity: %w", err)
	}

	now := h.now().UTC()
	if err := h.bus.Publish(ctx, eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          activity.EventMissionActivityDeleted,
		At:            now,
		Project:       agentmission.StreamProject(view.Project),
		Subject:       "mission/" + cmd.ID,
		Rev:           1,
		CorrelationID: cmd.ID,
		Data:          raw,
	}); err != nil {
		return fmt.Errorf("deleteactivity: %w", err)
	}

	return nil
}

// ServeHTTP is DELETE /v1/missions/{id}/activity.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h.Handle(r.Context(), Delete{ID: r.PathValue("id")}); err != nil {
		httpapi.WriteError(w, statusOf(err), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, activitylog.ErrBadID):
		return http.StatusBadRequest
	case errors.Is(err, activitylog.ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}
