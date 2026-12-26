package app_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// A log with an event from a newer binary stops the hub at start, with a
// typed error, and the file is not touched (ADR 0053).
func TestApp_RefusesFutureSchemaVersionAndLeavesLogUntouched(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	logDir := filepath.Join(dir, "projects", "demo")

	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatal(err)
	}

	line := `{"id":"01JABCDEFGHJKMNPQRSTVWXYZ0","type":"SpecChanged","at":"2026-12-01T10:00:00.000Z","project":"demo","subject":"spec/INK-1","rev":1,"schema_version":9}` + "\n"
	path := filepath.Join(logDir, "events.jsonl")

	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	a, err := app.New(config.Config{DataDir: dir, RenderOff: true}, "test", nil)
	if err == nil {
		_ = a.Close()

		t.Fatal("app.New accepted a log from a newer binary")
	}

	var ve *eventlog.VersionError
	if !errors.Is(err, eventlog.ErrUnknownVersion) || !errors.As(err, &ve) || ve.Version != 9 {
		t.Fatalf("err = %v", err)
	}

	got, rerr := os.ReadFile(path) //nolint:gosec // test-owned temp path
	if rerr != nil || !bytes.Equal(got, []byte(line)) {
		t.Fatalf("log changed: %q, %v", got, rerr)
	}
}
