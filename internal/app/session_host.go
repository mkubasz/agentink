package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkubasz/agentink/internal/app/sessionanswer"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// SessionHub is the hub of the WebSocket session channel (INK-68, ADR 0067), created on first
// use. It is served on the remote listener and on web.sock, never on the loopback web listener,
// and runs as a managed lifecycle unit of agentinkd. It is the host's: every profile's feed and
// inbox reach it through the registry (INK-69 H7), none is built into it.
func (h *HostRuntime) SessionHub() *session.Hub {
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()

	if h.sessions == nil {
		cfg := session.Config{
			DataDir: h.cfg.DataDir, OriginPatterns: h.cfg.HTTPAllowedHosts, Logger: h.logger, OnRevoked: h.OnDeviceRevoked,
			Answerer: sessionanswer.Answerer{Confirm: h.confirmerFor}, Hold: h.holdProfile,
		}

		if h.cfg.SessionBridge == "on" { // off for a zero-value config: no feed goroutine, no cursor file
			cfg.Feed = h.sessionFeed
		}

		h.sessions = session.New(cfg)
	}

	return h.sessions
}

// OnDeviceRevoked calls fn with the device name each time a device is revoked, after the
// projection changed. The session channel uses it to close a revoked device's sockets. fn must
// not block; the returned function removes the hook.
func (h *HostRuntime) OnDeviceRevoked(fn func(name string)) (cancel func()) {
	return h.devices.OnRevoked(fn)
}

// profileOpener is the registry's opener: every profile but the default is composed by the host
// (ADR 0072), and each is entered in the feed table before it is composed, so the doorbell it rings
// while it opens is heard.
func (h *HostRuntime) profileOpener(cfg config.Config, logger *slog.Logger) tenancy.Opener[*ProfileRuntime] {
	return profileOpener(cfg, logger, func(p *ProfileRuntime) error {
		h.trackFeed(p)

		return h.composeProfile(p)
	})
}

// trackFeed adds the profile's event store to the feed table, and takes it out again when the
// profile closes.
func (h *HostRuntime) trackFeed(p *ProfileRuntime) {
	h.feeds.Store(p.scope, p.store)

	p.afterClose = func() { h.feeds.CompareAndDelete(p.scope, p.store) }
}

// sessionFeed is the domain event source of a profile for the channel: the event store of the
// profile while it is open. It looks in a table and never acquires the runtime, because the
// doorbell rings from inside the profile's own open and bus, where an acquire would wait for itself.
func (h *HostRuntime) sessionFeed(scope tenancy.Scope) session.FeedSource {
	if v, ok := h.feeds.Load(scope); ok {
		if store, ok := v.(*eventlog.Store); ok {
			return store
		}
	}

	return nil
}

// holdProfile is the hub's Hold: the scope's runtime, kept open until release. Uses
// AcquirePassive so closing an already-idle channel does not refresh lastUsed and allows
// CloseIdle to reap the profile in the same sweep pass. A profile that does not exist (or
// is archived) is session.ErrNoProfile, and nothing is created for it.
func (h *HostRuntime) holdProfile(ctx context.Context, scope tenancy.Scope) (func(), error) {
	_, release, err := h.runtimes.AcquirePassive(ctx, scope)

	switch {
	case err == nil:
		return release, nil
	case errors.Is(err, ErrProfileNotFound):
		return nil, fmt.Errorf("%w: %w", session.ErrNoProfile, err)
	default:
		return nil, err
	}
}

// confirmerFor is the answer slice of the profile's inbox, held until release: the session channel
// answers in the profile whose socket sent the command (INK-69 H6).
func (h *HostRuntime) confirmerFor(ctx context.Context, scope tenancy.Scope) (*confirmanswer.Handler, func(), error) {
	rt, release, err := h.runtimes.Acquire(ctx, scope)
	if err != nil {
		return nil, nil, err
	}

	return rt.inboxModule.Confirm(), release, nil
}

// closeIdleSessions closes the channel runtimes nobody uses, so the profiles they held can go idle.
func (h *HostRuntime) closeIdleSessions(idle time.Duration) (int, error) {
	h.sessionsMu.Lock()
	hub := h.sessions
	h.sessionsMu.Unlock()

	if hub == nil {
		return 0, nil
	}

	return hub.CloseIdle(idle)
}
