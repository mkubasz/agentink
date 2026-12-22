package registerproject_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/projects/domain"
	"github.com/mkubasz/agentink/internal/projects/registerproject"
)

const (
	testProject     = "shop"
	testProjectPath = "/repos/shop"
)

func setup(t *testing.T) (*registerproject.Handler, *domain.Registry, *eventlog.Store) {
	t.Helper()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	reg := domain.NewRegistry()
	b := bus.New(store, slog.New(slog.DiscardHandler))
	b.Subscribe("projects", func(_ context.Context, e eventlog.Envelope) error { return reg.Apply(e) })

	return registerproject.New(b, reg, func() time.Time { return time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC) }), reg, store
}

func TestRegisterProject_EmitsOnceAndResolvesByCwd(t *testing.T) {
	t.Parallel()

	h, reg, store := setup(t)
	ctx := context.Background()

	p, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testProjectPath, Orchestrator: "herdr"})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if p.Name != testProject || p.SpecsDir != "docs/specs" || p.Orchestrator != "herdr" {
		t.Fatalf("defaults not applied: %+v", p)
	}

	// Same slug and path again: no second event.
	if _, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testProjectPath}); err != nil {
		t.Fatalf("re-register: %v", err)
	}

	count := 0
	_ = store.ReplayAll(func(eventlog.Envelope) error { count++; return nil })

	if count != 1 {
		t.Fatalf("events = %d, want 1", count)
	}

	got, err := reg.ByCwd("/repos/shop/cmd/x")
	if err != nil || got.Slug != testProject {
		t.Fatalf("ByCwd = %+v, %v", got, err)
	}

	if _, err := reg.ByCwd("/repos/shopping"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("prefix must respect path boundaries: %v", err)
	}
}

func TestRegisterProject_RefusesConflictsAndBadInput(t *testing.T) {
	t.Parallel()

	h, _, _ := setup(t)
	ctx := context.Background()

	if _, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testProjectPath}); err != nil {
		t.Fatal(err)
	}

	_, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: "/repos/other"})
	if !errors.Is(err, registerproject.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}

	cases := map[string]api.RegisterProjectRequest{
		"slug":         {Slug: "Shop!", Path: "/repos/x"},
		"relative":     {Slug: "x", Path: "repos/x"},
		"orchestrator": {Slug: "y", Path: "/repos/y", Orchestrator: "tmux"},
	}

	for name, req := range cases {
		if _, err := h.Handle(ctx, req); err == nil {
			t.Errorf("%s: accepted %+v", name, req)
		}
	}
}

func TestRegisterProject_TypeTagsAndSpecsDirValidation(t *testing.T) {
	t.Parallel()

	h, _, store := setup(t)
	ctx := context.Background()

	for _, bad := range []string{"/etc", "../outside", "docs/../../x", `docs\specs`, "C:/specs", ".", ".."} {
		if _, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: "bad", Path: "/repos/bad", SpecsDir: bad}); err == nil {
			t.Errorf("SpecsDir %q was accepted", bad)
		}
	}

	p, err := h.Handle(ctx, api.RegisterProjectRequest{
		Slug: testProject, Path: testProjectPath, Type: "go", Tags: []string{"backend", "cli", "backend", " "},
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if p.Type != "go" || len(p.Tags) != 2 || p.Tags[0] != "backend" || p.Tags[1] != "cli" {
		t.Fatalf("metadata not stored/normalized: %+v", p)
	}

	// Re-registering with updated type/tags emits a second event and updates projection.
	p2, err := h.Handle(ctx, api.RegisterProjectRequest{
		Slug: testProject, Path: testProjectPath, Type: "go-web", Tags: []string{"hub"},
	})
	if err != nil {
		t.Fatalf("update Handle: %v", err)
	}

	if p2.Type != "go-web" || len(p2.Tags) != 1 || p2.Tags[0] != "hub" {
		t.Fatalf("updated metadata = %+v", p2)
	}

	count := 0
	_ = store.ReplayAll(func(eventlog.Envelope) error { count++; return nil })

	if count != 2 {
		t.Fatalf("events = %d, want 2", count)
	}
}

func TestRegisterProject_PlaceIsStoredNormalisedAndUpdatable(t *testing.T) {
	t.Parallel()

	h, _, _ := setup(t)
	ctx := context.Background()

	p, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testProjectPath, Place: "  Roma "})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if p.Place != "roma" {
		t.Fatalf("place = %q, want roma", p.Place)
	}

	// Re-registering without a place keeps it; a new place moves the city.
	if p, err = h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testProjectPath}); err != nil || p.Place != "roma" {
		t.Fatalf("place lost on re-register: %+v %v", p, err)
	}

	if p, err = h.Handle(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testProjectPath, Place: "carthago"}); err != nil || p.Place != "carthago" {
		t.Fatalf("place not updated: %+v %v", p, err)
	}

	for _, bad := range []string{"has space", "Ünicode", "a/b", "x" + string(make([]byte, 70))} {
		if _, err := h.Handle(ctx, api.RegisterProjectRequest{Slug: "other", Path: "/repos/other", Place: bad}); err == nil {
			t.Errorf("place %q must be refused", bad)
		}
	}
}
