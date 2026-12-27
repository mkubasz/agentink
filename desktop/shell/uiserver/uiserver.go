// Package uiserver is the desktop shell's web server (INK-54, ADR 0057): it serves the shared UI
// (desktop/ui) to the shell's own window and reverse-proxies the hub API to the hub's private Unix
// socket. The window therefore sees one same-origin site, so the UI code and its strict CSP are the
// same as when the hub served the panel.
package uiserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/mkubasz/agentink/desktop/ui"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// Options configures the server.
type Options struct {
	// HubSocket is the hub's web socket (agentinkd --web-socket).
	HubSocket string
	// UI overrides the embedded UI assets, for live development from disk (AGENTINK_UI_DIR).
	UI fs.FS
	// Fonts is served under /fonts/.
	Fonts fs.FS
}

// Handler returns the shell's HTTP handler: the UI at "/", the hub API at /v1/ and /healthz/.
// Routes that are socket-only for the CLI (/v1/devices*) are never forwarded, as a second line
// behind the route set of web.sock itself (security.md #20).
func Handler(o Options) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "http", Host: "hub"})
			pr.Out.Host = pr.In.Host // the hub's origin checks compare Origin with Host
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", o.HubSocket)
			},
			MaxIdleConns:    16,
			IdleConnTimeout: 30 * time.Second,
		},
		FlushInterval: -1, // server-sent events must reach the window as they happen
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Printf("uiserver: hub unreachable: %v", err)
			httpapi.WriteError(w, http.StatusBadGateway, errors.New("the hub is not reachable"))
		},
	}

	mux := http.NewServeMux()
	mux.Handle("/v1/", guardSocketOnly(proxy))
	mux.Handle("/healthz/", proxy)
	mux.Handle("/", ui.NewWithAssets(o.UI, o.Fonts))

	// Loopback Host only, and cross-origin mutations refused (DNS rebinding and CSRF, security.md #20).
	return httpapi.HostGuard(nil, mux)
}

func guardSocketOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; p == "/v1/devices" || strings.HasPrefix(p, "/v1/devices/") {
			http.NotFound(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// Server is a running shell web server.
type Server struct {
	srv *http.Server
	url string
}

// Start listens on a random loopback port and serves Handler(o) there.
func Start(ctx context.Context, o Options) (*Server, error) {
	ln, err := httpapi.ListenLoopback(ctx, "127.0.0.1:0", false)
	if err != nil {
		return nil, fmt.Errorf("uiserver: listen: %w", err)
	}

	s := &Server{
		srv: &http.Server{Handler: Handler(o), ReadHeaderTimeout: 10 * time.Second},
		url: "http://" + ln.Addr().String(),
	}

	go func() {
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("uiserver: %v", err)
		}
	}()

	return s, nil
}

// URL is the address the window loads.
func (s *Server) URL() string { return s.url }

// Close stops the server; open event streams are closed.
func (s *Server) Close() error {
	if err := s.srv.Close(); err != nil {
		return fmt.Errorf("uiserver: close: %w", err)
	}

	return nil
}
