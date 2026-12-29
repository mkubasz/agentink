package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/app/scopegate"
	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

type profileKey struct{}

// profileOf is the runtime of the request: the one the scope gate opened for it, or the default
// profile's when a handler runs outside the gate (a test, a direct call).
func (a *App) profileOf(r *http.Request) *ProfileRuntime {
	if p, ok := r.Context().Value(profileKey{}).(*ProfileRuntime); ok {
		return p
	}

	return a.ProfileRuntime
}

// acquireProfile is the gate's Acquirer: it takes the scope's runtime from the registry and
// carries it in the request context. A profile that does not exist is a 404 (Q9 = A), one that
// exists but is not composed by this build a 501.
func (a *App) acquireProfile(ctx context.Context, scope tenancy.Scope) (context.Context, func(), error) {
	rt, release, err := a.runtimes.Acquire(ctx, scope)

	switch {
	case err == nil:
		return context.WithValue(ctx, profileKey{}, rt), release, nil
	case errors.Is(err, ErrProfileNotFound):
		return nil, nil, &scopegate.StatusError{Code: http.StatusNotFound, Err: err}
	case errors.Is(err, errProfileNotComposed):
		return nil, nil, &scopegate.StatusError{Code: http.StatusNotImplemented, Err: err}
	default:
		return nil, nil, err
	}
}

// gate wraps next so that every profile route of mux holds its profile's runtime while it is served.
// GET /v1/session is not in a mux: the session hub scopes its own sockets.
func (a *App) gate(mux *http.ServeMux, next http.Handler) http.Handler {
	return scopegate.Gate(func(r *http.Request) string {
		_, pattern := mux.Handler(r)

		return pattern
	}, a.acquireProfile, next)
}

// serveEvents is GET /v1/events: the panel's stream of the request's profile, from that runtime's own broker.
func (a *App) serveEvents(w http.ResponseWriter, r *http.Request) { a.profileOf(r).sse.ServeHTTP(w, r) }

// muxOf is the route table that serves r: the runtime's own for a composed profile, else host.
func (a *App) muxOf(r *http.Request, host *http.ServeMux, web bool) *http.ServeMux {
	if rt := a.profileOf(r); rt != a.ProfileRuntime && rt.pmux != nil {
		if web {
			return rt.pwebMux
		}

		return rt.pmux
	}

	return host
}

// servedBy is the gate's next for the socket handler: a profile route reaches the module instances of
// the profile the gate opened (ADR 0071), every other route the host's.
func (a *App) servedBy(host *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.muxOf(r, host, false).ServeHTTP(w, r) })
}

// bindDeviceScope is the bearer's binder: the token's scope goes in the context, marked bound, so the
// profile header can repeat it and never choose another. A client made before scopes is the default scope's.
func bindDeviceScope(ctx context.Context, d api.Device) context.Context {
	scope := tenancy.DefaultScope()
	if d.Scope != nil {
		scope = tenancy.Scope{User: d.Scope.User, Profile: d.Scope.Profile}
	}

	return tenancy.WithBoundScope(ctx, scope)
}

// confirmerFor is the answer slice of the profile's inbox, held until release: the session channel
// answers in the profile whose socket sent the command.
func (a *App) confirmerFor(ctx context.Context, scope tenancy.Scope) (*confirmanswer.Handler, func(), error) {
	rt, release, err := a.runtimes.Acquire(ctx, scope)
	if err != nil {
		return nil, nil, err
	}

	return rt.inboxModule.Confirm(), release, nil
}
