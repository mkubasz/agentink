package profiles_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/profiles"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
)

func TestProfiles_DefaultAgyAndAllowlistGuardrails(t *testing.T) {
	t.Parallel()

	cat, err := profiles.LoadProfiles("")
	if err != nil {
		t.Fatalf("LoadProfiles default: %v", err)
	}

	// Built-in agy profile must pass --prompt-interactive=<prompt> (equals form) so leading '-' is safe.
	prof, argv, _, err := cat.BuildCommand("", "gemini-4-neon-high", "high", "-dangerous-looking-prompt")
	if err != nil {
		t.Fatalf("BuildCommand default agy: %v", err)
	}

	if prof.ID != testProfileAgy || argv[0] != testProfileAgy {
		t.Fatalf("unexpected profile/argv: %+v %v", prof, argv)
	}

	if !slices.Contains(argv, "--prompt-interactive=-dangerous-looking-prompt") {
		t.Fatalf("expected equals-form --prompt-interactive=<prompt>, got %v", argv)
	}

	// Stale model names from older agy releases are refused by the allowlist.
	if _, _, _, err := cat.BuildCommand(testProfileAgy, "gemini-3-pro", "", "hi"); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("stale agy model err = %v, want ErrForbiddenFlag", err)
	}

	// Unknown profile refused.
	if _, _, _, err := cat.BuildCommand("unknown-cli", "", "", "hello"); !errors.Is(err, runtime.ErrUnknownProfile) {
		t.Fatalf("unknown profile err = %v, want ErrUnknownProfile", err)
	}

	// Leading '-' flag injection in model or effort refused.
	if _, _, _, err := cat.BuildCommand(testProfileAgy, "--dangerously-skip-permissions", "high", "hi"); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("flag injection in model err = %v, want ErrForbiddenFlag", err)
	}

	// Prompt > 16 KB refused.
	if _, _, _, err := cat.BuildCommand(testProfileAgy, "", "", strings.Repeat("a", profiles.MaxPromptBytes+1)); !errors.Is(err, runtime.ErrPromptTooLarge) {
		t.Fatalf("oversized prompt err = %v, want ErrPromptTooLarge", err)
	}
}

func TestProfiles_CustomCatalogGuardrails(t *testing.T) {
	t.Parallel()

	// Custom profiles.json with forbidden --dangerously-skip-permissions is rejected on load.
	badPath := filepath.Join(t.TempDir(), "profiles.json")

	const badJSON = `{"profiles":[{"id":"claude","binary":"claude","args":["--dangerously-skip-permissions"]}]}`
	if err := os.WriteFile(badPath, []byte(badJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := profiles.LoadProfiles(badPath); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("forbidden flag in profiles.json err = %v, want ErrForbiddenFlag", err)
	}

	// Custom valid profile with allowlisted models works.
	goodPath := filepath.Join(t.TempDir(), "profiles-ok.json")

	const goodJSON = `{"profiles":[{"id":"claude","label":"Claude Code","binary":"claude","model_flag":"--model","allowed_models":["opus","sonnet"]}]}`
	if err := os.WriteFile(goodPath, []byte(goodJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	custom, err := profiles.LoadProfiles(goodPath)
	if err != nil {
		t.Fatalf("LoadProfiles custom: %v", err)
	}

	if _, _, _, err := custom.BuildCommand("claude", "haiku", "", "work"); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("disallowed model err = %v, want ErrForbiddenFlag", err)
	}

	_, argv, _, err := custom.BuildCommand("claude", testModelOpus, "", "work")
	if err != nil || !slices.Contains(argv, "opus") || !slices.Contains(argv, "--") {
		t.Fatalf("custom claude argv = %v, err = %v", argv, err)
	}
}

func TestProfiles_DefaultClaudeCode(t *testing.T) {
	t.Parallel()

	cat := profiles.DefaultProfilesCatalog()

	// Built-in Claude Code profile: alias model, effort, prompt after "--".
	_, argv, _, err := cat.BuildCommand("claude", "", "", "-review this")
	if err != nil {
		t.Fatalf("BuildCommand claude: %v", err)
	}

	want := []string{"claude", testFlagModel, testModelOpus, "--effort", "high", "--", "-review this"}
	if !slices.Equal(argv, want) {
		t.Fatalf("claude argv = %v, want %v", argv, want)
	}

	if _, _, _, err := cat.BuildCommand("claude", "gemini-4-neon-high", "", "hi"); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("agy model on claude err = %v, want ErrForbiddenFlag", err)
	}

	if _, _, _, err := cat.BuildCommand("claude", "sonnet", "none", "hi"); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("effort none on claude err = %v, want ErrForbiddenFlag", err)
	}
}

func TestProfiles_SkipPermissionsOptIn(t *testing.T) {
	t.Parallel()

	cat := profiles.DefaultProfilesCatalog()

	_, agyArgv, _, err := cat.BuildCommandWithOptions(testProfileAgy, "", "", "run checks", profiles.CommandOptions{SkipPermissions: true})
	if err != nil {
		t.Fatalf("agy BuildCommandWithOptions: %v", err)
	}

	if !slices.Contains(agyArgv, "--dangerously-skip-permissions") {
		t.Fatalf("agy argv missing --dangerously-skip-permissions: %v", agyArgv)
	}

	_, claudeArgv, _, err := cat.BuildCommandWithOptions("claude", "sonnet", "high", "fix bug", profiles.CommandOptions{SkipPermissions: true})
	if err != nil {
		t.Fatalf("claude BuildCommandWithOptions: %v", err)
	}

	wantClaude := []string{"claude", testFlagModel, "sonnet", "--effort", "high", "--dangerously-skip-permissions", "--", "fix bug"}
	if !slices.Equal(claudeArgv, wantClaude) {
		t.Fatalf("claude argv = %v, want %v", claudeArgv, wantClaude)
	}
}

func TestProfiles_DefaultPi(t *testing.T) {
	t.Parallel()

	cat := profiles.DefaultProfilesCatalog()

	_, argv, _, err := cat.BuildCommand("pi", "", "", "-review this")
	if err != nil {
		t.Fatalf("BuildCommand pi: %v", err)
	}

	want := []string{"pi", testFlagModel, "gemini-4-neon", "--thinking", "high", "--", "-review this"}
	if !slices.Equal(argv, want) {
		t.Fatalf("pi argv = %v, want %v", argv, want)
	}

	// Pi uses --session for resume and ignores SkipPermissions (no --dangerously-skip-permissions).
	_, resumeArgv, _, err := cat.BuildCommandWithOptions("pi", "google-ai-ultra/gemini-4-carbon", "low", "continue", profiles.CommandOptions{
		SkipPermissions: true,
		ResumeSessionID: "sess-123",
	})
	if err != nil {
		t.Fatalf("BuildCommandWithOptions pi: %v", err)
	}

	wantResume := []string{"pi", testFlagModel, "google-ai-ultra/gemini-4-carbon", "--thinking", "low", "--session", "sess-123", "--", "continue"}
	if !slices.Equal(resumeArgv, wantResume) {
		t.Fatalf("pi resume argv = %v, want %v", resumeArgv, wantResume)
	}

	if _, _, _, err := cat.BuildCommand("pi", "gemini-4-neon", "none", "hi"); !errors.Is(err, runtime.ErrForbiddenFlag) {
		t.Fatalf("effort none on pi err = %v, want ErrForbiddenFlag", err)
	}
}

const testSkipPermFlag = "--dangerously-skip-permissions"

func TestBuildCommandWithOptions_AutoExitAndPrepArgs(t *testing.T) {
	t.Parallel()

	cat := profiles.DefaultProfilesCatalog()

	assertAutoExitModes(t, cat)
	assertPrepModes(t, cat)

	preamble := profiles.MissionProtocolPreamble(profiles.MissionProtocolContext{ProjectSlug: "demo", Cwd: "/tmp/demo"})
	if !strings.Contains(preamble, "agentink-cli mission finish") {
		t.Fatalf("MissionProtocolPreamble missing finish guidance:\n%s", preamble)
	}
}

func assertAutoExitModes(t *testing.T, cat *profiles.Catalog) {
	t.Helper()

	for _, id := range []string{"agy", "claude"} {
		if _, _, _, err := cat.BuildCommandWithOptions(id, "", "", "run unattended", profiles.CommandOptions{
			AutoExit: true, SkipPermissions: false,
		}); !errors.Is(err, runtime.ErrAutoExitRequiresSkipPermissions) {
			t.Fatalf("%s auto_exit without skip_permissions err = %v, want ErrAutoExitRequiresSkipPermissions", id, err)
		}
	}

	assertArgvContains(t, cat, "agy", "run unattended", profiles.CommandOptions{AutoExit: true, SkipPermissions: true},
		[]string{testSkipPermFlag, "--print=run unattended"}, []string{"--prompt-interactive=run unattended"})
	assertArgvContains(t, cat, "claude", "run unattended", profiles.CommandOptions{AutoExit: true, SkipPermissions: true},
		[]string{"-p", testSkipPermFlag}, nil)
	assertArgvContains(t, cat, "pi", "run unattended", profiles.CommandOptions{AutoExit: true, SkipPermissions: false},
		[]string{"-p"}, []string{testSkipPermFlag})
}

func assertPrepModes(t *testing.T, cat *profiles.Catalog) {
	t.Helper()

	assertArgvContains(t, cat, "agy", "prep prompt", profiles.CommandOptions{PreClarify: true, SkipPermissions: true},
		[]string{"--mode", "plan", "--output-format", "text", "--print=prep prompt"}, []string{testSkipPermFlag})
	assertArgvContains(t, cat, "claude", "prep prompt", profiles.CommandOptions{PreClarify: true, SkipPermissions: true},
		[]string{"-p", "--no-session-persistence", "--permission-mode", "plan", "--permission-prompts", "none", "--disallowedTools", "Edit,Write,NotebookEdit,Bash", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`},
		[]string{testSkipPermFlag})
	assertArgvContains(t, cat, "pi", "prep prompt", profiles.CommandOptions{PreClarify: true},
		[]string{"--no-session", "--tools", "read,grep,find,ls", "-p", "prep prompt"}, []string{testSkipPermFlag})
}

func assertArgvContains(t *testing.T, cat *profiles.Catalog, id, prompt string, opts profiles.CommandOptions, want, forbid []string) {
	t.Helper()

	_, argv, _, err := cat.BuildCommandWithOptions(id, "", "", prompt, opts)
	if err != nil {
		t.Fatalf("%s BuildCommandWithOptions: %v", id, err)
	}

	for _, w := range want {
		if !slices.Contains(argv, w) {
			t.Fatalf("%s argv missing %q: %v", id, w, argv)
		}
	}

	for _, f := range forbid {
		if slices.Contains(argv, f) {
			t.Fatalf("%s argv must not contain %q: %v", id, f, argv)
		}
	}
}
