package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	ordersdomain "github.com/mkubasz/agentink/internal/orders/domain"
)

// What Claude Code is given: the prompt on its stdin, an end that asks for no JSON,
// and no CLAUDE.md of the owner's.
func TestImproveCompleter_WhatClaudeIsGiven(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + dir + "/args'\ncat > '" + dir + "/stdin'\nenv > '" + dir + "/env'\n" +
		`echo '{"type":"result","is_error":false,"result":"Tea."}'` + "\n"

	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil { //nolint:gosec // test fixture executable
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	got, _, _, err := improveCompleter{workDir: dir}.Complete(t.Context(), ordersdomain.ProviderClaude, "opus", "You judge.", "Is it tea?")
	if err != nil || got != "Tea." {
		t.Fatalf("%q, %v", got, err)
	}

	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // the test's own folder
		if err != nil {
			t.Fatal(err)
		}

		return string(raw)
	}

	if in := read("stdin"); !strings.Contains(in, "You judge.") || !strings.Contains(in, "Is it tea?") || !strings.HasSuffix(in, "Answer now.") {
		t.Errorf("stdin: %q", in)
	}

	if args := read("args"); strings.Contains(args, "tea") || !strings.Contains(args, "--strict-mcp-config") {
		t.Errorf("arguments: %q", args)
	}

	if env := read("env"); !strings.Contains(env, "CLAUDE_CODE_SAFE_MODE=1") || !strings.Contains(env, "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1") {
		t.Error("the owner's CLAUDE.md is read into the prompt")
	}
}
