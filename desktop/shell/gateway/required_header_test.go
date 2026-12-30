package gateway_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
)

const requiredHeader = "X-Checked-By"

// askChecked sends a request as a vendor does that checked the visitor; checked "" is one that did not.
func askChecked(t *testing.T, h http.Handler, method, host, path, checked string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()

	r := httptest.NewRequestWithContext(t.Context(), method, "https://"+host+path, strings.NewReader(tokenForm(goodToken)))
	r.Header.Set("Content-Type", formType)
	r.Header.Set("Origin", "https://"+host)

	if checked != "" {
		r.Header.Set(requiredHeader, checked)
	}

	if cookie != nil {
		r.AddCookie(cookie)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	return rec
}

// TestGateway_RefusesWithoutTheRequiredHeader: when nothing checked the visitor, not even the sign-in
// page is served, on any host name, with or without a session (ADR 0079, point 9).
func TestGateway_RefusesWithoutTheRequiredHeader(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer

	hub, _, last := fakeHub(t)
	h := newGateway(t, hub, func(o *gateway.Options) {
		o.RequireHeader = requiredHeader
		o.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	})

	in := askChecked(t, h, http.MethodPost, publicHost, loginPath, "someone", nil)
	if cs := in.Result().Cookies(); in.Code != http.StatusSeeOther || len(cs) != 1 {
		t.Fatalf("a checked sign-in = %d", in.Code)
	}

	c := in.Result().Cookies()[0]

	for _, tc := range []struct {
		method, host, path string
		checked            int // the answer with the header
	}{
		{http.MethodGet, publicHost, loginPath, http.StatusOK},
		{http.MethodGet, publicHost, "/login.css", http.StatusOK},
		{http.MethodGet, publicHost, "/", http.StatusOK},
		{http.MethodGet, publicHost, "/assets/app.js", http.StatusOK},
		{http.MethodGet, publicHost, statusPath, http.StatusOK},
		{http.MethodGet, publicHost, "/healthz/live", http.StatusOK},
		{http.MethodGet, "127.0.0.1:8091", loginPath, http.StatusOK},
		{http.MethodPost, publicHost, loginPath, http.StatusSeeOther}, // ends the session in c, so it is last
	} {
		last.Store(nil)

		rec := askChecked(t, h, tc.method, tc.host, tc.path, "", c)
		if rec.Code != http.StatusForbidden || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s%s without the header = %d, Cache-Control %q", tc.method, tc.host, tc.path, rec.Code, rec.Header().Get("Cache-Control"))
		}

		// A stranger reads this page.
		if body := rec.Body.String(); !strings.Contains(body, "terminal of agentink-web") || strings.Contains(body, requiredHeader) {
			t.Errorf("%s: the refusal says %q", tc.path, body)
		}

		if last.Load() != nil {
			t.Errorf("%s reached the hub without the header", tc.path)
		}

		if rec := askChecked(t, h, tc.method, tc.host, tc.path, "someone", c); rec.Code != tc.checked {
			t.Errorf("%s %s%s with the header = %d, want %d", tc.method, tc.host, tc.path, rec.Code, tc.checked)
		}
	}

	for _, want := range []string{"header=" + requiredHeader, "response.status=403"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log has no %q, so nobody finds the reason", want)
		}
	}
}
