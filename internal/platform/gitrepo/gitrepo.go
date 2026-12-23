// Package gitrepo reads git repositories on this machine for the hub and for
// agentink-cli: it never writes to one and never takes its lock.
package gitrepo

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// StateTimeout bounds ReadState: a launch and an end wait for it. Only tests change
// it, before they start: a busy machine must not fail them.
var StateTimeout = 2 * time.Second

// Command is one read-only git command in dir.
func Command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	// --no-optional-locks: a read must never take .git/index.lock while the
	// agent commits in the same repository. --literal-pathspecs: a path is a
	// path, also when it is named like a pattern ([id].js). log.showSignature
	// would run the program the repository names and print its words.
	fixed := []string{"--no-optional-locks", "--literal-pathspecs", "-c", "log.showSignature=false", "-C", dir}

	cmd := exec.CommandContext(ctx, "git", append(fixed, args...)...) //nolint:gosec // fixed git executable; callers pass fixed subcommands and a folder of a registered project or the caller's own
	// Git's own words are matched and shown, so they are always the English ones.
	cmd.Env = append(os.Environ(), "LC_ALL=C")

	return cmd
}

// Output is what the command printed; its error holds git's own words.
func Output(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return output(Command(ctx, dir, args...), args[0])
}

// State is where a folder's repository stood at one moment.
type State struct {
	Head  string // the commit of HEAD
	Dirty int    // paths in the folder that differ from it or are untracked
}

// ReadState reads the state of dir's repository. It is empty outside one, before
// the first commit, and when git does not answer in StateTimeout: nothing that
// asks may fail or wait longer for it.
func ReadState(ctx context.Context, dir string) State {
	if dir == "" {
		return State{}
	}

	ctx, cancel := context.WithTimeout(ctx, StateTimeout)
	defer cancel()

	head, err := Output(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return State{}
	}

	state := State{Head: strings.TrimSpace(string(head))}

	r, err := Open(ctx, dir)
	if err != nil {
		return state
	}

	if out, err := r.Output(ctx, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--", "."); err == nil {
		state.Dirty = bytes.Count(out, []byte{0})
	}

	return state
}

// Place turns a path in a checkout into one in a project's folder: Strip is
// where the folder lies in the checkout ("backend/"), Add where the checkout
// lies in the folder. At most one of them is set.
type Place struct{ Strip, Add string }

// Locate finds the place of a checkout (the root of its working tree) for the
// project in folder: the project's own repository, a worktree of it, or a
// repository inside the folder. It is false for any other checkout.
func Locate(ctx context.Context, root, folder string) (Place, bool) {
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return Place{}, false
	}

	if prefix, ok := prefixInSameRepo(ctx, root, folder); ok {
		return Place{Strip: prefix}, true
	}

	if rel, err := filepath.Rel(folder, root); err == nil && filepath.IsLocal(rel) {
		return Place{Add: filepath.ToSlash(rel) + "/"}, true
	}

	return Place{}, false
}

// prefixInSameRepo is where folder lies in its repository ("" for the root,
// "backend/" below it), and false when root is not that repository or a
// worktree of it.
func prefixInSameRepo(ctx context.Context, root, folder string) (string, bool) {
	common, err := Output(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", false
	}

	theirs, err := Output(ctx, folder, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-prefix")
	if err != nil {
		return "", false
	}

	return strings.CutPrefix(strings.TrimSuffix(string(theirs), "\n"), string(common))
}

// InFolder is the file's path in the project's folder, and false for a file of
// the checkout outside it.
func (p Place) InFolder(file string) (string, bool) {
	rel, inside := strings.CutPrefix(file, p.Strip)

	return p.Add + rel, inside
}

// StartPoint is where a machine starts a mission's branch, as this checkout knows
// GitHub (INK-19, D14 A): the branch itself when it is there, else GitHub's
// default branch; Missing counts the commits of the local default branch that it
// lacks. It reads only what the last fetch left; it fetches nothing.
func StartPoint(ctx context.Context, dir, branch string) (ref string, missing int, err error) {
	main := "refs/remotes/origin/main"
	if head, err := Output(ctx, dir, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		main = strings.TrimSpace(string(head))
	}

	start := main
	if branch != "" && hasRef(ctx, dir, "refs/remotes/origin/"+branch) {
		start = "refs/remotes/origin/" + branch
	}

	ref = strings.TrimPrefix(start, "refs/remotes/")

	local := "refs/heads/" + strings.TrimPrefix(main, "refs/remotes/origin/")
	if !hasRef(ctx, dir, local) || !hasRef(ctx, dir, start) {
		return ref, 0, nil
	}

	out, err := Output(ctx, dir, "rev-list", "--count", start+".."+local, "--")
	if err != nil {
		return ref, 0, err
	}

	missing, err = strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return ref, 0, fmt.Errorf("gitrepo: rev-list --count: %w", err)
	}

	return ref, missing, nil
}

func hasRef(ctx context.Context, dir, ref string) bool {
	return Command(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}").Run() == nil
}
