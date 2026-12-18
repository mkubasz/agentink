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

	roots := []string{resp.Root}
	if workdir != resp.Root {
		roots = append(roots, workdir)
	}

	if mission.Cwd != "" {
		roots = append(roots, filepath.Clean(mission.Cwd))
	}

	markAgentFiles(&resp, agentsdomain.AgentTouchedPaths(records, roots...))

	resp.MissionID = mission.MissionID
	resp.Project = mission.Project

	httpapi.WriteJSON(w, http.StatusOK, resp)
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

		real, _, ok := a.verifyAllowedFilePath(c)
		if !ok {
			continue
		}

		if info, err := os.Stat(real); err == nil && info.IsDir() {
			return real, true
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
	if real, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
		root = real
	}

	resp := api.MissionChangesResponse{Root: root, Base: missionChangesBase, Files: []api.MissionChangedFile{}}

	hasHead := true

	if head, headErr := gitOutput(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD"); headErr == nil {
		resp.BaseCommit = strings.TrimSpace(string(head))
	} else {
		hasHead = false
	}

	status, err := gitOutput(ctx, root, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all")
	if err != nil {
		return resp, fmt.Errorf("git status: %w", err)
	}

	stats := map[string]agentsdomain.Numstat{}

	if hasHead {
		numstat, numErr := gitOutput(ctx, root, "diff", "--numstat", "-z", "--no-renames", "HEAD", "--")
		if numErr != nil {
			return resp, fmt.Errorf("git diff --numstat: %w", numErr)
		}

		stats = agentsdomain.ParseNumstat(numstat)
	}

	for _, entry := range agentsdomain.ParseGitStatus(status) {
		if len(resp.Files) == maxMissionChangedFiles {
			resp.Truncated = true

			break
		}

		f := api.MissionChangedFile{Path: entry.Path, Status: entry.Status, Untracked: entry.Untracked}

		if st, ok := stats[entry.Path]; ok {
			f.Additions, f.Deletions, f.Binary = st.Additions, st.Deletions, st.Binary
		} else if entry.Status == agentsdomain.ChangeAdded {
			f.Additions, f.Binary = countFileLines(filepath.Join(root, filepath.FromSlash(entry.Path)))
		}

		resp.Files = append(resp.Files, f)
	}

	return resp, nil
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
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed git executable, fixed subcommands, dir verified inside workspace roots

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}

	return out, nil
}

// countFileLines counts an untracked file's lines as git's numstat would for
// its "+a"; a binary or over-limit file counts none.
func countFileLines(path string) (int, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > maxFileViewBytes {
		return 0, false
	}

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
