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

func TestMiddleware_LogAccessClassifiesSSEAsDebugAccessStream(t *testing.T) {
	t.Parallel()

	var infoBuf, debugBuf bytes.Buffer

	infoLogger := slog.New(slog.NewJSONHandler(&infoBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	debugLogger := slog.New(slog.NewJSONHandler(&debugBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/missions/{id}/activity/stream", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(": connected\n\n"))
	})

	req1 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/missions/M1/activity/stream", nil)
	httpapi.LogAccess(infoLogger, mux).ServeHTTP(httptest.NewRecorder(), req1)

	if infoBuf.Len() != 0 {
		t.Fatalf("expected SSE stream not to log at INFO, got %s", infoBuf.String())
	}

	req2 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/missions/M1/activity/stream", nil)
	httpapi.LogAccess(debugLogger, mux).ServeHTTP(httptest.NewRecorder(), req2)

	var entry map[string]any
	if err := json.Unmarshal(debugBuf.Bytes(), &entry); err != nil {
		t.Fatalf("unmarshal debug access_stream log: %v (%s)", err, debugBuf.String())
	}

	if entry["msg"] != "access_stream" {
		t.Fatalf("msg = %v, want access_stream", entry["msg"])
	}

	respMap, _ := entry["response"].(map[string]any)
	if _, hasTTFB := respMap["ttfb_ms"]; !hasTTFB {
		t.Fatalf("missing ttfb_ms in %+v", respMap)
	}

	if _, hasStreamDur := respMap["stream_duration_ms"]; !hasStreamDur {
		t.Fatalf("missing stream_duration_ms in %+v", respMap)
	}

	if _, hasDur := respMap["duration_ms"]; hasDur {
		t.Fatalf("SSE log should use stream_duration_ms instead of duration_ms: %+v", respMap)
	}
}

func TestMiddleware_WrappersKeepTheHijackerForAnUpgrade(t *testing.T) {
	t.Parallel()

	var hijackable bool

	h := httpapi.RecoverPanic(nil, httpapi.LogAccess(nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, hijackable = w.(http.Hijacker)
	})))

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if !hijackable {
		t.Fatal("the wrapped ResponseWriter is not an http.Hijacker, so a WebSocket upgrade cannot pass through")
	}
}
