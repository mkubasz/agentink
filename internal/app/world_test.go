package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
)

func TestApp_WorldSelectionPersistsAcrossRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	if rec := doAppReq(t, a.Handler(), http.MethodGet, "/v1/world", nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"world":"forest"`) {
		t.Fatalf("fresh hub must start in forest: %d %s", rec.Code, rec.Body.String())
	}

	if rec := doAppReq(t, a.Handler(), http.MethodPut, "/v1/world", []byte(`{"world":"rome"}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT /v1/world = %d: %s", rec.Code, rec.Body.String())
	}

	if rec := doAppReq(t, a.Handler(), http.MethodPut, "/v1/world", []byte(`{"world":"atlantis"}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown world must be refused, got %d", rec.Code)
	}

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	b, err := app.New(config.Config{DataDir: dataDir}, "test", nil)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}

	t.Cleanup(func() { _ = b.Close() })

	if rec := doAppReq(t, b.Handler(), http.MethodGet, "/v1/world", nil); !strings.Contains(rec.Body.String(), `"world":"rome"`) {
		t.Fatalf("world was not restored after restart: %s", rec.Body.String())
	}
}
