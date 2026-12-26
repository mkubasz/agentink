package projects

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAddress(t *testing.T) {
	t.Parallel()

	const github = "github.com acme/agentink"

	for url, want := range map[string]string{
		"https://github.com/acme/agentink.git":                  github,
		"https://github.com/acme/agentink/":                     github,
		"https://ola.nowak:s3cret@github.com/acme/agentink.git": github,
		"https://oauth2:s3cret@gitlab.com/acme/agentink":        "gitlab.com acme/agentink",
		"https://me:s3cret@git.example.com/agentink.git":        "git.example.com agentink",
		"git@github.com:acme/agentink.git":                      github,
		"git@github.com-work:acme/agentink.git":                 "github.com-work acme/agentink",
		"work:acme/agentink":                                    "work acme/agentink",
		"ssh://git@ssh.github.com:443/acme/agentink.git":        "ssh.github.com acme/agentink",
		"/srv/git/acme/agentink.git":                            " acme/agentink",
	} {
		if host, name := address(url); host+" "+name != want {
			t.Errorf("%s: %q %q", url, host, name)
		}
	}
}

// gitWithHook is a repository with a commit and one hook.
func gitWithHook(t *testing.T, name, script string) string {
	t.Helper()

	dir := t.TempDir()

	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main"},
		{"-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "--quiet", "--allow-empty", "-m", "first"},
	} {
		if _, err := Git(t.Context(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // a hook has to be executable
		t.Fatal(err)
	}

	return dir
}

// TestGit_StopLeavesNoLock: a killed git leaves its lock files, and each later launch
// of the spec is refused because of them.
func TestGit_StopLeavesNoLock(t *testing.T) {
	t.Parallel()

	// "came" is written only once the hook's program is there: one forked while the
	// group gets its SIGTERM would miss it and hold git's output until WaitDelay.
	dir := gitWithHook(t, "reference-transaction",
		`[ "$1" = prepared ] && [ ! -e came ] || exit 0; sleep 60 & echo $! >came.part && mv came.part came; wait; exit 0`)
	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		defer cancel()

		for range 500 {
			if _, err := os.Stat(filepath.Join(dir, "came")); err == nil {
				return
			}

			time.Sleep(10 * time.Millisecond)
		}
	}()

	if _, err := Git(ctx, dir, "update-ref", "refs/heads/one", "HEAD"); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}

	if _, err := Git(t.Context(), dir, "update-ref", "refs/heads/one", "HEAD"); err != nil {
		t.Fatalf("after it: %v", err)
	}
}

// TestGit_HookLeavesAProgram: what a hook leaves running holds git's output open, and
// git itself is long done.
func TestGit_HookLeavesAProgram(t *testing.T) {
	t.Parallel()

	dir := gitWithHook(t, "post-checkout", "sleep 8 &")
	if _, err := Git(t.Context(), dir, "checkout", "--quiet", "-b", "two"); err != nil {
		t.Fatal(err)
	}
}
