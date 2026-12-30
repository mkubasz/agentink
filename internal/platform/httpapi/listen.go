package httpapi

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ErrNonLoopback is returned when a non-loopback address is given without allowAny.
var ErrNonLoopback = errors.New("httpapi: http listener must bind to loopback (127.0.0.1, ::1 or localhost) unless --http-allow-any is set")

// ListenLoopback binds a TCP listener restricted to loopback unless allowAny is true.
func ListenLoopback(ctx context.Context, addr string, allowAny bool) (net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("httpapi: invalid http-listen %q: %w", addr, err)
	}

	if !allowAny && !isLoopbackHost(host) {
		return nil, fmt.Errorf("%w: got %q", ErrNonLoopback, addr)
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("httpapi: listen %s: %w", addr, err)
	}

	return ln, nil
}

// LoopbackGuard hardens the local TCP HTTP surface against DNS rebinding and
// cross-origin CSRF mutations (ADR 0012, security.md #20).
func LoopbackGuard(next http.Handler) http.Handler {
	return HostGuard(nil, next)
}

// HostGuard is LoopbackGuard that also accepts the operator's allowedHosts
// (host or host:port, case-insensitive) as the request Host and as the Origin
// of browser mutations. Loopback names stay allowed. Use it only behind a
// reverse proxy that authenticates users (ADR 0027).
func HostGuard(allowedHosts []string, next http.Handler) http.Handler {
	return SameOriginGuard(allowedHosts, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMutationMethod(r.Method) {
			if err := checkJSONContentType(r); err != nil {
				WriteError(w, http.StatusUnsupportedMediaType, err)

				return
			}
		}

		next.ServeHTTP(w, r)
	}))
}

// SameOriginGuard is HostGuard without the JSON rule: the Host must be loopback or allowed, and
// a mutation must come from the same origin. It is for a plain HTML form, such as the tablet
// gateway's sign-in page (ADR 0079); everything else wants HostGuard.
func SameOriginGuard(allowedHosts []string, next http.Handler) http.Handler {
	allowed := newHostSet(allowedHosts)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed.valid(r.Host) {
			WriteError(w, http.StatusForbidden, errors.New("httpapi: non-loopback Host header rejected"))

			return
		}

		if isMutationMethod(r.Method) {
			if err := checkCrossOrigin(r, allowed); err != nil {
				WriteError(w, http.StatusForbidden, err)

				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

type localSocketKey struct{}

// MarkLocalSocket marks every request the wrapped handler serves as arriving on a private Unix
// socket (mode 0600). Only the listener of such a socket may wrap its handler with it: LocalLaunchGuard
// then lets those requests through, because a Unix peer has no IP address to check and nobody off
// the machine can reach the socket (INK-54, ADR 0057).
func MarkLocalSocket(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), localSocketKey{}, true)))
	})
}

// IsLocalSocket reports whether the request arrived on a private Unix socket marked with
// [MarkLocalSocket].
func IsLocalSocket(r *http.Request) bool { return isLocalSocket(r) }

func isLocalSocket(r *http.Request) bool {
	v, _ := r.Context().Value(localSocketKey{}).(bool)

	return v
}

// LocalLaunchGuard protects TCP mission dispatch endpoints by hard-refusing
// requests whenever --http-allow-any is enabled OR the peer IP is not loopback
// (ADR 0013, security.md #20).
func LocalLaunchGuard(httpAllowAny bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsRemote(r) {
			WriteError(w, http.StatusForbidden, errRemoteRefused)

			return
		}

		if isLocalSocket(r) {
			next.ServeHTTP(w, r)

			return
		}

		if httpAllowAny {
			WriteError(w, http.StatusForbidden, errors.New("httpapi: mission dispatch is refused when --http-allow-any is enabled"))

			return
		}

		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			WriteError(w, http.StatusForbidden, errors.New("httpapi: non-loopback peer address rejected"))

			return
		}

		ip := net.ParseIP(strings.Trim(host, "[]"))
		if ip == nil || !ip.IsLoopback() {
			WriteError(w, http.StatusForbidden, errors.New("httpapi: mission dispatch requires a loopback peer IP"))

			return
		}

		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}

	ip := net.ParseIP(h)

	return ip != nil && ip.IsLoopback()
}

// hostSet is the operator's extra Host allowlist; entries are lower-case.
type hostSet map[string]struct{}

func newHostSet(hosts []string) hostSet {
	set := hostSet{}

	for _, h := range hosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			set[h] = struct{}{}
		}
	}

	return set
}

// valid reports whether a Host header is loopback or listed, with or without its port.
func (s hostSet) valid(hostHeader string) bool {
	if validLoopbackHostHeader(hostHeader) {
		return true
	}

	h := strings.ToLower(strings.TrimSpace(hostHeader))
	if _, ok := s[h]; ok {
		return true
	}

	if name, _, err := net.SplitHostPort(h); err == nil {
		_, ok := s[name]

		return ok
	}

	return false
}

func validLoopbackHostHeader(hostHeader string) bool {
	if hostHeader == "" {
		return false
	}

	host := hostHeader
	if h, _, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
	}

	return isLoopbackHost(strings.Trim(host, "[]"))
}

func isMutationMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func checkCrossOrigin(r *http.Request, allowed hostSet) error {
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs != "same-origin" && sfs != "none" {
			return errors.New("httpapi: cross-site request rejected")
		}
	}

	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("httpapi: malformed Origin header")
		}

		if !allowed.valid(u.Host) || !strings.EqualFold(u.Host, r.Host) {
			return errors.New("httpapi: cross-origin request rejected")
		}
	}

	return nil
}

func checkJSONContentType(r *http.Request) error {
	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	if ct == "" {
		return errors.New("httpapi: Content-Type application/json required")
	}

	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return errors.New("httpapi: Content-Type must be application/json")
	}

	if mediaType == "application/json" {
		return nil
	}

	// Allow multipart file uploads on /v1/attachments only when guarded by a
	// non-simple custom header (cannot be forged by a cross-site HTML form).
	if mediaType == "multipart/form-data" &&
		r.Method == http.MethodPost &&
		r.URL.Path == "/v1/attachments" &&
		r.Header.Get("X-AgentInk-Upload") == "1" {
		return nil
	}

	return errors.New("httpapi: Content-Type must be application/json")
}

// ListenRemote binds the remote listener of ADR 0068 on addr (any interface allowed: the
// config refused an unsafe address before this runs). With a certificate and a key it serves
// TLS 1.2 or later itself; with neither it is plain TCP, for loopback behind a proxy or for
// a proxy-terminated TLS the operator declared.
func ListenRemote(ctx context.Context, addr, certFile, keyFile string) (net.Listener, error) {
	var tlsCfg *tls.Config

	if certFile != "" || keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("httpapi: remote TLS certificate: %w", err)
		}

		tlsCfg = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("httpapi: listen %s: %w", addr, err)
	}

	if tlsCfg == nil {
		return ln, nil
	}

	return tls.NewListener(ln, tlsCfg), nil
}
