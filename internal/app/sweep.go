package app

import (
	"context"
	"time"
)

const (
	minSweepEvery = 10 * time.Millisecond
	maxSweepEvery = time.Minute
)

// sweepEvery is how often the idle sweeper looks: a third of the idle time, so a runtime closes
// within a third of the limit after it fell idle, and never less than a few milliseconds nor more
// than a minute apart.
func sweepEvery(idle time.Duration) time.Duration {
	return min(max(idle/3, minSweepEvery), maxSweepEvery)
}

// SweepIdle closes the profile runtimes that nothing has used for AGENTINK_PROFILE_IDLE until ctx
// is done (INK-69 H3, Q6 = A). A runtime with an open request, SSE stream or channel socket (each
// holds a use) or with an active mission is never closed. With the idle time at zero it only waits for
// ctx, so a managed unit can run it either way. agentinkd runs it as a lifecycle unit.
func (a *App) SweepIdle(ctx context.Context) {
	a.sweep(ctx, a.cfg.ProfileIdle, sweepEvery(a.cfg.ProfileIdle))
}

func (a *App) sweep(ctx context.Context, idle, every time.Duration) {
	if idle <= 0 {
		<-ctx.Done()

		return
	}

	tick := time.NewTicker(every)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			// The channel's runtimes first: they hold their profile, so a profile with no open socket
			// can go idle in the same pass, and one with a socket cannot.
			if n, err := a.closeIdleSessions(idle); err != nil {
				a.logger.Error("closing idle channels failed", "closed", n, "err", err)
			}

			n, err := a.runtimes.CloseIdle(idle)
			if err != nil {
				a.logger.Error("closing idle profiles failed", "closed", n, "err", err)
			} else if n > 0 {
				a.logger.Info("closed idle profiles", "closed", n)
			}
		}
	}
}
