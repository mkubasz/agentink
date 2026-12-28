package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func TestCursorStore_RoundTripsAndReplacesAtomically(t *testing.T) {
	t.Parallel()

	cs := newCursorStore(filepath.Join(t.TempDir(), "session", "cursor.json"))

	st, how := cs.load()
	if how != loadMissing || len(st.Projects) != 0 {
		t.Fatalf("a missing file: state = %+v, how = %v", st, how)
	}

	st.ChannelHead = "01JZ8Q0D4W6V3N7M2K9T5R1HXD"
	st.Projects["alpha"] = eventlog.Anchor{ID: "01JZ8Q0D4W6V3N7M2K9T5R1HXC", Offset: 4242}

	if err := cs.save(st); err != nil {
		t.Fatal(err)
	}

	got, how := cs.load()
	if how != loadOK || got.ChannelHead != st.ChannelHead || got.Projects["alpha"] != st.Projects["alpha"] {
		t.Fatalf("round trip: %+v, %v", got, how)
	}

	entries, _ := os.ReadDir(filepath.Dir(cs.path))
	if len(entries) != 1 {
		t.Fatalf("the directory holds %d entries, want only cursor.json", len(entries))
	}
}

func TestCursorStore_AnythingUnreadableMeansRescan(t *testing.T) {
	t.Parallel()

	for name, content := range map[string]string{
		"truncated":     `{"version":1,"channel_head":"01JZ8Q0D4W6V3N7M2`,
		"empty":         ``,
		"not json":      `garbage`,
		"wrong version": `{"version":99,"projects":{"alpha":{"id":"x"}}}`,
		"zero version":  `{"projects":{"alpha":{"id":"x"}}}`,
		"bad project":   `{"version":1,"projects":{"../x":{"id":"x"}}}`,
		"negative off":  `{"version":1,"projects":{"alpha":{"id":"x","offset":-5}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cs := newCursorStore(filepath.Join(t.TempDir(), "cursor.json"))
			if err := os.WriteFile(cs.path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			st, how := cs.load()
			if how != loadRescan || len(st.Projects) != 0 || st.ChannelHead != "" {
				t.Fatalf("state = %+v, how = %v: an unreadable cursor must mean rescan from the start", st, how)
			}
		})
	}
}

func TestCursorStore_ALeftoverTempFileDoesNotMatter(t *testing.T) {
	t.Parallel()

	cs := newCursorStore(filepath.Join(t.TempDir(), "cursor.json"))
	if err := cs.save(cursorState{Version: cursorVersion, Projects: map[string]eventlog.Anchor{"alpha": {ID: "A"}}}); err != nil {
		t.Fatal(err)
	}

	// A crash in the middle of a later save leaves a half-written temp file next to the good one.
	if err := os.WriteFile(filepath.Join(filepath.Dir(cs.path), ".tmp-123"), []byte(`{"version":1,"proj`), 0o600); err != nil {
		t.Fatal(err)
	}

	st, how := cs.load()
	if how != loadOK || st.Projects["alpha"].ID != "A" {
		t.Fatalf("state = %+v, how = %v", st, how)
	}
}
