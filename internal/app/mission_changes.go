package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	missionChangesTimeout  = 5 * time.Second
	maxMissionChangedFiles = 2000
	// maxUntrackedCountBytes caps what one request reads to count untracked lines.
	maxUntrackedCountBytes = 32 << 20
	missionChangesBase     = "HEAD"
	// missionPathsPerGit keeps one git command line under the system's limit.
	missionPathsPerGit = 500
	// gitNoRenames lists a moved file under both its paths.
	gitNoRenames = "--no-renames"
)

var (
	errMissionNoWorkdir = errors.New("mission has no working directory inside a registered project")
	errMissionElsewhere = errors.New("the mission's files are on another machine")
	errMissionNotGit    = errors.New("mission working directory is not a git repository")
)

// missionChangesRoutes registers GET /v1/missions/{id}/changes (INK-13): what
// the mission's agent wrote since its start and what else is not committed in
// its repository, read-only.
func (a *App) missionChangesRoutes() {
	h := http.HandlerFunc(a.handleMissionChanges)
	a.mux.Handle("GET /v1/missions/{id}/changes", h)
	a.webMux.Handle("GET /v1/missions/{id}/changes", httpapi.LocalLaunchGuard(a.cfg.HTTPAllowAny, h))
}

func (a *App) handleMissionChanges(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))

	mission, ok := a.missions.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("app: unknown mission %q", id))

		return
	}

	// The directory is on the other machine. The project's own one here is not it.
	if mission.Host != "" {
		httpapi.WriteError(w, http.StatusConflict, fmt.Errorf("%w: %s", errMissionElsewhere, mission.Host))

		return
	}

	workdir, ok := a.missionWorkdir(mission)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, errMissionNoWorkdir)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), missionChangesTimeout)
	defer cancel()

	repo, err := openMissionRepo(ctx, workdir)
	if err != nil {
		httpapi.WriteError(w, http.StatusUnprocessableEntity, err)

		return
	}

	records, err := a.activity.All(id)
	if err != nil && !errors.Is(err, activitylog.ErrNotFound) {
		a.logger.Warn("mission changes: read activity failed", "mission_id", id, "err", err)
	}

	touched := agentsdomain.AgentTouchedPaths(records, workdir, repoRootAliases(repo.root, workdir, mission.Cwd)...)

	resp, err := collectMissionChanges(ctx, repo, mission.CreatedAt, touched, a.moduleMarks(ctx, repo, mission.Project))
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	resp.MissionID = mission.MissionID
	resp.Project = mission.Project

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// repoRootAliases is the repository root plus the spellings agents may use for
// it: the mission's cwd as recorded (e.g. /tmp/x for /private/tmp/x) with its
// offset inside the repository taken off.
func repoRootAliases(root, workdir, rawCwd string) []string {
	roots := []string{root}

	off, err := filepath.Rel(root, workdir)
	if err != nil || strings.HasPrefix(off, "..") {
		return roots
	}

	raw := filepath.Clean(rawCwd)
	if rawCwd == "" || raw == workdir {
		return roots
	}

	alias := raw

	if off != "." {
		suffix := string(filepath.Separator) + off
		if !strings.HasSuffix(raw, suffix) {
			return roots
		}

		alias = strings.TrimSuffix(raw, suffix)
	}

	return append(roots, alias)
}

// missionWorkdir is the mission's cwd, or its project's path, resolved and
// inside the roots the file routes already allow.
func (a *App) missionWorkdir(mission api.MissionView) (string, bool) {
	candidates := []string{mission.Cwd}

	if mission.Project != "" {
		if proj, err := a.registry.Get(mission.Project); err == nil {
			candidates = append(candidates, proj.Path)
		}
	}

	for _, c := range candidates {
		if strings.TrimSpace(c) == "" {
			continue
		}

		resolved, _, ok := a.verifyAllowedFilePath(c)
		if !ok {
			continue
		}

		if info, err := os.Stat(resolved); err == nil && info.IsDir() {
			return resolved, true
		}
	}

	return "", false
}

// missionRepo is the git repository a mission works in.
type missionRepo struct {
	root string
	// scope is the mission's folder relative to root, empty for the root. A
	// root above that folder (a monorepo, a dotfiles repo at $HOME) is outside
	// the roots the file routes serve, so only the folder's changes are listed.
	scope string
	// head is the commit of HEAD, empty before the first one.
	head string
}

func openMissionRepo(ctx context.Context, workdir string) (missionRepo, error) {
	top, err := gitrepo.Output(ctx, workdir, "rev-parse", "--show-toplevel")
	if err != nil {
		return missionRepo{}, errMissionNotGit
	}

	repo := missionRepo{root: strings.TrimSpace(string(top))}
	if resolved, evalErr := filepath.EvalSymlinks(repo.root); evalErr == nil {
		repo.root = resolved
	}

	if off, relErr := filepath.Rel(repo.root, workdir); relErr == nil && off != "." && !strings.HasPrefix(off, "..") {
		repo.scope = filepath.ToSlash(off)
	}

	if head, headErr := gitrepo.Output(ctx, repo.root, "rev-parse", "--verify", "--quiet", missionChangesBase); headErr == nil {
		repo.head = strings.TrimSpace(string(head))
	}

	return repo, nil
}

// paths is the pathspec of the mission's folder.
func (r missionRepo) paths() []string {
	if r.scope == "" {
		return nil
	}

	return []string{r.scope}
}

func (r missionRepo) contains(path string) bool {
	return r.scope == "" || strings.HasPrefix(path, r.scope+"/")
}

// startCommit is the commit the branch stood at when the mission was created,
// empty when the branch has none that old.
func (r missionRepo) startCommit(ctx context.Context, created time.Time) (string, error) {
	if r.head == "" {
		return "", nil
	}

	out, err := gitrepo.Output(ctx, r.root, "rev-list", "-1", "--first-parent", fmt.Sprintf("--min-age=%d", created.Unix()), r.head)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(out)), nil
}

// numstat counts the lines that differ between base and the working tree.
func (r missionRepo) numstat(ctx context.Context, base string, paths []string) (map[string]agentsdomain.Numstat, error) {
	out, err := gitrepo.Output(ctx, r.root, append([]string{"diff", "--numstat", "-z", gitNoRenames, "--ignore-submodules=all", base, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}

	return agentsdomain.ParseNumstat(out), nil
}

// uncommitted lists what differs from HEAD in the mission's folder. Files git
// does not count yet (untracked, or staged before the first commit) have no
// line counts: their paths are returned apart.
func (r missionRepo) uncommitted(ctx context.Context) (map[string]api.MissionChangedFile, map[string]bool, error) {
	status, err := gitrepo.Output(ctx, r.root, append([]string{"status", "--porcelain=v1", "-z", gitNoRenames, "--untracked-files=all", "--ignore-submodules=all", "--"}, r.paths()...)...)
	if err != nil {
		return nil, nil, err
	}

	stats := map[string]agentsdomain.Numstat{}

	if r.head != "" {
		if stats, err = r.numstat(ctx, missionChangesBase, r.paths()); err != nil {
			return nil, nil, err
		}
	}

	files, uncounted := map[string]api.MissionChangedFile{}, map[string]bool{}

	for _, entry := range agentsdomain.ParseGitStatus(status) {
		st, ok := stats[entry.Path]
		uncounted[entry.Path] = !ok && entry.Status == agentsdomain.ChangeAdded
		files[entry.Path] = api.MissionChangedFile{
			Path: entry.Path, Status: entry.Status, Untracked: entry.Untracked,
			Additions: st.Additions, Deletions: st.Deletions, Binary: st.Binary,
		}
	}

	return files, uncounted, nil
}

// writtenSince lists the agent's files that differ from the start commit in
// the working tree, whoever committed them since.
func (r missionRepo) writtenSince(ctx context.Context, start string, touched map[string]agentsdomain.AgentTouch) ([]api.MissionChangedFile, error) {
	if start == "" || start == r.head {
		return nil, nil
	}

	paths := make([]string, 0, len(touched))

	for path := range touched {
		if r.contains(path) {
			paths = append(paths, path)
		}
	}

	var files []api.MissionChangedFile

	for chunk := range slices.Chunk(paths, missionPathsPerGit) {
		out, err := gitrepo.Output(ctx, r.root, append([]string{"diff", "--name-status", "-z", gitNoRenames, "--ignore-submodules=all", start, "--"}, chunk...)...)
		if err != nil {
			return nil, err
		}

		stats, err := r.numstat(ctx, start, chunk)
		if err != nil {
			return nil, err
		}

		for path, status := range agentsdomain.ParseNameStatus(out) {
			st := stats[path]
			files = append(files, api.MissionChangedFile{
				Path: path, Status: status, Base: start,
				Additions: st.Additions, Deletions: st.Deletions, Binary: st.Binary,
			})
		}
	}

	return files, nil
}

// collectMissionChanges joins the agent's files, compared with the commit the
// mission started from, with the files that differ from HEAD (INK-17, D12).
func collectMissionChanges(ctx context.Context, repo missionRepo, created time.Time, touched map[string]agentsdomain.AgentTouch, marks moduleMarks) (api.MissionChangesResponse, error) {
	resp := api.MissionChangesResponse{Root: repo.root, Base: missionChangesBase, BaseCommit: repo.head}

	byPath, uncounted, err := repo.uncommitted(ctx)
	if err != nil {
		return resp, err
	}

	if resp.StartCommit, err = repo.startCommit(ctx, created); err != nil {
		return resp, err
	}

	written, err := repo.writtenSince(ctx, resp.StartCommit, touched)
	if err != nil {
		return resp, err
	}

	for _, f := range written {
		// An untracked file is on disk, though the start commit had it under
		// git: it stays as git status lists it.
		if !byPath[f.Path].Untracked {
			byPath[f.Path] = f
			uncounted[f.Path] = false
		}
	}

	resp.Files = slices.AppendSeq(make([]api.MissionChangedFile, 0, len(byPath)), maps.Values(byPath))
	markChangedFiles(resp.Files, touched, marks)

	if len(resp.Files) > maxMissionChangedFiles {
		resp.Files, resp.Truncated = resp.Files[:maxMissionChangedFiles], true
	}

	countMissionChanges(ctx, &resp, uncounted)

	return resp, nil
}

// markChangedFiles flags the files of critical modules, those other projects
// use and the agent's own, and sorts them in that order, each group by path.
func markChangedFiles(files []api.MissionChangedFile, touched map[string]agentsdomain.AgentTouch, marks moduleMarks) {
	for i := range files {
		f := &files[i]

		if touch, ok := touched[f.Path]; ok {
			at := touch.LastAt
			f.ByAgent, f.Writes, f.LastSeq, f.LastAt = true, touch.Writes, touch.LastSeq, &at
		}

		f.Module, f.Critical = marks.critical(f.Path)
		f.UsedBy = marks.usedBy(f.Path)
	}

	slices.SortFunc(files, func(x, y api.MissionChangedFile) int {
		return cmp.Or(
			trueFirst(x.Critical, y.Critical),
			trueFirst(len(x.UsedBy) > 0, len(y.UsedBy) > 0),
			trueFirst(x.ByAgent, y.ByAgent),
			strings.Compare(x.Path, y.Path),
		)
	})
}

// trueFirst compares two flags so that a sort puts the set ones first.
func trueFirst(x, y bool) int {
	switch {
	case x == y:
		return 0
	case x:
		return -1
	default:
		return 1
	}
}

// countMissionChanges counts the lines of the files git did not, within a byte
// budget, and totals the list.
func countMissionChanges(ctx context.Context, resp *api.MissionChangesResponse, uncounted map[string]bool) {
	budget := int64(maxUntrackedCountBytes)

	for i := range resp.Files {
		f := &resp.Files[i]

		if uncounted[f.Path] && budget > 0 && ctx.Err() == nil {
			f.Additions, f.Binary = countFileLines(filepath.Join(resp.Root, filepath.FromSlash(f.Path)), &budget)
		}

		if f.ByAgent {
			resp.AgentFiles++
		}

		resp.Additions += f.Additions
		resp.Deletions += f.Deletions
	}
}

// countFileLines counts an untracked file's lines as git's numstat would for
// its "+a"; a binary or over-limit file counts none. budget is the bytes left
// for this request's untracked files.
func countFileLines(path string, budget *int64) (int, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > maxFileViewBytes || info.Size() > *budget {
		return 0, false
	}

	*budget -= info.Size()

	data, err := os.ReadFile(path) //nolint:gosec // path is a git-listed file under the verified repository root
	if err != nil {
		return 0, false
	}

	if isLikelyBinary(data) {
		return 0, true
	}

	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}

	return n, false
}
