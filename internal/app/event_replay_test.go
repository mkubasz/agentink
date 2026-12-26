package app_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
)

var replayProbes = []string{"/v1/inbox?status=all", "/v1/hosts", "/v1/projects", "/v1/missions"}

// seedReplayLogs copies the fixture logs (real event shapes, no
// schema_version) into dir; rewrite may alter every line.
func seedReplayLogs(t *testing.T, dir string, rewrite func(string) string) {
	t.Helper()

	files, err := filepath.Glob(filepath.Join("testdata", "replay", "*.events.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("fixture logs: %v (%d)", err, len(files))
	}

	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // fixture path from Glob
		if err != nil {
			t.Fatal(err)
		}

		project := strings.TrimSuffix(filepath.Base(f), ".events.jsonl")
		target := filepath.Join(dir, "projects", project)

		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(target, "events.jsonl"), []byte(rewrite(string(raw))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// replaySnapshot starts the hub on dir and returns what its read routes say.
func replaySnapshot(t *testing.T, dir string) string {
	t.Helper()

	a, err := app.New(config.Config{DataDir: dir, RenderOff: true}, "test", nil)
	if err != nil {
		t.Fatalf("app.New on replayed log: %v", err)
	}

	t.Cleanup(func() { _ = a.Close() })

	var out bytes.Buffer

	for _, p := range replayProbes {
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", p, rec.Code, rec.Body.String())
		}

		out.WriteString("GET " + p + "\n" + rec.Body.String() + "\n")
	}

	return out.String()
}

// Gate row (INK-53): replaying an old log that has no schema_version gives the
// projections it always gave; explicit v1 lines are the same thing.
func TestApp_ReplayOfUnversionedLogKeepsProjections(t *testing.T) {
	t.Parallel()

	plain := t.TempDir()
	seedReplayLogs(t, plain, func(s string) string { return s })

	got := replaySnapshot(t, plain)

	golden := filepath.Join("testdata", "replay", "projections.golden")
	if os.Getenv("UPDATE_EVENT_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(golden) //nolint:gosec // fixed fixture path
	if err != nil {
		t.Fatalf("read %s (UPDATE_EVENT_GOLDEN=1 creates it): %v", golden, err)
	}

	if got != string(want) {
		t.Fatalf("projections after replay changed:\n--- want\n%s\n--- got\n%s", want, got)
	}

	explicit := t.TempDir()
	seedReplayLogs(t, explicit, func(s string) string { return strings.ReplaceAll(s, `"rev":`, `"schema_version":1,"rev":`) })

	if v1 := replaySnapshot(t, explicit); v1 != got {
		t.Fatalf("explicit schema_version 1 replays differently:\n%s", v1)
	}
}
