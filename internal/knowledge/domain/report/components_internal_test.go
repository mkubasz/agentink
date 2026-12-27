package report

import (
	"slices"
	"testing"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
)

func TestModuleOfPath_SandboxesCatalogIsOneComponent(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"sandboxes/templates/analytics/scout-lab/pyproject.toml": kdomain.ComponentSandboxes,
		"sandboxes/embed.go":       kdomain.ComponentSandboxes,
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

	surfaces, contexts, _ := partitionArchitectureLayers([]string{kdomain.ComponentSandboxes, "internal/scout"})
	if !slices.Contains(surfaces, kdomain.ComponentSandboxes) {
		t.Fatalf("surfaces = %v, want %q among them", surfaces, kdomain.ComponentSandboxes)
	}

	if slices.Contains(contexts, kdomain.ComponentSandboxes) {
		t.Fatalf("contexts = %v, must not hold %q", contexts, kdomain.ComponentSandboxes)
	}
}
