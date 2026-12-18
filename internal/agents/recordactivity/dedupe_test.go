package recordactivity

import (
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// TestHandleDropsDuplicateHookDelivery: a hook installed globally and also
// injected at launch delivers each event twice, milliseconds apart (INK-15).
// The hub keeps one; a later repeat outside the window, or a record that
// differs, is kept.
func TestHandleDropsDuplicateHookDelivery(t *testing.T) {
	t.Parallel()

	h := New(activitylog.New(t.TempDir()), Options{})
	at := time.Date(2026, 12, 18, 20, 39, 12, 0, time.UTC)

	rec := func(kind, callID, text string, d time.Duration) api.MissionActivity {
		r := api.MissionActivity{At: at.Add(d), Agent: "pi", AgentSessionID: "s1", Kind: kind, ToolCallID: callID}
		if text != "" {
			r.Text = &api.ClippedText{Text: text}
		}

		return r
	}

	steps := []struct {
		rec  api.MissionActivity
		seq  int64
		name string
	}{
		{rec(api.ActivityPrompt, "", "hello", 0), 1, "first prompt"},
		{rec(api.ActivityPrompt, "", "hello", 5*time.Millisecond), 1, "duplicate prompt"},
		{rec(api.ActivityToolStart, "t1", "", 10*time.Millisecond), 2, "tool start"},
		{rec(api.ActivityToolStart, "t2", "", 11*time.Millisecond), 3, "other tool start"},
		{rec(api.ActivityToolStart, "t1", "", 12*time.Millisecond), 2, "interleaved duplicate"},
		{rec(api.ActivityPrompt, "", "hello", 10*time.Second), 4, "same prompt later"},
	}

	for _, s := range steps {
		got, err := h.Handle(t.Context(), Record{ID: mission, Activity: s.rec})
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}

		if got.Seq != s.seq {
			t.Fatalf("%s: seq %d, want %d", s.name, got.Seq, s.seq)
		}
	}

	page, err := h.HandleRead(t.Context(), Read{ID: mission})
	if err != nil {
		t.Fatal(err)
	}

	if len(page.Records) != 4 {
		t.Fatalf("stored %d records, want 4", len(page.Records))
	}
}
