// Package scopegate classifies every route of the hub by what it touches and gates the ones that
// belong to a profile (INK-69 slice H4, ADR 0070): a request for a profile route holds that
// profile's runtime open for as long as it is served, and a profile that does not exist is a 404.
// The class table lives here, outside internal/app, so the composition root stays small; a test in
// internal/app proves that every route the hub registers has a class.
package scopegate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Class says what a route works on.
type Class string

// The four classes of a route.
const (
	// Public routes need no scope and no runtime: liveness and readiness.
	Public Class = "public"
	// Host routes are process-level and carry no profile data: a folder picker, static lists.
	Host Class = "host"
	// Instance routes work on what every profile shares: devices, machines, credential vaults.
	Instance Class = "instance"
	// Profile routes read or write the world of one profile; the gate opens that profile's runtime.
	Profile Class = "profile"
)

// StatusError is an error from an Acquirer that says which status the client gets.
type StatusError struct {
	Code int
	Err  error
}

func (e *StatusError) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *StatusError) Unwrap() error { return e.Err }

// Acquirer opens the runtime of scope for one request. It returns the request's context
// (carrying the runtime) and the function that gives the runtime back when the request ends.
type Acquirer func(ctx context.Context, scope tenancy.Scope) (context.Context, func(), error)

// ClassOf returns the class of a route pattern as the mux reports it ("GET /v1/inbox").
func ClassOf(pattern string) (Class, bool) {
	c, ok := routes[pattern]

	return c, ok
}

// Patterns lists every classified pattern, sorted.
func Patterns() []string {
	out := make([]string, 0, len(routes))
	for p := range routes {
		out = append(out, p)
	}

	sort.Strings(out)

	return out
}

// Gate wraps next. It puts the request's Scope in the context (tenancy.Middleware: a bad
// X-AgentInk-Profile header is a 400, no header is the default profile), asks match which route
// the request reaches, and for a Profile route calls acquire and keeps the runtime until next
// returns. A route that is not classified is served as a Profile route: failing closed.
func Gate(match func(*http.Request) string, acquire Acquirer, next http.Handler) http.Handler {
	return tenancy.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pattern := match(r)

		class, known := ClassOf(pattern)
		if pattern == "" || (known && class != Profile) {
			next.ServeHTTP(w, r) // no route: the mux answers 404; not a profile route: no runtime

			return
		}

		scope, _ := tenancy.FromContext(r.Context())

		ctx, release, err := acquire(r.Context(), scope)
		if err != nil {
			refuse(w, scope, err)

			return
		}

		defer release()

		next.ServeHTTP(w, r.WithContext(ctx))
	}))
}

func refuse(w http.ResponseWriter, scope tenancy.Scope, err error) {
	code := http.StatusServiceUnavailable

	var se *StatusError
	if errors.As(err, &se) {
		code = se.Code
	}

	httpapi.WriteError(w, code, fmt.Errorf("profile %s/%s: %w", scope.User, scope.Profile, err))
}
