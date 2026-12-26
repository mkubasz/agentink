package reviewchanges

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentreview "github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	deliveryQueue   = 64
	deliveryWorkers = 4
	// deliveryTimeout covers a reopened session: Rex opens a window and the
	// agent's program starts in it.
	deliveryTimeout = 20 * time.Second
	publishTimeout  = 5 * time.Second
	// closeTimeout is how long stopping an accepted mission may take; the page
	// waits as long for its answer.
	closeTimeout = time.Minute
)

// Why a review cannot be sent now.
var (
	ErrDeliveryInFlight = errors.New("reviewchanges: the review is being sent")
	ErrDeliveryBusy     = errors.New("reviewchanges: too many reviews wait to be sent, or the hub is stopping")
)

// HandleEvent sends a review that was just finished; bus.React gives it live
// events only.
func (h *Handler) HandleEvent(_ context.Context, e eventlog.Envelope) error {
	id := strings.TrimPrefix(e.Subject, "review/")

	rev, ok := h.reviews.Get(id)
	if !ok || rev.Delivery != agentreview.ReviewNotSent {
		return nil // an accepted one: the agent hears nothing
	}

	return h.courier.send(delivery{review: id})
}

// Deliver sends a review once more, when the owner says so.
func (h *Handler) Deliver(reviewID string, req api.DeliverReviewRequest) (api.MissionReview, error) {
	h.writes.Lock()
	defer h.writes.Unlock()

	rev, ok := h.reviews.Get(reviewID)
	if err := agentreview.DecideReviewDelivery(rev, ok); err != nil {
		return api.MissionReview{}, err
	}

	if err := h.courier.send(delivery{review: reviewID, shareFolder: req.ShareFolder}); err != nil {
		return api.MissionReview{}, err
	}

	return h.showLocked(reviewID)
}

// deliver is one attempt, with its outcome in the log.
func (h *Handler) deliver(ctx context.Context, d delivery) {
	rev, ok := h.reviews.Get(d.review)
	if agentreview.DecideReviewDelivery(rev, ok) != nil {
		h.courier.done(d.review)

		return
	}

	ctx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()

	how, err := h.tell(ctx, rev, d.shareFolder)

	pubCtx, cancelPub := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancelPub()

	eventType, data := agentreview.EventReviewDelivered, any(agentreview.ReviewDeliveredData{How: how})
	if err != nil {
		failed := agentreview.ReviewDeliveryFailedData{How: how, Reason: redact.Reason(err.Error())}

		var held *mission.FolderHeldError
		if errors.As(err, &held) {
			failed.HeldBy = held.MissionID
		}

		eventType, data = agentreview.EventReviewDeliveryFailed, failed
	}

	// The review stops being sent and gets its outcome in one step: a page that
	// hears of the outcome reads it, and a new attempt cannot come in between.
	h.writes.Lock()
	defer h.writes.Unlock()

	h.courier.done(rev.ID)

	if err := h.publish(pubCtx, rev.Project, rev.ID, rev.MissionID, eventType, data); err != nil {
		h.logger.ErrorContext(ctx, "review delivery outcome was not written", "review_id", rev.ID, "type", eventType, "err", err)
	}
}

func (h *Handler) tell(ctx context.Context, rev api.MissionReview, shareFolder bool) (string, error) {
	m, ok := h.missions.Get(rev.MissionID)

	how, err := agentreview.DecideReviewRoute(m, ok)

	switch {
	case errors.Is(err, agentreview.ErrNoPane):
		return how, fmt.Errorf("%w; give its agent this command: %s", err, agentreview.ReviewCommand(rev.ID))
	case errors.Is(err, agentreview.ErrPaneAsks):
		return how, fmt.Errorf("%w; or give its agent this command: %s", err, agentreview.ReviewCommand(rev.ID))
	case err != nil:
		return how, err
	}

	line := agentreview.ReviewPrompt(rev.ID, rev.MissionID)
	if how == agentreview.ReviewByReopen {
		_, err = h.agent.Reopen(ctx, rev.MissionID, api.ReopenMissionRequest{Prompt: line, ShareFolder: shareFolder})
	} else {
		_, err = h.agent.SendInput(ctx, rev.MissionID, api.SendMissionInputRequest{Text: line})
	}

	return how, err
}

// delivery is one attempt that the owner asked for.
type delivery struct {
	review      string
	shareFolder bool // an ended mission starts also where another one works
}

// courier runs deliveries on a few goroutines it owns, one at a time a review;
// deliver calls done when its attempt is over.
type courier struct {
	deliver func(context.Context, delivery)
	jobs    chan delivery
	cancel  context.CancelFunc
	wg      sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	inFlight map[string]struct{}
}

func newCourier(deliver func(context.Context, delivery)) *courier {
	ctx, cancel := context.WithCancel(context.Background())
	c := &courier{deliver: deliver, jobs: make(chan delivery, deliveryQueue), cancel: cancel, inFlight: map[string]struct{}{}}

	for range deliveryWorkers {
		c.wg.Go(func() { c.loop(ctx) })
	}

	return c
}

func (c *courier) loop(ctx context.Context) {
	for d := range c.jobs {
		if c.stopping() {
			c.done(d.review)
		} else {
			c.deliver(ctx, d)
		}
	}
}

func (c *courier) done(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.inFlight, id)
}

func (c *courier) send(d delivery) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, busy := c.inFlight[d.review]; busy {
		return ErrDeliveryInFlight
	}

	if c.closed {
		return ErrDeliveryBusy
	}

	select {
	case c.jobs <- d:
		c.inFlight[d.review] = struct{}{}

		return nil
	default:
		return ErrDeliveryBusy
	}
}

func (c *courier) has(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.inFlight[id]

	return ok
}

func (c *courier) stopping() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.closed
}

// close lets the attempts under way end within their own limit and drops the
// waiting ones.
func (c *courier) close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.jobs)
	}
	c.mu.Unlock()

	c.wg.Wait()
	c.cancel()
}
