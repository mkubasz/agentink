package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestApp_HealthzProbesAndIdempotentClose(t *testing.T) {
	t.Parallel()

	a, err := app.New(config.Config{DataDir: t.TempDir(), RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	ctx := context.Background()

	// Both Unix Handler and TCP WebHandler expose /healthz/live and /healthz/ready.
	recLive := httptest.NewRecorder()
	a.Handler().ServeHTTP(recLive, httptest.NewRequestWithContext(ctx, http.MethodGet, "/healthz/live", nil))

	if recLive.Code != http.StatusOK {
		t.Fatalf("GET /healthz/live = %d, want 200", recLive.Code)
	}

	recReady := httptest.NewRecorder()
	reqReady := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://"+config.DefaultHTTPListen+"/healthz/ready", nil)
	reqReady.Host = config.DefaultHTTPListen
	a.WebHandler().ServeHTTP(recReady, reqReady)

	var ready httpapi.ReadyResponse
	if err := json.Unmarshal(recReady.Body.Bytes(), &ready); err != nil {
		t.Fatalf("decode /healthz/ready: %v", err)
	}

	if recReady.Code != http.StatusOK || ready.Status != "ready" || len(ready.Dependencies) != 2 {
		t.Fatalf("ready before close = (%d, %+v)", recReady.Code, ready)
	}

	// Close is idempotent via sync.Once.
	if err := a.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	if err := a.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	// After Close, DuckDB Ping fails -> /healthz/ready reports 503 not_ready.
	recAfter := httptest.NewRecorder()
	a.Handler().ServeHTTP(recAfter, httptest.NewRequestWithContext(ctx, http.MethodGet, "/healthz/ready", nil))

	if recAfter.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready after close = %d, want 503", recAfter.Code)
	}
}
