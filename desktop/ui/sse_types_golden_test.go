package ui_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var quoted = regexp.MustCompile(`'([A-Za-z_]+)'`)

// listed returns the quoted names of the JS array that follows marker.
func listed(t *testing.T, path, marker string) string {
	t.Helper()

	raw, err := os.ReadFile(path) //nolint:gosec // fixed asset path in a test
	if err != nil {
		t.Fatal(err)
	}

	src := string(raw)

	start := strings.Index(src, marker)
	if start < 0 {
		t.Fatalf("%s: %q not found", path, marker)
	}

	end := strings.Index(src[start:], "]")
	if end < 0 {
		t.Fatalf("%s: array after %q not closed", path, marker)
	}

	var names []string
	for _, m := range quoted.FindAllStringSubmatch(src[start:start+end], -1) {
		names = append(names, m[1])
	}

	return strings.Join(names, "\n")
}

// TestSSETypes_Golden pins the hub event types the browser listens to: both
// lists must match each other and the golden file, so a module move cannot
// drop or rename a type unseen (INK-53 phase 0).
func TestSSETypes_Golden(t *testing.T) {
	t.Parallel()

	worker := listed(t, "assets/core/sse-worker.js", "const EVENT_TYPES = [")
	realtime := listed(t, "assets/core/realtime.js", "export const DEFAULT_HUB_EVENTS = [")

	if worker != realtime {
		t.Errorf("sse-worker.js EVENT_TYPES and realtime.js DEFAULT_HUB_EVENTS differ:\n%s\n---\n%s", worker, realtime)
	}

	want, err := os.ReadFile("testdata/sse-types.golden")
	if err != nil {
		t.Fatal(err)
	}

	if strings.TrimSpace(string(want)) != worker {
		t.Errorf("SSE type list changed (INK-53 keeps the stream identical); update testdata/sse-types.golden on purpose:\n%s", worker)
	}
}
