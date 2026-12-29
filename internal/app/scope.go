package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/mkubasz/agentink/internal/app/scopegate"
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
