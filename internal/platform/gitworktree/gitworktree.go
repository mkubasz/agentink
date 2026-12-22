// Package gitworktree makes a mission its own directory and branch of a repository
// on this machine.
package gitworktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

const (
	folder       = ".agentink/worktrees" // in the project's own folder
	branchPrefix = "agentink/"

	// maxSaid is how much of git's output an error keeps, from its end.
	maxSaid = 2000
	// createTimeout is for the files of a large repository.
	createTimeout = 2 * time.Minute
	// stopTimeout is what git has to take away an unfinished directory.
	stopTimeout = 10 * time.Second
)

// Why a folder cannot give a mission a directory of its own.
var (
	ErrNotARepository = errors.New("gitworktree: the folder is not in a git repository")
	ErrNoCommit       = errors.New("gitworktree: nothing in the folder is committed yet")
)

// Worktree is a directory of a repository with a branch of its own.
type Worktree struct{ Dir, Branch string }

// At is where the mission of that name works when it has a directory of its own.
func At(project, name string) Worktree {
	return Worktree{Dir: filepath.Join(project, folder, name), Branch: branchPrefix + name}
}

// Around is the directory of the mission's own that dir lies in; ok is false when it
// lies in none. It reads the path alone: the directory may be gone, or not made yet.
func Around(dir string) (root string, ok bool) {
	for at := filepath.Clean(dir); at != filepath.Dir(at); at = filepath.Dir(at) {
		if parent := filepath.Dir(at); filepath.Base(parent) == filepath.Base(folder) &&
			filepath.Base(filepath.Dir(parent)) == filepath.Dir(folder) {
			return at, true
		}
	}

	return "", false
}

// Base is what a worktree of dir starts from: the commit of HEAD, and where dir lies
// in its repository ("." for the top of it).
type Base struct{ Commit, Prefix string }

// ReadBase reads it, or says why dir can have no worktree.
func ReadBase(ctx context.Context, dir string) (Base, error) {
	prefix, err := gitrepo.Output(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return Base{}, fmt.Errorf("%w: %w", ErrNotARepository, err)
	}

	base := Base{Prefix: filepath.Clean(strings.TrimSuffix(string(prefix), "\n"))}

	commit, err := gitrepo.Output(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return Base{}, fmt.Errorf("%w: %s", ErrNoCommit, dir)
	}

	base.Commit = strings.TrimSpace(string(commit))

	if base.Prefix != "." {
		if _, err := gitrepo.Output(ctx, dir, "rev-parse", "--verify", "--quiet", base.Commit+":"+base.Prefix); err != nil {
			return Base{}, fmt.Errorf("%w: %s", ErrNoCommit, dir)
		}
	}

	return base, nil
}

// Create makes the worktree w from a commit of the repository that dir lies in. What
// was not committed in dir is not in it. When it fails, nothing of it stays, unless git
// had to be killed.
func Create(ctx context.Context, dir string, w Worktree, commit string) error {
	if err := Exclude(filepath.Dir(w.Dir), ""); err != nil {
		return err
	}

	if _, err := gitrepo.Output(ctx, dir, "show-ref", "--verify", "--quiet", "refs/heads/"+w.Branch); err == nil {
		return fmt.Errorf("gitworktree: the branch %s is there already", w.Branch)
	}

	if err := os.MkdirAll(filepath.Dir(w.Dir), 0o700); err != nil {
		return fmt.Errorf("gitworktree: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	if err := run(ctx, dir, "worktree", "add", "--quiet", "--no-track", "-b", w.Branch, w.Dir, commit); err != nil {
		// Git takes its directory away itself, and leaves the branch it made for it.
		_ = run(context.WithoutCancel(ctx), dir, "branch", "--quiet", "-d", w.Branch)

		return err
	}

	settle(ctx, w.Dir)

	return nil
}

// settle makes git remember that the files of a new worktree are those of the commit.
// It compares files as old as its index by what is in them, and a reader that runs no
// filter would take each file that one wrote for changed.
func settle(ctx context.Context, dir string) {
	git, err := gitrepo.Open(ctx, dir)
	if err != nil || !git.HasFilters() {
		return
	}

	now := time.Now()

	select {
	case <-time.After(now.Truncate(time.Second).Add(time.Second).Sub(now)): // git counts whole seconds
	case <-ctx.Done():
		return
	}

	_ = run(ctx, dir, "update-index", "-q", "--refresh")
}

// entry is the folder in which the repository keeps what it knows of the worktree in
// dir, empty when it knows none there.
func entry(dir string) string {
	pointer, err := os.ReadFile(filepath.Join(dir, ".git")) //nolint:gosec // the mission's own directory

	at, ok := strings.CutPrefix(strings.TrimSpace(string(pointer)), "gitdir: ")
	if err != nil || !ok {
		return ""
	}

	if !filepath.IsAbs(at) {
		at = filepath.Join(dir, at)
	}

	if !isFolder(at) {
		return ""
	}

	return at
}

func isFolder(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // the mission's own directory, or what its .git file names

	return err == nil && info.IsDir()
}

// IsCheckout reports whether dir is a worktree that its repository knows. In a folder
// that is none, git answers for the repository around it.
func IsCheckout(dir string) bool { return entry(dir) != "" }

// beingMade is git's own reason for the lock on a worktree that it has not finished.
const beingMade = "initializing"

// Made reports whether git has written all of the worktree in dir. Until then it keeps
// it locked, with a reason of its own.
func Made(dir string) bool {
	at := entry(dir)
	reason, _ := os.ReadFile(filepath.Join(at, "locked")) //nolint:gosec // git's own file

	return at != "" && strings.TrimSpace(string(reason)) != beingMade
}

// run is one git command that writes in dir's repository. The repository's hooks are
// off: an agent may have written them, and nobody watches the hub run them. Its
// filters stay on, or files that they keep elsewhere would be missing.
func run(ctx context.Context, dir string, args ...string) error {
	git, err := gitrepo.Open(ctx, dir)
	if err != nil {
		return fmt.Errorf("gitworktree: %w", err)
	}

	return runWith(ctx, git.NoHooks(), dir, args...)
}

// runWith is one git command with settings in its environment.
func runWith(ctx context.Context, settings []string, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed git executable; callers pass fixed subcommands and a folder of a registered project
	cmd.Env = slices.Concat(os.Environ(), []string{"LC_ALL=C"}, settings)
	// Without the hub's terminal: Ctrl-C there is for the hub, which stops git in its own
	// way, and nobody would answer what a filter asks.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Asked to stop, git takes away what it has not finished; killed, it does not.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopTimeout

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("gitworktree: git %s: %w: %s", args[0], errors.Join(ctx.Err(), err), textclip.Tail(strings.TrimSpace(string(out)), maxSaid))
	}

	return nil
}
