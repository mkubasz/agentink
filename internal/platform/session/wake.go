package session

import (
	"errors"
	"time"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const maxWakeRetries = 10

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
// up on open) and runs one pass. Permanent failures (deleted/unknown profile, invalid scope,
// closed registry) are dropped immediately; transient failures are retried up to maxWakeRetries
// times after RetryAfter. Nothing is lost meanwhile, because the cursor did not move past what
// was not announced.
func (h *Hub) ringLoop() {
	defer close(h.loopDone)

	var retry <-chan time.Time

	failures := map[tenancy.Scope]int{}

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-h.bell:
			clear(failures)
		case <-retry:
			retry = nil
		}

		failed := false

		for _, scope := range h.takePending() {
			err := h.wakeScope(scope)
			if err == nil {
				delete(failures, scope)

				continue
			}

			if isPermanentWakeError(err) {
				delete(failures, scope)
				h.cfg.Logger.Warn("session feed: dropping wake for unavailable profile", "profile", scope.Profile, "err", err)

				continue
			}

			failures[scope]++
			if failures[scope] >= maxWakeRetries {
				delete(failures, scope)
				h.cfg.Logger.Warn("session feed: giving up after repeated failures until next wake", "profile", scope.Profile, "attempts", maxWakeRetries, "err", err)

				continue
			}

			h.cfg.Logger.Warn("session feed: pass failed, it will be retried", "profile", scope.Profile, "err", err)

			h.mu.Lock()
			h.pending[scope] = struct{}{}
			h.mu.Unlock()

			failed = true
		}

		if failed && h.ctx.Err() == nil {
			retry = time.After(orDefault(h.cfg.RetryAfter, 2*time.Second))
		}
	}
}

func isPermanentWakeError(err error) bool {
	return errors.Is(err, ErrNoProfile) || errors.Is(err, tenancy.ErrInvalidScope) || errors.Is(err, tenancy.ErrRegistryClosed)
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
