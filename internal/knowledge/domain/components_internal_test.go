package domain

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// INK-50 phase 0: the Scout lab moved from scout-lab/ to
// sandboxes/templates/analytics/scout-lab/, so the top-level component
// is now "sandboxes" (the sandbox catalog and its templates).

func TestDiscoverRepoComponents_FindsSandboxesNotScoutLab(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	lab := filepath.Join(repo, "sandboxes", "catalog", "templates", "analytics", "scout-lab")

	if err := os.MkdirAll(lab, 0o750); err != nil {
		t.Fatal(err)
	}

	got := DiscoverRepoComponents(repo)
	if !slices.Contains(got, ComponentSandboxes) {
		t.Fatalf("components = %v, want %q", got, ComponentSandboxes)
	}

	if slices.Contains(got, "scout-lab") {
		t.Fatalf("components = %v, must not list the old scout-lab root", got)
	}
}
