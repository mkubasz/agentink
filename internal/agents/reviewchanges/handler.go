package reviewchanges

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

// Publisher appends an event to a project's log and its projections.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Agent is what the hub can do to a mission's agent.
type Agent interface {
	SendInput(ctx context.Context, missionID string, req api.SendMissionInputRequest) (api.SendMissionInputResponse, error)
	Reopen(ctx context.Context, missionID string, req api.ReopenMissionRequest) (api.MissionView, error)
	Stop(ctx context.Context, missionID string) (api.MissionView, error)
	Finish(ctx context.Context, missionID string) (api.MissionView, error)
	// FolderHolder is who keeps the agent of an ended mission from starting.
	FolderHolder(missionID string) (mission.Holder, bool)
}

// errMayStillRun is why an accepted mission is not said to be closed.
var errMayStillRun = errors.New("Rex did not confirm that its agent is gone") //nolint:staticcheck // Rex is a name

// Options wires the slice.
type Options struct {
	Bus      Publisher
	Missions *mission.Missions
	Reviews  *review.Reviews
	Agent    Agent
	Logger   *slog.Logger
	Now      func() time.Time
}

// Handler keeps the reviews and tells the agents of those that ask for changes.
type Handler struct {
	bus      Publisher
	missions *mission.Missions
	reviews  *review.Reviews
	agent    Agent
	logger   *slog.Logger
	now      func() time.Time

	// writes makes a decision and its event one step, so that of two writes
	// against one revision the second is refused. Who only reads waits for an event
	// that is being written.
	writes sync.RWMutex

	courier *courier
}

// New wires the slice and starts its delivery worker; Close stops it.
func New(opts Options) *Handler {
	h := &Handler{bus: opts.Bus, missions: opts.Missions, reviews: opts.Reviews, agent: opts.Agent, logger: opts.Logger, now: opts.Now}
	if h.now == nil {
		h.now = time.Now
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
	}

	h.courier = newCourier(h.deliver)

	return h
}

// Close stops the delivery worker; a review it did not get to stays not sent.
// Close is idempotent.
func (h *Handler) Close() { h.courier.close() }

// List returns a mission's reviews.
func (h *Handler) List(missionID string) (api.MissionReviewsResponse, error) {
	h.writes.RLock()
	defer h.writes.RUnlock()

	return h.listLocked(missionID)
}

func (h *Handler) listLocked(missionID string) (api.MissionReviewsResponse, error) {
	if _, ok := h.missions.Get(missionID); !ok {
		return api.MissionReviewsResponse{}, runtime.ErrMissionNotFound
	}

	resp := h.reviews.Of(missionID)
	for i := range resp.Finished {
		h.asOfNow(&resp.Finished[i])
	}

	return resp, nil
}

// Show returns one review.
func (h *Handler) Show(reviewID string) (api.MissionReview, error) {
	h.writes.RLock()
	defer h.writes.RUnlock()

	return h.showLocked(reviewID)
}

func (h *Handler) showLocked(reviewID string) (api.MissionReview, error) {
	rev, ok := h.reviews.Get(reviewID)
	if !ok {
		return api.MissionReview{}, review.ErrReviewNotFound
	}

	h.asOfNow(&rev)

	return rev, nil
}

// asOfNow says of an undelivered review what the log cannot: that it is being sent,
// and who works in the folder of its mission by now.
func (h *Handler) asOfNow(rev *api.MissionReview) {
	if rev.Delivery == "" || rev.Delivery == review.ReviewSent {
		return
	}

	if h.courier.has(rev.ID) {
		rev.Delivery, rev.DeliveryReason, rev.DeliveryHeldBy = review.ReviewSending, "", ""

		return
	}

	if rev.DeliveryHeldBy == "" {
		return
	}

	rev.DeliveryReason, rev.DeliveryHeldBy = "", ""

	if holder, held := h.agent.FolderHolder(rev.MissionID); held {
		rev.DeliveryReason, rev.DeliveryHeldBy = (&mission.FolderHeldError{Holder: holder}).Error(), holder.MissionID
	}
}

// Put writes a comment into the mission's open review and begins one when there
// is none.
func (h *Handler) Put(ctx context.Context, cmd PutComment) (api.MissionReviewsResponse, error) {
	if !activitylog.ValidID(cmd.CommentID) {
		return api.MissionReviewsResponse{}, fmt.Errorf("%w: comment id %q", review.ErrBadReview, cmd.CommentID)
	}

	data := review.CommentPutData{
		CommentID: cmd.CommentID, MissionID: cmd.MissionID, Path: cmd.Path, Side: cmd.Side,
		StartLine: cmd.StartLine, EndLine: cmd.EndLine, SHA256: cmd.SHA256, Quote: cmd.Quote, Text: cmd.Text,
	}

	return h.write(ctx, cmd.MissionID, review.EventReviewCommentPut, func(cur api.MissionReviewsResponse) (any, error) {
		return data, review.DecideReviewComment(cur, cmd.Revision, data)
	})
}

// Remove takes a comment out of the mission's open review.
func (h *Handler) Remove(ctx context.Context, cmd RemoveComment) (api.MissionReviewsResponse, error) {
	return h.write(ctx, cmd.MissionID, review.EventReviewCommentRemoved, func(cur api.MissionReviewsResponse) (any, error) {
		return review.CommentRemovedData{CommentID: cmd.CommentID}, review.DecideReviewRemoval(cur, cmd.Revision, cmd.CommentID)
	})
}

// Finish closes the review. One that asks for changes goes to the agent; an
// accepted one changes no file and, when asked, stops the mission.
func (h *Handler) Finish(ctx context.Context, cmd Finish) (api.FinishReviewResponse, error) {
	after, err := h.write(ctx, cmd.MissionID, review.EventReviewFinished, func(cur api.MissionReviewsResponse) (any, error) {
		return review.DecideReviewFinish(cur, cmd.FinishReviewRequest)
	})
	if err != nil {
		return api.FinishReviewResponse{}, err
	}

	resp := api.FinishReviewResponse{Review: after.Finished[0]}

	if m, _ := h.missions.Get(cmd.MissionID); cmd.Close && !mission.IsTerminalMissionStatus(m.Status) {
		// Said of the mission already: the page that asked may be gone by now.
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
		defer cancel()

		var closeErr error
		if m.Host == "" && m.Status == mission.MissionStatusRunning {
			closeErr = h.finish(stopCtx, cmd.MissionID)
		} else {
			closeErr = h.stop(stopCtx, cmd.MissionID)
		}

		if closeErr != nil {
			h.logger.WarnContext(ctx, "accepted mission was not closed", "mission_id", cmd.MissionID, "err", closeErr)
			resp.CloseError = redact.Reason(closeErr.Error())
		} else {
			resp.Closed = true
		}
	}

	return resp, nil
}

// finish explicitly completes a local running mission on Review Accept so queued
// dependents unblock cleanly (ADR 0077).
func (h *Handler) finish(ctx context.Context, missionID string) error {
	finished, err := h.agent.Finish(ctx, missionID)

	switch {
	case err != nil:
		return err
	case !mission.IsTerminalMissionStatus(finished.Status):
		return runtime.ErrHostPending
	case finished.EndUnconfirmed:
		return errMayStillRun
	}

	return nil
}

// stop is an error also when nobody knows yet whether the agent is gone.
func (h *Handler) stop(ctx context.Context, missionID string) error {
	stopped, err := h.agent.Stop(ctx, missionID)

	switch {
	case err != nil:
		return err
	case !mission.IsTerminalMissionStatus(stopped.Status):
		return runtime.ErrHostPending
	case stopped.EndUnconfirmed:
		return errMayStillRun
	}

	return nil
}

// write takes one decision on the mission's reviews and publishes its event.
func (h *Handler) write(ctx context.Context, missionID, eventType string, decide func(api.MissionReviewsResponse) (any, error)) (api.MissionReviewsResponse, error) {
	m, ok := h.missions.Get(missionID)
	if !ok {
		return api.MissionReviewsResponse{}, runtime.ErrMissionNotFound
	}

	h.writes.Lock()
	defer h.writes.Unlock()

	cur := h.reviews.Of(missionID)

	data, err := decide(cur)
	if err != nil {
		return api.MissionReviewsResponse{}, err
	}

	reviewID := eventlog.NewID(h.now().UTC())
	if cur.Open != nil {
		reviewID = cur.Open.ID
	}

	if err := h.publish(ctx, mission.StreamProject(m.Project), reviewID, missionID, eventType, data); err != nil {
		return api.MissionReviewsResponse{}, err
	}

	return h.listLocked(missionID)
}

func (h *Handler) publish(ctx context.Context, project, reviewID, missionID, eventType string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("reviewchanges: marshal %s: %w", eventType, err)
	}

	now := h.now().UTC()
	if err := h.bus.Publish(ctx, eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       project,
		Subject:       "review/" + reviewID,
		Rev:           1,
		CorrelationID: missionID,
		Data:          raw,
	}); err != nil {
		return fmt.Errorf("reviewchanges: %w", err)
	}

	return nil
}
