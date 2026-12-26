package recordchanges

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/telemetry"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

const (
	maxPaths = 2000
	maxBytes = 32 << 20
	// statPrefix marks the fingerprint of a file too big to read: its size and time.
	statPrefix = "stat:"
	noRenames  = "--no-renames" // a moved file counts under both its paths
)

var errNoRepository = errors.New("recordchanges: the mission's folder is not in a git repository the hub may read")

// Folder is a mission's place in a git repository.
type Folder struct {
	Root string // of the working tree, links resolved
	// Scope is the mission's folder relative to Root, empty for the root itself.
	// Only what lies in it counts: a root above it (a monorepo, a home folder kept
	// in git) may hold what nobody registered with the hub.
	Scope string

	common string // the repository's own folder, the same in each of its worktrees
}

// OpenFolder finds the repository that holds workdir, a folder with its links
// resolved.
func OpenFolder(ctx context.Context, workdir string) (Folder, error) {
	out, err := gitrepo.Output(ctx, workdir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return Folder{}, fmt.Errorf("%w: %w", errNoRepository, err)
	}

	root, common, ok := strings.Cut(strings.TrimSuffix(string(out), "\n"), "\n")
	if !ok {
		return Folder{}, errNoRepository
	}

	f := Folder{Root: root, common: common}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		f.Root = resolved
	}

	if off, err := filepath.Rel(f.Root, workdir); err == nil && off != "." && filepath.IsLocal(off) {
		f.Scope = filepath.ToSlash(off)
	}

	return f, nil
}

// folder is the mission's place, remembered: its worktree may be gone while
// others still work in the repository.
func (h *Handler) folder(ctx context.Context, view api.MissionView) (Folder, error) {
	if f, ok := h.folders[view.MissionID]; ok {
		return f, nil
	}

	dir, ok := h.workdir(view)
	if !ok {
		return Folder{}, errNoRepository
	}

	f, err := OpenFolder(ctx, dir)
	if err != nil {
		return Folder{}, err
	}

	h.folders[view.MissionID] = f

	return f, nil
}

// Spellings are the root as git names it and as a mission's own cwd does (/tmp/x
// for /private/tmp/x): its agent names files that way.
func (f Folder) Spellings(cwd string) []string {
	raw := filepath.Clean(cwd)
	if cwd == "" || raw == filepath.Join(f.Root, filepath.FromSlash(f.Scope)) {
		return []string{f.Root}
	}

	alias, ok := raw, true
	if f.Scope != "" {
		alias, ok = strings.CutSuffix(raw, string(filepath.Separator)+filepath.FromSlash(f.Scope))
	}

	if !ok {
		return []string{f.Root}
	}

	return []string{f.Root, alias}
}

// Contains reports whether path, relative to Root, lies in the mission's folder.
func (f Folder) Contains(path string) bool {
	return f.Scope == "" || strings.HasPrefix(path, f.Scope+"/")
}

// Pathspec limits a git command to the mission's folder.
func (f Folder) Pathspec() []string {
	if f.Scope == "" {
		return []string{"--"}
	}

	return []string{"--", f.Scope}
}

// look reads what is not committed in the folder and what was committed to the
// repository since the record's start, up to the mission's end if it has one.
func (f Folder) look(ctx context.Context, startCommit string, log *telemetry.ChangeLog, end *time.Time) (telemetry.RepoLook, bool, error) {
	git, err := gitrepo.Open(ctx, f.Root)
	if err != nil {
		return telemetry.RepoLook{}, false, fmt.Errorf("recordchanges: %w", err)
	}

	var found telemetry.RepoLook

	status, err := git.Output(ctx, slices.Concat([]string{"status", "--porcelain=v1", "-z", noRenames, "--untracked-files=all"}, f.Pathspec())...)
	if err != nil {
		return found, false, fmt.Errorf("recordchanges: %w", err)
	}

	if found.Commits, err = f.commits(ctx, git, startCommit, log.StartedAt, end); err != nil {
		return found, false, err
	}

	files := map[string]telemetry.FileLook{}

	for _, c := range slices.Backward(found.Commits) {
		for path, change := range c.Files {
			files[path] = telemetry.FileLook{Path: path, Status: change}
		}
	}

	for _, e := range telemetry.ParseGitStatus(status) {
		files[e.Path] = telemetry.FileLook{Path: e.Path, Status: e.Status, Untracked: e.Untracked, Uncommitted: true}
	}

	truncated := false
	budget := int64(maxBytes)

	for _, path := range inOrder(files, log) {
		if len(found.Files) == maxPaths {
			truncated = true

			break
		}

		file, whole := f.read(files[path], log.Paths[path], &budget)
		found.Files = append(found.Files, file)
		truncated = truncated || !whole
	}

	return found, truncated, ctx.Err()
}

// inOrder sorts the paths so that a limit drops first what matters least: new
// files that nobody committed, which a build may write by the thousand.
func inOrder(files map[string]telemetry.FileLook, log *telemetry.ChangeLog) []string {
	rank := func(path string) int {
		switch {
		case len(log.Paths[path].Evidence) > 0:
			return 0
		case files[path].Untracked:
			return 2
		default:
			return 1
		}
	}

	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}

	slices.SortFunc(paths, func(x, y string) int {
		if d := rank(x) - rank(y); d != 0 {
			return d
		}

		return strings.Compare(x, y)
	})

	return paths
}

// read adds the file's content and time as they are on disk. It is false when the
// file was not read whole for the limit.
func (f Folder) read(file telemetry.FileLook, before telemetry.ChangedPath, budget *int64) (telemetry.FileLook, bool) {
	abs := filepath.Join(f.Root, filepath.FromSlash(file.Path))

	info, err := os.Lstat(abs)
	if err != nil {
		return file, true // deleted
	}

	file.Size, file.ModTime = info.Size(), info.ModTime()

	if before.SHA256 != "" && before.Size == file.Size && before.ModTime.Equal(file.ModTime) {
		file.SHA256 = before.SHA256

		return file, !info.Mode().IsRegular() || !strings.HasPrefix(file.SHA256, statPrefix)
	}

	var whole bool

	file.SHA256, whole = fingerprint(abs, info, budget)

	return file, whole
}

// fingerprint is the sha256 of what the path holds, or its size and time when it
// is too big for what is left of the budget or cannot be read.
func fingerprint(abs string, info fs.FileInfo, budget *int64) (sum string, whole bool) {
	stat := statPrefix + strconv.FormatInt(info.Size(), 10) + "@" + strconv.FormatInt(info.ModTime().UnixNano(), 10)

	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(abs)
		if err != nil {
			return stat, true
		}

		of := sha256.Sum256([]byte(target))

		return hex.EncodeToString(of[:]), true
	case !info.Mode().IsRegular():
		return stat, true // a repository inside this one, a pipe
	case info.Size() > *budget:
		return stat, false
	}

	*budget -= info.Size()

	fh, err := os.Open(abs) //nolint:gosec // a path git listed under the mission's folder
	if err != nil {
		return stat, true
	}

	defer fh.Close() //nolint:errcheck // read-only

	of := sha256.New()
	if _, err := io.Copy(of, io.LimitReader(fh, info.Size())); err != nil {
		return stat, true
	}

	return hex.EncodeToString(of.Sum(nil)), true
}

// Sum is what the path holds now, in the form of ChangedPath.SHA256: it differs
// from the record's when the file changed after the last look. budget is the bytes
// that the caller still lets it read.
func (f Folder) Sum(path string, p telemetry.ChangedPath, budget *int64) string {
	now, _ := f.read(telemetry.FileLook{Path: path}, p, budget)

	return now.SHA256
}

// commits are those made in the repository since from, up to end if there is one,
// the newest first, on any branch; a stash is not one.
func (f Folder) commits(ctx context.Context, git *gitrepo.Reader, startCommit string, from time.Time, end *time.Time) ([]telemetry.CommitLook, error) {
	window := []string{"--max-age=" + strconv.FormatInt(from.Unix(), 10)}
	if end != nil {
		window = append(window, "--min-age="+strconv.FormatInt(end.Unix(), 10))
	}

	if startCommit != "" { // a rebase or a cleanup may have dropped it
		if _, err := git.Output(ctx, "cat-file", "-e", startCommit+"^{commit}"); err == nil {
			window = append(window, "^"+startCommit)
		}
	}

	// -c: a merge names the files it changed against all its parents, which is
	// where a conflict was settled.
	args := []string{"log", "--exclude=refs/stash", "--all", "-z", "-c", "--name-status", noRenames, "--format=%x01%H %ct"}

	out, err := git.Output(ctx, slices.Concat(args, window, f.Pathspec())...)
	if err != nil {
		return nil, fmt.Errorf("recordchanges: %w", err)
	}

	commits := parseLog(out)
	if len(commits) == 0 {
		return nil, nil
	}

	if _, err := git.Output(ctx, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return commits, ctx.Err() // a branch with no commit yet holds none of them
	}

	head, err := git.Output(ctx, slices.Concat([]string{"rev-list", "HEAD"}, window, []string{"--"})...) // a file may be named HEAD
	if err != nil {
		return nil, fmt.Errorf("recordchanges: %w", err)
	}

	in := map[string]bool{}
	for id := range strings.FieldsSeq(string(head)) {
		in[id] = true
	}

	for i := range commits {
		commits[i].InHead = in[commits[i].ID]
	}

	return commits, nil
}

// parseLog reads NUL-separated tokens: "\x01<id> <time>" starts a commit, and
// pairs of a status and a path follow. A merge has one letter for each parent.
func parseLog(out []byte) []telemetry.CommitLook {
	var (
		commits []telemetry.CommitLook
		status  string
	)

	for token := range bytes.SplitSeq(out, []byte{0}) {
		text := string(token)
		if status == "" {
			text = strings.TrimPrefix(text, "\n")
		}

		if head, ok := strings.CutPrefix(text, "\x01"); ok && status == "" {
			id, at, _ := strings.Cut(head, " ")
			sec, _ := strconv.ParseInt(at, 10, 64) // git wrote it
			commits = append(commits, telemetry.CommitLook{ID: id, At: time.Unix(sec, 0).UTC(), Files: map[string]string{}})

			continue
		}

		switch {
		case text == "" || len(commits) == 0:
		case status == "":
			status = text
		default:
			commits[len(commits)-1].Files[text] = telemetry.ChangeOf(status)
			status = ""
		}
	}

	return commits
}
