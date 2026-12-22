package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestPlainText(t *testing.T) {
	t.Parallel()

	serve := func(h http.HandlerFunc) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		httpapi.RecoverPanic(slog.New(slog.DiscardHandler), httpapi.PlainText(h)).
			ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

		return rec
	}

	rec := serve(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "99")
		httpapi.WriteJSON(w, http.StatusConflict, api.Error{Error: "\x1b[31mno\u202e"})
	})
	if got := rec.Body.String(); rec.Code != http.StatusConflict || got != `{"error":"no‹U+202E›"}`+"\n" ||
		!strings.HasSuffix(rec.Header().Get("Content-Type"), "/json") || rec.Header().Get("Content-Length") != "" {
		t.Errorf("%d %q %v", rec.Code, got, rec.Header())
	}

	rec = serve(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `["a\u001b[`)
		_, _ = io.WriteString(w, `1mb"]`)
	})
	if rec.Code != http.StatusOK || rec.Body.String() != `["ab"]` {
		t.Errorf("without a status: %d %q", rec.Code, rec.Body)
	}

	// As with net/http, the first status counts, and a body begins with one.
	for _, begin := range []func(http.ResponseWriter){
		func(w http.ResponseWriter) { w.WriteHeader(http.StatusAccepted) },
		func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{}`) },
	} {
		want := httptest.NewRecorder()
		begin(want)

		rec = serve(func(w http.ResponseWriter, _ *http.Request) {
			begin(w)
			w.WriteHeader(http.StatusTeapot)
		})
		if rec.Code != want.Code {
			t.Errorf("a second status: %d, want %d", rec.Code, want.Code)
		}
	}

	rec = serve(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"half":`)

		panic("broke")
	})
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("a panic answers %d %q", rec.Code, rec.Body)
	}
}
