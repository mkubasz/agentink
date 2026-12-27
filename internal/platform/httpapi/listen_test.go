package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const jsonType = "application/json"

func TestListenLoopback_RefusesNonLoopbackByDefault(t *testing.T) {
	t.Parallel()

	if _, err := httpapi.ListenLoopback(context.Background(), "0.0.0.0:0", false); !errors.Is(err, httpapi.ErrNonLoopback) {
		t.Fatalf("0.0.0.0 err = %v, want ErrNonLoopback", err)
	}

	if _, err := httpapi.ListenLoopback(context.Background(), "192.168.1.5:8090", false); !errors.Is(err, httpapi.ErrNonLoopback) {
		t.Fatalf("lan ip err = %v, want ErrNonLoopback", err)
	}

	ln, err := httpapi.ListenLoopback(context.Background(), "127.0.0.1:0", false)
	if err != nil {
		t.Fatalf("127.0.0.1:0 err = %v", err)
	}

	_ = ln.Close()
}

func TestLoopbackGuard_EnforcesHostOriginAndJSON(t *testing.T) {
	t.Parallel()

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	guarded := httpapi.LoopbackGuard(okHandler)

	const loopHost = "127.0.0.1:8090"

	cases := []struct {
		name        string
		method      string
		host        string
		origin      string
		fetchSite   string
		contentType string
		want        int
	}{
		{"valid GET", http.MethodGet, loopHost, "", "", "", http.StatusOK},
		{"valid localhost POST JSON", http.MethodPost, "localhost:8090", "http://localhost:8090", "same-origin", "application/json; charset=utf-8", http.StatusOK},
		{"DNS rebinding Host rejected", http.MethodGet, "evil.example:8090", "", "", "", http.StatusForbidden},
		{"cross-site Sec-Fetch-Site rejected", http.MethodPost, loopHost, "", "cross-site", jsonType, http.StatusForbidden},
		{"cross-origin Origin rejected", http.MethodPost, loopHost, "http://evil.example", "", jsonType, http.StatusForbidden},
		{"different port Origin rejected", http.MethodPost, loopHost, "http://127.0.0.1:9999", "", jsonType, http.StatusForbidden},
		{"non-JSON POST rejected", http.MethodPost, loopHost, "http://" + loopHost, "same-origin", "text/plain", http.StatusUnsupportedMediaType},
		{"missing Content-Type POST rejected", http.MethodPost, loopHost, "", "", "", http.StatusUnsupportedMediaType},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(context.Background(), tc.method, "http://"+tc.host+"/v1/questions", strings.NewReader(`{}`))
			req.Host = tc.host

			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}

			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}

			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}

			rec := httptest.NewRecorder()
			guarded.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestLocalLaunchGuard_RefusesAllowAnyAndNonLoopbackPeer(t *testing.T) {
	t.Parallel()

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cases := []struct {
		name       string
		allowAny   bool
		remoteAddr string
		want       int
	}{
		{"loopback ipv4 allowed", false, "127.0.0.1:54321", http.StatusOK},
		{"loopback ipv6 allowed", false, "[::1]:54321", http.StatusOK},
		{"http-allow-any refused even on loopback", true, "127.0.0.1:54321", http.StatusForbidden},
		{"non-loopback peer refused", false, "192.0.2.1:1234", http.StatusForbidden},
		{"malformed remote addr refused", false, "not-an-addr", http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://127.0.0.1:8090/v1/projects/demo/missions", strings.NewReader(`{}`))
			req.RemoteAddr = tc.remoteAddr

			rec := httptest.NewRecorder()
			httpapi.LocalLaunchGuard(tc.allowAny, okHandler).ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestHostGuard_AllowsConfiguredHostsOnly(t *testing.T) {
	t.Parallel()

	const allowedHost = "agentink.example.com"

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	guarded := httpapi.HostGuard([]string{allowedHost, "Panel.Example.Com:8443"}, okHandler)

	cases := []struct {
		name        string
		method      string
		host        string
		origin      string
		fetchSite   string
		contentType string
		want        int
	}{
		{"configured host", http.MethodGet, allowedHost, "", "", "", http.StatusOK},
		{"configured host with port", http.MethodGet, "agentink.example.com:8443", "", "", "", http.StatusOK},
		{"host entry is case-insensitive", http.MethodGet, "panel.example.com:8443", "", "", "", http.StatusOK},
		{"loopback still allowed", http.MethodGet, "127.0.0.1:8090", "", "", "", http.StatusOK},
		{"unlisted host refused", http.MethodGet, "evil.example.com", "", "", "", http.StatusForbidden},
		{"suffix of a listed host refused", http.MethodGet, "xagentink.example.com", "", "", "", http.StatusForbidden},
		{"same-origin POST on configured host", http.MethodPost, allowedHost, "https://" + allowedHost, "same-origin", jsonType, http.StatusOK},
		{"POST from other origin refused", http.MethodPost, allowedHost, "https://evil.example.com", "", jsonType, http.StatusForbidden},
		{"POST origin must match Host", http.MethodPost, allowedHost, "https://panel.example.com:8443", "", jsonType, http.StatusForbidden},
		{"cross-site fetch refused", http.MethodPost, allowedHost, "", "cross-site", jsonType, http.StatusForbidden},
		{"POST without JSON refused", http.MethodPost, allowedHost, "", "", "text/plain", http.StatusUnsupportedMediaType},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(context.Background(), tc.method, "http://"+tc.host+"/v1/x", nil)
			req.Host = tc.host

			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}

			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}

			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}

			rec := httptest.NewRecorder()
			guarded.ServeHTTP(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestLocalLaunchGuard_AcceptsOnlyMarkedUnixSocketPeers(t *testing.T) {
	t.Parallel()

	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

	do := func(h http.Handler, remote string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/missions", nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		return rec.Code
	}

	// A Unix socket peer has no host:port address; only the marked listener may pass.
	if got := do(httpapi.LocalLaunchGuard(false, ok), "@"); got != http.StatusForbidden {
		t.Fatalf("unmarked unix peer = %d, want 403", got)
	}

	marked := httpapi.MarkLocalSocket(httpapi.LocalLaunchGuard(false, ok))
	if got := do(marked, "@"); got != http.StatusNoContent {
		t.Fatalf("marked unix peer = %d, want 204", got)
	}

	// The mark is the listener's, not the request's: --http-allow-any still refuses TCP peers.
	if got := do(httpapi.LocalLaunchGuard(true, ok), "127.0.0.1:5555"); got != http.StatusForbidden {
		t.Fatalf("tcp peer with allow-any = %d, want 403", got)
	}
}
