package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// The devices of the hub project live in the instance's log, not in a profile's (INK-69 H2c):
// adding and revoking survive a restart, and the profile log never holds them.
func TestApp_DevicesLiveInTheInstanceLogAndSurviveRestart(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()

	a, err := app.New(config.Config{DataDir: dataDir}, "test", nil)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	for _, name := range []string{"kept", "gone"} {
		if rec := doAppReq(t, a.Handler(), http.MethodPost, "/v1/devices", []byte(`{"name":"`+name+`","kind":"client"}`)); rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("POST /v1/devices %s = %d: %s", name, rec.Code, rec.Body.String())
		}
	}

	if rec := doAppReq(t, a.Handler(), http.MethodDelete, "/v1/devices/gone", nil); rec.Code >= 300 {
		t.Fatalf("DELETE /v1/devices/gone = %d: %s", rec.Code, rec.Body.String())
	}

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	instanceLog := filepath.Join(dataDir, "instance", "projects", "hub", "events.jsonl")

	raw, err := os.ReadFile(instanceLog) //nolint:gosec // a temp dir
	if err != nil {
		t.Fatalf("the instance log was not written: %v", err)
	}

	if !strings.Contains(string(raw), "kept") {
		t.Fatalf("instance log lacks the device: %s", raw)
	}

	if _, err := os.Stat(filepath.Join(dataDir, "projects", "hub", "events.jsonl")); err == nil {
		raw, _ := os.ReadFile(filepath.Join(dataDir, "projects", "hub", "events.jsonl")) //nolint:gosec // a temp dir
		if strings.Contains(string(raw), "device") {
			t.Fatalf("device events leaked into the profile log: %s", raw)
		}
	}

	b, err := app.New(config.Config{DataDir: dataDir}, "test", nil)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}

	t.Cleanup(func() { _ = b.Close() })

	rec := doAppReq(t, b.Handler(), http.MethodGet, "/v1/devices", nil)
	if !strings.Contains(rec.Body.String(), "kept") {
		t.Fatalf("the added device is gone after restart: %s", rec.Body.String())
	}

	if strings.Contains(rec.Body.String(), `"gone"`) && !strings.Contains(rec.Body.String(), "revoked") {
		t.Fatalf("the revoked device is active again after restart: %s", rec.Body.String())
	}
}
