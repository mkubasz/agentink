package relaybranch

import (
	"strings"
	"testing"
)

func TestCleanSubject(t *testing.T) {
	t.Parallel()

	const key = "AKIAABCDEFGHIJKLMNOP"

	// A sequence inside a key would hide it from the mask and then be gone.
	if got := cleanSubject("  use " + key[:8] + "\x1b[0m" + key[8:] + " \u202eno\nw  "); strings.Contains(got, key) || !strings.HasPrefix(got, "use ") || !strings.HasSuffix(got, " ‹U+202E›no w") {
		t.Errorf("subject = %q", got)
	}

	if got := cleanSubject(strings.Repeat("ż", maxSubject+1)); got != strings.Repeat("ż", maxSubject-1)+"…" {
		t.Errorf("long subject = %q", got)
	}
}
