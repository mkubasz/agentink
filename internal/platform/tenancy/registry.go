package tenancy

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// ErrRegistryClosed is returned by Acquire after Close.
var ErrRegistryClosed = errors.New("tenancy: registry closed")

// Opener builds the runtime of one profile (event log, bus, index, workers).
type Opener[T io.Closer] func(ctx context.Context, scope Scope) (T, error)

// RegistryOption tunes a Registry.
type RegistryOption func(*registryConfig)

type registryConfig struct{ now func() time.Time }

// WithClock replaces the clock used to age idle runtimes (tests).
func WithClock(now func() time.Time) RegistryOption {
	return func(c *registryConfig) { c.now = now }
}

type entry[T io.Closer] struct {
	ready    chan struct{}
	runtime  T
	err      error
	users    int
	lastUsed time.Time
}

// Registry opens a profile's runtime on first use, shares it between callers
// and closes idle ones (INK-66 plan step 5). Host-level resources stay outside
// it. A runtime in use (acquired and not released) is never closed by CloseIdle.
type Registry[T io.Closer] struct {
	open    Opener[T]
	now     func() time.Time
	mu      sync.Mutex
	entries map[Scope]*entry[T]
	closed  bool
}

// NewRegistry returns an empty registry that builds runtimes with open.
func NewRegistry[T io.Closer](open Opener[T], opts ...RegistryOption) *Registry[T] {
	cfg := registryConfig{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}

	return &Registry[T]{open: open, now: cfg.now, entries: map[Scope]*entry[T]{}}
}

// Acquire returns the runtime of scope, opening it if needed, and a release
// function the caller must call when done. Concurrent callers for one scope
// share one open; a failed open is not cached.
func (r *Registry[T]) Acquire(ctx context.Context, scope Scope) (T, func(), error) {
	var zero T

	if err := scope.Validate(); err != nil {
		return zero, nil, err
	}

	r.mu.Lock()

	if r.closed {
		r.mu.Unlock()

		return zero, nil, ErrRegistryClosed
	}

	e, found := r.entries[scope]
	if !found {
		e = &entry[T]{ready: make(chan struct{})}
		r.entries[scope] = e
	}

	e.users++
	r.mu.Unlock()

	if !found {
		e.runtime, e.err = r.open(context.WithoutCancel(ctx), scope) // a shared runtime must not die with one request
		close(e.ready)
	}

	select {
	case <-e.ready:
	case <-ctx.Done():
		r.drop(scope, e)

		return zero, nil, ctx.Err()
	}

	if e.err != nil {
		r.drop(scope, e)

		return zero, nil, e.err
	}

	var once sync.Once

	release := func() { once.Do(func() { r.drop(scope, e) }) }

	return e.runtime, release, nil
}

// drop gives back one use; a failed entry is forgotten when its last user leaves. It reads
// e.err only once the entry is ready: before that the opener is still writing it, and the
// opener's own drop, after it, forgets a failed entry.
func (r *Registry[T]) drop(scope Scope, e *entry[T]) {
	r.mu.Lock()
	defer r.mu.Unlock()

	e.users--
	e.lastUsed = r.now()

	select {
	case <-e.ready:
		if e.err != nil && e.users == 0 && r.entries[scope] == e {
			delete(r.entries, scope)
		}
	default:
	}
}

// CloseIdle closes runtimes nobody has used for at least maxIdle and returns how
// many it closed, with the joined close errors. They reopen on next use.
func (r *Registry[T]) CloseIdle(maxIdle time.Duration) (int, error) {
	r.mu.Lock()

	var victims []T

	for scope, e := range r.entries {
		select {
		case <-e.ready:
		default:
			continue
		}

		if e.err == nil && e.users == 0 && r.now().Sub(e.lastUsed) >= maxIdle {
			victims = append(victims, e.runtime)

			delete(r.entries, scope)
		}
	}

	r.mu.Unlock()

	var errs []error

	for _, v := range victims {
		errs = append(errs, v.Close())
	}

	return len(victims), errors.Join(errs...)
}

// Close closes every runtime and refuses new work. It is idempotent and joins
// the close errors.
func (r *Registry[T]) Close() error {
	r.mu.Lock()

	if r.closed {
		r.mu.Unlock()

		return nil
	}

	r.closed = true

	var all []T

	for _, e := range r.entries {
		<-e.ready

		if e.err == nil {
			all = append(all, e.runtime)
		}
	}

	r.entries = map[Scope]*entry[T]{}
	r.mu.Unlock()

	var errs []error

	for _, v := range all {
		errs = append(errs, v.Close())
	}

	return errors.Join(errs...)
}
