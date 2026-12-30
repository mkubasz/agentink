package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/cli/clikit"

	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

const (
	testCmdSpec    = "spec"
	testSubcmdSync = "sync"
)

func TestSpecSync_GlobalEmbeddedOfflineAndJSON(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	env := map[string]string{"HOME": home}

	mkdirAllTest(t, filepath.Join(home, ".claude"), filepath.Join(home, ".gemini", "antigravity-cli"))

	// Works offline (unreachable socket) because global sync does not need agentinkd.
	r := ink("/tmp/ink-offline.sock", env, home, "", testCmdSpec, testSubcmdSync, "--dry-run")
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "dry-run: 2 target(s) from embedded") {
		t.Fatalf("dry-run: %+v", r)
	}

	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "spec-flow", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("dry-run unexpectedly wrote spec-flow")
	}

	// Real sync with --json output.
	res := runSpecSyncJSON(t, "/tmp/ink-offline.sock", env, home, testCmdSpec, testSubcmdSync, "--json")
	if res.Source != "embedded" || res.Scope != syncskills.ScopeGlobal || len(res.Targets) != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}

	assertNonEmptyFiles(t,
		filepath.Join(home, ".claude", "skills", "spec-flow", "SKILL.md"),
		filepath.Join(home, ".claude", "skills", "spec-flow", "scripts", "flow.sh"),
		filepath.Join(home, ".claude", "skills", "ink", "SKILL.md"),
		filepath.Join(home, ".claude", "commands", "spec.md"),
		filepath.Join(home, ".gemini", "antigravity-cli", "skills", "spec-flow", "SKILL.md"),
		filepath.Join(home, ".gemini", "antigravity-cli", "skills", "spec", "SKILL.md"),
		filepath.Join(home, ".gemini", "antigravity-cli", "skills", "ink", "SKILL.md"),
	)

	// Second run reports up-to-date.
	r2 := ink("/tmp/ink-offline.sock", env, home, "", testCmdSpec, testSubcmdSync)
	if r2.code != clikit.ExitOK || !strings.Contains(r2.stdout, "up-to-date") {
		t.Fatalf("second sync: %+v", r2)
	}
}

func TestSpecSync_ProjectDirFromAndAll(t *testing.T) {
	t.Parallel()

	socket, _ := hubDaemon(t)
	repo := t.TempDir()

	if r := ink(socket, nil, repo, "", "project", "add", repo, "--slug", "demo"); r.code != clikit.ExitOK {
		t.Fatalf("project add: %+v", r)
	}

	srcDir := writeCustomSkillsSource(t)

	// Sync registered project via --project + --all + --from.
	res := runSpecSyncJSON(t, socket, nil, "/", testCmdSpec, testSubcmdSync, "--project", "demo", "--all", "--from", srcDir, "--json")
	if res.Scope != syncskills.ScopeProject || res.Root != repo || len(res.Targets) != 2 {
		t.Fatalf("unexpected project sync result: %+v", res)
	}

	assertFileEquals(t, filepath.Join(repo, ".agents", "skills", "spec-flow", "SKILL.md"), "# custom spec-flow\n")
	assertFileEquals(t, filepath.Join(repo, ".claude", "commands", "spec.md"), "# custom /spec\n")

	// Also verify --dir with explicit --agent codex offline.
	other := t.TempDir()

	rDir := ink("/tmp/ink-offline.sock", nil, other, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--agent", "codex", "--from", srcDir)
	if rDir.code != clikit.ExitOK || !strings.Contains(rDir.stdout, "codex") {
		t.Fatalf("spec sync --dir: %+v", rDir)
	}

	assertFileEquals(t, filepath.Join(other, ".codex", "skills", "spec", "SKILL.md"), "# custom spec stub\n")
}

func TestSpecSync_UsageErrorsAndNoDetectedHint(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	env := map[string]string{"HOME": home}

	// Empty home -> exit 0 with helpful hint.
	r := ink("/tmp/ink-offline.sock", env, home, "", testCmdSpec, testSubcmdSync)
	if r.code != clikit.ExitOK || !strings.Contains(r.stdout, "no existing agent directories detected") {
		t.Fatalf("empty home: %+v", r)
	}

	// Usage errors exit 2.
	for _, args := range [][]string{
		{testCmdSpec, testSubcmdSync, "unexpected-positional"},
		{testCmdSpec, testSubcmdSync, "--project", "p", "--dir", "."},
		{testCmdSpec, testSubcmdSync, "--all", "--agent", "claude"},
		{testCmdSpec, testSubcmdSync, "--agent", "bogus"},
	} {
		got := ink("/tmp/ink-offline.sock", env, home, "", args...)
		if got.code != clikit.ExitUsage {
			t.Errorf("args %v: code=%d want %d (stderr=%q)", args, got.code, clikit.ExitUsage, got.stderr)
		}
	}
}

func mkdirAllTest(t *testing.T, dirs ...string) {
	t.Helper()

	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
}

func writeCustomSkillsSource(t *testing.T) string {
	t.Helper()

	srcDir := t.TempDir()
	files := map[string]string{
		".agents/skills/spec-flow/SKILL.md":         "# custom spec-flow\n",
		".agents/skills/spec-flow/commands/spec.md": "# custom /spec\n",
		".agents/skills/ink/SKILL.md":               "# custom ink\n",
		".agents/skills/spec/SKILL.md":              "# custom spec stub\n",
	}

	for rel, body := range files {
		p := filepath.Join(srcDir, filepath.FromSlash(rel))
		mkdirAllTest(t, filepath.Dir(p))

		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return srcDir
}

func runSpecSyncJSON(t *testing.T, socket string, env map[string]string, cwd string, args ...string) syncskills.Result {
	t.Helper()

	r := ink(socket, env, cwd, "", args...)
	if r.code != clikit.ExitOK {
		t.Fatalf("spec sync %v: %+v", args, r)
	}

	var res syncskills.Result
	if err := json.Unmarshal([]byte(r.stdout), &res); err != nil {
		t.Fatalf("json decode: %v\nstdout: %s", err, r.stdout)
	}

	return res
}

func assertNonEmptyFiles(t *testing.T, paths ...string) {
	t.Helper()

	for _, p := range paths {
		if b, err := os.ReadFile(p); err != nil || len(b) == 0 { //nolint:gosec // test TempDir path
			t.Errorf("expected synced file %s: err=%v len=%d", p, err, len(b))
		}
	}
}

func assertFileEquals(t *testing.T, p, want string) {
	t.Helper()

	b, err := os.ReadFile(p) //nolint:gosec // test TempDir path
	if err != nil || string(b) != want {
		t.Fatalf("%s = %q (%v), want %q", p, string(b), err, want)
	}
}

func TestSpecSync_FailsLoudOnMalformedWorkflow(t *testing.T) {
	t.Parallel()

	// 1. Malformed .agentink/workflow.json must fail loud instead of falling back to stock embedded skills.
	badJSONRepo := t.TempDir()
	mkdirAllTest(t, filepath.Join(badJSONRepo, ".agentink"))

	if err := os.WriteFile(filepath.Join(badJSONRepo, ".agentink", "workflow.json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := ink("/tmp/ink-offline.sock", nil, badJSONRepo, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--agent", "agents")
	if r.code == clikit.ExitOK {
		t.Fatalf("expected failure on malformed workflow.json, got exit 0: stdout=%q stderr=%q", r.stdout, r.stderr)
	}

	if _, err := os.Stat(filepath.Join(badJSONRepo, ".agents", "skills", "spec-flow", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("malformed workflow.json unexpectedly synced skills to disk")
	}

	// 2. Malformed .agentink/spec-flow.yaml (unknown key) must fail loud.
	badYAMLRepo := t.TempDir()
	mkdirAllTest(t, filepath.Join(badYAMLRepo, ".agentink"))

	if err := os.WriteFile(filepath.Join(badYAMLRepo, ".agentink", "spec-flow.yaml"), []byte("version: 1\nid: spec-flow\nunknown_field: bad\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rYAML := ink("/tmp/ink-offline.sock", nil, badYAMLRepo, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--agent", "agents")
	if rYAML.code == clikit.ExitOK {
		t.Fatalf("expected failure on malformed spec-flow.yaml, got exit 0: stdout=%q stderr=%q", rYAML.stdout, rYAML.stderr)
	}

	// 3. Self-sync guard: repo containing skills_embed.go must fail loud.
	embedRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(embedRepo, "skills_embed.go"), []byte("package agentink\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rSelf := ink("/tmp/ink-offline.sock", nil, embedRepo, "", testCmdSpec, testSubcmdSync, "--dir", ".", "--agent", "agents")
	if rSelf.code == clikit.ExitOK || !strings.Contains(rSelf.stderr, "skills_embed.go") {
		t.Fatalf("expected self-sync refusal on skills_embed.go repo, got %+v", rSelf)
	}
}
