package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	missionChangesTimeout  = 5 * time.Second
	maxMissionChangedFiles = 2000
	// maxUntrackedCountBytes caps what one request reads to count untracked lines.
	maxUntrackedCountBytes = 32 << 20
	missionChangesBase     = "HEAD"
)

var (
	errMissionNoWorkdir = errors.New("mission has no working directory inside a registered project")
	errMissionNotGit    = errors.New("mission working directory is not a git repository")
)

// missionChangesRoutes registers GET /v1/missions/{id}/changes (INK-13): the
// mission repository's working tree against HEAD, read-only.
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

	workdir, ok := a.missionWorkdir(mission)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, errMissionNoWorkdir)

		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), missionChangesTimeout)
	defer cancel()

	resp, err := collectMissionChanges(ctx, workdir)
	if err != nil {
		if errors.Is(err, errMissionNotGit) {
			httpapi.WriteError(w, http.StatusUnprocessableEntity, err)

			return
		}

		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	records, err := a.activity.All(id)
	if err != nil && !errors.Is(err, activitylog.ErrNotFound) {
		a.logger.Warn("mission changes: read activity failed", "mission_id", id, "err", err)
	}

	markAgentFiles(&resp, agentsdomain.AgentTouchedPaths(records, workdir, repoRootAliases(resp.Root, workdir, mission.Cwd)...))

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

func collectMissionChanges(ctx context.Context, workdir string) (api.MissionChangesResponse, error) {
	top, err := gitOutput(ctx, workdir, "rev-parse", "--show-toplevel")
	if err != nil {
		return api.MissionChangesResponse{}, errMissionNotGit
	}

	root := strings.TrimSpace(string(top))
	if resolved, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
		root = resolved
	}

	resp := api.MissionChangesResponse{Root: root, Base: missionChangesBase, Files: []api.MissionChangedFile{}}

	// Only the mission's folder: a repository root above it (a monorepo, a
	// dotfiles repo at $HOME) is outside the roots the file routes serve.
	scope := []string{"--"}
	if off, relErr := filepath.Rel(root, workdir); relErr == nil && off != "." && !strings.HasPrefix(off, "..") {
		scope = append(scope, filepath.ToSlash(off))
	}

	hasHead := true

	if head, headErr := gitOutput(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD"); headErr == nil {
		resp.BaseCommit = strings.TrimSpace(string(head))
	} else {
		hasHead = false
	}

	status, err := gitOutput(ctx, root, append([]string{"status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=all"}, scope...)...)
	if err != nil {
		return resp, fmt.Errorf("git status: %w", err)
	}

	stats := map[string]agentsdomain.Numstat{}

	if hasHead {
		numstat, numErr := gitOutput(ctx, root, append([]string{"diff", "--numstat", "-z", "--no-renames", "--ignore-submodules=all", "HEAD"}, scope...)...)
		if numErr != nil {
			return resp, fmt.Errorf("git diff --numstat: %w", numErr)
		}

		stats = agentsdomain.ParseNumstat(numstat)
	}

	resp.Files, resp.Truncated = changedFiles(ctx, root, agentsdomain.ParseGitStatus(status), stats)

	return resp, nil
}

// changedFiles joins status entries with their line counts, counting an
// untracked file's lines within a byte budget; true when it stopped at the cap.
func changedFiles(ctx context.Context, root string, entries []agentsdomain.GitStatusEntry, stats map[string]agentsdomain.Numstat) ([]api.MissionChangedFile, bool) {
	files := make([]api.MissionChangedFile, 0, min(len(entries), maxMissionChangedFiles))
	budget := int64(maxUntrackedCountBytes)

	for _, entry := range entries {
		if len(files) == maxMissionChangedFiles {
			return files, true
		}

		f := api.MissionChangedFile{Path: entry.Path, Status: entry.Status, Untracked: entry.Untracked}

		if st, ok := stats[entry.Path]; ok {
			f.Additions, f.Deletions, f.Binary = st.Additions, st.Deletions, st.Binary
		} else if entry.Status == agentsdomain.ChangeAdded && budget > 0 && ctx.Err() == nil {
			f.Additions, f.Binary = countFileLines(filepath.Join(root, filepath.FromSlash(entry.Path)), &budget)
		}

		files = append(files, f)
	}

	return files, false
}

// markAgentFiles flags the agent's paths, totals the counts and sorts this
// agent's files first, each group by path.
func markAgentFiles(resp *api.MissionChangesResponse, touched map[string]agentsdomain.AgentTouch) {
	for i := range resp.Files {
		f := &resp.Files[i]

		if touch, ok := touched[f.Path]; ok {
			at := touch.LastAt
			f.ByAgent, f.Writes, f.LastSeq, f.LastAt = true, touch.Writes, touch.LastSeq, &at
			resp.AgentFiles++
		}

		resp.Additions += f.Additions
		resp.Deletions += f.Deletions
	}

	sort.SliceStable(resp.Files, func(i, j int) bool {
		if resp.Files[i].ByAgent != resp.Files[j].ByAgent {
			return resp.Files[i].ByAgent
		}

		return resp.Files[i].Path < resp.Files[j].Path
	})
}

func gitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	// --no-optional-locks: a read must never take .git/index.lock while the
	// agent commits in the same repository.
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-C", dir}, args...)...) //nolint:gosec // fixed git executable, fixed subcommands, dir verified inside workspace roots

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}

	return out, nil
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
