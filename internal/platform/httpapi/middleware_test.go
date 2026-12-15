package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestMiddleware_RecoverPanicLogsStackAndReturns500JSON(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/boom", func(http.ResponseWriter, *http.Request) {
		panic("boom-secret-check")
	})

	h := httpapi.RecoverPanic(logger, mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/boom", nil)

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}

	if !strings.Contains(rec.Body.String(), "internal server error") {
		t.Fatalf("body = %q, want internal server error JSON", rec.Body.String())
	}

	if !strings.Contains(logBuf.String(), "http handler panicked") || !strings.Contains(logBuf.String(), "boom-secret-check") {
		t.Fatalf("expected panic log with stack, got %q", logBuf.String())
	}
}

func TestMiddleware_LogAccessNormalizesPatternHidesQueryAndPreservesFlusher(t *testing.T) {
	t.Parallel()

	var logBuf bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	flushed := false

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/items/{id}", func(w http.ResponseWriter, _ *http.Request) {
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()

			flushed = true
		}

		httpapi.WriteJSON(w, http.StatusCreated, map[string]string{"ok": "1"})
	})

	h := httpapi.LogAccess(logger, mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/items/42?token=SUPER_SECRET", nil)

	h.ServeHTTP(rec, req)

	if !flushed {
		t.Fatal("LogAccess wrapper broke http.Flusher (needed by SSE)")
	}

	var entry map[string]any
	if err := json.Unmarshal(logBuf.Bytes(), &entry); err != nil {
		t.Fatalf("unmarshal access log: %v (%s)", err, logBuf.String())
	}

	if strings.Contains(logBuf.String(), "SUPER_SECRET") {
		t.Fatalf("query string leaked into access log: %s", logBuf.String())
	}

	reqMap, _ := entry["request"].(map[string]any)
	respMap, _ := entry["response"].(map[string]any)

	if reqMap["path"] != "/v1/items/{id}" || respMap["status"] != float64(http.StatusCreated) {
		t.Fatalf("unexpected access log fields: %+v", entry)
	}
}
