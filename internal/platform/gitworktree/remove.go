package gitworktree

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// removeTimeout is for a directory with everything that a build put in it. Stopped
// halfway, git leaves a directory that it will not remove any more.
const removeTimeout = 10 * time.Minute

// What git could not delete is tried a few times more.
const (
	finishTries = 3
	finishPause = 300 * time.Millisecond
)

// ErrNotAWorktree means that something else lies where the worktree should be.
var ErrNotAWorktree = errors.New("gitworktree: the directory is not a git worktree any more; when you need nothing in it, delete it yourself and try again")

// ErrUnfinished means that git has not written all of the worktree.
var ErrUnfinished = errors.New("gitworktree: git has not finished making the directory; when it is not at it any more, delete the directory yourself and try again")

// Left is what would be lost with a worktree.
type Left struct {
	Gone        bool // somebody has removed the directory
	Uncommitted int  // files that differ from the commit
	Untracked   int
	Unmerged    int // commits that the project's HEAD does not have
	// Ignored are the paths that git ignores, a folder for all that is in it.
	Ignored []string
}

// Inspect says what would be lost with the worktree w.
func Inspect(ctx context.Context, w Worktree) (Left, error) {
	switch gone, err := missing(w.Dir); {
	case err != nil:
		return Left{}, err
	case gone:
		n, err := onlyThere(ctx, w)

		return Left{Gone: true, Unmerged: n}, err
	}

	if err := isRoot(ctx, w.Dir); err != nil {
		return Left{}, err
	}

	if !Made(w.Dir) {
		return Left{}, fmt.Errorf("%w: %s", ErrUnfinished, w.Dir)
	}

	git, err := gitrepo.Open(ctx, w.Dir)
	if err != nil {
		return Left{}, fmt.Errorf("gitworktree: %w", err)
	}

	status, err := git.Output(ctx, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--ignored=matching")
	if err != nil {
		return Left{}, fmt.Errorf("gitworktree: %w", err)
	}

	var left Left

	for entry := range bytes.SplitSeq(status, []byte{0}) {
		state, path, _ := strings.Cut(string(entry), " ")

		switch state {
		case "":
			if len(entry) > 0 { // " M path": changed on disk only
				left.Uncommitted++
			}
		case "??":
			left.Untracked++
		case "!!":
			left.Ignored = append(left.Ignored, path)
		default:
			left.Uncommitted++
		}
	}

	left.Unmerged, err = unmerged(ctx, w)

	return left, err
}

// project is the folder that the worktree was made for.
func (w Worktree) project() string {
	return filepath.Dir(filepath.Dir(filepath.Dir(w.Dir)))
}

func missing(dir string) (bool, error) {
	_, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}

	if err != nil {
		return false, fmt.Errorf("gitworktree: %w", err)
	}

	return false, nil
}

// isRoot makes sure that git answers for dir and not for a repository around it.
func isRoot(ctx context.Context, dir string) error {
	prefix, err := gitrepo.Output(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrNotAWorktree, dir, err)
	}

	if len(bytes.TrimSpace(prefix)) > 0 || !IsCheckout(dir) {
		return fmt.Errorf("%w: %s", ErrNotAWorktree, dir)
	}

	return nil
}

// unmerged counts the commits of the directory and of the worktree's own branch that
// the project's HEAD does not have. The agent may have left either of them.
func unmerged(ctx context.Context, w Worktree) (int, error) {
	project := w.project()
	revs := []string{"HEAD", "^" + commitOf(ctx, project, "HEAD")}

	if tip := branchTip(ctx, project, w.Branch); tip != "" {
		revs = append(revs, tip)
	}

	return count(ctx, w.Dir, revs)
}

// onlyThere counts the commits that nothing but the HEAD of a directory that is gone
// still names: a branch stays when it has commits of its own.
func onlyThere(ctx context.Context, w Worktree) (int, error) {
	past, err := remembered(ctx, w)
	if err != nil || past.head == "" {
		return 0, err
	}

	return count(ctx, w.project(), []string{past.head, "--not", "HEAD", "--branches", "--tags", "--remotes"})
}

func count(ctx context.Context, dir string, revs []string) (int, error) {
	// A HEAD on a branch without a commit is no revision. The last --: a file may be
	// named HEAD.
	out, err := gitrepo.Output(ctx, dir, slices.Concat([]string{"rev-list", "--count", "--ignore-missing"}, revs, []string{"--"})...)
	if err != nil {
		return 0, fmt.Errorf("gitworktree: %w", err)
	}

	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("gitworktree: %w", err)
	}

	return n, nil
}

// commitOf is the full name of the commit that rev stands for, empty when there is none.
func commitOf(ctx context.Context, dir, rev string) string {
	out, err := gitrepo.Output(ctx, dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return ""
	}

	return strings.TrimSpace(string(out))
}

// branchTip is the branch's last commit, empty when there is no such branch.
func branchTip(ctx context.Context, project, branch string) string {
	return commitOf(ctx, project, "refs/heads/"+branch)
}

// memory is what the repository still knows of a directory that is gone.
type memory struct {
	head       string // where it stood, empty when the repository has forgotten it
	unfinished bool   // git was killed while it made the directory, and has it locked
}

func remembered(ctx context.Context, w Worktree) (memory, error) {
	list, err := gitrepo.Output(ctx, w.project(), "worktree", "list", "--porcelain")
	if err != nil {
		return memory{}, fmt.Errorf("gitworktree: %w", err)
	}

	for known := range strings.SplitSeq(string(list), "\n\n") {
		lines := strings.Split(known, "\n")
		dir, _ := strings.CutPrefix(lines[0], "worktree ")

		// By its last name, the mission's id: a link on the way to it, .agentink too, may
		// be spelled out here.
		if filepath.Base(dir) != filepath.Base(w.Dir) {
			continue
		}

		m := memory{unfinished: slices.Contains(lines, "locked "+beingMade)}

		for _, line := range lines[1:] {
			if head, ok := strings.CutPrefix(line, "HEAD "); ok {
				m.head = head
			}
		}

		return m, nil
	}

	return memory{}, nil
}

// Removed says what is known of a worktree that is gone.
type Removed struct {
	// Commit is where the directory stood, or its branch when somebody else had
	// removed it. It is empty when nobody can tell.
	Commit string
	// BranchDeleted is false for a branch with commits that are nowhere else.
	BranchDeleted bool
	// Leftovers says that some files could not be deleted: they lie there still, and git
	// knows nothing of them.
	Leftovers bool
}

// Remove takes the worktree away, with its branch when that is merged. Git refuses one
// with files that nobody committed; it does not ask about ignored files and commits, so
// the caller inspects it first. For a directory that is gone git forgets it.
func Remove(ctx context.Context, w Worktree) (Removed, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), removeTimeout)
	defer cancel()

	gone, err := missing(w.Dir)
	if err != nil {
		return Removed{}, err
	}

	past, err := remembered(ctx, w)
	if err != nil {
		return Removed{}, err
	}

	var (
		project = w.project()
		known   = entry(w.Dir)
		stood   = commitOf(ctx, project, past.head)
	)

	if !gone {
		if err := isRoot(ctx, w.Dir); err != nil {
			return Removed{}, err
		}

		stood = commitOf(ctx, w.Dir, "HEAD")
	}

	removed := Removed{Commit: cmp.Or(stood, branchTip(ctx, project, w.Branch))}

	// Git looks at the files there with the settings of that directory, which may have
	// some of its own.
	at := w.Dir
	if gone {
		at = project
	}

	git, err := gitrepo.Open(ctx, at)
	if err != nil {
		return Removed{}, fmt.Errorf("gitworktree: %w", err)
	}

	// By the end of its path: git cannot resolve the links of one that is gone.
	name := filepath.Join(folder, filepath.Base(w.Dir))
	if gone && past.unfinished {
		_ = runWith(ctx, git.Settings(), project, "worktree", "unlock", name) // or the next command says why not
	}

	err = runWith(ctx, git.Settings(), project, "worktree", "remove", name)

	switch {
	case err == nil, gone && isUnknown(err):
	case known != "" && !isFolder(known): // git has begun, and does not know it any more
		removed.Leftovers = !finish(w.Dir)
	default:
		return Removed{}, err
	}

	removed.BranchDeleted = runWith(ctx, git.Settings(), project, "branch", "--quiet", "-d", w.Branch) == nil

	return removed, nil
}

// finish deletes what git left of a worktree that it had looked through and could not
// delete to the end: a folder may be read-only, or a program may still write there.
func finish(dir string) bool {
	for range finishTries {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(path, 0o700) //nolint:gosec // a folder has to be open to delete what is in it
			}

			return nil
		})

		if err := os.RemoveAll(dir); err == nil {
			return true
		}

		time.Sleep(finishPause)
	}

	return false
}

// isUnknown reports that git had no worktree of that name.
func isUnknown(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)

	return ok && exit.ExitCode() == 128 && strings.Contains(err.Error(), "is not a working tree")
}
