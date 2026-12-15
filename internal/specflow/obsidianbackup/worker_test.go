package obsidianbackup_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/obsidianbackup"
)

const (
	boardPath = "Boards/Pipeline.md"
	vaultName = "Manager"
)

const sampleBoard = `---
kanban-plugin: basic
---

## Backlog

- [ ] [[Tickets/AW-10-other/_index|AW-10 · Other repo card]]

## Analyst

## Researcher

## Architect

## Developer

- [ ] [[Tickets/INK-3-browser-hub/_index|INK-3 · Browser hub]]

## QA

## Done
`

const sampleIndex = `---
id: INK-3
title: Browser hub
step: developer
status: doing
branch: main
updated: 2026-12-10
tags: [spec/INK-3, step/developer, branch/main, status/doing]
---
<!-- spec-card -->
` + "`#spec/INK-3`" + ` · ` + "`#step/developer`" + `

## Log
- 2026-12-10 10:00 — opened
`

type fakeVault struct {
	mu            sync.Mutex
	files         map[string]string
	wroteBoard    bool
	corruptOnce   bool
	corruptedOnce bool
	calls         int
	blockCh       chan struct{}
}

func (f *fakeVault) run(ctx context.Context, args ...string) (string, error) {
	if f.blockCh != nil {
		select {
		case <-f.blockCh:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls++

	if len(args) < 3 {
		return "", errors.New("bad args")
	}

	pathVal, contentVal := parseArgPair(args[2:])

	switch args[1] {
	case "read":
		return f.handleRead(pathVal), nil
	case "create":
		f.files[pathVal] = contentVal
		if pathVal == boardPath {
			f.wroteBoard = true
		}

		return "Created: " + pathVal, nil
	default:
		return "", errors.New("unsupported cmd: " + args[1])
	}
}

func (f *fakeVault) handleRead(pathVal string) string {
	out, ok := f.files[pathVal]
	if !ok {
		return "Error: not found"
	}

	if f.corruptOnce && f.wroteBoard && !f.corruptedOnce && pathVal == boardPath {
		f.corruptedOnce = true

		return "Loading updated app package\n" + strings.Replace(out, "·", "\uFFFD", 1)
	}

	return "Loading updated app package\n" + out
}

func parseArgPair(args []string) (string, string) {
	var pathVal, contentVal string

	for _, a := range args {
		if after, ok := strings.CutPrefix(a, "path="); ok {
			pathVal = after
		}

		if after, ok := strings.CutPrefix(a, "content="); ok {
			contentVal = after
		}
	}

	return pathVal, contentVal
}

func makeSpecChanged(t *testing.T, d domain.SpecChangedData) eventlog.Envelope {
	t.Helper()

	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)

	return eventlog.Envelope{
		ID: eventlog.NewID(now), Type: domain.EventSpecChanged, At: now,
		Project: "agentink", Subject: "spec/" + d.SpecID, Rev: 1, Data: raw,
	}
}

func TestObsidianBackup_UpdatesBoardPreservesOtherReposAndRetriesCorruption(t *testing.T) {
	t.Parallel()

	fv := &fakeVault{
		files: map[string]string{
			boardPath:                             sampleBoard,
			"Tickets/INK-3-browser-hub/_index.md": sampleIndex,
		},
		corruptOnce: true,
	}

	w := obsidianbackup.New(obsidianbackup.Options{
		Vault:      vaultName,
		BoardPath:  boardPath,
		CmdTimeout: 2 * time.Second,
		Runner:     fv.run,
	})

	env := makeSpecChanged(t, domain.SpecChangedData{
		SpecID: "INK-3", Title: "Browser hub", Path: "docs/specs/INK-3-browser-hub.md",
		Vault: "Tickets/INK-3-browser-hub", Step: "qa", Status: "doing", Column: "QA",
		Branch: "main", Updated: "2026-12-15", Note: "2026-12-15 16:00 — moved to QA", Action: "move",
	})

	if err := w.Handle(context.Background(), env); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	w.Close()

	fv.mu.Lock()
	board := fv.files[boardPath]
	idx := fv.files["Tickets/INK-3-browser-hub/_index.md"]
	fv.mu.Unlock()

	if !strings.Contains(board, "AW-10 · Other repo card") {
		t.Fatalf("other repository card lost:\n%s", board)
	}

	qaIdx := strings.Index(board, "## QA")
	cardIdx := strings.Index(board, "[[Tickets/INK-3-browser-hub/_index|INK-3 · Browser hub]]")

	if qaIdx == -1 || cardIdx == -1 || cardIdx < qaIdx {
		t.Fatalf("card not moved under ## QA:\n%s", board)
	}

	if !strings.Contains(idx, "step: qa") || !strings.Contains(idx, "2026-12-15 16:00 — moved to QA") {
		t.Fatalf("index not updated:\n%s", idx)
	}
}

func TestObsidianBackup_RefusesCorruptBoardIgnoresNonCardAndNeverBlocks(t *testing.T) {
	t.Parallel()

	fv := &fakeVault{files: map[string]string{boardPath: "empty broken output"}}
	w := obsidianbackup.New(obsidianbackup.Options{Vault: vaultName, CmdTimeout: time.Second, Runner: fv.run})

	_ = w.Handle(context.Background(), eventlog.Envelope{
		Type: domain.EventSpecChanged, Project: "agentink", Subject: "spec/X", Data: json.RawMessage(`{"note":"stub"}`),
	})
	w.Close()

	fv.mu.Lock()
	calls := fv.calls
	fv.mu.Unlock()

	if calls != 0 {
		t.Fatalf("non-card event triggered %d obsidian calls, want 0", calls)
	}

	slow := &fakeVault{files: map[string]string{}, blockCh: make(chan struct{})}
	w2 := obsidianbackup.New(obsidianbackup.Options{Vault: vaultName, CmdTimeout: 100 * time.Millisecond, Runner: slow.run})

	start := time.Now()
	_ = w2.Handle(context.Background(), makeSpecChanged(t, domain.SpecChangedData{
		SpecID: "INK-3", Title: "Browser hub", Path: "docs/specs/INK-3-browser-hub.md",
		Step: "qa", Status: "doing", Column: "QA", Action: "move",
	}))

	if time.Since(start) > 100*time.Millisecond {
		t.Fatalf("Handle blocked on slow Obsidian")
	}

	w2.Close()
}

func TestObsidianBackup_ConcurrentFullQueueAndFailuresAreRaceFree(t *testing.T) {
	t.Parallel()

	failing := func(context.Context, ...string) (string, error) {
		time.Sleep(5 * time.Millisecond)

		return "", errors.New("obsidian closed")
	}

	w := obsidianbackup.New(obsidianbackup.Options{
		Vault:      vaultName,
		QueueSize:  1,
		CmdTimeout: 200 * time.Millisecond,
		Runner:     failing,
	})

	env := makeSpecChanged(t, domain.SpecChangedData{
		SpecID: "INK-3", Title: "Browser hub", Path: "docs/specs/INK-3-browser-hub.md",
		Step: "qa", Status: "doing", Column: "QA", Action: "move",
	})

	for range 12 {
		_ = w.Handle(context.Background(), env)
	}

	w.Close()
}
