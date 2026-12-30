package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// BearerAuthenticator is what the remote listener asks of the device registry: who owns a
// token, and a call back when a device is revoked (ADR 0068).
type BearerAuthenticator interface {
	AuthenticateBearer(token string) (api.Device, bool)
	OnRevoked(fn func(name string)) (cancel func())
}

type remoteKey struct{}

// IsRemote reports whether the request came in on the authenticated remote listener. A remote
// request is never a local caller, even when its peer address is loopback, as it is behind a
// reverse proxy on the same host.
func IsRemote(r *http.Request) bool {
	_, ok := RemoteDevice(r)

	return ok
}

// RemoteDevice returns the device that Bearer authenticated for the request.
func RemoteDevice(r *http.Request) (api.Device, bool) { return RemoteDeviceOf(r.Context()) }

// RemoteDeviceOf is RemoteDevice for code that has only the context of the request.
func RemoteDeviceOf(ctx context.Context) (api.Device, bool) {
	d, ok := ctx.Value(remoteKey{}).(api.Device)

	return d, ok
}

// Bearer authenticates every request with `Authorization: Bearer <client token>`. It reads
// the token from that header alone (never a URL), answers every refusal with the same 401,
// and cancels the context of a device's requests when the device is revoked, which ends its
// event streams at once.
type Bearer struct {
	auth   BearerAuthenticator
	cancel func()
	bind   func(context.Context, api.Device) context.Context

	mu       sync.Mutex
	next     uint64
	inflight map[string]map[uint64]context.CancelFunc

	closeOnce sync.Once
}

// BearerOption tunes a Bearer.
type BearerOption func(*Bearer)

// WithBinder lets the caller put what the token stands for in the request context before any
// other middleware runs: the tenancy scope the token is bound to (INK-69 H6). httpapi cannot
// import tenancy, so the composition root supplies it.
func WithBinder(bind func(context.Context, api.Device) context.Context) BearerOption {
	return func(b *Bearer) { b.bind = bind }
}

// NewBearer registers the revocation hook with auth; call Close to remove it.
func NewBearer(auth BearerAuthenticator, opts ...BearerOption) *Bearer {
	b := &Bearer{auth: auth, inflight: map[string]map[uint64]context.CancelFunc{}}

	for _, opt := range opts {
		opt(b)
	}

	b.cancel = auth.OnRevoked(b.revoked)

	return b
}

// Close removes the revocation hook. It is safe to call more than once.
func (b *Bearer) Close() { b.closeOnce.Do(b.cancel) }

func (b *Bearer) revoked(name string) {
	b.mu.Lock()
	cancels := b.inflight[name]
	delete(b.inflight, name)
	b.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
}

var errUnauthorized = errors.New("httpapi: a bearer token of a client device is required")

// Wrap returns next behind the token check.
func (b *Bearer) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		device, ok := b.auth.AuthenticateBearer(bearerToken(r))
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			WriteError(w, http.StatusUnauthorized, errUnauthorized)

			return
		}

		base := context.WithValue(r.Context(), remoteKey{}, device)
		if b.bind != nil {
			base = b.bind(base, device)
		}

		ctx, cancel := context.WithCancel(base)
		defer cancel()

		id := b.track(device.Name, cancel)
		defer b.untrack(device.Name, id)

		// The device may have been revoked between the check and the registration.
		if _, still := b.auth.AuthenticateBearer(bearerToken(r)); !still {
			w.Header().Set("WWW-Authenticate", "Bearer")
			WriteError(w, http.StatusUnauthorized, errUnauthorized)

			return
		}

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (b *Bearer) track(name string, cancel context.CancelFunc) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.next++

	if b.inflight[name] == nil {
		b.inflight[name] = map[uint64]context.CancelFunc{}
	}

	b.inflight[name][b.next] = cancel

	return b.next
}

func (b *Bearer) untrack(name string, id uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	delete(b.inflight[name], id)

	if len(b.inflight[name]) == 0 {
		delete(b.inflight, name)
	}
}

// bearerToken returns the token of an `Authorization: Bearer` header, or "". The scheme is
// case-insensitive (RFC 7235).
func bearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}

	return strings.TrimSpace(token)
}

// RefuseRemote answers 403 to a request that came in on the remote listener. It guards the
// routes that start work or read host files, which stay with the hub's own machine
// (ADR 0068); LocalLaunchGuard already does it, this is for the guard that is switched off.
func RefuseRemote(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsRemote(r) {
			WriteError(w, http.StatusForbidden, errRemoteRefused)

			return
		}

		next.ServeHTTP(w, r)
	})
}

var errRemoteRefused = errors.New("httpapi: this route is not served to remote clients")
