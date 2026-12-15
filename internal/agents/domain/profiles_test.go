package domain_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain"
)

func TestProfiles_DefaultAgyAndAllowlistGuardrails(t *testing.T) {
	t.Parallel()

	cat, err := domain.LoadProfiles("")
	if err != nil {
		t.Fatalf("LoadProfiles default: %v", err)
	}

	// Built-in agy profile must pass --prompt-interactive=<prompt> (equals form) so leading '-' is safe.
	prof, argv, _, err := cat.BuildCommand("", "gemini-3-pro", "high", "-dangerous-looking-prompt")
	if err != nil {
		t.Fatalf("BuildCommand default agy: %v", err)
	}

	if prof.ID != testProfileAgy || argv[0] != testProfileAgy {
		t.Fatalf("unexpected profile/argv: %+v %v", prof, argv)
	}

	if !slices.Contains(argv, "--prompt-interactive=-dangerous-looking-prompt") {
		t.Fatalf("expected equals-form --prompt-interactive=<prompt>, got %v", argv)
	}

	// Unknown profile refused.
	if _, _, _, err := cat.BuildCommand("unknown-cli", "", "", "hello"); !errors.Is(err, domain.ErrUnknownProfile) {
		t.Fatalf("unknown profile err = %v, want ErrUnknownProfile", err)
	}

	// Leading '-' flag injection in model or effort refused.
	if _, _, _, err := cat.BuildCommand(testProfileAgy, "--dangerously-skip-permissions", "high", "hi"); !errors.Is(err, domain.ErrForbiddenFlag) {
		t.Fatalf("flag injection in model err = %v, want ErrForbiddenFlag", err)
	}

	// Prompt > 16 KB refused.
	if _, _, _, err := cat.BuildCommand(testProfileAgy, "", "", strings.Repeat("a", domain.MaxPromptBytes+1)); !errors.Is(err, domain.ErrPromptTooLarge) {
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

	if _, err := domain.LoadProfiles(badPath); !errors.Is(err, domain.ErrForbiddenFlag) {
		t.Fatalf("forbidden flag in profiles.json err = %v, want ErrForbiddenFlag", err)
	}

	// Custom valid profile with allowlisted models works.
	goodPath := filepath.Join(t.TempDir(), "profiles-ok.json")

	const goodJSON = `{"profiles":[{"id":"claude","label":"Claude Code","binary":"claude","model_flag":"--model","allowed_models":["opus","sonnet"]}]}`
	if err := os.WriteFile(goodPath, []byte(goodJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	custom, err := domain.LoadProfiles(goodPath)
	if err != nil {
		t.Fatalf("LoadProfiles custom: %v", err)
	}

	if _, _, _, err := custom.BuildCommand("claude", "haiku", "", "work"); !errors.Is(err, domain.ErrForbiddenFlag) {
		t.Fatalf("disallowed model err = %v, want ErrForbiddenFlag", err)
	}

	_, argv, _, err := custom.BuildCommand("claude", "opus", "", "work")
	if err != nil || !slices.Contains(argv, "opus") || !slices.Contains(argv, "--") {
		t.Fatalf("custom claude argv = %v, err = %v", argv, err)
	}
}
