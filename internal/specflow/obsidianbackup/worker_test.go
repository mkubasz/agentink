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
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath,
		Vault: testSpecVault, Step: "qa", Status: domain.StatusDoing, Column: "QA",
		Branch: "main", Updated: testUpdatedDate, Note: "2026-12-15 16:00 — moved to QA", Action: testActionMove,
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
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath,
		Step: "qa", Status: domain.StatusDoing, Column: "QA", Action: testActionMove,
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
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath,
		Step: "qa", Status: domain.StatusDoing, Column: "QA", Action: testActionMove,
	})

	for range 12 {
		_ = w.Handle(context.Background(), env)
	}

	w.Close()
}

const (
	testSpecID      = "INK-3"
	testSpecTitle   = "Browser hub"
	testSpecPath    = "docs/specs/INK-3-browser-hub.md"
	testSpecVault   = "Tickets/INK-3-browser-hub"
	testUpdatedDate = "2026-12-15"
	testActionMove  = "move"
)

func TestObsidianBackup_SkipsCustomWorkflowAndMissingColumnAndUsesTerminal(t *testing.T) {
	t.Parallel()

	fv := &fakeVault{
		files: map[string]string{
			boardPath:                             sampleBoard,
			"Tickets/INK-3-browser-hub/_index.md": sampleIndex,
		},
	}

	w := obsidianbackup.New(obsidianbackup.Options{
		Vault:      vaultName,
		BoardPath:  boardPath,
		CmdTimeout: 2 * time.Second,
		Runner:     fv.run,
	})

	// Custom workflow must skip Boards/Pipeline.md without deleting any card.
	_ = w.Handle(context.Background(), makeSpecChanged(t, domain.SpecChangedData{
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath,
		Vault: testSpecVault, Step: "bug_triage", Status: domain.StatusDoing, Column: "Triage",
		WorkflowID: "bug-ops", Updated: testUpdatedDate, Action: testActionMove,
	}))

	// Missing column heading on default workflow must also leave existing board card intact.
	_ = w.Handle(context.Background(), makeSpecChanged(t, domain.SpecChangedData{
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath,
		Vault: testSpecVault, Step: "qa", Status: domain.StatusDoing, Column: "Nonexistent",
		WorkflowID: domain.DefaultWorkflowID, Updated: testUpdatedDate, Action: testActionMove,
	}))

	w.Close()

	fv.mu.Lock()
	board := fv.files[boardPath]
	idx := fv.files["Tickets/INK-3-browser-hub/_index.md"]
	wroteBoard := fv.wroteBoard
	fv.mu.Unlock()

	if wroteBoard {
		t.Fatalf("board should not have been overwritten for custom workflow or missing column")
	}

	if !strings.Contains(board, "[[Tickets/INK-3-browser-hub/_index|INK-3 · Browser hub]]") {
		t.Fatalf("existing board card was deleted:\n%s", board)
	}

	if !strings.Contains(idx, "`#step/qa`") || strings.Contains(idx, "`#step/bug_triage`") {
		t.Fatalf("step badge not rewritten from #step/bug_triage to #step/qa:\n%s", idx)
	}

	// Terminal flag marks checkbox [x] even when status is non-"done" (proving d.Terminal is honored).
	w2 := obsidianbackup.New(obsidianbackup.Options{Vault: vaultName, BoardPath: boardPath, CmdTimeout: 2 * time.Second, Runner: fv.run})
	_ = w2.Handle(context.Background(), makeSpecChanged(t, domain.SpecChangedData{
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath,
		Vault: testSpecVault, Step: "qa", Status: "verified", Column: "QA",
		WorkflowID: domain.DefaultWorkflowID, Terminal: true, Updated: testUpdatedDate, Action: testActionMove,
	}))
	w2.Close()

	fv.mu.Lock()
	finalBoard := fv.files[boardPath]
	fv.mu.Unlock()

	if !strings.Contains(finalBoard, "- [x] [[Tickets/INK-3-browser-hub/_index|INK-3 · Browser hub]]") {
		t.Fatalf("terminal move did not check card:\n%s", finalBoard)
	}
}

// G17 (AQ2 A): a change flow.sh made through ink (origin flow) is already in
// the vault, written by flow.sh itself, so the copier runs nothing for it;
// the same change from the panel is copied.
func TestSkipsFlowOriginChanges(t *testing.T) {
	t.Parallel()

	fv := &fakeVault{files: map[string]string{boardPath: sampleBoard, "Tickets/INK-3-browser-hub/_index.md": sampleIndex}}
	w := obsidianbackup.New(obsidianbackup.Options{Vault: vaultName, BoardPath: boardPath, CmdTimeout: 2 * time.Second, Runner: fv.run})

	for _, action := range []string{testActionMove, "created", "level"} {
		_ = w.Handle(context.Background(), makeSpecChanged(t, domain.SpecChangedData{
			SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath, Vault: testSpecVault,
			Step: "qa", Status: domain.StatusDoing, Column: "QA", WorkflowID: domain.DefaultWorkflowID,
			Updated: testUpdatedDate, Action: action, Origin: domain.OriginFlow,
		}))
	}

	w.Close()

	fv.mu.Lock()
	calls := fv.calls
	fv.mu.Unlock()

	if calls != 0 {
		t.Fatalf("copier ran %d vault commands for flow-origin changes", calls)
	}

	panel := obsidianbackup.New(obsidianbackup.Options{Vault: vaultName, BoardPath: boardPath, CmdTimeout: 2 * time.Second, Runner: fv.run})
	_ = panel.Handle(context.Background(), makeSpecChanged(t, domain.SpecChangedData{
		SpecID: testSpecID, Title: testSpecTitle, Path: testSpecPath, Vault: testSpecVault,
		Step: "qa", Status: domain.StatusDoing, Column: "QA", WorkflowID: domain.DefaultWorkflowID,
		Updated: testUpdatedDate, Action: testActionMove,
	}))
	panel.Close()

	fv.mu.Lock()
	defer fv.mu.Unlock()

	if !fv.wroteBoard {
		t.Fatal("a panel move was not copied")
	}
}
