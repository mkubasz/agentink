package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const (
	missionChangesBase = "HEAD"
	// missionPathsPerGit keeps one git command line under the system's limit.
	missionPathsPerGit = 500
	parallelDiffs      = 4
	// gitNoRenames lists a moved file under both its paths.
	gitNoRenames = "--no-renames"
	// gitIgnoreMissing passes by commits that a cleanup took away.
	gitIgnoreMissing = "--ignore-missing"
)

// missionRepo is the git repository a mission works in. Nothing it reads runs a
// program that the repository's settings name.
type missionRepo struct {
	recordchanges.Folder

	git *gitrepo.Reader
	// head is the commit of HEAD, empty before the first one.
	head string
	// dirGone says that the mission's own directory was removed: head is where it
	// stood, if somebody can tell, and git is the project's repository.
	dirGone bool
}

func openMissionRepo(ctx context.Context, workdir string) (missionRepo, error) {
	folder, err := recordchanges.OpenFolder(ctx, workdir)
	if err != nil {
		return missionRepo{}, errMissionNotGit
	}

	git, err := gitrepo.Open(ctx, folder.Root)
	if err != nil {
		return missionRepo{}, fmt.Errorf("app: %w", err)
	}

	repo := missionRepo{Folder: folder, git: git}
	if head, err := repo.commit(ctx, missionChangesBase); err == nil {
		repo.head = head
	}

	return repo, nil
}

// commit is the full name of the commit that rev stands for.
func (r missionRepo) commit(ctx context.Context, rev string) (string, error) {
	out, err := r.git.Output(ctx, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("app: %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}

// hasCommit reports whether the commit is still in the repository.
func (r missionRepo) hasCommit(ctx context.Context, commit string) bool {
	if commit == "" {
		return false
	}

	_, err := r.git.Output(ctx, "cat-file", "-e", commit+"^{commit}")

	return err == nil
}

// blobPrefix marks a content that is named by git and not by its sha256.
const blobPrefix = "blob:"

// blobs names the content of each of the paths that the commit holds.
func (r missionRepo) blobs(ctx context.Context, commit string, paths []string) (map[string]string, error) {
	named := map[string]string{}

	for some := range slices.Chunk(paths, missionPathsPerGit) {
		out, err := r.git.Output(ctx, slices.Concat([]string{"ls-tree", "-r", "-z", "--format=%(objectname) %(path)", commit, "--"}, some)...)
		if err != nil {
			return nil, fmt.Errorf("app: %w", err)
		}

		for entry := range strings.SplitSeq(string(out), "\x00") {
			if id, path, ok := strings.Cut(entry, " "); ok {
				named[path] = blobPrefix + id
			}
		}
	}

	return named, nil
}

// commitBefore is the commit the branch stood at then, empty when it has none
// that old.
func (r missionRepo) commitBefore(ctx context.Context, at time.Time) (string, error) {
	if r.head == "" {
		return "", nil
	}

	out, err := r.git.Output(ctx, "rev-list", "-1", "--first-parent", fmt.Sprintf("--min-age=%d", at.Unix()), r.head)
	if err != nil {
		return "", fmt.Errorf("app: %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}

// uncommitted lists what differs from HEAD in the mission's folder.
func (r missionRepo) uncommitted(ctx context.Context) ([]telemetry.GitStatusEntry, error) {
	out, err := r.git.Output(ctx, slices.Concat([]string{"status", "--porcelain=v1", "-z", gitNoRenames, "--untracked-files=all"}, r.Pathspec())...)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}

	return telemetry.ParseGitStatus(out), nil
}

// sides are two versions of a file. An empty base holds nothing, and an empty at
// is the file on disk.
type sides struct{ base, at string }

// fileDiff is how a file differs between its sides.
type fileDiff struct {
	status string
	lines  telemetry.Numstat
}

func (d fileDiff) fill(f *api.MissionChangedFile) {
	f.Status = d.status
	f.Additions, f.Deletions, f.Binary = d.lines.Additions, d.lines.Deletions, d.lines.Binary
}

// diff compares those of the paths that git knows; one that is the same on both
// sides is not in the answer.
func (r missionRepo) diff(ctx context.Context, between sides, paths []string) (map[string]fileDiff, error) {
	if between.base == "" {
		empty, err := r.git.Output(ctx, "hash-object", "-t", "tree", "/dev/null")
		if err != nil {
			return nil, fmt.Errorf("app: %w", err)
		}

		between.base = strings.TrimSpace(string(empty))
	}

	slices.Sort(paths)

	files := map[string]fileDiff{}

	for chunk := range slices.Chunk(slices.Compact(paths), missionPathsPerGit) {
		args := []string{gitNoRenames, "-z", between.base}
		if between.at != "" {
			args = append(args, between.at)
		}

		args = slices.Concat(args, []string{"--"}, chunk)

		names, err := r.git.Output(ctx, slices.Concat([]string{"diff", "--name-status"}, args)...)
		if err != nil {
			return nil, fmt.Errorf("app: %w", err)
		}

		counts, err := r.git.Output(ctx, slices.Concat([]string{"diff", "--numstat"}, args)...)
		if err != nil {
			return nil, fmt.Errorf("app: %w", err)
		}

		// Only the counts leave out a file whose time alone changed.
		lines := telemetry.ParseNumstat(counts)
		for path, status := range telemetry.ParseNameStatus(names) {
			if n, ok := lines[path]; ok {
				files[path] = fileDiff{status: status, lines: n}
			}
		}
	}

	return files, nil
}

// diffs compares the paths of each pair, a few pairs at a time: after a change
// of branch every file may have a pair of its own.
func (r missionRepo) diffs(ctx context.Context, paths map[sides][]string) (map[sides]map[string]fileDiff, error) {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		errs  []error
		found = map[sides]map[string]fileDiff{}
		slots = make(chan struct{}, parallelDiffs)
	)

	for between, group := range paths {
		slots <- struct{}{}

		wg.Go(func() {
			defer func() { <-slots }()

			diff, err := r.diff(ctx, between, group)

			mu.Lock()
			defer mu.Unlock()

			found[between], errs = diff, append(errs, err)
		})
	}

	wg.Wait()

	return found, errors.Join(errs...)
}

// missionVersions says which two versions of a file show what a mission did.
type missionVersions struct {
	start string // where the mission started, empty when nobody knows
	head  string // where the folder stands, or stood at the mission's end
	// gone says that the start is known and no longer in the repository, so that
	// only what is not committed can be shown.
	gone  bool
	ended bool
	end   string // empty while the mission runs and when nobody knows
	// dirGone says that nothing is on disk any more, and last is where the mission's
	// own directory stood when it was removed, empty when nobody knows.
	dirGone bool
	last    string
	// follows holds the commits that have the start in their history, and parent
	// every commit of the list that is still there, with its first parent.
	follows map[string]bool
	parent  map[string]string
}

func (r missionRepo) versions(ctx context.Context, mission api.MissionView, log telemetry.ChangeLog) (missionVersions, error) {
	v := missionVersions{start: mission.StartCommit, head: r.head, ended: agentmission.IsTerminalMissionStatus(mission.Status), dirGone: r.dirGone}
	if r.dirGone {
		v.last = r.head
	}

	if v.start != "" && !r.hasCommit(ctx, v.start) {
		v.start, v.gone = "", true
	}

	if v.ended && r.hasCommit(ctx, mission.EndCommit) {
		v.end, v.head = mission.EndCommit, mission.EndCommit
	}

	var err error

	v.follows, v.parent, err = r.descent(ctx, v.start, v.head, commitsOf(log))

	return v, err
}

// commitsOf are the commits that the changes of the list came with.
func commitsOf(log telemetry.ChangeLog) []string {
	var commits []string

	for _, path := range log.Listed() {
		p := log.Paths[path]
		commits = append(commits, p.Oldest, p.First, p.Last, p.Commit)
	}

	slices.Sort(commits)

	return slices.DeleteFunc(slices.Compact(commits), func(c string) bool { return c == "" })
}

// descent finds which of the commits, and whether head, come after start, and
// the first parent of each.
func (r missionRepo) descent(ctx context.Context, start, head string, commits []string) (follows map[string]bool, parent map[string]string, err error) {
	follows, parent = map[string]bool{start: start != ""}, map[string]string{}

	if start != "" && head != "" {
		out, err := r.git.Output(ctx, slices.Concat([]string{"rev-list", "--ancestry-path", gitIgnoreMissing, head}, commits, []string{"^" + start})...)
		if err != nil {
			return nil, nil, fmt.Errorf("app: %w", err)
		}

		for id := range strings.FieldsSeq(string(out)) {
			follows[id] = true
		}
	}

	if len(commits) == 0 {
		return follows, parent, nil
	}

	out, err := r.git.Output(ctx, slices.Concat([]string{"rev-list", "--no-walk", "--parents", gitIgnoreMissing}, commits)...)
	if err != nil {
		return nil, nil, fmt.Errorf("app: %w", err)
	}

	for line := range strings.Lines(string(out)) {
		id, parents, _ := strings.Cut(strings.TrimSpace(line), " ")
		parent[id], _, _ = strings.Cut(parents, " ")
	}

	return follows, parent, nil
}

// of picks the sides of a path. The old one is the start, unless the path was
// committed on a branch that does not have it: then it is what the first commit
// was made on. A path that nobody committed is compared with where the folder is.
func (v missionVersions) of(p telemetry.ChangedPath) sides {
	first := cmp.Or(p.First, p.Oldest) // the mission's, or anybody's when it has none
	before, there := v.parent[first]

	base := v.head

	switch {
	case v.gone:
	case there && !v.follows[first]:
		base = before
	case there || v.follows[v.head]:
		base = v.start
	}

	return sides{base: base, at: v.newSide(p)}
}

// newSide is the commit that holds the mission's work on a path, empty when that
// is the disk.
func (v missionVersions) newSide(p telemetry.ChangedPath) string {
	if v.gone {
		return ""
	}

	// The mission left its work on another branch, unless it is on disk as well.
	if _, there := v.parent[p.Last]; p.Elsewhere && there && (!p.Uncommitted || p.Own != p.SHA256) {
		return p.Last
	}

	switch _, there := v.parent[p.Commit]; {
	case (!v.ended || p.Uncommitted) && !v.dirGone:
		return ""
	case p.Uncommitted:
		return v.last // if anybody committed it, then after the mission
	case v.end == "" && there:
		return p.Commit
	}

	return v.end
}

// branchesOf names the branch that holds each of the commits.
func (r missionRepo) branchesOf(ctx context.Context, commits []string) map[string]string {
	branches := map[string]string{}
	if len(commits) == 0 {
		return branches
	}

	out, err := r.git.Output(ctx, slices.Concat([]string{"name-rev", "--refs=refs/heads/*", "--refs=refs/remotes/*"}, commits)...)
	if err != nil {
		return branches // the list says more than the name of a branch
	}

	for line := range strings.Lines(string(out)) {
		commit, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "undefined" {
			continue // the branch was deleted
		}

		name, _, _ = strings.Cut(name, "~") // "side~2^2": so far below the tip
		name, _, _ = strings.Cut(name, "^")
		branches[commit] = strings.TrimPrefix(name, "remotes/")
	}

	return branches
}
