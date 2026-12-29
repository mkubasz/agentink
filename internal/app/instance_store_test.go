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

func readLog(t *testing.T, path string) string {
	t.Helper()

	raw, err := os.ReadFile(path) //nolint:gosec // a temp dir
	if err != nil {
		return ""
	}

	return string(raw)
}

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
		if rec := doAppReq(t, a.Handler(), http.MethodPost, "/v1/devices", []byte(`{"name":"`+name+`","kind":"client"}`)); rec.Code >= 300 {
			t.Fatalf("POST /v1/devices %s = %d: %s", name, rec.Code, rec.Body.String())
		}
	}

	if rec := doAppReq(t, a.Handler(), http.MethodDelete, "/v1/devices/gone", nil); rec.Code >= 300 {
		t.Fatalf("DELETE /v1/devices/gone = %d: %s", rec.Code, rec.Body.String())
	}

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if log := readLog(t, filepath.Join(dataDir, "instance", "projects", "hub", "events.jsonl")); !strings.Contains(log, "kept") {
		t.Fatalf("instance log lacks the device: %q", log)
	}

	if log := readLog(t, filepath.Join(dataDir, "projects", "hub", "events.jsonl")); strings.Contains(log, "device") {
		t.Fatalf("device events leaked into the profile log: %s", log)
	}

	b, err := app.New(config.Config{DataDir: dataDir}, "test", nil)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}

	t.Cleanup(func() { _ = b.Close() })

	body := doAppReq(t, b.Handler(), http.MethodGet, "/v1/devices", nil).Body.String()
	if !strings.Contains(body, "kept") || !strings.Contains(body, "revoked_at") {
		t.Fatalf("after a restart the devices must show the added one and the revoked one: %s", body)
	}
}
