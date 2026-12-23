package gitworktree_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// newWorktree is a repository with a worktree that nobody has worked in yet.
func newWorktree(t *testing.T) (repo string, w gitworktree.Worktree) {
	t.Helper()

	repo = newRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), "deps/\n*.log\n")
	git(t, repo, "add", ".gitignore")
	git(t, repo, "commit", "-q", "-m", "ignore")

	w = gitworktree.At(repo, "M1")
	if err := gitworktree.Create(t.Context(), repo, w, git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	return repo, w
}

// commit adds a file to the worktree's branch and returns the commit.
func commit(t *testing.T, dir, name string) string {
	t.Helper()

	write(t, filepath.Join(dir, name), name+"\n")
	git(t, dir, "add", name)
	git(t, dir, "commit", "-q", "-m", name)

	return git(t, dir, "rev-parse", "HEAD")
}

func isGone(t *testing.T, path string) bool {
	t.Helper()

	_, err := os.Lstat(path)

	return errors.Is(err, fs.ErrNotExist)
}

func TestRemove_WhatWouldBeLost(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		work func(t *testing.T, repo string, w gitworktree.Worktree)
		want gitworktree.Left
	}{
		"nothing": {work: func(*testing.T, string, gitworktree.Worktree) {}},
		"merged work": {work: func(t *testing.T, repo string, w gitworktree.Worktree) {
			t.Helper()
			commit(t, w.Dir, "b.txt")
			git(t, repo, "merge", "-q", "--no-ff", "-m", "merge", w.Branch)
		}},
		"a changed and a new file": {
			work: func(t *testing.T, _ string, w gitworktree.Worktree) {
				t.Helper()
				write(t, filepath.Join(w.Dir, "app", "a.txt"), "changed\n")
				write(t, filepath.Join(w.Dir, "sub", "one.txt"), "new\n")
				write(t, filepath.Join(w.Dir, "sub", "two.txt"), "new\n")
			},
			want: gitworktree.Left{Uncommitted: 1, Untracked: 2},
		},
		"commits that the project does not have": {
			work: func(t *testing.T, _ string, w gitworktree.Worktree) {
				t.Helper()
				commit(t, w.Dir, "b.txt")
				commit(t, w.Dir, "c.txt")
			},
			want: gitworktree.Left{Unmerged: 2},
		},
		"commits on no branch": {
			work: func(t *testing.T, _ string, w gitworktree.Worktree) {
				t.Helper()
				git(t, w.Dir, "checkout", "-q", "--detach")
				commit(t, w.Dir, "b.txt")
			},
			want: gitworktree.Left{Unmerged: 1},
		},
		"commits left on its own branch": {
			work: func(t *testing.T, _ string, w gitworktree.Worktree) {
				t.Helper()
				commit(t, w.Dir, "b.txt")
				git(t, w.Dir, "checkout", "-q", "--detach", "HEAD~1")
			},
			want: gitworktree.Left{Unmerged: 1},
		},
		"its branch renamed": {
			work: func(t *testing.T, _ string, w gitworktree.Worktree) {
				t.Helper()
				git(t, w.Dir, "branch", "-m", "mine")
				commit(t, w.Dir, "b.txt")
			},
			want: gitworktree.Left{Unmerged: 1},
		},
		"ignored files": {
			work: func(t *testing.T, _ string, w gitworktree.Worktree) {
				t.Helper()
				write(t, filepath.Join(w.Dir, "deps", "x", "1.txt"), "1\n")
				write(t, filepath.Join(w.Dir, "deps", "x", "2.txt"), "2\n")
				write(t, filepath.Join(w.Dir, "app", "run.log"), "log\n")
			},
			want: gitworktree.Left{Ignored: []string{"app/run.log", "deps/"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			repo, w := newWorktree(t)
			tt.work(t, repo, w)

			got, err := gitworktree.Inspect(t.Context(), w)
			if err != nil {
				t.Fatal(err)
			}

			slices.Sort(got.Ignored)

			if got.Uncommitted != tt.want.Uncommitted || got.Untracked != tt.want.Untracked || got.Unmerged != tt.want.Unmerged ||
				got.Gone || !slices.Equal(got.Ignored, tt.want.Ignored) {
				t.Errorf("Inspect = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRemove_TakesTheDirectoryAndItsMergedBranch(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	last := commit(t, w.Dir, "b.txt")
	git(t, repo, "merge", "-q", w.Branch)
	write(t, filepath.Join(w.Dir, "deps", "1.txt"), "ignored\n")

	got, err := gitworktree.Remove(t.Context(), w)
	if err != nil || got != (gitworktree.Removed{Commit: last, BranchDeleted: true}) {
		t.Fatalf("Remove = %+v, %v, want the commit %s and no branch", got, err, last)
	}

	if !isGone(t, w.Dir) {
		t.Error("the directory is still there")
	}

	if got := git(t, repo, "branch", "--list", w.Branch); got != "" {
		t.Errorf("the branch stays: %s", got)
	}

	if got := git(t, repo, "status", "--porcelain"); got != "?? new.txt" {
		t.Errorf("the project's folder changed:\n%s", got)
	}
}

// Git itself is the last to look: work that came after the question is not lost.
func TestRemove_GitRefusesWorkNobodyCommitted(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	write(t, filepath.Join(w.Dir, "late.txt"), "late\n")

	if _, err := gitworktree.Remove(t.Context(), w); err == nil {
		t.Fatal("a directory with a new file was removed")
	}

	if isGone(t, filepath.Join(w.Dir, "late.txt")) || git(t, repo, "branch", "--list", w.Branch) == "" {
		t.Error("the refusal took something away")
	}
}

func TestRemove_UnmergedBranchStays(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	last := commit(t, w.Dir, "b.txt")

	got, err := gitworktree.Remove(t.Context(), w)
	if err != nil || got != (gitworktree.Removed{Commit: last}) {
		t.Fatalf("Remove = %+v, %v, want the commit %s and the branch kept", got, err, last)
	}

	if tip := git(t, repo, "rev-parse", w.Branch); tip != last {
		t.Errorf("the branch is at %s, want %s", tip, last)
	}
}

func TestRemove_AlreadyGone(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	other := gitworktree.At(repo, "M2")

	if err := gitworktree.Create(t.Context(), repo, other, git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	last := commit(t, w.Dir, "b.txt")

	for _, dir := range []string{w.Dir, other.Dir} { // as with rm -r
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Remove(filepath.Dir(w.Dir)); err != nil {
		t.Fatal(err)
	}

	left, err := gitworktree.Inspect(t.Context(), w)
	if err != nil || !left.Gone || left.Unmerged != 0 {
		t.Fatalf("Inspect = %+v, %v, want only gone: its branch stays", left, err)
	}

	for range 2 { // the second time git knows nothing of it
		got, err := gitworktree.Remove(t.Context(), w)
		if err != nil || got != (gitworktree.Removed{Commit: last}) {
			t.Fatalf("Remove = %+v, %v, want the commit of its branch", got, err)
		}
	}

	if list := git(t, repo, "worktree", "list", "--porcelain"); !containsLine(list, "worktree "+other.Dir) || containsLine(list, "worktree "+w.Dir) {
		t.Errorf("git remembers:\n%s\nwant only the other mission's", list)
	}
}

// The commit is the one that the files on disk came from, also off the branch.
func TestRemove_DirectoryOffItsBranch(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	stood := git(t, repo, "rev-parse", "HEAD")
	commit(t, w.Dir, "b.txt")
	git(t, repo, "merge", "-q", w.Branch)
	git(t, w.Dir, "checkout", "-q", "--detach", stood)

	got, err := gitworktree.Remove(t.Context(), w)
	if err != nil || got != (gitworktree.Removed{Commit: stood, BranchDeleted: true}) {
		t.Errorf("Remove = %+v, %v, want the commit %s and no branch", got, err, stood)
	}
}

// Only "git knows nothing of it" is as good as removed, and only when nothing is there.
func TestRemove_GitsRefusalIsNotSuccess(t *testing.T) {
	t.Parallel()

	for name, prepare := range map[string]func(t *testing.T, repo string, w gitworktree.Worktree){
		"the owner has locked it": func(t *testing.T, repo string, w gitworktree.Worktree) {
			t.Helper()
			git(t, repo, "worktree", "lock", w.Dir)
		},
		"a locked one is gone from disk": func(t *testing.T, repo string, w gitworktree.Worktree) {
			t.Helper()
			git(t, repo, "worktree", "lock", w.Dir)

			if err := os.RemoveAll(w.Dir); err != nil {
				t.Fatal(err)
			}
		},
		"another repository lies there": func(t *testing.T, repo string, w gitworktree.Worktree) {
			t.Helper()

			if err := os.RemoveAll(w.Dir); err != nil {
				t.Fatal(err)
			}

			git(t, repo, "worktree", "prune")
			write(t, filepath.Join(w.Dir, "mine.txt"), "mine\n")
			git(t, w.Dir, "init", "-q")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			repo, w := newWorktree(t)
			prepare(t, repo, w)

			if got, err := gitworktree.Remove(t.Context(), w); err == nil {
				t.Errorf("Remove = %+v, want git's refusal", got)
			}

			if git(t, repo, "branch", "--list", w.Branch) == "" {
				t.Error("the refusal took the branch")
			}
		})
	}
}

// Stopped halfway, git leaves a directory that it will not remove any more.
func TestRemove_IsNotStoppedHalfway(t *testing.T) {
	t.Parallel()

	_, w := newWorktree(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if got, err := gitworktree.Remove(ctx, w); err != nil || !got.BranchDeleted || !isGone(t, w.Dir) {
		t.Errorf("Remove = %+v, %v, want it finished though nobody waits", got, err)
	}
}

func containsLine(text, line string) bool {
	return slices.Contains(strings.Split(text, "\n"), line)
}

// A project registered through a link has its worktrees under the link's name.
func TestRemove_ProjectBehindALink(t *testing.T) {
	t.Parallel()

	repo, _ := newWorktree(t)
	link := filepath.Join(t.TempDir(), "link")

	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}

	w := gitworktree.At(link, "M1")

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || left.Gone {
		t.Fatalf("Inspect = %+v, %v", left, err)
	}

	if err := os.RemoveAll(filepath.Dir(w.Dir)); err != nil {
		t.Fatal(err)
	}

	if got, err := gitworktree.Remove(t.Context(), w); err != nil || !got.BranchDeleted {
		t.Fatalf("Remove = %+v, %v", got, err)
	}

	if list := git(t, repo, "worktree", "list"); strings.Contains(list, "\n") {
		t.Errorf("git remembers:\n%s", list)
	}
}

// A folder in its place that is no worktree lies in the project's own checkout: git
// would answer for that one.
func TestRemove_NotAWorktree(t *testing.T) {
	t.Parallel()

	_, w := newWorktree(t)
	if err := os.Remove(filepath.Join(w.Dir, ".git")); err != nil {
		t.Fatal(err)
	}

	if left, err := gitworktree.Inspect(t.Context(), w); !errors.Is(err, gitworktree.ErrNotAWorktree) {
		t.Errorf("Inspect = %+v, %v, want ErrNotAWorktree", left, err)
	}

	if _, err := gitworktree.Remove(t.Context(), w); !errors.Is(err, gitworktree.ErrNotAWorktree) || isGone(t, filepath.Join(w.Dir, "app", "a.txt")) {
		t.Errorf("Remove = %v, want a refusal that keeps the files", err)
	}
}

func TestRemove_AnotherRepositoryInItsPlace(t *testing.T) {
	t.Parallel()

	_, w := newWorktree(t)
	if err := os.Remove(filepath.Join(w.Dir, ".git")); err != nil {
		t.Fatal(err)
	}

	git(t, w.Dir, "init", "-q")

	if left, err := gitworktree.Inspect(t.Context(), w); !errors.Is(err, gitworktree.ErrNotAWorktree) {
		t.Errorf("Inspect = %+v, %v, want ErrNotAWorktree", left, err)
	}
}

// An agent could write the repository's settings and hooks.
func TestRemove_RunsNoProgramOfTheRepository(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	ran := filepath.Join(t.TempDir(), "ran")
	program := "echo filter >>'" + ran + "'; cat"

	git(t, repo, "config", "filter.x.clean", program)
	git(t, repo, "config", "extensions.worktreeConfig", "true")
	git(t, w.Dir, "config", "--worktree", "filter.x.process", program)
	write(t, filepath.Join(repo, ".git", "info", "attributes"), "* filter=x\n")
	spyOnGit(t, repo, ran)

	// The same content written again: git has to read it to know.
	write(t, filepath.Join(w.Dir, "app", "a.txt"), "committed\n")

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || left.Uncommitted != 0 {
		t.Fatalf("Inspect = %+v, %v", left, err)
	}

	if got, err := gitworktree.Remove(t.Context(), w); err != nil || !got.BranchDeleted {
		t.Fatalf("Remove = %+v, %v", got, err)
	}

	if by, err := os.ReadFile(ran); err == nil { //nolint:gosec // the test's own file
		t.Errorf("programs of the repository ran:\n%s", by)
	}
}

// Git forgets the worktree also when it could not delete all of it. What is left then is
// what the owner has agreed to lose.
func TestRemove_FinishesWhatGitGivesUp(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	cache := filepath.Join(w.Dir, "deps", "mod") // the module cache of Go is like this
	write(t, filepath.Join(cache, "x.go"), "package x\n")

	if err := os.Chmod(cache, 0o500); err != nil { //nolint:gosec // a folder that nobody may write in
		t.Fatal(err)
	}

	got, err := gitworktree.Remove(t.Context(), w)
	if err != nil || got != (gitworktree.Removed{Commit: git(t, repo, "rev-parse", "HEAD"), BranchDeleted: true}) || !isGone(t, w.Dir) {
		t.Errorf("Remove = %+v, %v, the directory is gone: %v; want all of it done", got, err, isGone(t, w.Dir))
	}
}

func TestRemove_SaysWhatItCannotDelete(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	around := filepath.Dir(w.Dir)

	if err := os.Chmod(around, 0o500); err != nil { //nolint:gosec // nothing can be deleted from it
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(around, 0o700) }) //nolint:gosec // the test's own folder

	got, err := gitworktree.Remove(t.Context(), w)
	if err != nil || got != (gitworktree.Removed{Commit: git(t, repo, "rev-parse", "HEAD"), BranchDeleted: true, Leftovers: true}) {
		t.Errorf("Remove = %+v, %v, want it removed with leftovers", got, err)
	}
}

// Commits that only the directory's own HEAD named are lost with it.
func TestRemove_GoneWithCommitsOffItsBranch(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	git(t, w.Dir, "checkout", "-q", "--detach")
	last := commit(t, w.Dir, "b.txt")

	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}

	left, err := gitworktree.Inspect(t.Context(), w)
	if err != nil || !left.Gone || left.Unmerged != 1 {
		t.Fatalf("Inspect = %+v, %v, want one commit that would be lost", left, err)
	}

	git(t, repo, "checkout", "-q", "--detach") // no branch has them then
	git(t, repo, "merge", "-q", last)

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || !left.Gone || left.Unmerged != 0 {
		t.Fatalf("Inspect = %+v, %v, want nothing to lose once they are merged", left, err)
	}

	if got, err := gitworktree.Remove(t.Context(), w); err != nil || got != (gitworktree.Removed{Commit: last, BranchDeleted: true}) {
		t.Errorf("Remove = %+v, %v, want where the directory stood: %s", got, err, last)
	}
}

// Commits that something else names are not lost with the directory.
func TestRemove_GoneWithCommitsKeptElsewhere(t *testing.T) {
	t.Parallel()

	for _, ref := range []string{"refs/heads/feature/x", "refs/tags/v1", "refs/remotes/origin/x"} {
		t.Run(ref, func(t *testing.T) {
			t.Parallel()

			repo, w := newWorktree(t)
			git(t, w.Dir, "checkout", "-q", "--detach")
			last := commit(t, w.Dir, "b.txt")
			git(t, repo, "update-ref", ref, last)

			if err := os.RemoveAll(w.Dir); err != nil {
				t.Fatal(err)
			}

			left, err := gitworktree.Inspect(t.Context(), w)
			if err != nil || !left.Gone || left.Unmerged != 0 {
				t.Fatalf("Inspect = %+v, %v, want nothing to lose", left, err)
			}

			if got, err := gitworktree.Remove(t.Context(), w); err != nil || got != (gitworktree.Removed{Commit: last, BranchDeleted: true}) {
				t.Errorf("Remove = %+v, %v, want where the directory stood: %s", got, err, last)
			}

			if tip := git(t, repo, "rev-parse", ref); tip != last {
				t.Errorf("%s is at %s, want %s", ref, tip, last)
			}
		})
	}
}

// What lies there is still counted.
func TestRemove_OnABranchWithoutACommit(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	tip := git(t, repo, "rev-parse", w.Branch)
	git(t, w.Dir, "checkout", "-q", "--orphan", "empty") // its files stay staged

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || left.Uncommitted == 0 || left.Unmerged != 0 {
		t.Errorf("Inspect = %+v, %v, want the staged files", left, err)
	}

	git(t, w.Dir, "rm", "-rfq", ".")

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || left.Uncommitted+left.Untracked+left.Unmerged != 0 {
		t.Errorf("Inspect = %+v, %v, want nothing to lose", left, err)
	}

	if got, err := gitworktree.Remove(t.Context(), w); err != nil || got != (gitworktree.Removed{Commit: tip, BranchDeleted: true}) {
		t.Errorf("Remove = %+v, %v, want the commit of its branch: %s", got, err, tip)
	}
}

func TestRemove_GoneOnABranchWithoutACommit(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	tip := git(t, repo, "rev-parse", w.Branch)
	git(t, w.Dir, "checkout", "-q", "--orphan", "empty")

	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || !left.Gone || left.Unmerged != 0 {
		t.Errorf("Inspect = %+v, %v, want nothing to lose", left, err)
	}

	if got, err := gitworktree.Remove(t.Context(), w); err != nil || got != (gitworktree.Removed{Commit: tip, BranchDeleted: true}) {
		t.Errorf("Remove = %+v, %v, want the commit of its branch: %s", got, err, tip)
	}
}

// The owner may close the page while the hub still asks git: not knowing is not zero.
func TestRemove_NoAnswerIsNotNothingToLose(t *testing.T) {
	t.Parallel()

	_, w := newWorktree(t)
	git(t, w.Dir, "checkout", "-q", "--detach")
	commit(t, w.Dir, "b.txt")

	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if left, err := gitworktree.Inspect(ctx, w); err == nil {
		t.Errorf("Inspect = %+v, want an error", left)
	}
}

// Git cannot count over a commit that it does not have.
func TestRemove_BrokenHistoryIsNotNothingToLose(t *testing.T) {
	t.Parallel()

	repo, w := newWorktree(t)
	git(t, w.Dir, "checkout", "-q", "--detach")
	first := commit(t, w.Dir, "b.txt")
	commit(t, w.Dir, "c.txt")

	if err := errors.Join(os.RemoveAll(w.Dir), os.Remove(filepath.Join(repo, ".git", "objects", first[:2], first[2:]))); err != nil {
		t.Fatal(err)
	}

	if left, err := gitworktree.Inspect(t.Context(), w); err == nil {
		t.Errorf("Inspect = %+v, want an error", left)
	}
}

// Git names the directory by the place that the link leads to.
func TestRemove_GoneBehindALinkedFolder(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(repo, ".agentink")); err != nil {
		t.Fatal(err)
	}

	w := gitworktree.At(repo, "M1")
	if err := gitworktree.Create(t.Context(), repo, w, git(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}

	git(t, w.Dir, "checkout", "-q", "--detach")
	commit(t, w.Dir, "b.txt")

	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || !left.Gone || left.Unmerged != 1 {
		t.Errorf("Inspect = %+v, %v, want one commit that would be lost", left, err)
	}
}

// A file with the name of a revision, as "head" is where names differ in case only.
func TestRemove_FileNamedHead(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	write(t, filepath.Join(repo, "HEAD"), "x\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "a file named HEAD")

	for _, id := range []string{"M1", "M2"} {
		w := gitworktree.At(repo, id)
		if err := gitworktree.Create(t.Context(), repo, w, git(t, repo, "rev-parse", "HEAD")); err != nil {
			t.Fatal(err)
		}

		if id == "M2" {
			if err := os.RemoveAll(w.Dir); err != nil {
				t.Fatal(err)
			}
		}

		if left, err := gitworktree.Inspect(t.Context(), w); err != nil || left.Unmerged != 0 {
			t.Errorf("%s: Inspect = %+v, %v, want nothing to lose", id, left, err)
		}

		if got, err := gitworktree.Remove(t.Context(), w); err != nil || !got.BranchDeleted {
			t.Errorf("%s: Remove = %+v, %v", id, got, err)
		}
	}
}

// Its files are not all there, which is nobody's work. When git was killed at it, the
// owner deletes the directory as the error says, and git still has it locked.
func TestRemove_StillBeingMade(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	w := gitworktree.At(repo, "M1")
	git(t, repo, "worktree", "add", "-q", "--no-checkout", "--lock", "--reason", "initializing", "-b", w.Branch, w.Dir)

	if left, err := gitworktree.Inspect(t.Context(), w); !errors.Is(err, gitworktree.ErrUnfinished) {
		t.Errorf("Inspect = %+v, %v, want ErrUnfinished", left, err)
	}

	got, err := gitworktree.Remove(t.Context(), w)
	if err == nil || !containsLine(git(t, repo, "worktree", "list", "--porcelain"), "locked initializing") {
		t.Errorf("Remove = %+v, %v, want git's lock kept while the directory is there", got, err)
	}

	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}

	if left, err := gitworktree.Inspect(t.Context(), w); err != nil || !left.Gone || left.Unmerged != 0 {
		t.Errorf("Inspect = %+v, %v, want only gone", left, err)
	}

	if _, err := gitworktree.Remove(t.Context(), w); err != nil || containsLine(git(t, repo, "worktree", "list", "--porcelain"), "worktree "+w.Dir) {
		t.Errorf("Remove = %v, want git to forget it", err)
	}
}
