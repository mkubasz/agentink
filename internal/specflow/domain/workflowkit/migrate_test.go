package workflowkit_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	agentink "github.com/mkubasz/agentink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

type migrateFixture struct {
	repo             string
	baseFS           fs.FS
	specPath         string
	specOrig         string
	flowShPath       string
	flowShBefore     []byte
	refFormatsPath   string
	refFormatsBefore []byte
}

func TestMigrateProjectSpecFlow_RoundTripAndIdempotentSync(t *testing.T) {
	t.Parallel()

	fx := seedMigrateFixture(t)
	assertMigrateDryRun(t, fx.repo)

	res, err := workflowkit.MigrateProjectSpecFlow(workflowkit.MigrateOptions{Root: fx.repo})
	if err != nil {
		t.Fatalf("MigrateProjectSpecFlow: %v", err)
	}

	if len(res.Stages) != 7 {
		t.Fatalf("migrated stages = %v, want 7", res.Stages)
	}

	wf, content, rawYAML := assertMigratedBundle(t, fx.repo)
	assertCanonicalFilesUntouched(t, fx)
	assertMigratedExternalSyncIdempotent(t, fx.baseFS, wf, content, rawYAML)
}

func seedMigrateFixture(t *testing.T) migrateFixture {
	t.Helper()

	repo := t.TempDir()

	baseFS, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		t.Fatalf("EmbeddedSkillsFS: %v", err)
	}

	if _, err := syncskills.Sync(syncskills.Request{
		Source:      baseFS,
		SourceLabel: "embedded",
		Scope:       syncskills.ScopeProject,
		Root:        repo,
		Agents:      []string{syncskills.AgentAgents},
	}); err != nil {
		t.Fatalf("seed local skills: %v", err)
	}

	specPath := filepath.Join(repo, "docs", "specs", "INK-1-demo.md")
	specOrig := "---\nid: INK-1\ntitle: Demo\nstep: analyst\nstatus: doing\n---\n# INK-1\n"
	mustWriteMigrateFile(t, specPath, specOrig)

	origWorkflowJSON := `{
  "id": "spec-flow",
  "label": "Spec Flow",
  "stages": [
    { "id": "backlog", "label": "Backlog", "allowed_statuses": ["todo"], "default_status": "todo", "role": "backlog" },
    { "id": "analyst", "label": "Analyst", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "analysis" },
    { "id": "researcher", "label": "Researcher", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "research" },
    { "id": "architect", "label": "Architect", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "architecture" },
    { "id": "developer", "label": "Developer", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "development" },
    { "id": "qa", "label": "QA", "allowed_statuses": ["doing", "blocked"], "default_status": "doing", "role": "qa" },
    { "id": "done", "label": "Done", "allowed_statuses": ["done"], "default_status": "done", "terminal": true, "role": "done" }
  ],
  "transitions": [
    { "from": "*", "to": "developer", "guards": ["require_accepted_plan"] },
    { "from": "*", "to": "done", "guards": ["require_current_checks"] }
  ],
  "checks": {
    "gate_command": "just gate",
    "ignore": ["docs/"],
    "owner_places": ["live Rex", "paid"],
    "exempt": ["INK-15"]
  }
}
`
	mustWriteMigrateFile(t, filepath.Join(repo, ".agentink", "workflow.json"), origWorkflowJSON)

	flowShPath := filepath.Join(repo, ".agents", "skills", "spec-flow", "scripts", "flow.sh")

	flowShBefore, err := os.ReadFile(flowShPath) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatalf("read flow.sh: %v", err)
	}

	refFormatsPath := filepath.Join(repo, ".agents", "skills", "spec-flow", "references", "formats.md")

	refFormatsBefore, err := os.ReadFile(refFormatsPath) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatalf("read references/formats.md: %v", err)
	}

	return migrateFixture{
		repo:             repo,
		baseFS:           baseFS,
		specPath:         specPath,
		specOrig:         specOrig,
		flowShPath:       flowShPath,
		flowShBefore:     flowShBefore,
		refFormatsPath:   refFormatsPath,
		refFormatsBefore: refFormatsBefore,
	}
}

func assertMigrateDryRun(t *testing.T, repo string) {
	t.Helper()

	dryRes, err := workflowkit.MigrateProjectSpecFlow(workflowkit.MigrateOptions{
		Root:   repo,
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("MigrateProjectSpecFlow dry-run: %v", err)
	}

	if !dryRes.DryRun || dryRes.Workflow.Checks == nil || dryRes.Workflow.Checks.GateCommand != "just gate" {
		t.Fatalf("dry-run result missing preserved checks: %+v", dryRes)
	}

	if _, statErr := os.Stat(filepath.Join(repo, ".agentink", "spec-flow.yaml")); !os.IsNotExist(statErr) {
		t.Fatalf("dry-run unexpectedly wrote .agentink/spec-flow.yaml")
	}
}

func assertMigratedBundle(t *testing.T, repo string) (api.WorkflowDefinition, *api.WorkflowContent, string) {
	t.Helper()

	wf, src, content, rawYAML, hasCustom, err := workflowkit.LoadProjectWorkflowBundle(repo)
	if err != nil {
		t.Fatalf("LoadProjectWorkflowBundle after migrate: %v", err)
	}

	if src != "file" || !hasCustom || content == nil {
		t.Fatalf("unexpected bundle: src=%q hasCustom=%v content=%v", src, hasCustom, content)
	}

	if wf.Checks == nil || wf.Checks.GateCommand != "just gate" || !reflect.DeepEqual(wf.Checks.Exempt, []string{"INK-15"}) {
		t.Fatalf("checks not preserved: %+v", wf.Checks)
	}

	if len(wf.Transitions) != 2 {
		t.Fatalf("transitions not preserved: %+v", wf.Transitions)
	}

	assertMigratedActors(t, content)

	return wf, content, rawYAML
}

func assertMigratedActors(t *testing.T, content *api.WorkflowContent) {
	t.Helper()

	byStage := make(map[string]int, len(content.Stages))
	for i, sc := range content.Stages {
		byStage[sc.ID] = i
	}

	for _, actor := range []string{"analyst", "researcher", "architect", "developer", "qa"} {
		idx, ok := byStage[actor]
		if !ok {
			t.Fatalf("migrated content missing stage %q", actor)
		}

		sc := content.Stages[idx]
		if strings.TrimSpace(sc.SessionInstructions) == "" {
			t.Errorf("stage %q missing extracted session_instructions", actor)
		}

		if len(sc.ModelMatrix) == 0 {
			t.Errorf("stage %q missing extracted model_matrix", actor)
		}
	}

	devMatrix := content.Stages[byStage["developer"]].ModelMatrix
	if devMatrix["light"].Model != "sonnet" || devMatrix["medium"].Model != "opus" || devMatrix["high"].Effort != "high" {
		t.Errorf("unexpected developer model_matrix: %+v", devMatrix)
	}
}

func assertCanonicalFilesUntouched(t *testing.T, fx migrateFixture) {
	t.Helper()

	if got, _ := os.ReadFile(fx.specPath); string(got) != fx.specOrig {
		t.Fatalf("docs/specs/INK-1-demo.md was modified during migrate")
	}

	if got, _ := os.ReadFile(fx.flowShPath); !bytes.Equal(got, fx.flowShBefore) {
		t.Fatalf("flow.sh was modified during migrate")
	}

	if got, _ := os.ReadFile(fx.refFormatsPath); !bytes.Equal(got, fx.refFormatsBefore) {
		t.Fatalf("references/formats.md was modified during migrate")
	}
}

func assertMigratedExternalSyncIdempotent(t *testing.T, baseFS fs.FS, wf api.WorkflowDefinition, content *api.WorkflowContent, rawYAML string) {
	t.Helper()

	extRepo := t.TempDir()

	ov, err := syncskills.BuildCustomSkillFS(baseFS, wf, content, rawYAML)
	if err != nil {
		t.Fatalf("BuildCustomSkillFS from migrated bundle: %v", err)
	}

	req := syncskills.Request{
		Source:      ov,
		SourceLabel: "project:" + wf.ID,
		Scope:       syncskills.ScopeProject,
		Root:        extRepo,
		Agents:      []string{syncskills.AgentAgents, syncskills.AgentClaude},
	}

	sync1, err := syncskills.Sync(req)
	if err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	if len(sync1.Targets) != 2 {
		t.Fatalf("sync1 targets = %d, want 2", len(sync1.Targets))
	}

	analystCmd, err := os.ReadFile(filepath.Join(extRepo, ".claude", "commands", "spec-analyst.md")) //nolint:gosec // test temp dir
	if err != nil || !strings.Contains(string(analystCmd), "## Session") || !strings.Contains(string(analystCmd), "open_note analyst hard") {
		t.Fatalf("synced spec-analyst.md lost ## Session: err=%v body=%q", err, string(analystCmd))
	}

	sync2, err := syncskills.Sync(req)
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	for _, tr := range sync2.Targets {
		if tr.Status != syncskills.StatusUpToDate || tr.Added != 0 || tr.Updated != 0 || tr.Removed != 0 {
			t.Errorf("second sync for %s not idempotent: %+v", tr.Agent, tr)
		}
	}
}

func mustWriteMigrateFile(t *testing.T, p, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
