package syncskills_test

import (
	"errors"
	"io/fs"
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

func TestSync_PreservesSessionIdempotentAndSelfSyncGuard(t *testing.T) {
	t.Parallel()

	base, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		t.Fatalf("EmbeddedSkillsFS: %v", err)
	}

	repo := t.TempDir()
	assertStockSessionAndIdempotentBanner(t, base, repo)
	leanOV := assertCustomStagesAndPrunedStock(t, base, repo)
	assertSelfSyncGuardProtected(t, leanOV)
}

func assertStockSessionAndIdempotentBanner(t *testing.T, base fs.FS, repo string) {
	t.Helper()

	preset, err := workflowkit.NewWorkflowLibrary("").Get("spec-flow")
	if err != nil {
		t.Fatalf("Get spec-flow: %v", err)
	}

	content := *preset.Content
	for i := range content.Stages {
		if content.Stages[i].ID == "researcher" {
			content.Stages[i].SessionInstructions = "Custom researcher session rule: run probes in /private/tmp."
			content.Stages[i].ModelMatrix = map[string]api.WorkflowModelTier{
				"medium": {Model: "sonnet", Effort: "medium"},
				"high":   {Model: "sonnet", Effort: "high"},
			}
		}
	}

	rawYAML := workflowkit.RenderWorkflowContentYAML(content)

	ov1, err := syncskills.BuildCustomSkillFS(base, preset.Definition, &content, rawYAML)
	if err != nil {
		t.Fatalf("BuildCustomSkillFS pass 1: %v", err)
	}

	ov2, err := syncskills.BuildCustomSkillFS(ov1, preset.Definition, &content, rawYAML)
	if err != nil {
		t.Fatalf("BuildCustomSkillFS pass 2: %v", err)
	}

	if _, err := syncskills.Sync(syncskills.Request{
		Source:      ov2,
		SourceLabel: "project:spec-flow",
		Scope:       syncskills.ScopeProject,
		Root:        repo,
		Agents:      []string{syncskills.AgentAgents, syncskills.AgentClaude},
	}); err != nil {
		t.Fatalf("Sync stock overlay: %v", err)
	}

	assertSentinelBannerOnce(t, filepath.Join(repo, ".agents", "skills", "spec-flow", "SKILL.md"))
	assertCommandContainsAll(t, filepath.Join(repo, ".claude", "commands", "spec-analyst.md"), "## Session", "open_note analyst hard", "## Brief")
	assertCommandContainsAll(t, filepath.Join(repo, ".claude", "commands", "spec-researcher.md"), "Custom researcher session rule: run probes in /private/tmp.", "## Brief")
}

func assertSentinelBannerOnce(t *testing.T, path string) {
	t.Helper()

	data, err := os.ReadFile(path) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	text := string(data)
	if strings.Count(text, "<!-- agentink:workflow-banner:start -->") != 1 ||
		strings.Count(text, "<!-- agentink:workflow-banner:end -->") != 1 {
		t.Fatalf("SKILL.md banner not sentinel-idempotent:\n%s", text[:min(len(text), 800)])
	}
}

func assertCommandContainsAll(t *testing.T, path string, want ...string) {
	t.Helper()

	data, err := os.ReadFile(path) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	text := string(data)
	for _, needle := range want {
		if !strings.Contains(text, needle) {
			t.Fatalf("%s missing %q:\n%s", path, needle, text)
		}
	}
}

func assertCustomStagesAndPrunedStock(t *testing.T, base fs.FS, repo string) fs.FS {
	t.Helper()

	leanPreset, err := workflowkit.NewWorkflowLibrary("").Get("spec-flow-lean")
	if err != nil {
		t.Fatalf("Get spec-flow-lean: %v", err)
	}

	leanOV, err := syncskills.BuildCustomSkillFS(base, leanPreset.Definition, leanPreset.Content, leanPreset.ContentYAML)
	if err != nil {
		t.Fatalf("BuildCustomSkillFS lean: %v", err)
	}

	if _, err := syncskills.Sync(syncskills.Request{
		Source:      leanOV,
		SourceLabel: "preset:spec-flow-lean",
		Scope:       syncskills.ScopeProject,
		Root:        repo,
		Agents:      []string{syncskills.AgentAgents, syncskills.AgentClaude},
	}); err != nil {
		t.Fatalf("Sync lean over stock: %v", err)
	}

	assertCommandContainsAll(t, filepath.Join(repo, ".agents", "skills", "spec-discovery", "SKILL.md"), "spec-discovery")

	for _, obsolete := range []string{
		filepath.Join(repo, ".agents", "skills", "spec-analyst"),
		filepath.Join(repo, ".agents", "skills", "spec-researcher"),
		filepath.Join(repo, ".claude", "commands", "spec-analyst.md"),
		filepath.Join(repo, ".claude", "commands", "spec-researcher.md"),
	} {
		if _, statErr := os.Lstat(obsolete); !os.IsNotExist(statErr) {
			t.Errorf("expected unused stock artifact %s to be removed, statErr=%v", obsolete, statErr)
		}
	}

	return leanOV
}

func assertSelfSyncGuardProtected(t *testing.T, src fs.FS) {
	t.Helper()

	protectedRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(protectedRepo, "skills_embed.go"), []byte("package agentink\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := syncskills.Sync(syncskills.Request{
		Source:      src,
		SourceLabel: "preset:spec-flow-lean",
		Scope:       syncskills.ScopeProject,
		Root:        protectedRepo,
		Agents:      []string{syncskills.AgentAgents},
	})
	if err == nil || !errors.Is(err, syncskills.ErrSelfSyncProtected) {
		t.Fatalf("expected ErrSelfSyncProtected on repo with skills_embed.go, got %v", err)
	}
}
