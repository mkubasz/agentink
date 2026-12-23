package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// What a request of the panel waits for git at most. Only tests change it, before
// they start: a busy machine must not fail them.
var (
	missionChangesTimeout = 5 * time.Second
	recordTimeout         = 3 * time.Second // leaves time to show the list when the look at the folder is slow
	gitDiffTimeout        = 3 * time.Second
	shippedTimeout        = 5 * time.Second
	supplierReadTimeout   = 2 * time.Second
)

const (
	maxMissionChangedFiles = 2000
	// maxUntrackedCountBytes caps what one request reads to count untracked lines.
	maxUntrackedCountBytes = 32 << 20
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
	a.webMux.Handle("GET /v1/missions/{id}/changes", a.launchGuard(h))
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

	ctx, cancel := context.WithTimeout(r.Context(), missionChangesTimeout)
	defer cancel()

	repo, err := a.missionRepo(ctx, mission)
	if err != nil {
		writeMissionRepoError(w, err)

		return
	}

	resp, err := a.missionChanges(ctx, repo, mission)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	resp.MissionID = mission.MissionID
	resp.Project = mission.Project

	httpapi.WriteJSON(w, http.StatusOK, resp)
}

// missionWorkdir is the mission's cwd, resolved and inside the roots the file
// routes already allow. Its project's folder stands in only for a cwd that nobody
// recorded, never for one that is gone: what lies there is not the mission's.
func (a *App) missionWorkdir(mission api.MissionView) (string, bool) {
	if mission.Worktree != nil && !gitworktree.IsCheckout(mission.Worktree.Dir) {
		return "", false
	}

	dir := strings.TrimSpace(mission.Cwd)

	if dir == "" && mission.Project != "" {
		if proj, err := a.registry.Get(mission.Project); err == nil {
			dir = proj.Path
		}
	}

	if dir == "" {
		return "", false
	}

	resolved, _, ok := a.verifyAllowedFilePath(dir)
	if !ok {
		return "", false
	}

	info, err := os.Stat(resolved)

	return resolved, err == nil && info.IsDir()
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
