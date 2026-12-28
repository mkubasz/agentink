package spec

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
)

func TestWorkflowLibraryDirFollowsTheMigratedLayout(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	c := &cli{&clikit.Env{Getenv: func(k string) string {
		if k == "AGENTINK_DATA_DIR" {
			return data
		}

		return ""
	}}}

	if got, want := c.workflowLibraryDir(), filepath.Join(data, "workflows"); got != want {
		t.Fatalf("old layout: %s, want %s", got, want)
	}

	if err := os.MkdirAll(filepath.Join(data, "instance"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(data, "instance", "layout.json"), []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, want := c.workflowLibraryDir(), filepath.Join(data, "users", "owner", "profiles", "default", "workflows"); got != want {
		t.Fatalf("migrated layout: %s, want %s", got, want)
	}
}
