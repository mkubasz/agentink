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
	closing map[Scope]chan struct{} // runtimes CloseIdle is closing: a new open of the scope waits for them
	busy    func(T) bool
	closed  bool
}

// NewRegistry returns an empty registry that builds runtimes with open.
func NewRegistry[T io.Closer](open Opener[T], opts ...RegistryOption) *Registry[T] {
	cfg := registryConfig{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}

	return &Registry[T]{open: open, now: cfg.now, entries: map[Scope]*entry[T]{}, closing: map[Scope]chan struct{}{}}
}

// SetBusy tells CloseIdle what a runtime does besides being acquired: a runtime for which
// fn reports true (a running mission, say) is never closed as idle. Call it before the
// registry is shared.
func (r *Registry[T]) SetBusy(fn func(T) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.busy = fn
}

// Acquire returns the runtime of scope, opening it if needed, and a release
// function the caller must call when done. Concurrent callers for one scope
// share one open; a failed open is not cached. A runtime that CloseIdle is closing is
// reopened only once its close has finished, so two instances never hold one profile.
func (r *Registry[T]) Acquire(ctx context.Context, scope Scope) (T, func(), error) {
	return r.acquire(ctx, scope, false)
}

// AcquirePassive behaves like Acquire, except releasing the returned hold does not refresh
// lastUsed. Used by background holders (such as the session hub) that track their own idle
// window, so releasing an already-idle hold lets CloseIdle reap the profile in the same sweep pass.
func (r *Registry[T]) AcquirePassive(ctx context.Context, scope Scope) (T, func(), error) {
	return r.acquire(ctx, scope, true)
}

func (r *Registry[T]) acquire(ctx context.Context, scope Scope, passive bool) (T, func(), error) {
	var zero T

	if err := scope.Validate(); err != nil {
		return zero, nil, err
	}

	r.mu.Lock()

	for {
		if r.closed {
			r.mu.Unlock()

			return zero, nil, ErrRegistryClosed
		}

		wait, closing := r.closing[scope]
		if !closing {
			break
		}

		r.mu.Unlock()

		select {
		case <-wait:
		case <-ctx.Done():
			return zero, nil, ctx.Err()
		}

		r.mu.Lock()
	}

	e, found := r.entries[scope]
	if !found {
		e = &entry[T]{ready: make(chan struct{}), lastUsed: r.now()}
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
		r.drop(scope, e, !passive)

		return zero, nil, ctx.Err()
	}

	if e.err != nil {
		r.drop(scope, e, !passive)

		return zero, nil, e.err
	}

	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()

	if closed {
		r.drop(scope, e, !passive)

		return zero, nil, ErrRegistryClosed
	}

	var once sync.Once

	release := func() { once.Do(func() { r.drop(scope, e, !passive) }) }

	return e.runtime, release, nil
}

// drop gives back one use; a failed entry is forgotten when its last user leaves. It reads
// e.err only once the entry is ready: before that the opener is still writing it, and the
// opener's own drop, after it, forgets a failed entry.
func (r *Registry[T]) drop(scope Scope, e *entry[T], refreshLastUsed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	e.users--
	if refreshLastUsed {
		e.lastUsed = r.now()
	}

	select {
	case <-e.ready:
		if e.err != nil && e.users == 0 && r.entries[scope] == e {
			delete(r.entries, scope)
		}
	default:
	}
}

// CloseIdle closes runtimes nobody has used for at least maxIdle and returns how
// many it closed, with the joined close errors. They reopen on next use, after the close.
func (r *Registry[T]) CloseIdle(maxIdle time.Duration) (int, error) {
	type victim struct {
		scope   Scope
		runtime T
		done    chan struct{}
	}

	r.mu.Lock()

	var victims []victim

	for scope, e := range r.entries {
		select {
		case <-e.ready:
		default:
			continue
		}

		if e.err != nil || e.users != 0 || r.now().Sub(e.lastUsed) < maxIdle {
			continue
		}

		if r.busy != nil && r.busy(e.runtime) {
			continue
		}

		v := victim{scope: scope, runtime: e.runtime, done: make(chan struct{})}
		r.closing[scope] = v.done
		victims = append(victims, v)

		delete(r.entries, scope)
	}

	r.mu.Unlock()

	var errs []error

	for _, v := range victims {
		errs = append(errs, v.runtime.Close())

		r.mu.Lock()
		delete(r.closing, v.scope)
		r.mu.Unlock()

		close(v.done)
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

	entries := make([]*entry[T], 0, len(r.entries))
	for _, e := range r.entries {
		entries = append(entries, e)
	}

	r.entries = map[Scope]*entry[T]{}

	pending := make([]chan struct{}, 0, len(r.closing))
	for _, done := range r.closing {
		pending = append(pending, done)
	}

	r.mu.Unlock()

	var errs []error

	for _, e := range entries {
		<-e.ready

		if e.err == nil {
			errs = append(errs, e.runtime.Close())
		}
	}

	for _, done := range pending { // an idle close in flight finishes before Close returns
		<-done
	}

	return errors.Join(errs...)
}
