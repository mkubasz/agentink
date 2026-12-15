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
		{"cross-site Sec-Fetch-Site rejected", http.MethodPost, loopHost, "", "cross-site", "application/json", http.StatusForbidden},
		{"cross-origin Origin rejected", http.MethodPost, loopHost, "http://evil.example", "", "application/json", http.StatusForbidden},
		{"different port Origin rejected", http.MethodPost, loopHost, "http://127.0.0.1:9999", "", "application/json", http.StatusForbidden},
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
