package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// Reader reads what a repository holds: its status, diffs, history and files.
// The repository's own settings can name programs for that (filters, diff
// drivers, a file monitor), and an agent may have written them: a Reader runs
// none. It works on the files as they are on disk, so a file that a filter
// stores in another form reads as changed.
type Reader struct {
	dir string
	env []string
}

const ignoreSubmodules = "--ignore-submodules=all"

// readFlags are what one git subcommand needs to run no program of the
// repository; a submodule is a repository with settings of its own.
var readFlags = map[string][]string{
	"diff":   {"--no-ext-diff", "--no-textconv", ignoreSubmodules},
	"log":    {"--no-ext-diff", "--no-textconv", ignoreSubmodules},
	"show":   {"--no-ext-diff", "--no-textconv", ignoreSubmodules},
	"status": {ignoreSubmodules},
}

// Open prepares safe reads of dir's repository; it fails outside one.
func Open(ctx context.Context, dir string) (*Reader, error) {
	if _, err := Output(ctx, dir, "rev-parse", "--git-dir"); err != nil {
		return nil, err
	}

	names, err := Output(ctx, dir, "config", "-z", "--name-only", "--get-regexp", `^filter\..*\.(clean|smudge|process|required)$`)
	if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 1) { // 1: there are none
		return nil, err
	}

	settings := [][2]string{
		{"core.fsmonitor", "false"},
		// git diff would write the index to remember which files are the same.
		{"diff.autoRefreshIndex", "false"},
	}

	for name := range strings.SplitSeq(string(names), "\x00") {
		switch {
		case name == "":
		case strings.HasSuffix(name, ".required"):
			settings = append(settings, [2]string{name, "false"})
		default:
			settings = append(settings, [2]string{name, ""})
		}
	}

	return &Reader{dir: dir, env: settingsEnv(settings)}, nil
}

// settingsEnv hands git settings through its environment: a filter's name may
// hold a "=", which -c would split. Settings already handed on that way stay.
func settingsEnv(settings [][2]string) []string {
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT")) // none is 0

	env := []string{"GIT_NO_LAZY_FETCH=1", fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+len(settings))}
	for i, kv := range settings {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n+i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n+i, kv[1]))
	}

	return env
}

// Output is what a git subcommand printed; its error holds git's own words. A
// diff with the working tree may also name files whose time changed and whose
// content did not; --numstat leaves those out.
func (r *Reader) Output(ctx context.Context, args ...string) ([]byte, error) {
	cmd := Command(ctx, r.dir, slices.Concat(args[:1], readFlags[args[0]], args[1:])...)
	cmd.Env = append(cmd.Env, r.env...)

	return output(cmd, args[0])
}

// ErrTooLarge means that a file is over the caller's limit.
var ErrTooLarge = errors.New("the file is too large")

// File is the file as the commit holds it; path is relative to the repository's
// root. It is ErrTooLarge for one of more than limit bytes, and fs.ErrNotExist for
// one that the commit does not hold.
func (r *Reader) File(ctx context.Context, commit, path string, limit int64) ([]byte, error) {
	name := commit + ":" + path

	out, err := r.Output(ctx, "cat-file", "-s", name)
	if err != nil {
		held, errTree := r.Output(ctx, "ls-tree", "--full-tree", "--name-only", commit, "--", path)
		if errTree == nil && len(held) == 0 {
			return nil, fmt.Errorf("%w: %s at %s", fs.ErrNotExist, path, commit)
		}

		return nil, err
	}

	if size, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err != nil || size > limit {
		return nil, fmt.Errorf("%w: %s", ErrTooLarge, path)
	}

	return r.Output(ctx, "cat-file", "blob", name)
}

func output(cmd *exec.Cmd, name string) ([]byte, error) {
	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}

	return out, nil
}
