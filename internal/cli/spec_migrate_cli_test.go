package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

func TestSpecMigrate_CLI(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()

	seedRes := ink("/tmp/ink-offline.sock", nil, repo, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--stock", "--agent", "agents")
	if seedRes.code != clikit.ExitOK {
		t.Fatalf("seed stock skills: %+v", seedRes)
	}

	assertSpecMigrateDryRun(t, repo)
	assertSpecMigrateAndIdempotentSync(t, repo)
	assertSpecMigrateErrors(t, repo)
}

func assertSpecMigrateDryRun(t *testing.T, repo string) {
	t.Helper()

	dry := ink("/tmp/ink-offline.sock", nil, repo, "", testCmdSpec, "migrate", "--dir", ".", "--dry-run", "--json")
	if dry.code != clikit.ExitOK {
		t.Fatalf("spec migrate --dry-run: %+v", dry)
	}

	var dryRes workflowkit.MigrateResult
	if err := json.Unmarshal([]byte(dry.stdout), &dryRes); err != nil {
		t.Fatalf("decode dry-run json: %v\nstdout: %s", err, dry.stdout)
	}

	if !dryRes.DryRun || len(dryRes.Stages) < 5 {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}

	if _, err := os.Stat(filepath.Join(repo, ".agentink", "spec-flow.yaml")); !os.IsNotExist(err) {
		t.Fatalf("dry-run unexpectedly created .agentink/spec-flow.yaml")
	}
}

func assertSpecMigrateAndIdempotentSync(t *testing.T, repo string) {
	t.Helper()

	run := ink("/tmp/ink-offline.sock", nil, repo, "", testCmdSpec, "migrate", "--dir", ".")
	if run.code != clikit.ExitOK || !strings.Contains(run.stdout, "migrated") {
		t.Fatalf("spec migrate: %+v", run)
	}

	assertNonEmptyFiles(t,
		filepath.Join(repo, ".agentink", "workflow.json"),
		filepath.Join(repo, ".agentink", "spec-flow.yaml"),
	)

	sync1 := ink("/tmp/ink-offline.sock", nil, repo, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--agent", "agents,claude")
	if sync1.code != clikit.ExitOK || !strings.Contains(sync1.stdout, "project:spec-flow") {
		t.Fatalf("spec sync after migrate: %+v", sync1)
	}

	sync2 := ink("/tmp/ink-offline.sock", nil, repo, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--agent", "agents,claude")
	if sync2.code != clikit.ExitOK || !strings.Contains(sync2.stdout, "up-to-date") {
		t.Fatalf("second spec sync not up-to-date: %+v", sync2)
	}
}

func assertSpecMigrateErrors(t *testing.T, repo string) {
	t.Helper()

	badArgs := ink("/tmp/ink-offline.sock", nil, repo, "", testCmdSpec, "migrate", "unexpected")
	if badArgs.code != clikit.ExitUsage {
		t.Fatalf("expected ExitUsage on positional arg, got %+v", badArgs)
	}

	emptyRepo := t.TempDir()

	noSkills := ink("/tmp/ink-offline.sock", nil, emptyRepo, "", testCmdSpec, "migrate", "--dir", ".")
	if noSkills.code == clikit.ExitOK {
		t.Fatalf("expected non-zero exit when local spec-flow skill is absent: %+v", noSkills)
	}
}
