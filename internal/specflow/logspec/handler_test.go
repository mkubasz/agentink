package logspec_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/logspec"
)

type fakeProjects struct{ p api.Project }

func (f fakeProjects) Get(slug string) (api.Project, error) {
	if slug != f.p.Slug {
		return api.Project{}, domain.ErrNotFound
	}

	return f.p, nil
}

const noLogDoc = `---
id: INK-3
title: Browser hub
step: developer
status: doing
branch: main
updated: 2026-12-10
tags: [spec/INK-3, step/developer, branch/main, status/doing]
---
<!-- spec-card -->

# INK-3 — Browser hub

## Summary
No log section yet.`

func TestLogSpec_AppendsLineCreatesLogSectionPreservesFrontmatterAndRejectsMultiline(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()

	specPath := filepath.Join(repo, "docs/specs/INK-3-browser-hub.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(specPath, []byte(noLogDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	evStore, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = evStore.Close() }()

	b := bus.New(evStore, slog.New(slog.DiscardHandler))
	proj := api.Project{Slug: "agentink", Path: repo, SpecsDir: "docs/specs"}
	sfStore := domain.NewStore()

	parsed, ok := domain.ParseSpecFile("agentink", "docs/specs/INK-3-browser-hub.md", []byte(noLogDoc), false)
	if !ok {
		t.Fatal("ParseSpecFile failed")
	}

	sfStore.UpsertSpec("agentink", parsed)

	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	h := logspec.New(b, fakeProjects{p: proj}, sfStore, nil, func() time.Time { return now })

	if _, err := h.Handle(context.Background(), "agentink", "INK-3", api.LogSpecRequest{
		SpecHash: parsed.Summary.SpecHash, Message: "line1\nline2",
	}); !errors.Is(err, domain.ErrMultilineLog) {
		t.Fatalf("multiline err = %v, want ErrMultilineLog", err)
	}

	res, err := h.Handle(context.Background(), "agentink", "INK-3", api.LogSpecRequest{
		SpecHash: parsed.Summary.SpecHash, Message: "checkpoint 1 green",
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if res.Step != "developer" || res.Status != "doing" || res.Updated != "2026-12-10" {
		t.Fatalf("logspec mutated frontmatter: %+v", res)
	}

	disk, err := os.ReadFile(specPath) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(disk), "\n\n## Log\n- 2026-12-15 15:00 — checkpoint 1 green\n") {
		t.Fatalf("missing created ## Log section:\n%s", string(disk))
	}
}

// D7 (R15): the hub's log line is in its local clock, like flow.sh's.
func TestLogLineUsesLocalClock(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()

	specPath := filepath.Join(repo, "docs/specs/INK-3-browser-hub.md")
	if err := os.MkdirAll(filepath.Dir(specPath), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(specPath, []byte(noLogDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	parsed, _ := domain.ParseSpecFile("agentink", "docs/specs/INK-3-browser-hub.md", []byte(noLogDoc), false)
	sfStore := domain.NewStore()
	sfStore.UpsertSpec("agentink", parsed)

	at := time.Date(2026, 12, 16, 9, 5, 0, 0, time.FixedZone("hub", 5*3600))
	h := logspec.New(nopBus{}, fakeProjects{p: api.Project{Slug: "agentink", Path: repo, SpecsDir: "docs/specs"}}, sfStore, nil, func() time.Time { return at })

	if _, err := h.Handle(t.Context(), "agentink", "INK-3", api.LogSpecRequest{SpecHash: parsed.Summary.SpecHash, Message: "checkpoint"}); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(specPath) //nolint:gosec // test temp dir path
	if !strings.Contains(string(b), "- 2026-12-16 09:05 — checkpoint") {
		t.Fatalf("spec:\n%s", b)
	}
}

type nopBus struct{}

func (nopBus) Publish(context.Context, eventlog.Envelope) error { return nil }
