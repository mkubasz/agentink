package syncskills_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentink "github.com/mkubasz/agentink"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

func TestBuildCustomSkillFSAndSyncNonDestructive(t *testing.T) {
	t.Parallel()

	base, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		t.Fatalf("EmbeddedSkillsFS: %v", err)
	}

	preset, err := workflowkit.NewWorkflowLibrary("").Get("spec-flow-lean")
	if err != nil {
		t.Fatalf("Get spec-flow-lean: %v", err)
	}

	overlay, err := syncskills.BuildCustomSkillFS(base, preset.Definition, preset.Content, preset.ContentYAML)
	if err != nil {
		t.Fatalf("BuildCustomSkillFS: %v", err)
	}

	repo := t.TempDir()

	res, err := syncskills.Sync(syncskills.Request{
		Source:      overlay,
		SourceLabel: "preset:spec-flow-lean",
		Scope:       syncskills.ScopeProject,
		Root:        repo,
		Agents:      []string{syncskills.AgentAgents, syncskills.AgentClaude},
	})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if len(res.Targets) != 2 {
		t.Fatalf("targets = %d, want 2", len(res.Targets))
	}

	skillMD, err := os.ReadFile(filepath.Join(repo, ".agents", "skills", "spec-flow", "SKILL.md")) //nolint:gosec // test temp dir path
	if err != nil {
		t.Fatalf("read synced SKILL.md: %v", err)
	}

	if !strings.Contains(string(skillMD), "spec-flow-lean") {
		t.Fatalf("expected custom workflow banner in SKILL.md, got:\n%s", string(skillMD)[:300])
	}

	for _, rel := range []string{
		filepath.Join(".agents", "skills", "spec-flow", "spec-flow.yaml"),
		filepath.Join(".claude", "commands", "spec-discovery.md"),
		filepath.Join(".agents", "skills", "spec-flow", "scripts", "flow.sh"),
		filepath.Join(".agents", "skills", "ink", "SKILL.md"),
	} {
		if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
			t.Fatalf("expected synced file %s: %v", rel, err)
		}
	}
}

func TestBuildCustomSkillFSStagePromptHint(t *testing.T) {
	t.Parallel()

	base, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		t.Fatalf("EmbeddedSkillsFS: %v", err)
	}

	repo := t.TempDir()
	customWF := api.WorkflowDefinition{
		ID:    "custom-ops",
		Label: "Custom Ops",
		Stages: []api.StageDefinition{
			{ID: "triage", Label: "Triage", Role: "research", PromptHint: "Check logs first."},
			{ID: "closed", Label: "Closed", Role: "done", Terminal: true},
		},
	}

	ov, err := syncskills.BuildCustomSkillFS(base, customWF, nil, "")
	if err != nil {
		t.Fatalf("BuildCustomSkillFS custom-ops: %v", err)
	}

	if _, err := syncskills.Sync(syncskills.Request{
		Source: ov, Scope: syncskills.ScopeProject, Root: repo, Agents: []string{syncskills.AgentClaude},
	}); err != nil {
		t.Fatalf("Sync custom-ops: %v", err)
	}

	triageCmd, err := os.ReadFile(filepath.Join(repo, ".claude", "commands", "spec-triage.md")) //nolint:gosec // test temp dir path
	if err != nil || !strings.Contains(string(triageCmd), "Check logs first.") {
		t.Fatalf("expected custom prompt hint in spec-triage.md: err=%v body=%q", err, string(triageCmd))
	}
}
