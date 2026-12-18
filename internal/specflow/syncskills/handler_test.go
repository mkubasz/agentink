package syncskills_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

const testSourceEmbedded = "embedded"

func sampleSourceFS() fstest.MapFS {
	return fstest.MapFS{
		"ink/SKILL.md":                    {Data: []byte("# ink v2\n")},
		"spec/SKILL.md":                   {Data: []byte("# spec stub v2\n")},
		"spec-new/SKILL.md":               {Data: []byte("# spec-new stub v2\n")},
		"spec-flow/SKILL.md":              {Data: []byte("# spec-flow v2\n")},
		"spec-flow/scripts/flow.sh":       {Data: []byte("#!/bin/sh\necho flow v2\n")},
		"spec-flow/commands/spec.md":      {Data: []byte("# /spec v2\n")},
		"spec-flow/commands/spec-new.md":  {Data: []byte("# /spec-new v2\n")},
		"spec-flow/references/formats.md": {Data: []byte("# formats v2\n")},
		// Non-managed third-party skill should never be synced.
		"agent-browser/SKILL.md": {Data: []byte("# unrelated\n")},
		// Hidden file should be ignored.
		"spec-flow/.DS_Store": {Data: []byte("junk")},
	}
}

func TestSync_GlobalAutoDetectOnlyExistingAgents(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	mustMkdirAll(t, filepath.Join(home, ".claude", "skills", "custom-skill"))
	mustMkdirAll(t, filepath.Join(home, ".claude", "commands"))
	mustMkdirAll(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "ink-app-builder"))

	mustWriteFile(t, filepath.Join(home, ".claude", "skills", "custom-skill", "SKILL.md"), "keep-me")
	mustWriteFile(t, filepath.Join(home, ".claude", "commands", "my-custom.md"), "keep-cmd")
	mustWriteFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "ink-app-builder", "SKILL.md"), "keep-android")

	res, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
	})
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	// Only claude and agy existed; .agents and .codex must not be created.
	if len(res.Targets) != 2 {
		t.Fatalf("targets = %d (%+v), want 2", len(res.Targets), res.Targets)
	}

	if res.Targets[0].Agent != syncskills.AgentClaude || res.Targets[1].Agent != syncskills.AgentAgy {
		t.Fatalf("agents = [%s, %s], want [claude, agy]", res.Targets[0].Agent, res.Targets[1].Agent)
	}

	// Claude gets ink + spec-flow skills and commands/spec*.md, NOT Codex spec* stubs.
	assertFileContent(t, filepath.Join(home, ".claude", "skills", "spec-flow", "SKILL.md"), "# spec-flow v2\n")
	assertFileContent(t, filepath.Join(home, ".claude", "skills", "ink", "SKILL.md"), "# ink v2\n")
	assertFileContent(t, filepath.Join(home, ".claude", "commands", "spec.md"), "# /spec v2\n")
	assertFileContent(t, filepath.Join(home, ".claude", "commands", "spec-new.md"), "# /spec-new v2\n")
	assertNotExists(t, filepath.Join(home, ".claude", "skills", "spec"))
	assertNotExists(t, filepath.Join(home, ".claude", "skills", "spec-new"))
	assertNotExists(t, filepath.Join(home, ".claude", "skills", "agent-browser"))
	assertNotExists(t, filepath.Join(home, ".claude", "skills", "spec-flow", ".DS_Store"))

	// Agy gets ink + spec-flow + spec* stubs.
	assertFileContent(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "spec-flow", "scripts", "flow.sh"), "#!/bin/sh\necho flow v2\n")
	assertFileContent(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "spec", "SKILL.md"), "# spec stub v2\n")
	assertFileContent(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "spec-new", "SKILL.md"), "# spec-new stub v2\n")
	assertFileContent(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "ink", "SKILL.md"), "# ink v2\n")

	// Unrelated third-party skills/commands and undetected agent dirs are untouched.
	assertFileContent(t, filepath.Join(home, ".claude", "skills", "custom-skill", "SKILL.md"), "keep-me")
	assertFileContent(t, filepath.Join(home, ".claude", "commands", "my-custom.md"), "keep-cmd")
	assertFileContent(t, filepath.Join(home, ".gemini", "antigravity-cli", "skills", "ink-app-builder", "SKILL.md"), "keep-android")
	assertNotExists(t, filepath.Join(home, ".agents"))
	assertNotExists(t, filepath.Join(home, ".codex"))

	// Second run is idempotent -> up_to_date.
	res2, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
	})
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	for _, tr := range res2.Targets {
		if tr.Status != syncskills.StatusUpToDate || tr.Added != 0 || tr.Updated != 0 || tr.Removed != 0 {
			t.Errorf("second run %s not up_to_date: %+v", tr.Agent, tr)
		}
	}
}

func TestSync_GlobalNoneDetectedAndAllInstallsFromScratch(t *testing.T) {
	t.Parallel()

	home := t.TempDir()

	// Default mode with no agent directories -> empty targets, nothing created.
	empty, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
	})
	if err != nil {
		t.Fatalf("Sync empty: %v", err)
	}

	if len(empty.Targets) != 0 {
		t.Fatalf("expected 0 targets when none exist, got %+v", empty.Targets)
	}

	// --all creates and syncs all 4 global agents.
	allRes, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
		All:         true,
	})
	if err != nil {
		t.Fatalf("Sync --all: %v", err)
	}

	gotAgents := make([]string, 0, len(allRes.Targets))
	for _, tr := range allRes.Targets {
		gotAgents = append(gotAgents, tr.Agent)
	}

	wantAgents := []string{syncskills.AgentAgents, syncskills.AgentClaude, syncskills.AgentAgy, syncskills.AgentPi, syncskills.AgentCodex}
	if !slices.Equal(gotAgents, wantAgents) {
		t.Fatalf("agents = %v, want %v", gotAgents, wantAgents)
	}

	assertFileContent(t, filepath.Join(home, ".agents", "skills", "spec-flow", "SKILL.md"), "# spec-flow v2\n")
	assertFileContent(t, filepath.Join(home, ".pi", "agent", "skills", "spec-flow", "SKILL.md"), "# spec-flow v2\n")
	assertFileContent(t, filepath.Join(home, ".codex", "skills", "spec", "SKILL.md"), "# spec stub v2\n")
}

func TestSync_UpdatesRemovesStaleAndRespectsDryRun(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	sfDir := filepath.Join(home, ".agents", "skills", "spec-flow")
	mustMkdirAll(t, filepath.Join(sfDir, "old-sub"))
	mustWriteFile(t, filepath.Join(sfDir, "SKILL.md"), "# old spec-flow\n")
	mustWriteFile(t, filepath.Join(sfDir, "old-sub", "obsolete.md"), "delete me")

	// Dry run must plan changes without modifying disk.
	dry, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("dry-run Sync: %v", err)
	}

	if len(dry.Targets) != 1 || dry.Targets[0].Status != syncskills.StatusWouldSync {
		t.Fatalf("dry-run targets = %+v", dry.Targets)
	}

	if dry.Targets[0].Updated != 1 || dry.Targets[0].Removed != 1 {
		t.Fatalf("dry-run counts = %+v, want updated=1 removed=1", dry.Targets[0])
	}

	// Disk is untouched after dry-run.
	assertFileContent(t, filepath.Join(sfDir, "SKILL.md"), "# old spec-flow\n")
	assertFileContent(t, filepath.Join(sfDir, "old-sub", "obsolete.md"), "delete me")

	// Real sync applies update, removes stale file, and prunes empty stale dir.
	realRes, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
	})
	if err != nil {
		t.Fatalf("real Sync: %v", err)
	}

	if realRes.Targets[0].Status != syncskills.StatusSynced || realRes.Targets[0].Updated != 1 || realRes.Targets[0].Removed != 1 {
		t.Fatalf("real targets = %+v", realRes.Targets)
	}

	assertFileContent(t, filepath.Join(sfDir, "SKILL.md"), "# spec-flow v2\n")
	assertNotExists(t, filepath.Join(sfDir, "old-sub", "obsolete.md"))
	assertNotExists(t, filepath.Join(sfDir, "old-sub"))
}

func TestSync_ProjectPreservesIntraRepoSymlinksAndReplacesStaleExternalSymlink(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	mustMkdirAll(t, filepath.Join(repo, ".agents", "skills", "spec-flow", "commands"))
	mustMkdirAll(t, filepath.Join(repo, ".agents", "skills", "ink"))
	mustMkdirAll(t, filepath.Join(repo, ".claude", "skills"))
	mustMkdirAll(t, filepath.Join(repo, ".claude", "commands"))

	// Write outdated file in .agents/skills/spec-flow so .agents gets updated first.
	mustWriteFile(t, filepath.Join(repo, ".agents", "skills", "spec-flow", "SKILL.md"), "# old\n")

	// Intra-repo symlinks in .claude pointing to .agents (just like the agentink repo itself).
	mustSymlink(t, "../../.agents/skills/spec-flow", filepath.Join(repo, ".claude", "skills", "spec-flow"))
	mustSymlink(t, "../../.agents/skills/ink", filepath.Join(repo, ".claude", "skills", "ink"))
	mustSymlink(t, "../../.agents/skills/spec-flow/commands/spec.md", filepath.Join(repo, ".claude", "commands", "spec.md"))

	// Sync repo: agents runs before claude, so claude's symlinks stay symlinks and report up-to-date!
	res, err := syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeProject,
		Root:        repo,
	})
	if err != nil {
		t.Fatalf("project Sync: %v", err)
	}

	if len(res.Targets) != 2 || res.Targets[0].Agent != syncskills.AgentAgents || res.Targets[1].Agent != syncskills.AgentClaude {
		t.Fatalf("targets = %+v", res.Targets)
	}

	assertIsSymlink(t, filepath.Join(repo, ".claude", "skills", "spec-flow"))
	assertIsSymlink(t, filepath.Join(repo, ".claude", "skills", "ink"))
	assertIsSymlink(t, filepath.Join(repo, ".claude", "commands", "spec.md"))
	assertFileContent(t, filepath.Join(repo, ".claude", "skills", "spec-flow", "SKILL.md"), "# spec-flow v2\n")

	// Now test an external stale symlink in global ~/.claude: it must be replaced with a copy
	// WITHOUT modifying the external target directory!
	home := t.TempDir()
	external := t.TempDir()
	mustWriteFile(t, filepath.Join(external, "SKILL.md"), "# external do not mutate\n")
	mustMkdirAll(t, filepath.Join(home, ".claude", "skills"))
	mustSymlink(t, external, filepath.Join(home, ".claude", "skills", "spec-flow"))

	_, err = syncskills.Sync(syncskills.Request{
		Source:      sampleSourceFS(),
		SourceLabel: testSourceEmbedded,
		Scope:       syncskills.ScopeGlobal,
		Root:        home,
	})
	if err != nil {
		t.Fatalf("global Sync over stale symlink: %v", err)
	}

	// External dir must NOT have been touched.
	assertFileContent(t, filepath.Join(external, "SKILL.md"), "# external do not mutate\n")
	// ~/.claude/skills/spec-flow must now be a real directory with updated content.
	info, err := os.Lstat(filepath.Join(home, ".claude", "skills", "spec-flow"))
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Fatalf("expected real dir after replacing stale symlink, got info=%v err=%v", info, err)
	}

	assertFileContent(t, filepath.Join(home, ".claude", "skills", "spec-flow", "SKILL.md"), "# spec-flow v2\n")
}

func TestResolveSourceDirAndParseAgents(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	mustWriteFile(t, filepath.Join(repo, ".agents", "skills", "spec-flow", "SKILL.md"), "# from repo\n")

	// Repo root works.
	srcFS, resolved, err := syncskills.ResolveSourceDir(repo)
	if err != nil {
		t.Fatalf("ResolveSourceDir(repo): %v", err)
	}

	if resolved != filepath.Join(repo, ".agents", "skills") || srcFS == nil {
		t.Fatalf("resolved = %q, want .agents/skills", resolved)
	}

	// Direct skills dir also works.
	if _, direct, err := syncskills.ResolveSourceDir(resolved); err != nil || direct != resolved {
		t.Fatalf("ResolveSourceDir(direct): got %q, %v", direct, err)
	}

	// Invalid dir fails with ErrInvalidSource.
	if _, _, err := syncskills.ResolveSourceDir(t.TempDir()); !errors.Is(err, syncskills.ErrInvalidSource) {
		t.Fatalf("expected ErrInvalidSource, got %v", err)
	}

	// ParseAgents validates, splits commas, deduplicates, and sorts canonically.
	agents, err := syncskills.ParseAgents([]string{"codex,claude", "agents,claude"})
	if err != nil {
		t.Fatalf("ParseAgents: %v", err)
	}

	if !slices.Equal(agents, []string{syncskills.AgentAgents, syncskills.AgentClaude, syncskills.AgentCodex}) {
		t.Fatalf("ParseAgents = %v", agents)
	}

	if _, err := syncskills.ParseAgents([]string{"unknown"}); !errors.Is(err, syncskills.ErrUnknownAgent) {
		t.Fatalf("expected ErrUnknownAgent, got %v", err)
	}
}

func mustMkdirAll(t *testing.T, p string) {
	t.Helper()

	if err := os.MkdirAll(p, 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
}

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(p))

	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink %s -> %s: %v", link, target, err)
	}
}

func assertFileContent(t *testing.T, p, want string) {
	t.Helper()

	b, err := os.ReadFile(p) //nolint:gosec // test TempDir path
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}

	if string(b) != want {
		t.Errorf("%s = %q, want %q", p, string(b), want)
	}
}

func assertNotExists(t *testing.T, p string) {
	t.Helper()

	if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected %s not to exist, got err=%v", p, err)
	}
}

func assertIsSymlink(t *testing.T, p string) {
	t.Helper()

	info, err := os.Lstat(p)
	if err != nil {
		t.Fatalf("lstat %s: %v", p, err)
	}

	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("expected %s to remain a symlink, mode=%v", p, info.Mode())
	}
}
