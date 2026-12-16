package movespec_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/logspec"
	"github.com/mkubasz/agentink/internal/specflow/movespec"
)

const (
	testProject = "agentink"
	specsDir    = "docs/specs"
)

type fakeProjects struct{ p api.Project }

func (f fakeProjects) Get(slug string) (api.Project, error) {
	if slug != f.p.Slug {
		return api.Project{}, domain.ErrNotFound
	}

	return f.p, nil
}

const specDoc = `---
id: INK-3
title: Browser hub
step: developer
status: doing
mode: session
level: high
branch: feature/hub
repo: agentink
vault: Tickets/INK-3-browser-hub
created: 2026-12-15
updated: 2026-12-10
tags: [spec/INK-3, step/developer, branch/feature-hub, status/doing]
---
<!-- spec-card -->

# INK-3 — Browser hub

## Summary
Close the loop.

## Log
- 2026-12-10 10:00 — spec opened
`

func setupMove(t *testing.T) (*movespec.Handler, *domain.Store, string, string, domain.ParsedSpec) {
	t.Helper()

	repo := t.TempDir()

	specPath := filepath.Join(repo, "docs/specs/INK-3-browser-hub.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(specPath, []byte(specDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	evStore, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = evStore.Close() })

	b := bus.New(evStore, slog.New(slog.DiscardHandler))
	proj := api.Project{Slug: testProject, Path: repo, SpecsDir: specsDir}
	sfStore := domain.NewStore()

	parsed, ok := domain.ParseSpecFile(testProject, "docs/specs/INK-3-browser-hub.md", []byte(specDoc), false)
	if !ok {
		t.Fatal("ParseSpecFile failed")
	}

	sfStore.UpsertSpec(testProject, parsed)

	now := time.Date(2026, 12, 15, 14, 30, 0, 0, time.UTC)

	return movespec.New(b, fakeProjects{p: proj}, sfStore, nil, func() time.Time { return now }), sfStore, repo, specPath, parsed
}

func TestMoveSpec_CASPreservesBranchTagAndRejectsDriftAndSymlinkEscape(t *testing.T) {
	t.Parallel()

	h, sfStore, repo, specPath, parsed := setupMove(t)

	if _, err := h.Handle(context.Background(), testProject, "INK-3", api.MoveSpecRequest{
		SpecHash: "stale-hash", Column: "QA",
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale hash err = %v, want ErrConflict", err)
	}

	res, err := h.Handle(context.Background(), testProject, "INK-3", api.MoveSpecRequest{
		SpecHash: parsed.Summary.SpecHash, Column: "QA", Status: "blocked", Note: "waiting on live check",
	})
	if err != nil {
		t.Fatalf("Handle QA: %v", err)
	}

	assertMovedToQA(t, res, specPath)

	res2, err := h.Handle(context.Background(), testProject, "INK-3", api.MoveSpecRequest{
		SpecHash: res.SpecHash, Column: "Backlog",
	})
	if err != nil || res2.Step != "qa" || res2.Status != "todo" || res2.Column != "Backlog" {
		t.Fatalf("Backlog transition err=%v res=%+v", err, res2)
	}

	assertSymlinkEscapeRefused(t, h, sfStore, repo)
}

func assertMovedToQA(t *testing.T, res api.SpecDetail, specPath string) {
	t.Helper()

	if res.Step != "qa" || res.Status != "blocked" || res.Column != "QA" || res.Updated != "2026-12-15" {
		t.Fatalf("moved spec = %+v", res)
	}

	disk, err := os.ReadFile(specPath) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	text := string(disk)
	if !strings.Contains(text, "tags: [spec/INK-3, step/qa, branch/feature-hub, status/blocked]") {
		t.Fatalf("branch tag not preserved:\n%s", text)
	}

	if !strings.Contains(text, "- 2026-12-15 14:30 — waiting on live check") {
		t.Fatalf("log note missing:\n%s", text)
	}
}

func assertSymlinkEscapeRefused(t *testing.T, h *movespec.Handler, sfStore *domain.Store, repo string) {
	t.Helper()

	outside := filepath.Join(t.TempDir(), "escape.md")
	if err := os.WriteFile(outside, []byte(specDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	linkPath := filepath.Join(repo, "docs/specs/INK-9-escape.md")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatal(err)
	}

	escParsed, _ := domain.ParseSpecFile(testProject, "docs/specs/INK-9-escape.md", []byte(specDoc), false)
	escParsed.Summary.ID = "INK-9"
	sfStore.UpsertSpec(testProject, escParsed)

	if _, err := h.Handle(context.Background(), testProject, "INK-9", api.MoveSpecRequest{
		SpecHash: escParsed.Summary.SpecHash, Column: "Done",
	}); !errors.Is(err, domain.ErrPathEscape) {
		t.Fatalf("symlink escape err = %v, want ErrPathEscape", err)
	}
}

func TestMoveSpec_RejectsIncompatibleStatusAndSerializesWithLogSpec(t *testing.T) {
	t.Parallel()

	h, sfStore, repo, _, parsed := setupMove(t)

	// Incompatible (column, status) must be rejected with ErrBadStatus.
	if _, err := h.Handle(context.Background(), testProject, "INK-3", api.MoveSpecRequest{
		SpecHash: parsed.Summary.SpecHash, Column: "Developer", Status: "done",
	}); !errors.Is(err, domain.ErrBadStatus) {
		t.Fatalf("developer+done err = %v, want ErrBadStatus", err)
	}

	evStore, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = evStore.Close() }()

	b := bus.New(evStore, slog.New(slog.DiscardHandler))
	proj := api.Project{Slug: testProject, Path: repo, SpecsDir: specsDir}
	logH := logspec.New(b, fakeProjects{p: proj}, sfStore, nil, nil)

	// Concurrent move + log with same spec_hash must serialize so exactly one succeeds and one gets ErrConflict.
	var wg sync.WaitGroup

	errs := make(chan error, 2)

	wg.Add(2)

	go func() {
		defer wg.Done()

		_, err := h.Handle(context.Background(), testProject, "INK-3", api.MoveSpecRequest{
			SpecHash: parsed.Summary.SpecHash, Column: "QA",
		})
		errs <- err
	}()

	go func() {
		defer wg.Done()

		_, err := logH.Handle(context.Background(), testProject, "INK-3", api.LogSpecRequest{
			SpecHash: parsed.Summary.SpecHash, Message: "concurrent log",
		})
		errs <- err
	}()

	wg.Wait()
	close(errs)

	okCount, conflictCount := 0, 0

	for e := range errs {
		switch {
		case e == nil:
			okCount++
		case errors.Is(e, domain.ErrConflict):
			conflictCount++
		default:
			t.Fatalf("unexpected concurrent err: %v", e)
		}
	}

	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent move+log: ok=%d conflict=%d, want 1/1", okCount, conflictCount)
	}
}

type pubSpy struct{ got []eventlog.Envelope }

func (p *pubSpy) Publish(_ context.Context, e eventlog.Envelope) error {
	p.got = append(p.got, e)

	return nil
}

// R16 (AQ2 A): a move flow.sh makes through ink carries origin flow in its
// event, so the copier leaves the vault to flow.sh; any other origin is 400.
func TestMoveFromFlowCarriesOrigin(t *testing.T) {
	t.Parallel()

	_, sfStore, repo, _, parsed := setupMove(t)
	spy := &pubSpy{}
	h := movespec.New(spy, fakeProjects{p: api.Project{Slug: testProject, Path: repo, SpecsDir: specsDir}}, sfStore, nil, nil)

	if _, err := h.Handle(t.Context(), testProject, "INK-3", api.MoveSpecRequest{SpecHash: parsed.Summary.SpecHash, Column: "qa", Origin: "panel?"}); !errors.Is(err, domain.ErrBadOrigin) {
		t.Fatalf("bad origin err = %v", err)
	}

	if _, err := h.Handle(t.Context(), testProject, "INK-3", api.MoveSpecRequest{SpecHash: parsed.Summary.SpecHash, Column: "qa", Note: "developer done", Origin: domain.OriginFlow}); err != nil {
		t.Fatal(err)
	}

	var data domain.SpecChangedData
	if len(spy.got) != 1 || json.Unmarshal(spy.got[0].Data, &data) != nil || data.Origin != domain.OriginFlow || data.Action != "move" {
		t.Fatalf("events = %+v", spy.got)
	}
}

// D7 (R15): the log line a person reads is in the hub's local clock, as
// flow.sh writes its own; the event envelope stays UTC.
func TestMoveLineUsesLocalClock(t *testing.T) {
	t.Parallel()

	_, sfStore, repo, specPath, parsed := setupMove(t)
	spy := &pubSpy{}
	at := time.Date(2026, 12, 16, 9, 5, 0, 0, time.FixedZone("hub", 5*3600))
	h := movespec.New(spy, fakeProjects{p: api.Project{Slug: testProject, Path: repo, SpecsDir: specsDir}}, sfStore, nil, func() time.Time { return at })

	if _, err := h.Handle(t.Context(), testProject, "INK-3", api.MoveSpecRequest{SpecHash: parsed.Summary.SpecHash, Column: "qa", Note: "developer done"}); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(specPath) //nolint:gosec // test temp dir path
	if !strings.HasSuffix(string(b), "- 2026-12-16 09:05 — developer done\n") || len(spy.got) != 1 || spy.got[0].At.Location() != time.UTC {
		t.Fatalf("spec tail %q, events %+v", string(b)[len(b)-60:], spy.got)
	}
}
