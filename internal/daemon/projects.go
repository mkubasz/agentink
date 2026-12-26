package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// Errors of a project's directory.
var (
	ErrBadDir     = errors.New("hostd: the hub cannot fetch from such a path: use an absolute one of letters, digits, '.', '_', '-' and '/'")
	ErrBadName    = errors.New("hostd: not a name of a project, a spec or a mission")
	ErrOtherRepo  = errors.New("hostd: the directory holds another repository")
	ErrOtherDir   = errors.New("hostd: the project has another directory on this machine")
	ErrNoAddress  = errors.New("hostd: there is no repository in that directory, so name its address with --url")
	ErrNotARepo   = errors.New("hostd: the directory is there and is no git repository")
	errNoBranches = errors.New("hostd: the repository has no branch to start from")
)

var (
	// The hub fetches from this path over SSH, where the shell of this machine reads it.
	dirPattern  = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
	namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// worktreesDir is where the directories of missions are, inside the clone.
const worktreesDir = ".agentink/worktrees"

const (
	branchPrefix = "agentink/"
	partPrefix   = ".clone-" // no project and no spec has such a name
)

// projects are the repositories of this machine: one clone for a project, and in it
// one worktree for a spec.
type projects struct {
	path string // of the list
	root string // where new clones go

	mu   sync.Mutex
	dirs map[string]string // project → its clone
	busy map[string]chan struct{}
}

func openProjects(dataDir string) (*projects, error) {
	p := &projects{
		path: filepath.Join(dataDir, "host", "projects.json"), root: filepath.Join(dataDir, "projects"),
		dirs: map[string]string{}, busy: map[string]chan struct{}{},
	}

	raw, err := os.ReadFile(p.path)
	if err == nil {
		err = json.Unmarshal(raw, &p.dirs)
	}

	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("hostd: %s: %w", p.path, err)
	}

	// A daemon that was killed left half a clone.
	left, _ := filepath.Glob(filepath.Join(p.root, partPrefix+"*"))
	for _, dir := range left {
		if err := os.RemoveAll(dir); err != nil {
			return nil, fmt.Errorf("hostd: projects: %w", err)
		}
	}

	return p, nil
}

// all returns the projects with a clone here.
func (p *projects) all() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return maps.Clone(p.dirs)
}

func (p *projects) dir(project string) string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.dirs[project]
}

// take waits until no other command works on the project's repository.
func (p *projects) take(ctx context.Context, project string) (free func(), err error) {
	p.mu.Lock()

	place, ok := p.busy[project]
	if !ok {
		place = make(chan struct{}, 1)
		p.busy[project] = place
	}

	p.mu.Unlock()

	select {
	case place <- struct{}{}:
		return func() { <-place }, nil
	case <-ctx.Done():
		return nil, ctx.Err() //nolint:wrapcheck // the caller names what it waited for
	}
}

// tryTake is take for one that does not wait: ok is false while another works on
// the repository.
func (p *projects) tryTake(project string) (free func(), ok bool) {
	p.mu.Lock()

	place, ok := p.busy[project]
	if !ok {
		place = make(chan struct{}, 1)
		p.busy[project] = place
	}

	p.mu.Unlock()

	select {
	case place <- struct{}{}:
		return func() { <-place }, true
	default:
		return nil, false
	}
}

func (p *projects) store(project, dir string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	next := maps.Clone(p.dirs)
	next[project] = dir

	raw, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("hostd: projects: %w", err)
	}

	if err := atomicfile.Write(p.path, raw); err != nil {
		return fmt.Errorf("hostd: projects: %w", err)
	}

	p.dirs = next

	return nil
}

// add makes dir the project's repository here, cloned from url when nothing is
// there yet. Without dir the project gets one of the daemon's own.
func (p *projects) add(ctx context.Context, project, dir, url string) (string, error) {
	if !validName(project) {
		return "", fmt.Errorf("%w: %q", ErrBadName, project)
	}

	free, err := p.take(ctx, project)
	if err != nil {
		return "", err
	}
	defer free()

	return p.addLocked(ctx, project, dir, url)
}

func (p *projects) addLocked(ctx context.Context, project, dir, url string) (string, error) {
	have := p.dir(project)

	if dir == "" {
		dir = have
	}

	if dir == "" {
		dir = filepath.Join(p.root, project)
	}

	dir = filepath.Clean(dir)

	switch {
	case !dirPattern.MatchString(dir):
		return "", fmt.Errorf("%w: %s", ErrBadDir, dir)
	case have != "" && have != dir && isRepo(have):
		return "", fmt.Errorf("%w: %s", ErrOtherDir, have)
	case isRepo(dir):
		if err := holds(ctx, dir, url); err != nil {
			return "", err
		}
	case !isEmpty(dir):
		return "", fmt.Errorf("%w: %s", ErrNotARepo, dir)
	case url == "":
		return "", fmt.Errorf("%w: %s", ErrNoAddress, dir)
	default:
		if err := clone(ctx, url, dir); err != nil {
			return "", err
		}
	}

	if have == dir {
		return dir, nil
	}

	return dir, p.store(project, dir)
}

// clone loads into a directory beside dir, so that dir is a whole repository or is
// not there.
func clone(ctx context.Context, url, dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return fmt.Errorf("hostd: clone: %w", err)
	}

	// Half a clone of a daemon that was killed; it may lie beside the owner's own.
	part := filepath.Join(filepath.Dir(dir), partPrefix+filepath.Base(dir))
	if err := os.RemoveAll(part); err != nil {
		return fmt.Errorf("hostd: clone: %w", err)
	}

	if err := os.Mkdir(part, 0o700); err != nil {
		return fmt.Errorf("hostd: clone: %w", err)
	}

	if _, err := git(ctx, "", "clone", "--quiet", "--", url, part); err != nil {
		return errors.Join(err, os.RemoveAll(part))
	}

	// An empty directory in the way is the owner's, made for this.
	if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fmt.Errorf("hostd: clone: %w", err), os.RemoveAll(part))
	}

	if err := os.Rename(part, dir); err != nil {
		return errors.Join(fmt.Errorf("hostd: clone: %w", err), os.RemoveAll(part))
	}

	return nil
}

// holds refuses a repository of another project. Its branches would go to this
// project's GitHub, where everybody can read them.
func holds(ctx context.Context, dir, url string) error {
	if url == "" {
		return nil
	}

	// Not "remote get-url", which answers with what insteadOf makes of the address.
	have, err := git(ctx, dir, "config", "--get", "remote.origin.url")
	if err != nil {
		return fmt.Errorf("%w: git names no origin for %s", ErrOtherRepo, dir)
	}

	host, name := address(have)
	wantHost, wantName := address(url)

	if !strings.EqualFold(name, wantName) {
		return fmt.Errorf("%w: %s is %s", ErrOtherRepo, dir, name)
	}

	// The same name may be a private project elsewhere. A host without a dot, and one
	// such as github.com-work, is an alias from the owner's ssh settings.
	if strings.Contains(host, ".") && !strings.Contains(host, wantHost) {
		return fmt.Errorf("%w: %s is at %s, not at %s", ErrOtherRepo, dir, host, wantHost)
	}

	return nil
}

// address takes an address of a repository apart: the machine, empty for a path, and
// owner/name. A user and a token in it are left out.
func address(url string) (host, name string) {
	if _, rest, ok := strings.Cut(url, "://"); ok {
		url = rest
	}

	first, _, _ := strings.Cut(url, "/")
	url = url[strings.LastIndex(first, "@")+1:]

	if end := strings.IndexAny(url, "/:"); end >= 0 {
		host, url = url[:end], url[end:]
	}

	parts := strings.FieldsFunc(strings.TrimSuffix(strings.TrimRight(url, "/"), ".git"), func(r rune) bool { return r == '/' || r == ':' })

	return strings.ToLower(host), strings.Join(parts[max(0, len(parts)-2):], "/")
}

// author names who commits in the clone. What the owner set on this machine stays.
func author(ctx context.Context, repo, name, email string) error {
	for key, value := range map[string]string{"user.name": name, "user.email": email} {
		if value == "" {
			continue
		}

		if have, err := git(ctx, repo, "config", "--get", key); err == nil && have != "" {
			continue
		}

		if _, err := git(ctx, repo, "config", "--local", key, value); err != nil {
			return err
		}
	}

	return nil
}

// place is where a mission works.
type place struct{ Dir, Branch, Start string }

// worktree is the directory of a spec, or of a mission without one. It is made once:
// the next mission of the spec finds there what the last one did not commit.
func (p *projects) worktree(ctx context.Context, repo, name string) (place, error) {
	if !validName(name) {
		return place{}, fmt.Errorf("%w: %q", ErrBadName, name)
	}

	w := place{Dir: filepath.Join(repo, worktreesDir, name), Branch: branchPrefix + name}

	if err := wholeWorktree(ctx, repo, w); err != nil {
		return place{}, err
	}

	start, err := git(ctx, w.Dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return place{}, err
	}

	w.Start = start

	return w, nil
}

// wholeWorktree makes the directory when it is not there, or not whole. While it is
// made a mark lies beside it: a stop or a crash would leave files missing, which the
// next mission takes for deleted ones. Git's own lock does not do, since git takes it
// away before its hooks run.
func wholeWorktree(ctx context.Context, repo string, w place) error {
	mark := filepath.Join(filepath.Dir(w.Dir), partPrefix+filepath.Base(w.Dir))

	if _, err := os.Stat(mark); err == nil {
		if err := os.RemoveAll(w.Dir); err != nil { // nobody worked in it yet
			return fmt.Errorf("hostd: worktree: %w", err)
		}
	}

	switch {
	case isRepo(w.Dir):
		return nil
	case !isEmpty(w.Dir):
		return fmt.Errorf("%w: %s", ErrNotARepo, w.Dir)
	}

	if err := os.MkdirAll(filepath.Dir(mark), 0o700); err != nil {
		return fmt.Errorf("hostd: worktree: %w", err)
	}

	if err := atomicfile.Write(mark, nil); err != nil {
		return fmt.Errorf("hostd: worktree: %w", err)
	}

	err := makeWorktree(ctx, repo, w)
	if err != nil && !isEmpty(w.Dir) {
		return fmt.Errorf("%w; the next launch makes %s again", err, w.Dir)
	}

	// Whole, or nothing there: what the owner may put there later is theirs.
	if gone := os.Remove(mark); gone != nil {
		return errors.Join(err, fmt.Errorf("hostd: worktree: %w", gone))
	}

	return err
}

func makeWorktree(ctx context.Context, repo string, w place) error {
	if err := exclude(ctx, repo); err != nil {
		return err
	}

	// A directory that is gone still holds its branch for git, and a lock when git was
	// ended in it. Mostly git does not know it. Prune would forget others of the owner's.
	if fi, err := os.Lstat(w.Dir); err == nil && fi.IsDir() {
		_ = os.Remove(w.Dir) // an empty one, which "worktree remove" would not take for its own
	}

	_, _ = git(ctx, repo, "worktree", "remove", "--force", "--force", w.Dir)

	if _, err := git(ctx, repo, "fetch", "--quiet", "--prune", "origin"); err != nil {
		return err
	}

	args := []string{"worktree", "add", "--quiet", w.Dir, w.Branch}

	if !hasRef(ctx, repo, "refs/heads/"+w.Branch) {
		from := "refs/remotes/origin/" + w.Branch
		if !hasRef(ctx, repo, from) {
			var err error
			if from, err = mainBranch(ctx, repo); err != nil {
				return err
			}
		}

		args = []string{"worktree", "add", "--quiet", "--no-track", "-b", w.Branch, w.Dir, from}
	}

	_, err := git(ctx, repo, args...)

	return err
}

// mainBranch is the branch that GitHub names first.
func mainBranch(ctx context.Context, repo string) (string, error) {
	if head, err := git(ctx, repo, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil && hasRef(ctx, repo, head) {
		return head, nil
	}

	if main := "refs/remotes/origin/main"; hasRef(ctx, repo, main) {
		return main, nil
	}

	return "", errNoBranches
}

func hasRef(ctx context.Context, repo, ref string) bool {
	_, err := git(ctx, repo, "show-ref", "--verify", "--quiet", ref)

	return err == nil
}

// exclude keeps the worktrees out of `git status` in the clone.
func exclude(ctx context.Context, repo string) error {
	path, err := git(ctx, repo, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return err
	}

	const line = "/" + worktreesDir + "/"

	have, err := os.ReadFile(path) //nolint:gosec // git named the file
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("hostd: %w", err)
	}

	if slices.Contains(strings.Split(string(have), "\n"), line) {
		return nil
	}

	if len(have) > 0 && !strings.HasSuffix(string(have), "\n") {
		have = append(have, '\n')
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("hostd: %w", err)
	}

	if err := atomicfile.Write(path, append(have, line+"\n"...)); err != nil {
		return fmt.Errorf("hostd: %w", err)
	}

	return nil
}

func validName(name string) bool {
	return namePattern.MatchString(name) && !strings.Contains(name, "..") &&
		!strings.HasSuffix(name, ".") && !strings.HasSuffix(name, ".lock")
}

// isRepo is true for the top of a clone or of a worktree, not for a directory in one.
func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))

	return err == nil
}

// isEmpty is true also for a directory that is not there.
func isEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)

	return errors.Is(err, fs.ErrNotExist) || (err == nil && len(entries) == 0)
}
