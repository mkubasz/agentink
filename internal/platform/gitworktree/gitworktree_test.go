package gitworktree_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()

	fixed := []string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}

	out, err := exec.CommandContext(t.Context(), "git", append(fixed, args...)...).CombinedOutput() //nolint:gosec // the test's own arguments
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newRepo is a repository with one commit and one file that nobody committed.
func newRepo(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	git(t, dir, "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "app", "a.txt"), "committed\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	write(t, filepath.Join(dir, "new.txt"), "not committed\n")

	return dir
}

func TestCreate_FromTheCommitOnABranchOfItsOwn(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	base := git(t, repo, "rev-parse", "HEAD")

	from, err := gitworktree.ReadBase(t.Context(), repo)
	if err != nil || from != (gitworktree.Base{Commit: base, Prefix: "."}) {
		t.Fatalf("ReadBase = %+v, %v, want %q", from, err, base)
	}

	head := from.Commit

	write(t, filepath.Join(repo, "app", "a.txt"), "later\n") // the mission starts from what was read, not from what came after
	git(t, repo, "commit", "-q", "-a", "-m", "later")

	w := gitworktree.At(repo, "M1")
	if w.Dir != filepath.Join(repo, ".agentink", "worktrees", "M1") || w.Branch != "agentink/M1" {
		t.Fatalf("At = %+v", w)
	}

	if err := gitworktree.Create(t.Context(), repo, w, head); err != nil {
		t.Fatal(err)
	}

	if got := git(t, w.Dir, "rev-parse", "HEAD"); got != head {
		t.Errorf("the worktree is at %s, want %s", got, head)
	}

	if got := git(t, w.Dir, "symbolic-ref", "--short", "HEAD"); got != w.Branch {
		t.Errorf("the worktree is on %s, want %s", got, w.Branch)
	}

	if got := git(t, w.Dir, "status", "--porcelain"); got != "" {
		t.Errorf("the worktree is not clean:\n%s", got)
	}

	if got := git(t, repo, "status", "--porcelain"); got != "?? new.txt" {
		t.Errorf("the project's folder shows the worktree:\n%s", got)
	}

	if err := gitworktree.Create(t.Context(), repo, gitworktree.At(repo, "M2"), head); err != nil {
		t.Fatalf("a second one: %v", err)
	}

	exclude, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude")) //nolint:gosec // the test's own repository
	if err != nil || strings.Count(string(exclude), "/.agentink/worktrees\n") != 1 {
		t.Errorf("exclude = %q, %v, want the folder once", exclude, err)
	}
}

// spyOnGit makes the repository name a program wherever git runs one without being
// asked, filters aside. It writes ran.
func spyOnGit(t *testing.T, repo, ran string) {
	t.Helper()

	git(t, repo, "config", "core.fsmonitor", "echo monitor >>'"+ran+"'; false")
	git(t, repo, "config", "hook.a=spy.command", "echo hook of the settings >>'"+ran+"'; true")

	for _, event := range []string{"post-checkout", "reference-transaction", "post-index-change"} {
		git(t, repo, "config", "--add", "hook.a=spy.event", event)

		hook := filepath.Join(repo, ".git", "hooks", event)
		write(t, hook, "#!/bin/sh\necho "+event+" >>'"+ran+"'\n")

		if err := os.Chmod(hook, 0o700); err != nil { //nolint:gosec // a hook has to be a program
			t.Fatal(err)
		}
	}
}

// The programs that a repository brings are the owner's to run, not the hub's.
func TestCreate_RunsNoHook(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	ran := filepath.Join(t.TempDir(), "ran")
	spyOnGit(t, repo, ran)

	if err := gitworktree.Create(t.Context(), repo, gitworktree.At(repo, "M1"), git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	if by, err := os.ReadFile(ran); err == nil { //nolint:gosec // the test's own file
		t.Errorf("programs of the repository ran:\n%s", by)
	}
}

// What git says is kept with the mission and shown on its card.
func TestCreate_SaysTheEndOfALongFailure(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	write(t, filepath.Join(repo, ".gitattributes"), "app/a.txt filter=x\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "a filter")
	git(t, repo, "config", "filter.x.required", "true")
	git(t, repo, "config", "filter.x.smudge", "yes noise | head -n 9000 >&2; false")

	err := gitworktree.Create(t.Context(), repo, gitworktree.At(repo, "M1"), git(t, repo, "rev-parse", "HEAD"))
	if err == nil || len(err.Error()) > 3000 || !strings.Contains(err.Error(), "smudge filter x failed") {
		t.Errorf("Create = %.4000v, want the end of what git says", err)
	}
}

// In a clone that left its files at the server git gets those of the worktree there.
func TestCreate_FromAPartialClone(t *testing.T) {
	t.Parallel()

	server, repo := newRepo(t), filepath.Join(t.TempDir(), "clone")
	git(t, server, "config", "uploadpack.allowFilter", "true")
	git(t, server, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+server, repo)

	w := gitworktree.At(repo, "M1")
	if err := gitworktree.Create(t.Context(), repo, w, git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(w.Dir, "app", "a.txt")); err != nil {
		t.Error(err)
	}
}

func TestCreate_ProjectInsideARepository(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	project := filepath.Join(repo, "app")
	w := gitworktree.At(project, "M1")

	from, err := gitworktree.ReadBase(t.Context(), project)
	if err != nil || from.Prefix != "app" {
		t.Fatalf("ReadBase = %+v, %v, want the prefix app", from, err)
	}

	if err := gitworktree.Create(t.Context(), project, w, from.Commit); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(w.Dir, from.Prefix, "a.txt")); err != nil {
		t.Errorf("the project's file is not where the prefix says: %v", err)
	}

	if got := git(t, repo, "status", "--porcelain"); got != "?? new.txt" {
		t.Errorf("the repository shows the worktree:\n%s", got)
	}
}

func TestCreate_Refused(t *testing.T) {
	t.Parallel()

	plain := t.TempDir()
	if gitworktree.InRepository(plain) {
		t.Error("a folder without git is taken for a repository")
	}

	if _, err := gitworktree.ReadBase(t.Context(), plain); !errors.Is(err, gitworktree.ErrNotARepository) {
		t.Errorf("a folder without git gives %v", err)
	}

	empty := t.TempDir()
	git(t, empty, "init", "-q")

	if _, err := gitworktree.ReadBase(t.Context(), empty); !errors.Is(err, gitworktree.ErrNoCommit) {
		t.Errorf("a repository without a commit gives %v", err)
	}

	repo := newRepo(t)
	write(t, filepath.Join(repo, "new", "b.txt"), "a folder that nobody committed\n")

	if _, err := gitworktree.ReadBase(t.Context(), filepath.Join(repo, "new")); !errors.Is(err, gitworktree.ErrNoCommit) {
		t.Errorf("a folder without a commit gives %v", err)
	}

	head := git(t, repo, "rev-parse", "HEAD")
	w := gitworktree.At(repo, "M1")
	write(t, filepath.Join(w.Dir, "mine.txt"), "somebody's file\n")

	if err := gitworktree.Create(t.Context(), repo, w, head); err == nil {
		t.Error("a folder with somebody's files was taken")
	}

	if _, err := os.Stat(filepath.Join(w.Dir, "mine.txt")); err != nil {
		t.Errorf("the file that was there: %v", err)
	}

	other := gitworktree.At(repo, "M2")
	git(t, repo, "branch", other.Branch)

	if err := gitworktree.Create(t.Context(), repo, other, head); err == nil || !strings.Contains(err.Error(), other.Branch) {
		t.Errorf("a branch that is there already gives %v", err)
	}

	if git(t, repo, "branch", "--list", other.Branch) == "" {
		t.Error("the refusal took the branch")
	}
}

// What a filter wrote for the working copy is not a change that somebody made, for a
// reader that runs no filter.
func TestCreate_FilteredFilesAreNoChanges(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	w := gitworktree.At(repo, "M1")

	git(t, repo, "config", "filter.big.clean", "sed 's/^big://'")
	git(t, repo, "config", "filter.big.smudge", "sed 's/^/big:/'")
	write(t, filepath.Join(repo, ".gitattributes"), "*.bin filter=big\n")

	for _, name := range []string{"a.bin", "b.bin", "c.bin"} {
		write(t, filepath.Join(repo, name), "big:"+name+"\n")
	}

	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "filtered files")

	// The files and git's index are then of the same second, the hard case.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))

	if err := gitworktree.Create(t.Context(), repo, w, git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	if got, err := os.ReadFile(filepath.Join(w.Dir, "a.bin")); err != nil || string(got) != "big:a.bin\n" {
		t.Fatalf("a.bin = %q, %v, want what the filter writes", got, err)
	}

	left, err := gitworktree.Inspect(t.Context(), w)
	if err != nil || left.Uncommitted != 0 {
		t.Errorf("Inspect = %+v, %v, want nothing changed", left, err)
	}

	if _, err := gitworktree.Remove(t.Context(), w); err != nil {
		t.Errorf("Remove = %v", err)
	}
}

// Stopped halfway, nothing stays that the next one would take for a whole directory.
func TestCreate_StoppedLeavesNothing(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	w := gitworktree.At(repo, "M1")
	started := filepath.Join(repo, ".git", "started")

	write(t, filepath.Join(repo, ".gitattributes"), "slow.txt filter=slow\n")
	write(t, filepath.Join(repo, "slow.txt"), "slow\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "a file that takes its time")
	git(t, repo, "config", "filter.slow.smudge", "touch '"+started+"'; sleep 1; cat")

	head := git(t, repo, "rev-parse", "HEAD")

	if gitworktree.Made(w.Dir) {
		t.Error("a directory that is not there counts as made")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)

	go func() { done <- gitworktree.Create(ctx, repo, w, head) }()

	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("git never came to the slow file")
		}
	}

	if gitworktree.Made(w.Dir) {
		t.Error("a directory counts as made while git writes its files")
	}

	cancel()

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Create = %v, want canceled", err)
	}

	if _, err := os.Stat(w.Dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the directory: %v, want none", err)
	}

	if got := git(t, repo, "branch", "--list", w.Branch); got != "" {
		t.Errorf("the branch stays: %s", got)
	}
}

// Without its .git file, or without what the repository knows of it, git takes the
// directory for a part of the project's checkout around it, or for nothing.
func TestIsCheckout(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	if !gitworktree.IsCheckout(w.Dir) {
		t.Error("a whole worktree is none")
	}

	known := filepath.Join(repo, ".git", "worktrees", "M1")
	if err := os.Rename(known, known+"-away"); err != nil {
		t.Fatal(err)
	}

	if gitworktree.IsCheckout(w.Dir) {
		t.Error("a worktree that the repository has forgotten is one")
	}

	if err := os.Rename(known+"-away", known); err != nil {
		t.Fatal(err)
	}

	// As with worktree.useRelativePaths.
	write(t, filepath.Join(w.Dir, ".git"), "gitdir: ../../../.git/worktrees/M1\n")

	if !gitworktree.IsCheckout(w.Dir) {
		t.Error("a worktree with a relative path to its repository is none")
	}

	if err := os.Remove(filepath.Join(w.Dir, ".git")); err != nil {
		t.Fatal(err)
	}

	if gitworktree.IsCheckout(w.Dir) {
		t.Error("a directory without its .git file is one")
	}
}

// Somebody may lock a whole worktree for a reason of their own.
func TestMade_LockedBySomebody(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	if git(t, repo, "worktree", "lock", "--reason", "mine", w.Dir); !gitworktree.Made(w.Dir) {
		t.Error("the directory does not count as made")
	}
}

func TestAround(t *testing.T) {
	t.Parallel()

	root := gitworktree.At("/p", "M1").Dir

	for dir, want := range map[string]string{
		root: root, root + "/app/sub": root, "/p/.agentink/worktrees": "", "/p": "", "/p/worktrees/M1": "", "": "",
	} {
		if got, ok := gitworktree.Around(dir); got != want || ok != (want != "") {
			t.Errorf("Around(%q) = %q, %v, want %q", dir, got, ok, want)
		}
	}
}
