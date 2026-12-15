package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestHealthHandler_LiveReadyFailureAndBoundedInFlightTimeout(t *testing.T) {
	t.Parallel()

	// 1. Live always returns 200 ok; Ready returns 200 when all checks pass.
	hOK := httpapi.NewHealthHandler([]httpapi.DependencyCheck{
		{Name: "eventlog", Check: func(context.Context) error { return nil }},
		{Name: "duckdb", Check: func(context.Context) error { return nil }},
	}, nil)

	recLive := httptest.NewRecorder()
	hOK.HandleLive(recLive, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz/live", nil))

	if recLive.Code != http.StatusOK {
		t.Fatalf("live code = %d, want 200", recLive.Code)
	}

	recReady := httptest.NewRecorder()
	hOK.HandleReady(recReady, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz/ready", nil))

	if recReady.Code != http.StatusOK {
		t.Fatalf("ready code = %d, want 200", recReady.Code)
	}

	// 2. Failing dependency -> 503 with disconnected status.
	hFail := httpapi.NewHealthHandler([]httpapi.DependencyCheck{
		{Name: "duckdb", Check: func(context.Context) error { return errors.New("db closed") }},
	}, nil)

	recFail := httptest.NewRecorder()
	hFail.HandleReady(recFail, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz/ready", nil))

	var body httpapi.ReadyResponse
	if err := json.Unmarshal(recFail.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if recFail.Code != http.StatusServiceUnavailable || body.Status != "not_ready" || body.Dependencies[0].Status != "disconnected" {
		t.Fatalf("fail ready = (%d, %+v)", recFail.Code, body)
	}

	// 3. Slow dependency respects timeout and inFlight semaphore caps concurrent executions at 1.
	release := make(chan struct{})
	defer close(release)

	var concurrent atomic.Int32

	hSlow := httpapi.NewHealthHandler([]httpapi.DependencyCheck{
		{Name: "slow", Check: func(context.Context) error {
			concurrent.Add(1)
			<-release

			return nil
		}},
	}, nil, httpapi.WithHealthTimeouts(30*time.Millisecond, 40*time.Millisecond))

	for range 2 {
		recSlow := httptest.NewRecorder()
		hSlow.HandleReady(recSlow, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz/ready", nil))

		if recSlow.Code != http.StatusServiceUnavailable {
			t.Fatalf("slow ready code = %d, want 503", recSlow.Code)
		}
	}

	if got := concurrent.Load(); got != 1 {
		t.Fatalf("inFlight semaphore did not cap concurrent checks: got %d, want 1", got)
	}
}
