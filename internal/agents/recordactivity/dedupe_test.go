package recordactivity

import (
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestRecentRecordsLimitAndExpiry(t *testing.T) {
	t.Parallel()

	var h Handler

	stripe := stripeOf(mission)
	at := time.Unix(100, 0)
	r := api.MissionActivity{MissionID: mission, At: at}

	for i := range dedupeKeep + 1 {
		r.Seq = int64(i + 1)
		h.remember(stripe, r, uint64(i))
	}

	rs := h.recent[stripe][mission]
	if len(rs) != dedupeKeep || rs[0].seq != 2 {
		t.Fatalf("expected the newest %d records, got %v", dedupeKeep, rs)
	}

	r.At = at.Add(dedupeWindow)
	h.remember(stripe, api.MissionActivity{MissionID: "active", At: r.At}, 1)

	if seq, ok := h.duplicateOf(stripe, r, 1); !ok || seq != 2 {
		t.Fatal("record expired at the inclusive window boundary")
	}

	r.At = r.At.Add(time.Nanosecond)
	if _, ok := h.duplicateOf(stripe, r, 1); ok {
		t.Fatal("duplicate outside the window")
	}

	h.remember(stripe, api.MissionActivity{MissionID: "next", At: r.At}, 2)

	m := h.recent[stripe]
	if len(m) != 2 || m[mission] != nil || m["active"] == nil || m["next"] == nil {
		t.Fatalf("unexpected stripe after expiry: %v", m)
	}
}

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
