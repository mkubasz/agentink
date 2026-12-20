package hostd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

func missionsIn(t *testing.T, dir string) *missions {
	t.Helper()

	s, err := openMissions(&missions{limit: 2, now: time.Now, logger: slog.New(slog.DiscardHandler)}, dir)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

// TestMissions_StopBeforeCommitStartsNoAgent: the stop comes when the directory is
// ready and Rex was not asked yet, so nothing that could be cut is running.
func TestMissions_StopBeforeCommitStartsNoAgent(t *testing.T) {
	t.Parallel()

	s := missionsIn(t, t.TempDir())
	quit := false

	m, err := s.reserve(&hostpb.Launch{MissionId: "m1", Project: "agentink"}, func() { quit = true })
	if err != nil {
		t.Fatal(err)
	}

	s.askToStop(&hostpb.Stop{MissionId: "m1", Project: "agentink"})

	if err := s.commit(m, "boot-1"); !errors.Is(err, errStopped) || !quit || s.record(m).Asked {
		t.Fatalf("commit after a stop: %v, cut %v, %+v", err, quit, s.record(m))
	}
}

// TestMissions_ForgetsTheOldest keeps the last missions that ended, and each that
// lives or that the hub has not heard the end of.
func TestMissions_ForgetsTheOldest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := missionsIn(t, dir)

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}

	start := time.Now().UTC()
	add := func(id, status string, after int, told bool) {
		m := &mission{rec: missionRecord{ID: id, Status: status, Told: told, Changed: start.Add(time.Duration(after) * time.Second)}}
		s.all[id] = m

		if err := s.write(&m.rec); err != nil {
			t.Fatal(err)
		}
	}

	add("lives", domain.MissionStatusRunning, 0, true)
	add("untold", domain.MissionStatusStopped, 0, false)

	for i := range keepMissions + 2 {
		add(fmt.Sprintf("m%d", i), domain.MissionStatusFinished, i+1, true)
	}

	s.trim()

	for id, want := range map[string]bool{"lives": true, "untold": true, "m0": false, "m1": false, "m2": true} {
		if (s.find(id) != nil) != want {
			t.Errorf("%s is known: %v, want %v", id, !want, want)
		}
	}

	if again := missionsIn(t, dir); len(again.all) != keepMissions+2 {
		t.Errorf("the disk has %d missions", len(again.all))
	}
}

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
		if _, err := git(t.Context(), dir, args...); err != nil {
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

	began := time.Now()

	if _, err := git(ctx, dir, "update-ref", "refs/heads/one", "HEAD"); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}

	// The hook's own programs end with git; alone they would hold it until WaitDelay.
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("the stop took %s", took)
	}

	if _, err := git(t.Context(), dir, "update-ref", "refs/heads/one", "HEAD"); err != nil {
		t.Fatalf("after it: %v", err)
	}
}

// TestGit_HookLeavesAProgram: what a hook leaves running holds git's output open, and
// git itself is long done.
func TestGit_HookLeavesAProgram(t *testing.T) {
	t.Parallel()

	dir := gitWithHook(t, "post-checkout", "sleep 8 &")
	if _, err := git(t.Context(), dir, "checkout", "--quiet", "-b", "two"); err != nil {
		t.Fatal(err)
	}
}
