package domain_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

const bugOpsWorkflowJSON = `{
  "id": "bug-ops",
  "label": "Bug Ops",
  "stages": [
    {"id": "triage", "label": "Triage", "allowed_statuses": ["todo", "doing"], "default_status": "todo", "role": "backlog"},
    {"id": "investigate", "label": "Investigate", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "research"},
    {"id": "fix", "label": "Fix", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "development"},
    {"id": "verified", "label": "Verified", "allowed_statuses": ["done"], "default_status": "done", "terminal": true, "role": "done"}
  ],
  "transitions": [
    {"from": "triage", "to": "investigate"},
    {"from": "investigate", "to": "fix", "guards": ["require_no_open_critical_questions"]},
    {"from": "fix", "to": "verified", "guards": ["require_no_open_critical_questions", "require_note"]}
  ]
}`

func TestWorkflow_LoadDefaultCustomMalformedAndOversized(t *testing.T) {
	t.Parallel()

	emptyRepo := t.TempDir()

	wf, present, err := domain.LoadProjectWorkflow(emptyRepo)
	if err != nil || present || wf.ID != domain.DefaultWorkflowID || len(wf.Stages) != 7 {
		t.Fatalf("default workflow = (%+v, %v, %v)", wf, present, err)
	}

	customRepo := t.TempDir()
	writeRepoFile(t, customRepo, domain.WorkflowConfigRelPath, bugOpsWorkflowJSON)

	wf, present, err = domain.LoadProjectWorkflow(customRepo)
	if err != nil || !present || wf.ID != "bug-ops" || len(wf.Stages) != 4 {
		t.Fatalf("custom workflow = (%+v, %v, %v)", wf, present, err)
	}

	badRepo := t.TempDir()
	writeRepoFile(t, badRepo, domain.WorkflowConfigRelPath, `{"id": "bad", "stages": [{"id": "a", "label": "A"}], "transitions": [{"from": "a", "to": "missing"}]}`)

	_, present, err = domain.LoadProjectWorkflow(badRepo)
	if !present || !errors.Is(err, domain.ErrInvalidWorkflow) {
		t.Fatalf("unknown target stage: present=%v err=%v, want ErrInvalidWorkflow", present, err)
	}

	bigRepo := t.TempDir()
	writeRepoFile(t, bigRepo, domain.WorkflowConfigRelPath, strings.Repeat(" ", domain.MaxWorkflowFileBytes+10))

	_, present, err = domain.LoadProjectWorkflow(bigRepo)
	if !present || !errors.Is(err, domain.ErrInvalidWorkflow) {
		t.Fatalf("oversized workflow: present=%v err=%v, want ErrInvalidWorkflow", present, err)
	}

	assertWorkflowSymlinkEscape(t)
}

func assertWorkflowSymlinkEscape(t *testing.T) {
	t.Helper()

	escRepo := t.TempDir()
	outside := filepath.Join(t.TempDir(), "workflow.json")

	if err := os.WriteFile(outside, []byte(bugOpsWorkflowJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(escRepo, ".agentink"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(outside, filepath.Join(escRepo, ".agentink", "workflow.json")); err != nil {
		t.Fatal(err)
	}

	_, present, err := domain.LoadProjectWorkflow(escRepo)
	if !present || !errors.Is(err, domain.ErrInvalidWorkflow) {
		t.Fatalf("symlink escape workflow: present=%v err=%v, want ErrInvalidWorkflow", present, err)
	}
}

func TestWorkflow_ResolveColumnTerminalAndTransitions(t *testing.T) {
	t.Parallel()

	wf, err := domain.ParseWorkflowJSON([]byte(bugOpsWorkflowJSON))
	if err != nil {
		t.Fatalf("ParseWorkflowJSON: %v", err)
	}

	if got := domain.ResolveColumn(wf, "triage", "todo"); got != "Triage" {
		t.Fatalf("ResolveColumn(triage, todo) = %q, want Triage", got)
	}

	if got := domain.ResolveColumn(wf, "unknown", "doing"); got != domain.ColOther {
		t.Fatalf("ResolveColumn(unknown) = %q, want %q", got, domain.ColOther)
	}

	if !domain.IsTerminal(wf, "Verified", "done") || domain.IsTerminal(wf, "Fix", "doing") {
		t.Fatal("IsTerminal mismatch on custom workflow")
	}

	// Disallowed transition: triage -> verified.
	if _, _, _, _, err := domain.ValidateWorkflowTransition(wf, "triage", "Triage", "Verified", "", "", "note", 0); !errors.Is(err, domain.ErrDisallowedTransition) {
		t.Fatalf("triage->verified err = %v, want ErrDisallowedTransition", err)
	}

	// Guard: open critical question blocks investigate -> fix.
	if _, _, _, _, err := domain.ValidateWorkflowTransition(wf, "investigate", "Investigate", "Fix", "", "", "", 1); !errors.Is(err, domain.ErrGuardOpenCriticalQuestions) {
		t.Fatalf("open critical guard err = %v, want ErrGuardOpenCriticalQuestions", err)
	}

	// Guard: missing note blocks fix -> verified.
	if _, _, _, _, err := domain.ValidateWorkflowTransition(wf, "fix", "Fix", "Verified", "", "", "", 0); !errors.Is(err, domain.ErrGuardNoteRequired) {
		t.Fatalf("missing note guard err = %v, want ErrGuardNoteRequired", err)
	}

	assertValidVerifiedTransition(t, wf)
}

func assertValidVerifiedTransition(t *testing.T, wf api.WorkflowDefinition) {
	t.Helper()

	// Valid guarded move fix -> verified with note and 0 open critical questions.
	step, status, col, terminal, err := domain.ValidateWorkflowTransition(wf, "fix", "Fix", "Verified", "", "", "verified on staging", 0)
	if err != nil || step != "verified" || status != domain.StatusDone || col != "Verified" || !terminal {
		t.Fatalf("valid fix->verified = (%q,%q,%q,%v,%v)", step, status, col, terminal, err)
	}
}

func TestWorkflow_QueueSpecPrefixExtraction(t *testing.T) {
	t.Parallel()

	planMD := "# Ops Plan\n\n<!-- spec-queue -->\n1. RESEARCH-1 — Investigate latency\n2. bug-12: Fix retry loop\n3. Security — plain title without id\n"

	pl, ok := domain.ParsePlanFile("bug-ops", "docs/plans/ops.md", []byte(planMD))
	if !ok || len(pl.Items) != 3 {
		t.Fatalf("ParsePlanFile = (%+v, %v)", pl, ok)
	}

	if pl.Items[0].SpecID != "RESEARCH-1" || pl.Items[0].Title != "Investigate latency" {
		t.Fatalf("item 0 = %+v", pl.Items[0])
	}

	if pl.Items[1].SpecID != "bug-12" || pl.Items[1].Title != "Fix retry loop" {
		t.Fatalf("item 1 = %+v", pl.Items[1])
	}

	if pl.Items[2].SpecID != "" || pl.Items[2].Title != "Security" {
		t.Fatalf("item 2 = %+v, want empty SpecID", pl.Items[2])
	}
}

func writeRepoFile(t *testing.T, root, rel, content string) {
	t.Helper()

	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestWorkflow_RepositoryFileLoads keeps this repository's own
// .agentink/workflow.json loadable: agents change the spec flow by editing it
// (INK-8 post-mortem), and the hub reads it on every move and sync.
func TestWorkflow_RepositoryFileLoads(t *testing.T) {
	t.Parallel()

	wf, present, err := domain.LoadProjectWorkflow(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("LoadProjectWorkflow: %v", err)
	}

	if !present {
		t.Fatalf("%s is missing at the repository root", domain.WorkflowConfigRelPath)
	}

	terminal := false
	for _, s := range wf.Stages {
		terminal = terminal || s.Terminal
	}

	if wf.ID != domain.DefaultWorkflowID || !terminal {
		t.Fatalf("workflow %q needs id %q and a terminal stage", wf.ID, domain.DefaultWorkflowID)
	}
}

// This repository guards its own specs: thinking and going back are free, a new
// stage of the work asks for the plan or for its results.
func TestAgentinkWorkflow_GuardsAndFreeMoves(t *testing.T) {
	t.Parallel()

	wf, _, err := domain.LoadProjectWorkflow(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	const (
		free    = ""
		plan    = workflowkit.GuardAcceptedPlan
		results = workflowkit.GuardCurrentChecks
	)

	stages := []string{"backlog", "analyst", "researcher", "architect", goldenStepDev, "qa", domain.StatusDone}
	early := []string{free, free, free, free, plan, results, results}

	for from, want := range map[string][]string{
		"backlog": early, "analyst": early, "researcher": early, "architect": early,
		goldenStepDev:     {free, free, free, free, free, results, results},
		"qa":              {free, free, free, free, free, free, results},
		domain.StatusDone: {free, free, free, free, free, free, results},
	} {
		for i, to := range stages {
			x, err := workflowkit.CrossingOf(wf, from, domain.StatusDoing, to, domain.StatusDoing)
			if err != nil || x.Guard != want[i] {
				t.Errorf("%s -> %s: guard %q, want %q, %v", from, to, x.Guard, want[i], err)
			}
		}
	}

	if wf.Checks == nil {
		t.Fatal("no checks")
	}

	if wf.Checks.GateCommand != "just gate" || !slices.Equal(wf.Checks.Ignore, []string{"docs/"}) {
		t.Errorf("gate %q, ignored %v", wf.Checks.GateCommand, wf.Checks.Ignore)
	}

	if !slices.Contains(wf.Checks.OwnerPlaces, "paid") || slices.Contains(wf.Checks.Exempt, "INK-2") {
		t.Errorf("owner's places %v, exempt %v", wf.Checks.OwnerPlaces, wf.Checks.Exempt)
	}
}
