package recordactivity

import (
	"slices"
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

// TestRecordActivity_MachineEntryComesOnce: a registered machine sends its last entries
// again after a cut. Its numbers tell them, also after a restart of the hub, and
// another epoch counts from the start.
func TestRecordActivity_MachineEntryComesOnce(t *testing.T) {
	t.Parallel()

	store := activitylog.New(t.TempDir())
	h := New(store, Options{})
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	send := func(epoch string, n uint64, text string) {
		t.Helper()

		rec := api.MissionActivity{At: at.Add(time.Duration(len(text)) * time.Minute), Agent: "claude", Kind: api.ActivityPrompt, Text: &api.ClippedText{Text: text}}
		if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: rec, Origin: &api.OriginSeq{Epoch: epoch, N: n}}); err != nil {
			t.Fatal(err)
		}
	}

	wantTexts := func(want ...string) {
		t.Helper()

		recs, err := store.All(mission)
		if err != nil {
			t.Fatal(err)
		}

		got := make([]string, 0, len(recs))
		for _, r := range recs {
			got = append(got, r.Text.Text)
		}

		if !slices.Equal(got, want) {
			t.Fatalf("stored %q, want %q", got, want)
		}
	}

	send("a", 1, "one")
	send("a", 3, "three")
	send("a", 1, "one")
	send("a", 3, "three")
	wantTexts("one", "three")

	h = New(store, Options{})

	send("a", 3, "three")
	send("a", 4, "four")
	send("b", 1, "new spool")
	wantTexts("one", "three", "four", "new spool")

	rec := api.MissionActivity{At: at, Agent: "claude", Kind: api.ActivityPrompt, OriginSeq: &api.OriginSeq{Epoch: "a", N: 9}}
	if _, err := h.Handle(t.Context(), Record{ID: mission, Activity: rec}); err == nil {
		t.Fatal("a hook named a number of its own")
	}
}
