// Package gitrepo reads git repositories on this machine for the hub and for
// ink: it never writes to one and never takes its lock.
package gitrepo

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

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
	cmd := Command(ctx, dir, args...)

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}

	return out, nil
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
