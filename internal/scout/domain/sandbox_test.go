package domain_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

func assertLabFileContains(t *testing.T, labDir, rel string, wants ...string) {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join(labDir, rel)) //nolint:gosec // test TempDir fixture path
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}

	content := string(raw)
	for _, want := range wants {
		if !strings.Contains(content, want) {
			t.Errorf("%s missing %q", rel, want)
		}
	}
}

func TestScaffoldSandboxWorkspace_ProducesPython314MarimoOpenShellLab(t *testing.T) {
	t.Parallel()

	labDir := filepath.Join(t.TempDir(), "lab")
	exp := api.ScoutExpedition{
		ID:        "01JSANDBOX01",
		Topic:     "Tokenizer from scratch",
		Objective: "Implement BPE and Unigram benchmarks",
		Waypoints: []api.ScoutWaypoint{
			{ID: "wp-1", Title: "Zakres", Status: "done", Goal: "Ustal pojęcia", Note: "- BPE\n- Unigram", SourcesCount: 3},
		},
		ReportMarkdown: "# Raport\n\n| Algo | Speed |\n| --- | --- |\n| BPE | Fast |\n",
	}

	allowArXiv := true

	cfg, files, err := domain.ScaffoldSandboxWorkspace(labDir, exp, api.InitScoutSandboxRequest{
		MarimoPort: 2799,
		AllowArXiv: &allowArXiv,
	})
	if err != nil {
		t.Fatalf("ScaffoldSandboxWorkspace failed: %v", err)
	}

	if !cfg.Enabled || cfg.Status != domain.SandboxStatusReady || cfg.MarimoPort != 2799 || cfg.MarimoURL != "http://127.0.0.1:2799" {
		t.Fatalf("unexpected sandbox config: %+v", cfg)
	}

	if len(cfg.SandboxName) == 0 || len(cfg.SandboxName) > domain.MaxOpenShellSandboxNameLen {
		t.Fatalf("sandbox name %q exceeds OpenShell 19-char limit (%d)", cfg.SandboxName, len(cfg.SandboxName))
	}

	if len(files) < 8 {
		t.Fatalf("expected >= 8 scaffolded files, got %v", files)
	}

	assertLabFileContains(t, labDir, "pyproject.toml",
		`requires-python = ">=3.14"`,
		`build-backend = "uv_build"`,
		`requires = ["uv_build>=0.13.9,<0.15.0"]`,
		`required-version = ">=0.13.9,<0.15.0"`,
		`marimo>=0.26.1,<0.27`,
	)
	assertLabFileContains(t, labDir, "openshell-policy.yaml", "version: 1", "filesystem_policy:", "/dev/shm", "/home/sandbox", `run_as_user: "1500"`, "pypi_readonly:", "arxiv_readonly:")
	assertLabFileContains(t, labDir, "Dockerfile", "FROM ghcr.io/astral-sh/uv:0.14.0 AS uv", "FROM python:3.14-slim-bookworm", "EXPOSE 2799", "--watch", "--skip-update-check")
	assertLabFileContains(t, labDir, filepath.Join("notebooks", "research_lab.py"), "def _(TOPIC, mo):", "Tokenizer from scratch")

	cmds := domain.BuildOpenShellCommands(cfg)
	assertContainsAll(t, cmds.BuildImageCmd, "docker build -t agentink/")
	assertContainsAll(t, cmds.CreateCmd,
		"openshell sandbox create --detach --name ",
		"--from agentink/",
		"--forward 2799 -- marimo edit",
		"--watch",
	)
	assertContainsAll(t, cmds.StopCmd, "openshell sandbox stop ")
	assertContainsAll(t, cmds.UploadNotebookCmd, "openshell sandbox upload ")
}

func assertContainsAll(t *testing.T, got string, wants ...string) {
	t.Helper()

	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing %q", got, want)
		}
	}
}

func TestBuildScoutBrief_IncludesSandboxWhenEnabled(t *testing.T) {
	t.Parallel()

	exp := api.ScoutExpedition{
		ID:    "01JBRIEF01",
		Topic: "Tokenizer from scratch",
		Sandbox: &api.ScoutSandboxConfig{
			Enabled:      true,
			Provider:     domain.SandboxProviderOpenShell,
			Template:     domain.SandboxTemplatePython314Marimo,
			SandboxName:  "scout-tokenizer-01",
			WorkspaceDir: "/tmp/lab",
			MarimoPort:   2718,
			MarimoURL:    "http://127.0.0.1:2718",
		},
	}

	brief := domain.BuildScoutBrief(exp, nil)
	for _, want := range []string{
		"## Research Implementation Sandbox (OpenShell + Python 3.14 + uv + Marimo)",
		"--note-file",
		"openshell sandbox create",
		"http://127.0.0.1:2718",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("brief missing %q", want)
		}
	}
}

// INK-50 phase 0: without a workspace directory the commands point at the
// lab's new home in the sandbox catalog, not at the old top-level scout-lab/.
func TestBuildOpenShellCommands_DefaultWorkDirIsTheCatalogTemplate(t *testing.T) {
	t.Parallel()

	cmds := domain.BuildOpenShellCommands(api.ScoutSandboxConfig{SandboxName: "scout-lab", MarimoPort: 2718})

	want := domain.DefaultScoutLabDir
	if want != "./sandboxes/catalog/templates/analytics/scout-lab" {
		t.Fatalf("DefaultScoutLabDir = %q", want)
	}

	assertContainsAll(t, cmds.BuildImageCmd, want)
	assertContainsAll(t, cmds.CreateCmd, "sandboxes/catalog/templates/analytics/scout-lab/openshell-policy.yaml")

	if strings.Contains(cmds.BuildImageCmd, " ./scout-lab") {
		t.Fatalf("build command still uses the old path: %q", cmds.BuildImageCmd)
	}
}
