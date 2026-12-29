package domain_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/worlds/domain"
)

func TestKnownWorlds(t *testing.T) {
	t.Parallel()

	want := []string{domain.WorldForest, domain.WorldEdo, domain.WorldRome}
	got := domain.Known()

	if len(got) != len(want) {
		t.Fatalf("Known() = %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Known()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()

	cases := []struct{ in, want string }{
		{"rome", domain.WorldRome},
		{" Rome ", domain.WorldRome},
		{"rzym", domain.WorldRome},
		{"ancient-rome", domain.WorldRome},
		{domain.WorldEdo, domain.WorldEdo},
		{"japan", domain.WorldEdo},
		{"sengoku", domain.WorldEdo},
		{"", domain.WorldForest},
		{"herbarium", domain.WorldForest},
	}
	for _, c := range cases {
		if got, ok := domain.Normalize(c.in); !ok || got != c.want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}

	if _, ok := domain.Normalize("atlantis"); ok {
		t.Error("an unknown world must be refused")
	}
}

func TestSelection_DefaultsToRomeAndFollowsEvents(t *testing.T) {
	t.Parallel()

	sel := domain.NewSelection()
	if sel.Current().World != "rome" {
		t.Fatalf("default = %q, want rome", sel.Current().World)
	}

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ev := eventlog.Envelope{ID: "e1", Type: domain.EventWorldSelected, At: at, Data: []byte(`{"world":"edo"}`)}

	if err := sel.Apply(context.Background(), ev); err != nil {
		t.Fatal(err)
	}

	cur := sel.Current()
	if cur.World != domain.WorldEdo || !cur.SelectedAt.Equal(at) {
		t.Fatalf("after event: %+v", cur)
	}

	// Replaying the same event is idempotent.
	if err := sel.Apply(context.Background(), ev); err != nil || sel.Current().World != domain.WorldEdo {
		t.Fatalf("replay: %v %+v", err, sel.Current())
	}

	// A corrupt or unknown event never changes the active world.
	bad := eventlog.Envelope{ID: "e2", Type: domain.EventWorldSelected, At: at, Data: []byte(`{"world":"atlantis"}`)}
	if err := sel.Apply(context.Background(), bad); err == nil || sel.Current().World != domain.WorldEdo {
		t.Fatalf("unknown world accepted: err=%v cur=%+v", err, sel.Current())
	}
}

func TestSelection_SeedYieldsToEvents(t *testing.T) {
	t.Parallel()

	s := domain.NewSelection()
	s.Seed("forest")

	if got := s.Current().World; got != domain.WorldForest {
		t.Fatalf("seed: %q", got)
	}

	s.Seed("atlantis") // unknown: ignored
	s.Seed("")

	if got := s.Current().World; got != domain.WorldForest {
		t.Fatalf("a bad seed changed the world to %q", got)
	}

	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := s.Apply(t.Context(), eventlog.Envelope{Type: domain.EventWorldSelected, At: at, Data: []byte(`{"world":"edo"}`)}); err != nil {
		t.Fatal(err)
	}

	s.Seed("rome") // after an event the seed must not win

	if got := s.Current().World; got != domain.WorldEdo {
		t.Fatalf("the seed overrode a selection: %q", got)
	}
}
