package session

import (
	"time"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Wake is the doorbell: a domain event of the profile may have been written, so the feed must
// look. It never blocks and never queues an event: the profiles that rang are remembered in a
// set, a ring while one is already pending is the same ring (capacity one), and the events
// themselves stay in the project logs until the pump has announced them. A profile without a
// feed, or a closed hub, ignores it.
func (h *Hub) Wake(scope tenancy.Scope) {
	if h.cfg.Feed == nil || h.cfg.Feed(scope) == nil || h.isClosed() {
		return
	}

	h.mu.Lock()
	h.pending[scope] = struct{}{}
	h.mu.Unlock()

	select {
	case h.bell <- struct{}{}:
	default: // a ring is already pending
	}
}

// ringLoop answers the doorbell: for each profile that rang it opens the runtime (which catches
// up on open) and runs one pass. A failed pass is tried again after RetryAfter; nothing is lost
// meanwhile, because the cursor did not move past what was not announced.
func (h *Hub) ringLoop() {
	defer close(h.loopDone)

	var retry <-chan time.Time

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-h.bell:
		case <-retry:
			retry = nil
		}

		failed := false

		for _, scope := range h.takePending() {
			if err := h.wakeScope(scope); err != nil {
				h.cfg.Logger.Warn("session feed: pass failed, it will be retried", "profile", scope.Profile, "err", err)

				h.mu.Lock()
				h.pending[scope] = struct{}{}
				h.mu.Unlock()

				failed = true
			}
		}

		if failed && h.ctx.Err() == nil {
			retry = time.After(orDefault(h.cfg.RetryAfter, 2*time.Second))
		}
	}
}

func (h *Hub) takePending() []tenancy.Scope {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]tenancy.Scope, 0, len(h.pending))
	for s := range h.pending {
		out = append(out, s)
	}

	clear(h.pending)

	return out
}

func (h *Hub) wakeScope(scope tenancy.Scope) error {
	rt, release, err := h.registry.Acquire(h.ctx, scope)
	if err != nil {
		return err //nolint:wrapcheck // names the scope in the caller's log
	}
	defer release()

	if rt.pump == nil {
		return nil
	}

	return rt.pump.pass(h.ctx)
}
