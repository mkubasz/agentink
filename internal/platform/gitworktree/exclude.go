package gitworktree

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Exclude adds rel (relative to dir) to the info/exclude of the
// repository dir is in, once. It reads .git itself, so no git binary runs:
// a .git folder is a checkout; a .git file names a worktree's gitdir, whose
// commondir holds the shared info/exclude.
func Exclude(dir, rel string) error {
	root, gitDir, ok := findGitDir(dir)
	if !ok {
		return nil
	}

	prefix, err := filepath.Rel(root, dir)
	if err != nil {
		return fmt.Errorf("gitworktree: exclude: %w", err)
	}

	line := "/" + filepath.ToSlash(filepath.Join(prefix, rel))
	exclude := filepath.Join(gitDir, "info", "exclude")

	have, err := os.ReadFile(exclude) //nolint:gosec // the repository's own exclude file
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("gitworktree: exclude: %w", err)
	}

	if slices.Contains(strings.Split(string(have), "\n"), line) {
		return nil
	}

	if len(have) > 0 && !bytes.HasSuffix(have, []byte("\n")) {
		line = "\n" + line
	}

	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil { //nolint:gosec // git's own folder
		return fmt.Errorf("gitworktree: exclude: %w", err)
	}

	f, err := os.OpenFile(exclude, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644) //nolint:gosec // git's own exclude file
	if err != nil {
		return fmt.Errorf("gitworktree: exclude: %w", err)
	}

	_, werr := f.WriteString(line + "\n")

	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("gitworktree: exclude: %w", err)
	}

	return nil
}

// InRepository reports whether dir lies in a checkout, without asking git.
func InRepository(dir string) bool {
	_, _, ok := findGitDir(dir)

	return ok
}

// findGitDir walks up from dir to the repository root and returns the
// folder whose info/exclude git reads.
func findGitDir(dir string) (root, gitDir string, ok bool) {
	for d := dir; ; d = filepath.Dir(d) {
		dotGit := filepath.Join(d, ".git")

		info, err := os.Stat(dotGit)
		if err == nil && info.IsDir() {
			return d, dotGit, true
		}

		if err == nil {
			if common, ok := worktreeCommonDir(dotGit); ok {
				return d, common, true
			}

			return "", "", false
		}

		if filepath.Dir(d) == d {
			return "", "", false
		}
	}
}

// worktreeCommonDir reads a worktree's `.git` file (`gitdir: <path>`) and
// that gitdir's commondir.
func worktreeCommonDir(dotGit string) (string, bool) {
	b, err := os.ReadFile(dotGit) //nolint:gosec // the repository's own .git file
	if err != nil {
		return "", false
	}

	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return "", false
	}

	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(filepath.Dir(dotGit), gitdir)
	}

	c, err := os.ReadFile(filepath.Join(gitdir, "commondir")) //nolint:gosec // git's own file
	if err != nil {
		return gitdir, true
	}

	common := strings.TrimSpace(string(c))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitdir, common)
	}

	return filepath.Clean(common), true
}
