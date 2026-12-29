// Package tenancy carries the scope of a request: which user and which profile
// it belongs to (ADR 0064, INK-66). A profile is the tenancy boundary, and its
// data lives in a directory of its own, so a store is built from a Scope and
// never from a global path.
package tenancy

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
)

// Names of the user and the profile every instance starts with, so a client that
// sends no profile header (ADR 0064, point 5) still has a scope.
const (
	DefaultUser    = "owner"
	DefaultProfile = "default"
)

// ErrInvalidScope says that a user or a profile name is not a slug. A slug has
// no separator and no dot, so a scope can never point outside its directory.
var ErrInvalidScope = errors.New("tenancy: invalid scope")

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Scope names the user and the profile a piece of work belongs to.
type Scope struct {
	User    string
	Profile string
}

// DefaultScope is the scope of a request that names none.
func DefaultScope() Scope { return Scope{User: DefaultUser, Profile: DefaultProfile} }

// Validate reports ErrInvalidScope when the user or the profile is not a slug.
func (s Scope) Validate() error {
	if !slug.MatchString(s.User) {
		return fmt.Errorf("%w: user %q", ErrInvalidScope, s.User)
	}

	if !slug.MatchString(s.Profile) {
		return fmt.Errorf("%w: profile %q", ErrInvalidScope, s.Profile)
	}

	return nil
}

// InstanceDir is where the instance keeps users, tokens and settings.
func InstanceDir(dataDir string) string { return filepath.Join(dataDir, "instance") }

// Dir is the directory of the scope's profile under dataDir:
// <data>/users/<user>/profiles/<profile>.
func (s Scope) Dir(dataDir string) (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}

	return filepath.Join(dataDir, "users", s.User, "profiles", s.Profile), nil
}

type contextKey struct{}

// WithScope returns a context that carries the scope.
func WithScope(ctx context.Context, scope Scope) context.Context {
	return context.WithValue(ctx, contextKey{}, scope)
}

// FromContext returns the scope a context carries, if any.
func FromContext(ctx context.Context) (Scope, bool) {
	scope, ok := ctx.Value(contextKey{}).(Scope)

	return scope, ok
}

type boundKey struct{}

// WithBoundScope returns a context that carries the scope of a credential: a token bound to one
// user and profile. tenancy.Middleware then lets a header name that profile only, never another
// (INK-69 H6).
func WithBoundScope(ctx context.Context, scope Scope) context.Context {
	return context.WithValue(WithScope(ctx, scope), boundKey{}, true)
}

// IsBound reports whether the scope in ctx came from a credential and cannot be widened.
func IsBound(ctx context.Context) bool {
	bound, _ := ctx.Value(boundKey{}).(bool)

	return bound
}
