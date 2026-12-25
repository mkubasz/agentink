package domain

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// INK-50 phase 0: the Scout lab moved from scout-lab/ to
// sandboxes/catalog/templates/analytics/scout-lab/, so the top-level component
// is now "sandboxes" (the sandbox catalog and its templates).

func TestModuleOfPath_SandboxesCatalogIsOneComponent(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"sandboxes/catalog/templates/analytics/scout-lab/pyproject.toml": componentSandboxes,
		"sandboxes/embed.go":       componentSandboxes,
		"worker/inkworker/app.py":  "worker",
		"scout-lab/pyproject.toml": "",
	}
	for path, want := range cases {
		if got := moduleOfPath(path); got != want {
			t.Errorf("moduleOfPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestPartitionArchitectureLayers_SandboxesIsASurface(t *testing.T) {
	t.Parallel()

	surfaces, contexts, _ := partitionArchitectureLayers([]string{componentSandboxes, "internal/scout"})
	if !slices.Contains(surfaces, componentSandboxes) {
		t.Fatalf("surfaces = %v, want %q among them", surfaces, componentSandboxes)
	}

	if slices.Contains(contexts, componentSandboxes) {
		t.Fatalf("contexts = %v, must not hold %q", contexts, componentSandboxes)
	}
}

func TestDiscoverRepoComponents_FindsSandboxesNotScoutLab(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	lab := filepath.Join(repo, "sandboxes", "catalog", "templates", "analytics", "scout-lab")

	if err := os.MkdirAll(lab, 0o750); err != nil {
		t.Fatal(err)
	}

	got := DiscoverRepoComponents(repo)
	if !slices.Contains(got, componentSandboxes) {
		t.Fatalf("components = %v, want %q", got, componentSandboxes)
	}

	if slices.Contains(got, "scout-lab") {
		t.Fatalf("components = %v, must not list the old scout-lab root", got)
	}
}
